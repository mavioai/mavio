package rpc

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/core"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
)

const (
	musicPrefsClient = "mavio-music"
	musicPrefsView   = "preferences"
)

func musicPrefsFromValues(vals map[string]string) *musicv1.MusicPreferences {
	priority := strings.TrimSpace(vals["source_priority"])
	switch priority {
	case "local_first", "quality_first", "streaming_first":
	default:
		priority = "local_first"
	}
	rescue := vals["cross_platform_rescue"] != "false"
	autoArchive := vals["auto_archive_liked"] == "true"
	return musicv1.MusicPreferences_builder{
		SourcePriority:      proto.String(priority),
		CrossPlatformRescue: proto.Bool(rescue),
		AutoArchiveLiked:    proto.Bool(autoArchive),
		ArchiveLibraryId:    proto.String(strings.TrimSpace(vals["archive_library_id"])),
	}.Build()
}

// GetMusicPreferences returns the caller's server-synced music routing and
// archival preferences (shared across Web, Apple, and Android clients).
func (s *MusicLibraryService) GetMusicPreferences(ctx context.Context, _ *musicv1.GetMusicPreferencesRequest) (*musicv1.GetMusicPreferencesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	dp, err := s.store.DisplayPreferences().Get(ctx, p.User.ID, musicPrefsClient, musicPrefsView)
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		return nil, connectError(ctx, err)
	}
	return musicv1.GetMusicPreferencesResponse_builder{
		Preferences: musicPrefsFromValues(dp.Values),
	}.Build(), nil
}

// UpdateMusicPreferences persists the caller's server-synced music preferences.
func (s *MusicLibraryService) UpdateMusicPreferences(ctx context.Context, req *musicv1.UpdateMusicPreferencesRequest) (*musicv1.UpdateMusicPreferencesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	in := req.GetPreferences()
	if in == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "preferences required")
	}
	priority := strings.TrimSpace(in.GetSourcePriority())
	switch priority {
	case "local_first", "quality_first", "streaming_first":
	default:
		priority = "local_first"
	}
	rescueStr := "false"
	if in.GetCrossPlatformRescue() {
		rescueStr = "true"
	}
	autoArchStr := "false"
	if in.GetAutoArchiveLiked() {
		autoArchStr = "true"
	}
	dp := core.DisplayPreferences{
		UserID: p.User.ID,
		Client: musicPrefsClient,
		View:   musicPrefsView,
		Values: map[string]string{
			"source_priority":       priority,
			"cross_platform_rescue": rescueStr,
			"auto_archive_liked":    autoArchStr,
			"archive_library_id":    strings.TrimSpace(in.GetArchiveLibraryId()),
		},
		UpdatedAt: time.Now().UTC(),
	}
	if err := s.store.DisplayPreferences().Put(ctx, &dp); err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.UpdateMusicPreferencesResponse_builder{
		Preferences: musicPrefsFromValues(dp.Values),
	}.Build(), nil
}

// GetMixedPlayQueue returns the caller's persisted cross-source (local +
// streaming) playback queue for device_id (or the most recently updated queue).
func (s *MusicLibraryService) GetMixedPlayQueue(ctx context.Context, req *musicv1.GetMixedPlayQueueRequest) (*musicv1.GetMixedPlayQueueResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var q core.PlayQueue
	if dev := strings.TrimSpace(req.GetDeviceId()); dev != "" {
		q, err = s.store.PlayQueues().Get(ctx, p.User.ID, dev)
	} else {
		q, err = s.store.PlayQueues().GetLatest(ctx, p.User.ID)
	}
	if errors.Is(err, core.ErrNotFound) {
		return &musicv1.GetMixedPlayQueueResponse{}, nil
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pb, err := s.mixedQueueToProto(ctx, &p.User, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.GetMixedPlayQueueResponse_builder{Queue: pb}.Build(), nil
}

// SaveMixedPlayQueue persists a mixed local/cloud + streaming playback queue
// across sessions and devices.
func (s *MusicLibraryService) SaveMixedPlayQueue(ctx context.Context, req *musicv1.SaveMixedPlayQueueRequest) (*musicv1.SaveMixedPlayQueueResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]core.QueueEntry, 0, len(req.GetEntries()))
	localIDs := make([]core.ID, 0, len(req.GetEntries()))
	for _, in := range req.GetEntries() {
		var qe core.QueueEntry
		qe.MediaType = core.NormalizeTrackMediaType(strings.TrimSpace(in.GetMediaType()))
		qe.MvID = strings.TrimSpace(in.GetMvId())
		if rawID := strings.TrimSpace(in.GetItemId()); rawID != "" {
			if id, perr := core.ParseID(rawID); perr == nil {
				qe.ItemID = id
				localIDs = append(localIDs, id)
			}
		}
		if ot := in.GetOnlineTrack(); ot != nil {
			qe.PluginID = strings.TrimSpace(ot.GetPluginId())
			qe.PluginName = strings.TrimSpace(ot.GetPluginName())
			qe.ExternalIDKey = strings.TrimSpace(ot.GetExternalIdKey())
			qe.ExternalID = strings.TrimSpace(ot.GetExternalId())
			qe.Title = strings.TrimSpace(ot.GetTitle())
			qe.Artist = strings.TrimSpace(ot.GetArtist())
			qe.ArtistID = strings.TrimSpace(ot.GetArtistId())
			qe.Album = strings.TrimSpace(ot.GetAlbum())
			qe.AlbumID = strings.TrimSpace(ot.GetAlbumId())
			qe.CoverURL = strings.TrimSpace(ot.GetCoverUrl())
			qe.DurationMs = ot.GetDurationMs()
			qe.LocalItemID = strings.TrimSpace(ot.GetLocalItemId())
			if qe.MvID == "" {
				qe.MvID = strings.TrimSpace(ot.GetMvId())
			}
			if ot.GetIsVideo() && strings.TrimSpace(in.GetMediaType()) == "" {
				qe.MediaType = core.TrackMediaTypeVideo
			}
		}
		if !qe.ItemID.IsZero() || (qe.PluginID != "" && qe.ExternalID != "") {
			entries = append(entries, qe)
		}
	}
	var pos time.Duration
	if req.HasPosition() {
		pos = req.GetPosition().AsDuration()
	}
	rep := core.RepeatMode(strings.TrimSpace(req.GetRepeatMode()))
	if !rep.Valid() {
		rep = core.RepeatOff
	}
	q := core.PlayQueue{
		UserID:       p.User.ID,
		DeviceID:     strings.TrimSpace(req.GetDeviceId()),
		ItemIDs:      localIDs,
		Entries:      entries,
		PlaybackMode: core.NormalizeQueuePlaybackMode(strings.TrimSpace(req.GetPlaybackMode())),
		CurrentIndex: int(req.GetCurrentIndex()),
		Position:     pos,
		Shuffle:      req.GetShuffle(),
		Repeat:       rep,
	}
	if err := s.store.PlayQueues().Put(ctx, &q); err != nil {
		return nil, connectError(ctx, err)
	}
	pb, err := s.mixedQueueToProto(ctx, &p.User, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.SaveMixedPlayQueueResponse_builder{Queue: pb}.Build(), nil
}

func (s *MusicLibraryService) mixedQueueToProto(ctx context.Context, u *core.User, q core.PlayQueue) (*musicv1.MixedPlayQueue, error) {
	// Fall back to legacy ItemIDs when Entries is empty.
	rawEntries := q.Entries
	if len(rawEntries) == 0 && len(q.ItemIDs) > 0 {
		rawEntries = make([]core.QueueEntry, len(q.ItemIDs))
		for i, id := range q.ItemIDs {
			rawEntries[i] = core.QueueEntry{ItemID: id}
		}
	}
	var localItems []core.Item
	seenLocal := map[core.ID]bool{}
	for _, e := range rawEntries {
		if !e.ItemID.IsZero() && !seenLocal[e.ItemID] {
			seenLocal[e.ItemID] = true
			if it, err := s.store.Items().Get(ctx, e.ItemID); err == nil && u.CanAccess(&it) {
				localItems = append(localItems, it)
			}
		}
	}
	pbLocal, err := itemsToProto(ctx, s.store, localItems, u.IsAdmin(), u.ID)
	if err != nil {
		return nil, err
	}
	pbByID := make(map[string]*libraryv1.Item, len(pbLocal))
	for _, pi := range pbLocal {
		pbByID[pi.GetId()] = pi
	}

	out := make([]*musicv1.MixedPlaylistEntry, 0, len(rawEntries))
	for i, e := range rawEntries {
		if !e.ItemID.IsZero() {
			if pi := pbByID[e.ItemID.String()]; pi != nil {
				out = append(out, musicv1.MixedPlaylistEntry_builder{
					Position:  proto.Int32(int32(i)),
					IsLocal:   proto.Bool(true),
					Item:      pi,
					MediaType: proto.String(core.NormalizeTrackMediaType(e.MediaType)),
					MvId:      proto.String(e.MvID),
				}.Build())
				continue
			}
		}
		if e.PluginID != "" && e.ExternalID != "" {
			ot := musicv1.OnlineMusicTrack_builder{
				PluginId:      proto.String(e.PluginID),
				PluginName:    proto.String(e.PluginName),
				ExternalIdKey: proto.String(e.ExternalIDKey),
				ExternalId:    proto.String(e.ExternalID),
				Title:         proto.String(e.Title),
				Artist:        proto.String(e.Artist),
				ArtistId:      proto.String(e.ArtistID),
				Album:         proto.String(e.Album),
				AlbumId:       proto.String(e.AlbumID),
				CoverUrl:      proto.String(e.CoverURL),
				DurationMs:    proto.Int64(e.DurationMs),
				LocalItemId:   proto.String(e.LocalItemID),
				Kind:          proto.String("track"),
				MvId:          proto.String(e.MvID),
				IsVideo:       proto.Bool(e.MediaType == core.TrackMediaTypeVideo),
			}.Build()
			out = append(out, musicv1.MixedPlaylistEntry_builder{
				Position:    proto.Int32(int32(i)),
				IsLocal:     proto.Bool(false),
				OnlineTrack: ot,
				MediaType:   proto.String(core.NormalizeTrackMediaType(e.MediaType)),
				MvId:        proto.String(e.MvID),
			}.Build())
		}
	}
	return musicv1.MixedPlayQueue_builder{
		Id:           proto.String(q.ID.String()),
		DeviceId:     proto.String(q.DeviceID),
		Entries:      out,
		CurrentIndex: proto.Int32(int32(q.CurrentIndex)),
		Position:     durationpb.New(q.Position),
		Shuffle:      proto.Bool(q.Shuffle),
		RepeatMode:   proto.String(string(q.Repeat)),
		PlaybackMode: proto.String(core.NormalizeQueuePlaybackMode(q.PlaybackMode)),
		UpdatedAt:    timestamppb.New(q.UpdatedAt),
	}.Build(), nil
}
