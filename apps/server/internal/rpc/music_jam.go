package rpc

import (
	"context"
	"crypto/rand"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/core"
	musicv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/music/v1/musicv1connect"
)

const (
	jamCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	jamIdleTTL      = 6 * time.Hour
)

type jamParticipant struct {
	userID   core.ID
	userName string
	isHost   bool
	joinedAt time.Time
}

type jamQueueItem struct {
	id          string
	addedByID   core.ID
	addedByName string
	itemID      string
	onlineTrack *musicv1.OnlineMusicTrack
	mediaType   string
	mvID        string
	addedAt     time.Time
}

type jamRoom struct {
	code         string
	name         string
	hostUserID   core.ID
	hostName     string
	participants []jamParticipant
	queue        []jamQueueItem
	currentIndex int32
	playing      bool
	positionMs   int64
	updatedAt    time.Time
}

// MusicJamService coordinates collaborative multi-user listening rooms with
// shared mixed (local + streaming) queues and synchronized playback state.
type MusicJamService struct {
	mu    sync.RWMutex
	store core.Store
	rooms map[string]*jamRoom
	now   func() time.Time
}

var _ musicv1connect.MusicJamServiceHandler = (*MusicJamService)(nil)

// NewMusicJamService returns an in-memory MusicJamService. Passing store
// enables library access verification for local item_ids queued into rooms.
func NewMusicJamService(store ...core.Store) *MusicJamService {
	var st core.Store
	if len(store) > 0 {
		st = store[0]
	}
	return &MusicJamService{
		store: st,
		rooms: make(map[string]*jamRoom),
		now:   func() time.Time { return time.Now().UTC() },
	}
}

func (s *MusicJamService) validateLocalAccess(ctx context.Context, u *core.User, rawItemID string) error {
	if rawItemID == "" || s.store == nil {
		return nil
	}
	id, err := core.ParseID(rawItemID)
	if err != nil {
		return connect.Errorf(connect.CodeInvalidArgument, "invalid item_id: %v", err)
	}
	it, err := s.store.Items().Get(ctx, id)
	if err != nil || !u.CanAccess(&it) {
		return connect.NewError(connect.CodePermissionDenied, "item not accessible")
	}
	return nil
}

func (s *MusicJamService) genCodeLocked() string {
	var raw [6]byte
	for range 16 {
		_, _ = rand.Read(raw[:])
		var b strings.Builder
		b.Grow(6)
		for _, v := range raw {
			b.WriteByte(jamCodeAlphabet[int(v)%len(jamCodeAlphabet)])
		}
		code := b.String()
		if _, exists := s.rooms[code]; !exists {
			return code
		}
	}
	return core.NewID().String()[:6]
}

func (s *MusicJamService) pruneLocked(now time.Time) {
	for code, r := range s.rooms {
		if now.Sub(r.updatedAt) > jamIdleTTL || len(r.participants) == 0 {
			delete(s.rooms, code)
		}
	}
}

func (r *jamRoom) advanceClockLocked(now time.Time) {
	if r.playing && !r.updatedAt.IsZero() {
		if elapsed := now.Sub(r.updatedAt).Milliseconds(); elapsed > 0 {
			r.positionMs += elapsed
		}
	}
	r.updatedAt = now
}

func snapshotJamRoom(r *jamRoom, now time.Time) *musicv1.JamSession {
	parts := make([]*musicv1.JamParticipant, len(r.participants))
	for i, p := range r.participants {
		parts[i] = musicv1.JamParticipant_builder{
			UserId:   proto.String(p.userID.String()),
			UserName: proto.String(p.userName),
			IsHost:   proto.Bool(p.isHost),
			JoinedAt: timestamppb.New(p.joinedAt),
		}.Build()
	}
	q := make([]*musicv1.JamQueueEntry, len(r.queue))
	for i, e := range r.queue {
		q[i] = musicv1.JamQueueEntry_builder{
			Id:            proto.String(e.id),
			AddedByUserId: proto.String(e.addedByID.String()),
			AddedByName:   proto.String(e.addedByName),
			ItemId:        proto.String(e.itemID),
			OnlineTrack:   e.onlineTrack,
			MediaType:     proto.String(core.NormalizeTrackMediaType(e.mediaType)),
			MvId:          proto.String(e.mvID),
			AddedAt:       timestamppb.New(e.addedAt),
		}.Build()
	}
	// Extrapolate live playback position while playing so late joiners and
	// polling members stay synchronized with the host's actual wall-clock
	// playhead, while keeping UpdatedAt anchored to the last real room mutation
	// so polling clients do not mistake clock ticks for remote state changes.
	posMs := r.positionMs
	if r.playing && !r.updatedAt.IsZero() {
		if elapsed := now.Sub(r.updatedAt).Milliseconds(); elapsed > 0 {
			posMs += elapsed
		}
	}
	return musicv1.JamSession_builder{
		Code:         proto.String(r.code),
		Name:         proto.String(r.name),
		HostUserId:   proto.String(r.hostUserID.String()),
		HostName:     proto.String(r.hostName),
		Participants: parts,
		Queue:        q,
		CurrentIndex: proto.Int32(r.currentIndex),
		Playing:      proto.Bool(r.playing),
		PositionMs:   proto.Int64(posMs),
		UpdatedAt:    timestamppb.New(r.updatedAt),
	}.Build()
}

// hydrateJamItems populates JamQueueEntry.item for local library tracks outside
// s.mu so native/Web clients receive full titles, artists, albums, and artwork
// without issuing N follow-up GetItem RPCs.
func (s *MusicJamService) hydrateJamItems(ctx context.Context, sess *musicv1.JamSession, u *core.User) {
	if s.store == nil || sess == nil {
		return
	}
	for _, entry := range sess.GetQueue() {
		rawID := strings.TrimSpace(entry.GetItemId())
		if rawID == "" || entry.GetItem() != nil {
			continue
		}
		id, err := core.ParseID(rawID)
		if err != nil {
			continue
		}
		it, err := s.store.Items().Get(ctx, id)
		if err != nil || !u.CanAccess(&it) {
			continue
		}
		imgs, _ := s.store.Images().ListForOwner(ctx, id)
		entry.SetItem(itemToProto(ctx, &it, imgs, u.IsAdmin()))
	}
}

func (s *MusicJamService) CreateJamSession(ctx context.Context, req *musicv1.CreateJamSessionRequest) (*musicv1.CreateJamSessionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	name := strings.TrimSpace(req.GetName())
	if name == "" {
		name = p.User.Name + "'s Jam"
	}
	s.mu.Lock()
	s.pruneLocked(now)

	code := s.genCodeLocked()
	room := &jamRoom{
		code:       code,
		name:       name,
		hostUserID: p.User.ID,
		hostName:   p.User.Name,
		participants: []jamParticipant{{
			userID:   p.User.ID,
			userName: p.User.Name,
			isHost:   true,
			joinedAt: now,
		}},
		updatedAt: now,
	}
	for _, in := range req.GetInitialQueue() {
		if in == nil || (strings.TrimSpace(in.GetItemId()) == "" && in.GetOnlineTrack() == nil) {
			continue
		}
		itemID := strings.TrimSpace(in.GetItemId())
		if err := s.validateLocalAccess(ctx, &p.User, itemID); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		room.queue = append(room.queue, jamQueueItem{
			id:          core.NewID().String(),
			addedByID:   p.User.ID,
			addedByName: p.User.Name,
			itemID:      itemID,
			onlineTrack: in.GetOnlineTrack(),
			mediaType:   core.NormalizeTrackMediaType(strings.TrimSpace(in.GetMediaType())),
			mvID:        strings.TrimSpace(in.GetMvId()),
			addedAt:     now,
		})
	}
	s.rooms[code] = room
	pb := snapshotJamRoom(room, now)
	s.mu.Unlock()
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.CreateJamSessionResponse_builder{Session: pb}.Build(), nil
}

func (s *MusicJamService) ListJamSessions(ctx context.Context, _ *musicv1.ListJamSessionsRequest) (*musicv1.ListJamSessionsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	s.mu.Lock()
	s.pruneLocked(now)
	out := make([]*musicv1.JamSession, 0)
	// Return only sessions the caller belongs to so 6-character invite codes
	// are never leaked to unrelated users on the server.
	for _, r := range s.rooms {
		if isJamMember(r, p.User.ID) {
			out = append(out, snapshotJamRoom(r, now))
		}
	}
	s.mu.Unlock()
	for _, sess := range out {
		s.hydrateJamItems(ctx, sess, &p.User)
	}
	return musicv1.ListJamSessionsResponse_builder{Sessions: out}.Build(), nil
}

func (s *MusicJamService) GetJamSession(ctx context.Context, req *musicv1.GetJamSessionRequest) (*musicv1.GetJamSessionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	now := s.now()
	s.mu.RLock()
	room, ok := s.rooms[code]
	var (
		pb     *musicv1.JamSession
		member bool
	)
	if ok {
		member = isJamMember(room, p.User.ID)
		if member {
			pb = snapshotJamRoom(room, now)
		}
	}
	s.mu.RUnlock()
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, "jam session not found")
	}
	if !member {
		return nil, connect.NewError(connect.CodePermissionDenied, "join jam session before viewing state")
	}
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.GetJamSessionResponse_builder{Session: pb}.Build(), nil
}

func (s *MusicJamService) JoinJamSession(ctx context.Context, req *musicv1.JoinJamSessionRequest) (*musicv1.JoinJamSessionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	now := s.now()
	s.mu.Lock()
	room, ok := s.rooms[code]
	if !ok {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeNotFound, "jam session not found")
	}
	found := false
	for _, part := range room.participants {
		if part.userID == p.User.ID {
			found = true
			break
		}
	}
	if !found {
		room.participants = append(room.participants, jamParticipant{
			userID:   p.User.ID,
			userName: p.User.Name,
			isHost:   false,
			joinedAt: now,
		})
		room.advanceClockLocked(now)
	}
	pb := snapshotJamRoom(room, now)
	s.mu.Unlock()
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.JoinJamSessionResponse_builder{Session: pb}.Build(), nil
}

func (s *MusicJamService) LeaveJamSession(ctx context.Context, req *musicv1.LeaveJamSessionRequest) (*musicv1.LeaveJamSessionResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	room, ok := s.rooms[code]
	if !ok {
		return &musicv1.LeaveJamSessionResponse{}, nil
	}
	next := make([]jamParticipant, 0, len(room.participants))
	for _, part := range room.participants {
		if part.userID != p.User.ID {
			next = append(next, part)
		}
	}
	if len(next) == 0 {
		delete(s.rooms, code)
		return &musicv1.LeaveJamSessionResponse{}, nil
	}
	if room.hostUserID == p.User.ID {
		next[0].isHost = true
		room.hostUserID = next[0].userID
		room.hostName = next[0].userName
	}
	room.participants = next
	room.updatedAt = now
	return &musicv1.LeaveJamSessionResponse{}, nil
}

func (s *MusicJamService) UpdateJamPlayback(ctx context.Context, req *musicv1.UpdateJamPlaybackRequest) (*musicv1.UpdateJamPlaybackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	now := s.now()
	s.mu.Lock()
	room, ok := s.rooms[code]
	if !ok {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeNotFound, "jam session not found")
	}
	if !isJamMember(room, p.User.ID) {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodePermissionDenied, "join jam session before controlling playback")
	}
	room.currentIndex = req.GetCurrentIndex()
	room.playing = req.GetPlaying()
	room.positionMs = req.GetPositionMs()
	room.updatedAt = now
	pb := snapshotJamRoom(room, now)
	s.mu.Unlock()
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.UpdateJamPlaybackResponse_builder{Session: pb}.Build(), nil
}

func (s *MusicJamService) AddJamQueueTrack(ctx context.Context, req *musicv1.AddJamQueueTrackRequest) (*musicv1.AddJamQueueTrackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	in := req.GetEntry()
	if in == nil || (strings.TrimSpace(in.GetItemId()) == "" && in.GetOnlineTrack() == nil) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "entry requires item_id or online_track")
	}
	itemID := strings.TrimSpace(in.GetItemId())
	if err := s.validateLocalAccess(ctx, &p.User, itemID); err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	now := s.now()
	s.mu.Lock()
	room, ok := s.rooms[code]
	if !ok {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeNotFound, "jam session not found")
	}
	if !isJamMember(room, p.User.ID) {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodePermissionDenied, "join jam session before adding tracks")
	}
	room.queue = append(room.queue, jamQueueItem{
		id:          core.NewID().String(),
		addedByID:   p.User.ID,
		addedByName: p.User.Name,
		itemID:      itemID,
		onlineTrack: in.GetOnlineTrack(),
		mediaType:   core.NormalizeTrackMediaType(strings.TrimSpace(in.GetMediaType())),
		mvID:        strings.TrimSpace(in.GetMvId()),
		addedAt:     now,
	})
	room.advanceClockLocked(now)
	pb := snapshotJamRoom(room, now)
	s.mu.Unlock()
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.AddJamQueueTrackResponse_builder{Session: pb}.Build(), nil
}

func (s *MusicJamService) RemoveJamQueueTrack(ctx context.Context, req *musicv1.RemoveJamQueueTrackRequest) (*musicv1.RemoveJamQueueTrackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.GetCode()))
	entryID := strings.TrimSpace(req.GetEntryId())
	now := s.now()
	s.mu.Lock()
	room, ok := s.rooms[code]
	if !ok {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodeNotFound, "jam session not found")
	}
	if !isJamMember(room, p.User.ID) {
		s.mu.Unlock()
		return nil, connect.NewError(connect.CodePermissionDenied, "join jam session before modifying queue")
	}
	removedIdx := -1
	for i, e := range room.queue {
		if e.id == entryID {
			if room.hostUserID != p.User.ID && e.addedByID != p.User.ID {
				s.mu.Unlock()
				return nil, connect.NewError(connect.CodePermissionDenied, "only the host or contributor can remove this track")
			}
			removedIdx = i
			break
		}
	}
	if removedIdx >= 0 {
		room.queue = append(room.queue[:removedIdx], room.queue[removedIdx+1:]...)
		switch {
		case len(room.queue) == 0:
			room.currentIndex = 0
			room.playing = false
		case removedIdx < int(room.currentIndex):
			room.currentIndex--
		case int(room.currentIndex) >= len(room.queue):
			room.currentIndex = int32(len(room.queue) - 1)
		}
	}
	room.advanceClockLocked(now)
	pb := snapshotJamRoom(room, now)
	s.mu.Unlock()
	s.hydrateJamItems(ctx, pb, &p.User)
	return musicv1.RemoveJamQueueTrackResponse_builder{Session: pb}.Build(), nil
}

func isJamMember(room *jamRoom, userID core.ID) bool {
	for _, part := range room.participants {
		if part.userID == userID {
			return true
		}
	}
	return false
}
