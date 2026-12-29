package rpc

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/music"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

const (
	flowStageDirName       = "_flows"
	flowMaxTrackBytes      = 48 << 20 // 48 MiB safety cap per temporary Flow track
	flowMaxStagePerRotate  = 8        // cap external downloads per single rotation
	flowMinValidAudioBytes = 4096
)

// SetDiscover attaches MusicDiscoverService so Flow rotations with
// DownloadBudgetMB > 0 can fetch and stage fresh tracks from online providers.
func (s *FlowService) SetDiscover(d *MusicDiscoverService) { s.discover = d }

// SetStorages attaches the storage registry so Flow staging, eviction, and
// promotion work transparently across both local disks and remote rclone mounts.
func (s *FlowService) SetStorages(st *library.Storages) { s.storages = st }

func flowDirPrefix(flowID core.ID) string {
	return "/" + flowStageDirName + "/" + flowID.String() + "/"
}

func (s *FlowService) resolveFlowLibrary(ctx context.Context, u *core.User, fc core.FlowConfig) (core.Library, bool) {
	canUse := func(lib core.Library) bool {
		return lib.Kind == core.LibraryMusic && len(lib.Paths) > 0 && u.CanAccess(&core.Item{LibraryID: lib.ID, Kind: core.KindTrack})
	}
	if !fc.LibraryID.IsZero() {
		if lib, err := s.store.Libraries().Get(ctx, fc.LibraryID); err == nil && canUse(lib) {
			return lib, true
		}
	}
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return core.Library{}, false
	}
	for _, lib := range libs {
		if canUse(lib) {
			return lib, true
		}
	}
	return core.Library{}, false
}

// evictAndStageFlowTracks enforces DownloadBudgetMB for fc:
//  1. Promotes any temporary _flows/<flow-id>/ track that the user favorited.
//  2. Evicts unloved temporary tracks from prior rotations (and any overflow
//     beyond DownloadBudgetMB) from disk and the database.
//  3. When DownloadBudgetMB > 0 and discover is configured, fetches fresh
//     external tracks into _flows/<flow-id>/ within the byte budget.
func (s *FlowService) evictAndStageFlowTracks(ctx context.Context, u *core.User, fc core.FlowConfig) []core.Item {
	lib, ok := s.resolveFlowLibrary(ctx, u, fc)
	if !ok {
		return nil
	}
	prefix := flowDirPrefix(fc.ID)
	page, err := s.store.Items().Query(ctx, core.ItemQuery{
		LibraryIDs: []core.ID{lib.ID},
		Kinds:      []core.ItemKind{core.KindTrack},
		Limit:      500,
	})
	if err != nil {
		return nil
	}

	var tempTracks []core.Item
	for _, it := range page.Items {
		if it.Temporary && strings.Contains(it.Path, prefix) {
			tempTracks = append(tempTracks, it)
		}
	}

	// 1. Auto-promote favorited temporary tracks; evict unloved prior-rotation tracks.
	for _, it := range tempTracks {
		ud, _ := s.store.UserData().Get(ctx, u.ID, it.ID)
		if ud.Favorite {
			if promoted, perr := s.promoteFlowItem(ctx, u, it); perr == nil {
				slog.InfoContext(ctx, "auto-promoted favorited flow track", "flow", fc.ID, "item", promoted.ID, "path", promoted.Path)
				continue
			}
		}
		s.evictFlowItem(ctx, lib, it)
	}

	// 2. Stage fresh external tracks within DownloadBudgetMB when budget > 0.
	if fc.DownloadBudgetMB <= 0 || s.discover == nil {
		return nil
	}
	budgetBytes := int64(fc.DownloadBudgetMB) * 1024 * 1024
	wantStage := min(max(fc.TargetCount/3, 3), flowMaxStagePerRotate)
	if fc.TargetCount > 0 && wantStage > fc.TargetCount {
		wantStage = fc.TargetCount
	}
	cands := s.discover.DiscoverFlowCandidates(ctx, u, fc.SeedKind, fc.SeedValue, wantStage*2)
	if len(cands) == 0 {
		return nil
	}

	root := lib.Paths[0]
	var (
		usedBytes int64
		staged    []core.Item
	)
	for _, cand := range cands {
		if len(staged) >= wantStage || usedBytes >= budgetBytes {
			break
		}
		if s.discover.findLocalTrackID(ctx, "", cand.GetTitle(), cand.GetArtist(), cand.GetDurationMs()) != "" {
			continue
		}
		remaining := budgetBytes - usedBytes
		if remaining < flowMinValidAudioBytes {
			break
		}
		raw, ext, derr := s.discover.DownloadFlowTrackBytes(ctx, u, cand, min(remaining, flowMaxTrackBytes))
		if derr != nil || len(raw) < flowMinValidAudioBytes {
			continue
		}
		if int64(len(raw)) > remaining {
			continue
		}
		baseName := music.SanitizeSegment(strings.TrimSpace(cand.GetArtist()+" - "+cand.GetTitle()), "track")
		rel := path.Join(flowStageDirName, fc.ID.String(), baseName+"."+ext)
		if werr := s.writeFlowFile(ctx, root, rel, raw); werr != nil {
			slog.WarnContext(ctx, "write flow temporary track failed", "flow", fc.ID, "rel", rel, "err", werr)
			continue
		}
		fullPath := path.Join(root, rel)
		now := time.Now().UTC()
		var artists []string
		if a := strings.TrimSpace(cand.GetArtist()); a != "" {
			artists = []string{a}
		}
		it := core.Item{
			ID:        core.NewID(),
			LibraryID: lib.ID,
			Kind:      core.KindTrack,
			Name:      strings.TrimSpace(cand.GetTitle()),
			SortName:  strings.ToLower(strings.TrimSpace(cand.GetTitle())),
			Album:     strings.TrimSpace(cand.GetAlbum()),
			Artists:   artists,
			Path:      fullPath,
			Runtime:   time.Duration(cand.GetDurationMs()) * time.Millisecond,
			Temporary: true,
			DateAdded: now,
		}
		if err := s.store.Items().Upsert(ctx, it); err != nil {
			s.removeFlowFile(ctx, root, rel)
			continue
		}
		_ = s.store.MediaSources().Replace(ctx, it.ID, []core.MediaSource{{
			ID:        core.NewID(),
			ItemID:    it.ID,
			Path:      fullPath,
			Container: ext,
			Size:      int64(len(raw)),
		}})
		usedBytes += int64(len(raw))
		staged = append(staged, it)
	}
	return staged
}

func (s *FlowService) evictFlowItem(ctx context.Context, lib core.Library, it core.Item) {
	if root, rel, ok := library.RootOf(lib.Paths, it.Path); ok {
		s.removeFlowFile(ctx, root, rel)
	}
	_ = s.store.Items().Delete(ctx, it.ID)
}

// promoteFlowItem moves a temporary _flows/ track into the permanent library
// layout (<Artist>/<Album>/<Title>.<ext>), clears Temporary, and adds it to
// the user's personal music library.
func (s *FlowService) promoteFlowItem(ctx context.Context, u *core.User, it core.Item) (core.Item, error) {
	lib, err := s.store.Libraries().Get(ctx, it.LibraryID)
	if err == nil && len(lib.Paths) > 0 && strings.Contains(it.Path, "/"+flowStageDirName+"/") {
		if root, oldRel, ok := library.RootOf(lib.Paths, it.Path); ok {
			artistDir := music.SanitizeSegment(firstNonEmptySlice(it.Artists), "Unknown Artist")
			albumDir := music.SanitizeSegment(it.Album, "_Singles")
			ext := strings.ToLower(path.Ext(oldRel))
			if ext == "" {
				ext = ".flac"
			}
			base := music.SanitizeSegment(it.Name, "track")
			newRel := path.Join(artistDir, albumDir, base+ext)
			if raw, rerr := s.readFlowFile(ctx, root, oldRel); rerr == nil && len(raw) > 0 {
				if werr := s.writeFlowFile(ctx, root, newRel, raw); werr == nil {
					s.removeFlowFile(ctx, root, oldRel)
					newFull := path.Join(root, newRel)
					it.Path = newFull
					if srcs, serr := s.store.MediaSources().ListForItem(ctx, it.ID); serr == nil && len(srcs) > 0 {
						srcs[0].Path = newFull
						_ = s.store.MediaSources().Replace(ctx, it.ID, srcs)
					}
				}
			}
		}
	}
	it.Temporary = false
	if err := s.store.Items().Upsert(ctx, it); err != nil {
		return it, err
	}
	entry := core.UserLibraryEntry{
		UserID:  u.ID,
		ItemID:  it.ID,
		Kind:    it.Kind,
		AddedAt: time.Now().UTC(),
	}
	_ = s.store.UserLibrary().Add(ctx, &entry)
	return it, nil
}

func firstNonEmptySlice(xs []string) string {
	for _, x := range xs {
		if s := strings.TrimSpace(x); s != "" {
			return s
		}
	}
	return ""
}

func (s *FlowService) readFlowFile(ctx context.Context, root, rel string) ([]byte, error) {
	if s.storages != nil {
		st, err := s.storages.Open(ctx, root)
		if err != nil {
			return nil, err
		}
		defer st.Close()
		rc, err := st.Open(ctx, rel)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		return io.ReadAll(io.LimitReader(rc, flowMaxTrackBytes+1))
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return nil, err
	}
	defer func() { _ = osRoot.Close() }()
	return osRoot.ReadFile(filepath.FromSlash(rel))
}

func (s *FlowService) writeFlowFile(ctx context.Context, root, rel string, data []byte) error {
	if s.storages != nil {
		st, err := s.storages.Open(ctx, root)
		if err != nil {
			return err
		}
		defer st.Close()
		tmp := rel + ".part"
		w, err := st.Create(ctx, tmp)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			_ = w.Close()
			_ = st.Remove(ctx, tmp)
			return err
		}
		if err := w.Close(); err != nil {
			_ = st.Remove(ctx, tmp)
			return err
		}
		if err := st.Rename(ctx, tmp, rel); err != nil {
			_ = st.Remove(ctx, tmp)
			return err
		}
		return nil
	}
	full := filepath.FromSlash(path.Join(root, rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	tmp := full + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, full)
}

func (s *FlowService) removeFlowFile(ctx context.Context, root, rel string) {
	if s.storages != nil {
		if st, err := s.storages.Open(ctx, root); err == nil {
			defer st.Close()
			_ = st.Remove(ctx, rel)
		}
		return
	}
	if osRoot, err := os.OpenRoot(filepath.FromSlash(root)); err == nil {
		defer func() { _ = osRoot.Close() }()
		_ = osRoot.Remove(filepath.FromSlash(rel))
	}
}

// DiscoverFlowCandidates returns fresh online track candidates matching a Flow
// seed (artist, genre, mood, or general charts) for _flows/ offline staging.
func (s *MusicDiscoverService) DiscoverFlowCandidates(ctx context.Context, u *core.User, seedKind core.FlowSeedKind, seedValue string, limit int) []*musicv1.OnlineMusicTrack {
	if limit <= 0 {
		limit = 10
	}
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: *u})
	q := strings.TrimSpace(seedValue)
	if q != "" {
		resp, err := s.SearchOnlineMusic(uctx, musicv1.SearchOnlineMusicRequest_builder{
			Query: proto.String(q),
		}.Build())
		if err == nil && len(resp.GetTracks()) > 0 {
			tracks := resp.GetTracks()
			if len(tracks) > limit {
				tracks = tracks[:limit]
			}
			return tracks
		}
	}
	// Fallback: pull from the first available online music catalog chart.
	cats, err := s.ListMusicCatalogs(uctx, &musicv1.ListMusicCatalogsRequest{})
	if err != nil || len(cats.GetCatalogs()) == 0 {
		return nil
	}
	first := cats.GetCatalogs()[0]
	browsed, err := s.BrowseMusicCatalog(uctx, musicv1.BrowseMusicCatalogRequest_builder{
		PluginId:  proto.String(first.GetPluginId()),
		CatalogId: proto.String(first.GetId()),
		Page:      proto.Int32(1),
	}.Build())
	if err != nil {
		return nil
	}
	_ = seedKind
	tracks := browsed.GetTracks()
	if len(tracks) > limit {
		tracks = tracks[:limit]
	}
	return tracks
}

// DownloadFlowTrackBytes resolves and downloads an online candidate's audio
// bytes within maxBytes using the caller's linked account credentials and
// SSRF-safe transport.
func (s *MusicDiscoverService) DownloadFlowTrackBytes(ctx context.Context, u *core.User, tr *musicv1.OnlineMusicTrack, maxBytes int64) ([]byte, string, error) {
	if tr == nil || maxBytes <= 0 {
		return nil, "", fmt.Errorf("invalid flow track or budget")
	}
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: *u})
	streamURL, _, _, _, hdrs, _, _ := s.resolveStreamURL(
		uctx,
		tr.GetPluginId(),
		tr.GetExternalIdKey(),
		tr.GetExternalId(),
		tr.GetTitle(),
		tr.GetArtist(),
		"high",
		tr.GetDurationMs(),
		true,
		false,
	)
	if streamURL == "" {
		return nil, "", fmt.Errorf("no stream url for %s", tr.GetTitle())
	}
	dctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return nil, "", err
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, "", fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(raw)) > maxBytes {
		return nil, "", fmt.Errorf("track exceeds remaining flow budget")
	}
	ext := detectAudioExt(resp.Header.Get("Content-Type"), streamURL, raw)
	return raw, ext, nil
}

func detectAudioExt(ct, rawURL string, data []byte) string {
	if len(data) >= 4 && string(data[:4]) == "fLaC" {
		return "flac"
	}
	if len(data) >= 4 && string(data[:4]) == "OggS" {
		return "ogg"
	}
	if len(data) >= 8 && string(data[4:8]) == "ftyp" {
		return "m4a"
	}
	lowCT := strings.ToLower(ct)
	switch {
	case strings.Contains(lowCT, "flac"):
		return "flac"
	case strings.Contains(lowCT, "mp4"), strings.Contains(lowCT, "m4a"), strings.Contains(lowCT, "aac"):
		return "m4a"
	case strings.Contains(lowCT, "ogg"), strings.Contains(lowCT, "opus"):
		return "ogg"
	case strings.Contains(lowCT, "mpeg"), strings.Contains(lowCT, "mp3"):
		return "mp3"
	}
	if ext := strings.TrimPrefix(strings.ToLower(path.Ext(strings.SplitN(rawURL, "?", 2)[0])), "."); ext == "flac" || ext == "mp3" || ext == "m4a" || ext == "ogg" || ext == "opus" {
		return ext
	}
	return "mp3"
}
