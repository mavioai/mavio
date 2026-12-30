package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/music"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/media/probe"
	"github.com/mavioai/mavio/libs/metadata"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

func canAccessMusicLibrary(u *core.User, libID core.ID) bool {
	if u == nil {
		return false
	}
	if u.IsAdmin() {
		return true
	}
	access := u.EffectiveAccess()
	if access.Libraries == nil {
		return true
	}
	return slices.Contains(access.Libraries, libID)
}

func canArchiveToLibrary(u *core.User, libID core.ID) bool {
	if u == nil || u.Disabled {
		return false
	}
	if u.Kind == core.UserManaged || u.Restriction != core.RestrictionNone {
		return false
	}
	if !canAccessMusicLibrary(u, libID) {
		return false
	}
	return u.IsAdmin() || u.Policy.ArchiveMusic
}

// JobMusicArchive is the background job kind queued by ArchiveOnlineMusic.
const JobMusicArchive = music.JobArchive

// ArchiveOnlineMusic queues one or more streaming tracks (from a track, album,
// or playlist) into the user's local/cloud Music library as monitored items
// backed by a background music.archive archival job.
func (s *MusicDiscoverService) ArchiveOnlineMusic(ctx context.Context, req *musicv1.ArchiveOnlineMusicRequest) (*musicv1.ArchiveOnlineMusicResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "music library storage is unavailable")
	}

	// Determine target library: explicit request > user's saved default preference > first Music library.
	wantLibID := strings.TrimSpace(req.GetLibraryId())
	if wantLibID == "" {
		if dp, derr := s.store.DisplayPreferences().Get(ctx, p.User.ID, musicPrefsClient, musicPrefsView); derr == nil {
			wantLibID = strings.TrimSpace(dp.Values["archive_library_id"])
		}
	}
	var targetLib *core.Library
	var matchedWant bool
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	for i := range libs {
		if libs[i].Kind != core.LibraryMusic {
			continue
		}
		if wantLibID != "" && libs[i].ID.String() == wantLibID {
			matchedWant = true
			if !canArchiveToLibrary(&p.User, libs[i].ID) {
				return nil, connect.NewError(connect.CodePermissionDenied, "not permitted to archive into this music library")
			}
			targetLib = &libs[i]
			break
		}
		if targetLib == nil && canArchiveToLibrary(&p.User, libs[i].ID) {
			targetLib = &libs[i]
		}
	}
	if wantLibID != "" && !matchedWant {
		return nil, connect.NewError(connect.CodeNotFound, "requested music library not found")
	}
	if targetLib == nil {
		// Distinguish "no music libraries exist" from "user lacks permission".
		for i := range libs {
			if libs[i].Kind == core.LibraryMusic {
				return nil, connect.NewError(connect.CodePermissionDenied, "not permitted to archive into music libraries")
			}
		}
		return musicv1.ArchiveOnlineMusicResponse_builder{
			QueuedCount:       proto.Int32(0),
			AlreadyLocalCount: proto.Int32(0),
			StatusMessage:     proto.String("no_music_library"),
		}.Build(), nil
	}

	tracks := req.GetTracks()
	if len(tracks) == 0 && strings.TrimSpace(req.GetTitle()) != "" {
		tracks = []*musicv1.OnlineMusicTrack{
			musicv1.OnlineMusicTrack_builder{
				Title:  proto.String(req.GetTitle()),
				Artist: proto.String(req.GetArtist()),
			}.Build(),
		}
	}

	// Single batch O(1) lookup against the cached canonical matcher.
	s.annotateLocalMatches(ctx, tracks)

	// Deduplicate against already-queued virtual monitored tracks in targetLib.
	existingVirtual := map[string]core.ID{}
	if vpage, qerr := s.store.Items().Query(ctx, core.ItemQuery{
		Kinds:      []core.ItemKind{core.KindTrack},
		LibraryIDs: []core.ID{targetLib.ID},
		Limit:      core.MaxPageSize,
	}); qerr == nil {
		for _, it := range vpage.Items {
			if !it.Virtual {
				continue
			}
			tk := music.NormalizeKey(it.Name)
			if tk == "" {
				continue
			}
			ak := ""
			if len(it.Artists) > 0 {
				ak = music.NormalizeKey(music.FirstArtist(it.Artists[0]))
			}
			existingVirtual[tk+"|"+ak] = it.ID
		}
	}

	var (
		queued       int32
		alreadyLocal int32
		reqIDs       []string
		now          = time.Now().UTC()
		archiveKind  = strings.TrimSpace(req.GetKind())
	)
	for i, tr := range tracks {
		tTitle := strings.TrimSpace(tr.GetTitle())
		tArtist := strings.TrimSpace(tr.GetArtist())
		if tTitle == "" {
			continue
		}
		if tr.GetLocalItemId() != "" {
			alreadyLocal++
			continue
		}

		vKey := music.NormalizeKey(tTitle) + "|" + music.NormalizeKey(music.FirstArtist(tArtist))
		itemID, alreadyVirtual := existingVirtual[vKey]
		if !alreadyVirtual {
			itemID = core.NewID()
			extIDs := map[core.Provider]string{}
			if k, v := strings.TrimSpace(tr.GetExternalIdKey()), strings.TrimSpace(tr.GetExternalId()); k != "" && v != "" {
				extIDs[core.Provider(k)] = v
			}
			it := core.Item{
				ID:             itemID,
				LibraryID:      targetLib.ID,
				Kind:           core.KindTrack,
				Name:           tTitle,
				Artists:        nonEmptyStrings(tArtist),
				Album:          strings.TrimSpace(tr.GetAlbum()),
				ProductionYear: int(tr.GetYear()),
				Runtime:        time.Duration(tr.GetDurationMs()) * time.Millisecond,
				ExternalIDs:    extIDs,
				Virtual:        true,
				Monitored:      true,
				DateAdded:      now,
			}
			if err := s.store.Items().Upsert(ctx, it); err != nil {
				continue
			}
			existingVirtual[vKey] = itemID
		}
		_ = s.store.UserLibrary().Add(ctx, &core.UserLibraryEntry{
			UserID:  p.User.ID,
			ItemID:  itemID,
			Kind:    core.KindTrack,
			Pinned:  true,
			AddedAt: now,
		})
		trackNum := 0
		if strings.EqualFold(archiveKind, "album") {
			trackNum = i + 1
		}
		payload, _ := json.Marshal(music.ArchivePayload{
			UserID:        p.User.ID.String(),
			ItemID:        itemID.String(),
			LibraryID:     targetLib.ID.String(),
			ArchiveKind:   archiveKind,
			PluginID:      tr.GetPluginId(),
			ExternalIDKey: tr.GetExternalIdKey(),
			ExternalID:    tr.GetExternalId(),
			Title:         tTitle,
			Artist:        tArtist,
			Album:         tr.GetAlbum(),
			CoverURL:      tr.GetCoverUrl(),
			TrackNumber:   trackNum,
			Year:          int(tr.GetYear()),
			DurationMs:    tr.GetDurationMs(),
		})
		dedupeKey := JobMusicArchive + ":" + targetLib.ID.String() + ":" + vKey
		_, _ = s.store.Jobs().Enqueue(ctx, &core.Job{
			ID:          core.NewID(),
			Kind:        JobMusicArchive,
			UniqueKey:   dedupeKey,
			Payload:     payload,
			State:       core.JobPending,
			MaxAttempts: 3,
			RunAt:       now,
			CreatedAt:   now,
		})
		queued++
		reqIDs = append(reqIDs, itemID.String())
	}

	if queued > 0 {
		s.mu.Lock()
		notify := s.notifyJob
		s.mu.Unlock()
		if notify != nil {
			notify()
		}
	}

	return musicv1.ArchiveOnlineMusicResponse_builder{
		QueuedCount:       proto.Int32(queued),
		AlreadyLocalCount: proto.Int32(alreadyLocal),
		StatusMessage:     proto.String("queued"),
		RequestIds:        reqIDs,
	}.Build(), nil
}

// RunArchiveJob executes a queued music.archive background job via the domain
// music.Archiver (reusing stream cache, verifying duration, embedding lofty
// tags, writing .lrc and cover sidecars, supporting local + rclone storage,
// and queuing media.probe).
func (s *MusicDiscoverService) RunArchiveJob(ctx context.Context, job core.Job) error {
	var payload music.ArchivePayload
	if json.Unmarshal(job.Payload, &payload) == nil && payload.UserID != "" {
		if uid, err := core.ParseID(payload.UserID); err == nil && !uid.IsZero() {
			u := core.User{ID: uid}
			if s.store != nil {
				if loaded, uerr := s.store.Users().Get(ctx, uid); uerr == nil {
					u = loaded
				}
			}
			ctx = auth.WithPrincipal(ctx, auth.Principal{User: u})
		}
	}
	arch := &music.Archiver{
		Store:         s.store,
		Storages:      s.storages,
		HTTPClient:    s.httpClient,
		Matcher:       s.matcher,
		LookupCache:   s.lookupArchivedCache,
		ResolveStream: s.resolveArchiveStream,
		WithPluginCtx: withStreamPlugin,
		StreamHeaders: s.headersForStreamURL,
		LookupLyrics:  s.lookupArchiveLyricsLRC,
		ProbeDuration: probeAudioBytesDuration,
		WakeProbe:     s.wakeProbe,
	}
	return arch.Run(ctx, job)
}

func probeAudioBytesDuration(ctx context.Context, ext string, data []byte) (time.Duration, bool) {
	if tags, err := metadata.ReadAudioTags(ctx, "track"+ext, data); err == nil && tags.DurationMS > 0 {
		return time.Duration(tags.DurationMS) * time.Millisecond, true
	}
	tmp, err := os.CreateTemp("", "mavio-archive-probe-*"+ext)
	if err != nil {
		return 0, false
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return 0, false
	}
	if err := tmp.Close(); err != nil {
		return 0, false
	}
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := (&probe.Prober{FFprobe: "ffprobe"}).Probe(pctx, probe.Request{Path: name, Audio: true})
	if err != nil || res.Source.Duration <= 0 {
		return 0, false
	}
	return res.Source.Duration, true
}

func (s *MusicDiscoverService) lookupArchivedCache(pluginID, extKey, extID string) (string, string, bool) {
	s.mu.Lock()
	cache := s.cache
	s.mu.Unlock()
	if cache == nil || pluginID == "" || extID == "" {
		return "", "", false
	}
	// Only reuse lossless cached streams for archival so previously streamed
	// low-bitrate previews/standard streams never downgrade archived library files.
	key := musicCacheKey(pluginID, extKey, extID, "lossless")
	if key == "" {
		return "", "", false
	}
	if p, meta, ok := cache.Lookup(key); ok {
		return p, meta.ContentType, true
	}
	return "", "", false
}

func (s *MusicDiscoverService) resolveArchiveStream(ctx context.Context, p music.ArchivePayload) (string, map[string]string, string, error) {
	u, _, _, _, hdrs, rescuedID, _ := s.resolveStreamURL(
		ctx,
		p.PluginID,
		p.ExternalIDKey,
		p.ExternalID,
		p.Title,
		p.Artist,
		"lossless",
		p.DurationMs,
		true,
		false,
	)
	if u == "" {
		return "", nil, "", errors.New("no playable stream resolved")
	}
	eff := p.PluginID
	if rescuedID != "" {
		eff = rescuedID
	}
	return u, hdrs, eff, nil
}

func (s *MusicDiscoverService) lookupArchiveLyricsLRC(ctx context.Context, pluginID, extID, title, artist string) string {
	done, get := s.startOrGetLyrics(ctx, pluginID, extID, title, artist, 0)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		return ""
	case <-ctx.Done():
		return ""
	}
	lyr := get()
	if lyr == nil || len(lyr.GetLines()) == 0 {
		return ""
	}
	var b strings.Builder
	for _, ln := range lyr.GetLines() {
		txt := strings.TrimSpace(ln.GetText())
		if txt == "" {
			continue
		}
		if ln.GetStart() != nil {
			ms := ln.GetStart().AsDuration().Milliseconds()
			if ms < 0 {
				ms = 0
			}
			min := ms / 60000
			sec := (ms % 60000) / 1000
			cs := (ms % 1000) / 10
			if cues := ln.GetCues(); len(cues) > 0 {
				// Emit standard Enhanced LRC (<mm:ss.xx>word) so word-level karaoke timing survives archival.
				// WordCue offsets are UTF-16 code units (matching libs/metadata/lyrics_extended.go).
				u16 := utf16.Encode([]rune(txt))
				fmt.Fprintf(&b, "[%02d:%02d.%02d]", min, sec, cs)
				cursor := 0
				for _, cue := range cues {
					pos := max(int(cue.GetPosition()), cursor)
					end := int(cue.GetEndPosition())
					if pos > len(u16) {
						break
					}
					if end <= pos || end > len(u16) {
						end = len(u16)
					}
					if pos > cursor {
						b.WriteString(string(utf16.Decode(u16[cursor:pos])))
					}
					seg := string(utf16.Decode(u16[pos:end]))
					if cue.GetStart() != nil {
						wms := max(cue.GetStart().AsDuration().Milliseconds(), 0)
						fmt.Fprintf(&b, "<%02d:%02d.%02d>%s", wms/60000, (wms%60000)/1000, (wms%1000)/10, seg)
					} else {
						b.WriteString(seg)
					}
					cursor = end
				}
				if cursor < len(u16) {
					b.WriteString(string(utf16.Decode(u16[cursor:])))
				}
				if last := cues[len(cues)-1]; last.GetEnd() != nil {
					ems := max(last.GetEnd().AsDuration().Milliseconds(), 0)
					var sms int64
					if last.GetStart() != nil {
						sms = max(last.GetStart().AsDuration().Milliseconds(), 0)
					}
					if ems >= sms {
						fmt.Fprintf(&b, "<%02d:%02d.%02d>", ems/60000, (ems%60000)/1000, (ems%1000)/10)
					}
				}
				b.WriteByte('\n')
			} else {
				fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", min, sec, cs, txt)
			}
			if tr := strings.TrimSpace(ln.GetTranslation()); tr != "" && tr != "//" {
				fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", min, sec, cs, tr)
			}
		} else {
			b.WriteString(txt)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// ListArchiveJobs returns recent music.archive background jobs for UI progress
// display and retry controls. Non-administrators only see their own jobs.
func (s *MusicDiscoverService) ListArchiveJobs(ctx context.Context, req *musicv1.ListArchiveJobsRequest) (*musicv1.ListArchiveJobsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return &musicv1.ListArchiveJobsResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	queryLimit := limit
	if !p.User.IsAdmin() {
		queryLimit = min(limit*4, 200)
	}
	page, err := s.store.Jobs().List(ctx, core.JobQuery{
		Kinds: []string{JobMusicArchive},
		Limit: queryLimit,
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	uidStr := p.User.ID.String()
	out := make([]*musicv1.ArchiveJobStatus, 0, min(len(page.Items), limit))
	for _, j := range page.Items {
		if !p.User.IsAdmin() {
			var pl music.ArchivePayload
			if json.Unmarshal(j.Payload, &pl) != nil || pl.UserID != uidStr {
				continue
			}
		}
		out = append(out, archiveJobToProto(j))
		if len(out) >= limit {
			break
		}
	}
	return musicv1.ListArchiveJobsResponse_builder{Jobs: out}.Build(), nil
}

// RetryArchiveJob re-queues a failed music.archive job immediately.
func (s *MusicDiscoverService) RetryArchiveJob(ctx context.Context, req *musicv1.RetryArchiveJobRequest) (*musicv1.RetryArchiveJobResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if s.store == nil {
		return nil, connect.Errorf(connect.CodeFailedPrecondition, "music library storage is unavailable")
	}
	jobID, err := core.ParseID(req.GetJobId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	page, err := s.store.Jobs().List(ctx, core.JobQuery{IDs: []core.ID{jobID}, Limit: 1})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if len(page.Items) == 0 || page.Items[0].Kind != JobMusicArchive {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	orig := page.Items[0]
	if !p.User.IsAdmin() {
		var pl music.ArchivePayload
		if json.Unmarshal(orig.Payload, &pl) != nil || pl.UserID != p.User.ID.String() {
			return nil, connect.NewError(connect.CodePermissionDenied, "cannot retry another user's archive job")
		}
	}
	now := time.Now().UTC()
	next := core.Job{
		ID:          core.NewID(),
		Kind:        JobMusicArchive,
		UniqueKey:   orig.UniqueKey,
		Payload:     orig.Payload,
		State:       core.JobPending,
		MaxAttempts: 3,
		RunAt:       now,
		CreatedAt:   now,
	}
	if _, err := s.store.Jobs().Enqueue(ctx, &next); err != nil {
		return nil, connectError(ctx, err)
	}
	s.mu.Lock()
	notify := s.notifyJob
	s.mu.Unlock()
	if notify != nil {
		notify()
	}
	return musicv1.RetryArchiveJobResponse_builder{Job: archiveJobToProto(next)}.Build(), nil
}

func archiveJobToProto(j core.Job) *musicv1.ArchiveJobStatus {
	var p music.ArchivePayload
	_ = json.Unmarshal(j.Payload, &p)
	b := musicv1.ArchiveJobStatus_builder{
		JobId:       proto.String(j.ID.String()),
		ItemId:      proto.String(p.ItemID),
		Title:       proto.String(p.Title),
		Artist:      proto.String(p.Artist),
		Album:       proto.String(p.Album),
		PluginId:    proto.String(p.PluginID),
		State:       proto.String(string(j.State)),
		LastError:   proto.String(j.LastError),
		Attempts:    proto.Int32(int32(j.Attempts)),
		MaxAttempts: proto.Int32(int32(j.MaxAttempts)),
		CreatedAt:   timestamppb.New(j.CreatedAt),
	}
	if j.FinishedAt != nil && !j.FinishedAt.IsZero() {
		b.FinishedAt = timestamppb.New(*j.FinishedAt)
	}
	return b.Build()
}
