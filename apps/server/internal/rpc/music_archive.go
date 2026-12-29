package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/music"
	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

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
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	for i := range libs {
		if libs[i].Kind != core.LibraryMusic {
			continue
		}
		if wantLibID != "" && libs[i].ID.String() == wantLibID {
			targetLib = &libs[i]
			break
		}
		if targetLib == nil {
			targetLib = &libs[i]
		}
	}
	if targetLib == nil {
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
		dedupeKey := JobMusicArchive + ":" + vKey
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
// music.Archiver (reusing stream cache, embedding lofty tags, writing .lrc
// sidecars, supporting local + rclone storage, and queuing media.probe).
func (s *MusicDiscoverService) RunArchiveJob(ctx context.Context, job core.Job) error {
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
		WakeProbe:     s.wakeProbe,
	}
	return arch.Run(ctx, job)
}

func (s *MusicDiscoverService) lookupArchivedCache(pluginID, extKey, extID string) (string, string, bool) {
	s.mu.Lock()
	cache := s.cache
	s.mu.Unlock()
	if cache == nil || pluginID == "" || extID == "" {
		return "", "", false
	}
	for _, qual := range []string{"lossless", "high", "standard"} {
		key := musicCacheKey(pluginID, extKey, extID, qual)
		if key == "" {
			continue
		}
		if p, meta, ok := cache.Lookup(key); ok {
			return p, meta.ContentType, true
		}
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
	done, get := s.startOrGetLyrics(ctx, pluginID, extID, title, artist)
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
			fmt.Fprintf(&b, "[%02d:%02d.%02d]%s\n", min, sec, cs, txt)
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
// display and retry controls.
func (s *MusicDiscoverService) ListArchiveJobs(ctx context.Context, req *musicv1.ListArchiveJobsRequest) (*musicv1.ListArchiveJobsResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	if s.store == nil {
		return &musicv1.ListArchiveJobsResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	page, err := s.store.Jobs().List(ctx, core.JobQuery{
		Kinds: []string{JobMusicArchive},
		Limit: limit,
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*musicv1.ArchiveJobStatus, 0, len(page.Items))
	for _, j := range page.Items {
		out = append(out, archiveJobToProto(j))
	}
	return musicv1.ListArchiveJobsResponse_builder{Jobs: out}.Build(), nil
}

// RetryArchiveJob re-queues a failed music.archive job immediately.
func (s *MusicDiscoverService) RetryArchiveJob(ctx context.Context, req *musicv1.RetryArchiveJobRequest) (*musicv1.RetryArchiveJobResponse, error) {
	if _, err := principal(ctx); err != nil {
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
