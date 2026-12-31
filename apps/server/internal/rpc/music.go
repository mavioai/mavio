package rpc

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	acmusic "github.com/mavioai/mavio/libs/acquire/music"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
	"github.com/mavioai/mavio/libs/library/storage"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1/libraryv1connect"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
	playbackv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/playback/v1/playbackv1connect"
)

// ============================================================================
// PlayQueueService
// ============================================================================

// PlayQueueService implements mavio.playback.v1.PlayQueueService.
type PlayQueueService struct {
	store core.Store
}

var _ playbackv1connect.PlayQueueServiceHandler = (*PlayQueueService)(nil)

// NewPlayQueueService returns a PlayQueueService backed by store.
func NewPlayQueueService(store core.Store) *PlayQueueService {
	return &PlayQueueService{store: store}
}

func (s *PlayQueueService) GetPlayQueue(ctx context.Context, req *playbackv1.GetPlayQueueRequest) (*playbackv1.GetPlayQueueResponse, error) {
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
		return &playbackv1.GetPlayQueueResponse{}, nil
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pb, err := s.queueToProto(ctx, &p.User, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return playbackv1.GetPlayQueueResponse_builder{Queue: pb}.Build(), nil
}

func (s *PlayQueueService) SavePlayQueue(ctx context.Context, req *playbackv1.SavePlayQueueRequest) (*playbackv1.SavePlayQueueResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]core.ID, 0, len(req.GetItemIds()))
	for _, raw := range req.GetItemIds() {
		id, err := core.ParseID(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		ids = append(ids, id)
	}
	var pos time.Duration
	if req.HasPosition() {
		pos = req.GetPosition().AsDuration()
	}
	q := core.PlayQueue{
		UserID:       p.User.ID,
		DeviceID:     strings.TrimSpace(req.GetDeviceId()),
		ItemIDs:      ids,
		CurrentIndex: int(req.GetCurrentIndex()),
		Position:     pos,
		Shuffle:      req.GetShuffle(),
		Repeat:       repeatFromProto(req.GetRepeatMode()),
		UpdatedAt:    time.Now().UTC(),
	}
	if err := s.store.PlayQueues().Put(ctx, &q); err != nil {
		return nil, connectError(ctx, err)
	}
	pb, err := s.queueToProto(ctx, &p.User, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return playbackv1.SavePlayQueueResponse_builder{Queue: pb}.Build(), nil
}

func (s *PlayQueueService) ClearPlayQueue(ctx context.Context, req *playbackv1.ClearPlayQueueRequest) (*playbackv1.ClearPlayQueueResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.store.PlayQueues().Delete(ctx, p.User.ID, strings.TrimSpace(req.GetDeviceId())); err != nil {
		return nil, connectError(ctx, err)
	}
	return &playbackv1.ClearPlayQueueResponse{}, nil
}

func (s *PlayQueueService) queueToProto(ctx context.Context, u *core.User, q core.PlayQueue) (*playbackv1.PlayQueue, error) {
	var loaded []core.Item
	for _, id := range q.ItemIDs {
		if it, err := s.store.Items().Get(ctx, id); err == nil && u.CanAccess(&it) {
			loaded = append(loaded, it)
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, loaded, u.IsAdmin(), u.ID)
	if err != nil {
		return nil, err
	}
	return playbackv1.PlayQueue_builder{
		Id:           proto.String(q.ID.String()),
		DeviceId:     proto.String(q.DeviceID),
		ItemIds:      idStrings(q.ItemIDs),
		Items:        pbItems,
		CurrentIndex: proto.Int32(int32(q.CurrentIndex)),
		Position:     durationpb.New(q.Position),
		Shuffle:      proto.Bool(q.Shuffle),
		RepeatMode:   repeatToProto(q.Repeat).Enum(),
		UpdatedAt:    timestamppb.New(q.UpdatedAt),
	}.Build(), nil
}

func repeatFromProto(m playbackv1.RepeatMode) core.RepeatMode {
	switch m {
	case playbackv1.RepeatMode_REPEAT_MODE_ALL:
		return core.RepeatAll
	case playbackv1.RepeatMode_REPEAT_MODE_ONE:
		return core.RepeatOne
	default:
		return core.RepeatOff
	}
}

func repeatToProto(m core.RepeatMode) playbackv1.RepeatMode {
	switch m {
	case core.RepeatAll:
		return playbackv1.RepeatMode_REPEAT_MODE_ALL
	case core.RepeatOne:
		return playbackv1.RepeatMode_REPEAT_MODE_ONE
	default:
		return playbackv1.RepeatMode_REPEAT_MODE_OFF
	}
}

// ============================================================================
// SmartPlaylistService
// ============================================================================

// SmartPlaylistService implements mavio.library.v1.SmartPlaylistService.
type SmartPlaylistService struct {
	store core.Store
}

var _ libraryv1connect.SmartPlaylistServiceHandler = (*SmartPlaylistService)(nil)

// NewSmartPlaylistService returns a SmartPlaylistService backed by store.
func NewSmartPlaylistService(store core.Store) *SmartPlaylistService {
	return &SmartPlaylistService{store: store}
}

func (s *SmartPlaylistService) CreateSmartPlaylist(ctx context.Context, req *libraryv1.CreateSmartPlaylistRequest) (*libraryv1.CreateSmartPlaylistResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	lib, err := library.CuratedLibrary(ctx, s.store, core.LibraryPlaylists)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	rules := smartRulesFromProto(req.GetRules())
	pl := core.Item{
		ID:           core.NewID(),
		LibraryID:    lib.ID,
		Kind:         core.KindPlaylist,
		UserID:       p.User.ID,
		Name:         req.GetName(),
		PlaylistMode: core.PlaylistSmart,
		SmartRules:   &rules,
		DateAdded:    time.Now().UTC(),
	}
	if err := s.store.Items().Upsert(ctx, pl); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, []core.Item{pl}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.CreateSmartPlaylistResponse_builder{Playlist: out[0]}.Build(), nil
}

func (s *SmartPlaylistService) UpdateSmartPlaylist(ctx context.Context, req *libraryv1.UpdateSmartPlaylistRequest) (*libraryv1.UpdateSmartPlaylistResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pl, err := curatedItem(ctx, s.store, &p.User, req.GetId(), core.KindPlaylist)
	if err != nil {
		return nil, err
	}
	rules := smartRulesFromProto(req.GetRules())
	pl.Name = req.GetName()
	pl.SortName = ""
	pl.PlaylistMode = core.PlaylistSmart
	pl.SmartRules = &rules
	if err := s.store.Items().Upsert(ctx, pl); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, []core.Item{pl}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.UpdateSmartPlaylistResponse_builder{Playlist: out[0]}.Build(), nil
}

func (s *SmartPlaylistService) ImportNavidromeSmartPlaylist(ctx context.Context, req *libraryv1.ImportNavidromeSmartPlaylistRequest) (*libraryv1.ImportNavidromeSmartPlaylistResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := acmusic.ParseNavidromeNSP([]byte(req.GetNspJson()))
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	lib, err := library.CuratedLibrary(ctx, s.store, core.LibraryPlaylists)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pl := core.Item{
		ID:           core.NewID(),
		LibraryID:    lib.ID,
		Kind:         core.KindPlaylist,
		UserID:       p.User.ID,
		Name:         req.GetName(),
		PlaylistMode: core.PlaylistSmart,
		SmartRules:   &rules,
		DateAdded:    time.Now().UTC(),
	}
	if err := s.store.Items().Upsert(ctx, pl); err != nil {
		return nil, connectError(ctx, err)
	}
	out, err := itemsToProto(ctx, s.store, []core.Item{pl}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.ImportNavidromeSmartPlaylistResponse_builder{
		Playlist: out[0],
		Rules:    smartRulesToProto(rules),
	}.Build(), nil
}

func (s *SmartPlaylistService) EvaluateSmartPlaylist(ctx context.Context, req *libraryv1.EvaluateSmartPlaylistRequest) (*libraryv1.EvaluateSmartPlaylistResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var rules core.SmartRuleGroup
	switch {
	case req.HasRules():
		rules = smartRulesFromProto(req.GetRules())
	case req.GetId() != "":
		pl, err := curatedItem(ctx, s.store, &p.User, req.GetId(), core.KindPlaylist)
		if err != nil {
			return nil, err
		}
		if pl.SmartRules != nil {
			rules = *pl.SmartRules
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "id or rules required")
	}
	if req.GetLimit() > 0 && (rules.Limit == 0 || int(req.GetLimit()) < rules.Limit) {
		rules.Limit = int(req.GetLimit())
	}

	// Paginate across all tracks in the server so Smart Playlists never truncate
	// at 1,000 tracks, and populate Format/Lossless from MediaSources.
	ids := make([]core.ID, 0, 256)
	byID := make(map[core.ID]core.Item, 256)
	for offset := 0; ; offset += core.MaxPageSize {
		page, err := s.store.Items().Query(ctx, core.ItemQuery{
			Kinds:  []core.ItemKind{core.KindTrack},
			Limit:  core.MaxPageSize,
			Offset: offset,
		})
		if err != nil {
			return nil, connectError(ctx, err)
		}
		for _, it := range page.Items {
			if !p.User.CanAccess(&it) || it.Temporary || it.Virtual {
				continue
			}
			ids = append(ids, it.ID)
			byID[it.ID] = it
		}
		if len(page.Items) < core.MaxPageSize {
			break
		}
	}
	analyses := make(map[core.ID]core.AudioAnalysis, len(ids))
	udMap := make(map[core.ID]core.UserData, len(ids))
	sourcesMap := make(map[core.ID][]core.MediaSource, len(ids))
	for start := 0; start < len(ids); start += core.MaxPageSize {
		chunk := ids[start:min(start+core.MaxPageSize, len(ids))]
		if am, aerr := s.store.AudioAnalyses().GetMany(ctx, chunk); aerr == nil {
			for k, v := range am {
				analyses[k] = v
			}
		}
		if um, uerr := s.store.UserData().GetMany(ctx, p.User.ID, chunk); uerr == nil {
			for k, v := range um {
				udMap[k] = v
			}
		}
		if sm, serr := s.store.MediaSources().ListForItems(ctx, chunk); serr == nil {
			for k, v := range sm {
				sourcesMap[k] = v
			}
		}
	}

	facts := make([]acmusic.SmartTrackFact, 0, len(ids))
	for _, id := range ids {
		it := byID[id]
		f := acmusic.SmartTrackFact{Item: it}
		if srcs := sourcesMap[id]; len(srcs) > 0 {
			f.Format = strings.ToLower(strings.TrimSpace(srcs[0].Container))
			f.Lossless = isLosslessCodecName(f.Format)
			if !f.Lossless {
				for _, st := range srcs[0].Streams {
					if st.Kind == core.StreamAudio && isLosslessCodecName(st.Codec) {
						f.Lossless = true
						break
					}
				}
			}
		}
		if a, ok := analyses[id]; ok {
			ac := a
			f.Analysis = &ac
		}
		if ud, ok := udMap[id]; ok {
			f.PlayCount = ud.PlayCount
			f.Favorite = ud.Favorite
			f.LastPlayed = ud.LastPlayedAt
			if ud.Rating != nil {
				f.Rating = *ud.Rating
			}
		}
		facts = append(facts, f)
	}
	matchedIDs := acmusic.EvaluateSmartRules(rules, facts, time.Now().UTC())
	matched := make([]core.Item, 0, len(matchedIDs))
	for _, id := range matchedIDs {
		if it, ok := byID[id]; ok {
			matched = append(matched, it)
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, matched, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return libraryv1.EvaluateSmartPlaylistResponse_builder{
		Items: pbItems,
		Total: proto.Int32(int32(len(pbItems))),
	}.Build(), nil
}

func smartRulesFromProto(in *libraryv1.SmartRuleGroup) core.SmartRuleGroup {
	if in == nil {
		return core.SmartRuleGroup{Match: "all"}
	}
	g := core.SmartRuleGroup{
		Match:  in.GetMatch(),
		SortBy: in.GetSortBy(),
		Order:  in.GetOrder(),
		Limit:  int(in.GetLimit()),
	}
	for _, r := range in.GetRules() {
		g.Rules = append(g.Rules, core.SmartRule{
			Field:    r.GetField(),
			Operator: r.GetOperator(),
			Value:    r.GetValue(),
			Value2:   r.GetValue2(),
		})
	}
	for _, sub := range in.GetGroups() {
		g.Groups = append(g.Groups, smartRulesFromProto(sub))
	}
	return g
}

func smartRulesToProto(in core.SmartRuleGroup) *libraryv1.SmartRuleGroup {
	rules := make([]*libraryv1.SmartRule, 0, len(in.Rules))
	for _, r := range in.Rules {
		rules = append(rules, libraryv1.SmartRule_builder{
			Field:    proto.String(r.Field),
			Operator: proto.String(r.Operator),
			Value:    proto.String(r.Value),
			Value2:   proto.String(r.Value2),
		}.Build())
	}
	groups := make([]*libraryv1.SmartRuleGroup, 0, len(in.Groups))
	for _, sub := range in.Groups {
		groups = append(groups, smartRulesToProto(sub))
	}
	return libraryv1.SmartRuleGroup_builder{
		Match:  proto.String(in.Match),
		Rules:  rules,
		Groups: groups,
		SortBy: proto.String(in.SortBy),
		Order:  proto.String(in.Order),
		Limit:  proto.Int32(int32(in.Limit)),
	}.Build()
}

// ============================================================================
// MusicLibraryService
// ============================================================================

// MusicLibraryService implements mavio.music.v1.MusicLibraryService.
type MusicLibraryService struct {
	store    core.Store
	manager  *library.MusicManager
	Wake     func([]core.MediaSource)
	Storages *library.Storages
}

var _ musicv1connect.MusicLibraryServiceHandler = (*MusicLibraryService)(nil)

// NewMusicLibraryService returns a MusicLibraryService backed by store.
func NewMusicLibraryService(store core.Store) *MusicLibraryService {
	return &MusicLibraryService{store: store, manager: library.NewMusicManager(store)}
}

func (s *MusicLibraryService) GetMyMusicLibrary(ctx context.Context, req *musicv1.GetMyMusicLibraryRequest) (*musicv1.GetMyMusicLibraryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var kind core.ItemKind
	if req.HasKind() && req.GetKind() != libraryv1.ItemKind_ITEM_KIND_UNSPECIFIED {
		for k, v := range itemKinds {
			if v == req.GetKind() {
				kind = k
				break
			}
		}
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 100
	}
	entries, total, err := s.store.UserLibrary().List(ctx, p.User.ID, kind, limit, int(req.GetOffset()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var loaded []core.Item
	indexMap := map[core.ID]core.Item{}
	for _, e := range entries {
		if it, err := s.store.Items().Get(ctx, e.ItemID); err == nil && p.User.CanAccess(&it) {
			loaded = append(loaded, it)
			indexMap[it.ID] = it
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, loaded, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbByID := make(map[string]*libraryv1.Item, len(pbItems))
	for _, pi := range pbItems {
		pbByID[pi.GetId()] = pi
	}
	out := make([]*musicv1.UserLibraryEntry, 0, len(entries))
	for _, e := range entries {
		itemPB := pbByID[e.ItemID.String()]
		if itemPB == nil {
			continue
		}
		out = append(out, musicv1.UserLibraryEntry_builder{
			Id:      proto.String(e.ID.String()),
			ItemId:  proto.String(e.ItemID.String()),
			Item:    itemPB,
			Pinned:  proto.Bool(e.Pinned),
			AddedAt: timestamppb.New(e.AddedAt),
		}.Build())
	}
	scope := musicv1.MusicLibraryScope_MUSIC_LIBRARY_SCOPE_SERVER
	if p.User.MusicLibraryScope == core.MusicScopePersonal {
		scope = musicv1.MusicLibraryScope_MUSIC_LIBRARY_SCOPE_PERSONAL
	}
	return musicv1.GetMyMusicLibraryResponse_builder{
		Entries: out,
		Total:   proto.Int32(int32(total)),
		Scope:   scope.Enum(),
	}.Build(), nil
}

func (s *MusicLibraryService) AddToMyMusicLibrary(ctx context.Context, req *musicv1.AddToMyMusicLibraryRequest) (*musicv1.AddToMyMusicLibraryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if !p.User.CanAccess(&it) {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	entry := core.UserLibraryEntry{
		UserID:  p.User.ID,
		ItemID:  it.ID,
		Kind:    it.Kind,
		Pinned:  req.GetPinned(),
		AddedAt: time.Now().UTC(),
	}
	if err := s.store.UserLibrary().Add(ctx, &entry); err != nil {
		return nil, connectError(ctx, err)
	}
	pbItems, err := itemsToProto(ctx, s.store, []core.Item{it}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.AddToMyMusicLibraryResponse_builder{
		Entry: musicv1.UserLibraryEntry_builder{
			Id:      proto.String(entry.ID.String()),
			ItemId:  proto.String(entry.ItemID.String()),
			Item:    pbItems[0],
			Pinned:  proto.Bool(entry.Pinned),
			AddedAt: timestamppb.New(entry.AddedAt),
		}.Build(),
	}.Build(), nil
}

func (s *MusicLibraryService) RemoveFromMyMusicLibrary(ctx context.Context, req *musicv1.RemoveFromMyMusicLibraryRequest) (*musicv1.RemoveFromMyMusicLibraryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if err := s.store.UserLibrary().Remove(ctx, p.User.ID, itemID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &musicv1.RemoveFromMyMusicLibraryResponse{}, nil
}

func (s *MusicLibraryService) SetMusicLibraryScope(ctx context.Context, req *musicv1.SetMusicLibraryScopeRequest) (*musicv1.SetMusicLibraryScopeResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	u, err := s.store.Users().Get(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if req.GetScope() == musicv1.MusicLibraryScope_MUSIC_LIBRARY_SCOPE_PERSONAL {
		u.MusicLibraryScope = core.MusicScopePersonal
	} else {
		u.MusicLibraryScope = core.MusicScopeServer
	}
	if err := s.store.Users().Update(ctx, &u); err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.SetMusicLibraryScopeResponse_builder{Scope: req.GetScope().Enum()}.Build(), nil
}

func (s *MusicLibraryService) GetTrackAnalysis(ctx context.Context, req *musicv1.GetTrackAnalysisRequest) (*musicv1.GetTrackAnalysisResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil || !p.User.CanAccess(&it) {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	aa, err := s.store.AudioAnalyses().Get(ctx, itemID)
	if errors.Is(err, core.ErrNotFound) {
		return &musicv1.GetTrackAnalysisResponse{}, nil
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.GetTrackAnalysisResponse_builder{
		Analysis: trackAnalysisToProto(aa),
	}.Build(), nil
}

// UpsertAudioEmbedding persists neural/spectral acoustic embeddings computed by
// plugins/audio-analysis into Store.AudioAnalyses(), preserving any existing
// DSP features (loudness, BPM, key, waveform peaks). Admin/plugin-only.
func (s *MusicLibraryService) UpsertAudioEmbedding(ctx context.Context, req *musicv1.UpsertAudioEmbeddingRequest) (*musicv1.UpsertAudioEmbeddingResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if !p.User.IsAdmin() {
		return nil, connect.NewError(connect.CodePermissionDenied, "admin or plugin permission required")
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	if _, err := s.store.Items().Get(ctx, itemID); err != nil {
		return nil, connectError(ctx, err)
	}
	aa, err := s.store.AudioAnalyses().Get(ctx, itemID)
	if errors.Is(err, core.ErrNotFound) {
		aa = core.AudioAnalysis{ItemID: itemID, LoudnessLUFS: -18.0, TruePeakDBTP: -1.0}
	} else if err != nil {
		return nil, connectError(ctx, err)
	}
	aa.Embedding = slices.Clone(req.GetEmbedding())
	aa.EmbeddingModel = strings.TrimSpace(req.GetModel())
	aa.AnalyzedAt = time.Now().UTC()
	if err := s.store.AudioAnalyses().Put(ctx, &aa); err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.UpsertAudioEmbeddingResponse_builder{
		Analysis: trackAnalysisToProto(aa),
	}.Build(), nil
}

func trackAnalysisToProto(aa core.AudioAnalysis) *musicv1.TrackAnalysis {
	return musicv1.TrackAnalysis_builder{
		ItemId:         proto.String(aa.ItemID.String()),
		LoudnessLufs:   proto.Float64(aa.LoudnessLUFS),
		TruePeakDbtp:   proto.Float64(aa.TruePeakDBTP),
		FadeIn:         durationpb.New(aa.FadeIn),
		FadeOut:        durationpb.New(aa.FadeOut),
		Bpm:            proto.Float64(aa.BPM),
		BpmConfidence:  proto.Float64(aa.BPMConfidence),
		MusicalKey:     proto.String(aa.Key),
		KeyConfidence:  proto.Float64(aa.KeyConfidence),
		Energy:         proto.Float64(aa.Energy),
		Danceability:   proto.Float64(aa.Danceability),
		Valence:        proto.Float64(aa.Valence),
		Acousticness:   proto.Float64(aa.Acousticness),
		WaveformPeaks:  aa.WaveformPeaks,
		EmbeddingModel: proto.String(aa.EmbeddingModel),
		AnalyzedAt:     timestamppb.New(aa.AnalyzedAt),
	}.Build()
}

func (s *MusicLibraryService) FindSimilarByEar(ctx context.Context, req *musicv1.FindSimilarByEarRequest) (*musicv1.FindSimilarByEarResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	seedID, err := core.ParseID(req.GetSeedItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	seed, err := s.store.AudioAnalyses().Get(ctx, seedID)
	if errors.Is(err, core.ErrNotFound) {
		return &musicv1.FindSimilarByEarResponse{}, nil
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pool, err := s.store.AudioAnalyses().ListAll(ctx, core.NilID, 2000)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 20
	}
	ranked := acmusic.FindSimilarByEar(seed, pool, limit)
	rankIDs := make([]core.ID, 0, len(ranked))
	for _, r := range ranked {
		rankIDs = append(rankIDs, r.ItemID)
	}
	loadedMap := batchLoadAccessibleItems(ctx, s.store, &p.User, rankIDs)
	items := make([]core.Item, 0, len(ranked))
	for _, r := range ranked {
		if it, ok := loadedMap[r.ItemID]; ok {
			items = append(items, it)
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, items, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbByID := make(map[string]*libraryv1.Item, len(pbItems))
	for _, pi := range pbItems {
		pbByID[pi.GetId()] = pi
	}
	out := make([]*musicv1.SimilarTrack, 0, len(ranked))
	for _, r := range ranked {
		if pi := pbByID[r.ItemID.String()]; pi != nil {
			out = append(out, musicv1.SimilarTrack_builder{
				Track:      pi,
				Similarity: proto.Float64(r.Similarity),
				Reason:     proto.String(r.Reason),
			}.Build())
		}
	}
	return musicv1.FindSimilarByEarResponse_builder{Tracks: out}.Build(), nil
}

func (s *MusicLibraryService) GetSongRadio(ctx context.Context, req *musicv1.GetSongRadioRequest) (*musicv1.GetSongRadioResponse, error) {
	sim, err := s.FindSimilarByEar(ctx, musicv1.FindSimilarByEarRequest_builder{
		SeedItemId: proto.String(req.GetSeedItemId()),
		Limit:      proto.Int32(max(req.GetLimit(), 25)),
	}.Build())
	if err != nil {
		return nil, err
	}
	tracks := make([]*libraryv1.Item, 0, len(sim.GetTracks()))
	for _, st := range sim.GetTracks() {
		tracks = append(tracks, st.GetTrack())
	}
	return musicv1.GetSongRadioResponse_builder{Tracks: tracks}.Build(), nil
}

func (s *MusicLibraryService) BridgeTwoSongs(ctx context.Context, req *musicv1.BridgeTwoSongsRequest) (*musicv1.BridgeTwoSongsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	startID, err := core.ParseID(req.GetStartItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	endID, err := core.ParseID(req.GetEndItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	startA, err := s.store.AudioAnalyses().Get(ctx, startID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	endA, err := s.store.AudioAnalyses().Get(ctx, endID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pool, err := s.store.AudioAnalyses().ListAll(ctx, core.NilID, 2000)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	allIDs := make([]core.ID, 0, len(pool)+2)
	for _, a := range pool {
		allIDs = append(allIDs, a.ItemID)
	}
	allIDs = append(allIDs, startA.ItemID, endA.ItemID)
	itemCache := batchLoadAccessibleItems(ctx, s.store, &p.User, allIDs)
	artistOf := make(map[core.ID]string, len(itemCache))
	for id, it := range itemCache {
		if len(it.Artists) > 0 {
			artistOf[id] = it.Artists[0]
		}
	}
	steps := int(req.GetSteps())
	if steps <= 0 {
		steps = 6
	}
	ids := acmusic.BridgeTwoSongs(startA, endA, pool, artistOf, steps)
	ordered := make([]core.Item, 0, len(ids))
	for _, id := range ids {
		if it, ok := itemCache[id]; ok {
			ordered = append(ordered, it)
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, ordered, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.BridgeTwoSongsResponse_builder{Tracks: pbItems}.Build(), nil
}

func (s *MusicLibraryService) PreviewLibraryManagement(ctx context.Context, req *musicv1.PreviewLibraryManagementRequest) (*musicv1.PreviewLibraryManagementResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	s.manager.Storages = s.Storages
	ids := make([]core.ID, 0, len(req.GetItemIds()))
	for _, raw := range req.GetItemIds() {
		id, err := core.ParseID(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		ids = append(ids, id)
	}
	plan, err := s.manager.Preview(ctx, ids, req.GetWriteTags(), req.GetOrganizeFiles())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	diffs := make([]*musicv1.LibraryManagementItemDiff, 0, len(plan.Diffs))
	for _, d := range plan.Diffs {
		tds := make([]*musicv1.TagFieldDiff, 0, len(d.TagDiffs))
		for _, td := range d.TagDiffs {
			tds = append(tds, musicv1.TagFieldDiff_builder{
				Field:  proto.String(td.Field),
				Before: proto.String(td.Before),
				After:  proto.String(td.After),
			}.Build())
		}
		diffs = append(diffs, musicv1.LibraryManagementItemDiff_builder{
			ItemId:   proto.String(d.ItemID.String()),
			Path:     proto.String(d.Path),
			NewPath:  proto.String(d.NewPath),
			TagDiffs: tds,
		}.Build())
	}
	return musicv1.PreviewLibraryManagementResponse_builder{
		PlanId: proto.String(plan.ID),
		Diffs:  diffs,
	}.Build(), nil
}

func (s *MusicLibraryService) ApplyLibraryManagement(ctx context.Context, req *musicv1.ApplyLibraryManagementRequest) (*musicv1.ApplyLibraryManagementResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	undoID, updated, err := s.manager.Apply(ctx, req.GetPlanId())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.ApplyLibraryManagementResponse_builder{
		UndoId:       proto.String(undoID),
		UpdatedCount: proto.Int32(int32(updated)),
	}.Build(), nil
}

func (s *MusicLibraryService) UndoLibraryManagement(ctx context.Context, req *musicv1.UndoLibraryManagementRequest) (*musicv1.UndoLibraryManagementResponse, error) {
	if _, err := admin(ctx); err != nil {
		return nil, err
	}
	restored, err := s.manager.Undo(ctx, req.GetUndoId())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.UndoLibraryManagementResponse_builder{
		RestoredCount: proto.Int32(int32(restored)),
	}.Build(), nil
}

func (s *MusicLibraryService) ListMixedPlaylistEntries(ctx context.Context, req *musicv1.ListMixedPlaylistEntriesRequest) (*musicv1.ListMixedPlaylistEntriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pl, err := curatedItem(ctx, s.store, &p.User, req.GetPlaylistId(), core.KindPlaylist)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	mixed, err := s.store.MixedPlaylists().List(ctx, pl.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	// Also include any legacy local ItemLink entries not already represented in mixed_entries.
	links, _ := s.store.Items().Links(ctx, pl.ID)
	mixedItemIDs := make(map[core.ID]bool, len(mixed))
	for _, m := range mixed {
		if !m.ItemID.IsZero() {
			mixedItemIDs[m.ItemID] = true
		}
	}
	for _, l := range links {
		if mixedItemIDs[l.ItemID] {
			continue
		}
		mixed = append(mixed, core.MixedPlaylistEntry{
			ID:         l.ID,
			PlaylistID: pl.ID,
			Position:   len(mixed),
			ItemID:     l.ItemID,
			AddedAt:    pl.DateAdded,
		})
	}

	var localItems []core.Item
	for _, e := range mixed {
		if !e.ItemID.IsZero() {
			if it, err := s.store.Items().Get(ctx, e.ItemID); err == nil && p.User.CanAccess(&it) {
				localItems = append(localItems, it)
			}
		}
	}
	pbLocal, err := itemsToProto(ctx, s.store, localItems, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbByID := make(map[string]*libraryv1.Item, len(pbLocal))
	for _, pi := range pbLocal {
		pbByID[pi.GetId()] = pi
	}
	plPB, err := itemsToProto(ctx, s.store, []core.Item{pl}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}

	out := make([]*musicv1.MixedPlaylistEntry, 0, len(mixed))
	for i, e := range mixed {
		if !e.ItemID.IsZero() {
			if pi := pbByID[e.ItemID.String()]; pi != nil {
				out = append(out, musicv1.MixedPlaylistEntry_builder{
					Id:        proto.String(e.ID.String()),
					Position:  proto.Int32(int32(i)),
					IsLocal:   proto.Bool(true),
					Item:      pi,
					AddedAt:   timestamppb.New(e.AddedAt),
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
				Kind:          proto.String("track"),
				MvId:          proto.String(e.MvID),
				IsVideo:       proto.Bool(e.MediaType == core.TrackMediaTypeVideo),
			}.Build()
			out = append(out, musicv1.MixedPlaylistEntry_builder{
				Id:          proto.String(e.ID.String()),
				Position:    proto.Int32(int32(i)),
				IsLocal:     proto.Bool(false),
				OnlineTrack: ot,
				AddedAt:     timestamppb.New(e.AddedAt),
				MediaType:   proto.String(core.NormalizeTrackMediaType(e.MediaType)),
				MvId:        proto.String(e.MvID),
			}.Build())
		}
	}
	return musicv1.ListMixedPlaylistEntriesResponse_builder{
		Playlist: plPB[0],
		Entries:  out,
	}.Build(), nil
}

func (s *MusicLibraryService) AddMixedPlaylistEntries(ctx context.Context, req *musicv1.AddMixedPlaylistEntriesRequest) (*musicv1.AddMixedPlaylistEntriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pl, err := curatedItem(ctx, s.store, &p.User, req.GetPlaylistId(), core.KindPlaylist)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	now := time.Now().UTC()
	var toAdd []core.MixedPlaylistEntry
	for _, in := range req.GetEntries() {
		var entry core.MixedPlaylistEntry
		entry.AddedAt = now
		entry.MediaType = core.NormalizeTrackMediaType(strings.TrimSpace(in.GetMediaType()))
		entry.MvID = strings.TrimSpace(in.GetMvId())
		if rawID := strings.TrimSpace(in.GetItemId()); rawID != "" {
			id, err := core.ParseID(rawID)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
			it, err := s.store.Items().Get(ctx, id)
			if err != nil || !p.User.CanAccess(&it) {
				continue
			}
			entry.ItemID = it.ID
			entry.Title = it.Name
			if len(it.Artists) > 0 {
				entry.Artist = strings.Join(it.Artists, ", ")
			}
			entry.Album = it.Album
			entry.DurationMs = it.Runtime.Milliseconds()
			if it.Kind == core.KindMusicVideo && strings.TrimSpace(in.GetMediaType()) == "" {
				entry.MediaType = core.TrackMediaTypeVideo
			}
		}
		if ot := in.GetOnlineTrack(); ot != nil {
			entry.PluginID = strings.TrimSpace(ot.GetPluginId())
			entry.PluginName = strings.TrimSpace(ot.GetPluginName())
			entry.ExternalIDKey = strings.TrimSpace(ot.GetExternalIdKey())
			entry.ExternalID = strings.TrimSpace(ot.GetExternalId())
			if entry.Title == "" {
				entry.Title = strings.TrimSpace(ot.GetTitle())
			}
			if entry.Artist == "" {
				entry.Artist = strings.TrimSpace(ot.GetArtist())
			}
			entry.ArtistID = strings.TrimSpace(ot.GetArtistId())
			if entry.Album == "" {
				entry.Album = strings.TrimSpace(ot.GetAlbum())
			}
			entry.AlbumID = strings.TrimSpace(ot.GetAlbumId())
			entry.CoverURL = strings.TrimSpace(ot.GetCoverUrl())
			if entry.DurationMs == 0 {
				entry.DurationMs = ot.GetDurationMs()
			}
			if entry.MvID == "" {
				entry.MvID = strings.TrimSpace(ot.GetMvId())
			}
			if ot.GetIsVideo() && strings.TrimSpace(in.GetMediaType()) == "" {
				entry.MediaType = core.TrackMediaTypeVideo
			}
		}
		if !entry.ItemID.IsZero() || (entry.PluginID != "" && entry.ExternalID != "") {
			toAdd = append(toAdd, entry)
		}
	}
	saved, err := s.store.MixedPlaylists().Add(ctx, pl.ID, toAdd)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*musicv1.MixedPlaylistEntry, 0, len(saved))
	for _, e := range saved {
		b := musicv1.MixedPlaylistEntry_builder{
			Id:        proto.String(e.ID.String()),
			Position:  proto.Int32(int32(e.Position)),
			IsLocal:   proto.Bool(!e.ItemID.IsZero()),
			AddedAt:   timestamppb.New(e.AddedAt),
			MediaType: proto.String(core.NormalizeTrackMediaType(e.MediaType)),
			MvId:      proto.String(e.MvID),
		}
		if e.PluginID != "" && e.ExternalID != "" {
			b.OnlineTrack = musicv1.OnlineMusicTrack_builder{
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
				Kind:          proto.String("track"),
			}.Build()
		}
		out = append(out, b.Build())
	}
	return musicv1.AddMixedPlaylistEntriesResponse_builder{Entries: out}.Build(), nil
}

func (s *MusicLibraryService) RemoveMixedPlaylistEntries(ctx context.Context, req *musicv1.RemoveMixedPlaylistEntriesRequest) (*musicv1.RemoveMixedPlaylistEntriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pl, err := curatedItem(ctx, s.store, &p.User, req.GetPlaylistId(), core.KindPlaylist)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	ids := make([]core.ID, 0, len(req.GetEntryIds()))
	for _, raw := range req.GetEntryIds() {
		id, err := core.ParseID(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		ids = append(ids, id)
	}
	if err := s.store.MixedPlaylists().Remove(ctx, pl.ID, ids...); err != nil {
		return nil, connectError(ctx, err)
	}
	// Also clean up any matching legacy ItemLink IDs cleanly.
	if links, err := s.store.Items().Links(ctx, pl.ID); err == nil && len(links) > 0 {
		rmSet := make(map[core.ID]bool, len(ids))
		for _, id := range ids {
			rmSet[id] = true
		}
		kept := make([]core.Link, 0, len(links))
		for _, l := range links {
			if !rmSet[l.ID] {
				kept = append(kept, l)
			}
		}
		if len(kept) != len(links) {
			_ = s.store.Items().ReplaceLinks(ctx, pl.ID, kept)
		}
	}
	return &musicv1.RemoveMixedPlaylistEntriesResponse{}, nil
}

func (s *MusicLibraryService) PrefetchLocalTrack(ctx context.Context, req *musicv1.PrefetchLocalTrackRequest) (*musicv1.PrefetchLocalTrackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil || !p.User.CanAccess(&it) || it.Virtual {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	ms, err := s.store.MediaSources().ListForItem(ctx, it.ID)
	if err != nil || len(ms) == 0 {
		return musicv1.PrefetchLocalTrackResponse_builder{Warmed: proto.Bool(false)}.Build(), nil
	}
	if s.Wake != nil {
		s.Wake(ms)
	}
	src := ms[0]
	if src.Path != "" && src.Disc == "" {
		if !core.IsRemotePath(src.Path) {
			go func(p string) {
				_ = storage.PrefetchHeadTail(p, 0, 0)
			}(src.Path)
		} else if s.Storages != nil {
			go func(p string) {
				pctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				f, oerr := s.Storages.OpenPath(pctx, p)
				if oerr != nil {
					return
				}
				defer f.Close()
				if pf, ok := f.(core.Prefetcher); ok {
					var size int64 = 1 << 20
					if info, serr := f.Stat(); serr == nil && info.Size() > 0 && info.Size() < size {
						size = info.Size()
					}
					pf.Prefetch(0, size)
				}
			}(src.Path)
		}
	}
	return musicv1.PrefetchLocalTrackResponse_builder{Warmed: proto.Bool(true)}.Build(), nil
}

// ============================================================================
// FlowService
// ============================================================================

// FlowService implements mavio.music.v1.FlowService.
type FlowService struct {
	store    core.Store
	discover *MusicDiscoverService
	storages *library.Storages
}

var _ musicv1connect.FlowServiceHandler = (*FlowService)(nil)

// NewFlowService returns a FlowService backed by store.
func NewFlowService(store core.Store) *FlowService {
	return &FlowService{store: store}
}

func (s *FlowService) ListFlows(ctx context.Context, _ *musicv1.ListFlowsRequest) (*musicv1.ListFlowsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	flows, err := s.store.Flows().ListForUser(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*musicv1.Flow, len(flows))
	for i, f := range flows {
		out[i] = flowToProto(f)
	}
	return musicv1.ListFlowsResponse_builder{Flows: out}.Build(), nil
}

func (s *FlowService) CreateFlow(ctx context.Context, req *musicv1.CreateFlowRequest) (*musicv1.CreateFlowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	plLib, err := library.CuratedLibrary(ctx, s.store, core.LibraryPlaylists)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	flowID := core.NewID()
	plID := core.NewID()
	var libID core.ID
	if req.GetLibraryId() != "" {
		if id, err := core.ParseID(req.GetLibraryId()); err == nil {
			libID = id
		}
	}
	target := int(req.GetTargetCount())
	if target <= 0 {
		target = 25
	}
	hours := int(req.GetRotateEveryHours())
	if hours <= 0 {
		hours = 24
	}
	now := time.Now().UTC()
	next := now.Add(time.Duration(hours) * time.Hour)
	pl := core.Item{
		ID:           plID,
		LibraryID:    plLib.ID,
		Kind:         core.KindPlaylist,
		UserID:       p.User.ID,
		Name:         req.GetName(),
		PlaylistMode: core.PlaylistFlow,
		FlowID:       &flowID,
		DateAdded:    now,
	}
	fc := core.FlowConfig{
		ID:               flowID,
		UserID:           p.User.ID,
		LibraryID:        libID,
		Name:             req.GetName(),
		SeedKind:         core.FlowSeedKind(req.GetSeedKind()),
		SeedValue:        req.GetSeedValue(),
		TargetCount:      target,
		RotateEveryHours: hours,
		DownloadBudgetMB: int(req.GetDownloadBudgetMb()),
		PlaylistID:       plID,
		Enabled:          true,
		NextRotateAt:     &next,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	err = s.store.InTx(ctx, func(tx core.Store) error {
		if err := tx.Items().Upsert(ctx, pl); err != nil {
			return err
		}
		return tx.Flows().Put(ctx, &fc)
	})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.CreateFlowResponse_builder{Flow: flowToProto(fc)}.Build(), nil
}

func (s *FlowService) UpdateFlow(ctx context.Context, req *musicv1.UpdateFlowRequest) (*musicv1.UpdateFlowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	fc, err := s.store.Flows().Get(ctx, id)
	if err != nil || fc.UserID != p.User.ID {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	fc.Name = req.GetName()
	fc.SeedKind = core.FlowSeedKind(req.GetSeedKind())
	fc.SeedValue = req.GetSeedValue()
	if req.GetTargetCount() > 0 {
		fc.TargetCount = int(req.GetTargetCount())
	}
	if req.GetRotateEveryHours() > 0 {
		fc.RotateEveryHours = int(req.GetRotateEveryHours())
	}
	fc.DownloadBudgetMB = int(req.GetDownloadBudgetMb())
	fc.Enabled = req.GetEnabled()
	if err := s.store.Flows().Put(ctx, &fc); err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.UpdateFlowResponse_builder{Flow: flowToProto(fc)}.Build(), nil
}

func (s *FlowService) DeleteFlow(ctx context.Context, req *musicv1.DeleteFlowRequest) (*musicv1.DeleteFlowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	fc, err := s.store.Flows().Get(ctx, id)
	if err != nil || fc.UserID != p.User.ID {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	if err := s.store.Flows().Delete(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	s.cleanupFlowStaging(ctx, &p.User, fc)
	if !fc.PlaylistID.IsZero() {
		_ = s.store.Items().Delete(ctx, fc.PlaylistID)
	}
	return &musicv1.DeleteFlowResponse{}, nil
}

func (s *FlowService) RotateFlowNow(ctx context.Context, req *musicv1.RotateFlowNowRequest) (*musicv1.RotateFlowNowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	fc, err := s.store.Flows().Get(ctx, id)
	if err != nil || fc.UserID != p.User.ID {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	updated, picked, err := s.rotateFlow(ctx, &p.User, fc)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbTracks, err := itemsToProto(ctx, s.store, picked, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.RotateFlowNowResponse_builder{
		Flow:   flowToProto(updated),
		Tracks: pbTracks,
	}.Build(), nil
}

// RotateDueFlows polls Flows().ListDue and rotates every due enabled Flow.
func (s *FlowService) RotateDueFlows(ctx context.Context) int {
	if s == nil || s.store == nil {
		return 0
	}
	due, err := s.store.Flows().ListDue(ctx, time.Now().UTC())
	if err != nil || len(due) == 0 {
		return 0
	}
	rotated := 0
	for _, fc := range due {
		if !fc.Enabled {
			continue
		}
		u, uerr := s.store.Users().Get(ctx, fc.UserID)
		if uerr != nil || u.Disabled {
			continue
		}
		if _, _, rerr := s.rotateFlow(ctx, &u, fc); rerr == nil {
			rotated++
		}
	}
	return rotated
}

func (s *FlowService) rotateFlow(ctx context.Context, u *core.User, fc core.FlowConfig) (core.FlowConfig, []core.Item, error) {
	// Evict unloved previous _flows/<id>/ temporary tracks (auto-promoting any
	// favorited ones) and stage fresh external tracks within DownloadBudgetMB.
	staged := s.evictAndStageFlowTracks(ctx, u, fc)

	q := core.ItemQuery{
		Kinds: []core.ItemKind{core.KindTrack},
		Limit: core.MaxPageSize,
	}
	if !fc.LibraryID.IsZero() {
		q.LibraryIDs = []core.ID{fc.LibraryID}
	}
	var allTracks []core.Item
	for offset := 0; offset < 5000; offset += core.MaxPageSize {
		q.Offset = offset
		page, err := s.store.Items().Query(ctx, q)
		if err != nil {
			return fc, nil, err
		}
		for _, it := range page.Items {
			if !it.Virtual && u.CanAccess(&it) {
				allTracks = append(allTracks, it)
			}
		}
		if len(page.Items) < core.MaxPageSize {
			break
		}
	}

	// Build recency penalty from the user's last 7 days of plays + current flow playlist
	// so every rotation delivers genuinely fresh tracks instead of the same first N rows.
	recentPenalty := map[core.ID]float64{}
	since := time.Now().UTC().Add(-7 * 24 * time.Hour)
	if evs, _, err := s.store.PlayEvents().List(ctx, core.PlayEventQuery{UserID: u.ID, Since: &since, Limit: 500}); err == nil {
		for _, ev := range evs {
			if !ev.ItemID.IsZero() {
				recentPenalty[ev.ItemID] += 1.5
			}
		}
	}
	if !fc.PlaylistID.IsZero() {
		if links, err := s.store.Items().Links(ctx, fc.PlaylistID); err == nil {
			for _, lnk := range links {
				recentPenalty[lnk.ItemID] += 3.0
			}
		}
	}

	seedVal := strings.ToLower(strings.TrimSpace(fc.SeedValue))
	var pool []core.Item
	for _, it := range allTracks {
		match := seedVal == ""
		if !match {
			switch fc.SeedKind {
			case core.FlowSeedGenre:
				for _, g := range it.Genres {
					if strings.Contains(strings.ToLower(g), seedVal) {
						match = true
					}
				}
			case core.FlowSeedArtist:
				for _, a := range slices.Concat(it.Artists, it.AlbumArtists) {
					if strings.Contains(strings.ToLower(a), seedVal) {
						match = true
					}
				}
			default:
				match = strings.Contains(strings.ToLower(it.Name+" "+it.Album), seedVal)
			}
		}
		if match {
			pool = append(pool, it)
		}
	}
	if len(pool) == 0 {
		pool = allTracks
	}

	type scoredItem struct {
		it    core.Item
		score float64
	}
	scored := make([]scoredItem, len(pool))
	for i, it := range pool {
		// Random freshness score minus recency penalty gives diverse rotations.
		scored[i] = scoredItem{it: it, score: rand.Float64()*4.0 - recentPenalty[it.ID]}
	}
	slices.SortFunc(scored, func(a, b scoredItem) int {
		switch {
		case b.score > a.score:
			return 1
		case b.score < a.score:
			return -1
		default:
			return 0
		}
	})

	target := fc.TargetCount
	if target <= 0 {
		target = 25
	}
	seenPicked := make(map[core.ID]bool, target)
	picked := make([]core.Item, 0, target)
	for _, it := range staged {
		if len(picked) >= target {
			break
		}
		if !seenPicked[it.ID] {
			seenPicked[it.ID] = true
			picked = append(picked, it)
		}
	}
	for _, sc := range scored {
		if len(picked) >= target {
			break
		}
		if !seenPicked[sc.it.ID] {
			seenPicked[sc.it.ID] = true
			picked = append(picked, sc.it)
		}
	}

	now := time.Now().UTC()
	next := now.Add(time.Duration(max(fc.RotateEveryHours, 1)) * time.Hour)
	fc.LastRotatedAt = &now
	fc.NextRotateAt = &next
	if err := s.store.Flows().Put(ctx, &fc); err != nil {
		return fc, nil, err
	}
	if !fc.PlaylistID.IsZero() {
		links := make([]core.Link, len(picked))
		for i, it := range picked {
			links[i] = core.Link{ID: core.NewID(), ContainerID: fc.PlaylistID, ItemID: it.ID}
		}
		_ = s.store.Items().ReplaceLinks(ctx, fc.PlaylistID, links)
	}
	return fc, picked, nil
}

func (s *FlowService) PromoteFlowTrack(ctx context.Context, req *musicv1.PromoteFlowTrackRequest) (*musicv1.PromoteFlowTrackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil || !p.User.CanAccess(&it) {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	it, err = s.promoteFlowItem(ctx, &p.User, it)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pb, err := itemsToProto(ctx, s.store, []core.Item{it}, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.PromoteFlowTrackResponse_builder{Track: pb[0]}.Build(), nil
}

func flowToProto(f core.FlowConfig) *musicv1.Flow {
	b := musicv1.Flow_builder{
		Id:               proto.String(f.ID.String()),
		Name:             proto.String(f.Name),
		SeedKind:         proto.String(string(f.SeedKind)),
		SeedValue:        proto.String(f.SeedValue),
		TargetCount:      proto.Int32(int32(f.TargetCount)),
		RotateEveryHours: proto.Int32(int32(f.RotateEveryHours)),
		DownloadBudgetMb: proto.Int32(int32(f.DownloadBudgetMB)),
		Enabled:          proto.Bool(f.Enabled),
		CreatedAt:        timestamppb.New(f.CreatedAt),
	}
	if !f.LibraryID.IsZero() {
		b.LibraryId = proto.String(f.LibraryID.String())
	}
	if !f.PlaylistID.IsZero() {
		b.PlaylistId = proto.String(f.PlaylistID.String())
	}
	if f.LastRotatedAt != nil {
		b.LastRotatedAt = timestamppb.New(*f.LastRotatedAt)
	}
	if f.NextRotateAt != nil {
		b.NextRotateAt = timestamppb.New(*f.NextRotateAt)
	}
	return b.Build()
}

// ============================================================================
// MusicStatsService
// ============================================================================

// MusicStatsService implements mavio.music.v1.MusicStatsService.
type MusicStatsService struct {
	store    core.Store
	activity interface{ Publish(core.Activity) }
}

var _ musicv1connect.MusicStatsServiceHandler = (*MusicStatsService)(nil)

// NewMusicStatsService returns a MusicStatsService backed by store.
func NewMusicStatsService(store core.Store) *MusicStatsService {
	return &MusicStatsService{store: store}
}

// SetActivity connects the server activity/event bus so completed music plays
// emit playback.completed events to ListenBrainz scrobbling.
func (s *MusicStatsService) SetActivity(pub interface{ Publish(core.Activity) }) {
	s.activity = pub
}

func (s *MusicStatsService) incrementLocalUserDataPlay(ctx context.Context, userID, itemID core.ID, at time.Time) {
	if itemID.IsZero() || userID.IsZero() {
		return
	}
	d, err := s.store.UserData().Get(ctx, userID, itemID)
	if err != nil {
		d = core.UserData{UserID: userID, ItemID: itemID}
	}
	d.PlayCount++
	d.Played = true
	d.LastPlayedAt = &at
	_ = s.store.UserData().Put(ctx, &d)
}

func (s *MusicStatsService) buildPlayActivityAttrs(ctx context.Context, ev *core.PlayEvent, title, artist, album string) map[string]string {
	attrs := map[string]string{
		"kind":          "track",
		"title":         title,
		"artist":        artist,
		"album":         album,
		"play_event_id": ev.ID.String(),
	}
	if ev.TrackDuration > 0 {
		attrs["duration_ms"] = strconv.FormatInt(ev.TrackDuration.Milliseconds(), 10)
	}
	if !ev.ItemID.IsZero() && s.store != nil {
		if it, err := s.store.Items().Get(ctx, ev.ItemID); err == nil && len(it.ExternalIDs) > 0 {
			for _, k := range []core.Provider{
				core.ProviderMusicBrainzTrack,
				core.ProviderMusicBrainzAlbum,
				core.ProviderMusicBrainzReleaseGroup,
				core.ProviderMusicBrainzArtist,
			} {
				if v := strings.TrimSpace(it.ExternalIDs[k]); v != "" {
					attrs[string(k)] = v
				}
			}
		}
	}
	if attrs["musicbrainz_track"] == "" && (ev.ExternalIDKey == "musicbrainz_track" || ev.ExternalIDKey == "musicbrainz") && strings.TrimSpace(ev.ExternalID) != "" {
		attrs["musicbrainz_track"] = strings.TrimSpace(ev.ExternalID)
	}
	return attrs
}

func (s *MusicStatsService) publishStartedPlay(ctx context.Context, ev *core.PlayEvent, title, artist, album string) {
	if s.activity == nil || ev == nil || ev.Imported || title == "" || artist == "" {
		return
	}
	s.activity.Publish(core.Activity{
		ID:         core.NewID(),
		Type:       "playback.started",
		UserID:     ev.UserID,
		Time:       ev.PlayedAt,
		Title:      artist + " - " + title,
		Attributes: s.buildPlayActivityAttrs(ctx, ev, title, artist, album),
	})
}

func (s *MusicStatsService) publishCompletedPlay(ctx context.Context, ev *core.PlayEvent, title, artist, album string) {
	if s.activity == nil || ev == nil || !ev.Completed || ev.Imported || title == "" || artist == "" {
		return
	}
	// MarkScrobbled is deferred until an event consumer plugin confirms
	// delivery via Manager's OnEventsDelivered hook (matched by play_event_id).
	s.activity.Publish(core.Activity{
		ID:         core.NewID(),
		Type:       "playback.completed",
		UserID:     ev.UserID,
		Time:       ev.PlayedAt,
		Title:      artist + " - " + title,
		Attributes: s.buildPlayActivityAttrs(ctx, ev, title, artist, album),
	})
}

// RetryUnscrobbled dispatches any previously completed, unscrobbled music play
// events through the activity bus. Events are marked scrobbled once a plugin
// confirms delivery; events missing metadata are marked skipped so they do not
// block the retry queue indefinitely.
func (s *MusicStatsService) RetryUnscrobbled(ctx context.Context) int {
	if s == nil || s.store == nil || s.activity == nil {
		return 0
	}
	// Filter retries to users who have linked an active scrobble credential so
	// unlinked family members' plays never starve linked users' retry window.
	var filterUsers []core.ID
	hasShared := false
	seen := map[core.ID]bool{}
	queriedOK := false
	for _, scrobblePlugin := range []string{"dev.mavio.music-listenbrainz"} {
		creds, cerr := s.store.PluginAccounts().ListByPlugin(ctx, scrobblePlugin)
		if cerr != nil {
			continue
		}
		queriedOK = true
		for _, c := range creds {
			if c.Status != core.PluginAccountConnected && c.Status != core.PluginAccountExpiring {
				continue
			}
			if c.Scope == core.SharedAccountScope {
				hasShared = true
				break
			}
			if !c.UserID.IsZero() && !seen[c.UserID] {
				seen[c.UserID] = true
				filterUsers = append(filterUsers, c.UserID)
			}
		}
		if hasShared {
			break
		}
	}
	if queriedOK {
		if !hasShared && len(filterUsers) == 0 {
			return 0
		}
		if hasShared {
			filterUsers = nil
		}
	}
	evs, err := s.store.PlayEvents().Unscrobbled(ctx, 100, filterUsers...)
	if err != nil || len(evs) == 0 {
		return 0
	}
	var dispatched int
	var unresolvable []core.ID
	for _, ev := range evs {
		title := ev.Title
		artist := ev.ArtistName
		album := ev.AlbumName
		if (title == "" || artist == "") && !ev.ItemID.IsZero() {
			if it, gerr := s.store.Items().Get(ctx, ev.ItemID); gerr == nil {
				if title == "" {
					title = it.Name
				}
				if artist == "" && len(it.Artists) > 0 {
					artist = it.Artists[0]
				}
				if album == "" {
					album = it.Album
				}
			}
		}
		if title != "" && artist != "" {
			s.activity.Publish(core.Activity{
				ID:     core.NewID(),
				Type:   "playback.completed",
				UserID: ev.UserID,
				Time:   ev.PlayedAt,
				Title:  artist + " - " + title,
				Attributes: map[string]string{
					"kind":          "track",
					"title":         title,
					"artist":        artist,
					"album":         album,
					"play_event_id": ev.ID.String(),
				},
			})
			dispatched++
		} else {
			unresolvable = append(unresolvable, ev.ID)
		}
	}
	if len(unresolvable) > 0 {
		_ = s.store.PlayEvents().MarkScrobbled(ctx, unresolvable...)
	}
	return dispatched
}

func (s *MusicStatsService) RecordPlayEvent(ctx context.Context, req *musicv1.RecordPlayEventRequest) (*musicv1.RecordPlayEventResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	it, err := s.store.Items().Get(ctx, itemID)
	if err != nil || !p.User.CanAccess(&it) {
		return nil, connect.NewError(connect.CodeNotFound, core.ErrNotFound.Error()).WithCause(core.ErrNotFound)
	}
	artist := ""
	if len(it.Artists) > 0 {
		artist = it.Artists[0]
	} else if len(it.AlbumArtists) > 0 {
		artist = it.AlbumArtists[0]
	}
	var durPlayed time.Duration
	if req.HasDurationPlayed() {
		durPlayed = req.GetDurationPlayed().AsDuration()
	}
	contentKind := strings.TrimSpace(req.GetContentKind())
	if contentKind == "" {
		if it.Kind == core.KindMusicVideo {
			if it.Runtime > 15*time.Minute {
				contentKind = core.PlayContentConcert
			} else {
				contentKind = core.PlayContentMV
			}
		} else {
			contentKind = core.PlayContentTrack
		}
	}
	contentKind = core.NormalizePlayContentKind(contentKind)
	now := time.Now().UTC()
	ev := core.PlayEvent{
		UserID:         p.User.ID,
		ItemID:         it.ID,
		AlbumID:        it.ParentID,
		ArtistName:     artist,
		Title:          it.Name,
		AlbumName:      it.Album,
		PlayedAt:       now,
		DurationPlayed: durPlayed,
		TrackDuration:  it.Runtime,
		Completed:      req.GetCompleted(),
		Source:         req.GetSource(),
		ContentKind:    contentKind,
	}
	if err := s.store.PlayEvents().Add(ctx, &ev); err != nil {
		return nil, connectError(ctx, err)
	}
	if ev.Completed {
		s.incrementLocalUserDataPlay(ctx, p.User.ID, it.ID, now)
		if ev.ContentKind != core.PlayContentConcert {
			s.publishCompletedPlay(ctx, &ev, it.Name, artist, it.Album)
		}
	} else if ev.ContentKind == core.PlayContentTrack && durPlayed < 5*time.Second {
		s.publishStartedPlay(ctx, &ev, it.Name, artist, it.Album)
	}
	return musicv1.RecordPlayEventResponse_builder{EventId: proto.String(ev.ID.String())}.Build(), nil
}

func (s *MusicStatsService) RecordOnlinePlayEvent(ctx context.Context, req *musicv1.RecordOnlinePlayEventRequest) (*musicv1.RecordOnlinePlayEventResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tr := req.GetTrack()
	if tr == nil || strings.TrimSpace(tr.GetTitle()) == "" {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "online track title is required")
	}
	var itemID core.ID
	if rawLocal := strings.TrimSpace(tr.GetLocalItemId()); rawLocal != "" {
		if id, perr := core.ParseID(rawLocal); perr == nil {
			itemID = id
		}
	}
	extKey := strings.TrimSpace(tr.GetPluginId()) + ":" + strings.TrimSpace(tr.GetExternalIdKey()) + ":" + strings.TrimSpace(tr.GetExternalId())
	if strings.Trim(extKey, ":") == "" {
		extKey = "online:" + strings.ToLower(strings.TrimSpace(tr.GetTitle())) + "|" + strings.ToLower(strings.TrimSpace(tr.GetArtist()))
	}
	var durPlayed time.Duration
	if req.HasDurationPlayed() {
		durPlayed = req.GetDurationPlayed().AsDuration()
	}
	src := strings.TrimSpace(req.GetSource())
	if src == "" {
		src = "streaming"
	}
	contentKind := strings.TrimSpace(req.GetContentKind())
	if contentKind == "" {
		if tr.GetIsVideo() {
			if tr.GetDurationMs() > 15*60*1000 {
				contentKind = core.PlayContentConcert
			} else {
				contentKind = core.PlayContentMV
			}
		} else {
			contentKind = core.PlayContentTrack
		}
	}
	contentKind = core.NormalizePlayContentKind(contentKind)
	now := time.Now().UTC()
	ev := core.PlayEvent{
		UserID:         p.User.ID,
		ItemID:         itemID,
		ArtistName:     strings.TrimSpace(tr.GetArtist()),
		PlayedAt:       now,
		DurationPlayed: durPlayed,
		TrackDuration:  time.Duration(tr.GetDurationMs()) * time.Millisecond,
		Completed:      req.GetCompleted(),
		Source:         src,
		ContentKind:    contentKind,
		ExternalKey:    extKey,
		PluginID:       strings.TrimSpace(tr.GetPluginId()),
		PluginName:     strings.TrimSpace(tr.GetPluginName()),
		ExternalIDKey:  strings.TrimSpace(tr.GetExternalIdKey()),
		ExternalID:     strings.TrimSpace(tr.GetExternalId()),
		Title:          strings.TrimSpace(tr.GetTitle()),
		AlbumName:      strings.TrimSpace(tr.GetAlbum()),
		CoverURL:       strings.TrimSpace(tr.GetCoverUrl()),
		ArtistID:       strings.TrimSpace(tr.GetArtistId()),
		AlbumExtID:     strings.TrimSpace(tr.GetAlbumId()),
	}
	if err := s.store.PlayEvents().Add(ctx, &ev); err != nil {
		return nil, connectError(ctx, err)
	}
	if ev.Completed {
		if !itemID.IsZero() {
			s.incrementLocalUserDataPlay(ctx, p.User.ID, itemID, now)
		}
		if ev.ContentKind != core.PlayContentConcert {
			s.publishCompletedPlay(ctx, &ev, ev.Title, ev.ArtistName, ev.AlbumName)
		}
	} else if ev.ContentKind == core.PlayContentTrack && durPlayed < 5*time.Second {
		s.publishStartedPlay(ctx, &ev, ev.Title, ev.ArtistName, ev.AlbumName)
	}
	return musicv1.RecordOnlinePlayEventResponse_builder{EventId: proto.String(ev.ID.String())}.Build(), nil
}

func (s *MusicStatsService) GetMusicStats(ctx context.Context, req *musicv1.GetMusicStatsRequest) (*musicv1.GetMusicStatsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	q := core.PlayEventQuery{UserID: p.User.ID, ExcludeImported: true, Limit: 5000}
	if days := req.GetDays(); days > 0 {
		since := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)
		q.Since = &since
	}
	evs, _, err := s.store.PlayEvents().List(ctx, q)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = 20
	}

	type agg struct {
		count int
		dur   time.Duration
	}
	trackAgg := map[core.ID]*agg{}
	repeatAgg := map[core.ID]*agg{}
	artistAgg := map[string]*agg{}
	unifiedCount := map[string]int{}
	unifiedRepeatCount := map[string]int{}
	unifiedRepeatSample := map[string]core.PlayEvent{}
	var totalPlays int32
	var totalDur time.Duration
	repeatCutoff := time.Now().UTC().Add(-14 * 24 * time.Hour)
	var recentIDs []core.ID
	seenRecent := map[core.ID]bool{}
	var recentUnifiedEvs []core.PlayEvent
	seenUnified := map[string]bool{}

	for _, ev := range evs {
		// Imported historical listening records seed Taste Groups without
		// polluting recent 30-day listening statistics or On Repeat.
		if ev.Imported || ev.Source == "import" {
			continue
		}
		isConcert := ev.ContentKind == core.PlayContentConcert
		if !isConcert {
			totalPlays++
			totalDur += ev.DurationPlayed
			if ev.ArtistName != "" {
				if artistAgg[ev.ArtistName] == nil {
					artistAgg[ev.ArtistName] = &agg{}
				}
				artistAgg[ev.ArtistName].count++
				artistAgg[ev.ArtistName].dur += ev.DurationPlayed
			}
		}
		uKey := ev.ExternalKey
		if !ev.ItemID.IsZero() {
			uKey = "item:" + ev.ItemID.String()
			if !isConcert {
				if trackAgg[ev.ItemID] == nil {
					trackAgg[ev.ItemID] = &agg{}
				}
				trackAgg[ev.ItemID].count++
				trackAgg[ev.ItemID].dur += ev.DurationPlayed
				if ev.PlayedAt.After(repeatCutoff) {
					if repeatAgg[ev.ItemID] == nil {
						repeatAgg[ev.ItemID] = &agg{}
					}
					repeatAgg[ev.ItemID].count++
					repeatAgg[ev.ItemID].dur += ev.DurationPlayed
				}
			}
			if !seenRecent[ev.ItemID] && len(recentIDs) < limit {
				seenRecent[ev.ItemID] = true
				recentIDs = append(recentIDs, ev.ItemID)
			}
		}
		if uKey != "" {
			if !isConcert {
				unifiedCount[uKey]++
				if ev.PlayedAt.After(repeatCutoff) {
					unifiedRepeatCount[uKey]++
					if _, exists := unifiedRepeatSample[uKey]; !exists {
						unifiedRepeatSample[uKey] = ev
					}
				}
			}
			if !seenUnified[uKey] && len(recentUnifiedEvs) < limit {
				seenUnified[uKey] = true
				recentUnifiedEvs = append(recentUnifiedEvs, ev)
			}
		}
	}

	rankIDs := func(m map[core.ID]*agg) []core.ID {
		ids := make([]core.ID, 0, len(m))
		for id := range m {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b core.ID) int { return m[b].count - m[a].count })
		if len(ids) > limit {
			ids = ids[:limit]
		}
		return ids
	}

	topIDs := rankIDs(trackAgg)
	onRepeatIDs := rankIDs(repeatAgg)

	allNeeded := map[core.ID]bool{}
	for _, id := range append(append(topIDs, onRepeatIDs...), recentIDs...) {
		allNeeded[id] = true
	}
	var loaded []core.Item
	for id := range allNeeded {
		if it, err := s.store.Items().Get(ctx, id); err == nil && p.User.CanAccess(&it) {
			loaded = append(loaded, it)
		}
	}
	pbItems, err := itemsToProto(ctx, s.store, loaded, p.User.IsAdmin(), p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbByID := make(map[string]*libraryv1.Item, len(pbItems))
	for _, pi := range pbItems {
		pbByID[pi.GetId()] = pi
	}

	buildRanked := func(ids []core.ID, m map[core.ID]*agg) []*musicv1.RankedPlayItem {
		out := make([]*musicv1.RankedPlayItem, 0, len(ids))
		for _, id := range ids {
			pi := pbByID[id.String()]
			if pi == nil {
				continue
			}
			a := m[id]
			if a == nil {
				a = &agg{}
			}
			out = append(out, musicv1.RankedPlayItem_builder{
				Item:          pi,
				PlayCount:     proto.Int32(int32(a.count)),
				TotalDuration: durationpb.New(a.dur),
			}.Build())
		}
		return out
	}

	buildUnifiedRecord := func(ev core.PlayEvent, count int) *musicv1.UnifiedPlayRecord {
		if !ev.ItemID.IsZero() {
			if pi := pbByID[ev.ItemID.String()]; pi != nil {
				return musicv1.UnifiedPlayRecord_builder{
					IsLocal:   proto.Bool(true),
					Item:      pi,
					PlayedAt:  timestamppb.New(ev.PlayedAt),
					PlayCount: proto.Int32(int32(count)),
				}.Build()
			}
		}
		if ev.Title == "" {
			return nil
		}
		ot := musicv1.OnlineMusicTrack_builder{
			PluginId:      proto.String(ev.PluginID),
			PluginName:    proto.String(ev.PluginName),
			ExternalIdKey: proto.String(ev.ExternalIDKey),
			ExternalId:    proto.String(ev.ExternalID),
			Title:         proto.String(ev.Title),
			Artist:        proto.String(ev.ArtistName),
			ArtistId:      proto.String(ev.ArtistID),
			Album:         proto.String(ev.AlbumName),
			AlbumId:       proto.String(ev.AlbumExtID),
			CoverUrl:      proto.String(ev.CoverURL),
			DurationMs:    proto.Int64(ev.TrackDuration.Milliseconds()),
			Kind:          proto.String("track"),
		}.Build()
		return musicv1.UnifiedPlayRecord_builder{
			IsLocal:     proto.Bool(false),
			OnlineTrack: ot,
			PlayedAt:    timestamppb.New(ev.PlayedAt),
			PlayCount:   proto.Int32(int32(count)),
		}.Build()
	}

	recentUnified := make([]*musicv1.UnifiedPlayRecord, 0, len(recentUnifiedEvs))
	for _, ev := range recentUnifiedEvs {
		uKey := ev.ExternalKey
		if !ev.ItemID.IsZero() {
			uKey = "item:" + ev.ItemID.String()
		}
		if rec := buildUnifiedRecord(ev, unifiedCount[uKey]); rec != nil {
			recentUnified = append(recentUnified, rec)
		}
	}

	repeatKeys := make([]string, 0, len(unifiedRepeatCount))
	for k := range unifiedRepeatCount {
		repeatKeys = append(repeatKeys, k)
	}
	slices.SortFunc(repeatKeys, func(a, b string) int { return unifiedRepeatCount[b] - unifiedRepeatCount[a] })
	if len(repeatKeys) > limit {
		repeatKeys = repeatKeys[:limit]
	}
	unifiedOnRepeat := make([]*musicv1.UnifiedPlayRecord, 0, len(repeatKeys))
	for _, k := range repeatKeys {
		if rec := buildUnifiedRecord(unifiedRepeatSample[k], unifiedRepeatCount[k]); rec != nil {
			unifiedOnRepeat = append(unifiedOnRepeat, rec)
		}
	}

	artistNames := make([]string, 0, len(artistAgg))
	for name := range artistAgg {
		artistNames = append(artistNames, name)
	}
	slices.SortFunc(artistNames, func(a, b string) int { return artistAgg[b].count - artistAgg[a].count })
	if len(artistNames) > limit {
		artistNames = artistNames[:limit]
	}
	topArtists := make([]*musicv1.RankedArtistPlay, 0, len(artistNames))
	for _, name := range artistNames {
		a := artistAgg[name]
		topArtists = append(topArtists, musicv1.RankedArtistPlay_builder{
			ArtistName:    proto.String(name),
			PlayCount:     proto.Int32(int32(a.count)),
			TotalDuration: durationpb.New(a.dur),
		}.Build())
	}

	return musicv1.GetMusicStatsResponse_builder{
		TotalPlays:         proto.Int32(totalPlays),
		TotalListeningTime: durationpb.New(totalDur),
		TopTracks:          buildRanked(topIDs, trackAgg),
		OnRepeat:           buildRanked(onRepeatIDs, repeatAgg),
		TopArtists:         topArtists,
		RecentPlays:        buildRanked(recentIDs, trackAgg),
		RecentUnifiedPlays: recentUnified,
		UnifiedOnRepeat:    unifiedOnRepeat,
	}.Build(), nil
}

func (s *MusicStatsService) GetTasteProfile(ctx context.Context, _ *musicv1.GetTasteProfileRequest) (*musicv1.GetTasteProfileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tp, err := s.store.MusicTaste().Get(ctx, p.User.ID)
	if errors.Is(err, core.ErrNotFound) {
		rebuilt, rerr := s.rebuildTaste(ctx, &p.User)
		if rerr != nil {
			return nil, connectError(ctx, rerr)
		}
		tp = rebuilt
	} else if err != nil {
		return nil, connectError(ctx, err)
	}
	groups, err := s.tasteGroupsToProto(ctx, &p.User, tp.Groups)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.GetTasteProfileResponse_builder{
		TopGenres:  tp.TopGenres,
		Groups:     groups,
		ComputedAt: timestamppb.New(tp.ComputedAt),
	}.Build(), nil
}

func (s *MusicStatsService) RebuildTasteProfile(ctx context.Context, _ *musicv1.RebuildTasteProfileRequest) (*musicv1.RebuildTasteProfileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tp, err := s.rebuildTaste(ctx, &p.User)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	groups, err := s.tasteGroupsToProto(ctx, &p.User, tp.Groups)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return musicv1.RebuildTasteProfileResponse_builder{
		TopGenres:  tp.TopGenres,
		Groups:     groups,
		ComputedAt: timestamppb.New(tp.ComputedAt),
	}.Build(), nil
}

func (s *MusicStatsService) rebuildTaste(ctx context.Context, u *core.User) (core.MusicTasteProfile, error) {
	// Weight personal track seeds from the user's own listening history
	// (including imported history) and personal library shelf before falling
	// back to accessible library tracks on cold start.
	seedWeights := map[core.ID]int{}
	if evs, _, err := s.store.PlayEvents().List(ctx, core.PlayEventQuery{UserID: u.ID, ExcludeConcerts: true, Limit: 2000}); err == nil {
		for _, ev := range evs {
			if !ev.ItemID.IsZero() {
				seedWeights[ev.ItemID]++
			}
		}
	}
	if shelf, _, err := s.store.UserLibrary().List(ctx, u.ID, core.KindTrack, 500, 0); err == nil {
		for _, e := range shelf {
			seedWeights[e.ItemID] += 3
		}
	}

	var analyses []core.AudioAnalysis
	var items map[core.ID]core.Item
	if len(seedWeights) > 0 {
		seedIDs := make([]core.ID, 0, len(seedWeights))
		for id := range seedWeights {
			seedIDs = append(seedIDs, id)
		}
		slices.SortFunc(seedIDs, func(a, b core.ID) int { return seedWeights[b] - seedWeights[a] })
		if len(seedIDs) > 500 {
			seedIDs = seedIDs[:500]
		}
		items = batchLoadAccessibleItems(ctx, s.store, u, seedIDs)
		if am, err := s.store.AudioAnalyses().GetMany(ctx, seedIDs); err == nil {
			for _, id := range seedIDs {
				if a, ok := am[id]; ok {
					if _, hasItem := items[id]; hasItem {
						analyses = append(analyses, a)
					}
				}
			}
		}
	}
	if len(analyses) == 0 {
		var err error
		analyses, err = s.store.AudioAnalyses().ListAll(ctx, core.NilID, 500)
		if err != nil {
			return core.MusicTasteProfile{}, err
		}
		ids := make([]core.ID, 0, len(analyses))
		for _, a := range analyses {
			ids = append(ids, a.ItemID)
		}
		items = batchLoadAccessibleItems(ctx, s.store, u, ids)
	}

	genreCounts := map[string]int{}
	for id, it := range items {
		w := max(seedWeights[id], 1)
		for _, g := range it.Genres {
			genreCounts[g] += w
		}
	}
	groups := acmusic.ClusterTasteGroups(analyses, items)
	topGenres := make([]string, 0, len(genreCounts))
	for g := range genreCounts {
		topGenres = append(topGenres, g)
	}
	slices.SortFunc(topGenres, func(a, b string) int { return genreCounts[b] - genreCounts[a] })
	if len(topGenres) > 10 {
		topGenres = topGenres[:10]
	}
	tp := core.MusicTasteProfile{
		UserID:     u.ID,
		TopGenres:  topGenres,
		Groups:     groups,
		ComputedAt: time.Now().UTC(),
	}
	if err := s.store.MusicTaste().Put(ctx, &tp); err != nil {
		return core.MusicTasteProfile{}, err
	}
	return tp, nil
}

func (s *MusicStatsService) tasteGroupsToProto(ctx context.Context, u *core.User, groups []core.TasteGroup) ([]*musicv1.TasteGroup, error) {
	out := make([]*musicv1.TasteGroup, 0, len(groups))
	for _, g := range groups {
		var loaded []core.Item
		for _, id := range g.TrackIDs {
			if len(loaded) >= 12 {
				break
			}
			if it, err := s.store.Items().Get(ctx, id); err == nil && u.CanAccess(&it) {
				loaded = append(loaded, it)
			}
		}
		pbItems, err := itemsToProto(ctx, s.store, loaded, u.IsAdmin(), u.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, musicv1.TasteGroup_builder{
			Id:          proto.String(g.ID),
			Name:        proto.String(g.Name),
			Description: proto.String(g.Description),
			SeedTags:    g.SeedTags,
			Tracks:      pbItems,
			MeanBpm:     proto.Float64(g.MeanBPM),
			MeanEnergy:  proto.Float64(g.MeanEnergy),
			MeanValence: proto.Float64(g.MeanValence),
		}.Build())
	}
	return out, nil
}

func (s *MusicStatsService) ImportListeningHistory(ctx context.Context, req *musicv1.ImportListeningHistoryRequest) (*musicv1.ImportListeningHistoryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	type rawPlay struct {
		Artist   string
		Track    string
		PlayedAt time.Time
		Dur      time.Duration
	}
	var parsed []rawPlay

	switch strings.ToLower(strings.TrimSpace(req.GetFormat())) {
	case "spotify_json":
		var rows []struct {
			EndTime    string `json:"endTime"`
			TS         string `json:"ts"`
			ArtistName string `json:"artistName"`
			TrackName  string `json:"trackName"`
			MasterArt  string `json:"master_metadata_album_artist_name"`
			MasterTrk  string `json:"master_metadata_track_name"`
			MSPlayed   int64  `json:"msPlayed"`
			MSPlayed2  int64  `json:"ms_played"`
		}
		if err := json.Unmarshal(req.GetPayload(), &rows); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		for _, r := range rows {
			art := r.ArtistName
			if art == "" {
				art = r.MasterArt
			}
			trk := r.TrackName
			if trk == "" {
				trk = r.MasterTrk
			}
			ms := r.MSPlayed
			if ms == 0 {
				ms = r.MSPlayed2
			}
			at := time.Now().UTC()
			if t, err := time.Parse(time.RFC3339, r.TS); err == nil {
				at = t.UTC()
			} else if t, err := time.Parse("2006-01-02 15:04", r.EndTime); err == nil {
				at = t.UTC()
			}
			if trk != "" {
				parsed = append(parsed, rawPlay{Artist: art, Track: trk, PlayedAt: at, Dur: time.Duration(ms) * time.Millisecond})
			}
		}
	case "listenbrainz_json":
		type lbListen struct {
			ListenedAt    int64 `json:"listened_at"`
			TrackMetadata struct {
				ArtistName  string `json:"artist_name"`
				TrackName   string `json:"track_name"`
				ReleaseName string `json:"release_name"`
			} `json:"track_metadata"`
		}
		rawStr := strings.TrimSpace(string(req.GetPayload()))
		var rows []lbListen
		if strings.HasPrefix(rawStr, "[") {
			if err := json.Unmarshal([]byte(rawStr), &rows); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
			}
		} else {
			for _, line := range strings.Split(rawStr, "\n") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				var row lbListen
				if err := json.Unmarshal([]byte(line), &row); err == nil {
					rows = append(rows, row)
				}
			}
		}
		for _, r := range rows {
			if r.TrackMetadata.TrackName == "" {
				continue
			}
			at := time.Now().UTC()
			if r.ListenedAt > 0 {
				at = time.Unix(r.ListenedAt, 0).UTC()
			}
			parsed = append(parsed, rawPlay{
				Artist:   r.TrackMetadata.ArtistName,
				Track:    r.TrackMetadata.TrackName,
				PlayedAt: at,
				Dur:      3 * time.Minute,
			})
		}
	case "csv":
		r := csv.NewReader(strings.NewReader(string(req.GetPayload())))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
		}
		for i, row := range recs {
			if len(row) < 2 {
				continue
			}
			artist := strings.TrimSpace(row[0])
			track := strings.TrimSpace(row[1])
			if i == 0 && (strings.EqualFold(artist, "artist") || strings.EqualFold(track, "track")) {
				continue
			}
			if track == "" {
				continue
			}
			playedAt := time.Now().UTC()
			if len(row) >= 3 {
				if t, ok := parseImportTimestamp(row[2]); ok {
					playedAt = t
				}
			}
			dur := 3 * time.Minute
			if len(row) >= 4 {
				if rawMS := strings.TrimSpace(row[3]); rawMS != "" {
					if ms, perr := strconv.ParseInt(rawMS, 10, 64); perr == nil && ms >= 0 {
						// Mirror Spotify JSON import behavior: ignore accidental <30s skips.
						if ms < 30_000 {
							continue
						}
						dur = time.Duration(ms) * time.Millisecond
					}
				}
			}
			parsed = append(parsed, rawPlay{Artist: artist, Track: track, PlayedAt: playedAt, Dur: dur})
		}
	default:
		return nil, connect.Errorf(connect.CodeInvalidArgument, "unsupported format %q", req.GetFormat())
	}

	index := map[string]core.Item{}
	for offset := 0; offset < 20_000; offset += core.MaxPageSize {
		page, err := s.store.Items().Query(ctx, core.ItemQuery{
			Kinds:  []core.ItemKind{core.KindTrack},
			Limit:  core.MaxPageSize,
			Offset: offset,
		})
		if err != nil {
			return nil, connectError(ctx, err)
		}
		for _, it := range page.Items {
			if it.Virtual || !p.User.CanAccess(&it) {
				continue
			}
			art := ""
			if len(it.Artists) > 0 {
				art = it.Artists[0]
			}
			k := acmusic.NormalizeText(art) + "|" + acmusic.NormalizeText(it.Name)
			index[k] = it
		}
		if len(page.Items) < core.MaxPageSize {
			break
		}
	}

	imported, unmatched := 0, 0
	for _, rp := range parsed {
		k := acmusic.NormalizeText(rp.Artist) + "|" + acmusic.NormalizeText(rp.Track)
		ev := core.PlayEvent{
			UserID:         p.User.ID,
			ArtistName:     rp.Artist,
			Title:          rp.Track,
			PlayedAt:       rp.PlayedAt,
			DurationPlayed: rp.Dur,
			Completed:      true,
			Source:         "import",
			Scrobbled:      true,
			Imported:       true,
		}
		if it, ok := index[k]; ok {
			ev.ItemID = it.ID
			ev.AlbumID = it.ParentID
			ev.TrackDuration = it.Runtime
		} else {
			ev.ExternalKey = "import:" + k
			unmatched++
		}
		if err := s.store.PlayEvents().Add(ctx, &ev); err == nil {
			imported++
		}
	}
	return musicv1.ImportListeningHistoryResponse_builder{
		ImportedCount:  proto.Int32(int32(imported)),
		UnmatchedCount: proto.Int32(int32(unmatched)),
	}.Build(), nil
}

func parseImportTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1e12 {
			return time.UnixMilli(n).UTC(), true
		}
		return time.Unix(n, 0).UTC(), true
	}
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func batchLoadAccessibleItems(ctx context.Context, st core.Store, u *core.User, ids []core.ID) map[core.ID]core.Item {
	out := make(map[core.ID]core.Item, len(ids))
	if len(ids) == 0 {
		return out
	}
	seen := make(map[core.ID]struct{}, len(ids))
	unique := make([]core.ID, 0, len(ids))
	for _, id := range ids {
		if id.IsZero() {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			unique = append(unique, id)
		}
	}
	loaded, err := st.Items().GetMany(ctx, unique)
	if err != nil {
		return out
	}
	for id, it := range loaded {
		if u == nil || u.CanAccess(&it) {
			out[id] = it
		}
	}
	return out
}
