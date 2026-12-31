package rpc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/photos"
	"github.com/mavioai/mavio/libs/core"
	photosv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/photos/v1"
)

// ============================================================================
// PhotoAssetService v3 RPCs (RestoreAllTrash, Derived Asset Files)
// ============================================================================

// RestoreAllTrash restores every trashed photo/video owned by the caller (G-15).
func (s *PhotosService) RestoreAllTrash(ctx context.Context, _ *photosv1.RestoreAllTrashRequest) (*photosv1.RestoreAllTrashResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	page, err := s.store.PhotoAssets().Search(ctx, core.PhotoSearchQuery{
		OwnerIDs: []core.ID{p.User.ID},
		Trashed:  true,
		Limit:    10000,
	}, p.User.ID)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if len(page.Items) == 0 {
		return photosv1.RestoreAllTrashResponse_builder{Restored: new(int32(0))}.Build(), nil
	}
	ids := make([]core.ID, len(page.Items))
	for i, e := range page.Items {
		ids[i] = e.Asset.ItemID
	}
	expanded := s.expandWithLivePhotoCompanions(ctx, ids)
	if err := s.store.PhotoAssets().SetTrashed(ctx, expanded, nil); err != nil {
		return nil, connectError(ctx, err)
	}
	s.svc.SyncAssetVectors(ctx, expanded)
	return photosv1.RestoreAllTrashResponse_builder{Restored: new(int32(len(ids)))}.Build(), nil
}

// ListAssetFiles lists cached/derived and sidecar files for a caller-owned asset (G-15).
func (s *PhotosService) ListAssetFiles(ctx context.Context, req *photosv1.ListAssetFilesRequest) (*photosv1.ListAssetFilesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{id}); err != nil {
		return nil, err
	}
	entry, err := s.store.PhotoAssets().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	isLocked := entry.Asset.Visibility == core.PhotoVisibilityLocked
	if isLocked && !s.svc.VerifyLockedToken(p.User.ID, req.GetLockedToken()) {
		return nil, connect.NewError(connect.CodePermissionDenied, "valid locked_token required for locked folder asset")
	}
	files, err := s.svc.ListAssetFiles(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	out := make([]*photosv1.PhotoAssetFile, len(files))
	for i, f := range files {
		dlURL := photoTierURL(ctx, id.String(), "files/"+f.Kind+"/download")
		if isLocked {
			// R2-P0-01: Never mint a 24h scope=3 /signed/ URL for Locked Vault
			// assets; keep raw media path so X-Mavio-Locked-Token is enforced per request.
			dlURL = "/photos/media/" + id.String() + "/files/" + f.Kind + "/download"
		}
		out[i] = photosv1.PhotoAssetFile_builder{
			Kind:        new(f.Kind),
			Filename:    new(f.Filename),
			SizeBytes:   new(f.SizeBytes),
			ModifiedAt:  timestamppb.New(f.ModifiedAt),
			DownloadUrl: new(dlURL),
		}.Build()
	}
	return photosv1.ListAssetFilesResponse_builder{Files: out}.Build(), nil
}

// DeleteAssetFile deletes one derived/cached file or XMP sidecar for a caller-owned asset (G-15).
func (s *PhotosService) DeleteAssetFile(ctx context.Context, req *photosv1.DeleteAssetFileRequest) (*photosv1.DeleteAssetFileResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetItemId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if err := s.checkAssetsOwned(ctx, p.User, []core.ID{id}); err != nil {
		return nil, err
	}
	entry, err := s.store.PhotoAssets().Get(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if entry.Asset.Visibility == core.PhotoVisibilityLocked && !s.svc.VerifyLockedToken(p.User.ID, req.GetLockedToken()) {
		return nil, connect.NewError(connect.CodePermissionDenied, "valid locked_token required for locked folder asset")
	}
	if err := s.svc.DeleteAssetFile(ctx, id, req.GetKind()); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeleteAssetFileResponse{}, nil
}

// ============================================================================
// PhotoPersonService v3 RPCs (Delete, Bulk Update, Bulk Unmerge, Stats, Bulk Share)
// ============================================================================

// DeletePerson deletes a single caller-owned person, unassigning their faces (G-06).
func (s *PhotosService) DeletePerson(ctx context.Context, req *photosv1.DeletePersonRequest) (*photosv1.DeletePersonResponse, error) {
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
	if err := s.store.PhotoPeople().Delete(ctx, pid); err != nil {
		return nil, connectError(ctx, err)
	}
	return &photosv1.DeletePersonResponse{}, nil
}

// DeletePeople bulk-deletes caller-owned people (G-06).
func (s *PhotosService) DeletePeople(ctx context.Context, req *photosv1.DeletePeopleRequest) (*photosv1.DeletePeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetPersonIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	deleted := 0
	for _, pid := range ids {
		person, gerr := s.store.PhotoPeople().Get(ctx, pid)
		if gerr != nil {
			continue
		}
		if person.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
		if derr := s.store.PhotoPeople().Delete(ctx, pid); derr == nil {
			deleted++
		}
	}
	return photosv1.DeletePeopleResponse_builder{Deleted: new(int32(deleted))}.Build(), nil
}

// BulkUpdatePeople bulk-hides/unhides or bulk-favorites caller-owned people (G-06).
func (s *PhotosService) BulkUpdatePeople(ctx context.Context, req *photosv1.BulkUpdatePeopleRequest) (*photosv1.BulkUpdatePeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := parsePhotoIDs(req.GetPersonIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	updated := 0
	for _, pid := range ids {
		person, gerr := s.store.PhotoPeople().Get(ctx, pid)
		if gerr != nil {
			continue
		}
		if person.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
		if req.GetSetHidden() {
			person.Hidden = req.GetHidden()
		}
		if req.GetSetFavorite() {
			person.Favorite = req.GetFavorite()
		}
		if uerr := s.store.PhotoPeople().Update(ctx, &person); uerr == nil {
			updated++
		}
	}
	return photosv1.BulkUpdatePeopleResponse_builder{Updated: new(int32(updated))}.Build(), nil
}

// ReassignFaces bulk-reassigns or detaches faces (UnmergeFaceSelector, G-06).
func (s *PhotosService) ReassignFaces(ctx context.Context, req *photosv1.ReassignFacesRequest) (*photosv1.ReassignFacesResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var faceIDs []core.ID
	if len(req.GetFaceIds()) > 0 {
		parsed, perr := parsePhotoIDs(req.GetFaceIds())
		if perr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, perr.Error())
		}
		for _, fid := range parsed {
			f, ferr := s.store.PhotoPeople().GetFace(ctx, fid)
			if ferr != nil {
				return nil, connectError(ctx, ferr)
			}
			if err := s.checkAssetsOwned(ctx, p.User, []core.ID{f.ItemID}); err != nil {
				return nil, err
			}
			faceIDs = append(faceIDs, fid)
		}
	} else if req.GetSourcePersonId() != "" && len(req.GetItemIds()) > 0 {
		srcPID, perr := core.ParseID(req.GetSourcePersonId())
		if perr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, perr.Error())
		}
		srcPerson, gerr := s.store.PhotoPeople().Get(ctx, srcPID)
		if gerr != nil {
			return nil, connectError(ctx, gerr)
		}
		if srcPerson.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
		itemIDs, ierr := parsePhotoIDs(req.GetItemIds())
		if ierr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, ierr.Error())
		}
		if err := s.checkAssetsOwned(ctx, p.User, itemIDs); err != nil {
			return nil, err
		}
		itemSet := make(map[core.ID]bool, len(itemIDs))
		for _, id := range itemIDs {
			itemSet[id] = true
		}
		faces, ferr := s.store.PhotoPeople().ListFacesForPerson(ctx, srcPID)
		if ferr != nil {
			return nil, connectError(ctx, ferr)
		}
		for _, f := range faces {
			if itemSet[f.ItemID] {
				faceIDs = append(faceIDs, f.ID)
			}
		}
	}
	if len(faceIDs) == 0 {
		return photosv1.ReassignFacesResponse_builder{Reassigned: new(int32(0))}.Build(), nil
	}

	if req.GetDetach() {
		if err := s.store.PhotoPeople().ReassignFaces(ctx, faceIDs, nil); err != nil {
			return nil, connectError(ctx, err)
		}
		return photosv1.ReassignFacesResponse_builder{Reassigned: new(int32(len(faceIDs)))}.Build(), nil
	}

	var targetPerson core.PhotoPerson
	if req.GetTargetPersonId() != "" {
		tid, perr := core.ParseID(req.GetTargetPersonId())
		if perr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, perr.Error())
		}
		targetPerson, err = s.store.PhotoPeople().Get(ctx, tid)
		if err != nil {
			return nil, connectError(ctx, err)
		}
		if targetPerson.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "target person belongs to another user")
		}
	} else {
		cover := faceIDs[0]
		targetPerson = core.PhotoPerson{
			OwnerID:     p.User.ID,
			Name:        strings.TrimSpace(req.GetNewPersonName()),
			CoverFaceID: &cover,
		}
		if err := s.store.PhotoPeople().Create(ctx, &targetPerson); err != nil {
			return nil, connectError(ctx, err)
		}
	}
	if err := s.store.PhotoPeople().ReassignFaces(ctx, faceIDs, &targetPerson.ID); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.ReassignFacesResponse_builder{
		Reassigned: new(int32(len(faceIDs))),
		Person:     s.personToProtoForUser(ctx, p.User, &targetPerson),
	}.Build(), nil
}

// GetPersonStats returns photo/video breakdown counts for a person visible to caller (G-06).
func (s *PhotosService) GetPersonStats(ctx context.Context, req *photosv1.GetPersonStatsRequest) (*photosv1.GetPersonStatsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pid, err := core.ParseID(req.GetPersonId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	if _, _, aerr := s.authorizePersonFilter(ctx, p.User, []core.ID{pid}); aerr != nil {
		return nil, aerr
	}
	faces, err := s.store.PhotoPeople().ListFacesForPerson(ctx, pid)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	seen := make(map[core.ID]bool, len(faces))
	var itemIDs []core.ID
	for _, f := range faces {
		if !f.Hidden && !seen[f.ItemID] {
			seen[f.ItemID] = true
			itemIDs = append(itemIDs, f.ItemID)
		}
	}
	bundle, err := s.store.PhotoAssets().GetMany(ctx, itemIDs)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var photoCnt, videoCnt int32
	for _, id := range itemIDs {
		e, ok := bundle[id]
		if !ok || e.Asset.TrashedAt != nil ||
			e.Asset.Visibility == core.PhotoVisibilityLocked ||
			e.Asset.Visibility == core.PhotoVisibilityHidden {
			continue
		}
		if s.svc.CanReadAsset(ctx, p.User, &e.Asset, "") != nil {
			continue
		}
		if e.Asset.MediaType == core.PhotoMediaVideo {
			videoCnt++
		} else {
			photoCnt++
		}
	}
	return photosv1.GetPersonStatsResponse_builder{
		PhotoCount: new(photoCnt),
		VideoCount: new(videoCnt),
		TotalCount: new(photoCnt + videoCnt),
	}.Build(), nil
}

// BulkSharePeople grants or revokes per-person sharing across multiple people and users (G-06).
func (s *PhotosService) BulkSharePeople(ctx context.Context, req *photosv1.BulkSharePeopleRequest) (*photosv1.BulkSharePeopleResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	pids, err := parsePhotoIDs(req.GetPersonIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	uids, err := parsePhotoIDs(req.GetUserIds())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	for _, pid := range pids {
		person, gerr := s.store.PhotoPeople().Get(ctx, pid)
		if gerr != nil {
			return nil, connectError(ctx, gerr)
		}
		if person.OwnerID != p.User.ID {
			return nil, connect.NewError(connect.CodePermissionDenied, "person belongs to another user")
		}
	}
	updated := 0
	for _, pid := range pids {
		for _, uid := range uids {
			if uid == p.User.ID {
				continue
			}
			var serr error
			if req.GetRevoke() {
				serr = s.store.PhotoExtras().UnsharePerson(ctx, pid, uid)
			} else {
				serr = s.store.PhotoExtras().SharePerson(ctx, pid, uid)
			}
			if serr == nil {
				updated++
			}
		}
	}
	return photosv1.BulkSharePeopleResponse_builder{Updated: new(int32(updated))}.Build(), nil
}

// ============================================================================
// PhotoSearchService v3 RPCs (GetSearchSuggestions, GetSearchStats)
// ============================================================================

// GetSearchSuggestions returns case-insensitive autocomplete candidates for a metadata facet (G-11).
func (s *PhotosService) GetSearchSuggestions(ctx context.Context, req *photosv1.GetSearchSuggestionsRequest) (*photosv1.GetSearchSuggestionsResponse, error) {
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
	var pool []string
	switch strings.ToLower(strings.TrimSpace(req.GetField())) {
	case "country":
		pool = f.Countries
	case "city":
		pool = f.Cities
	case "make", "camera_make":
		pool = f.Makes
	case "model", "camera_model":
		pool = f.Models
	case "lens_model", "lens":
		pool = f.Lenses
	case "state":
		if places, perr := s.store.PhotoAssets().ListPlaces(ctx, owners, libIDs); perr == nil {
			seen := make(map[string]bool)
			for _, pl := range places {
				if pl.State != "" && !seen[pl.State] {
					seen[pl.State] = true
					pool = append(pool, pl.State)
				}
			}
			slices.Sort(pool)
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, "unsupported suggestion field")
	}
	prefix := strings.ToLower(strings.TrimSpace(req.GetPrefix()))
	limit := int(req.GetLimit())
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var out []string
	for _, v := range pool {
		if prefix == "" || strings.Contains(strings.ToLower(v), prefix) {
			out = append(out, v)
			if len(out) >= limit {
				break
			}
		}
	}
	return photosv1.GetSearchSuggestionsResponse_builder{Values: out}.Build(), nil
}

// GetSearchStats computes exact photo/video/total hit counts for a search filter (G-11 & P1-06).
func (s *PhotosService) GetSearchStats(ctx context.Context, req *photosv1.GetSearchStatsRequest) (*photosv1.GetSearchStatsResponse, error) {
	filter := req.GetFilter()
	if filter == nil {
		filter = &photosv1.SearchPhotosRequest{}
	}
	buildForMedia := func(mt photosv1.PhotoMediaType) *photosv1.SearchPhotosRequest {
		return photosv1.SearchPhotosRequest_builder{
			Query:            new(filter.GetQuery()),
			LibraryIds:       filter.GetLibraryIds(),
			MediaType:        new(mt),
			PersonIds:        filter.GetPersonIds(),
			AlbumId:          new(filter.GetAlbumId()),
			Make:             new(filter.GetMake()),
			Model:            new(filter.GetModel()),
			LensModel:        new(filter.GetLensModel()),
			Country:          new(filter.GetCountry()),
			State:            new(filter.GetState()),
			City:             new(filter.GetCity()),
			Tag:              new(filter.GetTag()),
			TakenAfter:       filter.GetTakenAfter(),
			TakenBefore:      filter.GetTakenBefore(),
			FavoriteOnly:     new(filter.GetFavoriteOnly()),
			HasLocationOnly:  new(filter.GetHasLocationOnly()),
			LivePhotoOnly:    new(filter.GetLivePhotoOnly()),
			MotionPhotoOnly:  new(filter.GetMotionPhotoOnly()),
			HdrOnly:          new(filter.GetHdrOnly()),
			PanoramaOnly:     new(filter.GetPanoramaOnly()),
			MinRating:        new(filter.GetMinRating()),
			WithPartners:     new(filter.GetWithPartners()),
			TagId:            new(filter.GetTagId()),
			NotInAlbum:       new(filter.GetNotInAlbum()),
			WithoutLocation:  new(filter.GetWithoutLocation()),
			MinFileSize:      new(filter.GetMinFileSize()),
			OfflineOnly:      new(filter.GetOfflineOnly()),
			GeohashPrefix:    new(filter.GetGeohashPrefix()),
			PartnerUserId:    new(filter.GetPartnerUserId()),
			HasBbox:          new(filter.GetHasBbox()),
			West:             new(filter.GetWest()),
			South:            new(filter.GetSouth()),
			East:             new(filter.GetEast()),
			North:            new(filter.GetNorth()),
			IncludeArchived:  new(filter.GetIncludeArchived()),
			WithSharedAlbums: new(filter.GetWithSharedAlbums()),
			Limit:            new(int32(1)),
		}.Build()
	}
	var photoCnt, videoCnt int32
	reqMT := filter.GetMediaType()
	if reqMT == photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_UNSPECIFIED || reqMT == photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_IMAGE {
		res, err := s.SearchPhotos(ctx, buildForMedia(photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_IMAGE))
		if err != nil {
			return nil, err
		}
		photoCnt = res.GetTotal()
	}
	if reqMT == photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_UNSPECIFIED || reqMT == photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_VIDEO {
		res, err := s.SearchPhotos(ctx, buildForMedia(photosv1.PhotoMediaType_PHOTO_MEDIA_TYPE_VIDEO))
		if err != nil {
			return nil, err
		}
		videoCnt = res.GetTotal()
	}
	return photosv1.GetSearchStatsResponse_builder{
		Total:      new(photoCnt + videoCnt),
		PhotoCount: new(photoCnt),
		VideoCount: new(videoCnt),
	}.Build(), nil
}

// ============================================================================
// PhotoWorkflowService v3 RPCs (DuplicateWorkflow, ListWorkflowTemplates)
// ============================================================================

// DuplicateWorkflow clones an existing caller-owned workflow (disabled by default, G-12).
func (s *PhotosService) DuplicateWorkflow(ctx context.Context, req *photosv1.DuplicateWorkflowRequest) (*photosv1.DuplicateWorkflowResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	id, err := core.ParseID(req.GetWorkflowId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error())
	}
	orig, err := s.store.PhotoExtras().GetWorkflow(ctx, id)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	if orig.OwnerID != p.User.ID {
		return nil, connect.NewError(connect.CodePermissionDenied, "workflow belongs to another user")
	}
	dup := core.PhotoWorkflow{
		OwnerID:     p.User.ID,
		Name:        orig.Name + " (Copy)",
		Description: orig.Description,
		Enabled:     false,
		Trigger:     orig.Trigger,
		FiltersJSON: orig.FiltersJSON,
		ActionsJSON: orig.ActionsJSON,
	}
	if err := s.store.PhotoExtras().CreateWorkflow(ctx, &dup); err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.DuplicateWorkflowResponse_builder{Workflow: workflowToProto(&dup)}.Build(), nil
}

// ListWorkflowTemplates returns curated starter workflow templates (G-12).
func (s *PhotosService) ListWorkflowTemplates(ctx context.Context, _ *photosv1.ListWorkflowTemplatesRequest) (*photosv1.ListWorkflowTemplatesResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	tmpls := photos.WorkflowTemplates()
	out := make([]*photosv1.PhotoWorkflowTemplate, len(tmpls))
	for i, t := range tmpls {
		out[i] = photosv1.PhotoWorkflowTemplate_builder{
			Key:         new(t.Key),
			Name:        new(t.Name),
			Description: new(t.Description),
			Trigger:     new(t.Trigger),
			FiltersJson: new(t.FiltersJSON),
			ActionsJson: new(t.ActionsJSON),
		}.Build()
	}
	return photosv1.ListWorkflowTemplatesResponse_builder{Templates: out}.Build(), nil
}

// ============================================================================
// PhotoAdminService v3 RPCs (SystemConfig, Queues, Library Path Validation)
// ============================================================================

// GetPhotoSystemConfig returns the server-wide Photos system configuration (G-08).
// Authenticated users may read non-sensitive display/map settings; updates require admin.
func (s *PhotosService) GetPhotoSystemConfig(ctx context.Context, _ *photosv1.GetPhotoSystemConfigRequest) (*photosv1.GetPhotoSystemConfigResponse, error) {
	if _, err := principal(ctx); err != nil {
		return nil, err
	}
	cfg, err := s.store.PhotoExtras().GetSystemConfig(ctx)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	return photosv1.GetPhotoSystemConfigResponse_builder{Config: photoSystemConfigToProto(&cfg)}.Build(), nil
}

// UpdatePhotoSystemConfig persists server-wide Photos settings and hot-reloads the vision plugin (G-08 & G-13).
func (s *PhotosService) UpdatePhotoSystemConfig(ctx context.Context, req *photosv1.UpdatePhotoSystemConfigRequest) (*photosv1.UpdatePhotoSystemConfigResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	c := req.GetConfig()
	if c == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, "config is required")
	}
	// R3-P1-01: Read the persisted config BEFORE overwriting so switching from a
	// non-default CLIP model back to the default ("siglip2-base") accurately
	// detects the canonical model change and re-hydrates the cleared vector index.
	prevCfg, prevErr := s.store.PhotoExtras().GetSystemConfig(ctx)
	cfg := core.DefaultPhotoSystemConfig()
	if v := int(c.GetThumbnailSize()); v >= 120 && v <= 1024 {
		cfg.ThumbnailSize = v
	}
	if v := int(c.GetPreviewSize()); v >= 480 && v <= 4096 {
		cfg.PreviewSize = v
	}
	if v := int(c.GetFullsizeSize()); v == 0 || (v >= 1024 && v <= 8192) {
		cfg.FullsizeSize = v
	}
	if v := int(c.GetImageQuality()); v >= 50 && v <= 100 {
		cfg.ImageQuality = v
	}
	cfg.ExtractRawEmbed = c.GetExtractRawEmbed()
	if v := strings.TrimSpace(c.GetVideoCodec()); v == "h264" || v == "hevc" {
		cfg.VideoCodec = v
	}
	if v := int(c.GetVideoCrf()); v >= 16 && v <= 34 {
		cfg.VideoCRF = v
	}
	if v := int(c.GetVideoMaxResolution()); v >= 480 && v <= 2160 {
		cfg.VideoMaxResolution = v
	}
	cfg.VideoHWAccel = c.GetVideoHwaccel()
	if v := strings.TrimSpace(c.GetVideoToneMapping()); v == "hable" || v == "reinhard" || v == "mobius" || v == "none" || v == "disabled" {
		if v == "disabled" {
			v = "none"
		}
		cfg.VideoToneMapping = v
	}
	if v := strings.TrimSpace(c.GetMlClipModel()); v != "" {
		cfg.MLClipModel = v
	}
	if v := strings.TrimSpace(c.GetMlFaceModel()); v != "" {
		cfg.MLFaceModel = v
	}
	if v := strings.TrimSpace(c.GetMlOcrModel()); v != "" {
		cfg.MLOcrModel = v
	}
	if v := c.GetMlMinFaceScore(); v > 0 && v < 1 {
		cfg.MLMinFaceScore = v
	}
	if v := c.GetMlMaxFaceDistance(); v > 0 && v < 2 {
		cfg.MLMaxFaceDistance = v
	}
	if v := int(c.GetMlDefaultMinFaces()); v >= 1 && v <= 50 {
		cfg.MLDefaultMinFaces = v
	}
	if v := c.GetMlClipMinScore(); v > 0 && v < 1 {
		cfg.MLClipMinScore = v
	}
	if v := int(c.GetMlOcrMaxResolution()); v >= 320 && v <= 4096 {
		cfg.MLOcrMaxResolution = v
	}
	if v := int(c.GetMlModelTtlSeconds()); v >= 0 && v <= 86400 {
		cfg.MLModelTTLSeconds = v
	}
	cfg.MLPreferHardwareEP = c.GetMlPreferHardwareEp()
	if v := int(c.GetTrashRetentionDays()); v >= 1 && v <= 3650 {
		cfg.TrashRetentionDays = v
	}
	if v := strings.TrimSpace(c.GetDefaultStorageTemplate()); v != "" {
		cfg.DefaultStorageTemplate = v
	}
	cfg.MapLightTileURL = strings.TrimSpace(c.GetMapLightTileUrl())
	cfg.MapDarkTileURL = strings.TrimSpace(c.GetMapDarkTileUrl())

	if err := s.store.PhotoExtras().PutSystemConfig(ctx, &cfg); err != nil {
		return nil, connectError(ctx, err)
	}
	// Best-effort hot push to plugins/photo-analysis if running; when the
	// canonical CLIP/SigLIP model changed, SyncVisionIndex pushes the updated
	// config (clearing the stale index) and re-hydrates persisted embeddings
	// for the newly active model in one pass (R2-P1-01 & R3-P1-01).
	if prevErr != nil || core.NormalizePhotoClipModel(prevCfg.MLClipModel) != core.NormalizePhotoClipModel(cfg.MLClipModel) {
		_, _ = s.svc.SyncVisionIndex(ctx)
	} else {
		_ = s.svc.SyncVisionConfig(ctx, cfg)
	}
	return photosv1.UpdatePhotoSystemConfigResponse_builder{Config: photoSystemConfigToProto(&cfg)}.Build(), nil
}

// GetPhotoQueues returns live status, pause state, concurrency and recent failures for all photo queues (G-09).
func (s *PhotosService) GetPhotoQueues(ctx context.Context, _ *photosv1.GetPhotoQueuesRequest) (*photosv1.GetPhotoQueuesResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	snaps := s.svc.ListPhotoQueues()
	out := make([]*photosv1.PhotoQueueStatus, len(snaps))
	for i, q := range snaps {
		out[i] = photoQueueToProto(q)
	}
	return photosv1.GetPhotoQueuesResponse_builder{Queues: out}.Build(), nil
}

// UpdatePhotoQueue pauses/resumes or adjusts concurrency on a photo queue (G-09 & P2-02).
func (s *PhotosService) UpdatePhotoQueue(ctx context.Context, req *photosv1.UpdatePhotoQueueRequest) (*photosv1.UpdatePhotoQueueResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	if !s.svc.IsKnownPhotoQueue(req.GetName()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("unknown photo queue %q", req.GetName()))
	}
	q := s.svc.UpdatePhotoQueue(req.GetName(), req.GetSetPaused(), req.GetPaused(), int(req.GetConcurrency()))
	return photosv1.UpdatePhotoQueueResponse_builder{Queue: photoQueueToProto(q)}.Build(), nil
}

// EmptyPhotoQueue clears failed job records and counts for a photo queue (G-09 & P2-02).
func (s *PhotosService) EmptyPhotoQueue(ctx context.Context, req *photosv1.EmptyPhotoQueueRequest) (*photosv1.EmptyPhotoQueueResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	if !s.svc.IsKnownPhotoQueue(req.GetName()) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Sprintf("unknown photo queue %q", req.GetName()))
	}
	n := s.svc.EmptyPhotoQueue(req.GetName())
	return photosv1.EmptyPhotoQueueResponse_builder{Cleared: new(int32(n))}.Build(), nil
}

// ValidatePhotoLibraryPaths validates folder paths & exclusion glob patterns before saving a library (G-10).
func (s *PhotosService) ValidatePhotoLibraryPaths(ctx context.Context, req *photosv1.ValidatePhotoLibraryPathsRequest) (*photosv1.ValidatePhotoLibraryPathsResponse, error) {
	if _, err := requirePhotoAdmin(ctx); err != nil {
		return nil, err
	}
	var results []*photosv1.PhotoLibraryPathValidation
	for _, raw := range req.GetPaths() {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, core.RemoteScheme) {
			results = append(results, photosv1.PhotoLibraryPathValidation_builder{
				Path:    new(p),
				Valid:   new(true),
				Message: new("rclone remote path accepted"),
			}.Build())
			continue
		}
		local := filepath.FromSlash(p)
		info, err := os.Stat(local)
		if err != nil {
			results = append(results, photosv1.PhotoLibraryPathValidation_builder{
				Path:    new(p),
				Valid:   new(false),
				Message: new("path inaccessible: " + err.Error()),
			}.Build())
			continue
		}
		if !info.IsDir() {
			results = append(results, photosv1.PhotoLibraryPathValidation_builder{
				Path:    new(p),
				Valid:   new(false),
				Message: new("path is not a directory"),
			}.Build())
			continue
		}
		entries, rerr := os.ReadDir(local)
		if rerr != nil {
			results = append(results, photosv1.PhotoLibraryPathValidation_builder{
				Path:    new(p),
				Valid:   new(false),
				Message: new("directory not readable: " + rerr.Error()),
			}.Build())
			continue
		}
		results = append(results, photosv1.PhotoLibraryPathValidation_builder{
			Path:        new(p),
			Valid:       new(true),
			Message:     new("readable directory"),
			SampleFiles: new(int32(len(entries))),
		}.Build())
	}
	var invalidPats []string
	for _, pat := range req.GetExclusionPatterns() {
		clean := strings.TrimSpace(pat)
		if clean == "" {
			continue
		}
		// Reject unclosed character classes [...] or trailing escape.
		if strings.HasSuffix(clean, `\`) {
			invalidPats = append(invalidPats, clean)
			continue
		}
		if _, err := filepath.Match(strings.ReplaceAll(clean, "**", "*"), "sample.jpg"); err != nil {
			invalidPats = append(invalidPats, clean)
		}
	}
	return photosv1.ValidatePhotoLibraryPathsResponse_builder{
		Results:         results,
		InvalidPatterns: invalidPats,
	}.Build(), nil
}

func photoSystemConfigToProto(cfg *core.PhotoSystemConfig) *photosv1.PhotoSystemConfig {
	return photosv1.PhotoSystemConfig_builder{
		ThumbnailSize:          new(int32(cfg.ThumbnailSize)),
		PreviewSize:            new(int32(cfg.PreviewSize)),
		FullsizeSize:           new(int32(cfg.FullsizeSize)),
		ImageQuality:           new(int32(cfg.ImageQuality)),
		ExtractRawEmbed:        new(cfg.ExtractRawEmbed),
		VideoCodec:             new(cfg.VideoCodec),
		VideoCrf:               new(int32(cfg.VideoCRF)),
		VideoMaxResolution:     new(int32(cfg.VideoMaxResolution)),
		VideoHwaccel:           new(cfg.VideoHWAccel),
		VideoToneMapping:       new(cfg.VideoToneMapping),
		MlClipModel:            new(cfg.MLClipModel),
		MlFaceModel:            new(cfg.MLFaceModel),
		MlOcrModel:             new(cfg.MLOcrModel),
		MlMinFaceScore:         new(cfg.MLMinFaceScore),
		MlMaxFaceDistance:      new(cfg.MLMaxFaceDistance),
		MlDefaultMinFaces:      new(int32(cfg.MLDefaultMinFaces)),
		MlClipMinScore:         new(cfg.MLClipMinScore),
		MlOcrMaxResolution:     new(int32(cfg.MLOcrMaxResolution)),
		MlModelTtlSeconds:      new(int32(cfg.MLModelTTLSeconds)),
		MlPreferHardwareEp:     new(cfg.MLPreferHardwareEP),
		TrashRetentionDays:     new(int32(cfg.TrashRetentionDays)),
		DefaultStorageTemplate: new(cfg.DefaultStorageTemplate),
		MapLightTileUrl:        new(cfg.MapLightTileURL),
		MapDarkTileUrl:         new(cfg.MapDarkTileURL),
	}.Build()
}

func photoQueueToProto(q photos.PhotoQueueSnapshot) *photosv1.PhotoQueueStatus {
	fails := make([]*photosv1.PhotoFailedJob, len(q.RecentFailures))
	for i, f := range q.RecentFailures {
		fails[i] = photosv1.PhotoFailedJob_builder{
			Id:           new(f.ID),
			Queue:        new(f.Queue),
			ItemId:       new(f.ItemID),
			ErrorMessage: new(f.ErrorMessage),
			FailedAt:     timestamppb.New(f.FailedAt),
		}.Build()
	}
	return photosv1.PhotoQueueStatus_builder{
		Name:           new(q.Name),
		Waiting:        new(int32(q.Waiting)),
		Active:         new(int32(q.Active)),
		Completed:      new(int32(q.Completed)),
		Failed:         new(int32(q.Failed)),
		Paused:         new(q.Paused),
		Concurrency:    new(int32(q.Concurrency)),
		RecentFailures: fails,
	}.Build()
}
