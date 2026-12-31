package rpc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/photos"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/geodata"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1/photosv1connect"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// PhotosService implements all seven mavio.photos.v1 Connect services over
// core.Store and photos.Service.
type PhotosService struct {
	store core.Store
	svc   *photos.Service
}

var (
	_ photosv1connect.TimelineServiceHandler      = (*PhotosService)(nil)
	_ photosv1connect.PhotoAssetServiceHandler    = (*PhotosService)(nil)
	_ photosv1connect.PhotoAlbumServiceHandler    = (*PhotosService)(nil)
	_ photosv1connect.PhotoPersonServiceHandler   = (*PhotosService)(nil)
	_ photosv1connect.PhotoShareServiceHandler    = (*PhotosService)(nil)
	_ photosv1connect.PhotoSyncServiceHandler     = (*PhotosService)(nil)
	_ photosv1connect.PhotoSearchServiceHandler   = (*PhotosService)(nil)
	_ photosv1connect.PhotoTagServiceHandler      = (*PhotosService)(nil)
	_ photosv1connect.PhotoWorkflowServiceHandler = (*PhotosService)(nil)
	_ photosv1connect.PhotoAdminServiceHandler    = (*PhotosService)(nil)
)

// NewPhotosService returns a PhotosService backed by store and svc.
func NewPhotosService(store core.Store, svc *photos.Service) *PhotosService {
	if svc == nil {
		svc = photos.New(photos.Options{Store: store})
	}
	return &PhotosService{store: store, svc: svc}
}

// ============================================================================
// TimelineService
// ============================================================================

// GetTimeBuckets returns monthly asset counts for the columnar timeline.
func (s *PhotosService) GetTimeBuckets(ctx context.Context, req *photosv1.GetTimeBucketsRequest) (*photosv1.GetTimeBucketsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	q, hasSharedExternal, err := s.buildTimeBucketQuery(ctx, p.User, req.GetLibraryIds(), req.GetAlbumId(), req.GetPersonId(),
		req.GetPartnerUserId(),
		req.GetMediaType(), req.GetVisibility(), req.GetFavoriteOnly(), req.GetTrashed(),
		req.GetWithPartners(), req.GetWithStacks(), req.GetOrderAsc(), req.GetLockedToken())
	if err != nil {
		return nil, err
	}
	buckets, err := s.store.PhotoAssets().GetTimeBuckets(ctx, q, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.TimeBucketSummary, 0, len(buckets))
	for _, b := range buckets {
		cnt := b.Count
		if hasSharedExternal {
			tb, terr := s.store.PhotoAssets().GetTimeBucket(ctx, b.Month, q, p.User.ID)
			if terr != nil {
				return nil, connectError(ctx, terr)
			}
			tb = s.filterTimeBucketReadable(ctx, p.User, tb)
			cnt = len(tb.ItemIDs)
			if cnt == 0 {
				continue
			}
		}
		out = append(out, photosv1.TimeBucketSummary_builder{
			Month: new(int32(b.Month)),
			Count: new(int32(cnt)),
		}.Build())
	}
	return photosv1.GetTimeBucketsResponse_builder{Buckets: out}.Build(), nil
}

// GetTimeBucket returns columnar Struct-of-Arrays asset data for one YYYYMM month.
func (s *PhotosService) GetTimeBucket(ctx context.Context, req *photosv1.GetTimeBucketRequest) (*photosv1.GetTimeBucketResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	q, hasSharedExternal, err := s.buildTimeBucketQuery(ctx, p.User, req.GetLibraryIds(), req.GetAlbumId(), req.GetPersonId(),
		req.GetPartnerUserId(),
		req.GetMediaType(), req.GetVisibility(), req.GetFavoriteOnly(), req.GetTrashed(),
		req.GetWithPartners(), req.GetWithStacks(), req.GetOrderAsc(), req.GetLockedToken())
	if err != nil {
		return nil, err
	}
	tb, err := s.store.PhotoAssets().GetTimeBucket(ctx, int(req.GetMonth()), q, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if hasSharedExternal {
		tb = s.filterTimeBucketReadable(ctx, p.User, tb)
	}
	n := len(tb.ItemIDs)
	itemIDs := make([]string, n)
	ownerIDs := make([]string, n)
	ratios := make([]float32, n)
	liveIDs := make([]string, n)
	stackIDs := make([]string, n)
	thumbURLs := make([]string, n)
	previewURLs := make([]string, n)
	for i := range n {
		idStr := tb.ItemIDs[i].String()
		itemIDs[i] = idStr
		ownerIDs[i] = tb.OwnerIDs[i].String()
		ratios[i] = tb.Ratios[i]
		if !tb.LivePhotoVideoIDs[i].IsZero() {
			liveIDs[i] = tb.LivePhotoVideoIDs[i].String()
		}
		if !tb.StackIDs[i].IsZero() {
			stackIDs[i] = tb.StackIDs[i].String()
		}
		thumbURLs[i] = photoTierURL(ctx, idStr, "thumb")
		previewURLs[i] = photoTierURL(ctx, idStr, "preview")
	}
	return photosv1.GetTimeBucketResponse_builder{
		Month:              new(int32(tb.Month)),
		ItemIds:            itemIDs,
		OwnerIds:           ownerIDs,
		Ratios:             ratios,
		Thumbhashes:        tb.Thumbhashes,
		LocalTakenUnix:     tb.LocalTakenUnix,
		LocalOffsetMinutes: tb.LocalOffsetMinutes,
		Flags:              tb.Flags,
		DurationMs:         tb.DurationMs,
		StackIds:           stackIDs,
		StackCounts:        tb.StackCounts,
		LivePhotoVideoIds:  liveIDs,
		Cities:             tb.Cities,
		Countries:          tb.Countries,
		ThumbUrls:          thumbURLs,
		PreviewUrls:        previewURLs,
	}.Build(), nil
}

// GetMapClusters returns viewport-clustered geotagged photo pins.
func (s *PhotosService) GetMapClusters(ctx context.Context, req *photosv1.GetMapClustersRequest) (*photosv1.GetMapClustersResponse, error) {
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
	var favPtr *bool
	if req.GetFavoriteOnly() {
		t := true
		favPtr = &t
	}
	var after, before *time.Time
	if req.HasTakenAfter() {
		t := req.GetTakenAfter().AsTime().UTC()
		after = &t
	}
	if req.HasTakenBefore() {
		t := req.GetTakenBefore().AsTime().UTC()
		before = &t
	}
	var extraItemIDs []core.ID
	if req.GetWithSharedAlbums() {
		if albums, aerr := s.store.PhotoAlbums().ListForUser(ctx, p.User.ID, s.homeMemberIDs(ctx)); aerr == nil {
			seen := make(map[core.ID]bool)
			for _, al := range albums {
				if al.OwnerID == p.User.ID && !al.AutoHome {
					continue
				}
				if ids, lerr := s.store.PhotoAlbums().ListAssetIDs(ctx, al.ID); lerr == nil {
					for _, id := range ids {
						if !seen[id] {
							seen[id] = true
							extraItemIDs = append(extraItemIDs, id)
						}
					}
				}
			}
		}
	}
	clusters, err := s.store.PhotoAssets().GetMapClusters(ctx, core.MapClusterQuery{
		OwnerIDs:        owners,
		LibraryIDs:      libIDs,
		ExtraItemIDs:    extraItemIDs,
		IncludeArchived: req.GetIncludeArchived(),
		West:            req.GetWest(),
		South:           req.GetSouth(),
		East:            req.GetEast(),
		North:           req.GetNorth(),
		Precision:       zoomToGeohashPrecision(int(req.GetZoom())),
		After:           after,
		Before:          before,
		Favorite:        favPtr,
	}, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.MapCluster, len(clusters))
	for i, c := range clusters {
		idStr := c.CoverItemID.String()
		out[i] = photosv1.MapCluster_builder{
			Geohash:       new(c.Geohash),
			Latitude:      new(c.Latitude),
			Longitude:     new(c.Longitude),
			Count:         new(int32(c.Count)),
			CoverItemId:   new(idStr),
			Thumbhash:     c.Thumbhash,
			CoverThumbUrl: new(photoTierURL(ctx, idStr, "thumb")),
			City:          new(c.City),
			Country:       new(c.Country),
		}.Build()
	}
	return photosv1.GetMapClustersResponse_builder{Clusters: out}.Build(), nil
}

// ListMemories lists active or all curated memories for the caller.
func (s *PhotosService) ListMemories(ctx context.Context, req *photosv1.ListMemoriesRequest) (*photosv1.ListMemoriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var activeAt *time.Time
	if !req.GetIncludeAll() {
		now := time.Now().UTC()
		activeAt = &now
	}
	mems, err := s.store.PhotoMemories().List(ctx, p.User.ID, activeAt)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoMemory, 0, len(mems))
	for i := range mems {
		pm := s.memoryToProto(ctx, &mems[i], p.User.ID)
		if len(pm.GetAssets()) == 0 {
			continue
		}
		out = append(out, pm)
	}
	return photosv1.ListMemoriesResponse_builder{Memories: out}.Build(), nil
}

// UpdateMemory updates seen/saved state on a caller-owned memory.
func (s *PhotosService) UpdateMemory(ctx context.Context, req *photosv1.UpdateMemoryRequest) (*photosv1.UpdateMemoryResponse, error) {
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
	if req.HasSeen() {
		m.Seen = req.GetSeen()
	}
	if req.HasSaved() {
		m.Saved = req.GetSaved()
	}
	if err := s.store.PhotoMemories().Update(ctx, &m); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateMemoryResponse_builder{
		Memory: s.memoryToProto(ctx, &m, p.User.ID),
	}.Build(), nil
}

// GenerateMemories runs On This Day and Smart Trip memory generation immediately.
func (s *PhotosService) GenerateMemories(ctx context.Context, _ *photosv1.GenerateMemoriesRequest) (*photosv1.GenerateMemoriesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	created, err := s.svc.GenerateMemories(ctx, p.User.ID, time.Now().UTC())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.GenerateMemoriesResponse_builder{Created: new(int32(created))}.Build(), nil
}

// ============================================================================
// PhotoAssetService
// ============================================================================

// GetAssetDetail returns full metadata, EXIF, edits, faces, OCR, albums and
// stack members for one asset.
func (s *PhotosService) GetAssetDetail(ctx context.Context, req *photosv1.GetAssetDetailRequest) (*photosv1.GetAssetDetailResponse, error) {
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
	if err := s.checkAssetReadable(ctx, p.User, &entry.Asset, req.GetLockedToken()); err != nil {
		return nil, err
	}
	pb := s.assetDetailToProto(ctx, &entry, p.User.ID, true)
	var stackMembers []*photosv1.PhotoAsset
	if entry.Asset.StackID != nil {
		if _, members, serr := s.store.PhotoAssets().GetStack(ctx, *entry.Asset.StackID); serr == nil {
			for i := range members {
				if members[i].Asset.TrashedAt != nil || members[i].Asset.Visibility == core.PhotoVisibilityHidden {
					continue
				}
				if s.svc.CanReadAsset(ctx, p.User, &members[i].Asset, req.GetLockedToken()) != nil {
					continue
				}
				stackMembers = append(stackMembers, s.assetSummaryToProto(ctx, &members[i], p.User.ID, true))
			}
		}
	}
	return photosv1.GetAssetDetailResponse_builder{
		Asset:        pb,
		StackMembers: stackMembers,
	}.Build(), nil
}

// UpdateAssets updates mutable metadata, favorites or visibility in bulk.
func (s *PhotosService) UpdateAssets(ctx context.Context, req *photosv1.UpdateAssetsRequest) (*photosv1.UpdateAssetsResponse, error) {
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
	// R2-P0-02: Enforce Locked Folder PIN token whenever ANY target asset (or its
	// linked Live Photo companion video) is currently in the Locked Vault, so
	// unauthenticated/expired sessions cannot unvault or mutate locked assets.
	existingBundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	needLockedAuth := false
	var companionIDs []core.ID
	companionSeen := make(map[core.ID]bool)
	for _, id := range ids {
		e, ok := existingBundle[id]
		if !ok {
			continue
		}
		if e.Asset.Visibility == core.PhotoVisibilityLocked {
			needLockedAuth = true
		}
		if e.Asset.LivePhotoVideoID != nil {
			cid := *e.Asset.LivePhotoVideoID
			if !companionSeen[cid] {
				companionSeen[cid] = true
				companionIDs = append(companionIDs, cid)
			}
		}
	}
	if !needLockedAuth && len(companionIDs) > 0 {
		if compBundle, cerr := s.store.PhotoAssets().GetMany(ctx, companionIDs); cerr == nil {
			for _, cid := range companionIDs {
				if ce, ok := compBundle[cid]; ok && ce.Asset.Visibility == core.PhotoVisibilityLocked {
					needLockedAuth = true
					break
				}
			}
		}
	}
	if needLockedAuth && !s.svc.VerifyLockedToken(p.User.ID, req.GetLockedToken()) {
		return nil, connect.NewError(connect.CodePermissionDenied, "valid locked_token required for locked folder operations")
	}
	var patch core.PhotoMetaPatch
	if req.HasTakenAt() {
		t := req.GetTakenAt().AsTime().UTC()
		patch.TakenAt = &t
		patch.LockFields = append(patch.LockFields, "taken_at")
	}
	if req.HasLocalOffsetMinutes() {
		v := int(req.GetLocalOffsetMinutes())
		patch.LocalOffsetMinutes = &v
		patch.LockFields = append(patch.LockFields, "taken_at")
	}
	if tz := strings.TrimSpace(req.GetTimeZone()); tz != "" {
		loc, terr := time.LoadLocation(tz)
		if terr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid IANA timezone: "+tz)
		}
		patch.TimeZone = &tz
		refTime := time.Now().UTC()
		if patch.TakenAt != nil {
			refTime = *patch.TakenAt
		}
		_, offSec := refTime.In(loc).Zone()
		offMin := offSec / 60
		patch.LocalOffsetMinutes = &offMin
		patch.LockFields = append(patch.LockFields, "taken_at")
	}
	if req.GetSetLivePhotoVideoId() {
		// G-02 & P0-02: Manual Live Photo link / unlink on a single caller-owned still photo,
		// enforcing Locked Folder PIN verification and preventing cross-domain Locked leakage.
		if len(ids) != 1 {
			return nil, connect.NewError(connect.CodeInvalidArgument, "live photo link/unlink applies to a single asset")
		}
		stillEntry, gerr := s.store.PhotoAssets().Get(ctx, ids[0])
		if gerr != nil {
			return nil, connectError(ctx, gerr)
		}
		if stillEntry.Asset.MediaType != core.PhotoMediaImage {
			return nil, connect.NewError(connect.CodeInvalidArgument, "target asset must be an image")
		}
		if stillEntry.Asset.TrashedAt != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, "cannot modify live photo link on a trashed asset")
		}
		stillLocked := stillEntry.Asset.Visibility == core.PhotoVisibilityLocked
		checkLockedAuth := func() error {
			if !s.svc.VerifyLockedToken(p.User.ID, req.GetLockedToken()) {
				return connect.NewError(connect.CodePermissionDenied, "valid locked_token required for locked folder live photo operations")
			}
			return nil
		}
		if stillLocked {
			if err := checkLockedAuth(); err != nil {
				return nil, err
			}
		}
		restoreVisibilityFor := func(stillVis core.PhotoVisibility) core.PhotoVisibility {
			switch stillVis {
			case core.PhotoVisibilityLocked:
				return core.PhotoVisibilityLocked
			case core.PhotoVisibilityArchive:
				return core.PhotoVisibilityArchive
			default:
				return core.PhotoVisibilityTimeline
			}
		}
		vidRaw := strings.TrimSpace(req.GetLivePhotoVideoId())
		if vidRaw == "" {
			// Unlink existing Live Photo companion and restore matching visibility domain.
			if stillEntry.Asset.LivePhotoVideoID != nil {
				oldVid := *stillEntry.Asset.LivePhotoVideoID
				if oldEntry, oerr := s.store.PhotoAssets().Get(ctx, oldVid); oerr == nil && oldEntry.Asset.Visibility == core.PhotoVisibilityLocked {
					if err := checkLockedAuth(); err != nil {
						return nil, err
					}
				}
				vis := restoreVisibilityFor(stillEntry.Asset.Visibility)
				_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{oldVid}, core.PhotoMetaPatch{Visibility: &vis})
			}
			patch.ClearLivePhoto = true
		} else {
			vidID, perr := core.ParseID(vidRaw)
			if perr != nil || vidID == ids[0] {
				return nil, connect.NewError(connect.CodeInvalidArgument, "invalid live_photo_video_id")
			}
			if oerr := s.checkAssetsOwned(ctx, p.User, []core.ID{vidID}); oerr != nil {
				return nil, oerr
			}
			vidEntry, vgerr := s.store.PhotoAssets().Get(ctx, vidID)
			if vgerr != nil {
				return nil, connectError(ctx, vgerr)
			}
			if vidEntry.Asset.MediaType != core.PhotoMediaVideo {
				return nil, connect.NewError(connect.CodeInvalidArgument, "live_photo_video_id must reference a video asset")
			}
			if vidEntry.Asset.TrashedAt != nil {
				return nil, connect.NewError(connect.CodeFailedPrecondition, "cannot link a trashed video asset")
			}
			vidLocked := vidEntry.Asset.Visibility == core.PhotoVisibilityLocked
			if vidLocked {
				if err := checkLockedAuth(); err != nil {
					return nil, err
				}
			}
			if stillLocked != vidLocked {
				return nil, connect.NewError(connect.CodePermissionDenied, "cannot link locked and non-locked assets across visibility domains")
			}
			if stillEntry.Asset.LivePhotoVideoID != nil && *stillEntry.Asset.LivePhotoVideoID != vidID {
				oldVid := *stillEntry.Asset.LivePhotoVideoID
				if oldEntry, oerr := s.store.PhotoAssets().Get(ctx, oldVid); oerr == nil && oldEntry.Asset.Visibility == core.PhotoVisibilityLocked {
					if err := checkLockedAuth(); err != nil {
						return nil, err
					}
				}
				vis := restoreVisibilityFor(stillEntry.Asset.Visibility)
				_ = s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{oldVid}, core.PhotoMetaPatch{Visibility: &vis})
			}
			companionVis := core.PhotoVisibilityHidden
			if stillLocked {
				// Never downgrade a Locked Folder companion video to plain hidden.
				companionVis = core.PhotoVisibilityLocked
			}
			if uerr := s.store.PhotoAssets().UpdateMeta(ctx, []core.ID{vidID}, core.PhotoMetaPatch{Visibility: &companionVis}); uerr != nil {
				return nil, connectError(ctx, uerr)
			}
			patch.LivePhotoVideoID = &vidID
		}
	}
	if req.HasDescription() {
		v := req.GetDescription()
		patch.Description = &v
		patch.LockFields = append(patch.LockFields, "description")
	}
	if req.HasRating() {
		v := int(req.GetRating())
		patch.Rating = &v
		patch.LockFields = append(patch.LockFields, "rating")
	}
	if req.GetSetCoords() {
		lat, lon := req.GetLatitude(), req.GetLongitude()
		if !geodata.ValidCoords(lat, lon) {
			return nil, connect.NewError(connect.CodeInvalidArgument, "invalid GPS coordinates")
		}
		patch.Latitude = &lat
		patch.Longitude = &lon
		gh := geodata.EncodeGeohash(lat, lon, 8)
		patch.Geohash = &gh
		if place, ok := s.svc.Geo().Lookup(lat, lon); ok {
			city, state, country := place.Localized("en")
			patch.City, patch.State, patch.Country = &city, &state, &country
		}
		patch.LockFields = append(patch.LockFields, "coords")
	}
	if req.HasVisibility() && req.GetVisibility() != photosv1.PhotoVisibility_PHOTO_VISIBILITY_UNSPECIFIED {
		vis := photoVisibilityFromProto(req.GetVisibility())
		patch.Visibility = &vis
	}
	if req.GetSetTags() {
		patch.Tags = req.GetTags()
		patch.SetTags = true
		patch.LockFields = append(patch.LockFields, "tags")
	}
	if err := s.store.PhotoAssets().UpdateMeta(ctx, ids, patch); err != nil {
		return nil, connectError(ctx, err)
	}
	if patch.Visibility != nil {
		// R2-P0-02: Cascade Live Photo companion video visibility when moving
		// between Locked Vault and Timeline/Archive, and strip newly-locked
		// assets (plus their companions) from all albums to prevent shared-album leaks.
		allCompanions := make([]core.ID, 0, len(companionIDs)+1)
		if !patch.ClearLivePhoto {
			allCompanions = append(allCompanions, companionIDs...)
		}
		if patch.LivePhotoVideoID != nil && !companionSeen[*patch.LivePhotoVideoID] {
			allCompanions = append(allCompanions, *patch.LivePhotoVideoID)
		}
		allAffected := make([]core.ID, 0, len(ids)+len(allCompanions))
		allAffected = append(allAffected, ids...)
		allAffected = append(allAffected, allCompanions...)
		switch *patch.Visibility {
		case core.PhotoVisibilityLocked:
			if len(allCompanions) > 0 {
				lockedVis := core.PhotoVisibilityLocked
				if uerr := s.store.PhotoAssets().UpdateMeta(ctx, allCompanions, core.PhotoMetaPatch{Visibility: &lockedVis}); uerr != nil {
					return nil, connectError(ctx, uerr)
				}
			}
			for _, aid := range allAffected {
				if albums, aerr := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, aid); aerr == nil {
					for _, al := range albums {
						_ = s.store.PhotoAlbums().RemoveAssets(ctx, al.ID, []core.ID{aid})
					}
				}
			}
		case core.PhotoVisibilityTimeline, core.PhotoVisibilityArchive:
			if len(allCompanions) > 0 {
				hiddenVis := core.PhotoVisibilityHidden
				if uerr := s.store.PhotoAssets().UpdateMeta(ctx, allCompanions, core.PhotoMetaPatch{Visibility: &hiddenVis}); uerr != nil {
					return nil, connectError(ctx, uerr)
				}
			}
		}
		s.svc.SyncAssetVectors(ctx, allAffected)
	}
	if patch.TakenAt != nil || patch.Description != nil || patch.Rating != nil || req.GetSetCoords() || req.GetSetTags() || patch.TimeZone != nil {
		s.svc.TriggerWorkflows(ctx, p.User.ID, "asset.metadata", ids)
	}
	if req.GetSetTags() {
		s.svc.TriggerWorkflows(ctx, p.User.ID, "asset.tagged", ids)
	}
	if req.GetSetFavorite() {
		fav := req.GetFavorite()
		for _, id := range ids {
			ud, uerr := s.store.UserData().Get(ctx, p.User.ID, id)
			if uerr != nil {
				ud = core.UserData{UserID: p.User.ID, ItemID: id}
			}
			ud.Favorite = fav
			if err := s.store.UserData().Put(ctx, &ud); err != nil {
				return nil, connectError(ctx, err)
			}
		}
		if fav {
			s.svc.TriggerWorkflows(ctx, p.User.ID, "asset_favorite", ids)
		}
	}
	return photosv1.UpdateAssetsResponse_builder{Updated: new(int32(len(ids)))}.Build(), nil
}

// SetAssetEdits validates and stores non-destructive edits and regenerates
// edited preview thumbnails.
func (s *PhotosService) SetAssetEdits(ctx context.Context, req *photosv1.SetAssetEditsRequest) (*photosv1.SetAssetEditsResponse, error) {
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
	entry, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	edits := make([]core.AssetEdit, len(req.GetEdits()))
	for i, e := range req.GetEdits() {
		edits[i] = core.AssetEdit{
			ItemID:   itemID,
			Sequence: i,
			Action:   photoEditActionFromProto(e.GetAction()),
			CropX:    int(e.GetCropX()),
			CropY:    int(e.GetCropY()),
			CropW:    int(e.GetCropW()),
			CropH:    int(e.GetCropH()),
			Angle:    int(e.GetAngle()),
			Axis:     photoMirrorAxisFromProto(e.GetAxis()),
		}
	}
	if len(edits) > 0 {
		baseW, baseH, derr := s.svc.OriginalImageDimensions(ctx, itemID)
		if derr != nil || baseW <= 0 || baseH <= 0 {
			if !entry.Asset.IsEdited && entry.Asset.Width > 0 && entry.Asset.Height > 0 {
				baseW, baseH = entry.Asset.Width, entry.Asset.Height
			}
		}
		if baseW > 0 && baseH > 0 {
			if err := core.ValidateAssetEdits(edits, baseW, baseH); err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
			}
		}
	}
	if err := s.store.PhotoAssets().SetEdits(ctx, itemID, edits); err != nil {
		return nil, connectError(ctx, err)
	}
	if err := s.svc.RenderEditedTiers(ctx, itemID, edits); err != nil {
		// Non-fatal if original file is temporarily unavailable in tests; cache rebuilds on read.
		_ = err
	}
	updated, err := s.store.PhotoAssets().Get(ctx, itemID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.SetAssetEditsResponse_builder{
		Asset: s.assetDetailToProto(ctx, &updated, p.User.ID, true),
	}.Build(), nil
}

// TrashAssets moves assets (and their linked Live Photo companion videos) to
// the 30-day soft-delete trash.
func (s *PhotosService) TrashAssets(ctx context.Context, req *photosv1.TrashAssetsRequest) (*photosv1.TrashAssetsResponse, error) {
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
	allIDs := s.expandWithLivePhotoCompanions(ctx, ids)
	now := time.Now().UTC()
	if err := s.store.PhotoAssets().SetTrashed(ctx, allIDs, &now); err != nil {
		return nil, connectError(ctx, err)
	}
	if vc := s.svc.Vision(); vc != nil && len(allIDs) > 0 {
		rm := make([]string, len(allIDs))
		for i, id := range allIDs {
			rm[i] = id.String()
		}
		_, _ = vc.UpsertVectors(ctx, pluginv1.UpsertVectorsRequest_builder{RemoveItemIds: rm}.Build())
	}
	return photosv1.TrashAssetsResponse_builder{Trashed: new(int32(len(ids)))}.Build(), nil
}

// RestoreAssets restores soft-deleted assets (and linked Live Photo companion videos) back to the timeline.
func (s *PhotosService) RestoreAssets(ctx context.Context, req *photosv1.RestoreAssetsRequest) (*photosv1.RestoreAssetsResponse, error) {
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
	allIDs := s.expandWithLivePhotoCompanions(ctx, ids)
	if err := s.store.PhotoAssets().SetTrashed(ctx, allIDs, nil); err != nil {
		return nil, connectError(ctx, err)
	}
	s.svc.SyncAssetVectors(ctx, allIDs)
	return photosv1.RestoreAssetsResponse_builder{Restored: new(int32(len(ids)))}.Build(), nil
}

// DeleteAssetsPermanently permanently removes assets from the database and
// deletes underlying managed upload files from disk.
func (s *PhotosService) DeleteAssetsPermanently(ctx context.Context, req *photosv1.DeleteAssetsPermanentlyRequest) (*photosv1.DeleteAssetsPermanentlyResponse, error) {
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
	if err := s.svc.DeleteAssetsPermanently(ctx, ids); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.DeleteAssetsPermanentlyResponse_builder{Deleted: new(int32(len(ids)))}.Build(), nil
}

// EmptyTrash permanently deletes all currently trashed assets owned by the caller.
func (s *PhotosService) EmptyTrash(ctx context.Context, _ *photosv1.EmptyTrashRequest) (*photosv1.EmptyTrashResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	buckets, err := s.store.PhotoAssets().GetTimeBuckets(ctx, core.TimeBucketQuery{
		OwnerIDs: []core.ID{p.User.ID},
		Trashed:  true,
	}, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var ids []core.ID
	for _, b := range buckets {
		tb, err := s.store.PhotoAssets().GetTimeBucket(ctx, b.Month, core.TimeBucketQuery{
			OwnerIDs: []core.ID{p.User.ID},
			Trashed:  true,
		}, p.User.ID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		ids = append(ids, tb.ItemIDs...)
	}
	if len(ids) > 0 {
		if err := s.svc.DeleteAssetsPermanently(ctx, ids); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	return photosv1.EmptyTrashResponse_builder{Deleted: new(int32(len(ids)))}.Build(), nil
}

// UnlockLockedFolder verifies the caller's PIN and mints a 15-minute vault token.
func (s *PhotosService) UnlockLockedFolder(ctx context.Context, req *photosv1.UnlockLockedFolderRequest) (*photosv1.UnlockLockedFolderResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	tok, exp, err := s.svc.UnlockLockedFolder(ctx, p.User.ID, req.GetPin())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UnlockLockedFolderResponse_builder{
		LockedToken: new(tok),
		ExpiresAt:   timestamppb.New(exp),
	}.Build(), nil
}

// CheckAssetsBulk deduplicates candidate mobile uploads by SHA-256 hash.
func (s *PhotosService) CheckAssetsBulk(ctx context.Context, req *photosv1.CheckAssetsBulkRequest) (*photosv1.CheckAssetsBulkResponse, error) {
	p, err := principal(ctx)
	if err != nil {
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
	var hashes [][]byte
	for _, e := range req.GetEntries() {
		if b, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(e.GetSha256Hex()))); err == nil && len(b) > 0 {
			hashes = append(hashes, b)
		}
	}
	existing, err := s.store.PhotoAssets().CheckHashes(ctx, p.User.ID, libID, hashes)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	results := make([]*photosv1.CheckAssetResult, len(req.GetEntries()))
	for i, e := range req.GetEntries() {
		hexStr := strings.ToLower(strings.TrimSpace(e.GetSha256Hex()))
		status := "new"
		var itemID, uploadID string
		var uploadOffset int64
		if id, ok := existing[hexStr]; ok {
			status = "duplicate"
			itemID = id.String()
		} else if uid, off, ok := s.svc.FindPartialUpload(p.User.ID, hexStr, e.GetDeviceAssetId()); ok {
			status = "partial"
			uploadID = uid
			uploadOffset = off
		}
		results[i] = photosv1.CheckAssetResult_builder{
			DeviceAssetId: new(e.GetDeviceAssetId()),
			Status:        new(status),
			ItemId:        new(itemID),
			UploadId:      new(uploadID),
			UploadOffset:  new(uploadOffset),
		}.Build()
	}
	return photosv1.CheckAssetsBulkResponse_builder{Results: results}.Build(), nil
}

// VerifyBackedUpAssets confirms assets exist in the DB (non-trashed), match
// SHA-256 and exist on disk before mobile clients Free Up Space.
func (s *PhotosService) VerifyBackedUpAssets(ctx context.Context, req *photosv1.VerifyBackedUpAssetsRequest) (*photosv1.VerifyBackedUpAssetsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var ids []core.ID
	for _, e := range req.GetEntries() {
		if id, err := core.ParseID(e.GetItemId()); err == nil {
			ids = append(ids, id)
		}
	}
	assets, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	seen := make(map[core.ID]bool, len(ids))
	var verified []string
	for _, e := range req.GetEntries() {
		id, err := core.ParseID(e.GetItemId())
		if err != nil || seen[id] {
			continue
		}
		entry, ok := assets[id]
		if !ok || entry.Asset.OwnerID != p.User.ID || entry.Asset.TrashedAt != nil {
			continue
		}
		if want := strings.ToLower(strings.TrimSpace(e.GetSha256Hex())); want != "" && hex.EncodeToString(entry.Asset.ContentHash) != want {
			continue
		}
		item, ierr := s.store.Items().Get(ctx, id)
		if ierr != nil || item.Path == "" {
			continue
		}
		if sz, serr := s.svc.StatStorageFile(ctx, item.Path); serr != nil || sz <= 0 {
			continue
		}
		seen[id] = true
		verified = append(verified, id.String())
	}
	return photosv1.VerifyBackedUpAssetsResponse_builder{VerifiedItemIds: verified}.Build(), nil
}

// GetStack returns a stack and its visible non-locked, non-trashed member assets.
func (s *PhotosService) GetStack(ctx context.Context, req *photosv1.GetStackRequest) (*photosv1.GetStackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stackID, err := core.ParseID(req.GetStackId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	st, members, err := s.store.PhotoAssets().GetStack(ctx, stackID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if st.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "stack belongs to another user")
	}
	out := make([]*photosv1.PhotoAsset, 0, len(members))
	for i := range members {
		if members[i].Asset.TrashedAt != nil ||
			members[i].Asset.Visibility == core.PhotoVisibilityLocked ||
			members[i].Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		out = append(out, s.assetSummaryToProto(ctx, &members[i], p.User.ID, true))
	}
	return photosv1.GetStackResponse_builder{
		StackId:       new(st.ID.String()),
		PrimaryItemId: new(st.PrimaryItemID.String()),
		Assets:        out,
	}.Build(), nil
}

// CreateStack groups two or more assets into a manual stack.
func (s *PhotosService) CreateStack(ctx context.Context, req *photosv1.CreateStackRequest) (*photosv1.CreateStackResponse, error) {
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
	st := core.PhotoStack{
		OwnerID:       p.User.ID,
		PrimaryItemID: ids[0],
		Kind:          core.PhotoStackManual,
	}
	if err := s.store.PhotoAssets().CreateStack(ctx, &st, ids); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.CreateStackResponse_builder{
		StackId:       new(st.ID.String()),
		PrimaryItemId: new(st.PrimaryItemID.String()),
	}.Build(), nil
}

// UpdateStack changes the primary cover asset of a stack.
func (s *PhotosService) UpdateStack(ctx context.Context, req *photosv1.UpdateStackRequest) (*photosv1.UpdateStackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stackID, err := core.ParseID(req.GetStackId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	primaryID, err := core.ParseID(req.GetPrimaryItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	st, members, err := s.store.PhotoAssets().GetStack(ctx, stackID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if st.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "stack belongs to another user")
	}
	isMember := false
	for _, m := range members {
		if m.Asset.ItemID == primaryID {
			isMember = true
			break
		}
	}
	if !isMember {
		return nil, connect.NewError(connect.CodeInvalidArgument, "primary_item_id must belong to this stack")
	}
	if err := s.store.PhotoAssets().UpdateStackPrimary(ctx, stackID, primaryID); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.UpdateStackResponse_builder{
		StackId:       new(stackID.String()),
		PrimaryItemId: new(primaryID.String()),
	}.Build(), nil
}

// Unstack dissolves a stack without deleting its member assets.
func (s *PhotosService) Unstack(ctx context.Context, req *photosv1.UnstackRequest) (*photosv1.UnstackResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stackID, err := core.ParseID(req.GetStackId())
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
	if err := s.store.PhotoAssets().DeleteStack(ctx, stackID); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.UnstackResponse{}, nil
}

// ListDuplicates lists perceptual duplicate groups for the caller, optionally
// triggering a fresh pHash scan first.
func (s *PhotosService) ListDuplicates(ctx context.Context, req *photosv1.ListDuplicatesRequest) (*photosv1.ListDuplicatesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetRescan() {
		if _, err := s.svc.ScanDuplicates(ctx, p.User.ID); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	groups, err := s.store.PhotoAssets().ListDuplicates(ctx, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.DuplicateGroup, len(groups))
	for i, g := range groups {
		assets := make([]*photosv1.PhotoAsset, len(g.Assets))
		for j := range g.Assets {
			assets[j] = s.assetSummaryToProto(ctx, &g.Assets[j], p.User.ID, true)
		}
		var suggested string
		if keep := core.SuggestDuplicateKeeper(g.Assets); !keep.IsZero() {
			suggested = keep.String()
		}
		out[i] = photosv1.DuplicateGroup_builder{
			GroupId:             new(g.GroupID.String()),
			Assets:              assets,
			SuggestedKeepItemId: new(suggested),
		}.Build()
	}
	return photosv1.ListDuplicatesResponse_builder{Groups: out}.Build(), nil
}

// ResolveDuplicates resolves one or more duplicate groups with metadata merge.
func (s *PhotosService) ResolveDuplicates(ctx context.Context, req *photosv1.ResolveDuplicatesRequest) (*photosv1.ResolveDuplicatesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	resolved := 0
	for _, r := range req.GetResolutions() {
		keepIDs, err := parsePhotoIDs(r.GetKeepItemIds())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		trashIDs, err := parsePhotoIDs(r.GetTrashItemIds())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		all := append(slices.Clone(keepIDs), trashIDs...)
		if err := s.checkAssetsOwned(ctx, p.User, all); err != nil {
			return nil, err
		}
		if err := s.svc.ResolveDuplicateGroup(ctx, p.User.ID, keepIDs, trashIDs); err != nil {
			return nil, connectError(ctx, err)
		}
		resolved++
	}
	return photosv1.ResolveDuplicatesResponse_builder{Resolved: new(int32(resolved))}.Build(), nil
}

// GetStorageStats computes exact photo/video counts, byte usage (across all
// visibilities including archive, locked vault, trash and Live Photo companion
// videos via SQL GROUP BY), plus trash and locked counts.
func (s *PhotosService) GetStorageStats(ctx context.Context, _ *photosv1.GetStorageStatsRequest) (*photosv1.GetStorageStatsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := s.store.PhotoAssets().StorageStats(ctx, []core.ID{p.User.ID})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var trashedCount, lockedCount int64
	if tb, err := s.store.PhotoAssets().GetTimeBuckets(ctx, core.TimeBucketQuery{OwnerIDs: []core.ID{p.User.ID}, Trashed: true}, p.User.ID); err == nil {
		for _, b := range tb {
			trashedCount += int64(b.Count)
		}
	}
	if lb, err := s.store.PhotoAssets().GetTimeBuckets(ctx, core.TimeBucketQuery{OwnerIDs: []core.ID{p.User.ID}, Visibility: core.PhotoVisibilityLocked}, p.User.ID); err == nil {
		for _, b := range lb {
			lockedCount += int64(b.Count)
		}
	}
	return photosv1.GetStorageStatsResponse_builder{
		TotalPhotos:  new(stats.PhotoCount),
		TotalVideos:  new(stats.VideoCount),
		PhotoBytes:   new(stats.PhotoBytes),
		VideoBytes:   new(stats.VideoBytes),
		TrashedCount: new(trashedCount),
		LockedCount:  new(lockedCount),
	}.Build(), nil
}

// ============================================================================
// PhotoSearchService
// ============================================================================

// SearchPhotos executes unified semantic + OCR + EXIF + people + place search.
func (s *PhotosService) SearchPhotos(ctx context.Context, req *photosv1.SearchPhotosRequest) (*photosv1.SearchPhotosResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var owners []core.ID
	if req.GetPartnerUserId() != "" {
		owners, err = s.partnerOwnerScope(ctx, p.User.ID, req.GetPartnerUserId())
		if err != nil {
			return nil, err
		}
	} else {
		owners, err = s.ownerScope(ctx, p.User.ID, req.GetWithPartners())
		if err != nil {
			return nil, connectError(ctx, err)
		}
	}
	libIDs, err := s.accessiblePhotoLibraries(ctx, p.User, req.GetLibraryIds())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	personIDs, err := parsePhotoIDs(req.GetPersonIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	// R2-P1-01: Authorize every person_id filter (own or explicitly shared via SharePerson)
	// so unshared partner people cannot be probed and shared people surface all readable assets.
	hasSharedExternal, sharedOwners, err := s.authorizePersonFilter(ctx, p.User, personIDs)
	if err != nil {
		return nil, err
	}
	var albumID *core.ID
	var albumVectorOwners []core.ID
	var albumItemSet map[core.ID]bool
	if req.GetAlbumId() != "" {
		id, err := core.ParseID(req.GetAlbumId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		al, _, aerr := s.requireAlbumRole(ctx, p.User, id, core.PhotoAlbumRoleViewer)
		if aerr != nil {
			return nil, aerr
		}
		albumID = &id
		// R2-P2-03: Derive deduplicated album asset owners & item set so vector search
		// stays strictly tenant-scoped inside this album rather than searching globally.
		if aItemIDs, lerr := s.store.PhotoAlbums().ListAssetIDs(ctx, id); lerr == nil && len(aItemIDs) > 0 {
			albumItemSet = make(map[core.ID]bool, len(aItemIDs))
			for _, aid := range aItemIDs {
				albumItemSet[aid] = true
			}
			if ab, berr := s.store.PhotoAssets().GetMany(ctx, aItemIDs); berr == nil {
				for _, e := range ab {
					if e.Asset.TrashedAt == nil &&
						e.Asset.Visibility != core.PhotoVisibilityLocked &&
						e.Asset.Visibility != core.PhotoVisibilityHidden &&
						!slices.Contains(albumVectorOwners, e.Asset.OwnerID) {
						albumVectorOwners = append(albumVectorOwners, e.Asset.OwnerID)
					}
				}
			}
		}
		owners = nil
		libIDs = nil
		_ = al
	} else if hasSharedExternal {
		for _, so := range sharedOwners {
			if !slices.Contains(owners, so) {
				owners = append(owners, so)
			}
		}
		libIDs = nil
	}
	var tagID *core.ID
	if req.GetTagId() != "" {
		id, err := core.ParseID(req.GetTagId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		tagID = &id
	}
	var takenAfter, takenBefore *time.Time
	if req.HasTakenAfter() {
		t := req.GetTakenAfter().AsTime().UTC()
		takenAfter = &t
	}
	if req.HasTakenBefore() {
		t := req.GetTakenBefore().AsTime().UTC()
		takenBefore = &t
	}

	limit := int(req.GetLimit())
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	boolPtr := func(v bool) *bool {
		if !v {
			return nil
		}
		t := true
		return &t
	}
	var minRating *int
	if req.GetMinRating() > 0 {
		r := int(req.GetMinRating())
		minRating = &r
	}
	var extraItemIDs []core.ID
	if req.GetWithSharedAlbums() && albumID == nil {
		if albums, aerr := s.store.PhotoAlbums().ListForUser(ctx, p.User.ID, s.homeMemberIDs(ctx)); aerr == nil {
			seen := make(map[core.ID]bool)
			for _, al := range albums {
				if al.OwnerID == p.User.ID && !al.AutoHome {
					continue
				}
				if ids, lerr := s.store.PhotoAlbums().ListAssetIDs(ctx, al.ID); lerr == nil {
					for _, id := range ids {
						if !seen[id] {
							seen[id] = true
							extraItemIDs = append(extraItemIDs, id)
						}
					}
				}
			}
		}
	}
	q := core.PhotoSearchQuery{
		OwnerIDs:        owners,
		LibraryIDs:      libIDs,
		IncludeArchived: req.GetIncludeArchived(),
		ExtraItemIDs:    extraItemIDs,
		Query:           strings.TrimSpace(req.GetQuery()),
		MediaType:       photoMediaTypeFromProto(req.GetMediaType()),
		PersonIDs:       personIDs,
		AlbumID:         albumID,
		TagID:           tagID,
		Make:            req.GetMake(),
		Model:           req.GetModel(),
		LensModel:       req.GetLensModel(),
		Country:         req.GetCountry(),
		State:           req.GetState(),
		City:            req.GetCity(),
		GeohashPrefix:   strings.TrimSpace(req.GetGeohashPrefix()),
		Tag:             req.GetTag(),
		TakenAfter:      takenAfter,
		TakenBefore:     takenBefore,
		Favorite:        boolPtr(req.GetFavoriteOnly()),
		HasLocation:     boolPtr(req.GetHasLocationOnly()),
		WithoutLocation: req.GetWithoutLocation(),
		NotInAlbum:      req.GetNotInAlbum(),
		IsLivePhoto:     boolPtr(req.GetLivePhotoOnly()),
		IsMotionPhoto:   boolPtr(req.GetMotionPhotoOnly()),
		IsHDR:           boolPtr(req.GetHdrOnly()),
		Is360:           boolPtr(req.GetPanoramaOnly()),
		IsOffline:       boolPtr(req.GetOfflineOnly()),
		MinRating:       minRating,
		MinFileSize:     req.GetMinFileSize(),
		OrderBy:         req.GetOrderBy(),
		OrderAsc:        req.GetOrderAsc(),
		Limit:           limit,
		Offset:          max(0, int(req.GetOffset())),
		HasBBox:         req.GetHasBbox(),
		West:            req.GetWest(),
		South:           req.GetSouth(),
		East:            req.GetEast(),
		North:           req.GetNorth(),
	}

	// Optional semantic vector search via plugins/photo-analysis (owner-scoped).
	// Pass semanticHits into q.CandidateIDs so structured filters (city, person,
	// camera, date range, tag, album, favorite) intersect cleanly with vector hits!
	usedSemantic := false
	if q.Query != "" {
		vecOwners := owners
		if albumID != nil {
			vecOwners = albumVectorOwners
		}
		if vc := s.svc.Vision(); vc != nil && len(vecOwners) > 0 {
			if enc, eerr := vc.EncodeText(ctx, pluginv1.EncodeTextRequest_builder{
				Query: new(q.Query),
			}.Build()); eerr == nil && len(enc.GetEmbedding()) > 0 {
				ownerStrs := make([]string, len(vecOwners))
				for i, o := range vecOwners {
					ownerStrs[i] = o.String()
				}
				minScore := float32(0.18)
				if sysCfg, cerr := s.store.PhotoExtras().GetSystemConfig(ctx); cerr == nil && sysCfg.MLClipMinScore > 0 && sysCfg.MLClipMinScore < 1 {
					minScore = sysCfg.MLClipMinScore
				}
				if sim, serr := vc.SearchSimilarVectors(ctx, pluginv1.SearchSimilarVectorsRequest_builder{
					QueryEmbedding: enc.GetEmbedding(),
					Limit:          new(int32(max(limit*3, 120))),
					MinScore:       new(minScore),
					OwnerIds:       ownerStrs,
				}.Build()); serr == nil && len(sim.GetMatches()) > 0 {
					usedSemantic = true
					for _, h := range sim.GetMatches() {
						if id, perr := core.ParseID(h.GetItemId()); perr == nil {
							if albumItemSet != nil && !albumItemSet[id] {
								continue
							}
							q.CandidateIDs = append(q.CandidateIDs, id)
						}
					}
				}
			}
		}
	}

	// R2-P1-01: When filtering by an externally shared person outside an album,
	// fetch a full candidate window and enforce CanReadAsset per item before paginating
	// so shared-album / partner / shared-library photos appear without leaking private assets.
	if hasSharedExternal && albumID == nil {
		reqOff := q.Offset
		reqLim := q.Limit
		q.Offset = 0
		q.Limit = 2000
		page, err := s.store.PhotoAssets().Search(ctx, q, p.User.ID)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		readable := make([]core.PhotoAssetWithExif, 0, len(page.Items))
		for i := range page.Items {
			if page.Items[i].Asset.TrashedAt != nil ||
				page.Items[i].Asset.Visibility == core.PhotoVisibilityLocked ||
				page.Items[i].Asset.Visibility == core.PhotoVisibilityHidden {
				continue
			}
			if s.svc.CanReadAsset(ctx, p.User, &page.Items[i].Asset, "") != nil {
				continue
			}
			readable = append(readable, page.Items[i])
		}
		total := len(readable)
		if reqOff > total {
			reqOff = total
		}
		end := min(reqOff+reqLim, total)
		slice := readable[reqOff:end]
		out := make([]*photosv1.PhotoAsset, len(slice))
		for i := range slice {
			out[i] = s.assetSummaryToProto(ctx, &slice[i], p.User.ID, true)
		}
		return photosv1.SearchPhotosResponse_builder{
			Assets:       out,
			Total:        new(int32(total)),
			UsedSemantic: new(usedSemantic),
		}.Build(), nil
	}

	page, err := s.store.PhotoAssets().Search(ctx, q, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}

	out := make([]*photosv1.PhotoAsset, len(page.Items))
	for i := range page.Items {
		out[i] = s.assetSummaryToProto(ctx, &page.Items[i], p.User.ID, true)
	}
	return photosv1.SearchPhotosResponse_builder{
		Assets:       out,
		Total:        new(int32(page.Total)),
		UsedSemantic: new(usedSemantic),
	}.Build(), nil
}

// SearchSimilar finds visually similar photos using plugins/photo-analysis's
// owner-scoped int8 vector index, seeded by an accessible non-private asset.
func (s *PhotosService) SearchSimilar(ctx context.Context, req *photosv1.SearchSimilarRequest) (*photosv1.SearchSimilarResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	seedID, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	seed, err := s.store.PhotoAssets().Get(ctx, seedID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if seed.Asset.TrashedAt != nil || seed.Asset.Visibility == core.PhotoVisibilityLocked || seed.Asset.Visibility == core.PhotoVisibilityHidden {
		return nil, connect.NewError(connect.CodePermissionDenied, "seed asset is not eligible for similarity search")
	}
	if err := s.checkAssetReadable(ctx, p.User, &seed.Asset, ""); err != nil {
		return nil, err
	}
	vc := s.svc.Vision()
	if vc == nil {
		return &photosv1.SearchSimilarResponse{}, nil
	}
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 24
	}
	owners, err := s.ownerScope(ctx, p.User.ID, req.GetWithPartners())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	ownerStrs := make([]string, len(owners))
	for i, oid := range owners {
		ownerStrs[i] = oid.String()
	}
	vResp, err := vc.SearchSimilarVectors(ctx, pluginv1.SearchSimilarVectorsRequest_builder{
		SeedItemId: new(seedID.String()),
		Limit:      new(int32(limit * 2)),
		MinScore:   new(float32(0.2)),
		OwnerIds:   ownerStrs,
	}.Build())
	if err != nil || len(vResp.GetMatches()) == 0 {
		return &photosv1.SearchSimilarResponse{}, nil
	}
	hitIDs := make([]core.ID, 0, len(vResp.GetMatches()))
	hitScore := make(map[core.ID]float32, len(vResp.GetMatches()))
	for _, h := range vResp.GetMatches() {
		if hid, perr := core.ParseID(h.GetItemId()); perr == nil && hid != seedID {
			hitIDs = append(hitIDs, hid)
			hitScore[hid] = h.GetScore()
		}
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, hitIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	assets := make([]*photosv1.PhotoAsset, 0, min(limit, len(hitIDs)))
	scores := make([]float32, 0, min(limit, len(hitIDs)))
	for _, hid := range hitIDs {
		e, ok := bundle[hid]
		if !ok || e.Asset.TrashedAt != nil ||
			e.Asset.Visibility == core.PhotoVisibilityLocked ||
			e.Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		if s.svc.CanReadAsset(ctx, p.User, &e.Asset, "") != nil {
			continue
		}
		assets = append(assets, s.assetSummaryToProto(ctx, &e, p.User.ID, true))
		scores = append(scores, hitScore[hid])
		if len(assets) >= limit {
			break
		}
	}
	return photosv1.SearchSimilarResponse_builder{
		Assets: assets,
		Scores: scores,
	}.Build(), nil
}

// GetSearchFilters returns distinct camera makes, models, lenses, locations and years.
func (s *PhotosService) GetSearchFilters(ctx context.Context, req *photosv1.GetSearchFiltersRequest) (*photosv1.GetSearchFiltersResponse, error) {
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
	f, err := s.store.PhotoAssets().GetSearchFilters(ctx, owners, libIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	years := make([]int32, len(f.Years))
	for i, y := range f.Years {
		years[i] = int32(y)
	}
	return photosv1.GetSearchFiltersResponse_builder{
		Makes:     f.Makes,
		Models:    f.Models,
		Lenses:    f.Lenses,
		Countries: f.Countries,
		Cities:    f.Cities,
		Years:     years,
	}.Build(), nil
}

// ListPhotoFolders lists physical folder hierarchies separated by LibraryKind.Photos
// and LibraryKind.HomeVideos, along with direct photo/video assets at the current level.
func (s *PhotosService) ListPhotoFolders(ctx context.Context, req *photosv1.ListPhotoFoldersRequest) (*photosv1.ListPhotoFoldersResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	access := p.User.EffectiveAccess()
	var photoLibs []core.Library
	for _, l := range libs {
		if (l.Kind == core.LibraryPhotos || l.Kind == core.LibraryHomeVideos) && access.CanSeeLibrary(&l) {
			photoLibs = append(photoLibs, l)
		}
	}

	// Top level: return each accessible Photos / HomeVideos library as a root folder.
	if req.GetLibraryId() == "" && req.GetParentId() == "" {
		owners, _ := s.ownerScope(ctx, p.User.ID, false)
		folders := make([]*photosv1.PhotoFolder, 0, len(photoLibs))
		for _, l := range photoLibs {
			sq := core.PhotoSearchQuery{
				LibraryIDs: []core.ID{l.ID},
				OwnerIDs:   owners,
				Limit:      1,
			}
			page, _ := s.store.PhotoAssets().Search(ctx, sq, p.User.ID)
			var coverURL string
			var coverTH []byte
			if len(page.Items) > 0 && page.Items[0].Asset.Visibility == core.PhotoVisibilityTimeline &&
				page.Items[0].Asset.TrashedAt == nil &&
				s.svc.CanReadAsset(ctx, p.User, &page.Items[0].Asset, "") == nil {
				coverURL = photoTierURL(ctx, page.Items[0].Asset.ItemID.String(), "thumb")
				coverTH = page.Items[0].Asset.Thumbhash
			}
			rootPath := ""
			if len(l.Paths) > 0 {
				rootPath = l.Paths[0]
			}
			folders = append(folders, photosv1.PhotoFolder_builder{
				LibraryId:      new(l.ID.String()),
				LibraryName:    new(l.Name),
				LibraryKind:    new(string(l.Kind)),
				Name:           new(l.Name),
				Path:           new(rootPath),
				ItemCount:      new(int32(page.Total)),
				CoverThumbUrl:  new(coverURL),
				CoverThumbhash: coverTH,
			}.Build())
		}
		return photosv1.ListPhotoFoldersResponse_builder{Folders: folders}.Build(), nil
	}

	libID, err := core.ParseID(req.GetLibraryId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "library_id is required")
	}
	var targetLib *core.Library
	for i := range photoLibs {
		if photoLibs[i].ID == libID {
			targetLib = &photoLibs[i]
			break
		}
	}
	if targetLib == nil {
		return nil, connect.NewError(connect.CodeNotFound, "photo library not found")
	}

	var parentID core.ID
	if req.GetParentId() != "" {
		pid, err := core.ParseID(req.GetParentId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		parentID = pid
	}

	itemQuery := core.ItemQuery{
		UserID:     p.User.ID,
		LibraryIDs: []core.ID{libID},
		ParentID:   parentID,
		TopLevel:   parentID.IsZero(),
		Limit:      1000,
	}
	children, err := s.store.Items().Query(ctx, itemQuery)
	if err != nil {
		return nil, connectError(ctx, err)
	}

	var folders []*photosv1.PhotoFolder
	var assetItemIDs []core.ID
	for _, it := range children.Items {
		switch it.Kind {
		case core.KindFolder, core.KindPhotoAlbum:
			sub, _ := s.store.Items().Query(ctx, core.ItemQuery{
				UserID:     p.User.ID,
				LibraryIDs: []core.ID{libID},
				ParentID:   it.ID,
				Limit:      1,
			})
			folders = append(folders, photosv1.PhotoFolder_builder{
				ItemId:      new(it.ID.String()),
				LibraryId:   new(libID.String()),
				LibraryName: new(targetLib.Name),
				LibraryKind: new(string(targetLib.Kind)),
				Name:        new(it.Name),
				Path:        new(it.Path),
				ItemCount:   new(int32(sub.Total)),
			}.Build())
		case core.KindPhoto, core.KindVideo:
			assetItemIDs = append(assetItemIDs, it.ID)
		}
	}
	var assets []*photosv1.PhotoAsset
	if len(assetItemIDs) > 0 {
		bundle, err := s.store.PhotoAssets().GetMany(ctx, assetItemIDs)
		if err == nil {
			for _, id := range assetItemIDs {
				if e, ok := bundle[id]; ok &&
					e.Asset.TrashedAt == nil &&
					e.Asset.Visibility != core.PhotoVisibilityHidden &&
					e.Asset.Visibility != core.PhotoVisibilityLocked &&
					s.svc.CanReadAsset(ctx, p.User, &e.Asset, "") == nil {
					assets = append(assets, s.assetSummaryToProto(ctx, &e, p.User.ID, true))
				}
			}
		}
	}
	return photosv1.ListPhotoFoldersResponse_builder{
		Folders: folders,
		Assets:  assets,
	}.Build(), nil
}

// ============================================================================
// Shared helpers for PhotosService
// ============================================================================

func (s *PhotosService) buildTimeBucketQuery(
	ctx context.Context,
	user core.User,
	reqLibIDs []string,
	albumIDStr, personIDStr, partnerUserIDStr string,
	mediaType photosv1.PhotoMediaType,
	visibility photosv1.PhotoVisibility,
	favOnly, trashed, withPartners, withStacks, orderAsc bool,
	lockedToken string,
) (core.TimeBucketQuery, bool, error) {
	vis := photoVisibilityFromProto(visibility)
	if vis == core.PhotoVisibilityLocked {
		if !s.svc.VerifyLockedToken(user.ID, lockedToken) {
			return core.TimeBucketQuery{}, false, connect.NewError(connect.CodePermissionDenied, "locked folder requires PIN unlock")
		}
		withPartners = false
	}
	var owners []core.ID
	var err error
	if partnerUserIDStr != "" {
		// P1-07: Dedicated partner timeline works regardless of InTimeline toggle,
		// strictly restricted to non-trashed timeline assets.
		owners, err = s.partnerOwnerScope(ctx, user.ID, partnerUserIDStr)
		if err != nil {
			return core.TimeBucketQuery{}, false, err
		}
		vis = core.PhotoVisibilityTimeline
		trashed = false
	} else {
		owners, err = s.ownerScope(ctx, user.ID, withPartners && !trashed && vis != core.PhotoVisibilityLocked)
		if err != nil {
			return core.TimeBucketQuery{}, false, connectError(ctx, err)
		}
	}
	libIDs, err := s.accessiblePhotoLibraries(ctx, user, reqLibIDs)
	if err != nil {
		return core.TimeBucketQuery{}, false, connectError(ctx, err)
	}
	var favPtr *bool
	if favOnly {
		t := true
		favPtr = &t
	}
	q := core.TimeBucketQuery{
		OwnerIDs:   owners,
		LibraryIDs: libIDs,
		MediaType:  photoMediaTypeFromProto(mediaType),
		Visibility: vis,
		Favorite:   favPtr,
		Trashed:    trashed,
		WithStacks: withStacks,
		OrderAsc:   orderAsc,
	}
	if albumIDStr != "" {
		id, err := core.ParseID(albumIDStr)
		if err != nil {
			return core.TimeBucketQuery{}, false, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		if _, _, aerr := s.requireAlbumRole(ctx, user, id, core.PhotoAlbumRoleViewer); aerr != nil {
			return core.TimeBucketQuery{}, false, aerr
		}
		q.AlbumID = &id
		q.OwnerIDs = nil
		q.LibraryIDs = nil
	}
	hasSharedExternal := false
	if personIDStr != "" {
		id, err := core.ParseID(personIDStr)
		if err != nil {
			return core.TimeBucketQuery{}, false, connect.NewError(connect.CodeInvalidArgument, err.Error())
		}
		// R2-P1-01: Authorize person_id filter and expand scope for shared people.
		ext, sharedOwners, perr := s.authorizePersonFilter(ctx, user, []core.ID{id})
		if perr != nil {
			return core.TimeBucketQuery{}, false, perr
		}
		q.PersonID = &id
		if ext && q.AlbumID == nil {
			hasSharedExternal = true
			for _, so := range sharedOwners {
				if !slices.Contains(q.OwnerIDs, so) {
					q.OwnerIDs = append(q.OwnerIDs, so)
				}
			}
			q.LibraryIDs = nil
			q.Visibility = core.PhotoVisibilityTimeline
			q.Trashed = false
		}
	}
	return q, hasSharedExternal, nil
}

// authorizePersonFilter verifies every requested person_id is either owned by
// caller or explicitly shared with caller via SharePerson (R2-P1-01).
func (s *PhotosService) authorizePersonFilter(ctx context.Context, caller core.User, personIDs []core.ID) (bool, []core.ID, error) {
	if len(personIDs) == 0 {
		return false, nil, nil
	}
	var sharedSet map[core.ID]bool
	var hasSharedExternal bool
	var sharedOwners []core.ID
	for _, pid := range personIDs {
		person, err := s.store.PhotoPeople().Get(ctx, pid)
		if err != nil {
			return false, nil, connectError(ctx, err)
		}
		if person.OwnerID == caller.ID {
			continue
		}
		if sharedSet == nil {
			shares, serr := s.store.PhotoExtras().ListSharedPeopleForUser(ctx, caller.ID)
			if serr != nil {
				return false, nil, connectError(ctx, serr)
			}
			sharedSet = make(map[core.ID]bool, len(shares))
			for _, sh := range shares {
				sharedSet[sh] = true
			}
		}
		if !sharedSet[pid] {
			return false, nil, connect.NewError(connect.CodePermissionDenied, "person is not shared with you")
		}
		hasSharedExternal = true
		if !slices.Contains(sharedOwners, person.OwnerID) {
			sharedOwners = append(sharedOwners, person.OwnerID)
		}
	}
	return hasSharedExternal, sharedOwners, nil
}

func (s *PhotosService) filterTimeBucketReadable(ctx context.Context, caller core.User, tb core.TimeBucketAssets) core.TimeBucketAssets {
	if len(tb.ItemIDs) == 0 {
		return tb
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, tb.ItemIDs)
	if err != nil {
		return core.TimeBucketAssets{Month: tb.Month}
	}
	out := core.TimeBucketAssets{Month: tb.Month}
	for i, id := range tb.ItemIDs {
		e, ok := bundle[id]
		if !ok || e.Asset.TrashedAt != nil ||
			e.Asset.Visibility == core.PhotoVisibilityLocked ||
			e.Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		if s.svc.CanReadAsset(ctx, caller, &e.Asset, "") != nil {
			continue
		}
		out.ItemIDs = append(out.ItemIDs, tb.ItemIDs[i])
		out.OwnerIDs = append(out.OwnerIDs, tb.OwnerIDs[i])
		out.Ratios = append(out.Ratios, tb.Ratios[i])
		out.Thumbhashes = append(out.Thumbhashes, tb.Thumbhashes[i])
		out.LocalTakenUnix = append(out.LocalTakenUnix, tb.LocalTakenUnix[i])
		out.LocalOffsetMinutes = append(out.LocalOffsetMinutes, tb.LocalOffsetMinutes[i])
		out.Flags = append(out.Flags, tb.Flags[i])
		out.DurationMs = append(out.DurationMs, tb.DurationMs[i])
		out.StackIDs = append(out.StackIDs, tb.StackIDs[i])
		out.StackCounts = append(out.StackCounts, tb.StackCounts[i])
		out.LivePhotoVideoIDs = append(out.LivePhotoVideoIDs, tb.LivePhotoVideoIDs[i])
		out.Cities = append(out.Cities, tb.Cities[i])
		out.Countries = append(out.Countries, tb.Countries[i])
	}
	return out
}

func (s *PhotosService) partnerOwnerScope(ctx context.Context, callerID core.ID, partnerIDStr string) ([]core.ID, error) {
	pid, err := core.ParseID(partnerIDStr)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if pid == callerID {
		return []core.ID{callerID}, nil
	}
	partners, err := s.store.PhotoShares().ListPartners(ctx, callerID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	for _, pt := range partners {
		if pt.SharedByID == pid && pt.SharedWithID == callerID {
			return []core.ID{pid}, nil
		}
	}
	return nil, connect.NewError(connect.CodePermissionDenied, "partner does not share timeline with you")
}

func (s *PhotosService) ownerScope(ctx context.Context, userID core.ID, withPartners bool) ([]core.ID, error) {
	owners := []core.ID{userID}
	if !withPartners {
		return owners, nil
	}
	partners, err := s.store.PhotoShares().ListPartners(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, pt := range partners {
		if pt.SharedWithID == userID && pt.InTimeline && !slices.Contains(owners, pt.SharedByID) {
			owners = append(owners, pt.SharedByID)
		}
	}
	return owners, nil
}

func (s *PhotosService) accessiblePhotoLibraries(ctx context.Context, user core.User, requested []string) ([]core.ID, error) {
	libs, err := s.store.Libraries().List(ctx)
	if err != nil {
		return nil, err
	}
	access := user.EffectiveAccess()
	allowed := make(map[core.ID]bool)
	for _, l := range libs {
		if (l.Kind == core.LibraryPhotos || l.Kind == core.LibraryHomeVideos) && access.CanSeeLibrary(&l) {
			allowed[l.ID] = true
		}
	}
	if len(requested) == 0 {
		return nil, nil
	}
	out := make([]core.ID, 0, len(requested))
	for _, raw := range requested {
		id, err := core.ParseID(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid library_id %q", core.ErrInvalid, raw)
		}
		if allowed[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

func (s *PhotosService) homeMemberIDs(ctx context.Context) []core.ID {
	users, err := s.store.Users().List(ctx)
	if err != nil {
		return nil
	}
	ids := make([]core.ID, 0, len(users))
	for _, u := range users {
		if !u.Disabled {
			ids = append(ids, u.ID)
		}
	}
	return ids
}

func (s *PhotosService) checkAssetReadable(ctx context.Context, user core.User, asset *core.PhotoAsset, lockedToken string) error {
	if err := s.svc.CanReadAsset(ctx, user, asset, lockedToken); err != nil {
		return connectError(ctx, err)
	}
	return nil
}

// checkAssetsAttachable ensures every item exists, is readable by user, is not
// trashed, and is NOT in the Locked Folder before attaching it to an album.
func (s *PhotosService) checkAssetsAttachable(ctx context.Context, user core.User, ids []core.ID) error {
	if len(ids) == 0 {
		return nil
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return connectError(ctx, err)
	}
	for _, id := range ids {
		entry, ok := bundle[id]
		if !ok {
			return connect.NewError(connect.CodeNotFound, "asset not found: "+id.String())
		}
		if entry.Asset.Visibility == core.PhotoVisibilityLocked || entry.Asset.TrashedAt != nil {
			return connect.NewError(connect.CodePermissionDenied, "locked or trashed assets cannot be added to albums")
		}
		if err := s.svc.CanReadAsset(ctx, user, &entry.Asset, ""); err != nil {
			return connectError(ctx, err)
		}
	}
	return nil
}

func (s *PhotosService) expandWithLivePhotoCompanions(ctx context.Context, ids []core.ID) []core.ID {
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return ids
	}
	out := make([]core.ID, 0, len(ids))
	seen := make(map[core.ID]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
		if e, ok := bundle[id]; ok && e.Asset.LivePhotoVideoID != nil {
			cid := *e.Asset.LivePhotoVideoID
			if !seen[cid] {
				seen[cid] = true
				out = append(out, cid)
			}
		}
	}
	return out
}

func (s *PhotosService) checkAssetsOwned(ctx context.Context, user core.User, ids []core.ID) error {
	bundle, err := s.store.PhotoAssets().GetMany(ctx, ids)
	if err != nil {
		return connectError(ctx, err)
	}
	for _, id := range ids {
		entry, ok := bundle[id]
		if !ok {
			return connect.NewError(connect.CodeNotFound, "asset not found: "+id.String())
		}
		if entry.Asset.OwnerID != user.ID {
			return connect.NewError(connect.CodePermissionDenied, "asset belongs to another user")
		}
	}
	return nil
}

func (s *PhotosService) assetSummaryToProto(ctx context.Context, entry *core.PhotoAssetWithExif, viewerID core.ID, includeExif bool) *photosv1.PhotoAsset {
	a := &entry.Asset
	idStr := a.ItemID.String()
	fav := false
	if !viewerID.IsZero() {
		if ud, err := s.store.UserData().Get(ctx, viewerID, a.ItemID); err == nil {
			fav = ud.Favorite
		}
	}
	b := photosv1.PhotoAsset_builder{
		ItemId:             new(idStr),
		LibraryId:          new(a.LibraryID.String()),
		OwnerId:            new(a.OwnerID.String()),
		MediaType:          new(photoMediaTypeToProto(a.MediaType)),
		OriginalFileName:   new(a.OriginalFileName),
		TakenAt:            timestamppb.New(a.TakenAt),
		LocalOffsetMinutes: new(int32(a.LocalOffsetMinutes)),
		LocalTakenDate:     new(int32(a.LocalTakenDate)),
		TakenMonth:         new(int32(a.TakenMonth)),
		Width:              new(int32(a.Width)),
		Height:             new(int32(a.Height)),
		AspectRatio:        new(float32(a.AspectRatio)),
		DurationMs:         new(int32(a.DurationMs)),
		FileSize:           new(a.FileSize),
		Thumbhash:          a.Thumbhash,
		Palette:            a.Palette,
		Visibility:         new(photoVisibilityToProto(a.Visibility)),
		Favorite:           new(fav),
		Trashed:            new(a.TrashedAt != nil),
		IsMotionPhoto:      new(a.MotionLength > 0),
		IsEdited:           new(a.IsEdited),
		IsOffline:          new(a.IsOffline),
		ThumbUrl:           new(photoTierURL(ctx, idStr, "thumb")),
		PreviewUrl:         new(photoTierURL(ctx, idStr, "preview")),
		OriginalPreviewUrl: new(photoTierURL(ctx, idStr, "orig_preview")),
		FullsizeUrl:        new(photoTierURL(ctx, idStr, "fullsize")),
		OriginalUrl:        new(photoTierURL(ctx, idStr, "original")),
		UpdateSeq:          new(a.UpdateSeq),
	}
	if a.MediaType == core.PhotoMediaVideo {
		b.StreamUrl = new(photoTierURL(ctx, idStr, "hls/master.m3u8"))
	}
	if a.LivePhotoVideoID != nil {
		vidStr := a.LivePhotoVideoID.String()
		b.LivePhotoVideoId = new(vidStr)
		b.MotionUrl = new(photoTierURL(ctx, vidStr, "original"))
	} else if a.MotionLength > 0 {
		b.MotionUrl = new(photoTierURL(ctx, idStr, "motion"))
	}
	if a.StackID != nil {
		b.StackId = new(a.StackID.String())
	}
	if includeExif && entry.Exif != nil {
		b.Exif = assetExifToProto(entry.Exif)
	}
	return b.Build()
}

func (s *PhotosService) assetDetailToProto(ctx context.Context, entry *core.PhotoAssetWithExif, viewerID core.ID, includeExif bool) *photosv1.PhotoAsset {
	pb := s.assetSummaryToProto(ctx, entry, viewerID, includeExif)

	origW, origH := entry.Asset.Width, entry.Asset.Height
	if entry.Asset.IsEdited {
		if dw, dh, derr := s.svc.OriginalImageDimensions(ctx, entry.Asset.ItemID); derr == nil && dw > 0 && dh > 0 {
			origW, origH = dw, dh
		}
	}
	if origW > 0 && origH > 0 {
		pb.SetOriginalWidth(int32(origW))
		pb.SetOriginalHeight(int32(origH))
	}

	applyCoordTransform := entry.Asset.IsEdited && len(entry.Edits) > 0 && origW > 0 && origH > 0
	if len(entry.Edits) > 0 {
		edits := make([]*photosv1.AssetEdit, len(entry.Edits))
		for i, e := range entry.Edits {
			edits[i] = photosv1.AssetEdit_builder{
				Sequence: new(int32(e.Sequence)),
				Action:   new(photoEditActionToProto(e.Action)),
				CropX:    new(int32(e.CropX)),
				CropY:    new(int32(e.CropY)),
				CropW:    new(int32(e.CropW)),
				CropH:    new(int32(e.CropH)),
				Angle:    new(int32(e.Angle)),
				Axis:     new(photoMirrorAxisToProto(e.Axis)),
			}.Build()
		}
		pb.SetEdits(edits)
	}
	if faces, err := s.store.PhotoPeople().ListFacesForAsset(ctx, entry.Asset.ItemID); err == nil && len(faces) > 0 {
		outFaces := make([]*photosv1.PhotoFace, 0, len(faces))
		for _, f := range faces {
			fx1, fy1, fx2, fy2 := f.X1, f.Y1, f.X2, f.Y2
			if applyCoordTransform {
				if !core.CheckFaceVisibilityAfterEdits(fx1, fy1, fx2, fy2, entry.Edits, origW, origH) {
					continue
				}
				fx1, fy1, fx2, fy2 = core.TransformFaceBox(fx1, fy1, fx2, fy2, entry.Edits, origW, origH)
			}
			fb := photosv1.PhotoFace_builder{
				Id:     new(f.ID.String()),
				ItemId: new(f.ItemID.String()),
				X1:     new(fx1),
				Y1:     new(fy1),
				X2:     new(fx2),
				Y2:     new(fy2),
				Manual: new(f.Source == core.PhotoFaceSourceManual),
				Hidden: new(f.Hidden),
			}
			if f.PersonID != nil {
				fb.PersonId = new(f.PersonID.String())
				if person, perr := s.store.PhotoPeople().Get(ctx, *f.PersonID); perr == nil {
					fb.PersonName = new(person.Name)
					if person.BirthDate != nil {
						if years, months, ok := core.CalculateAge(*person.BirthDate, entry.Asset.TakenAt); ok {
							if years > 0 {
								fb.AgeLabel = new(fmt.Sprintf("%dy", years))
							} else {
								fb.AgeLabel = new(fmt.Sprintf("%dm", months))
							}
						}
					}
				}
			}
			outFaces = append(outFaces, fb.Build())
		}
		pb.SetFaces(outFaces)
	}
	if ocrs, err := s.store.PhotoAssets().ListOcr(ctx, entry.Asset.ItemID); err == nil && len(ocrs) > 0 {
		outOcr := make([]*photosv1.AssetOcr, 0, len(ocrs))
		for _, o := range ocrs {
			if applyCoordTransform {
				if !core.CheckOcrVisibilityAfterEdits(o, entry.Edits, origW, origH) {
					continue
				}
				o = core.TransformOcrQuad(o, entry.Edits, origW, origH)
			}
			outOcr = append(outOcr, photosv1.AssetOcr_builder{
				Id: new(o.ID.String()),
				X1: new(o.X1), Y1: new(o.Y1),
				X2: new(o.X2), Y2: new(o.Y2),
				X3: new(o.X3), Y3: new(o.Y3),
				X4: new(o.X4), Y4: new(o.Y4),
				Text:  new(o.Text),
				Score: new(o.TextScore),
			}.Build())
		}
		pb.SetOcrBoxes(outOcr)
	}
	if htags, err := s.store.PhotoTags().ListTagsForAsset(ctx, entry.Asset.ItemID); err == nil && len(htags) > 0 {
		pbTags := make([]*photosv1.PhotoTag, len(htags))
		for i := range htags {
			pbTags[i] = photoTagToProto(&htags[i])
		}
		pb.SetPhotoTags(pbTags)
	}
	if albums, err := s.store.PhotoAlbums().ListAlbumsForAsset(ctx, entry.Asset.ItemID); err == nil && len(albums) > 0 {
		ids := make([]string, len(albums))
		for i, al := range albums {
			ids[i] = al.ID.String()
		}
		pb.SetAlbumIds(ids)
	}
	return pb
}

func (s *PhotosService) memoryToProto(ctx context.Context, m *core.PhotoMemory, viewerID core.ID) *photosv1.PhotoMemory {
	b := photosv1.PhotoMemory_builder{
		Id:         new(m.ID.String()),
		Kind:       new(photoMemoryKindToProto(m.Kind)),
		Title:      new(m.Title),
		Subtitle:   new(m.Subtitle),
		MemoryDate: timestamppb.New(m.MemoryDate),
		Seen:       new(m.Seen),
		Saved:      new(m.Saved),
	}
	if len(m.ItemIDs) > 0 {
		if bundle, err := s.store.PhotoAssets().GetMany(ctx, m.ItemIDs); err == nil {
			assets := make([]*photosv1.PhotoAsset, 0, len(m.ItemIDs))
			for _, id := range m.ItemIDs {
				if e, ok := bundle[id]; ok &&
					e.Asset.TrashedAt == nil &&
					e.Asset.Visibility == core.PhotoVisibilityTimeline {
					assets = append(assets, s.assetSummaryToProto(ctx, &e, viewerID, true))
				}
			}
			b.Assets = assets
		}
	}
	return b.Build()
}

func photoTierURL(ctx context.Context, itemID, tier string) string {
	p := "photos/media/" + itemID + "/" + tier
	if signed := auth.MediaURL(ctx, p, 3, true); signed != "" {
		return "/" + signed
	}
	return "/" + p
}

func photoFaceThumbURL(ctx context.Context, faceID string) string {
	p := "photos/media/faces/" + faceID + "/thumb"
	if signed := auth.MediaURL(ctx, p, 3, true); signed != "" {
		return "/" + signed
	}
	return "/" + p
}

func assetExifToProto(ex *core.AssetExif) *photosv1.AssetExif {
	b := photosv1.AssetExif_builder{
		Make:               new(ex.Make),
		Model:              new(ex.Model),
		LensModel:          new(ex.LensModel),
		FocalLength:        ex.FocalLength,
		FNumber:            ex.FNumber,
		ExposureTime:       new(ex.ExposureTime),
		Orientation:        new(int32(ex.Orientation)),
		Colorspace:         new(ex.Colorspace),
		IsHdr:              new(ex.IsHDR),
		ProjectionType:     new(ex.ProjectionType),
		TimeZone:           new(ex.TimeZone),
		Fps:                ex.FPS,
		ProfileDescription: new(ex.ProfileDescription),
		Country:            new(ex.Country),
		State:              new(ex.State),
		City:               new(ex.City),
		Description:        new(ex.Description),
		Tags:               ex.Tags,
	}
	if ex.BitsPerSample != nil {
		b.BitsPerSample = new(int32(*ex.BitsPerSample))
	}
	if ex.ISO != nil {
		b.Iso = new(int32(*ex.ISO))
	}
	if ex.Latitude != nil && ex.Longitude != nil {
		b.Latitude = ex.Latitude
		b.Longitude = ex.Longitude
		b.HasCoords = new(true)
	}
	if ex.Rating != nil {
		b.Rating = new(int32(*ex.Rating))
	}
	return b.Build()
}

func zoomToGeohashPrecision(zoom int) int {
	switch {
	case zoom <= 3:
		return 2
	case zoom <= 6:
		return 3
	case zoom <= 9:
		return 4
	case zoom <= 12:
		return 5
	case zoom <= 15:
		return 6
	default:
		return 7
	}
}

func parsePhotoIDs(raw []string) ([]core.ID, error) {
	out := make([]core.ID, 0, len(raw))
	for _, s := range raw {
		id, err := core.ParseID(s)
		if err != nil {
			return nil, fmt.Errorf("invalid id %q: %w", s, err)
		}
		out = append(out, id)
	}
	return out, nil
}

func photoMediaTypeToProto(t core.PhotoMediaType) photosv1.PhotoMediaType {
	switch t {
	case core.PhotoMediaImage:
		return photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_IMAGE
	case core.PhotoMediaVideo:
		return photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_VIDEO
	default:
		return photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_UNSPECIFIED
	}
}

func photoMediaTypeFromProto(t photosv1.PhotoMediaType) core.PhotoMediaType {
	switch t {
	case photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_IMAGE:
		return core.PhotoMediaImage
	case photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_VIDEO:
		return core.PhotoMediaVideo
	default:
		return ""
	}
}

func photoVisibilityToProto(v core.PhotoVisibility) photosv1.PhotoVisibility {
	switch v {
	case core.PhotoVisibilityTimeline:
		return photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE
	case core.PhotoVisibilityArchive:
		return photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE
	case core.PhotoVisibilityHidden:
		return photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN
	case core.PhotoVisibilityLocked:
		return photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED
	default:
		return photosv1.PhotoVisibility_PHOTO_VISIBILITY_UNSPECIFIED
	}
}

func photoVisibilityFromProto(v photosv1.PhotoVisibility) core.PhotoVisibility {
	switch v {
	case photosv1.PhotoVisibility_PHOTO_VISIBILITY_TIMELINE:
		return core.PhotoVisibilityTimeline
	case photosv1.PhotoVisibility_PHOTO_VISIBILITY_ARCHIVE:
		return core.PhotoVisibilityArchive
	case photosv1.PhotoVisibility_PHOTO_VISIBILITY_HIDDEN:
		return core.PhotoVisibilityHidden
	case photosv1.PhotoVisibility_PHOTO_VISIBILITY_LOCKED:
		return core.PhotoVisibilityLocked
	default:
		return ""
	}
}

func photoEditActionToProto(a core.PhotoEditAction) photosv1.PhotoEditAction {
	switch a {
	case core.PhotoEditCrop:
		return photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_CROP
	case core.PhotoEditRotate:
		return photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_ROTATE
	case core.PhotoEditMirror:
		return photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_MIRROR
	default:
		return photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_UNSPECIFIED
	}
}

func photoEditActionFromProto(a photosv1.PhotoEditAction) core.PhotoEditAction {
	switch a {
	case photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_CROP:
		return core.PhotoEditCrop
	case photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_ROTATE:
		return core.PhotoEditRotate
	case photosv1.PhotoEditAction_PHOTO_EDIT_ACTION_MIRROR:
		return core.PhotoEditMirror
	default:
		return ""
	}
}

func photoMirrorAxisToProto(a core.PhotoMirrorAxis) photosv1.PhotoMirrorAxis {
	switch a {
	case core.PhotoMirrorHorizontal:
		return photosv1.PhotoMirrorAxis_PHOTO_MIRROR_AXIS_HORIZONTAL
	case core.PhotoMirrorVertical:
		return photosv1.PhotoMirrorAxis_PHOTO_MIRROR_AXIS_VERTICAL
	default:
		return photosv1.PhotoMirrorAxis_PHOTO_MIRROR_AXIS_UNSPECIFIED
	}
}

func photoMirrorAxisFromProto(a photosv1.PhotoMirrorAxis) core.PhotoMirrorAxis {
	switch a {
	case photosv1.PhotoMirrorAxis_PHOTO_MIRROR_AXIS_HORIZONTAL:
		return core.PhotoMirrorHorizontal
	case photosv1.PhotoMirrorAxis_PHOTO_MIRROR_AXIS_VERTICAL:
		return core.PhotoMirrorVertical
	default:
		return ""
	}
}

func photoMemoryKindToProto(k core.PhotoMemoryKind) photosv1.PhotoMemoryKind {
	switch k {
	case core.PhotoMemoryOnThisDay:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_ON_THIS_DAY
	case core.PhotoMemoryBirthday:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_BIRTHDAY
	case core.PhotoMemoryTrip:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_TRIP
	case core.PhotoMemoryYearInReview:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_YEAR_IN_REVIEW
	case core.PhotoMemoryCustom:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_CUSTOM
	default:
		return photosv1.PhotoMemoryKind_PHOTO_MEMORY_KIND_UNSPECIFIED
	}
}

func hashShareToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func userDisplayName(u core.User) string {
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Name
}
