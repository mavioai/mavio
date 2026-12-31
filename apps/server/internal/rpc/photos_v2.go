package rpc

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/libs/core"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
)

// ============================================================================
// TimelineService v2 RPCs (Manual Memories + Calendar Heatmap)
// ============================================================================

// CreateMemory creates a custom user memory story.
func (s *PhotosService) CreateMemory(ctx context.Context, req *photosv1.CreateMemoryRequest) (*photosv1.CreateMemoryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if len(ids) > 0 {
		if err := s.checkAssetsAttachable(ctx, p.User, ids); err != nil {
			return nil, err
		}
	}
	kind := core.PhotoMemoryCustom
	switch req.GetKind() {
	case photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_ON_THIS_DAY:
		kind = core.PhotoMemoryOnThisDay
	case photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_BIRTHDAY:
		kind = core.PhotoMemoryBirthday
	case photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_TRIP:
		kind = core.PhotoMemoryTrip
	case photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_YEAR_IN_REVIEW:
		kind = core.PhotoMemoryYearInReview
	}
	memDate := time.Now().UTC()
	if req.HasMemoryDate() {
		memDate = req.GetMemoryDate().AsTime().UTC()
	}
	now := time.Now().UTC()
	m := core.PhotoMemory{
		OwnerID:    p.User.ID,
		Kind:       kind,
		Title:      strings.TrimSpace(req.GetTitle()),
		Subtitle:   strings.TrimSpace(req.GetSubtitle()),
		MemoryDate: memDate,
		ShowAt:     &now,
		Saved:      req.GetSaved(),
		ItemIDs:    ids,
	}
	if err := s.store.PhotoMemories().Create(ctx, &m); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.CreateMemoryResponse_builder{Memory: s.memoryToProto(ctx, &m, p.User.ID)}.Build(), nil
}

// DeleteMemory deletes a caller-owned memory.
func (s *PhotosService) DeleteMemory(ctx context.Context, req *photosv1.DeleteMemoryRequest) (*photosv1.DeleteMemoryResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	m, err := s.store.PhotoMemories().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if m.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "memory belongs to another user")
	}
	if err := s.store.PhotoMemories().Delete(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteMemoryResponse{}, nil
}

// UpdateMemoryAssets adds or removes assets from a caller-owned memory.
func (s *PhotosService) UpdateMemoryAssets(ctx context.Context, req *photosv1.UpdateMemoryAssetsRequest) (*photosv1.UpdateMemoryAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	m, err := s.store.PhotoMemories().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if m.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "memory belongs to another user")
	}
	addIDs, err := parsePhotoIDs(req.GetAddItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if len(addIDs) > 0 {
		if err := s.checkAssetsAttachable(ctx, p.User, addIDs); err != nil {
			return nil, err
		}
	}
	remIDs, err := parsePhotoIDs(req.GetRemoveItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	remSet := make(map[core.ID]bool, len(remIDs))
	for _, rid := range remIDs {
		remSet[rid] = true
	}
	next := make([]core.ID, 0, len(m.ItemIDs)+len(addIDs))
	seen := make(map[core.ID]bool)
	for _, cur := range m.ItemIDs {
		if !remSet[cur] && !seen[cur] {
			seen[cur] = true
			next = append(next, cur)
		}
	}
	for _, aid := range addIDs {
		if !seen[aid] {
			seen[aid] = true
			next = append(next, aid)
		}
	}
	m.ItemIDs = next
	if err := s.store.PhotoMemories().Update(ctx, &m); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateMemoryAssetsResponse_builder{Memory: s.memoryToProto(ctx, &m, p.User.ID)}.Build(), nil
}

// GetCalendarHeatmap returns daily photo/video counts for timeline calendar jump UI.
func (s *PhotosService) GetCalendarHeatmap(ctx context.Context, req *photosv1.GetCalendarHeatmapRequest) (*photosv1.GetCalendarHeatmapResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var after, before time.Time
	if req.HasAfter() {
		after = req.GetAfter().AsTime().UTC()
	}
	if req.HasBefore() {
		before = req.GetBefore().AsTime().UTC()
	}
	days, err := s.store.PhotoAssets().CalendarHeatmap(ctx, p.User.ID, after, before)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.CalendarHeatmapDay, len(days))
	for i, d := range days {
		out[i] = photosv1.CalendarHeatmapDay_builder{
			Date:  new(d.Date),
			Count: new(int32(d.Count)),
		}.Build()
	}
	return photosv1.GetCalendarHeatmapResponse_builder{Days: out}.Build(), nil
}

// ============================================================================
// PhotoAssetService v2 RPCs
// ============================================================================

// ShiftAssetsTakenAt shifts capture timestamps relatively and/or updates IANA timezone.
func (s *PhotosService) ShiftAssetsTakenAt(ctx context.Context, req *photosv1.ShiftAssetsTakenAtRequest) (*photosv1.ShiftAssetsTakenAtResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, ids); err != nil {
		return nil, err
	}
	tz := strings.TrimSpace(req.GetTimeZone())
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid IANA time_zone: "+tz)
		}
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	updated := 0
	for _, id := range ids {
		e, ok := bundle[id]
		if !ok {
			continue
		}
		newTaken, newOff, tzNorm, serr := core.ShiftTakenAt(e.Asset.TakenAt, e.Asset.LocalOffsetMinutes, int(req.GetDeltaMinutes()), tz)
		if serr != nil {
			return nil, connectError(ctx, serr)
		}
		patch := core.PhotoMetaPatch{
			TakenAt:            &newTaken,
			LocalOffsetMinutes: &newOff,
			LockFields:         []string{"taken_at"},
		}
		if tzNorm != "" {
			patch.TimeZone = &tzNorm
		}
		if err := s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{id}, patch); err != nil {
			return nil, connectError(ctx, err)
		}
		updated++
	}
	return photosv1.ShiftAssetsTakenAtResponse_builder{Updated: new(int32(updated))}.Build(), nil
}

// CopyAssetMeta copies albums, favorite, tags, stack or shared link membership
// from source_item_id onto target_item_id.
func (s *PhotosService) CopyAssetMeta(ctx context.Context, req *photosv1.CopyAssetMetaRequest) (*photosv1.CopyAssetMetaResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	srcID, err := core.ParseID(req.GetSourceItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	dstID, err := core.ParseID(req.GetTargetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{srcID, dstID}); err != nil {
		return nil, err
	}
	if req.GetCopyFavorite() {
		if ud, err := s.store.UserData().Get(ctx, p.User.ID, srcID); err == nil && ud.Favorite {
			dstUD, derr := s.store.UserData().Get(ctx, p.User.ID, dstID)
			if derr != nil {
				dstUD = core.UserData{UserID: p.User.ID, ItemID: dstID}
			}
			dstUD.Favorite = true
			_ = s.store.UserData().Put(ctx, &dstUD)
		}
	}
	if req.GetCopyAlbums() || req.GetCopySharedLinks() {
		// P0-02: Never attach Locked, Hidden, or Trashed target assets to shared albums or public links!
		if err := s.checkAssetsAttachable(ctx, p.User, []core.ID{dstID}); err != nil {
			return nil, err
		}
	}
	if req.GetCopyAlbums() {
		if albums, err := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, srcID); err == nil {
			for _, al := range albums {
				if _, _, rerr := s.requireAlbumRole(ctx, p.User, al.ID, core.PhotoAlbumRoleEditor); rerr == nil {
					_, _ = s.store.PhotoAlbums().AddAssets(ctx, al.ID, p.User.ID, []core.ID{dstID})
				}
			}
		}
	}
	if req.GetCopyTags() {
		if tags, err := s.store.PhotoTags().ListTagsForAsset(ctx, srcID); err == nil {
			for _, tg := range tags {
				_, _ = s.store.PhotoTags().TagAssets(ctx, tg.ID, []core.ID{dstID})
			}
		}
	}
	if req.GetCopyStack() {
		if srcAsset, serr := s.store.PhotoAssets().Get(ctx, srcID); serr == nil && srcAsset.Asset.StackID != nil {
			if oldStack, existing, gerr := s.store.PhotoAssets().GetStack(ctx, *srcAsset.Asset.StackID); gerr == nil && len(existing) > 0 {
				memberIDs := make([]core.ID, 0, len(existing)+1)
				hasDst := false
				for _, m := range existing {
					memberIDs = append(memberIDs, m.Asset.ItemID)
					if m.Asset.ItemID == dstID {
						hasDst = true
					}
				}
				if !hasDst {
					memberIDs = append(memberIDs, dstID)
					if uerr := s.store.PhotoAssets().DeleteStack(ctx, oldStack.ID); uerr != nil {
						return nil, connectError(ctx, uerr)
					}
					st := core.PhotoStack{OwnerID: oldStack.OwnerID, PrimaryItemID: oldStack.PrimaryItemID, Kind: oldStack.Kind}
					if cerr := s.store.PhotoAssets().CreateStack(ctx, &st, memberIDs); cerr != nil {
						return nil, connectError(ctx, cerr)
					}
				}
			}
		}
	}
	if req.GetCopySharedLinks() {
		if links, err := s.store.PhotoShares().ListSharedLinks(ctx, p.User.ID); err == nil {
			for i := range links {
				if links[i].Kind == core.SharedLinkSelection && slices.Contains(links[i].ItemIDs, srcID) && !slices.Contains(links[i].ItemIDs, dstID) {
					links[i].ItemIDs = append(links[i].ItemIDs, dstID)
					_ = s.store.PhotoShares().UpdateSharedLink(ctx, &links[i])
				}
			}
		}
	}
	return &photosv1.CopyAssetMetaResponse{}, nil
}

// RunAssetJobs re-runs a pipeline job on selected caller-owned assets.
func (s *PhotosService) RunAssetJobs(ctx context.Context, req *photosv1.RunAssetJobsRequest) (*photosv1.RunAssetJobsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, ids); err != nil {
		return nil, err
	}
	n, err := s.svc.RunAssetJobs(ctx, ids, req.GetJobKind())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RunAssetJobsResponse_builder{Processed: new(int32(n))}.Build(), nil
}

// ListStacks lists all stacks owned by the caller.
func (s *PhotosService) ListStacks(ctx context.Context, _ *photosv1.ListStacksRequest) (*photosv1.ListStacksResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stacks, err := s.store.PhotoAssets().ListStacks(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoStackInfo, len(stacks))
	for i, st := range stacks {
		out[i] = photosv1.PhotoStackInfo_builder{
			StackId:       new(st.ID.String()),
			PrimaryItemId: new(st.PrimaryItemID.String()),
			Kind:          new(string(st.Kind)),
			AssetCount:    new(int32(st.AssetCount)),
		}.Build()
	}
	return photosv1.ListStacksResponse_builder{Stacks: out}.Build(), nil
}

// RemoveStackAsset removes one asset from a stack (auto-dissolving if <2 remain).
func (s *PhotosService) RemoveStackAsset(ctx context.Context, req *photosv1.RemoveStackAssetRequest) (*photosv1.RemoveStackAssetResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stackID, err := core.ParseID(req.GetStackId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	st, _, err := s.store.PhotoAssets().GetStack(ctx, stackID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if st.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "stack belongs to another user")
	}
	if err := s.store.PhotoAssets().RemoveAssetFromStack(ctx, stackID, itemID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.RemoveStackAssetResponse{}, nil
}

// BulkUnstack dissolves multiple stacks owned by the caller.
func (s *PhotosService) BulkUnstack(ctx context.Context, req *photosv1.BulkUnstackRequest) (*photosv1.BulkUnstackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetStackIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	removed := 0
	for _, sid := range ids {
		st, _, err := s.store.PhotoAssets().GetStack(ctx, sid)
		if err != nil || st.OwnerID != p.User.ID {
			continue
		}
		if err := s.store.PhotoAssets().DeleteStack(ctx, sid); err == nil {
			removed++
		}
	}
	return photosv1.BulkUnstackResponse_builder{Removed: new(int32(removed))}.Build(), nil
}

// DismissDuplicateGroup marks a duplicate group as not-a-duplicate so it never resurfaces.
func (s *PhotosService) DismissDuplicateGroup(ctx context.Context, req *photosv1.DismissDuplicateGroupRequest) (*photosv1.DismissDuplicateGroupResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	gid, err := core.ParseID(req.GetGroupId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoAssets().DismissDuplicateGroup(ctx, p.User.ID, gid); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DismissDuplicateGroupResponse{}, nil
}

// GetDownloadInfo plans multi-part ZIP archive splits for a selection or album.
func (s *PhotosService) GetDownloadInfo(ctx context.Context, req *photosv1.GetDownloadInfoRequest) (*photosv1.GetDownloadInfoResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ids []core.ID
	if req.GetAlbumId() != "" {
		aid, err := core.ParseID(req.GetAlbumId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if _, _, err := s.requireAlbumRole(ctx, p.User, aid, core.PhotoAlbumRoleViewer); err != nil {
			return nil, err
		}
		ids, _ = s.store.PhotoAlbums().ListAssetIDs(ctx, aid)
	} else {
		ids, err = parsePhotoIDs(req.GetItemIds())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
	}
	splitMB := int(req.GetArchiveSizeMb())
	if splitMB <= 0 {
		if us, uerr := s.store.PhotoExtras().GetUserSettings(ctx, p.User.ID); uerr == nil && us.ArchiveSplitMB > 0 {
			splitMB = us.ArchiveSplitMB
		}
	}
	total, parts, err := s.svc.PlanDownloadArchives(ctx, p.User, ids, splitMB, req.GetIncludeMotion())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	pbParts := make([]*photosv1.DownloadArchivePart, len(parts))
	for i, pt := range parts {
		strs := make([]string, len(pt.ItemIDs))
		for j, id := range pt.ItemIDs {
			strs[j] = id.String()
		}
		pbParts[i] = photosv1.DownloadArchivePart_builder{
			ItemIds:    strs,
			TotalBytes: new(pt.TotalBytes),
		}.Build()
	}
	return photosv1.GetDownloadInfoResponse_builder{
		TotalBytes: new(total),
		Archives:   pbParts,
	}.Build(), nil
}

// ListAssetMetadata lists arbitrary per-asset KV JSON entries.
func (s *PhotosService) ListAssetMetadata(ctx context.Context, req *photosv1.ListAssetMetadataRequest) (*photosv1.ListAssetMetadataResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	itemID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if err := s.checkAssetReadable(ctx, p.User, &entry.Asset, ""); err != nil {
		return nil, err
	}
	rows, err := s.store.PhotoAssets().ListMetadata(ctx, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoAssetMetadataEntry, len(rows))
	for i, r := range rows {
		out[i] = photosv1.PhotoAssetMetadataEntry_builder{
			ItemId:    new(r.ItemID.String()),
			Key:       new(r.Key),
			ValueJson: new(r.ValueJSON),
		}.Build()
	}
	return photosv1.ListAssetMetadataResponse_builder{Entries: out}.Build(), nil
}

// SetAssetMetadata upserts an arbitrary per-asset KV JSON entry.
func (s *PhotosService) SetAssetMetadata(ctx context.Context, req *photosv1.SetAssetMetadataRequest) (*photosv1.SetAssetMetadataResponse, error) {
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
	m := core.PhotoAssetMetadata{ItemID: itemID, Key: req.GetKey(), ValueJSON: req.GetValueJson()}
	if err := s.store.PhotoAssets().SetMetadata(ctx, &m); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.SetAssetMetadataResponse_builder{
		Entry: photosv1.PhotoAssetMetadataEntry_builder{
			ItemId:    new(m.ItemID.String()),
			Key:       new(m.Key),
			ValueJson: new(m.ValueJSON),
		}.Build(),
	}.Build(), nil
}

// DeleteAssetMetadata deletes one per-asset KV metadata key.
func (s *PhotosService) DeleteAssetMetadata(ctx context.Context, req *photosv1.DeleteAssetMetadataRequest) (*photosv1.DeleteAssetMetadataResponse, error) {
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
	if err := s.store.PhotoAssets().DeleteMetadata(ctx, itemID, req.GetKey()); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteAssetMetadataResponse{}, nil
}

// GetPhotoUserSettings returns per-user Photos preferences, quota usage and PIN status.
func (s *PhotosService) GetPhotoUserSettings(ctx context.Context, _ *photosv1.GetPhotoUserSettingsRequest) (*photosv1.GetPhotoUserSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	us, err := s.store.PhotoExtras().GetUserSettings(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.GetPhotoUserSettingsResponse_builder{
		Settings: s.userSettingsToProto(ctx, &us, s.svc.HasLockedFolderPin(ctx, p.User.ID)),
	}.Build(), nil
}

// UpdatePhotoUserSettings updates per-user Photos preferences.
func (s *PhotosService) UpdatePhotoUserSettings(ctx context.Context, req *photosv1.UpdatePhotoUserSettingsRequest) (*photosv1.UpdatePhotoUserSettingsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	us, err := s.store.PhotoExtras().GetUserSettings(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if req.GetSetStorageLabel() {
		us.StorageLabel = strings.TrimSpace(req.GetStorageLabel())
	}
	if req.GetSetMemoriesEnabled() {
		us.MemoriesEnabled = req.GetMemoriesEnabled()
	}
	if req.GetMemorySlideMs() > 0 {
		us.MemorySlideMs = int(req.GetMemorySlideMs())
	}
	if req.GetArchiveSplitMb() > 0 {
		us.ArchiveSplitMB = int(req.GetArchiveSplitMb())
	}
	if req.GetSetIncludeMotionInDownload() {
		us.IncludeMotionInDownload = req.GetIncludeMotionInDownload()
	}
	if req.GetSetHoverPlayLive() {
		us.HoverPlayLive = req.GetHoverPlayLive()
	}
	if req.GetSetShowOriginalInLightbox() {
		us.ShowOriginalInLightbox = req.GetShowOriginalInLightbox()
	}
	if req.GetSetConfirmPermanentDelete() {
		us.ConfirmPermanentDelete = req.GetConfirmPermanentDelete()
	}
	if req.GetPeopleMinFaces() > 0 {
		us.PeopleMinFaces = int(req.GetPeopleMinFaces())
	}
	if err := s.store.PhotoExtras().PutUserSettings(ctx, &us); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdatePhotoUserSettingsResponse_builder{
		Settings: s.userSettingsToProto(ctx, &us, s.svc.HasLockedFolderPin(ctx, p.User.ID)),
	}.Build(), nil
}

// SetLockedFolderPin creates, rotates or clears the caller's Locked Folder PIN.
func (s *PhotosService) SetLockedFolderPin(ctx context.Context, req *photosv1.SetLockedFolderPinRequest) (*photosv1.SetLockedFolderPinResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	hasPin, err := s.svc.SetLockedFolderPin(ctx, p.User.ID, req.GetCurrentPassword(), req.GetNewPin(), req.GetClearPin())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.SetLockedFolderPinResponse_builder{HasPin: new(hasPin)}.Build(), nil
}

func (s *PhotosService) userSettingsToProto(ctx context.Context, us *core.PhotoUserSettings, hasPin bool) *photosv1.PhotoUserSettings {
	var used int64
	if stats, err := s.store.PhotoAssets().StorageStats(ctx, []core.ID{us.UserID}); err == nil {
		used = stats.PhotoBytes + stats.VideoBytes
	}
	return photosv1.PhotoUserSettings_builder{
		QuotaBytes:              new(us.QuotaBytes),
		UsedBytes:               new(used),
		StorageLabel:            new(us.StorageLabel),
		MemoriesEnabled:         new(us.MemoriesEnabled),
		MemorySlideMs:           new(int32(us.MemorySlideMs)),
		ArchiveSplitMb:          new(int32(us.ArchiveSplitMB)),
		IncludeMotionInDownload: new(us.IncludeMotionInDownload),
		HoverPlayLive:           new(us.HoverPlayLive),
		ShowOriginalInLightbox:  new(us.ShowOriginalInLightbox),
		ConfirmPermanentDelete:  new(us.ConfirmPermanentDelete),
		PeopleMinFaces:          new(int32(us.PeopleMinFaces)),
		HasPin:                  new(hasPin),
	}.Build()
}

// ============================================================================
// PhotoAlbumService v2 RPCs
// ============================================================================

// LeaveAlbum removes the caller from a shared album they do not own.
func (s *PhotosService) LeaveAlbum(ctx context.Context, req *photosv1.LeaveAlbumRequest) (*photosv1.LeaveAlbumResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumID, err := core.ParseID(req.GetAlbumId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	al, err := s.store.PhotoAlbums().Get(ctx, albumID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if al.OwnerID == p.User.ID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "album owner cannot leave their own album")
	}
	if err := s.store.PhotoAlbums().RemoveMember(ctx, albumID, p.User.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.LeaveAlbumResponse{}, nil
}

// AddAssetsToAlbums adds assets to multiple albums in one request.
func (s *PhotosService) AddAssetsToAlbums(ctx context.Context, req *photosv1.AddAssetsToAlbumsRequest) (*photosv1.AddAssetsToAlbumsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albumIDs, err := parsePhotoIDs(req.GetAlbumIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	itemIDs, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsAttachable(ctx, p.User, itemIDs); err != nil {
		return nil, err
	}
	totalAdded := 0
	for _, aid := range albumIDs {
		if _, _, err := s.requireAlbumRole(ctx, p.User, aid, core.PhotoAlbumRoleEditor); err != nil {
			return nil, err
		}
		n, err := s.store.PhotoAlbums().AddAssets(ctx, aid, p.User.ID, itemIDs)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		totalAdded += n
	}
	return photosv1.AddAssetsToAlbumsResponse_builder{Added: new(int32(totalAdded))}.Build(), nil
}

// GetAlbumMapClusters returns geotagged map clusters scoped to one album.
func (s *PhotosService) GetAlbumMapClusters(ctx context.Context, req *photosv1.GetAlbumMapClustersRequest) (*photosv1.GetAlbumMapClustersResponse, error) {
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
	ids, err := s.store.PhotoAlbums().ListAssetIDs(ctx, albumID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	prec := zoomToGeohashPrecision(int(req.GetZoom()))
	type acc struct {
		latSum, lonSum float64
		count          int
		cover          core.PhotoAsset
		city, country  string
	}
	groups := make(map[string]*acc)
	for _, id := range ids {
		e, ok := bundle[id]
		if !ok || e.Asset.TrashedAt != nil ||
			e.Asset.Visibility == core.PhotoVisibilityLocked ||
			e.Asset.Visibility == core.PhotoVisibilityHidden ||
			e.Exif == nil || e.Exif.Latitude == nil || e.Exif.Longitude == nil || e.Exif.Geohash == "" {
			continue
		}
		key := e.Exif.Geohash
		if len(key) > prec {
			key = key[:prec]
		}
		g := groups[key]
		if g == nil {
			g = &acc{cover: e.Asset, city: e.Exif.City, country: e.Exif.Country}
			groups[key] = g
		}
		g.latSum += *e.Exif.Latitude
		g.lonSum += *e.Exif.Longitude
		g.count++
	}
	out := make([]*photosv1.MapCluster, 0, len(groups))
	for gh, g := range groups {
		cid := g.cover.ItemID.String()
		out = append(out, photosv1.MapCluster_builder{
			Geohash:       new(gh),
			Latitude:      new(g.latSum / float64(g.count)),
			Longitude:     new(g.lonSum / float64(g.count)),
			Count:         new(int32(g.count)),
			CoverItemId:   new(cid),
			Thumbhash:     g.cover.Thumbhash,
			CoverThumbUrl: new(photoTierURL(ctx, cid, "thumb")),
			City:          new(g.city),
			Country:       new(g.country),
		}.Build())
	}
	return photosv1.GetAlbumMapClustersResponse_builder{Clusters: out}.Build(), nil
}

// GetAlbumStats returns owned, shared and unshared album counts for the caller.
func (s *PhotosService) GetAlbumStats(ctx context.Context, _ *photosv1.GetAlbumStatsRequest) (*photosv1.GetAlbumStatsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	albums, err := s.store.PhotoAlbums().ListForUser(ctx, p.User.ID, s.homeMemberIDs(ctx))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var owned, shared, notShared int32
	for _, al := range albums {
		members, _ := s.store.PhotoAlbums().ListMembers(ctx, al.ID)
		isShared := al.AutoHome || len(members) > 1 || al.OwnerID != p.User.ID
		if al.OwnerID == p.User.ID {
			owned++
			if !isShared {
				notShared++
			}
		}
		if isShared {
			shared++
		}
	}
	return photosv1.GetAlbumStatsResponse_builder{
		Owned:     new(owned),
		Shared:    new(shared),
		NotShared: new(notShared),
	}.Build(), nil
}

// GetAlbumContributions returns per-user photo counts inside an album.
func (s *PhotosService) GetAlbumContributions(ctx context.Context, req *photosv1.GetAlbumContributionsRequest) (*photosv1.GetAlbumContributionsResponse, error) {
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
	ids, err := s.store.PhotoAlbums().ListAssetIDs(ctx, albumID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	counts := make(map[core.ID]int32)
	for _, id := range ids {
		if e, ok := bundle[id]; ok && e.Asset.TrashedAt == nil &&
			e.Asset.Visibility != core.PhotoVisibilityLocked &&
			e.Asset.Visibility != core.PhotoVisibilityHidden {
			counts[e.Asset.OwnerID]++
		}
	}
	out := make([]*photosv1.AlbumContribution, 0, len(counts))
	for uid, cnt := range counts {
		name := ""
		if u, err := s.store.Users().Get(ctx, uid); err == nil {
			name = userDisplayName(u)
		}
		out = append(out, photosv1.AlbumContribution_builder{
			UserId:     new(uid.String()),
			UserName:   new(name),
			AssetCount: new(cnt),
		}.Build())
	}
	return photosv1.GetAlbumContributionsResponse_builder{Contributions: out}.Build(), nil
}

// ============================================================================
// PhotoPersonService v2 RPCs (Closest People, Person Share, Family Cluster Groups)
// ============================================================================

// ListClosestPeople returns people sorted by face embedding centroid similarity.
func (s *PhotosService) ListClosestPeople(ctx context.Context, req *photosv1.ListClosestPeopleRequest) (*photosv1.ListClosestPeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	target, err := s.store.PhotoPeople().Get(ctx, pid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if target.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
	}
	matches, err := s.svc.FindClosestPeople(ctx, p.User.ID, pid, int(req.GetLimit()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	people := make([]*photosv1.PhotoPerson, len(matches))
	scores := make([]float32, len(matches))
	for i := range matches {
		people[i] = s.personToProto(ctx, &matches[i].Person)
		scores[i] = matches[i].Score
	}
	return photosv1.ListClosestPeopleResponse_builder{People: people, Scores: scores}.Build(), nil
}

// SharePerson grants another user read access to a specific person.
func (s *PhotosService) SharePerson(ctx context.Context, req *photosv1.SharePersonRequest) (*photosv1.SharePersonResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	uid, err := core.ParseID(req.GetUserId())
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
	if err := s.store.PhotoExtras().SharePerson(ctx, pid, uid); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.SharePersonResponse{}, nil
}

// UnsharePerson revokes another user's access to a person.
func (s *PhotosService) UnsharePerson(ctx context.Context, req *photosv1.UnsharePersonRequest) (*photosv1.UnsharePersonResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	uid, err := core.ParseID(req.GetUserId())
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
	if err := s.store.PhotoExtras().UnsharePerson(ctx, pid, uid); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.UnsharePersonResponse{}, nil
}

// ListClusterGroups lists family face-clustering groups for the caller.
func (s *PhotosService) ListClusterGroups(ctx context.Context, _ *photosv1.ListClusterGroupsRequest) (*photosv1.ListClusterGroupsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	groups, memMap, err := s.store.PhotoExtras().ListClusterGroups(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoClusterGroup, len(groups))
	for i, g := range groups {
		out[i] = s.clusterGroupToProto(ctx, g, memMap[g.ID])
	}
	return photosv1.ListClusterGroupsResponse_builder{Groups: out}.Build(), nil
}

// CreateClusterGroup creates a family face-clustering group.
func (s *PhotosService) CreateClusterGroup(ctx context.Context, req *photosv1.CreateClusterGroupRequest) (*photosv1.CreateClusterGroupResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	g := core.PhotoClusterGroup{Name: strings.TrimSpace(req.GetName()), OwnerID: p.User.ID}
	if err := s.store.PhotoExtras().CreateClusterGroup(ctx, &g); err != nil {
		return nil, connectError(ctx, err)
	}
	for _, uidStr := range req.GetMemberUserIds() {
		if uid, perr := core.ParseID(uidStr); perr == nil && uid != p.User.ID {
			_ = s.store.PhotoExtras().UpsertClusterGroupMember(ctx, &core.PhotoClusterGroupMember{
				GroupID: g.ID, UserID: uid, Status: "invited",
			})
		}
	}
	_, memMap, _ := s.store.PhotoExtras().ListClusterGroups(ctx, p.User.ID)
	return photosv1.CreateClusterGroupResponse_builder{
		Group: s.clusterGroupToProto(ctx, g, memMap[g.ID]),
	}.Build(), nil
}

// JoinClusterGroup accepts an explicit invitation to a cluster group (P0-04).
func (s *PhotosService) JoinClusterGroup(ctx context.Context, req *photosv1.JoinClusterGroupRequest) (*photosv1.JoinClusterGroupResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	gid, err := core.ParseID(req.GetGroupId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoExtras().JoinClusterGroup(ctx, gid, p.User.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.JoinClusterGroupResponse{}, nil
}

// LeaveClusterGroup removes the caller from a cluster group.
func (s *PhotosService) LeaveClusterGroup(ctx context.Context, req *photosv1.LeaveClusterGroupRequest) (*photosv1.LeaveClusterGroupResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	gid, err := core.ParseID(req.GetGroupId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.store.PhotoExtras().RemoveClusterGroupMember(ctx, gid, p.User.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.LeaveClusterGroupResponse{}, nil
}

func (s *PhotosService) clusterGroupToProto(ctx context.Context, g core.PhotoClusterGroup, members []core.PhotoClusterGroupMember) *photosv1.PhotoClusterGroup {
	pbMems := make([]*photosv1.PhotoClusterGroupMember, len(members))
	for i, m := range members {
		name := ""
		if u, err := s.store.Users().Get(ctx, m.UserID); err == nil {
			name = userDisplayName(u)
		}
		pbMems[i] = photosv1.PhotoClusterGroupMember_builder{
			UserId:   new(m.UserID.String()),
			UserName: new(name),
			Status:   new(m.Status),
		}.Build()
	}
	return photosv1.PhotoClusterGroup_builder{
		Id:      new(g.ID.String()),
		Name:    new(g.Name),
		OwnerId: new(g.OwnerID.String()),
		Members: pbMems,
	}.Build()
}

// ============================================================================
// PhotoShareService v2 RPCs (Add/Remove Selection Shared Link Assets)
// ============================================================================

// AddSharedLinkAssets appends assets to a selection shared link.
func (s *PhotosService) AddSharedLinkAssets(ctx context.Context, req *photosv1.AddSharedLinkAssetsRequest) (*photosv1.AddSharedLinkAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	linkID, err := core.ParseID(req.GetLinkId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	link, err := s.store.PhotoShares().GetSharedLink(ctx, linkID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if link.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "shared link belongs to another user")
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsAttachable(ctx, p.User, ids); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !slices.Contains(link.ItemIDs, id) {
			link.ItemIDs = append(link.ItemIDs, id)
		}
	}
	if err := s.store.PhotoShares().UpdateSharedLink(ctx, &link); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.AddSharedLinkAssetsResponse_builder{Link: sharedLinkToProto(&link, "")}.Build(), nil
}

// RemoveSharedLinkAssets removes assets from a selection shared link.
func (s *PhotosService) RemoveSharedLinkAssets(ctx context.Context, req *photosv1.RemoveSharedLinkAssetsRequest) (*photosv1.RemoveSharedLinkAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	linkID, err := core.ParseID(req.GetLinkId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	link, err := s.store.PhotoShares().GetSharedLink(ctx, linkID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if link.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "shared link belongs to another user")
	}
	remIDs, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	remSet := make(map[core.ID]bool, len(remIDs))
	for _, id := range remIDs {
		remSet[id] = true
	}
	next := make([]core.ID, 0, len(link.ItemIDs))
	for _, id := range link.ItemIDs {
		if !remSet[id] {
			next = append(next, id)
		}
	}
	link.ItemIDs = next
	if err := s.store.PhotoShares().UpdateSharedLink(ctx, &link); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RemoveSharedLinkAssetsResponse_builder{Link: sharedLinkToProto(&link, "")}.Build(), nil
}

// ============================================================================
// PhotoSearchService v2 RPCs (Random, Large Assets, Places, Reverse Geocode)
// ============================================================================

// GetRandomPhotos returns a random sample of visible timeline assets.
func (s *PhotosService) GetRandomPhotos(ctx context.Context, req *photosv1.GetRandomPhotosRequest) (*photosv1.GetRandomPhotosResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	owners, err := s.ownerScope(ctx, p.User.ID, req.GetWithPartners())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var favPtr *bool
	if req.GetFavoriteOnly() {
		t := true
		favPtr = &t
	}
	page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
		OwnerIDs: owners,
		Favorite: favPtr,
		Limit:    1000,
	}, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	cnt := int(req.GetCount())
	if cnt <= 0 || cnt > 100 {
		cnt = 20
	}
	items := slices.Clone(page.Items)
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	if len(items) > cnt {
		items = items[:cnt]
	}
	out := make([]*photosv1.PhotoAsset, len(items))
	for i := range items {
		out[i] = s.assetSummaryToProto(ctx, &items[i], p.User.ID, true)
	}
	return photosv1.GetRandomPhotosResponse_builder{Assets: out}.Build(), nil
}

// ListLargeAssets returns assets sorted descending by file size for storage cleanup.
func (s *PhotosService) ListLargeAssets(ctx context.Context, req *photosv1.ListLargeAssetsRequest) (*photosv1.ListLargeAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
		OwnerIDs:    []core.ID{p.User.ID},
		MediaType:   photoMediaTypeFromProto(req.GetMediaType()),
		MinFileSize: req.GetMinBytes(),
		OrderBy:     "file_size",
		OrderAsc:    false,
		Limit:       limit,
		Offset:      int(req.GetOffset()),
	}, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoAsset, len(page.Items))
	for i := range page.Items {
		out[i] = s.assetSummaryToProto(ctx, &page.Items[i], p.User.ID, true)
	}
	return photosv1.ListLargeAssetsResponse_builder{
		Assets: out,
		Total:  new(int32(page.Total)),
	}.Build(), nil
}

// ListPlaces returns cities/states/countries aggregated with counts & covers.
func (s *PhotosService) ListPlaces(ctx context.Context, req *photosv1.ListPlacesRequest) (*photosv1.ListPlacesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	owners, err := s.ownerScope(ctx, p.User.ID, req.GetWithPartners())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	libIDs, err := s.accessiblePhotoLibraries(ctx, p.User, nil)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	places, err := s.store.PhotoAssets().ListPlaces(ctx, owners, libIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoPlace, len(places))
	for i, pl := range places {
		cid := pl.CoverItemID.String()
		out[i] = photosv1.PhotoPlace_builder{
			City:           new(pl.City),
			State:          new(pl.State),
			Country:        new(pl.Country),
			Count:          new(int32(pl.Count)),
			CoverItemId:    new(cid),
			CoverThumbUrl:  new(photoTierURL(ctx, cid, "thumb")),
			CoverThumbhash: pl.Thumbhash,
		}.Build()
	}
	return photosv1.ListPlacesResponse_builder{Places: out}.Build(), nil
}

// ReverseGeocode resolves (latitude, longitude) offline via libs/geodata.
func (s *PhotosService) ReverseGeocode(ctx context.Context, req *photosv1.ReverseGeocodeRequest) (*photosv1.ReverseGeocodeResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	lang := req.GetLanguage()
	if lang == "" {
		lang = "en"
	}
	city, state, country, ok := s.svc.Geo().ReverseGeocode(req.GetLatitude(), req.GetLongitude(), lang)
	return photosv1.ReverseGeocodeResponse_builder{
		City:    new(city),
		State:   new(state),
		Country: new(country),
		Found:   new(ok),
	}.Build(), nil
}

// ============================================================================
// PhotoTagService (Hierarchical Tags)
// ============================================================================

// ListTags returns all hierarchical tags owned by the caller.
func (s *PhotosService) ListTags(ctx context.Context, _ *photosv1.ListTagsRequest) (*photosv1.ListTagsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tags, err := s.store.PhotoTags().List(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoTag, len(tags))
	for i := range tags {
		out[i] = photoTagToProto(&tags[i])
	}
	return photosv1.ListTagsResponse_builder{Tags: out}.Build(), nil
}

// CreateTag creates a hierarchical tag path (auto-creating missing parent nodes).
func (s *PhotosService) CreateTag(ctx context.Context, req *photosv1.CreateTagRequest) (*photosv1.CreateTagResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.store.PhotoTags().UpsertByValue(ctx, p.User.ID, req.GetValue(), req.GetColor())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.CreateTagResponse_builder{Tag: photoTagToProto(&t)}.Build(), nil
}

// UpdateTag renames a tag (cascading prefix rename to descendants) or changes its color.
func (s *PhotosService) UpdateTag(ctx context.Context, req *photosv1.UpdateTagRequest) (*photosv1.UpdateTagResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := core.ParseID(req.GetTagId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	t, err := s.store.PhotoTags().Get(ctx, tid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if t.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "tag belongs to another user")
	}
	if (req.GetSetValue() || strings.TrimSpace(req.GetValue()) != "") && strings.TrimSpace(req.GetValue()) != "" {
		raw := strings.TrimSpace(req.GetValue())
		if strings.Contains(raw, "/") {
			// Full path rename / reparenting (P1-08).
			norm := core.NormalizePhotoTagValue(raw)
			parts := strings.Split(norm, "/")
			t.Value = norm
			t.Name = parts[len(parts)-1]
		} else {
			// Single segment rename in place, preserving current parent prefix.
			t.Value = ""
			t.Name = raw
		}
	}
	if req.GetSetColor() {
		t.Color = req.GetColor()
	}
	if err := s.store.PhotoTags().Update(ctx, &t); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateTagResponse_builder{Tag: photoTagToProto(&t)}.Build(), nil
}

// DeleteTag deletes a tag and its descendants.
func (s *PhotosService) DeleteTag(ctx context.Context, req *photosv1.DeleteTagRequest) (*photosv1.DeleteTagResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := core.ParseID(req.GetTagId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	t, err := s.store.PhotoTags().Get(ctx, tid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if t.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "tag belongs to another user")
	}
	if err := s.store.PhotoTags().Delete(ctx, tid); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteTagResponse{}, nil
}

// TagAssets attaches a tag to one or more caller-owned assets and fires asset_tag workflows.
func (s *PhotosService) TagAssets(ctx context.Context, req *photosv1.TagAssetsRequest) (*photosv1.TagAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := core.ParseID(req.GetTagId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	t, err := s.store.PhotoTags().Get(ctx, tid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if t.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "tag belongs to another user")
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, ids); err != nil {
		return nil, err
	}
	n, err := s.store.PhotoTags().TagAssets(ctx, tid, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	s.svc.TriggerWorkflows(ctx, p.User.ID, "asset_tag", ids)
	return photosv1.TagAssetsResponse_builder{Tagged: new(int32(n))}.Build(), nil
}

// UntagAssets detaches a tag from caller-owned assets.
func (s *PhotosService) UntagAssets(ctx context.Context, req *photosv1.UntagAssetsRequest) (*photosv1.UntagAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tid, err := core.ParseID(req.GetTagId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	t, err := s.store.PhotoTags().Get(ctx, tid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if t.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "tag belongs to another user")
	}
	ids, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, ids); err != nil {
		return nil, err
	}
	n, err := s.store.PhotoTags().UntagAssets(ctx, tid, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UntagAssetsResponse_builder{Untagged: new(int32(n))}.Build(), nil
}

func photoTagToProto(t *core.PhotoTag) *photosv1.PhotoTag {
	b := photosv1.PhotoTag_builder{
		Id:         new(t.ID.String()),
		Name:       new(t.Name),
		Value:      new(t.Value),
		Color:      new(t.Color),
		AssetCount: new(int32(t.AssetCount)),
		CreateTime: timestamppb.New(t.CreatedAt),
	}
	if t.ParentID != nil {
		b.ParentId = new(t.ParentID.String())
	}
	return b.Build()
}

// ============================================================================
// PhotoWorkflowService (Declarative Rule-Based Automation)
// ============================================================================

// ListWorkflows lists workflows owned by the caller.
func (s *PhotosService) ListWorkflows(ctx context.Context, _ *photosv1.ListWorkflowsRequest) (*photosv1.ListWorkflowsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	wfs, err := s.store.PhotoExtras().ListWorkflows(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoWorkflow, len(wfs))
	for i := range wfs {
		out[i] = workflowToProto(&wfs[i])
	}
	return photosv1.ListWorkflowsResponse_builder{Workflows: out}.Build(), nil
}

// CreateWorkflow creates a new photo automation workflow.
func (s *PhotosService) CreateWorkflow(ctx context.Context, req *photosv1.CreateWorkflowRequest) (*photosv1.CreateWorkflowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.ValidateWorkflowActions(ctx, p.User.ID, req.GetActionsJson()); err != nil {
		return nil, connectError(ctx, err)
	}
	wf := core.PhotoWorkflow{
		OwnerID:     p.User.ID,
		Name:        strings.TrimSpace(req.GetName()),
		Description: req.GetDescription(),
		Enabled:     req.GetEnabled(),
		Trigger:     req.GetTrigger(),
		FiltersJSON: req.GetFiltersJson(),
		ActionsJSON: req.GetActionsJson(),
	}
	if err := s.store.PhotoExtras().CreateWorkflow(ctx, &wf); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.CreateWorkflowResponse_builder{Workflow: workflowToProto(&wf)}.Build(), nil
}

// UpdateWorkflow updates an existing workflow owned by the caller.
func (s *PhotosService) UpdateWorkflow(ctx context.Context, req *photosv1.UpdateWorkflowRequest) (*photosv1.UpdateWorkflowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	wf, err := s.store.PhotoExtras().GetWorkflow(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if wf.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "workflow belongs to another user")
	}
	if req.HasName() && strings.TrimSpace(req.GetName()) != "" {
		wf.Name = strings.TrimSpace(req.GetName())
	}
	if req.HasDescription() {
		wf.Description = req.GetDescription()
	}
	if req.GetSetEnabled() {
		wf.Enabled = req.GetEnabled()
	}
	if req.HasTrigger() && req.GetTrigger() != "" {
		wf.Trigger = req.GetTrigger()
	}
	if req.HasFiltersJson() {
		wf.FiltersJSON = req.GetFiltersJson()
	}
	if req.HasActionsJson() {
		if err := s.svc.ValidateWorkflowActions(ctx, p.User.ID, req.GetActionsJson()); err != nil {
			return nil, connectError(ctx, err)
		}
		wf.ActionsJSON = req.GetActionsJson()
	}
	if err := s.store.PhotoExtras().UpdateWorkflow(ctx, &wf); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateWorkflowResponse_builder{Workflow: workflowToProto(&wf)}.Build(), nil
}

// DeleteWorkflow removes a workflow and its logs.
func (s *PhotosService) DeleteWorkflow(ctx context.Context, req *photosv1.DeleteWorkflowRequest) (*photosv1.DeleteWorkflowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	wf, err := s.store.PhotoExtras().GetWorkflow(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if wf.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "workflow belongs to another user")
	}
	if err := s.store.PhotoExtras().DeleteWorkflow(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteWorkflowResponse{}, nil
}

// RunWorkflow executes a workflow manually against selected or all caller assets.
func (s *PhotosService) RunWorkflow(ctx context.Context, req *photosv1.RunWorkflowRequest) (*photosv1.RunWorkflowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	wf, err := s.store.PhotoExtras().GetWorkflow(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if wf.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "workflow belongs to another user")
	}
	itemIDs, err := parsePhotoIDs(req.GetItemIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	matched, executed, err := s.svc.RunWorkflow(ctx, &wf, itemIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RunWorkflowResponse_builder{
		Matched:  new(int32(matched)),
		Executed: new(int32(executed)),
	}.Build(), nil
}

// ListWorkflowLogs returns recent execution logs for a workflow.
func (s *PhotosService) ListWorkflowLogs(ctx context.Context, req *photosv1.ListWorkflowLogsRequest) (*photosv1.ListWorkflowLogsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	wf, err := s.store.PhotoExtras().GetWorkflow(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if wf.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "workflow belongs to another user")
	}
	logs, err := s.store.PhotoExtras().ListWorkflowLogs(ctx, id, int(req.GetLimit()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoWorkflowLog, len(logs))
	for i, l := range logs {
		out[i] = photosv1.PhotoWorkflowLog_builder{
			Id:         new(l.ID.String()),
			WorkflowId: new(l.WorkflowID.String()),
			ItemId:     new(l.ItemID.String()),
			Status:     new(l.Status),
			Message:    new(l.Message),
			CreateTime: timestamppb.New(l.CreatedAt),
		}.Build()
	}
	return photosv1.ListWorkflowLogsResponse_builder{Logs: out}.Build(), nil
}

func workflowToProto(wf *core.PhotoWorkflow) *photosv1.PhotoWorkflow {
	return photosv1.PhotoWorkflow_builder{
		Id:          new(wf.ID.String()),
		Name:        new(wf.Name),
		Description: new(wf.Description),
		Enabled:     new(wf.Enabled),
		Trigger:     new(wf.Trigger),
		FiltersJson: new(wf.FiltersJSON),
		ActionsJson: new(wf.ActionsJSON),
		CreateTime:  timestamppb.New(wf.CreatedAt),
		UpdateTime:  timestamppb.New(wf.UpdatedAt),
	}.Build()
}

// ============================================================================
// PhotoAdminService (Admin-Only Console: Template, Jobs, Integrity, Quotas)
// ============================================================================

func requirePhotoAdmin(ctx context.Context) (core.User, error) {
	p, err := principal(ctx)
	if err != nil {
		return core.User{}, err
	}
	if !p.User.IsAdmin() {
		return core.User{}, connect.NewError(connect.CodePermissionDenied, "administrator permission required")
	}
	return p.User, nil
}

// PreviewStorageTemplate validates and renders a sample storage template path.
func (s *PhotosService) PreviewStorageTemplate(ctx context.Context, req *photosv1.PreviewStorageTemplateRequest) (*photosv1.PreviewStorageTemplateResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	sampleTime := time.Date(2026, 7, 15, 14, 32, 8, 456_000_000, time.UTC)
	albumStart := time.Date(2026, 7, 12, 0, 0, 0, 0, time.UTC)
	albumEnd := time.Date(2026, 7, 20, 0, 0, 0, 0, time.UTC)
	rendered, err := core.RenderStorageTemplate(req.GetTemplate(), core.StorageTemplateMeta{
		TakenAt:        sampleTime,
		Filename:       "IMG_2048",
		Extension:      "heic",
		AssetID:        core.NewID(),
		AlbumName:      req.GetAlbumName(),
		AlbumStartDate: &albumStart,
		AlbumEndDate:   &albumEnd,
		StorageLabel:   req.GetStorageLabel(),
	})
	if err != nil {
		return photosv1.PreviewStorageTemplateResponse_builder{
			Valid:        new(false),
			ErrorMessage: new(err.Error()),
		}.Build(), nil
	}
	return photosv1.PreviewStorageTemplateResponse_builder{
		RenderedPath: new(rendered),
		Valid:        new(true),
	}.Build(), nil
}

// RunStorageTemplateMigration moves managed photo files to match their library template.
func (s *PhotosService) RunStorageTemplateMigration(ctx context.Context, req *photosv1.RunStorageTemplateMigrationRequest) (*photosv1.RunStorageTemplateMigrationResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	var libID *core.ID
	if req.GetLibraryId() != "" {
		id, err := core.ParseID(req.GetLibraryId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		libID = &id
	}
	scanned, moved, failed, err := s.svc.MigrateStorageTemplate(ctx, libID, req.GetDryRun())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RunStorageTemplateMigrationResponse_builder{
		Scanned: new(int32(scanned)),
		Moved:   new(int32(moved)),
		Failed:  new(int32(failed)),
	}.Build(), nil
}

// GetPhotoJobStats returns queue counts for all photo background maintenance jobs.
func (s *PhotosService) GetPhotoJobStats(ctx context.Context, _ *photosv1.GetPhotoJobStatsRequest) (*photosv1.GetPhotoJobStatsResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	stats, err := s.svc.GetPhotoJobStats(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoJobQueueStat, len(stats))
	for i, st := range stats {
		out[i] = photosv1.PhotoJobQueueStat_builder{
			Name:         new(st.Name),
			TotalAssets:  new(int32(st.TotalAssets)),
			MissingCount: new(int32(st.MissingCount)),
		}.Build()
	}
	return photosv1.GetPhotoJobStatsResponse_builder{Queues: out}.Build(), nil
}

// RunPhotoJob triggers a global photo maintenance job (admin only).
func (s *PhotosService) RunPhotoJob(ctx context.Context, req *photosv1.RunPhotoJobRequest) (*photosv1.RunPhotoJobResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	n, err := s.svc.RunPhotoJob(ctx, req.GetJobKind(), req.GetAll())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RunPhotoJobResponse_builder{Processed: new(int32(n))}.Build(), nil
}

// RunIntegrityCheck scans photo libraries for untracked, missing and corrupted files.
func (s *PhotosService) RunIntegrityCheck(ctx context.Context, req *photosv1.RunIntegrityCheckRequest) (*photosv1.RunIntegrityCheckResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	var libID *core.ID
	if req.GetLibraryId() != "" {
		id, err := core.ParseID(req.GetLibraryId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		libID = &id
	}
	untracked, missing, mismatch, err := s.svc.RunIntegrityCheck(ctx, req.GetKind(), libID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.RunIntegrityCheckResponse_builder{
		UntrackedCount: new(int32(untracked)),
		MissingCount:   new(int32(missing)),
		MismatchCount:  new(int32(mismatch)),
	}.Build(), nil
}

// ListIntegrityReports returns stored photo storage integrity findings.
func (s *PhotosService) ListIntegrityReports(ctx context.Context, req *photosv1.ListIntegrityReportsRequest) (*photosv1.ListIntegrityReportsResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	reps, total, err := s.store.PhotoExtras().ListIntegrityReports(ctx, req.GetKind(), req.GetIncludeResolved(), int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, connectError(ctx, err)
	}
	_, uTotal, _ := s.store.PhotoExtras().ListIntegrityReports(ctx, "untracked", false, 1, 0)
	_, mTotal, _ := s.store.PhotoExtras().ListIntegrityReports(ctx, "missing", false, 1, 0)
	_, cTotal, _ := s.store.PhotoExtras().ListIntegrityReports(ctx, "checksum_mismatch", false, 1, 0)

	out := make([]*photosv1.PhotoIntegrityReport, len(reps))
	for i, r := range reps {
		b := photosv1.PhotoIntegrityReport_builder{
			Id:           new(r.ID.String()),
			Kind:         new(r.Kind),
			LibraryId:    new(r.LibraryID.String()),
			Path:         new(r.Path),
			ExpectedHash: new(r.ExpectedHash),
			ActualHash:   new(r.ActualHash),
			FileSize:     new(r.FileSize),
			Resolved:     new(r.Resolved),
			CreateTime:   timestamppb.New(r.CreatedAt),
		}
		if r.ItemID != nil {
			b.ItemId = new(r.ItemID.String())
		}
		out[i] = b.Build()
	}
	return photosv1.ListIntegrityReportsResponse_builder{
		Reports:        out,
		Total:          new(int32(total)),
		UntrackedTotal: new(int32(uTotal)),
		MissingTotal:   new(int32(mTotal)),
		MismatchTotal:  new(int32(cTotal)),
	}.Build(), nil
}

// ResolveIntegrityReport executes a remediation action on an integrity report.
func (s *PhotosService) ResolveIntegrityReport(ctx context.Context, req *photosv1.ResolveIntegrityReportRequest) (*photosv1.ResolveIntegrityReportResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetReportId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	rep, err := s.store.PhotoExtras().GetIntegrityReport(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	switch req.GetAction() {
	case "delete_file":
		// P1-05: Restrict physical file deletion strictly to untracked orphan files
		// verified to reside inside the library's configured root directory.
		if rep.Kind != "untracked" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "delete_file is only allowed for untracked files")
		}
		if rep.Path != "" && !strings.HasPrefix(rep.Path, core.RemoteScheme) {
			lib, lerr := s.store.Libraries().Get(ctx, rep.LibraryID)
			if lerr != nil {
				return nil, connectError(ctx, lerr)
			}
			target := filepath.Clean(filepath.FromSlash(rep.Path))
			resolvedParent, perr := filepath.EvalSymlinks(filepath.Dir(target))
			if perr != nil {
				return nil, connect.NewError(connect.CodeFailedPrecondition, "target parent path unresolvable")
			}
			resolvedTarget := filepath.Join(resolvedParent, filepath.Base(target))
			withinRoot := false
			for _, rp := range lib.Paths {
				if rootReal, rerr := filepath.EvalSymlinks(filepath.FromSlash(rp)); rerr == nil {
					if rel, relErr := filepath.Rel(rootReal, resolvedTarget); relErr == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						withinRoot = true
						break
					}
				}
			}
			if !withinRoot {
				return nil, connect.NewError(connect.CodePermissionDenied, "file path is outside library root")
			}
			_ = os.Remove(resolvedTarget)
		}
	case "trash_asset":
		if rep.ItemID != nil {
			now := time.Now().UTC()
			_ = s.store.PhotoAssets().SetTrashed(ctx, []core.ID{*rep.ItemID}, &now)
		}
	case "ignore":
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "unknown action: "+req.GetAction())
	}
	if err := s.store.PhotoExtras().MarkIntegrityResolved(ctx, id); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.ResolveIntegrityReportResponse{}, nil
}

// AdminUpdateUserPhotoQuota sets a user's storage quota and optional storage label.
func (s *PhotosService) AdminUpdateUserPhotoQuota(ctx context.Context, req *photosv1.AdminUpdateUserPhotoQuotaRequest) (*photosv1.AdminUpdateUserPhotoQuotaResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	uid, err := core.ParseID(req.GetUserId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, err := s.store.Users().Get(ctx, uid); err != nil {
		return nil, connectError(ctx, err)
	}
	us, err := s.store.PhotoExtras().GetUserSettings(ctx, uid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	us.QuotaBytes = max(int64(0), req.GetQuotaBytes())
	if req.HasStorageLabel() {
		us.StorageLabel = strings.TrimSpace(req.GetStorageLabel())
	}
	if err := s.store.PhotoExtras().PutUserSettings(ctx, &us); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.AdminUpdateUserPhotoQuotaResponse_builder{
		Settings: s.userSettingsToProto(ctx, &us, s.svc.HasLockedFolderPin(ctx, uid)),
	}.Build(), nil
}
