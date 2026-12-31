package store

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetedit"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetexif"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetocr"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoalbumasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoassetmetadata"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoembedding"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoface"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoperson"
	"github.com/mavioai/mavio/libs/store/internal/ent/photostack"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototag"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototagasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/predicate"
	"github.com/mavioai/mavio/libs/store/internal/ent/userdata"
)

// photoInChunk bounds every IN (...) query so 100,000+ photo libraries never
// hit SQLite's 32,766 or PostgreSQL's 65,535 bind-parameter limits.
const photoInChunk = 500

// photoWriteTx serializes photo write transactions on the Store and allocates
// a strictly monotonic sequence number inside the transaction boundary so
// concurrent commits cannot publish update_seq out of order.
func (s *Store) photoWriteTx(ctx context.Context, fn func(tx *Store, seq int64) error) error {
	if s.tx != nil {
		var seq int64
		if s.photoSeq != nil {
			seq = s.photoSeq.next()
		} else {
			seq = time.Now().UnixMicro()
		}
		return fn(s, seq)
	}
	if s.photoSeq != nil {
		s.photoSeq.mu.Lock()
		defer s.photoSeq.mu.Unlock()
	}
	return s.writeTx(ctx, func(tx *Store) error {
		var seq int64
		if tx.photoSeq != nil {
			seq = tx.photoSeq.next()
		} else {
			seq = time.Now().UnixMicro()
		}
		return fn(tx, seq)
	})
}

func (s *Store) fetchPhotoAssetsByIDs(ctx context.Context, ids []core.ID) ([]*ent.PhotoAsset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out := make([]*ent.PhotoAsset, 0, len(ids))
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.PhotoAsset.Query().Where(photoasset.IDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func (s *Store) fetchAssetExifsByIDs(ctx context.Context, ids []core.ID) (map[core.ID]*ent.AssetExif, error) {
	out := make(map[core.ID]*ent.AssetExif, len(ids))
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.AssetExif.Query().Where(assetexif.IDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, ex := range rows {
			out[ex.ID] = ex
		}
	}
	return out, nil
}

func (s *Store) fetchAssetEditsByItemIDs(ctx context.Context, ids []core.ID) (map[core.ID][]core.AssetEdit, error) {
	out := make(map[core.ID][]core.AssetEdit, len(ids))
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.AssetEdit.Query().
			Where(assetedit.ItemIDIn(chunk...)).
			Order(ent.Asc(assetedit.FieldSequence)).
			All(ctx)
		if err != nil {
			return nil, err
		}
		for _, ed := range rows {
			out[ed.ItemID] = append(out[ed.ItemID], toAssetEdit(ed))
		}
	}
	return out, nil
}

func (s *Store) fetchPhotoStacksByIDs(ctx context.Context, ids []core.ID) (map[core.ID]core.ID, error) {
	out := make(map[core.ID]core.ID, len(ids))
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.PhotoStack.Query().Where(photostack.IDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, st := range rows {
			out[st.ID] = st.PrimaryItemID
		}
	}
	return out, nil
}

func (s *Store) fetchFavoritesByItemIDs(ctx context.Context, viewerID core.ID, ids []core.ID) map[core.ID]bool {
	out := make(map[core.ID]bool)
	if viewerID.IsZero() || len(ids) == 0 {
		return out
	}
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.UserData.Query().Where(
			userdata.UserIDEQ(viewerID),
			userdata.ItemIDIn(chunk...),
			userdata.FavoriteEQ(true),
		).All(ctx)
		if err == nil {
			for _, ud := range rows {
				out[ud.ItemID] = true
			}
		}
	}
	return out
}

func (s *Store) fetchFacesByItemIDs(ctx context.Context, ids []core.ID) ([]*ent.PhotoFace, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []*ent.PhotoFace
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.PhotoFace.Query().Where(photoface.ItemIDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

// photoFaceVisibleAssetPred constrains a PhotoFace query to faces whose owning
// PhotoAsset is neither trashed nor hidden/locked in the Private Vault.
func photoFaceVisibleAssetPred() predicate.PhotoFace {
	return predicate.PhotoFace(func(s *entsql.Selector) {
		s.Where(entsql.ExprP(
			"EXISTS (SELECT 1 FROM photo_assets pa WHERE pa.item_id = " + s.C(photoface.FieldItemID) +
				" AND pa.trashed_at IS NULL AND pa.visibility NOT IN ('locked', 'hidden'))",
		))
	})
}

func (s *Store) fetchFacesByPersonIDs(ctx context.Context, ids []core.ID) ([]*ent.PhotoFace, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []*ent.PhotoFace
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := s.read.PhotoFace.Query().
			Where(photoface.PersonIDIn(chunk...), photoface.HiddenEQ(false), photoFaceVisibleAssetPred()).
			All(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
	}
	return out, nil
}

func matchesTextOrPinyin(haystack, queryLower string) bool {
	if haystack == "" || queryLower == "" {
		return false
	}
	if strings.Contains(strings.ToLower(haystack), queryLower) {
		return true
	}
	full, inits := pinyinKeys(haystack)
	if full == "" && inits == "" {
		return false
	}
	qClean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, queryLower)
	if qClean == "" {
		return false
	}
	return strings.Contains(full, qClean) || strings.Contains(inits, qClean)
}

func recordPhotoTombstone(ctx context.Context, tx *Store, ownerID core.ID, entity core.PhotoSyncEntity, entityID string, seq int64) error {
	_, err := tx.write.PhotoTombstone.Create().
		SetID(core.NewID()).
		SetSeq(seq).
		SetOwnerID(ownerID).
		SetEntity(string(entity)).
		SetEntityID(entityID).
		SetDeletedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

type photoAssetsRepo struct{ s *Store }

func (r photoAssetsRepo) Get(ctx context.Context, itemID core.ID) (core.PhotoAssetWithExif, error) {
	pa, err := r.s.read.PhotoAsset.Get(ctx, itemID)
	if err != nil {
		return core.PhotoAssetWithExif{}, mapErr(err, "get photo asset "+itemID.String())
	}
	res := core.PhotoAssetWithExif{Asset: toPhotoAsset(pa)}
	if ex, err := r.s.read.AssetExif.Get(ctx, itemID); err == nil {
		e := toAssetExif(ex)
		res.Exif = &e
	}
	edits, err := r.ListEdits(ctx, itemID)
	if err == nil {
		res.Edits = edits
	}
	return res, nil
}

func (r photoAssetsRepo) GetMany(ctx context.Context, itemIDs []core.ID) (map[core.ID]core.PhotoAssetWithExif, error) {
	out := make(map[core.ID]core.PhotoAssetWithExif, len(itemIDs))
	if len(itemIDs) == 0 {
		return out, nil
	}
	assets, err := r.s.fetchPhotoAssetsByIDs(ctx, itemIDs)
	if err != nil {
		return nil, mapErr(err, "get many photo assets")
	}
	exifs, err := r.s.fetchAssetExifsByIDs(ctx, itemIDs)
	if err != nil {
		return nil, mapErr(err, "get many asset exifs")
	}
	editsByID, err := r.s.fetchAssetEditsByItemIDs(ctx, itemIDs)
	if err != nil {
		return nil, mapErr(err, "get many asset edits")
	}
	for _, pa := range assets {
		var exPtr *core.AssetExif
		if ex := exifs[pa.ID]; ex != nil {
			e := toAssetExif(ex)
			exPtr = &e
		}
		out[pa.ID] = core.PhotoAssetWithExif{
			Asset: toPhotoAsset(pa),
			Exif:  exPtr,
			Edits: editsByID[pa.ID],
		}
	}
	return out, nil
}

func (r photoAssetsRepo) Upsert(ctx context.Context, a *core.PhotoAsset, ex *core.AssetExif) error {
	if err := a.Validate(); err != nil {
		return err
	}
	if a.Visibility == "" {
		a.Visibility = core.PhotoVisibilityTimeline
	}
	if a.TakenAt.IsZero() {
		a.TakenAt = time.Now().UTC()
	}
	if a.LocalTakenDate == 0 || a.TakenMonth == 0 {
		a.LocalTakenDate, a.TakenMonth = core.ComputeLocalDateFields(a.TakenAt, a.LocalOffsetMinutes)
	}
	if a.AspectRatio <= 0 && a.Width > 0 && a.Height > 0 {
		a.AspectRatio = float64(a.Width) / float64(a.Height)
	}
	if a.AspectRatio <= 0 {
		a.AspectRatio = 1.0
	}
	now := time.Now().UTC()
	a.UpdatedAt = now
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}

	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		a.UpdateSeq = seq
		exists, err := tx.write.PhotoAsset.Query().Where(photoasset.IDEQ(a.ItemID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "check photo asset")
		}
		if !exists {
			cr := tx.write.PhotoAsset.Create().
				SetID(a.ItemID).
				SetLibraryID(a.LibraryID).
				SetOwnerID(a.OwnerID).
				SetMediaType(string(a.MediaType)).
				SetOriginalFileName(a.OriginalFileName).
				SetTakenAt(a.TakenAt.UTC()).
				SetLocalOffsetMinutes(a.LocalOffsetMinutes).
				SetLocalTakenDate(a.LocalTakenDate).
				SetTakenMonth(a.TakenMonth).
				SetWidth(a.Width).
				SetHeight(a.Height).
				SetAspectRatio(a.AspectRatio).
				SetDurationMs(a.DurationMs).
				SetFileSize(a.FileSize).
				SetContentHash(a.ContentHash).
				SetPhash(int64(a.PHash)).
				SetThumbhash(a.Thumbhash).
				SetPalette(a.Palette).
				SetVisibility(string(a.Visibility)).
				SetNillableLivePhotoVideoID(a.LivePhotoVideoID).
				SetMotionOffset(a.MotionOffset).
				SetMotionLength(a.MotionLength).
				SetNillableStackID(a.StackID).
				SetNillableDuplicateGroupID(a.DuplicateGroupID).
				SetDeviceID(a.DeviceID).
				SetDeviceAssetID(a.DeviceAssetID).
				SetIsEdited(a.IsEdited).
				SetIsOffline(a.IsOffline).
				SetDismissedDuplicate(a.DismissedDuplicate).
				SetNillableTrashedAt(a.TrashedAt).
				SetUpdateSeq(seq).
				SetCreatedAt(a.CreatedAt.UTC()).
				SetUpdatedAt(now)
			if _, err := cr.Save(ctx); err != nil {
				return mapErr(err, "create photo asset")
			}
		} else {
			up := tx.write.PhotoAsset.UpdateOneID(a.ItemID).
				SetLibraryID(a.LibraryID).
				SetOwnerID(a.OwnerID).
				SetMediaType(string(a.MediaType)).
				SetOriginalFileName(a.OriginalFileName).
				SetTakenAt(a.TakenAt.UTC()).
				SetLocalOffsetMinutes(a.LocalOffsetMinutes).
				SetLocalTakenDate(a.LocalTakenDate).
				SetTakenMonth(a.TakenMonth).
				SetWidth(a.Width).
				SetHeight(a.Height).
				SetAspectRatio(a.AspectRatio).
				SetDurationMs(a.DurationMs).
				SetFileSize(a.FileSize).
				SetContentHash(a.ContentHash).
				SetPhash(int64(a.PHash)).
				SetThumbhash(a.Thumbhash).
				SetPalette(a.Palette).
				SetVisibility(string(a.Visibility)).
				SetMotionOffset(a.MotionOffset).
				SetMotionLength(a.MotionLength).
				SetDeviceID(a.DeviceID).
				SetDeviceAssetID(a.DeviceAssetID).
				SetIsEdited(a.IsEdited).
				SetIsOffline(a.IsOffline).
				SetDismissedDuplicate(a.DismissedDuplicate).
				SetUpdateSeq(seq).
				SetUpdatedAt(now)
			if a.LivePhotoVideoID != nil {
				up.SetLivePhotoVideoID(*a.LivePhotoVideoID)
			} else {
				up.ClearLivePhotoVideoID()
			}
			if a.StackID != nil {
				up.SetStackID(*a.StackID)
			} else {
				up.ClearStackID()
			}
			if a.DuplicateGroupID != nil {
				up.SetDuplicateGroupID(*a.DuplicateGroupID)
			} else {
				up.ClearDuplicateGroupID()
			}
			if a.TrashedAt != nil {
				up.SetTrashedAt(a.TrashedAt.UTC())
			} else {
				up.ClearTrashedAt()
			}
			if _, err := up.Save(ctx); err != nil {
				return mapErr(err, "update photo asset")
			}
		}

		if ex != nil {
			ex.ItemID = a.ItemID
			ex.UpdateSeq = seq
			ex.UpdatedAt = now
			exExists, err := tx.write.AssetExif.Query().Where(assetexif.IDEQ(a.ItemID)).Exist(ctx)
			if err != nil {
				return mapErr(err, "check asset exif")
			}
			if !exExists {
				_, err = tx.write.AssetExif.Create().
					SetID(a.ItemID).
					SetMake(ex.Make).
					SetModel(ex.Model).
					SetLensModel(ex.LensModel).
					SetNillableFocalLength(ex.FocalLength).
					SetNillableFNumber(ex.FNumber).
					SetExposureTime(ex.ExposureTime).
					SetNillableIso(ex.ISO).
					SetOrientation(ex.Orientation).
					SetColorspace(ex.Colorspace).
					SetIsHdr(ex.IsHDR).
					SetProjectionType(ex.ProjectionType).
					SetTimeZone(ex.TimeZone).
					SetNillableFps(ex.FPS).
					SetNillableBitsPerSample(ex.BitsPerSample).
					SetProfileDescription(ex.ProfileDescription).
					SetNillableLatitude(ex.Latitude).
					SetNillableLongitude(ex.Longitude).
					SetGeohash(ex.Geohash).
					SetCountry(ex.Country).
					SetState(ex.State).
					SetCity(ex.City).
					SetLivePhotoCid(ex.LivePhotoCID).
					SetAutoStackID(ex.AutoStackID).
					SetDescription(ex.Description).
					SetNillableRating(ex.Rating).
					SetTags(ex.Tags).
					SetLockedFields(ex.LockedFields).
					SetUpdateSeq(seq).
					SetUpdatedAt(now).
					Save(ctx)
			} else {
				up := tx.write.AssetExif.UpdateOneID(a.ItemID).
					SetMake(ex.Make).
					SetModel(ex.Model).
					SetLensModel(ex.LensModel).
					SetExposureTime(ex.ExposureTime).
					SetOrientation(ex.Orientation).
					SetColorspace(ex.Colorspace).
					SetIsHdr(ex.IsHDR).
					SetProjectionType(ex.ProjectionType).
					SetTimeZone(ex.TimeZone).
					SetProfileDescription(ex.ProfileDescription).
					SetGeohash(ex.Geohash).
					SetCountry(ex.Country).
					SetState(ex.State).
					SetCity(ex.City).
					SetLivePhotoCid(ex.LivePhotoCID).
					SetAutoStackID(ex.AutoStackID).
					SetDescription(ex.Description).
					SetTags(ex.Tags).
					SetLockedFields(ex.LockedFields).
					SetUpdateSeq(seq).
					SetUpdatedAt(now)
				if ex.FocalLength != nil {
					up.SetFocalLength(*ex.FocalLength)
				}
				if ex.FNumber != nil {
					up.SetFNumber(*ex.FNumber)
				}
				if ex.ISO != nil {
					up.SetIso(*ex.ISO)
				}
				if ex.Latitude != nil {
					up.SetLatitude(*ex.Latitude)
				}
				if ex.Longitude != nil {
					up.SetLongitude(*ex.Longitude)
				}
				if ex.Rating != nil {
					up.SetRating(*ex.Rating)
				}
				if ex.FPS != nil {
					up.SetFps(*ex.FPS)
				}
				if ex.BitsPerSample != nil {
					up.SetBitsPerSample(*ex.BitsPerSample)
				}
				_, err = up.Save(ctx)
			}
			if err != nil {
				return mapErr(err, "upsert asset exif")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) CheckHashes(ctx context.Context, ownerID core.ID, libraryID *core.ID, hashes [][]byte) (map[string]core.ID, error) {
	out := make(map[string]core.ID)
	if len(hashes) == 0 {
		return out, nil
	}
	want := make(map[string]bool, len(hashes))
	for _, h := range hashes {
		if len(h) > 0 {
			want[hex.EncodeToString(h)] = true
		}
	}
	q := r.s.read.PhotoAsset.Query().Where(
		photoasset.OwnerIDEQ(ownerID),
		photoasset.TrashedAtIsNil(),
	)
	if libraryID != nil && !libraryID.IsZero() {
		q = q.Where(photoasset.LibraryIDEQ(*libraryID))
	}
	rows, err := q.Select(photoasset.FieldID, photoasset.FieldContentHash).All(ctx)
	if err != nil {
		return nil, mapErr(err, "check photo hashes")
	}
	for _, row := range rows {
		if len(row.ContentHash) == 0 {
			continue
		}
		hx := hex.EncodeToString(row.ContentHash)
		if want[hx] {
			out[hx] = row.ID
		}
	}
	return out, nil
}

func (r photoAssetsRepo) FindByLivePhotoCID(ctx context.Context, libraryID core.ID, cid string, mediaType core.PhotoMediaType) (*core.PhotoAsset, error) {
	if cid == "" {
		return nil, nil
	}
	exRows, err := r.s.read.AssetExif.Query().Where(assetexif.LivePhotoCidEQ(cid)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "find live photo cid")
	}
	if len(exRows) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(exRows))
	for i, ex := range exRows {
		ids[i] = ex.ID
	}
	pa, err := r.s.read.PhotoAsset.Query().Where(
		photoasset.IDIn(ids...),
		photoasset.LibraryIDEQ(libraryID),
		photoasset.MediaTypeEQ(string(mediaType)),
	).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, mapErr(err, "find live photo sibling")
	}
	res := toPhotoAsset(pa)
	return &res, nil
}

func (r photoAssetsRepo) FindLivePhotoFallback(ctx context.Context, libraryID core.ID, stem string, mediaType core.PhotoMediaType, takenAt time.Time) (*core.PhotoAsset, error) {
	if stem == "" {
		return nil, nil
	}
	wantStem := strings.ToLower(stem)
	lo := takenAt.UTC().Add(-3 * time.Second)
	hi := takenAt.UTC().Add(3 * time.Second)
	q := r.s.read.PhotoAsset.Query().Where(
		photoasset.LibraryIDEQ(libraryID),
		photoasset.MediaTypeEQ(string(mediaType)),
		photoasset.TakenAtGTE(lo),
		photoasset.TakenAtLTE(hi),
		photoasset.TrashedAtIsNil(),
	)
	if mediaType == core.PhotoMediaVideo {
		q = q.Where(photoasset.DurationMsLTE(6000))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, mapErr(err, "find live photo fallback")
	}
	for _, row := range rows {
		ext := path.Ext(row.OriginalFileName)
		rowStem := strings.ToLower(strings.TrimSuffix(row.OriginalFileName, ext))
		if rowStem == wantStem {
			res := toPhotoAsset(row)
			return &res, nil
		}
	}
	return nil, nil
}

func (r photoAssetsRepo) FindAutoStackSiblings(ctx context.Context, ownerID, libraryID core.ID, autoStackID string) ([]core.PhotoAsset, error) {
	if autoStackID == "" {
		return nil, nil
	}
	exRows, err := r.s.read.AssetExif.Query().Where(assetexif.AutoStackIDEQ(autoStackID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "find auto stack exifs")
	}
	if len(exRows) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(exRows))
	for i, ex := range exRows {
		ids[i] = ex.ID
	}
	var out []core.PhotoAsset
	for chunk := range slices.Chunk(ids, photoInChunk) {
		rows, err := r.s.read.PhotoAsset.Query().Where(
			photoasset.IDIn(chunk...),
			photoasset.OwnerIDEQ(ownerID),
			photoasset.LibraryIDEQ(libraryID),
			photoasset.TrashedAtIsNil(),
		).Order(ent.Asc(photoasset.FieldTakenAt)).All(ctx)
		if err != nil {
			return nil, mapErr(err, "find auto stack siblings")
		}
		for _, row := range rows {
			out = append(out, toPhotoAsset(row))
		}
	}
	return out, nil
}

func (r photoAssetsRepo) UpdateMeta(ctx context.Context, itemIDs []core.ID, patch core.PhotoMetaPatch) error {
	if len(itemIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for _, id := range itemIDs {
			pa, err := tx.write.PhotoAsset.Get(ctx, id)
			if err != nil {
				if ent.IsNotFound(err) {
					continue
				}
				return mapErr(err, "get photo asset for meta update")
			}
			up := tx.write.PhotoAsset.UpdateOneID(id).SetUpdateSeq(seq).SetUpdatedAt(now)
			taken := pa.TakenAt
			off := pa.LocalOffsetMinutes
			dateChanged := false
			if patch.TakenAt != nil {
				taken = patch.TakenAt.UTC()
				up.SetTakenAt(taken)
				dateChanged = true
			}
			if patch.LocalOffsetMinutes != nil {
				off = *patch.LocalOffsetMinutes
				up.SetLocalOffsetMinutes(off)
				dateChanged = true
			}
			if dateChanged {
				d, m := core.ComputeLocalDateFields(taken, off)
				up.SetLocalTakenDate(d).SetTakenMonth(m)
			}
			if patch.Width != nil && patch.Height != nil && *patch.Width > 0 && *patch.Height > 0 {
				up.SetWidth(*patch.Width).
					SetHeight(*patch.Height).
					SetAspectRatio(float64(*patch.Width) / float64(*patch.Height))
			}
			if patch.Visibility != nil {
				up.SetVisibility(string(*patch.Visibility))
			}
			if patch.LivePhotoVideoID != nil {
				up.SetLivePhotoVideoID(*patch.LivePhotoVideoID)
			} else if patch.ClearLivePhoto {
				up.ClearLivePhotoVideoID()
			}
			if patch.IsOffline != nil {
				up.SetIsOffline(*patch.IsOffline)
			}
			if patch.DismissedDuplicate != nil {
				up.SetDismissedDuplicate(*patch.DismissedDuplicate)
			}
			if _, err := up.Save(ctx); err != nil {
				return mapErr(err, "update photo asset meta")
			}

			needExif := patch.Description != nil || patch.Rating != nil ||
				patch.Latitude != nil || patch.Longitude != nil ||
				patch.Geohash != nil || patch.Country != nil || patch.State != nil || patch.City != nil ||
				patch.TimeZone != nil || patch.SetTags || len(patch.LockFields) > 0
			if needExif {
				existingEx, err := tx.write.AssetExif.Get(ctx, id)
				if err != nil && !ent.IsNotFound(err) {
					return mapErr(err, "check exif for update")
				}
				if existingEx == nil {
					existingEx, err = tx.write.AssetExif.Create().SetID(id).SetUpdateSeq(seq).SetUpdatedAt(now).Save(ctx)
					if err != nil {
						return mapErr(err, "create exif for update")
					}
				}
				eu := tx.write.AssetExif.UpdateOneID(id).SetUpdateSeq(seq).SetUpdatedAt(now)
				if patch.Description != nil {
					eu.SetDescription(*patch.Description)
				}
				if patch.Rating != nil {
					eu.SetRating(*patch.Rating)
				}
				if patch.Latitude != nil {
					eu.SetLatitude(*patch.Latitude)
				}
				if patch.Longitude != nil {
					eu.SetLongitude(*patch.Longitude)
				}
				if patch.Geohash != nil {
					eu.SetGeohash(*patch.Geohash)
				}
				if patch.Country != nil {
					eu.SetCountry(*patch.Country)
				}
				if patch.State != nil {
					eu.SetState(*patch.State)
				}
				if patch.City != nil {
					eu.SetCity(*patch.City)
				}
				if patch.TimeZone != nil {
					eu.SetTimeZone(*patch.TimeZone)
				}
				if patch.SetTags {
					eu.SetTags(patch.Tags)
				}
				if len(patch.LockFields) > 0 {
					merged := slices.Clone(existingEx.LockedFields)
					for _, lf := range patch.LockFields {
						if lf != "" && !slices.Contains(merged, lf) {
							merged = append(merged, lf)
						}
					}
					eu.SetLockedFields(merged)
				}
				if _, err := eu.Save(ctx); err != nil {
					return mapErr(err, "update asset exif")
				}
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) SetEdits(ctx context.Context, itemID core.ID, edits []core.AssetEdit) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		if _, err := tx.write.AssetEdit.Delete().Where(assetedit.ItemIDEQ(itemID)).Exec(ctx); err != nil {
			return mapErr(err, "clear asset edits")
		}
		for i, e := range edits {
			id := e.ID
			if id.IsZero() {
				id = core.NewID()
			}
			_, err := tx.write.AssetEdit.Create().
				SetID(id).
				SetItemID(itemID).
				SetSequence(i).
				SetAction(string(e.Action)).
				SetCropX(e.CropX).
				SetCropY(e.CropY).
				SetCropW(e.CropW).
				SetCropH(e.CropH).
				SetAngle(e.Angle).
				SetAxis(string(e.Axis)).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx)
			if err != nil {
				return mapErr(err, "insert asset edit")
			}
		}
		_, err := tx.write.PhotoAsset.UpdateOneID(itemID).
			SetIsEdited(len(edits) > 0).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "mark asset edited")
	})
}

func (r photoAssetsRepo) ListEdits(ctx context.Context, itemID core.ID) ([]core.AssetEdit, error) {
	rows, err := r.s.read.AssetEdit.Query().
		Where(assetedit.ItemIDEQ(itemID)).
		Order(ent.Asc(assetedit.FieldSequence)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list asset edits")
	}
	out := make([]core.AssetEdit, len(rows))
	for i, row := range rows {
		out[i] = toAssetEdit(row)
	}
	return out, nil
}

func (r photoAssetsRepo) SetTrashed(ctx context.Context, itemIDs []core.ID, trashedAt *time.Time) error {
	if len(itemIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			up := tx.write.PhotoAsset.Update().Where(photoasset.IDIn(chunk...)).SetUpdateSeq(seq).SetUpdatedAt(now)
			if trashedAt != nil {
				up.SetTrashedAt(trashedAt.UTC())
			} else {
				up.ClearTrashedAt()
			}
			if _, err := up.Save(ctx); err != nil {
				return mapErr(err, "set trashed photo assets")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) ListExpiredTrashed(ctx context.Context, before time.Time) ([]core.PhotoAsset, error) {
	rows, err := r.s.read.PhotoAsset.Query().
		Where(photoasset.TrashedAtLT(before.UTC())).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list expired trashed photos")
	}
	out := make([]core.PhotoAsset, len(rows))
	for i, row := range rows {
		out[i] = toPhotoAsset(row)
	}
	return out, nil
}

func (r photoAssetsRepo) PurgeTrashedBefore(ctx context.Context, before time.Time) ([]core.ID, error) {
	rows, err := r.s.read.PhotoAsset.Query().
		Where(photoasset.TrashedAtLT(before.UTC())).
		Select(photoasset.FieldID).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "find expired trashed photos")
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if err := r.Delete(ctx, ids...); err != nil {
		return nil, err
	}
	return ids, nil
}

func (r photoAssetsRepo) Delete(ctx context.Context, itemIDs ...core.ID) error {
	if len(itemIDs) == 0 {
		return nil
	}
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			existing, err := tx.write.PhotoAsset.Query().Where(photoasset.IDIn(chunk...)).All(ctx)
			if err != nil {
				return mapErr(err, "load deleting photo assets")
			}
			for _, pa := range existing {
				if err := recordPhotoTombstone(ctx, tx, pa.OwnerID, core.PhotoSyncAssets, pa.ID.String(), seq); err != nil {
					return mapErr(err, "record asset tombstone")
				}
			}
			_, _ = tx.write.AssetExif.Delete().Where(assetexif.IDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.AssetEdit.Delete().Where(assetedit.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.PhotoAlbumAsset.Delete().Where(photoalbumasset.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.PhotoFace.Delete().Where(photoface.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.AssetOcr.Delete().Where(assetocr.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.PhotoEmbedding.Delete().Where(photoembedding.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.PhotoTagAsset.Delete().Where(phototagasset.ItemIDIn(chunk...)).Exec(ctx)
			_, _ = tx.write.PhotoAssetMetadata.Delete().Where(photoassetmetadata.ItemIDIn(chunk...)).Exec(ctx)
			if _, err := tx.write.PhotoAsset.Delete().Where(photoasset.IDIn(chunk...)).Exec(ctx); err != nil {
				return mapErr(err, "delete photo assets")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) basePhotoQuery(q core.TimeBucketQuery) *ent.PhotoAssetQuery {
	pq := r.s.read.PhotoAsset.Query()
	if len(q.OwnerIDs) > 0 {
		pq = pq.Where(photoasset.OwnerIDIn(q.OwnerIDs...))
	}
	if len(q.LibraryIDs) > 0 {
		pq = pq.Where(photoasset.LibraryIDIn(q.LibraryIDs...))
	}
	if q.TakenMonth != nil && *q.TakenMonth > 0 {
		pq = pq.Where(photoasset.TakenMonthEQ(*q.TakenMonth))
	}
	if q.TakenAfter != nil {
		pq = pq.Where(photoasset.TakenAtGTE(q.TakenAfter.UTC()))
	}
	if q.TakenBefore != nil {
		pq = pq.Where(photoasset.TakenAtLTE(q.TakenBefore.UTC()))
	}
	if q.MediaType != "" {
		pq = pq.Where(photoasset.MediaTypeEQ(string(q.MediaType)))
	}
	if q.Trashed {
		pq = pq.Where(photoasset.TrashedAtNotNil())
	} else {
		pq = pq.Where(photoasset.TrashedAtIsNil())
		vis := q.Visibility
		if vis == "" {
			vis = core.PhotoVisibilityTimeline
		}
		pq = pq.Where(photoasset.VisibilityEQ(string(vis)))
	}
	if q.HasBBox {
		pq = pq.Where(predicate.PhotoAsset(func(s *entsql.Selector) {
			s.Where(entsql.P(func(b *entsql.Builder) {
				b.WriteString("EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = ").
					WriteString(s.C(photoasset.FieldID)).
					WriteString(" AND ae.latitude IS NOT NULL AND ae.longitude IS NOT NULL AND ae.latitude >= ").
					Arg(q.South).
					WriteString(" AND ae.latitude <= ").
					Arg(q.North)
				if q.West <= q.East {
					b.WriteString(" AND ae.longitude >= ").Arg(q.West).
						WriteString(" AND ae.longitude <= ").Arg(q.East)
				} else {
					// Antimeridian-crossing viewport (e.g. West=170°, East=-170°).
					b.WriteString(" AND (ae.longitude >= ").Arg(q.West).
						WriteString(" OR ae.longitude <= ").Arg(q.East).WriteString(")")
				}
				b.WriteString(")")
			}))
		}))
	}
	return pq
}

func (r photoAssetsRepo) filterAssets(ctx context.Context, q core.TimeBucketQuery, viewerID core.ID, extraPreds ...predicate.PhotoAsset) ([]*ent.PhotoAsset, map[core.ID]*ent.AssetExif, map[core.ID]bool, map[core.ID]int, map[core.ID]core.ID, error) {
	pq := r.basePhotoQuery(q)
	for _, pred := range extraPreds {
		if pred != nil {
			pq = pq.Where(pred)
		}
	}

	// Constrain by album or person without unbounded IN (...) lists.
	var restrictSet map[core.ID]bool
	if q.AlbumID != nil && !q.AlbumID.IsZero() {
		links, err := r.s.read.PhotoAlbumAsset.Query().Where(photoalbumasset.AlbumIDEQ(*q.AlbumID)).All(ctx)
		if err != nil {
			return nil, nil, nil, nil, nil, mapErr(err, "list album items for timeline")
		}
		if len(links) == 0 {
			return nil, nil, nil, nil, nil, nil
		}
		restrictSet = make(map[core.ID]bool, len(links))
		ids := make([]core.ID, len(links))
		for i, l := range links {
			restrictSet[l.ItemID] = true
			ids[i] = l.ItemID
		}
		if len(ids) <= photoInChunk {
			pq = pq.Where(photoasset.IDIn(ids...))
			restrictSet = nil
		}
	}
	if q.PersonID != nil && !q.PersonID.IsZero() {
		faces, err := r.s.read.PhotoFace.Query().Where(
			photoface.PersonIDEQ(*q.PersonID),
			photoface.HiddenEQ(false),
		).All(ctx)
		if err != nil {
			return nil, nil, nil, nil, nil, mapErr(err, "list person faces for timeline")
		}
		if len(faces) == 0 {
			return nil, nil, nil, nil, nil, nil
		}
		personSet := make(map[core.ID]bool, len(faces))
		ids := make([]core.ID, 0, len(faces))
		for _, f := range faces {
			if !personSet[f.ItemID] {
				personSet[f.ItemID] = true
				ids = append(ids, f.ItemID)
			}
		}
		if restrictSet != nil {
			for id := range restrictSet {
				if !personSet[id] {
					delete(restrictSet, id)
				}
			}
		} else if len(ids) <= photoInChunk {
			pq = pq.Where(photoasset.IDIn(ids...))
		} else {
			restrictSet = personSet
		}
	}

	if q.OrderAsc {
		pq = pq.Order(ent.Asc(photoasset.FieldTakenMonth), ent.Asc(photoasset.FieldLocalTakenDate), ent.Asc(photoasset.FieldTakenAt), ent.Asc(photoasset.FieldID))
	} else {
		pq = pq.Order(ent.Desc(photoasset.FieldTakenMonth), ent.Desc(photoasset.FieldLocalTakenDate), ent.Desc(photoasset.FieldTakenAt), ent.Desc(photoasset.FieldID))
	}

	rows, err := pq.All(ctx)
	if err != nil {
		return nil, nil, nil, nil, nil, mapErr(err, "query photo timeline")
	}
	if restrictSet != nil {
		kept := rows[:0]
		for _, row := range rows {
			if restrictSet[row.ID] {
				kept = append(kept, row)
			}
		}
		rows = kept
	}
	if len(rows) == 0 {
		return nil, nil, nil, nil, nil, nil
	}

	ids := make([]core.ID, len(rows))
	stackCounts := make(map[core.ID]int)
	stackIDs := make([]core.ID, 0)
	for i, row := range rows {
		ids[i] = row.ID
		if row.StackID != nil {
			if stackCounts[*row.StackID] == 0 {
				stackIDs = append(stackIDs, *row.StackID)
			}
			stackCounts[*row.StackID]++
		}
	}

	stackPrimary, _ := r.s.fetchPhotoStacksByIDs(ctx, stackIDs)
	favMap := r.s.fetchFavoritesByItemIDs(ctx, viewerID, ids)
	exifMap, err := r.s.fetchAssetExifsByIDs(ctx, ids)
	if err != nil {
		return nil, nil, nil, nil, nil, mapErr(err, "load exifs for timeline")
	}

	filtered := make([]*ent.PhotoAsset, 0, len(rows))
	for _, row := range rows {
		if q.WithStacks && row.StackID != nil {
			if prim, ok := stackPrimary[*row.StackID]; ok && prim != row.ID {
				continue
			}
		}
		if q.Favorite != nil && favMap[row.ID] != *q.Favorite {
			continue
		}
		if q.HasBBox {
			ex := exifMap[row.ID]
			if ex == nil || ex.Latitude == nil || ex.Longitude == nil {
				continue
			}
			lat, lon := *ex.Latitude, *ex.Longitude
			lonOK := lon >= q.West && lon <= q.East
			if q.West > q.East {
				lonOK = lon >= q.West || lon <= q.East
			}
			if lat < q.South || lat > q.North || !lonOK {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	return filtered, exifMap, favMap, stackCounts, stackPrimary, nil
}

func (r photoAssetsRepo) GetTimeBuckets(ctx context.Context, q core.TimeBucketQuery, viewerID core.ID) ([]core.TimeBucketSummary, error) {
	// Fast SQL GROUP BY path when no in-memory join filters are active.
	if !q.HasBBox && q.Favorite == nil && !q.WithStacks && q.AlbumID == nil && q.PersonID == nil {
		var rows []struct {
			Month int `sql:"taken_month"`
			Count int `sql:"asset_count"`
		}
		err := r.basePhotoQuery(q).Modify(func(s *entsql.Selector) {
			m := s.C(photoasset.FieldTakenMonth)
			s.Select(m, entsql.As(entsql.Count("*"), "asset_count")).GroupBy(m)
			if q.OrderAsc {
				s.OrderBy(entsql.Asc(m))
			} else {
				s.OrderBy(entsql.Desc(m))
			}
		}).Scan(ctx, &rows)
		if err != nil {
			return nil, mapErr(err, "aggregate photo time buckets")
		}
		out := make([]core.TimeBucketSummary, len(rows))
		for i, row := range rows {
			out[i] = core.TimeBucketSummary{Month: row.Month, Count: row.Count}
		}
		return out, nil
	}

	rows, _, _, _, _, err := r.filterAssets(ctx, q, viewerID)
	if err != nil {
		return nil, err
	}
	counts := make(map[int]int)
	months := make([]int, 0)
	for _, row := range rows {
		if counts[row.TakenMonth] == 0 {
			months = append(months, row.TakenMonth)
		}
		counts[row.TakenMonth]++
	}
	slices.Sort(months)
	if !q.OrderAsc {
		slices.Reverse(months)
	}
	out := make([]core.TimeBucketSummary, len(months))
	for i, m := range months {
		out[i] = core.TimeBucketSummary{Month: m, Count: counts[m]}
	}
	return out, nil
}

func (r photoAssetsRepo) GetTimeBucket(ctx context.Context, month int, q core.TimeBucketQuery, viewerID core.ID) (core.TimeBucketAssets, error) {
	// Push TakenMonth directly to SQL WHERE so we only read one month's rows.
	q.TakenMonth = &month
	rows, exifMap, favMap, stackCounts, _, err := r.filterAssets(ctx, q, viewerID)
	if err != nil {
		return core.TimeBucketAssets{}, err
	}
	res := core.TimeBucketAssets{Month: month}
	for _, row := range rows {
		if row.TakenMonth != month {
			continue
		}
		ex := exifMap[row.ID]
		var flags uint32
		if row.MediaType == string(core.PhotoMediaVideo) {
			flags |= core.PhotoFlagVideo
		}
		if favMap[row.ID] {
			flags |= core.PhotoFlagFavorite
		}
		if row.LivePhotoVideoID != nil {
			flags |= core.PhotoFlagLivePhoto
		}
		if row.MotionLength > 0 {
			flags |= core.PhotoFlagMotionPhoto
		}
		if ex != nil && ex.IsHdr {
			flags |= core.PhotoFlagHDR
		}
		if ex != nil && ex.ProjectionType != "" {
			flags |= core.PhotoFlag360
		}
		if row.IsEdited {
			flags |= core.PhotoFlagEdited
		}
		if row.StackID != nil && stackCounts[*row.StackID] > 1 {
			flags |= core.PhotoFlagStacked
		}
		if row.TrashedAt != nil {
			flags |= core.PhotoFlagTrashed
		}

		res.ItemIDs = append(res.ItemIDs, row.ID)
		res.OwnerIDs = append(res.OwnerIDs, row.OwnerID)
		res.Ratios = append(res.Ratios, float32(row.AspectRatio))
		res.Thumbhashes = append(res.Thumbhashes, row.Thumbhash)
		res.LocalTakenUnix = append(res.LocalTakenUnix, row.TakenAt.UTC().Unix())
		res.LocalOffsetMinutes = append(res.LocalOffsetMinutes, int32(row.LocalOffsetMinutes))
		res.Flags = append(res.Flags, flags)
		res.DurationMs = append(res.DurationMs, int32(row.DurationMs))
		if row.StackID != nil {
			res.StackIDs = append(res.StackIDs, *row.StackID)
			res.StackCounts = append(res.StackCounts, int32(stackCounts[*row.StackID]))
		} else {
			res.StackIDs = append(res.StackIDs, core.NilID)
			res.StackCounts = append(res.StackCounts, 0)
		}
		if row.LivePhotoVideoID != nil {
			res.LivePhotoVideoIDs = append(res.LivePhotoVideoIDs, *row.LivePhotoVideoID)
		} else {
			res.LivePhotoVideoIDs = append(res.LivePhotoVideoIDs, core.NilID)
		}
		if ex != nil {
			res.Cities = append(res.Cities, ex.City)
			res.Countries = append(res.Countries, ex.Country)
			if ex.Latitude != nil && ex.Longitude != nil {
				res.Latitudes = append(res.Latitudes, *ex.Latitude)
				res.Longitudes = append(res.Longitudes, *ex.Longitude)
				res.HasCoords = append(res.HasCoords, true)
			} else {
				res.Latitudes = append(res.Latitudes, 0)
				res.Longitudes = append(res.Longitudes, 0)
				res.HasCoords = append(res.HasCoords, false)
			}
		} else {
			res.Cities = append(res.Cities, "")
			res.Countries = append(res.Countries, "")
			res.Latitudes = append(res.Latitudes, 0)
			res.Longitudes = append(res.Longitudes, 0)
			res.HasCoords = append(res.HasCoords, false)
		}
	}
	return res, nil
}

func (r photoAssetsRepo) GetMapClusters(ctx context.Context, q core.MapClusterQuery, viewerID core.ID) ([]core.MapCluster, error) {
	prec := q.Precision
	if prec < 1 {
		prec = 4
	}
	if prec > 8 {
		prec = 8
	}
	tbq := core.TimeBucketQuery{
		OwnerIDs:    q.OwnerIDs,
		LibraryIDs:  q.LibraryIDs,
		TakenAfter:  q.After,
		TakenBefore: q.Before,
		Favorite:    q.Favorite,
		HasBBox:     q.West != 0 || q.East != 0 || q.South != 0 || q.North != 0,
		West:        q.West,
		South:       q.South,
		East:        q.East,
		North:       q.North,
	}
	// Always filter to geotagged assets at the SQL level so non-GPS assets never enter Go memory.
	geoPred := predicate.PhotoAsset(func(s *entsql.Selector) {
		s.Where(entsql.ExprP(
			"EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = " + s.C(photoasset.FieldID) +
				" AND ae.latitude IS NOT NULL AND ae.longitude IS NOT NULL AND ae.geohash <> '')",
		))
	})
	rows, exifMap, _, _, _, err := r.filterAssets(ctx, tbq, viewerID, geoPred)
	if err != nil {
		return nil, err
	}
	if exifMap == nil {
		exifMap = make(map[core.ID]*ent.AssetExif)
	}
	seenIDs := make(map[core.ID]bool, len(rows))
	for _, r0 := range rows {
		seenIDs[r0.ID] = true
	}
	// G-04 & P0-01: Optionally merge ONLY the caller's own archived assets
	// (never partner archived assets!) when IncludeArchived is requested.
	if q.IncludeArchived && !viewerID.IsZero() {
		archTBQ := tbq
		archTBQ.OwnerIDs = []core.ID{viewerID}
		archTBQ.Visibility = core.PhotoVisibilityArchive
		if aRows, aExif, _, _, _, aerr := r.filterAssets(ctx, archTBQ, viewerID, geoPred); aerr == nil {
			for _, ar := range aRows {
				if !seenIDs[ar.ID] {
					seenIDs[ar.ID] = true
					rows = append(rows, ar)
				}
			}
			for id, ex := range aExif {
				if exifMap[id] == nil {
					exifMap[id] = ex
				}
			}
		}
	}
	// G-04: Optionally merge geotagged assets from shared albums (ExtraItemIDs).
	if len(q.ExtraItemIDs) > 0 {
		var missing []core.ID
		for _, id := range q.ExtraItemIDs {
			if !seenIDs[id] {
				missing = append(missing, id)
			}
		}
		if len(missing) > 0 {
			for chunk := range slices.Chunk(missing, photoInChunk) {
				extraRows, eerr := r.s.read.PhotoAsset.Query().Where(
					photoasset.IDIn(chunk...),
					photoasset.TrashedAtIsNil(),
					photoasset.VisibilityNotIn(string(core.PhotoVisibilityLocked), string(core.PhotoVisibilityHidden)),
					geoPred,
				).All(ctx)
				if eerr != nil || len(extraRows) == 0 {
					continue
				}
				eIDs := make([]core.ID, len(extraRows))
				for i, er := range extraRows {
					eIDs[i] = er.ID
				}
				eExifs, _ := r.s.read.AssetExif.Query().Where(assetexif.IDIn(eIDs...)).All(ctx)
				for _, ex := range eExifs {
					exifMap[ex.ID] = ex
				}
				for _, er := range extraRows {
					if seenIDs[er.ID] {
						continue
					}
					if tbq.HasBBox {
						ex := exifMap[er.ID]
						if ex == nil || ex.Latitude == nil || ex.Longitude == nil {
							continue
						}
						lat, lon := *ex.Latitude, *ex.Longitude
						lonOK := lon >= tbq.West && lon <= tbq.East
						if tbq.West > tbq.East {
							lonOK = lon >= tbq.West || lon <= tbq.East
						}
						if lat < tbq.South || lat > tbq.North || !lonOK {
							continue
						}
					}
					seenIDs[er.ID] = true
					rows = append(rows, er)
				}
			}
		}
	}
	type acc struct {
		latSum, lonSum float64
		count          int
		cover          *ent.PhotoAsset
		city, country  string
	}
	groups := make(map[string]*acc)
	for _, row := range rows {
		if q.After != nil && row.TakenAt.Before(*q.After) {
			continue
		}
		if q.Before != nil && row.TakenAt.After(*q.Before) {
			continue
		}
		ex := exifMap[row.ID]
		if ex == nil || ex.Latitude == nil || ex.Longitude == nil || ex.Geohash == "" {
			continue
		}
		key := ex.Geohash
		if len(key) > prec {
			key = key[:prec]
		}
		g := groups[key]
		if g == nil {
			g = &acc{cover: row, city: ex.City, country: ex.Country}
			groups[key] = g
		}
		g.latSum += *ex.Latitude
		g.lonSum += *ex.Longitude
		g.count++
	}
	out := make([]core.MapCluster, 0, len(groups))
	for gh, g := range groups {
		out = append(out, core.MapCluster{
			Geohash:     gh,
			Latitude:    g.latSum / float64(g.count),
			Longitude:   g.lonSum / float64(g.count),
			Count:       g.count,
			CoverItemID: g.cover.ID,
			Thumbhash:   g.cover.Thumbhash,
			City:        g.city,
			Country:     g.country,
		})
	}
	slices.SortFunc(out, func(a, b core.MapCluster) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return strings.Compare(a.Geohash, b.Geohash)
	})
	return out, nil
}

func (r photoAssetsRepo) Search(ctx context.Context, q core.PhotoSearchQuery, viewerID core.ID) (core.Page[core.PhotoAssetWithExif], error) {
	tbq := core.TimeBucketQuery{
		OwnerIDs:    q.OwnerIDs,
		LibraryIDs:  q.LibraryIDs,
		AlbumID:     q.AlbumID,
		TakenAfter:  q.TakenAfter,
		TakenBefore: q.TakenBefore,
		MediaType:   q.MediaType,
		Visibility:  q.Visibility,
		Favorite:    q.Favorite,
		Trashed:     q.Trashed,
		OrderAsc:    q.OrderAsc,
		HasBBox:     q.HasBBox,
		West:        q.West,
		South:       q.South,
		East:        q.East,
		North:       q.North,
	}
	if len(q.PersonIDs) == 1 {
		tbq.PersonID = &q.PersonIDs[0]
	}
	// Push selective structured predicates down into SQL so large libraries avoid
	// loading non-matching rows into Go memory.
	searchPred := predicate.PhotoAsset(func(s *entsql.Selector) {
		if q.IsLivePhoto != nil {
			if *q.IsLivePhoto {
				s.Where(entsql.NotNull(s.C(photoasset.FieldLivePhotoVideoID)))
			} else {
				s.Where(entsql.IsNull(s.C(photoasset.FieldLivePhotoVideoID)))
			}
		}
		if q.IsMotionPhoto != nil {
			if *q.IsMotionPhoto {
				s.Where(entsql.GT(s.C(photoasset.FieldMotionLength), 0))
			} else {
				s.Where(entsql.LTE(s.C(photoasset.FieldMotionLength), 0))
			}
		}
		if q.IsOffline != nil {
			s.Where(entsql.EQ(s.C(photoasset.FieldIsOffline), *q.IsOffline))
		}
		if q.MinFileSize > 0 {
			s.Where(entsql.GTE(s.C(photoasset.FieldFileSize), q.MinFileSize))
		}
		if q.NotInAlbum {
			s.Where(entsql.ExprP(
				"NOT EXISTS (SELECT 1 FROM photo_album_assets paa WHERE paa.item_id = " + s.C(photoasset.FieldID) + ")",
			))
		}
		if q.WithoutLocation {
			s.Where(entsql.ExprP(
				"NOT EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = " + s.C(photoasset.FieldID) +
					" AND ae.latitude IS NOT NULL AND ae.longitude IS NOT NULL)",
			))
		}
		hasExifPred := (q.HasLocation != nil && *q.HasLocation) ||
			(q.IsHDR != nil && *q.IsHDR) ||
			(q.Is360 != nil && *q.Is360) ||
			q.MinRating != nil ||
			q.Make != "" || q.Model != "" || q.LensModel != "" ||
			q.Country != "" || q.State != "" || q.City != ""
		if hasExifPred {
			s.Where(entsql.P(func(b *entsql.Builder) {
				b.WriteString("EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = ").
					WriteString(s.C(photoasset.FieldID))
				if q.HasLocation != nil && *q.HasLocation {
					b.WriteString(" AND ae.latitude IS NOT NULL AND ae.longitude IS NOT NULL")
				}
				if q.IsHDR != nil && *q.IsHDR {
					b.WriteString(" AND ae.is_hdr = ").Arg(true)
				}
				if q.Is360 != nil && *q.Is360 {
					b.WriteString(" AND ae.projection_type <> ''")
				}
				if q.MinRating != nil {
					b.WriteString(" AND ae.rating >= ").Arg(*q.MinRating)
				}
				if q.Make != "" {
					b.WriteString(" AND LOWER(ae.make) = ").Arg(strings.ToLower(q.Make))
				}
				if q.Model != "" {
					b.WriteString(" AND LOWER(ae.model) = ").Arg(strings.ToLower(q.Model))
				}
				if q.LensModel != "" {
					b.WriteString(" AND LOWER(ae.lens_model) = ").Arg(strings.ToLower(q.LensModel))
				}
				if q.Country != "" {
					b.WriteString(" AND LOWER(ae.country) = ").Arg(strings.ToLower(q.Country))
				}
				if q.State != "" {
					b.WriteString(" AND LOWER(ae.state) = ").Arg(strings.ToLower(q.State))
				}
				if q.City != "" {
					b.WriteString(" AND LOWER(ae.city) = ").Arg(strings.ToLower(q.City))
				}
				b.WriteString(")")
			}))
		}
	})
	rows, exifMap, favMap, _, _, err := r.filterAssets(ctx, tbq, viewerID, searchPred)
	if err != nil {
		return core.Page[core.PhotoAssetWithExif]{}, err
	}
	if exifMap == nil {
		exifMap = make(map[core.ID]*ent.AssetExif)
	}
	if favMap == nil {
		favMap = make(map[core.ID]bool)
	}
	// P2-04 & P0-01: Merge caller's own archived assets (never partners') when IncludeArchived is set.
	if q.IncludeArchived && !viewerID.IsZero() && q.Visibility == "" {
		seen := make(map[core.ID]bool, len(rows))
		for _, r0 := range rows {
			seen[r0.ID] = true
		}
		archTBQ := tbq
		archTBQ.OwnerIDs = []core.ID{viewerID}
		archTBQ.Visibility = core.PhotoVisibilityArchive
		if aRows, aExif, aFav, _, _, aerr := r.filterAssets(ctx, archTBQ, viewerID, searchPred); aerr == nil {
			for _, ar := range aRows {
				if !seen[ar.ID] {
					seen[ar.ID] = true
					rows = append(rows, ar)
				}
			}
			for id, ex := range aExif {
				if exifMap[id] == nil {
					exifMap[id] = ex
				}
			}
			for id, fv := range aFav {
				if fv {
					favMap[id] = true
				}
			}
		}
	}
	// P2-04: Merge extra readable assets (e.g. from shared albums for map viewport timeline).
	if len(q.ExtraItemIDs) > 0 {
		seen := make(map[core.ID]bool, len(rows))
		for _, r0 := range rows {
			seen[r0.ID] = true
		}
		var missing []core.ID
		for _, id := range q.ExtraItemIDs {
			if !seen[id] {
				missing = append(missing, id)
			}
		}
		for chunk := range slices.Chunk(missing, photoInChunk) {
			extraQ := r.s.read.PhotoAsset.Query().Where(
				photoasset.IDIn(chunk...),
				photoasset.TrashedAtIsNil(),
				photoasset.VisibilityNotIn(string(core.PhotoVisibilityLocked), string(core.PhotoVisibilityHidden)),
				searchPred,
			)
			if q.TakenAfter != nil {
				extraQ = extraQ.Where(photoasset.TakenAtGTE(q.TakenAfter.UTC()))
			}
			if q.TakenBefore != nil {
				extraQ = extraQ.Where(photoasset.TakenAtLTE(q.TakenBefore.UTC()))
			}
			if q.HasBBox {
				extraQ = extraQ.Where(predicate.PhotoAsset(func(s *entsql.Selector) {
					s.Where(entsql.P(func(b *entsql.Builder) {
						b.WriteString("EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = ").
							WriteString(s.C(photoasset.FieldID)).
							WriteString(" AND ae.latitude >= ").Arg(q.South).
							WriteString(" AND ae.latitude <= ").Arg(q.North)
						if q.West > q.East {
							b.WriteString(" AND (ae.longitude >= ").Arg(q.West).
								WriteString(" OR ae.longitude <= ").Arg(q.East).WriteString(")")
						} else {
							b.WriteString(" AND ae.longitude >= ").Arg(q.West).
								WriteString(" AND ae.longitude <= ").Arg(q.East)
						}
						b.WriteString(")")
					}))
				}))
			}
			extraRows, eerr := extraQ.All(ctx)
			if eerr != nil || len(extraRows) == 0 {
				continue
			}
			eIDs := make([]core.ID, len(extraRows))
			for i, er := range extraRows {
				eIDs[i] = er.ID
			}
			if eExifs, err := r.s.read.AssetExif.Query().Where(assetexif.IDIn(eIDs...)).All(ctx); err == nil {
				for _, ex := range eExifs {
					exifMap[ex.ID] = ex
				}
			}
			if !viewerID.IsZero() {
				if uds, err := r.s.read.UserData.Query().Where(userdata.UserIDEQ(viewerID), userdata.ItemIDIn(eIDs...), userdata.FavoriteEQ(true)).All(ctx); err == nil {
					for _, ud := range uds {
						favMap[ud.ItemID] = true
					}
				}
			}
			for _, er := range extraRows {
				if q.Favorite != nil && *q.Favorite && !favMap[er.ID] {
					continue
				}
				if !seen[er.ID] {
					seen[er.ID] = true
					rows = append(rows, er)
				}
			}
		}
	}
	if len(rows) == 0 {
		return core.Page[core.PhotoAssetWithExif]{}, nil
	}

	// Optional multi-person intersection.
	var personAllowed map[core.ID]bool
	if len(q.PersonIDs) > 1 {
		faces, err := r.s.read.PhotoFace.Query().Where(
			photoface.PersonIDIn(q.PersonIDs...),
			photoface.HiddenEQ(false),
		).All(ctx)
		if err != nil {
			return core.Page[core.PhotoAssetWithExif]{}, mapErr(err, "filter search by people")
		}
		counts := make(map[core.ID]map[core.ID]bool)
		for _, f := range faces {
			if f.PersonID == nil {
				continue
			}
			if counts[f.ItemID] == nil {
				counts[f.ItemID] = make(map[core.ID]bool)
			}
			counts[f.ItemID][*f.PersonID] = true
		}
		personAllowed = make(map[core.ID]bool)
		for itemID, seen := range counts {
			if len(seen) >= len(q.PersonIDs) {
				personAllowed[itemID] = true
			}
		}
	}

	// Optional hierarchical tag filter.
	var tagAllowed map[core.ID]bool
	if q.TagID != nil && !q.TagID.IsZero() {
		tagOwner := viewerID
		if len(q.OwnerIDs) == 1 {
			tagOwner = q.OwnerIDs[0]
		}
		tagIDs, err := photoTagsRepo(r).ListAssetIDsForTag(ctx, tagOwner, *q.TagID, true)
		if err != nil {
			return core.Page[core.PhotoAssetWithExif]{}, err
		}
		if len(tagIDs) == 0 {
			return core.Page[core.PhotoAssetWithExif]{}, nil
		}
		tagAllowed = make(map[core.ID]bool, len(tagIDs))
		for _, id := range tagIDs {
			tagAllowed[id] = true
		}
	}

	// Optional OCR text, tag & person-name lookup (including Chinese Pinyin/initials).
	queryLower := strings.ToLower(strings.TrimSpace(q.Query))
	var ocrHits map[core.ID]bool
	var personQueryHits map[core.ID]bool
	var tagQueryHits map[core.ID]bool
	if queryLower != "" {
		// R2-P2-03: In album-scoped search where q.OwnerIDs is empty, fall back
		// to viewerID so tag & person name/pinyin matches still work.
		nameOwners := q.OwnerIDs
		if len(nameOwners) == 0 && !viewerID.IsZero() {
			nameOwners = []core.ID{viewerID}
		}
		if len(nameOwners) > 0 {
			if tags, err := r.s.read.PhotoTag.Query().Where(phototag.OwnerIDIn(nameOwners...)).All(ctx); err == nil {
				var matchedTIDs []core.ID
				for _, t := range tags {
					if matchesTextOrPinyin(t.Value, queryLower) {
						matchedTIDs = append(matchedTIDs, t.ID)
					}
				}
				if len(matchedTIDs) > 0 {
					if links, err := r.s.read.PhotoTagAsset.Query().Where(phototagasset.TagIDIn(matchedTIDs...)).All(ctx); err == nil {
						tagQueryHits = make(map[core.ID]bool, len(links))
						for _, l := range links {
							tagQueryHits[l.ItemID] = true
						}
					}
				}
			}
		}
		// P2-01: Scope OCR search strictly to the already owner-filtered candidate
		// row IDs in bounded chunks instead of scanning all tenants' asset_ocrs.
		if len(rows) > 0 {
			candItemIDs := make([]core.ID, len(rows))
			for i, rrow := range rows {
				candItemIDs[i] = rrow.ID
			}
			for chunk := range slices.Chunk(candItemIDs, photoInChunk) {
				ocrs, err := r.s.read.AssetOcr.Query().Where(
					assetocr.ItemIDIn(chunk...),
					assetocr.SearchKeyContains(queryLower),
				).All(ctx)
				if err == nil && len(ocrs) > 0 {
					if ocrHits == nil {
						ocrHits = make(map[core.ID]bool, len(ocrs))
					}
					for _, o := range ocrs {
						ocrHits[o.ItemID] = true
					}
				}
			}
		}
		if len(nameOwners) > 0 {
			if people, err := r.s.read.PhotoPerson.Query().Where(
				photoperson.OwnerIDIn(nameOwners...),
				photoperson.HiddenEQ(false),
			).All(ctx); err == nil {
				var matchedPIDs []core.ID
				for _, p := range people {
					if matchesTextOrPinyin(p.Name, queryLower) {
						matchedPIDs = append(matchedPIDs, p.ID)
					}
				}
				if len(matchedPIDs) > 0 {
					if faces, err := r.s.fetchFacesByPersonIDs(ctx, matchedPIDs); err == nil {
						personQueryHits = make(map[core.ID]bool, len(faces))
						for _, f := range faces {
							personQueryHits[f.ItemID] = true
						}
					}
				}
			}
		}
	}

	candRank := make(map[core.ID]int, len(q.CandidateIDs))
	for i, id := range q.CandidateIDs {
		candRank[id] = i + 1
	}

	matched := make([]core.PhotoAssetWithExif, 0)
	for _, row := range rows {
		if personAllowed != nil && !personAllowed[row.ID] {
			continue
		}
		if tagAllowed != nil && !tagAllowed[row.ID] {
			continue
		}
		ex := exifMap[row.ID]
		if q.TakenAfter != nil && row.TakenAt.Before(*q.TakenAfter) {
			continue
		}
		if q.TakenBefore != nil && row.TakenAt.After(*q.TakenBefore) {
			continue
		}
		if q.IsLivePhoto != nil && (row.LivePhotoVideoID != nil) != *q.IsLivePhoto {
			continue
		}
		if q.IsMotionPhoto != nil && (row.MotionLength > 0) != *q.IsMotionPhoto {
			continue
		}
		if q.HasLocation != nil {
			hasLoc := ex != nil && ex.Latitude != nil && ex.Longitude != nil
			if hasLoc != *q.HasLocation {
				continue
			}
		}
		if q.IsHDR != nil && (ex != nil && ex.IsHdr) != *q.IsHDR {
			continue
		}
		if q.Is360 != nil && (ex != nil && ex.ProjectionType != "") != *q.Is360 {
			continue
		}
		if q.MinRating != nil && (ex == nil || ex.Rating == nil || *ex.Rating < *q.MinRating) {
			continue
		}
		if q.Make != "" && (ex == nil || !strings.EqualFold(ex.Make, q.Make)) {
			continue
		}
		if q.Model != "" && (ex == nil || !strings.EqualFold(ex.Model, q.Model)) {
			continue
		}
		if q.LensModel != "" && (ex == nil || !strings.EqualFold(ex.LensModel, q.LensModel)) {
			continue
		}
		if q.Country != "" && (ex == nil || !strings.EqualFold(ex.Country, q.Country)) {
			continue
		}
		if q.State != "" && (ex == nil || !strings.EqualFold(ex.State, q.State)) {
			continue
		}
		if q.City != "" && (ex == nil || !strings.EqualFold(ex.City, q.City)) {
			continue
		}
		if q.GeohashPrefix != "" && (ex == nil || !strings.HasPrefix(ex.Geohash, q.GeohashPrefix)) {
			continue
		}
		if q.Tag != "" {
			hasTag := false
			if ex != nil {
				for _, t := range ex.Tags {
					if strings.EqualFold(t, q.Tag) {
						hasTag = true
						break
					}
				}
			}
			if !hasTag {
				continue
			}
		}
		if queryLower != "" {
			hit := candRank[row.ID] > 0 || ocrHits[row.ID] || personQueryHits[row.ID] || tagQueryHits[row.ID] ||
				matchesTextOrPinyin(row.OriginalFileName, queryLower)
			if !hit && ex != nil {
				hay := strings.Join([]string{
					ex.Description, ex.City, ex.State, ex.Country,
					ex.Make, ex.Model, ex.LensModel, strings.Join(ex.Tags, " "),
				}, " ")
				hit = matchesTextOrPinyin(hay, queryLower)
			}
			if !hit {
				continue
			}
		}
		var exPtr *core.AssetExif
		if ex != nil {
			e := toAssetExif(ex)
			exPtr = &e
		}
		matched = append(matched, core.PhotoAssetWithExif{
			Asset:    toPhotoAsset(row),
			Exif:     exPtr,
			Favorite: favMap[row.ID],
		})
	}

	if len(candRank) > 0 {
		slices.SortStableFunc(matched, func(a, b core.PhotoAssetWithExif) int {
			ra, rb := candRank[a.Asset.ItemID], candRank[b.Asset.ItemID]
			if ra > 0 && rb > 0 {
				return cmp.Compare(ra, rb)
			}
			if ra > 0 {
				return -1
			}
			if rb > 0 {
				return 1
			}
			return 0
		})
	} else {
		switch q.OrderBy {
		case "created_at":
			slices.SortStableFunc(matched, func(a, b core.PhotoAssetWithExif) int {
				c := a.Asset.CreatedAt.Compare(b.Asset.CreatedAt)
				if !q.OrderAsc {
					c = -c
				}
				return c
			})
		case "file_size":
			slices.SortStableFunc(matched, func(a, b core.PhotoAssetWithExif) int {
				c := cmp.Compare(a.Asset.FileSize, b.Asset.FileSize)
				if !q.OrderAsc {
					c = -c
				}
				return c
			})
		}
	}

	total := len(matched)
	offset := max(0, q.Offset)
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	if offset >= total {
		return core.Page[core.PhotoAssetWithExif]{Total: total}, nil
	}
	end := min(total, offset+limit)
	return core.Page[core.PhotoAssetWithExif]{
		Items: matched[offset:end],
		Total: total,
	}, nil
}

func (r photoAssetsRepo) GetSearchFilters(ctx context.Context, ownerIDs []core.ID, libraryIDs []core.ID) (core.PhotoSearchFilters, error) {
	baseQ := core.TimeBucketQuery{
		OwnerIDs:   ownerIDs,
		LibraryIDs: libraryIDs,
	}
	// 1. Distinct years via SQL GROUP BY taken_month.
	var monthRows []struct {
		Month int `sql:"taken_month"`
	}
	if err := r.basePhotoQuery(baseQ).Modify(func(s *entsql.Selector) {
		m := s.C(photoasset.FieldTakenMonth)
		s.Select(m).Distinct().Where(entsql.GT(m, 0))
	}).Scan(ctx, &monthRows); err != nil {
		return core.PhotoSearchFilters{}, mapErr(err, "aggregate photo filter years")
	}
	years := map[int]bool{}
	for _, r := range monthRows {
		if y := r.Month / 100; y > 0 {
			years[y] = true
		}
	}

	// 2. Distinct EXIF facets via SQL INNER JOIN + DISTINCT (no full-table Go load).
	var facetRows []struct {
		Make      string `sql:"make"`
		Model     string `sql:"model"`
		LensModel string `sql:"lens_model"`
		Country   string `sql:"country"`
		City      string `sql:"city"`
	}
	if err := r.basePhotoQuery(baseQ).Modify(func(s *entsql.Selector) {
		ae := entsql.Table(assetexif.Table).As("ae")
		s.Join(ae).On(s.C(photoasset.FieldID), ae.C(assetexif.FieldID))
		s.Select(
			ae.C(assetexif.FieldMake),
			ae.C(assetexif.FieldModel),
			ae.C(assetexif.FieldLensModel),
			ae.C(assetexif.FieldCountry),
			ae.C(assetexif.FieldCity),
		).Distinct()
	}).Scan(ctx, &facetRows); err != nil {
		return core.PhotoSearchFilters{}, mapErr(err, "aggregate photo filter facets")
	}

	makes, models, lenses := map[string]bool{}, map[string]bool{}, map[string]bool{}
	countries, cities := map[string]bool{}, map[string]bool{}
	for _, fr := range facetRows {
		if fr.Make != "" {
			makes[fr.Make] = true
		}
		if fr.Model != "" {
			models[fr.Model] = true
		}
		if fr.LensModel != "" {
			lenses[fr.LensModel] = true
		}
		if fr.Country != "" {
			countries[fr.Country] = true
		}
		if fr.City != "" {
			cities[fr.City] = true
		}
	}
	var out core.PhotoSearchFilters
	for k := range makes {
		out.Makes = append(out.Makes, k)
	}
	for k := range models {
		out.Models = append(out.Models, k)
	}
	for k := range lenses {
		out.Lenses = append(out.Lenses, k)
	}
	for k := range countries {
		out.Countries = append(out.Countries, k)
	}
	for k := range cities {
		out.Cities = append(out.Cities, k)
	}
	for y := range years {
		out.Years = append(out.Years, y)
	}
	slices.Sort(out.Makes)
	slices.Sort(out.Models)
	slices.Sort(out.Lenses)
	slices.Sort(out.Countries)
	slices.Sort(out.Cities)
	slices.Sort(out.Years)
	slices.Reverse(out.Years)
	return out, nil
}

func (r photoAssetsRepo) StorageStats(ctx context.Context, ownerIDs []core.ID) (core.PhotoStorageStats, error) {
	if len(ownerIDs) == 0 {
		return core.PhotoStorageStats{}, nil
	}
	var rows []struct {
		MediaType  string `sql:"media_type"`
		Cnt        int64  `sql:"cnt"`
		TotalBytes int64  `sql:"total_bytes"`
	}
	err := r.s.read.PhotoAsset.Query().
		Where(photoasset.OwnerIDIn(ownerIDs...)).
		Modify(func(s *entsql.Selector) {
			mt := s.C(photoasset.FieldMediaType)
			fs := s.C(photoasset.FieldFileSize)
			s.Select(
				mt,
				entsql.As(entsql.Count("*"), "cnt"),
				entsql.As("COALESCE(SUM("+fs+"), 0)", "total_bytes"),
			).GroupBy(mt)
		}).Scan(ctx, &rows)
	if err != nil {
		return core.PhotoStorageStats{}, mapErr(err, "aggregate photo storage stats")
	}
	var out core.PhotoStorageStats
	for _, row := range rows {
		if row.MediaType == string(core.PhotoMediaVideo) {
			out.VideoCount += row.Cnt
			out.VideoBytes += row.TotalBytes
		} else {
			out.PhotoCount += row.Cnt
			out.PhotoBytes += row.TotalBytes
		}
	}
	return out, nil
}

func (r photoAssetsRepo) ListPlaces(ctx context.Context, ownerIDs []core.ID, libraryIDs []core.ID) ([]core.PhotoPlaceSummary, error) {
	tbq := core.TimeBucketQuery{
		OwnerIDs:   ownerIDs,
		LibraryIDs: libraryIDs,
	}
	cityPred := predicate.PhotoAsset(func(s *entsql.Selector) {
		s.Where(entsql.ExprP(
			"EXISTS (SELECT 1 FROM asset_exifs ae WHERE ae.item_id = " + s.C(photoasset.FieldID) +
				" AND ae.city <> '')",
		))
	})
	rows, exifMap, _, _, _, err := r.filterAssets(ctx, tbq, core.NilID, cityPred)
	if err != nil {
		return nil, err
	}
	type acc struct {
		city, state, country string
		count                int
		cover                *ent.PhotoAsset
	}
	groups := make(map[string]*acc)
	for _, row := range rows {
		ex := exifMap[row.ID]
		if ex == nil || ex.City == "" {
			continue
		}
		key := strings.ToLower(ex.Country) + "\x00" + strings.ToLower(ex.State) + "\x00" + strings.ToLower(ex.City)
		g := groups[key]
		if g == nil {
			g = &acc{city: ex.City, state: ex.State, country: ex.Country, cover: row}
			groups[key] = g
		}
		g.count++
	}
	out := make([]core.PhotoPlaceSummary, 0, len(groups))
	for _, g := range groups {
		out = append(out, core.PhotoPlaceSummary{
			City:        g.city,
			State:       g.state,
			Country:     g.country,
			Count:       g.count,
			CoverItemID: g.cover.ID,
			Thumbhash:   g.cover.Thumbhash,
		})
	}
	slices.SortFunc(out, func(a, b core.PhotoPlaceSummary) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return strings.Compare(a.City, b.City)
	})
	return out, nil
}

func (r photoAssetsRepo) CalendarHeatmap(ctx context.Context, ownerID core.ID, after, before time.Time) ([]core.CalendarHeatmapDay, error) {
	q := r.s.read.PhotoAsset.Query().Where(
		photoasset.OwnerIDEQ(ownerID),
		photoasset.TrashedAtIsNil(),
		photoasset.VisibilityNotIn(string(core.PhotoVisibilityLocked), string(core.PhotoVisibilityHidden)),
	)
	if !after.IsZero() {
		q = q.Where(photoasset.TakenAtGTE(after.UTC()))
	}
	if !before.IsZero() {
		q = q.Where(photoasset.TakenAtLTE(before.UTC()))
	}
	var rows []struct {
		Day int `sql:"local_taken_date"`
		Cnt int `sql:"cnt"`
	}
	err := q.Modify(func(s *entsql.Selector) {
		d := s.C(photoasset.FieldLocalTakenDate)
		s.Select(d, entsql.As(entsql.Count("*"), "cnt")).GroupBy(d).OrderBy(entsql.Asc(d))
	}).Scan(ctx, &rows)
	if err != nil {
		return nil, mapErr(err, "aggregate calendar heatmap")
	}
	out := make([]core.CalendarHeatmapDay, 0, len(rows))
	for _, row := range rows {
		if row.Day <= 0 {
			continue
		}
		y := row.Day / 10000
		m := (row.Day / 100) % 100
		d := row.Day % 100
		out = append(out, core.CalendarHeatmapDay{
			Date:  fmt.Sprintf("%04d-%02d-%02d", y, m, d),
			Count: row.Cnt,
		})
	}
	return out, nil
}

func (r photoAssetsRepo) GetStack(ctx context.Context, stackID core.ID) (core.PhotoStack, []core.PhotoAssetWithExif, error) {
	st, err := r.s.read.PhotoStack.Get(ctx, stackID)
	if err != nil {
		return core.PhotoStack{}, nil, mapErr(err, "get photo stack "+stackID.String())
	}
	rows, err := r.s.read.PhotoAsset.Query().Where(photoasset.StackIDEQ(stackID)).All(ctx)
	if err != nil {
		return core.PhotoStack{}, nil, mapErr(err, "list stack assets")
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	bundle, err := r.GetMany(ctx, ids)
	if err != nil {
		return core.PhotoStack{}, nil, err
	}
	members := make([]core.PhotoAssetWithExif, 0, len(rows))
	for _, id := range ids {
		if m, ok := bundle[id]; ok {
			members = append(members, m)
		}
	}
	return core.PhotoStack{
		ID:            st.ID,
		OwnerID:       st.OwnerID,
		PrimaryItemID: st.PrimaryItemID,
		Kind:          core.PhotoStackKind(st.Kind),
		AssetCount:    len(members),
		UpdateSeq:     st.UpdateSeq,
		CreatedAt:     st.CreatedAt.UTC(),
		UpdatedAt:     st.UpdatedAt.UTC(),
	}, members, nil
}

func (r photoAssetsRepo) CreateStack(ctx context.Context, stack *core.PhotoStack, itemIDs []core.ID) error {
	if len(itemIDs) < 2 {
		return fmt.Errorf("%w: stack requires at least 2 assets", core.ErrInvalid)
	}
	if stack.ID.IsZero() {
		stack.ID = core.NewID()
	}
	if stack.PrimaryItemID.IsZero() {
		stack.PrimaryItemID = itemIDs[0]
	}
	if stack.Kind == "" {
		stack.Kind = core.PhotoStackManual
	}
	now := time.Now().UTC()
	stack.CreatedAt = now
	stack.UpdatedAt = now
	stack.AssetCount = len(itemIDs)
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		stack.UpdateSeq = seq
		if _, err := tx.write.PhotoStack.Create().
			SetID(stack.ID).
			SetOwnerID(stack.OwnerID).
			SetPrimaryItemID(stack.PrimaryItemID).
			SetKind(string(stack.Kind)).
			SetUpdateSeq(seq).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return mapErr(err, "create photo stack")
		}
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			if _, err := tx.write.PhotoAsset.Update().
				Where(photoasset.IDIn(chunk...)).
				SetStackID(stack.ID).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return mapErr(err, "assign stack items")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) UpdateStackPrimary(ctx context.Context, stackID, primaryItemID core.ID) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		_, err := tx.write.PhotoStack.UpdateOneID(stackID).
			SetPrimaryItemID(primaryItemID).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "update stack primary")
	})
}

func (r photoAssetsRepo) ListStacks(ctx context.Context, ownerID core.ID) ([]core.PhotoStack, error) {
	rows, err := r.s.read.PhotoStack.Query().
		Where(photostack.OwnerIDEQ(ownerID)).
		Order(ent.Desc(photostack.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo stacks")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]core.PhotoStack, len(rows))
	for i, st := range rows {
		cnt, _ := r.s.read.PhotoAsset.Query().Where(photoasset.StackIDEQ(st.ID)).Count(ctx)
		out[i] = core.PhotoStack{
			ID:            st.ID,
			OwnerID:       st.OwnerID,
			PrimaryItemID: st.PrimaryItemID,
			Kind:          core.PhotoStackKind(st.Kind),
			AssetCount:    cnt,
			UpdateSeq:     st.UpdateSeq,
			CreatedAt:     st.CreatedAt.UTC(),
			UpdatedAt:     st.UpdatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoAssetsRepo) RemoveAssetFromStack(ctx context.Context, stackID, itemID core.ID) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		st, err := tx.write.PhotoStack.Get(ctx, stackID)
		if err != nil {
			return mapErr(err, "get stack for remove asset")
		}
		if _, err := tx.write.PhotoAsset.Update().
			Where(photoasset.IDEQ(itemID), photoasset.StackIDEQ(stackID)).
			ClearStackID().
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return mapErr(err, "remove asset from stack")
		}
		remaining, err := tx.write.PhotoAsset.Query().Where(photoasset.StackIDEQ(stackID)).All(ctx)
		if err != nil {
			return mapErr(err, "list remaining stack assets")
		}
		if len(remaining) < 2 {
			_, _ = tx.write.PhotoAsset.Update().
				Where(photoasset.StackIDEQ(stackID)).
				ClearStackID().
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx)
			_ = recordPhotoTombstone(ctx, tx, st.OwnerID, core.PhotoSyncStacks, stackID.String(), seq)
			return mapErr(tx.write.PhotoStack.DeleteOneID(stackID).Exec(ctx), "dissolve singleton stack")
		}
		if st.PrimaryItemID == itemID {
			if _, err := tx.write.PhotoStack.UpdateOneID(stackID).
				SetPrimaryItemID(remaining[0].ID).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return mapErr(err, "promote new stack primary")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) DeleteStack(ctx context.Context, stackID core.ID) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		st, err := tx.write.PhotoStack.Get(ctx, stackID)
		if err != nil {
			return mapErr(err, "get stack for delete")
		}
		if _, err := tx.write.PhotoAsset.Update().
			Where(photoasset.StackIDEQ(stackID)).
			ClearStackID().
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx); err != nil {
			return mapErr(err, "clear asset stack_id")
		}
		if err := recordPhotoTombstone(ctx, tx, st.OwnerID, core.PhotoSyncStacks, stackID.String(), seq); err != nil {
			return mapErr(err, "record stack tombstone")
		}
		return mapErr(tx.write.PhotoStack.DeleteOneID(stackID).Exec(ctx), "delete photo stack")
	})
}

func (r photoAssetsRepo) SetDuplicateGroup(ctx context.Context, groupID *core.ID, itemIDs []core.ID) error {
	if len(itemIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			up := tx.write.PhotoAsset.Update().Where(photoasset.IDIn(chunk...)).SetUpdateSeq(seq).SetUpdatedAt(now)
			if groupID != nil && !groupID.IsZero() {
				up.SetDuplicateGroupID(*groupID)
			} else {
				up.ClearDuplicateGroupID()
			}
			if _, err := up.Save(ctx); err != nil {
				return mapErr(err, "set duplicate group")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) DismissDuplicateGroup(ctx context.Context, ownerID, groupID core.ID) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		_, err := tx.write.PhotoAsset.Update().
			Where(
				photoasset.OwnerIDEQ(ownerID),
				photoasset.DuplicateGroupIDEQ(groupID),
			).
			ClearDuplicateGroupID().
			SetDismissedDuplicate(true).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "dismiss duplicate group")
	})
}

func (r photoAssetsRepo) ListDuplicates(ctx context.Context, ownerID core.ID) ([]core.PhotoDuplicateGroup, error) {
	rows, err := r.s.read.PhotoAsset.Query().Where(
		photoasset.OwnerIDEQ(ownerID),
		photoasset.DuplicateGroupIDNotNil(),
		photoasset.DismissedDuplicateEQ(false),
		photoasset.TrashedAtIsNil(),
	).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list duplicates")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	bundle, err := r.GetMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	grouped := make(map[core.ID][]core.PhotoAssetWithExif)
	for _, row := range rows {
		if row.DuplicateGroupID == nil {
			continue
		}
		if item, ok := bundle[row.ID]; ok {
			grouped[*row.DuplicateGroupID] = append(grouped[*row.DuplicateGroupID], item)
		}
	}
	out := make([]core.PhotoDuplicateGroup, 0, len(grouped))
	for gid, members := range grouped {
		if len(members) < 2 {
			continue
		}
		out = append(out, core.PhotoDuplicateGroup{
			GroupID:       gid,
			Assets:        members,
			SuggestedKeep: core.SuggestDuplicateKeeper(members),
		})
	}
	slices.SortFunc(out, func(a, b core.PhotoDuplicateGroup) int {
		return strings.Compare(a.GroupID.String(), b.GroupID.String())
	})
	return out, nil
}

func (r photoAssetsRepo) ListPHashes(ctx context.Context, ownerID core.ID) ([]core.PhotoPHashRow, error) {
	rows, err := r.s.read.PhotoAsset.Query().Where(
		photoasset.OwnerIDEQ(ownerID),
		photoasset.TrashedAtIsNil(),
		photoasset.PhashNEQ(0),
	).Select(photoasset.FieldID, photoasset.FieldPhash, photoasset.FieldFileSize).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo phashes")
	}
	out := make([]core.PhotoPHashRow, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoPHashRow{
			ItemID:   row.ID,
			PHash:    uint64(row.Phash),
			FileSize: row.FileSize,
		}
	}
	return out, nil
}

func (r photoAssetsRepo) ReplaceOcr(ctx context.Context, itemID core.ID, entries []core.AssetOcr) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		if _, err := tx.write.AssetOcr.Delete().Where(assetocr.ItemIDEQ(itemID)).Exec(ctx); err != nil {
			return mapErr(err, "delete old ocr")
		}
		for _, e := range entries {
			id := e.ID
			if id.IsZero() {
				id = core.NewID()
			}
			_, err := tx.write.AssetOcr.Create().
				SetID(id).
				SetItemID(itemID).
				SetX1(e.X1).SetY1(e.Y1).
				SetX2(e.X2).SetY2(e.Y2).
				SetX3(e.X3).SetY3(e.Y3).
				SetX4(e.X4).SetY4(e.Y4).
				SetText(e.Text).
				SetSearchKey(strings.ToLower(e.Text)).
				SetBoxScore(e.BoxScore).
				SetTextScore(e.TextScore).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx)
			if err != nil {
				return mapErr(err, "insert ocr box")
			}
		}
		return nil
	})
}

func (r photoAssetsRepo) ListOcr(ctx context.Context, itemID core.ID) ([]core.AssetOcr, error) {
	rows, err := r.s.read.AssetOcr.Query().Where(assetocr.ItemIDEQ(itemID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list ocr")
	}
	out := make([]core.AssetOcr, len(rows))
	for i, row := range rows {
		out[i] = toAssetOcr(row)
	}
	return out, nil
}

func (r photoAssetsRepo) UpsertEmbedding(ctx context.Context, emb *core.PhotoEmbedding) error {
	now := time.Now().UTC()
	emb.UpdatedAt = now
	return r.s.writeTx(ctx, func(tx *Store) error {
		existing, err := tx.write.PhotoEmbedding.Query().Where(
			photoembedding.ItemIDEQ(emb.ItemID),
			photoembedding.ModelEQ(emb.Model),
		).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return mapErr(err, "query photo embedding")
		}
		if existing == nil {
			_, err = tx.write.PhotoEmbedding.Create().
				SetID(core.NewID()).
				SetItemID(emb.ItemID).
				SetModel(emb.Model).
				SetDim(emb.Dim).
				SetScale(emb.Scale).
				SetQuantized(emb.Quantized).
				SetUpdatedAt(now).
				Save(ctx)
			return mapErr(err, "create photo embedding")
		}
		_, err = tx.write.PhotoEmbedding.UpdateOneID(existing.ID).
			SetDim(emb.Dim).
			SetScale(emb.Scale).
			SetQuantized(emb.Quantized).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "update photo embedding")
	})
}

func (r photoAssetsRepo) ListEmbeddings(ctx context.Context, model string) ([]core.PhotoEmbedding, error) {
	q := r.s.read.PhotoEmbedding.Query()
	if model != "" {
		q = q.Where(photoembedding.ModelEQ(model))
	}
	rows, err := q.All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo embeddings")
	}
	out := make([]core.PhotoEmbedding, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoEmbedding{
			ItemID:    row.ItemID,
			Model:     row.Model,
			Dim:       row.Dim,
			Scale:     row.Scale,
			Quantized: row.Quantized,
			UpdatedAt: row.UpdatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoAssetsRepo) ListMetadata(ctx context.Context, itemID core.ID) ([]core.PhotoAssetMetadata, error) {
	rows, err := r.s.read.PhotoAssetMetadata.Query().
		Where(photoassetmetadata.ItemIDEQ(itemID)).
		Order(ent.Asc(photoassetmetadata.FieldKey)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo asset metadata")
	}
	out := make([]core.PhotoAssetMetadata, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoAssetMetadata{
			ItemID:    row.ItemID,
			Key:       row.Key,
			ValueJSON: row.ValueJSON,
			UpdateSeq: row.UpdateSeq,
			UpdatedAt: row.UpdatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoAssetsRepo) SetMetadata(ctx context.Context, m *core.PhotoAssetMetadata) error {
	if m.Key == "" {
		return fmt.Errorf("%w: metadata key cannot be empty", core.ErrInvalid)
	}
	if m.ValueJSON == "" {
		m.ValueJSON = "{}"
	}
	now := time.Now().UTC()
	m.UpdatedAt = now
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		m.UpdateSeq = seq
		existing, err := tx.write.PhotoAssetMetadata.Query().Where(
			photoassetmetadata.ItemIDEQ(m.ItemID),
			photoassetmetadata.KeyEQ(m.Key),
		).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return mapErr(err, "query asset metadata")
		}
		if existing == nil {
			_, err = tx.write.PhotoAssetMetadata.Create().
				SetID(core.NewID()).
				SetItemID(m.ItemID).
				SetKey(m.Key).
				SetValueJSON(m.ValueJSON).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx)
			return mapErr(err, "create asset metadata")
		}
		_, err = tx.write.PhotoAssetMetadata.UpdateOneID(existing.ID).
			SetValueJSON(m.ValueJSON).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "update asset metadata")
	})
}

func (r photoAssetsRepo) DeleteMetadata(ctx context.Context, itemID core.ID, key string) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		if pa, err := tx.write.PhotoAsset.Get(ctx, itemID); err == nil {
			_ = recordPhotoTombstone(ctx, tx, pa.OwnerID, core.PhotoSyncMetadata, itemID.String()+":"+key, seq)
		}
		_, err := tx.write.PhotoAssetMetadata.Delete().Where(
			photoassetmetadata.ItemIDEQ(itemID),
			photoassetmetadata.KeyEQ(key),
		).Exec(ctx)
		return mapErr(err, "delete asset metadata")
	})
}

func toPhotoAsset(pa *ent.PhotoAsset) core.PhotoAsset {
	return core.PhotoAsset{
		ItemID:             pa.ID,
		LibraryID:          pa.LibraryID,
		OwnerID:            pa.OwnerID,
		MediaType:          core.PhotoMediaType(pa.MediaType),
		OriginalFileName:   pa.OriginalFileName,
		TakenAt:            pa.TakenAt.UTC(),
		LocalOffsetMinutes: pa.LocalOffsetMinutes,
		LocalTakenDate:     pa.LocalTakenDate,
		TakenMonth:         pa.TakenMonth,
		Width:              pa.Width,
		Height:             pa.Height,
		AspectRatio:        pa.AspectRatio,
		DurationMs:         pa.DurationMs,
		FileSize:           pa.FileSize,
		ContentHash:        pa.ContentHash,
		PHash:              uint64(pa.Phash),
		Thumbhash:          pa.Thumbhash,
		Palette:            pa.Palette,
		Visibility:         core.PhotoVisibility(pa.Visibility),
		LivePhotoVideoID:   pa.LivePhotoVideoID,
		MotionOffset:       pa.MotionOffset,
		MotionLength:       pa.MotionLength,
		StackID:            pa.StackID,
		DuplicateGroupID:   pa.DuplicateGroupID,
		DeviceID:           pa.DeviceID,
		DeviceAssetID:      pa.DeviceAssetID,
		IsEdited:           pa.IsEdited,
		IsOffline:          pa.IsOffline,
		DismissedDuplicate: pa.DismissedDuplicate,
		TrashedAt:          utcPtr(pa.TrashedAt),
		UpdateSeq:          pa.UpdateSeq,
		CreatedAt:          pa.CreatedAt.UTC(),
		UpdatedAt:          pa.UpdatedAt.UTC(),
	}
}

func toAssetExif(ex *ent.AssetExif) core.AssetExif {
	return core.AssetExif{
		ItemID:             ex.ID,
		Make:               ex.Make,
		Model:              ex.Model,
		LensModel:          ex.LensModel,
		FocalLength:        ex.FocalLength,
		FNumber:            ex.FNumber,
		ExposureTime:       ex.ExposureTime,
		ISO:                ex.Iso,
		Orientation:        ex.Orientation,
		Colorspace:         ex.Colorspace,
		IsHDR:              ex.IsHdr,
		ProjectionType:     ex.ProjectionType,
		TimeZone:           ex.TimeZone,
		FPS:                ex.Fps,
		BitsPerSample:      ex.BitsPerSample,
		ProfileDescription: ex.ProfileDescription,
		Latitude:           ex.Latitude,
		Longitude:          ex.Longitude,
		Geohash:            ex.Geohash,
		Country:            ex.Country,
		State:              ex.State,
		City:               ex.City,
		LivePhotoCID:       ex.LivePhotoCid,
		AutoStackID:        ex.AutoStackID,
		Description:        ex.Description,
		Rating:             ex.Rating,
		Tags:               ex.Tags,
		LockedFields:       ex.LockedFields,
		UpdateSeq:          ex.UpdateSeq,
		UpdatedAt:          ex.UpdatedAt.UTC(),
	}
}

func toAssetEdit(ed *ent.AssetEdit) core.AssetEdit {
	return core.AssetEdit{
		ID:        ed.ID,
		ItemID:    ed.ItemID,
		Sequence:  ed.Sequence,
		Action:    core.PhotoEditAction(ed.Action),
		CropX:     ed.CropX,
		CropY:     ed.CropY,
		CropW:     ed.CropW,
		CropH:     ed.CropH,
		Angle:     ed.Angle,
		Axis:      core.PhotoMirrorAxis(ed.Axis),
		UpdateSeq: ed.UpdateSeq,
		UpdatedAt: ed.UpdatedAt.UTC(),
	}
}

func toAssetOcr(o *ent.AssetOcr) core.AssetOcr {
	return core.AssetOcr{
		ID:        o.ID,
		ItemID:    o.ItemID,
		X1:        o.X1,
		Y1:        o.Y1,
		X2:        o.X2,
		Y2:        o.Y2,
		X3:        o.X3,
		Y3:        o.Y3,
		X4:        o.X4,
		Y4:        o.Y4,
		Text:      o.Text,
		BoxScore:  o.BoxScore,
		TextScore: o.TextScore,
		UpdateSeq: o.UpdateSeq,
		UpdatedAt: o.UpdatedAt.UTC(),
	}
}
