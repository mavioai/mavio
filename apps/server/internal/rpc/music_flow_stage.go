package rpc

import (
	"context"
	"encoding/json"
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
	"github.com/mavioai/mavio/libs/metadata"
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

// listFlowTemporaryTracks paginates through the entire target library to locate
// all temporary tracks staged under _flows/<flow-id>/, avoiding any 500-item cutoff.
func (s *FlowService) listFlowTemporaryTracks(ctx context.Context, libID, flowID core.ID) []core.Item {
	prefix := flowDirPrefix(flowID)
	var out []core.Item
	for offset := 0; ; offset += core.MaxPageSize {
		page, err := s.store.Items().Query(ctx, core.ItemQuery{
			LibraryIDs: []core.ID{libID},
			Kinds:      []core.ItemKind{core.KindTrack},
			Limit:      core.MaxPageSize,
			Offset:     offset,
		})
		if err != nil {
			return out
		}
		for _, it := range page.Items {
			if it.Temporary && strings.Contains(it.Path, prefix) {
				out = append(out, it)
			}
		}
		if len(page.Items) < core.MaxPageSize {
			break
		}
	}
	return out
}

// cleanupFlowStaging removes all temporary files, empty staging folder, and
// temporary items staged for a deleted Flow. When LibraryID is unset, it scans
// every music library so multi-library setups never leave orphaned _flows/ dirs.
func (s *FlowService) cleanupFlowStaging(ctx context.Context, _ *core.User, fc core.FlowConfig) {
	var targets []core.Library
	if !fc.LibraryID.IsZero() {
		if got, err := s.store.Libraries().Get(ctx, fc.LibraryID); err == nil && got.Kind == core.LibraryMusic && len(got.Paths) > 0 {
			targets = append(targets, got)
		}
	}
	if len(targets) == 0 {
		if libs, err := s.store.Libraries().List(ctx); err == nil {
			for _, l := range libs {
				if l.Kind == core.LibraryMusic && len(l.Paths) > 0 {
					targets = append(targets, l)
				}
			}
		}
	}
	for _, lib := range targets {
		tracks := s.listFlowTemporaryTracks(ctx, lib.ID, fc.ID)
		for _, it := range tracks {
			s.evictFlowItem(ctx, lib, it)
		}
		if len(lib.Paths) > 0 {
			s.removeFlowFile(ctx, lib.Paths[0], path.Join(flowStageDirName, fc.ID.String()))
		}
	}
}

// ensureFlowIgnoreFile writes an empty _flows/.ignore marker so Mavio's
// library Scanner (dotignore.go) ignores the _flows staging directory and
// never treats "_flows" as an Artist or <flow-id> as an Album.
func (s *FlowService) ensureFlowIgnoreFile(ctx context.Context, root string) {
	rel := path.Join(flowStageDirName, ".ignore")
	if s.flowFileExists(ctx, root, rel) {
		return
	}
	_ = s.writeFlowFile(ctx, root, rel, []byte("# Managed by Mavio Flows temporary staging\n*\n"))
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
	tempTracks := s.listFlowTemporaryTracks(ctx, lib.ID, fc.ID)

	// 1. Auto-promote favorited temporary tracks; evict unloved prior-rotation tracks.
	for _, it := range tempTracks {
		ud, _ := s.store.UserData().Get(ctx, u.ID, it.ID)
		if ud.Favorite {
			if promoted, perr := s.promoteFlowItem(ctx, u, it); perr == nil {
				slog.InfoContext(ctx, "auto-promoted favorited flow track", "flow", fc.ID, "item", promoted.ID, "path", promoted.Path)
				continue
			} else {
				slog.WarnContext(ctx, "auto-promote favorited flow track failed, keeping temporary", "flow", fc.ID, "item", it.ID, "err", perr)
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
	s.ensureFlowIgnoreFile(ctx, root)

	var scanGen int64
	if sf, serr := s.store.Scans().Folder(ctx, lib.ID, root); serr == nil {
		scanGen = sf.Generation
	}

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
			ID:             core.NewID(),
			LibraryID:      lib.ID,
			Kind:           core.KindTrack,
			Name:           strings.TrimSpace(cand.GetTitle()),
			SortName:       strings.ToLower(strings.TrimSpace(cand.GetTitle())),
			Album:          strings.TrimSpace(cand.GetAlbum()),
			Artists:        artists,
			Path:           fullPath,
			Runtime:        time.Duration(cand.GetDurationMs()) * time.Millisecond,
			Temporary:      true,
			ScanGeneration: scanGen,
			DateAdded:      now,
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
		// Stage external cover artwork beside the temporary audio file so both
		// staged previews and promoted permanent tracks retain artwork.
		if coverURL := strings.TrimSpace(cand.GetCoverUrl()); coverURL != "" {
			if coverData, coverExt := s.discover.DownloadFlowCoverBytes(ctx, coverURL); len(coverData) > 0 && coverExt != "" {
				coverRel := path.Join(flowStageDirName, fc.ID.String(), baseName+coverExt)
				if s.writeFlowFile(ctx, root, coverRel, coverData) == nil {
					_ = s.store.Images().Replace(ctx, it.ID, []core.Image{{
						ID:      core.NewID(),
						OwnerID: it.ID,
						Kind:    core.ImagePrimary,
						Path:    path.Join(root, coverRel),
					}})
				}
			}
		}
		usedBytes += int64(len(raw))
		staged = append(staged, it)
	}
	return staged
}

func (s *FlowService) evictFlowItem(ctx context.Context, lib core.Library, it core.Item) {
	if imgs, err := s.store.Images().ListForOwner(ctx, it.ID); err == nil {
		for _, img := range imgs {
			if strings.Contains(img.Path, "/"+flowStageDirName+"/") {
				if root, rel, ok := library.RootOf(lib.Paths, img.Path); ok {
					s.removeFlowFile(ctx, root, rel)
				}
			}
		}
	}
	if root, rel, ok := library.RootOf(lib.Paths, it.Path); ok {
		s.removeFlowFile(ctx, root, rel)
	}
	_ = s.store.Items().Delete(ctx, it.ID)
}

// promoteFlowItem moves a temporary _flows/ track into the permanent library
// layout (<Artist>/<Album>/<Title>.<ext>) without clobbering existing files,
// writes embedded audio tags, ensures Artist/Album hierarchy, persists cover
// art, queues a media.probe job, clears Temporary, and adds it to the user's
// personal music library. Any I/O error fails loudly so Temporary is preserved.
func (s *FlowService) promoteFlowItem(ctx context.Context, u *core.User, it core.Item) (core.Item, error) {
	lib, err := s.store.Libraries().Get(ctx, it.LibraryID)
	if err != nil {
		return it, fmt.Errorf("load flow track library: %w", err)
	}
	var (
		albumID       core.ID
		coverFullPath string
	)
	if len(lib.Paths) > 0 && strings.Contains(it.Path, "/"+flowStageDirName+"/") {
		root, oldRel, ok := library.RootOf(lib.Paths, it.Path)
		if !ok {
			return it, fmt.Errorf("staged track path %q outside library roots", it.Path)
		}
		raw, rerr := s.readFlowFile(ctx, root, oldRel)
		if rerr != nil {
			return it, fmt.Errorf("read staged track %q: %w", oldRel, rerr)
		}
		if len(raw) == 0 {
			return it, fmt.Errorf("staged track %q is empty", oldRel)
		}
		artistName := firstNonEmptySlice(it.Artists)
		artistDir := music.SanitizeSegment(artistName, "Unknown Artist")
		albumDir := music.SanitizeSegment(it.Album, "_Singles")
		ext := strings.ToLower(path.Ext(oldRel))
		if ext == "" {
			ext = ".flac"
		}
		base := music.SanitizeSegment(it.Name, "track")
		newRel := s.uniqueFlowTargetRel(ctx, root, artistDir, albumDir, base, ext)

		// Best-effort embedded metadata tags so future scans recognize the promoted track cleanly.
		if tagged, terr := metadata.WriteAudioTags(ctx, path.Base(newRel), raw, metadata.AudioTagPatch{
			Title:  &it.Name,
			Artist: &artistName,
			Album:  &it.Album,
		}); terr == nil && len(tagged) > 0 {
			raw = tagged
		}
		if werr := s.writeFlowFile(ctx, root, newRel, raw); werr != nil {
			return it, fmt.Errorf("write promoted track %q: %w", newRel, werr)
		}
		// Migrate staged sidecar cover artwork first (online CDN audio streams
		// rarely carry embedded pictures), falling back to embedded audio cover.
		var (
			coverData    []byte
			coverExt     string
			stagedCovRel string
		)
		if existingImgs, ierr := s.store.Images().ListForOwner(ctx, it.ID); ierr == nil {
			for _, img := range existingImgs {
				if img.Kind == core.ImagePrimary && strings.Contains(img.Path, "/"+flowStageDirName+"/") {
					if cRoot, cRel, cok := library.RootOf(lib.Paths, img.Path); cok && cRoot == root {
						if b, rerr := s.readFlowFile(ctx, root, cRel); rerr == nil && len(b) > 0 {
							coverData = b
							coverExt = strings.ToLower(path.Ext(cRel))
							if coverExt == "" {
								coverExt = ".jpg"
							}
							stagedCovRel = cRel
							break
						}
					}
				}
			}
		}
		if len(coverData) == 0 {
			if extracted, mime, hasCover, cerr := metadata.ExtractAudioCover(ctx, path.Base(newRel), raw); cerr == nil && hasCover && len(extracted) > 0 {
				coverData = extracted
				coverExt = ".jpg"
				if strings.Contains(strings.ToLower(mime), "png") {
					coverExt = ".png"
				} else if strings.Contains(strings.ToLower(mime), "webp") {
					coverExt = ".webp"
				}
			}
		}
		hasAlbum := strings.TrimSpace(it.Album) != ""
		if len(coverData) > 0 && coverExt != "" {
			coverRel := path.Join(artistDir, albumDir, "cover"+coverExt)
			if !hasAlbum {
				// Singles without an album live together under _Singles/; name each
				// sidecar cover after its track file so sibling singles never share artwork.
				coverRel = path.Join(artistDir, albumDir, strings.TrimSuffix(path.Base(newRel), ext)+coverExt)
			}
			if !hasAlbum || !s.flowFileExists(ctx, root, coverRel) {
				if s.writeFlowFile(ctx, root, coverRel, coverData) == nil {
					coverFullPath = path.Join(root, coverRel)
				}
			} else {
				coverFullPath = path.Join(root, coverRel)
			}
			if stagedCovRel != "" {
				s.removeFlowFile(ctx, root, stagedCovRel)
			}
		}

		s.removeFlowFile(ctx, root, oldRel)
		newFull := path.Join(root, newRel)
		it.Path = newFull

		var libGen int64
		if sf, serr := s.store.Scans().Folder(ctx, lib.ID, root); serr == nil && sf.Generation > 0 {
			libGen = sf.Generation
			if libGen > it.ScanGeneration {
				it.ScanGeneration = libGen
			}
		}
		parentID, parentIsAlbum := s.ensurePromotedAlbumHierarchy(ctx, lib.ID, root, artistDir, albumDir, artistName, it.Album, libGen)
		if !parentID.IsZero() {
			it.ParentID = parentID
			if parentIsAlbum {
				albumID = parentID
			}
		}
		if srcs, serr := s.store.MediaSources().ListForItem(ctx, it.ID); serr == nil && len(srcs) > 0 {
			srcs[0].Path = newFull
			srcs[0].Size = int64(len(raw))
			_ = s.store.MediaSources().Replace(ctx, it.ID, srcs)
		}
	}
	it.Temporary = false
	if err := s.store.Items().Upsert(ctx, it); err != nil {
		return it, err
	}
	if coverFullPath != "" {
		// Always update the track's primary image when replacing a staged _flows/ cover
		// (or when no cover existed yet).
		existingImgs, ierr := s.store.Images().ListForOwner(ctx, it.ID)
		needsUpdate := ierr != nil || len(existingImgs) == 0
		for _, img := range existingImgs {
			if strings.Contains(img.Path, "/"+flowStageDirName+"/") {
				needsUpdate = true
				break
			}
		}
		if needsUpdate {
			_ = s.store.Images().Replace(ctx, it.ID, []core.Image{{
				ID:      core.NewID(),
				OwnerID: it.ID,
				Kind:    core.ImagePrimary,
				Path:    coverFullPath,
			}})
		}
		if !albumID.IsZero() {
			if albImgs, aerr := s.store.Images().ListForOwner(ctx, albumID); aerr != nil || len(albImgs) == 0 {
				_ = s.store.Images().Replace(ctx, albumID, []core.Image{{
					ID:      core.NewID(),
					OwnerID: albumID,
					Kind:    core.ImagePrimary,
					Path:    coverFullPath,
				}})
			}
		}
	}
	now := time.Now().UTC()
	if probePayload, merr := json.Marshal(library.ProbePayload{ItemID: it.ID, LibraryID: lib.ID}); merr == nil {
		_, _ = s.store.Jobs().Enqueue(ctx, &core.Job{
			ID:          core.NewID(),
			Kind:        library.JobProbe,
			UniqueKey:   library.JobProbe + ":" + it.ID.String(),
			Payload:     probePayload,
			State:       core.JobPending,
			MaxAttempts: 3,
			RunAt:       now,
			CreatedAt:   now,
		})
	}
	entry := core.UserLibraryEntry{
		UserID:  u.ID,
		ItemID:  it.ID,
		Kind:    it.Kind,
		AddedAt: now,
	}
	_ = s.store.UserLibrary().Add(ctx, &entry)
	return it, nil
}

func (s *FlowService) ensurePromotedAlbumHierarchy(ctx context.Context, libID core.ID, root, artistDir, albumDir, artistName, albumName string, libGen int64) (core.ID, bool) {
	artistPath := path.Join(root, artistDir)
	albumPath := path.Join(root, artistDir, albumDir)
	now := time.Now().UTC()

	var artistID core.ID
	if existing, err := s.store.Items().GetByPath(ctx, libID, artistPath); err == nil {
		artistID = existing.ID
	} else {
		displayArtist := music.FirstArtist(artistName)
		if displayArtist == "" {
			displayArtist = artistDir
		}
		artistID = core.NewID()
		_ = s.store.Items().Upsert(ctx, core.Item{
			ID:             artistID,
			LibraryID:      libID,
			Kind:           core.KindMusicArtist,
			Name:           displayArtist,
			Path:           artistPath,
			ScanGeneration: libGen,
			DateAdded:      now,
		})
	}
	if strings.TrimSpace(albumName) == "" {
		return artistID, false
	}
	if existing, err := s.store.Items().GetByPath(ctx, libID, albumPath); err == nil {
		return existing.ID, true
	}
	albumID := core.NewID()
	var albumArtists []string
	if a := music.FirstArtist(artistName); a != "" {
		albumArtists = []string{a}
	}
	_ = s.store.Items().Upsert(ctx, core.Item{
		ID:             albumID,
		LibraryID:      libID,
		ParentID:       artistID,
		Kind:           core.KindMusicAlbum,
		Name:           strings.TrimSpace(albumName),
		AlbumArtists:   albumArtists,
		Path:           albumPath,
		ScanGeneration: libGen,
		DateAdded:      now,
	})
	return albumID, true
}

func (s *FlowService) uniqueFlowTargetRel(ctx context.Context, root, artistDir, albumDir, base, ext string) string {
	cand := path.Join(artistDir, albumDir, base+ext)
	if !s.flowFileExists(ctx, root, cand) {
		return cand
	}
	for n := 2; n <= 999; n++ {
		next := path.Join(artistDir, albumDir, fmt.Sprintf("%s (%d)%s", base, n, ext))
		if !s.flowFileExists(ctx, root, next) {
			return next
		}
	}
	return path.Join(artistDir, albumDir, base+"-"+core.NewID().String()[:8]+ext)
}

func (s *FlowService) flowFileExists(ctx context.Context, root, rel string) bool {
	if s.storages != nil {
		st, err := s.storages.Open(ctx, root)
		if err != nil {
			return false
		}
		defer st.Close()
		_, err = st.Stat(ctx, rel)
		return err == nil
	}
	osRoot, err := os.OpenRoot(filepath.FromSlash(root))
	if err != nil {
		return false
	}
	defer func() { _ = osRoot.Close() }()
	_, err = osRoot.Stat(filepath.FromSlash(rel))
	return err == nil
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
		if dir := path.Dir(rel); dir != "." && dir != "" {
			if err := st.MkdirAll(ctx, dir); err != nil {
				return err
			}
		}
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
	// Fallback: pull from the best matching online music catalog chart using
	// its raw catalog_id (not the composite pluginID:catalogID display ID).
	cats, err := s.ListMusicCatalogs(uctx, &musicv1.ListMusicCatalogsRequest{})
	if err != nil || len(cats.GetCatalogs()) == 0 {
		return nil
	}
	chosen := cats.GetCatalogs()[0]
	lowSeed := strings.ToLower(q)
	if lowSeed != "" {
		for _, c := range cats.GetCatalogs() {
			if strings.Contains(strings.ToLower(c.GetName()), lowSeed) || strings.Contains(strings.ToLower(c.GetCatalogId()), lowSeed) {
				chosen = c
				break
			}
		}
	}
	catID := chosen.GetCatalogId()
	if catID == "" {
		if _, after, ok := strings.Cut(chosen.GetId(), ":"); ok {
			catID = after
		} else {
			catID = chosen.GetId()
		}
	}
	browsed, err := s.BrowseMusicCatalog(uctx, musicv1.BrowseMusicCatalogRequest_builder{
		PluginId:  proto.String(chosen.GetPluginId()),
		CatalogId: proto.String(catID),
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
// bytes within maxBytes using the caller's linked account credentials, plugin
// proxy routing, dynamic stream headers, and SSRF-safe transport. Preview-only
// 30s clips are rejected so they never pollute offline Flow staging.
func (s *MusicDiscoverService) DownloadFlowTrackBytes(ctx context.Context, u *core.User, tr *musicv1.OnlineMusicTrack, maxBytes int64) ([]byte, string, error) {
	if tr == nil || maxBytes <= 0 {
		return nil, "", fmt.Errorf("invalid flow track or budget")
	}
	uctx := auth.WithPrincipal(ctx, auth.Principal{User: *u})
	streamURL, _, qual, _, hdrs, rescuedPlugin, _ := s.resolveStreamURL(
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
	if strings.EqualFold(qual, "preview") {
		return nil, "", fmt.Errorf("refusing 30s preview clip for flow staging: %s", tr.GetTitle())
	}
	effPlugin := tr.GetPluginId()
	if rescuedPlugin != "" {
		effPlugin = rescuedPlugin
	}
	dctx, cancel := context.WithTimeout(withStreamPlugin(uctx, effPlugin), 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(dctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return nil, "", err
	}
	for k, v := range s.headersForStreamURL(uctx, streamURL) {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
	}
	for k, v := range hdrs {
		if k != "" && v != "" {
			req.Header.Set(k, v)
		}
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

// DownloadFlowCoverBytes fetches cover artwork for a staged Flow track using
// the service's SSRF-protected HTTP client, resolving {size} URL templates.
func (s *MusicDiscoverService) DownloadFlowCoverBytes(ctx context.Context, rawURL string) ([]byte, string) {
	u := strings.ReplaceAll(strings.TrimSpace(rawURL), "{size}", "600")
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		return nil, ""
	}
	cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, ""
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, ""
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, ""
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil || len(data) < 64 {
		return nil, ""
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	switch {
	case strings.Contains(ct, "png"), len(data) >= 4 && string(data[:4]) == "\x89PNG":
		return data, ".png"
	case strings.Contains(ct, "webp"), len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return data, ".webp"
	case strings.Contains(ct, "jpeg"), strings.Contains(ct, "jpg"), len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8:
		return data, ".jpg"
	default:
		return nil, ""
	}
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
