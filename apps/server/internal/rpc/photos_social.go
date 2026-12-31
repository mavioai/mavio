package rpc

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1/photosv1connect"
)

// ============================================================================
// PhotoAlbumService
// ============================================================================

// ListAlbums lists personal, Home-shared and member-shared photo albums.
func (s *PhotosService) ListAlbums(ctx context.Context, req *photosv1.ListAlbumsRequest) (*photosv1.ListAlbumsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albums, err := s.store.PhotoAlbums().ListForUser(ctx, p.User.ID, s.homeMemberIDs(ctx))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoAlbum, 0, len(albums))
	for i := range albums {
		if req.GetSharedOnly() && albums[i].OwnerID == p.User.ID && !albums[i].AutoHome {
			members, _ := s.store.PhotoAlbums().ListMembers(ctx, albums[i].ID)
			if len(members) == 0 {
				continue
			}
		}
		out = append(out, s.albumToProto(ctx, &albums[i]))
	}
	return photosv1.ListAlbumsResponse_builder{Albums: out}.Build(), nil
}

// GetAlbum returns album metadata, members and ordered assets. Smart albums
// dynamically evaluate their JSON search rule.
func (s *PhotosService) GetAlbum(ctx context.Context, req *photosv1.GetAlbumRequest) (*photosv1.GetAlbumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleViewer)
	if err != nil {
		return nil, err
	}
	if al.IsSmart && strings.TrimSpace(al.SmartRuleJSON) != "" {
		assets, err := s.evaluateSmartAlbum(ctx, &al, p.User.ID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		pbAlbum := s.albumToProto(ctx, &al)
		pbAlbum.SetAssetCount(int32(len(assets)))
		return photosv1.GetAlbumResponse_builder{
			Album:  pbAlbum,
			Assets: assets,
		}.Build(), nil
	}
	itemIDs, err := s.store.PhotoAlbums().ListAssetIDs(ctx, albumID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, itemIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	assets := make([]*photosv1.PhotoAsset, 0, len(itemIDs))
	for _, id := range itemIDs {
		if e, ok := bundle[id]; ok && e.Asset.TrashedAt == nil &&
			e.Asset.Visibility != core.PhotoVisibilityLocked &&
			e.Asset.Visibility != core.PhotoVisibilityHidden {
			assets = append(assets, s.assetSummaryToProto(ctx, &e, p.User.ID, true))
		}
	}
	return photosv1.GetAlbumResponse_builder{
		Album:  s.albumToProto(ctx, &al),
		Assets: assets,
	}.Build(), nil
}

type smartAlbumRule struct {
	Query        string   `json:"query"`
	City         string   `json:"city"`
	Country      string   `json:"country"`
	Make         string   `json:"make"`
	Model        string   `json:"model"`
	Tag          string   `json:"tag"`
	PersonIDs    []string `json:"personIds"`
	FavoriteOnly bool     `json:"favoriteOnly"`
	MediaType    string   `json:"mediaType"`
	TakenAfter   string   `json:"takenAfter"`
	TakenBefore  string   `json:"takenBefore"`
}

func (s *PhotosService) evaluateSmartAlbum(ctx context.Context, al *core.PhotoAlbum, viewerID core.ID) ([]*photosv1.PhotoAsset, error) {
	var rule smartAlbumRule
	if err := json.Unmarshal([]byte(al.SmartRuleJSON), &rule); err != nil {
		return nil, nil
	}
	q := core.PhotoSearchQuery{
		OwnerIDs:   []core.ID{al.OwnerID},
		Query:      strings.TrimSpace(rule.Query),
		City:       rule.City,
		Country:    rule.Country,
		Make:       rule.Make,
		Model:      rule.Model,
		Tag:        rule.Tag,
		Visibility: core.PhotoVisibilityTimeline,
		Limit:      500,
	}
	if rule.FavoriteOnly {
		t := true
		q.Favorite = &t
	}
	switch strings.ToLower(rule.MediaType) {
	case "image":
		q.MediaType = core.PhotoMediaImage
	case "video":
		q.MediaType = core.PhotoMediaVideo
	}
	if rule.TakenAfter != "" {
		if t, err := time.Parse(time.RFC3339, rule.TakenAfter); err == nil {
			q.TakenAfter = &t
		}
	}
	if rule.TakenBefore != "" {
		if t, err := time.Parse(time.RFC3339, rule.TakenBefore); err == nil {
			q.TakenBefore = &t
		}
	}
	for _, pidStr := range rule.PersonIDs {
		if pid, err := core.ParseID(pidStr); err == nil {
			q.PersonIDs = append(q.PersonIDs, pid)
		}
	}
	page, err := s.store.PhotoAssets().Search(ctx, q, al.OwnerID)
	if err != nil {
		return nil, err
	}
	out := make([]*photosv1.PhotoAsset, len(page.Items))
	for i := range page.Items {
		out[i] = s.assetSummaryToProto(ctx, &page.Items[i], viewerID, true)
	}
	return out, nil
}

// CreateAlbum creates a virtual photo album and optionally adds initial assets.
func (s *PhotosService) CreateAlbum(ctx context.Context, req *photosv1.CreateAlbumRequest) (*photosv1.CreateAlbumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ids []core.ID
	if len(req.GetItemIds()) > 0 {
		ids, err = parsePhotoIDs(req.GetItemIds())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if err := s.checkAssetsAttachable(ctx, p.User, ids); err != nil {
			return nil, err
		}
	}
	actEnabled := true
	if req.HasActivityEnabled() {
		actEnabled = req.GetActivityEnabled()
	}
	al := core.PhotoAlbum{
		OwnerID:         p.User.ID,
		Name:            strings.TrimSpace(req.GetName()),
		Description:     req.GetDescription(),
		SortOrder:       core.PhotoAlbumSortTakenDesc,
		ActivityEnabled: actEnabled,
		IsSmart:         req.GetIsSmart(),
		SmartRuleJSON:   req.GetSmartRuleJson(),
		AutoHome:        req.GetAutoHome(),
	}
	if err := s.store.PhotoAlbums().Create(ctx, &al); err != nil {
		return nil, connectError(ctx, err)
	}
	if len(ids) > 0 {
		if _, err := s.store.PhotoAlbums().AddAssets(ctx, al.ID, p.User.ID, ids); err != nil {
			return nil, connectError(ctx, err)
		}
		al.CoverItemID = &ids[0]
		_ = s.store.PhotoAlbums().Update(ctx, &al)
	}
	return photosv1.CreateAlbumResponse_builder{
		Album: s.albumToProto(ctx, &al),
	}.Build(), nil
}

// UpdateAlbum updates album properties (owner/editor).
func (s *PhotosService) UpdateAlbum(ctx context.Context, req *photosv1.UpdateAlbumRequest) (*photosv1.UpdateAlbumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleEditor)
	if err != nil {
		return nil, err
	}
	if req.HasName() && strings.TrimSpace(req.GetName()) != "" {
		al.Name = strings.TrimSpace(req.GetName())
	}
	if req.HasDescription() {
		al.Description = req.GetDescription()
	}
	if req.GetCoverItemId() != "" {
		cid, err := core.ParseID(req.GetCoverItemId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if err := s.checkAssetsAttachable(ctx, p.User, []core.ID{cid}); err != nil {
			return nil, err
		}
		al.CoverItemID = &cid
	}
	if req.HasSortOrder() && req.GetSortOrder() != photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_UNSPECIFIED {
		al.SortOrder = photoAlbumSortFromProto(req.GetSortOrder())
	}
	if req.GetSetPinned() {
		al.Pinned = req.GetPinned()
	}
	if req.GetSetActivityEnabled() {
		al.ActivityEnabled = req.GetActivityEnabled()
	}
	if req.GetSetAutoHome() {
		al.AutoHome = req.GetAutoHome()
	}
	if err := s.store.PhotoAlbums().Update(ctx, &al); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateAlbumResponse_builder{Album: s.albumToProto(ctx, &al)}.Build(), nil
}

// DeleteAlbum deletes an album (owner only).
func (s *PhotosService) DeleteAlbum(ctx context.Context, req *photosv1.DeleteAlbumRequest) (*photosv1.DeleteAlbumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleOwner); err != nil {
		return nil, err
	}
	if err := s.store.PhotoAlbums().Delete(ctx, albumID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteAlbumResponse{}, nil
}

// AddAlbumAssets adds assets to an album (owner/editor).
func (s *PhotosService) AddAlbumAssets(ctx context.Context, req *photosv1.AddAlbumAssetsRequest) (*photosv1.AddAlbumAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleEditor)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsAttachable(ctx, p.User, ids); err != nil {
		return nil, err
	}
	added, err := s.store.PhotoAlbums().AddAssets(ctx, albumID, p.User.ID, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if al.CoverItemID == nil && len(ids) > 0 {
		al.CoverItemID = &ids[0]
		_ = s.store.PhotoAlbums().Update(ctx, &al)
	}
	return photosv1.AddAlbumAssetsResponse_builder{Added: new(int32(added))}.Build(), nil
}

// RemoveAlbumAssets removes assets from an album (owner/editor).
func (s *PhotosService) RemoveAlbumAssets(ctx context.Context, req *photosv1.RemoveAlbumAssetsRequest) (*photosv1.RemoveAlbumAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleEditor); err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoAlbums().RemoveAssets(ctx, albumID, ids); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.RemoveAlbumAssetsResponse{}, nil
}

// ReorderAlbumAssets sets custom drag-and-drop ordering in an album.
func (s *PhotosService) ReorderAlbumAssets(ctx context.Context, req *photosv1.ReorderAlbumAssetsRequest) (*photosv1.ReorderAlbumAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleEditor)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetOrderedItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoAlbums().ReorderAssets(ctx, albumID, ids); err != nil {
		return nil, connectError(ctx, err)
	}
	if al.SortOrder != core.PhotoAlbumSortCustom {
		al.SortOrder = core.PhotoAlbumSortCustom
		_ = s.store.PhotoAlbums().Update(ctx, &al)
	}
	return &photosv1.ReorderAlbumAssetsResponse{}, nil
}

// UpdateAlbumMembers adds, updates or removes album members (owner only).
func (s *PhotosService) UpdateAlbumMembers(ctx context.Context, req *photosv1.UpdateAlbumMembersRequest) (*photosv1.UpdateAlbumMembersResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleOwner); err != nil {
		return nil, err
	}
	var toUpsert []core.PhotoAlbumMember
	for _, m := range req.GetMembers() {
		uid, err := core.ParseID(m.GetUserId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		role := photoAlbumRoleFromProto(m.GetRole())
		if role == "" {
			role = core.PhotoAlbumRoleViewer
		}
		toUpsert = append(toUpsert, core.PhotoAlbumMember{AlbumID: albumID, UserID: uid, Role: role})
	}
	if len(toUpsert) > 0 {
		if err := s.store.PhotoAlbums().UpsertMembers(ctx, albumID, toUpsert); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	for _, raw := range req.GetRemoveUserIds() {
		uid, err := core.ParseID(raw)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if err := s.store.PhotoAlbums().RemoveMember(ctx, albumID, uid); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	members, err := s.store.PhotoAlbums().ListMembers(ctx, albumID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateAlbumMembersResponse_builder{
		Members: s.albumMembersToProto(ctx, members),
	}.Build(), nil
}

// ListAlbumActivities lists comments and likes in an album (optionally for one asset).
func (s *PhotosService) ListAlbumActivities(ctx context.Context, req *photosv1.ListAlbumActivitiesRequest) (*photosv1.ListAlbumActivitiesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleViewer); err != nil {
		return nil, err
	}
	var itemID *core.ID
	if req.GetItemId() != "" {
		id, err := core.ParseID(req.GetItemId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		itemID = &id
	}
	acts, err := s.store.PhotoAlbums().ListActivities(ctx, albumID, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoActivity, len(acts))
	for i := range acts {
		out[i] = s.activityToProto(ctx, &acts[i])
	}
	return photosv1.ListAlbumActivitiesResponse_builder{Activities: out}.Build(), nil
}

// AddAlbumActivity posts a like or comment to an album.
func (s *PhotosService) AddAlbumActivity(ctx context.Context, req *photosv1.AddAlbumActivityRequest) (*photosv1.AddAlbumActivityResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, _, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleViewer)
	if err != nil {
		return nil, err
	}
	if !al.ActivityEnabled {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "album activity is disabled")
	}
	var itemID *core.ID
	if req.GetItemId() != "" {
		id, err := core.ParseID(req.GetItemId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		itemID = &id
	}
	act := core.PhotoActivity{
		AlbumID: albumID,
		ItemID:  itemID,
		UserID:  p.User.ID,
		Kind:    photoActivityKindFromProto(req.GetKind()),
		Comment: strings.TrimSpace(req.GetComment()),
	}
	if err := s.store.PhotoAlbums().AddActivity(ctx, &act); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.AddAlbumActivityResponse_builder{
		Activity: s.activityToProto(ctx, &act),
	}.Build(), nil
}

// DeleteAlbumActivity deletes a comment or like (author or album owner only).
func (s *PhotosService) DeleteAlbumActivity(ctx context.Context, req *photosv1.DeleteAlbumActivityRequest) (*photosv1.DeleteAlbumActivityResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	actID, err := core.ParseID(req.GetActivityId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	_, role, err := s.requireAlbumRole(ctx, p.User, albumID, core.PhotoAlbumRoleViewer)
	if err != nil {
		return nil, err
	}
	act, err := s.store.PhotoAlbums().GetActivity(ctx, actID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if act.AlbumID != albumID {
		return nil, connect.NewError(connect.CodeNotFound, "activity does not belong to album")
	}
	if act.UserID != p.User.ID && roleRank(role) < roleRank(core.PhotoAlbumRoleOwner) {
		return nil, connect.NewError(connect.CodePermissionDenied, "only the author or album owner can delete this activity")
	}
	if err := s.store.PhotoAlbums().DeleteActivity(ctx, actID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteAlbumActivityResponse{}, nil
}

// ============================================================================
// PhotoPersonService
// ============================================================================

// ListPeople returns photo people and pets for the caller (including explicitly
// shared people from household partners, scoped strictly to visible assets, P0-04).
func (s *PhotosService) ListPeople(ctx context.Context, req *photosv1.ListPeopleRequest) (*photosv1.ListPeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	people, err := s.store.PhotoPeople().List(ctx, p.User.ID, req.GetIncludeHidden())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	seen := make(map[core.ID]bool, len(people))
	for _, pp := range people {
		seen[pp.ID] = true
	}
	if sharedPIDs, serr := s.store.PhotoExtras().ListSharedPeopleForUser(ctx, p.User.ID); serr == nil {
		for _, spid := range sharedPIDs {
			if seen[spid] {
				continue
			}
			if sp, gerr := s.store.PhotoPeople().Get(ctx, spid); gerr == nil && (req.GetIncludeHidden() || !sp.Hidden) {
				seen[spid] = true
				people = append(people, sp)
			}
		}
	}
	out := make([]*photosv1.PhotoPerson, len(people))
	for i := range people {
		out[i] = s.personToProtoForUser(ctx, p.User, &people[i])
	}
	return photosv1.ListPeopleResponse_builder{People: out}.Build(), nil
}

// GetPerson returns one photo person (owned by caller or explicitly shared with caller).
func (s *PhotosService) GetPerson(ctx context.Context, req *photosv1.GetPersonRequest) (*photosv1.GetPersonResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	person, err := s.store.PhotoPeople().Get(ctx, pid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if person.OwnerID != p.User.ID {
		sharedPIDs, _ := s.store.PhotoExtras().ListSharedPeopleForUser(ctx, p.User.ID)
		if !slices.Contains(sharedPIDs, pid) {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
	}
	return photosv1.GetPersonResponse_builder{Person: s.personToProtoForUser(ctx, p.User, &person)}.Build(), nil
}

// UpdatePerson updates name, birthday, favorite, hidden or pet flag.
func (s *PhotosService) UpdatePerson(ctx context.Context, req *photosv1.UpdatePersonRequest) (*photosv1.UpdatePersonResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	person, err := s.store.PhotoPeople().Get(ctx, pid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if person.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
	}
	if req.GetSetName() {
		person.Name = strings.TrimSpace(req.GetName())
	}
	if req.GetSetBirthDate() {
		if req.HasBirthDate() {
			t := req.GetBirthDate().AsTime().UTC()
			person.BirthDate = &t
		} else {
			person.BirthDate = nil
		}
	}
	if req.GetCoverFaceId() != "" {
		fid, err := core.ParseID(req.GetCoverFaceId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		person.CoverFaceID = &fid
	}
	if req.GetLinkedUserId() != "" {
		uid, err := core.ParseID(req.GetLinkedUserId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		person.LinkedUserID = &uid
	}
	if req.GetSetHidden() {
		person.Hidden = req.GetHidden()
	}
	if req.GetSetFavorite() {
		person.Favorite = req.GetFavorite()
	}
	if req.GetSetIsPet() {
		person.IsPet = req.GetIsPet()
	}
	if err := s.store.PhotoPeople().Update(ctx, &person); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdatePersonResponse_builder{Person: s.personToProto(ctx, &person)}.Build(), nil
}

// MergePeople merges source people into target_person_id.
func (s *PhotosService) MergePeople(ctx context.Context, req *photosv1.MergePeopleRequest) (*photosv1.MergePeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	targetID, err := core.ParseID(req.GetTargetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	target, err := s.store.PhotoPeople().Get(ctx, targetID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if target.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
	}
	sourceIDs, err := parsePhotoIDs(req.GetSourcePersonIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	for _, sid := range sourceIDs {
		src, serr := s.store.PhotoPeople().Get(ctx, sid)
		if serr != nil {
			return nil, connectError(ctx, serr)
		}
		if src.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "source person belongs to another user")
		}
	}
	if err := s.store.PhotoPeople().Merge(ctx, targetID, sourceIDs); err != nil {
		return nil, connectError(ctx, err)
	}
	updated, err := s.store.PhotoPeople().Get(ctx, targetID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.MergePeopleResponse_builder{Person: s.personToProto(ctx, &updated)}.Build(), nil
}

// ReassignFace moves a face detection to an existing or newly created person.
func (s *PhotosService) ReassignFace(ctx context.Context, req *photosv1.ReassignFaceRequest) (*photosv1.ReassignFaceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	faceID, err := core.ParseID(req.GetFaceId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	face, err := s.store.PhotoPeople().GetFace(ctx, faceID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{face.ItemID}); err != nil {
		return nil, err
	}
	var person core.PhotoPerson
	if req.GetPersonId() != "" {
		pid, err := core.ParseID(req.GetPersonId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		person, err = s.store.PhotoPeople().Get(ctx, pid)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		if person.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
	} else {
		person = core.PhotoPerson{
			OwnerID:     p.User.ID,
			Name:        strings.TrimSpace(req.GetNewPersonName()),
			CoverFaceID: &faceID,
		}
		if err := s.store.PhotoPeople().Create(ctx, &person); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	if err := s.store.PhotoPeople().ReassignFaces(ctx, []core.ID{faceID}, &person.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.ReassignFaceResponse_builder{Person: s.personToProto(ctx, &person)}.Build(), nil
}

// CreateManualFace adds a user-drawn face box to an asset.
func (s *PhotosService) CreateManualFace(ctx context.Context, req *photosv1.CreateManualFaceRequest) (*photosv1.CreateManualFaceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{itemID}); err != nil {
		return nil, err
	}
	var personID *core.ID
	var personName string
	if req.GetPersonId() != "" {
		pid, err := core.ParseID(req.GetPersonId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		pp, err := s.store.PhotoPeople().Get(ctx, pid)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		if pp.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
		personID = &pid
		personName = pp.Name
	} else if name := strings.TrimSpace(req.GetNewPersonName()); name != "" {
		pp := core.PhotoPerson{OwnerID: p.User.ID, Name: name}
		if err := s.store.PhotoPeople().Create(ctx, &pp); err != nil {
			return nil, connectError(ctx, err)
		}
		personID = &pp.ID
		personName = pp.Name
	}
	// If the photo is non-destructively edited, invert the box drawn on the
	// edited display image back into original image coordinates before saving.
	sx1, sy1, sx2, sy2 := req.GetX1(), req.GetY1(), req.GetX2(), req.GetY2()
	if entry, gerr := s.store.PhotoAssets().Get(ctx, itemID); gerr == nil && entry.Asset.IsEdited && len(entry.Edits) > 0 {
		if origW, origH, derr := s.svc.OriginalImageDimensions(ctx, itemID); derr == nil && origW > 0 && origH > 0 {
			sx1, sy1, sx2, sy2 = core.InverseTransformFaceBox(sx1, sy1, sx2, sy2, entry.Edits, origW, origH)
		}
	}
	face := core.PhotoFace{
		ItemID:   itemID,
		PersonID: personID,
		X1:       sx1, Y1: sy1,
		X2: sx2, Y2: sy2,
		Source: core.PhotoFaceSourceManual,
		Score:  1.0,
	}
	if err := s.store.PhotoPeople().UpsertFace(ctx, &face); err != nil {
		return nil, connectError(ctx, err)
	}
	fb := photosv1.PhotoFace_builder{
		Id:         new(face.ID.String()),
		ItemId:     new(itemID.String()),
		PersonName: new(personName),
		X1:         new(req.GetX1()), Y1: new(req.GetY1()),
		X2: new(req.GetX2()), Y2: new(req.GetY2()),
		Manual: new(true),
	}
	if personID != nil {
		fb.PersonId = new(personID.String())
	}
	return photosv1.CreateManualFaceResponse_builder{Face: fb.Build()}.Build(), nil
}

// DeleteFace deletes a face detection owned by the caller.
func (s *PhotosService) DeleteFace(ctx context.Context, req *photosv1.DeleteFaceRequest) (*photosv1.DeleteFaceResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	faceID, err := core.ParseID(req.GetFaceId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	face, err := s.store.PhotoPeople().GetFace(ctx, faceID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{face.ItemID}); err != nil {
		return nil, err
	}
	if err := s.store.PhotoPeople().DeleteFace(ctx, faceID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteFaceResponse{}, nil
}

// ============================================================================
// PhotoShareService
// ============================================================================

// ListPartners lists inbound and outbound partner timeline shares.
func (s *PhotosService) ListPartners(ctx context.Context, _ *photosv1.ListPartnersRequest) (*photosv1.ListPartnersResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.PhotoShares().ListPartners(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoPartner, len(rows))
	for i, r := range rows {
		var otherID core.ID
		dir := "shared_by"
		if r.SharedByID == p.User.ID {
			otherID = r.SharedWithID
		} else {
			otherID = r.SharedByID
			dir = "shared_with"
		}
		name := ""
		if u, err := s.store.Users().Get(ctx, otherID); err == nil {
			name = userDisplayName(u)
		}
		out[i] = photosv1.PhotoPartner_builder{
			UserId:     new(otherID.String()),
			UserName:   new(name),
			Direction:  new(dir),
			InTimeline: new(r.InTimeline),
		}.Build()
	}
	return photosv1.ListPartnersResponse_builder{Partners: out}.Build(), nil
}

// AddPartner starts sharing the caller's timeline with partner_user_id.
func (s *PhotosService) AddPartner(ctx context.Context, req *photosv1.AddPartnerRequest) (*photosv1.AddPartnerResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	partnerID, err := core.ParseID(req.GetPartnerUserId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if partnerID == p.User.ID {
		return nil, connect.NewError(connect.CodeInvalidArgument, "cannot share partner timeline with yourself")
	}
	other, err := s.store.Users().Get(ctx, partnerID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pt := core.PhotoPartner{
		SharedByID:   p.User.ID,
		SharedWithID: partnerID,
		InTimeline:   true,
	}
	if err := s.store.PhotoShares().UpsertPartner(ctx, &pt); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.AddPartnerResponse_builder{
		Partner: photosv1.PhotoPartner_builder{
			UserId:     new(partnerID.String()),
			UserName:   new(userDisplayName(other)),
			Direction:  new("shared_by"),
			InTimeline: new(pt.InTimeline),
		}.Build(),
	}.Build(), nil
}

// UpdatePartner toggles whether an existing partner's shared photos appear in
// the caller's main timeline. It never creates a new partner share.
func (s *PhotosService) UpdatePartner(ctx context.Context, req *photosv1.UpdatePartnerRequest) (*photosv1.UpdatePartnerResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	partnerID, err := core.ParseID(req.GetPartnerUserId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	pt, err := s.store.PhotoShares().UpdatePartnerTimeline(ctx, partnerID, p.User.ID, req.GetInTimeline())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	name := ""
	if other, err := s.store.Users().Get(ctx, partnerID); err == nil {
		name = userDisplayName(other)
	}
	return photosv1.UpdatePartnerResponse_builder{
		Partner: photosv1.PhotoPartner_builder{
			UserId:     new(partnerID.String()),
			UserName:   new(name),
			Direction:  new("shared_with"),
			InTimeline: new(pt.InTimeline),
		}.Build(),
	}.Build(), nil
}

// RemovePartner removes an outbound partner share.
func (s *PhotosService) RemovePartner(ctx context.Context, req *photosv1.RemovePartnerRequest) (*photosv1.RemovePartnerResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	partnerID, err := core.ParseID(req.GetPartnerUserId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoShares().DeletePartner(ctx, p.User.ID, partnerID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.RemovePartnerResponse{}, nil
}

// ListSharedLinks lists external share links created by the caller.
func (s *PhotosService) ListSharedLinks(ctx context.Context, _ *photosv1.ListSharedLinksRequest) (*photosv1.ListSharedLinksResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.store.PhotoShares().ListSharedLinks(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.SharedLink, len(links))
	for i := range links {
		out[i] = sharedLinkToProto(&links[i], "")
	}
	return photosv1.ListSharedLinksResponse_builder{Links: out}.Build(), nil
}

// CreateSharedLink creates a public share link for an album or ad-hoc selection.
func (s *PhotosService) CreateSharedLink(ctx context.Context, req *photosv1.CreateSharedLinkRequest) (*photosv1.CreateSharedLinkResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, connectError(ctx, err)
	}
	plainToken := base64.RawURLEncoding.EncodeToString(raw[:])
	slug := strings.TrimSpace(req.GetSlug())
	if slug == "" {
		slug = plainToken[:12]
	}

	var pwHash string
	if pw := req.GetPassword(); pw != "" {
		pwHash = auth.HashPassword(pw)
	}
	var albumID *core.ID
	if req.GetAlbumId() != "" {
		id, err := core.ParseID(req.GetAlbumId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if _, _, err := s.requireAlbumRole(ctx, p.User, id, core.PhotoAlbumRoleOwner); err != nil {
			return nil, err
		}
		albumID = &id
	}
	itemIDs, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if len(itemIDs) > 0 {
		if err := s.checkAssetsOwned(ctx, p.User, itemIDs); err != nil {
			return nil, err
		}
		if err := s.checkAssetsAttachable(ctx, p.User, itemIDs); err != nil {
			return nil, err
		}
	}
	var exp *time.Time
	if req.HasExpiresAt() {
		t := req.GetExpiresAt().AsTime().UTC()
		exp = &t
	}

	allowDownload := true
	if req.HasAllowDownload() {
		allowDownload = req.GetAllowDownload()
	}
	link := core.SharedLink{
		OwnerID:           p.User.ID,
		TokenHash:         hashShareToken(plainToken),
		Slug:              slug,
		Kind:              sharedLinkKindFromProto(req.GetKind()),
		AlbumID:           albumID,
		ItemIDs:           itemIDs,
		Title:             req.GetTitle(),
		Description:       req.GetDescription(),
		PasswordHash:      pwHash,
		ExpiresAt:         exp,
		AllowDownload:     allowDownload,
		ShowExif:          req.GetShowExif(), // defaults to false for location privacy
		AllowUpload:       req.GetAllowUpload(),
		UploadTargetAlbum: albumID,
	}
	if err := s.store.PhotoShares().CreateSharedLink(ctx, &link); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.CreateSharedLinkResponse_builder{
		Link: sharedLinkToProto(&link, plainToken),
	}.Build(), nil
}

// UpdateSharedLink updates link metadata, password or permissions.
func (s *PhotosService) UpdateSharedLink(ctx context.Context, req *photosv1.UpdateSharedLinkRequest) (*photosv1.UpdateSharedLinkResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetLinkId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	link, err := s.store.PhotoShares().GetSharedLink(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if link.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "shared link belongs to another user")
	}
	if req.HasTitle() {
		link.Title = req.GetTitle()
	}
	if req.HasDescription() {
		link.Description = req.GetDescription()
	}
	if req.GetClearPassword() {
		link.PasswordHash = ""
	} else if req.GetPassword() != "" {
		link.PasswordHash = auth.HashPassword(req.GetPassword())
	}
	if req.HasExpiresAt() {
		t := req.GetExpiresAt().AsTime().UTC()
		link.ExpiresAt = &t
	}
	if req.GetSetAllowDownload() {
		link.AllowDownload = req.GetAllowDownload()
	}
	if req.GetSetShowExif() {
		link.ShowExif = req.GetShowExif()
	}
	if req.GetSetAllowUpload() {
		link.AllowUpload = req.GetAllowUpload()
	}
	if err := s.store.PhotoShares().UpdateSharedLink(ctx, &link); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateSharedLinkResponse_builder{
		Link: sharedLinkToProto(&link, ""),
	}.Build(), nil
}

// DeleteSharedLink revokes an external share link.
func (s *PhotosService) DeleteSharedLink(ctx context.Context, req *photosv1.DeleteSharedLinkRequest) (*photosv1.DeleteSharedLinkResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetLinkId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	link, err := s.store.PhotoShares().GetSharedLink(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if link.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "shared link belongs to another user")
	}
	if err := s.store.PhotoShares().DeleteSharedLink(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteSharedLinkResponse{}, nil
}

// VerifySharedLink validates an external share link (anonymous public RPC).
func (s *PhotosService) VerifySharedLink(ctx context.Context, req *photosv1.VerifySharedLinkRequest) (*photosv1.VerifySharedLinkResponse, error) {
	var link core.SharedLink
	var err error
	key := strings.TrimSpace(req.GetSlug())
	if key != "" {
		link, err = s.store.PhotoShares().GetSharedLinkBySlug(ctx, key)
	}
	if (key == "" || errors.Is(err, core.ErrNotFound)) && strings.TrimSpace(req.GetToken()) != "" {
		key = strings.TrimSpace(req.GetToken())
		link, err = s.store.PhotoShares().GetSharedLinkByTokenHash(ctx, hashShareToken(key))
	}
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if link.ExpiresAt != nil && time.Now().UTC().After(*link.ExpiresAt) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "shared link has expired")
	}
	if link.PasswordHash != "" {
		if req.GetPassword() == "" {
			return photosv1.VerifySharedLinkResponse_builder{
				Link:             sharedLinkToProto(&link, ""),
				PasswordRequired: new(true),
			}.Build(), nil
		}
		ok, _, err := auth.VerifyPassword(link.PasswordHash, req.GetPassword())
		if err != nil || !ok {
			return nil, connect.NewError(connect.CodePermissionDenied, "invalid shared link password")
		}
	}
	var ids []core.ID
	if link.Kind == core.SharedLinkAlbum && link.AlbumID != nil {
		ids, _ = s.store.PhotoAlbums().ListAssetIDs(ctx, *link.AlbumID)
	} else {
		ids = link.ItemIDs
	}
	bundle, _ := s.store.PhotoAssets().GetMany(ctx, ids)
	publicKey := link.Slug
	if publicKey == "" {
		publicKey = key
	}
	grantSuffix := ""
	if link.PasswordHash != "" {
		grant := s.svc.MintShareGrant(link.ID, 6*time.Hour)
		grantSuffix = "?grant=" + url.QueryEscape(grant)
	}
	assets := make([]*photosv1.PhotoAsset, 0, len(ids))
	for _, id := range ids {
		e, ok := bundle[id]
		if !ok || e.Asset.TrashedAt != nil ||
			e.Asset.Visibility == core.PhotoVisibilityLocked ||
			e.Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		pb := s.assetSummaryToProto(ctx, &e, core.ID{}, link.ShowExif)
		idStr := id.String()
		pb.SetThumbUrl("/photos/public/" + publicKey + "/media/" + idStr + "/thumb" + grantSuffix)
		pb.SetPreviewUrl("/photos/public/" + publicKey + "/media/" + idStr + "/preview" + grantSuffix)
		pb.SetFullsizeUrl("/photos/public/" + publicKey + "/media/" + idStr + "/fullsize" + grantSuffix)
		if link.AllowDownload {
			pb.SetOriginalUrl("/photos/public/" + publicKey + "/media/" + idStr + "/original" + grantSuffix)
		} else {
			pb.ClearOriginalUrl()
		}
		if e.Asset.MediaType == core.PhotoMediaVideo {
			pb.SetStreamUrl("/photos/public/" + publicKey + "/media/" + idStr + "/video" + grantSuffix)
		}
		if e.Asset.LivePhotoVideoID != nil {
			pb.SetMotionUrl("/photos/public/" + publicKey + "/media/" + e.Asset.LivePhotoVideoID.String() + "/original" + grantSuffix)
		} else if e.Asset.MotionLength > 0 {
			pb.SetMotionUrl("/photos/public/" + publicKey + "/media/" + idStr + "/motion" + grantSuffix)
		}
		assets = append(assets, pb)
	}
	return photosv1.VerifySharedLinkResponse_builder{
		Link:             sharedLinkToProto(&link, ""),
		Assets:           assets,
		PasswordRequired: new(false),
	}.Build(), nil
}

// ============================================================================
// PhotoSyncService
// ============================================================================

// StreamDelta streams incremental photo entity updates and tombstones for
// offline-first mobile and desktop clients.
func (s *PhotosService) StreamDelta(ctx context.Context, req *photosv1.StreamDeltaRequest, stream photosv1connect.PhotoSyncServiceStreamDeltaServerStream) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	afterSeq := make(map[core.PhotoSyncEntity]int64)
	if !req.GetReset() {
		if len(req.GetCursors()) > 0 {
			for _, c := range req.GetCursors() {
				afterSeq[core.PhotoSyncEntity(c.GetEntity())] = c.GetLastSeq()
			}
		} else if !p.Session.ID.IsZero() {
			if saved, err := s.store.PhotoSync().GetCursors(ctx, p.Session.ID); err == nil {
				for _, c := range saved {
					afterSeq[c.Entity] = c.LastSeq
				}
			}
		}
	}
	owners, err := s.ownerScope(ctx, p.User.ID, true)
	if err != nil {
		return connectError(ctx, err)
	}
	var partnerIDs []core.ID
	for _, oid := range owners {
		if oid != p.User.ID {
			partnerIDs = append(partnerIDs, oid)
		}
	}
	limit := int(req.GetBatchLimit())
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	events, err := s.store.PhotoSync().ListDelta(ctx, p.User.ID, partnerIDs, afterSeq, limit)
	if err != nil {
		return connectError(ctx, err)
	}
	for i := range events {
		ev := &events[i]
		b := photosv1.StreamDeltaResponse_builder{
			Seq:      new(ev.Seq),
			Entity:   new(string(ev.Entity)),
			Deleted:  new(ev.Deleted),
			EntityId: new(ev.EntityID),
		}
		if !ev.Deleted {
			switch ev.Entity {
			case core.PhotoSyncAssets:
				if ev.Asset != nil {
					b.Asset = s.assetSummaryToProto(ctx, &core.PhotoAssetWithExif{Asset: *ev.Asset, Exif: ev.Exif}, p.User.ID, true)
				}
			case core.PhotoSyncExif:
				if ev.Exif != nil {
					b.Exif = assetExifToProto(ev.Exif)
				}
			case core.PhotoSyncEdits:
				if ev.Edit != nil {
					b.Edit = photosv1.AssetEdit_builder{
						Sequence: new(int32(ev.Edit.Sequence)),
						Action:   new(photoEditActionToProto(ev.Edit.Action)),
						CropX:    new(int32(ev.Edit.CropX)),
						CropY:    new(int32(ev.Edit.CropY)),
						CropW:    new(int32(ev.Edit.CropW)),
						CropH:    new(int32(ev.Edit.CropH)),
						Angle:    new(int32(ev.Edit.Angle)),
						Axis:     new(photoMirrorAxisToProto(ev.Edit.Axis)),
					}.Build()
				}
			case core.PhotoSyncStacks:
				if ev.Stack != nil {
					b.Stack = photosv1.PhotoStackInfo_builder{
						StackId:       new(ev.Stack.ID.String()),
						PrimaryItemId: new(ev.Stack.PrimaryItemID.String()),
						Kind:          new(string(ev.Stack.Kind)),
						AssetCount:    new(int32(ev.Stack.AssetCount)),
					}.Build()
				}
			case core.PhotoSyncAlbums:
				if ev.Album != nil {
					b.Album = s.albumToProto(ctx, ev.Album)
				}
			case core.PhotoSyncAlbumAssets:
				if ev.AlbumItem != nil {
					b.AlbumAsset = photosv1.PhotoAlbumAssetDelta_builder{
						AlbumId:  new(ev.AlbumItem.AlbumID.String()),
						ItemId:   new(ev.AlbumItem.ItemID.String()),
						Position: new(int32(ev.AlbumItem.Position)),
					}.Build()
				}
			case core.PhotoSyncAlbumMembers:
				if ev.Member != nil {
					name := ""
					if u, uerr := s.store.Users().Get(ctx, ev.Member.UserID); uerr == nil {
						name = userDisplayName(u)
					}
					b.AlbumMember = photosv1.PhotoAlbumMember_builder{
						UserId:   new(ev.Member.UserID.String()),
						UserName: new(name),
						Role:     new(photoAlbumRoleToProto(ev.Member.Role)),
					}.Build()
				}
			case core.PhotoSyncPartners:
				if ev.Partner != nil {
					otherID := ev.Partner.SharedByID
					dir := "shared_with"
					if ev.Partner.SharedByID == p.User.ID {
						otherID = ev.Partner.SharedWithID
						dir = "shared_by"
					}
					name := ""
					if u, uerr := s.store.Users().Get(ctx, otherID); uerr == nil {
						name = userDisplayName(u)
					}
					b.Partner = photosv1.PhotoPartner_builder{
						UserId:     new(otherID.String()),
						UserName:   new(name),
						Direction:  new(dir),
						InTimeline: new(ev.Partner.InTimeline),
					}.Build()
				}
			case core.PhotoSyncPeople:
				if ev.Person != nil {
					b.Person = s.personToProto(ctx, ev.Person)
				}
			case core.PhotoSyncFaces:
				if ev.Face != nil {
					fb := photosv1.PhotoFace_builder{
						Id:     new(ev.Face.ID.String()),
						ItemId: new(ev.Face.ItemID.String()),
						X1:     new(ev.Face.X1),
						Y1:     new(ev.Face.Y1),
						X2:     new(ev.Face.X2),
						Y2:     new(ev.Face.Y2),
						Manual: new(ev.Face.Source == core.PhotoFaceSourceManual),
						Hidden: new(ev.Face.Hidden),
					}
					if ev.Face.PersonID != nil {
						fb.PersonId = new(ev.Face.PersonID.String())
					}
					b.Face = fb.Build()
				}
			case core.PhotoSyncMemories:
				if ev.Memory != nil {
					b.Memory = s.memoryToProto(ctx, ev.Memory, p.User.ID)
				}
			case core.PhotoSyncOcr:
				if ev.Ocr != nil {
					b.Ocr = photosv1.AssetOcr_builder{
						Id: new(ev.Ocr.ID.String()),
						X1: new(ev.Ocr.X1), Y1: new(ev.Ocr.Y1),
						X2: new(ev.Ocr.X2), Y2: new(ev.Ocr.Y2),
						X3: new(ev.Ocr.X3), Y3: new(ev.Ocr.Y3),
						X4: new(ev.Ocr.X4), Y4: new(ev.Ocr.Y4),
						Text:  new(ev.Ocr.Text),
						Score: new(ev.Ocr.TextScore),
					}.Build()
				}
			case core.PhotoSyncTags:
				if ev.Tag != nil {
					b.Tag = photoTagToProto(ev.Tag)
				}
			case core.PhotoSyncMetadata:
				if ev.Metadata != nil {
					b.Metadata = photosv1.PhotoAssetMetadataEntry_builder{
						ItemId:    new(ev.Metadata.ItemID.String()),
						Key:       new(ev.Metadata.Key),
						ValueJson: new(ev.Metadata.ValueJSON),
					}.Build()
				}
			}
		}
		if err := stream.Send(b.Build()); err != nil {
			return err
		}
	}
	return nil
}

// GetSyncCursors returns the caller session's acknowledged photo sync cursors.
func (s *PhotosService) GetSyncCursors(ctx context.Context, _ *photosv1.GetSyncCursorsRequest) (*photosv1.GetSyncCursorsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if p.Session.ID.IsZero() {
		return &photosv1.GetSyncCursorsResponse{}, nil
	}
	cursors, err := s.store.PhotoSync().GetCursors(ctx, p.Session.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.SyncCursor, len(cursors))
	for i, c := range cursors {
		out[i] = photosv1.SyncCursor_builder{
			Entity:  new(string(c.Entity)),
			LastSeq: new(c.LastSeq),
		}.Build()
	}
	return photosv1.GetSyncCursorsResponse_builder{Cursors: out}.Build(), nil
}

// AckSyncCursors persists acknowledged photo sync checkpoints for the session.
func (s *PhotosService) AckSyncCursors(ctx context.Context, req *photosv1.AckSyncCursorsRequest) (*photosv1.AckSyncCursorsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if p.Session.ID.IsZero() {
		return &photosv1.AckSyncCursorsResponse{}, nil
	}
	cursors := make([]core.PhotoSyncCursor, len(req.GetCursors()))
	for i, c := range req.GetCursors() {
		cursors[i] = core.PhotoSyncCursor{
			SessionID: p.Session.ID,
			Entity:    core.PhotoSyncEntity(c.GetEntity()),
			LastSeq:   c.GetLastSeq(),
		}
	}
	if err := s.store.PhotoSync().AckCursors(ctx, p.Session.ID, cursors); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.AckSyncCursorsResponse{}, nil
}

// ============================================================================
// Social proto conversion & authorization helpers
// ============================================================================

func (s *PhotosService) requireAlbumRole(ctx context.Context, user core.User, albumID core.ID, minRole core.PhotoAlbumRole) (core.PhotoAlbum, core.PhotoAlbumRole, error) {
	al, err := s.store.PhotoAlbums().Get(ctx, albumID)
	if err != nil {
		return core.PhotoAlbum{}, "", connectError(ctx, err)
	}
	role := core.PhotoAlbumRole("")
	if al.OwnerID == user.ID {
		role = core.PhotoAlbumRoleOwner
	} else {
		if members, err := s.store.PhotoAlbums().ListMembers(ctx, albumID); err == nil {
			for _, m := range members {
				if m.UserID == user.ID {
					role = m.Role
					break
				}
			}
		}
		if role == "" && al.AutoHome && slices.Contains(s.homeMemberIDs(ctx), user.ID) {
			role = core.PhotoAlbumRoleViewer
		}
	}
	if roleRank(role) < roleRank(minRole) {
		return core.PhotoAlbum{}, "", connect.NewError(connect.CodePermissionDenied, "insufficient album permissions")
	}
	return al, role, nil
}

func roleRank(r core.PhotoAlbumRole) int {
	switch r {
	case core.PhotoAlbumRoleOwner:
		return 3
	case core.PhotoAlbumRoleEditor:
		return 2
	case core.PhotoAlbumRoleViewer:
		return 1
	default:
		return 0
	}
}

func (s *PhotosService) albumToProto(ctx context.Context, al *core.PhotoAlbum) *photosv1.PhotoAlbum {
	ownerName := ""
	if u, err := s.store.Users().Get(ctx, al.OwnerID); err == nil {
		ownerName = userDisplayName(u)
	}
	itemIDs, _ := s.store.PhotoAlbums().ListAssetIDs(ctx, al.ID)
	members, _ := s.store.PhotoAlbums().ListMembers(ctx, al.ID)

	// Exclude trashed, hidden and Locked Folder assets from album counts and covers.
	lookupIDs := slices.Clone(itemIDs)
	if al.CoverItemID != nil && !slices.Contains(lookupIDs, *al.CoverItemID) {
		lookupIDs = append(lookupIDs, *al.CoverItemID)
	}
	bundle, _ := s.store.PhotoAssets().GetMany(ctx, lookupIDs)
	isVisible := func(e core.PhotoAssetWithExif) bool {
		return e.Asset.TrashedAt == nil &&
			e.Asset.Visibility != core.PhotoVisibilityLocked &&
			e.Asset.Visibility != core.PhotoVisibilityHidden
	}
	visibleCount := 0
	var firstVisible *core.PhotoAssetWithExif
	for _, id := range itemIDs {
		if e, ok := bundle[id]; ok && isVisible(e) {
			visibleCount++
			if firstVisible == nil {
				cp := e
				firstVisible = &cp
			}
		}
	}

	b := photosv1.PhotoAlbum_builder{
		Id:              new(al.ID.String()),
		OwnerId:         new(al.OwnerID.String()),
		OwnerName:       new(ownerName),
		Name:            new(al.Name),
		Description:     new(al.Description),
		SortOrder:       new(photoAlbumSortToProto(al.SortOrder)),
		Pinned:          new(al.Pinned),
		ActivityEnabled: new(al.ActivityEnabled),
		IsSmart:         new(al.IsSmart),
		SmartRuleJson:   new(al.SmartRuleJSON),
		AutoHome:        new(al.AutoHome),
		AssetCount:      new(int32(visibleCount)),
		Members:         s.albumMembersToProto(ctx, members),
		CreateTime:      timestamppb.New(al.CreatedAt),
		UpdateTime:      timestamppb.New(al.UpdatedAt),
	}
	var coverEntry *core.PhotoAssetWithExif
	if al.CoverItemID != nil {
		if e, ok := bundle[*al.CoverItemID]; ok && isVisible(e) {
			coverEntry = &e
		}
	}
	if coverEntry == nil {
		coverEntry = firstVisible
	}
	if coverEntry != nil {
		cid := coverEntry.Asset.ItemID.String()
		b.CoverItemId = new(cid)
		b.CoverThumbUrl = new(photoTierURL(ctx, cid, "thumb"))
		b.CoverThumbhash = coverEntry.Asset.Thumbhash
	}
	if al.StartDate != nil {
		b.StartDate = timestamppb.New(*al.StartDate)
	}
	if al.EndDate != nil {
		b.EndDate = timestamppb.New(*al.EndDate)
	}
	return b.Build()
}

func (s *PhotosService) albumMembersToProto(ctx context.Context, members []core.PhotoAlbumMember) []*photosv1.PhotoAlbumMember {
	out := make([]*photosv1.PhotoAlbumMember, len(members))
	for i, m := range members {
		name := ""
		if u, err := s.store.Users().Get(ctx, m.UserID); err == nil {
			name = userDisplayName(u)
		}
		out[i] = photosv1.PhotoAlbumMember_builder{
			UserId:   new(m.UserID.String()),
			UserName: new(name),
			Role:     new(photoAlbumRoleToProto(m.Role)),
		}.Build()
	}
	return out
}

func (s *PhotosService) activityToProto(ctx context.Context, a *core.PhotoActivity) *photosv1.PhotoActivity {
	name := ""
	if u, err := s.store.Users().Get(ctx, a.UserID); err == nil {
		name = userDisplayName(u)
	}
	b := photosv1.PhotoActivity_builder{
		Id:         new(a.ID.String()),
		AlbumId:    new(a.AlbumID.String()),
		UserId:     new(a.UserID.String()),
		UserName:   new(name),
		Kind:       new(photoActivityKindToProto(a.Kind)),
		Comment:    new(a.Comment),
		CreateTime: timestamppb.New(a.CreatedAt),
	}
	if a.ItemID != nil {
		b.ItemId = new(a.ItemID.String())
	}
	return b.Build()
}

func (s *PhotosService) personToProto(ctx context.Context, pp *core.PhotoPerson) *photosv1.PhotoPerson {
	return s.personToProtoForUser(ctx, core.User{ID: pp.OwnerID}, pp)
}

// personToProtoForUser converts a PhotoPerson to protobuf while filtering out
// trashed, locked, hidden, inaccessible, and cropped-out faces (!CheckFaceVisibilityAfterEdits)
// and counting distinct visible assets (P2-04 & P0-04).
func (s *PhotosService) personToProtoForUser(ctx context.Context, viewer core.User, pp *core.PhotoPerson) *photosv1.PhotoPerson {
	rawFaces, _ := s.store.PhotoPeople().ListFacesForPerson(ctx, pp.ID)
	itemIDs := make([]core.ID, 0, len(rawFaces))
	seenRaw := make(map[core.ID]bool, len(rawFaces))
	for _, f := range rawFaces {
		if !f.Hidden && !seenRaw[f.ItemID] {
			seenRaw[f.ItemID] = true
			itemIDs = append(itemIDs, f.ItemID)
		}
	}
	bundle, _ := s.store.PhotoAssets().GetMany(ctx, itemIDs)
	isSharedView := !viewer.ID.IsZero() && viewer.ID != pp.OwnerID
	visibleFaces := make([]core.PhotoFace, 0, len(rawFaces))
	distinctItems := make(map[core.ID]bool, len(itemIDs))
	for _, f := range rawFaces {
		if f.Hidden {
			continue
		}
		entry, ok := bundle[f.ItemID]
		if !ok || entry.Asset.TrashedAt != nil ||
			entry.Asset.Visibility == core.PhotoVisibilityLocked ||
			entry.Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		if isSharedView && s.svc.CanReadAsset(ctx, viewer, &entry.Asset, "") != nil {
			continue
		}
		if entry.Asset.IsEdited && len(entry.Edits) > 0 {
			origW, origH := entry.Asset.Width, entry.Asset.Height
			if dw, dh, derr := s.svc.OriginalImageDimensions(ctx, entry.Asset.ItemID); derr == nil && dw > 0 && dh > 0 {
				origW, origH = dw, dh
			}
			if !core.CheckFaceVisibilityAfterEdits(f.X1, f.Y1, f.X2, f.Y2, entry.Edits, origW, origH) {
				continue
			}
		}
		visibleFaces = append(visibleFaces, f)
		distinctItems[f.ItemID] = true
	}

	b := photosv1.PhotoPerson_builder{
		Id:         new(pp.ID.String()),
		Name:       new(pp.Name),
		Hidden:     new(pp.Hidden),
		Favorite:   new(pp.Favorite),
		IsPet:      new(pp.IsPet),
		AssetCount: new(int32(len(distinctItems))),
	}
	if pp.BirthDate != nil {
		b.BirthDate = timestamppb.New(*pp.BirthDate)
	}
	if pp.CoverFaceID != nil {
		for _, f := range visibleFaces {
			if f.ID == *pp.CoverFaceID {
				b.CoverFaceId = new(f.ID.String())
				b.CoverThumbUrl = new(photoFaceThumbURL(ctx, f.ID.String()))
				break
			}
		}
	}
	if b.CoverThumbUrl == nil && len(visibleFaces) > 0 {
		b.CoverFaceId = new(visibleFaces[0].ID.String())
		b.CoverThumbUrl = new(photoFaceThumbURL(ctx, visibleFaces[0].ID.String()))
	}
	if pp.LinkedUserID != nil {
		b.LinkedUserId = new(pp.LinkedUserID.String())
	}
	return b.Build()
}

func sharedLinkToProto(l *core.SharedLink, plainToken string) *photosv1.SharedLink {
	ids := make([]string, len(l.ItemIDs))
	for i, id := range l.ItemIDs {
		ids[i] = id.String()
	}
	b := photosv1.SharedLink_builder{
		Id:            new(l.ID.String()),
		Slug:          new(l.Slug),
		Kind:          new(sharedLinkKindToProto(l.Kind)),
		ItemIds:       ids,
		Title:         new(l.Title),
		Description:   new(l.Description),
		HasPassword:   new(l.PasswordHash != ""),
		AllowDownload: new(l.AllowDownload),
		ShowExif:      new(l.ShowExif),
		AllowUpload:   new(l.AllowUpload),
		CreateTime:    timestamppb.New(l.CreatedAt),
	}
	if plainToken != "" {
		b.Token = new(plainToken)
	}
	if l.AlbumID != nil {
		b.AlbumId = new(l.AlbumID.String())
	}
	if l.ExpiresAt != nil {
		b.ExpiresAt = timestamppb.New(*l.ExpiresAt)
	}
	return b.Build()
}

func photoAlbumSortToProto(s core.PhotoAlbumSort) photosv1.PhotoAlbumSort {
	switch s {
	case core.PhotoAlbumSortTakenDesc:
		return photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_TAKEN_DESC
	case core.PhotoAlbumSortTakenAsc:
		return photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_TAKEN_ASC
	case core.PhotoAlbumSortCustom:
		return photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_CUSTOM
	default:
		return photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_UNSPECIFIED
	}
}

func photoAlbumSortFromProto(s photosv1.PhotoAlbumSort) core.PhotoAlbumSort {
	switch s {
	case photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_TAKEN_DESC:
		return core.PhotoAlbumSortTakenDesc
	case photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_TAKEN_ASC:
		return core.PhotoAlbumSortTakenAsc
	case photosv1.PhotoAlbumSort_PHOTO_ALBUM_SORT_CUSTOM:
		return core.PhotoAlbumSortCustom
	default:
		return ""
	}
}

func photoAlbumRoleToProto(r core.PhotoAlbumRole) photosv1.PhotoAlbumRole {
	switch r {
	case core.PhotoAlbumRoleOwner:
		return photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_OWNER
	case core.PhotoAlbumRoleEditor:
		return photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_EDITOR
	case core.PhotoAlbumRoleViewer:
		return photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_VIEWER
	default:
		return photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_UNSPECIFIED
	}
}

func photoAlbumRoleFromProto(r photosv1.PhotoAlbumRole) core.PhotoAlbumRole {
	switch r {
	case photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_OWNER:
		return core.PhotoAlbumRoleOwner
	case photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_EDITOR:
		return core.PhotoAlbumRoleEditor
	case photosv1.PhotoAlbumRole_PHOTO_ALBUM_ROLE_VIEWER:
		return core.PhotoAlbumRoleViewer
	default:
		return ""
	}
}

func photoActivityKindToProto(k core.PhotoActivityKind) photosv1.PhotoActivityKind {
	switch k {
	case core.PhotoActivityLike:
		return photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_LIKE
	case core.PhotoActivityComment:
		return photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_COMMENT
	default:
		return photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_UNSPECIFIED
	}
}

func photoActivityKindFromProto(k photosv1.PhotoActivityKind) core.PhotoActivityKind {
	switch k {
	case photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_LIKE:
		return core.PhotoActivityLike
	case photosv1.PhotoActivityKind_PHOTO_ACTIVITY_KIND_COMMENT:
		return core.PhotoActivityComment
	default:
		return ""
	}
}

func sharedLinkKindToProto(k core.SharedLinkKind) photosv1.SharedLinkKind {
	switch k {
	case core.SharedLinkAlbum:
		return photosv1.SharedLinkKind_SHARED_LINK_KIND_ALBUM
	case core.SharedLinkSelection:
		return photosv1.SharedLinkKind_SHARED_LINK_KIND_SELECTION
	default:
		return photosv1.SharedLinkKind_SHARED_LINK_KIND_UNSPECIFIED
	}
}

func sharedLinkKindFromProto(k photosv1.SharedLinkKind) core.SharedLinkKind {
	switch k {
	case photosv1.SharedLinkKind_SHARED_LINK_KIND_ALBUM:
		return core.SharedLinkAlbum
	case photosv1.SharedLinkKind_SHARED_LINK_KIND_SELECTION:
		return core.SharedLinkSelection
	default:
		return core.SharedLinkSelection
	}
}
