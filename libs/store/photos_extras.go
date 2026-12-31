package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoclustergroup"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoclustergroupmember"
	"github.com/mavioai/mavio/libs/store/internal/ent/photointegrityreport"
	"github.com/mavioai/mavio/libs/store/internal/ent/photopersonshare"
	"github.com/mavioai/mavio/libs/store/internal/ent/photostoragemove"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototag"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototagasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/photouploadsession"
	"github.com/mavioai/mavio/libs/store/internal/ent/photousersettings"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoworkflow"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoworkflowlog"
	"github.com/mavioai/mavio/libs/store/internal/ent/setting"
)

// --- PhotoTags ---

type photoTagsRepo struct{ s *Store }

func (r photoTagsRepo) List(ctx context.Context, ownerID core.ID) ([]core.PhotoTag, error) {
	rows, err := r.s.read.PhotoTag.Query().
		Where(phototag.OwnerIDEQ(ownerID)).
		Order(ent.Asc(phototag.FieldValue)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo tags")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	counts := make(map[core.ID]int, len(rows))
	for chunk := range slices.Chunk(ids, photoInChunk) {
		links, err := r.s.read.PhotoTagAsset.Query().Where(phototagasset.TagIDIn(chunk...)).All(ctx)
		if err == nil {
			for _, l := range links {
				counts[l.TagID]++
			}
		}
	}
	out := make([]core.PhotoTag, len(rows))
	for i, row := range rows {
		t := toPhotoTag(row)
		t.AssetCount = counts[row.ID]
		out[i] = t
	}
	return out, nil
}

func (r photoTagsRepo) Get(ctx context.Context, tagID core.ID) (core.PhotoTag, error) {
	row, err := r.s.read.PhotoTag.Get(ctx, tagID)
	if err != nil {
		return core.PhotoTag{}, mapErr(err, "get photo tag "+tagID.String())
	}
	cnt, _ := r.s.read.PhotoTagAsset.Query().Where(phototagasset.TagIDEQ(tagID)).Count(ctx)
	t := toPhotoTag(row)
	t.AssetCount = cnt
	return t, nil
}

func (r photoTagsRepo) UpsertByValue(ctx context.Context, ownerID core.ID, value, color string) (core.PhotoTag, error) {
	norm := core.NormalizePhotoTagValue(value)
	if norm == "" {
		return core.PhotoTag{}, fmt.Errorf("%w: tag value cannot be empty", core.ErrInvalid)
	}
	parts := strings.Split(norm, "/")
	now := time.Now().UTC()
	var leaf core.PhotoTag
	err := r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		var parentID *core.ID
		prefix := ""
		for i, seg := range parts {
			if prefix == "" {
				prefix = seg
			} else {
				prefix += "/" + seg
			}
			isLeaf := i == len(parts)-1
			existing, err := tx.write.PhotoTag.Query().Where(
				phototag.OwnerIDEQ(ownerID),
				phototag.ValueEQ(prefix),
			).First(ctx)
			if err != nil && !ent.IsNotFound(err) {
				return mapErr(err, "query photo tag "+prefix)
			}
			if existing == nil {
				c := ""
				if isLeaf {
					c = color
				}
				created, err := tx.write.PhotoTag.Create().
					SetID(core.NewID()).
					SetOwnerID(ownerID).
					SetName(seg).
					SetValue(prefix).
					SetNillableParentID(parentID).
					SetColor(c).
					SetUpdateSeq(seq).
					SetCreatedAt(now).
					SetUpdatedAt(now).
					Save(ctx)
				if err != nil {
					return mapErr(err, "create photo tag "+prefix)
				}
				existing = created
			} else if isLeaf && color != "" && existing.Color != color {
				updated, err := tx.write.PhotoTag.UpdateOneID(existing.ID).
					SetColor(color).
					SetUpdateSeq(seq).
					SetUpdatedAt(now).
					Save(ctx)
				if err != nil {
					return mapErr(err, "update photo tag color")
				}
				existing = updated
			}
			pid := existing.ID
			parentID = &pid
			if isLeaf {
				leaf = toPhotoTag(existing)
			}
		}
		return nil
	})
	return leaf, err
}

func (r photoTagsRepo) Update(ctx context.Context, tag *core.PhotoTag) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		existing, err := tx.write.PhotoTag.Get(ctx, tag.ID)
		if err != nil {
			return mapErr(err, "get photo tag for update")
		}
		oldVal := existing.Value
		newVal := oldVal
		newName := existing.Name
		reparent := false
		var newParentVal string

		if norm := core.NormalizePhotoTagValue(tag.Value); norm != "" && norm != oldVal {
			// Full path supplied (supports renaming AND reparenting across hierarchy, P1-08).
			parts := strings.Split(norm, "/")
			newVal = norm
			newName = parts[len(parts)-1]
			if len(parts) > 1 {
				newParentVal = strings.Join(parts[:len(parts)-1], "/")
			}
			// Reject moving a tag under itself or any of its own descendants.
			if newParentVal == oldVal || strings.HasPrefix(newParentVal, oldVal+"/") {
				return fmt.Errorf("%w: cannot move tag %q under itself or its descendant %q", core.ErrInvalid, oldVal, newParentVal)
			}
			reparent = true
		} else if nm := strings.TrimSpace(tag.Name); nm != "" {
			newName = strings.ReplaceAll(nm, "/", "-")
			newVal = newName
			if idx := strings.LastIndex(oldVal, "/"); idx >= 0 {
				newVal = oldVal[:idx+1] + newName
			}
		}

		// Ensure new ancestor chain exists when reparenting.
		var newParentID *core.ID
		if reparent && newParentVal != "" {
			parentParts := strings.Split(newParentVal, "/")
			var prevID *core.ID
			for i, seg := range parentParts {
				prefix := strings.Join(parentParts[:i+1], "/")
				anc, aerr := tx.write.PhotoTag.Query().Where(
					phototag.OwnerIDEQ(existing.OwnerID),
					phototag.ValueEQ(prefix),
				).First(ctx)
				if aerr != nil && !ent.IsNotFound(aerr) {
					return mapErr(aerr, "query new parent tag "+prefix)
				}
				if anc == nil {
					created, cerr := tx.write.PhotoTag.Create().
						SetID(core.NewID()).
						SetOwnerID(existing.OwnerID).
						SetName(seg).
						SetValue(prefix).
						SetNillableParentID(prevID).
						SetColor("").
						SetUpdateSeq(seq).
						SetCreatedAt(now).
						SetUpdatedAt(now).
						Save(ctx)
					if cerr != nil {
						return mapErr(cerr, "create parent tag "+prefix)
					}
					anc = created
				}
				idCopy := anc.ID
				prevID = &idCopy
			}
			newParentID = prevID
		}

		up := tx.write.PhotoTag.UpdateOneID(tag.ID).
			SetName(newName).
			SetValue(newVal).
			SetColor(tag.Color).
			SetUpdateSeq(seq).
			SetUpdatedAt(now)
		if reparent {
			if newParentID != nil {
				up.SetParentID(*newParentID)
			} else {
				up.ClearParentID()
			}
		}
		updated, err := up.Save(ctx)
		if err != nil {
			return mapErr(err, "update photo tag")
		}
		// Cascade value prefix rename to all descendant tags.
		if newVal != oldVal {
			prefix := oldVal + "/"
			desc, err := tx.write.PhotoTag.Query().Where(
				phototag.OwnerIDEQ(existing.OwnerID),
				phototag.ValueHasPrefix(prefix),
			).All(ctx)
			if err != nil {
				return mapErr(err, "list descendant tags for rename")
			}
			for _, d := range desc {
				rewritten := newVal + "/" + strings.TrimPrefix(d.Value, prefix)
				if _, err := tx.write.PhotoTag.UpdateOneID(d.ID).
					SetValue(rewritten).
					SetUpdateSeq(seq).
					SetUpdatedAt(now).
					Save(ctx); err != nil {
					return mapErr(err, "rename descendant photo tag")
				}
			}
		}
		*tag = toPhotoTag(updated)
		return nil
	})
}

func (r photoTagsRepo) Delete(ctx context.Context, tagID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		t, err := tx.write.PhotoTag.Get(ctx, tagID)
		if err != nil {
			return mapErr(err, "get photo tag for delete")
		}
		// Collect self + descendants.
		delIDs := []core.ID{t.ID}
		if desc, err := tx.write.PhotoTag.Query().Where(
			phototag.OwnerIDEQ(t.OwnerID),
			phototag.ValueHasPrefix(t.Value+"/"),
		).All(ctx); err == nil {
			for _, d := range desc {
				delIDs = append(delIDs, d.ID)
			}
		}
		for chunk := range slices.Chunk(delIDs, photoInChunk) {
			_, _ = tx.write.PhotoTagAsset.Delete().Where(phototagasset.TagIDIn(chunk...)).Exec(ctx)
			for _, id := range chunk {
				_ = recordPhotoTombstone(ctx, tx, t.OwnerID, core.PhotoSyncTags, id.String(), seq)
			}
			if _, err := tx.write.PhotoTag.Delete().Where(phototag.IDIn(chunk...)).Exec(ctx); err != nil {
				return mapErr(err, "delete photo tags")
			}
		}
		return nil
	})
}

func (r photoTagsRepo) TagAssets(ctx context.Context, tagID core.ID, itemIDs []core.ID) (int, error) {
	if len(itemIDs) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	added := 0
	err := r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		existing, err := tx.write.PhotoTagAsset.Query().Where(phototagasset.TagIDEQ(tagID)).All(ctx)
		if err != nil {
			return mapErr(err, "list existing tag assets")
		}
		seen := make(map[core.ID]bool, len(existing))
		for _, e := range existing {
			seen[e.ItemID] = true
		}
		for _, id := range itemIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			if _, err := tx.write.PhotoTagAsset.Create().
				SetID(core.NewID()).
				SetTagID(tagID).
				SetItemID(id).
				SetCreatedAt(now).
				Save(ctx); err != nil {
				return mapErr(err, "tag asset")
			}
			added++
		}
		if added > 0 {
			_, _ = tx.write.PhotoTag.UpdateOneID(tagID).SetUpdateSeq(seq).SetUpdatedAt(now).Save(ctx)
		}
		return nil
	})
	return added, err
}

func (r photoTagsRepo) UntagAssets(ctx context.Context, tagID core.ID, itemIDs []core.ID) (int, error) {
	if len(itemIDs) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	removed := 0
	err := r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			n, err := tx.write.PhotoTagAsset.Delete().Where(
				phototagasset.TagIDEQ(tagID),
				phototagasset.ItemIDIn(chunk...),
			).Exec(ctx)
			if err != nil {
				return mapErr(err, "untag assets")
			}
			removed += n
		}
		if removed > 0 {
			_, _ = tx.write.PhotoTag.UpdateOneID(tagID).SetUpdateSeq(seq).SetUpdatedAt(now).Save(ctx)
		}
		return nil
	})
	return removed, err
}

func (r photoTagsRepo) ListTagsForAsset(ctx context.Context, itemID core.ID) ([]core.PhotoTag, error) {
	links, err := r.s.read.PhotoTagAsset.Query().Where(phototagasset.ItemIDEQ(itemID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list tag links for asset")
	}
	if len(links) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(links))
	for i, l := range links {
		ids[i] = l.TagID
	}
	rows, err := r.s.read.PhotoTag.Query().Where(phototag.IDIn(ids...)).Order(ent.Asc(phototag.FieldValue)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "load tags for asset")
	}
	out := make([]core.PhotoTag, len(rows))
	for i, row := range rows {
		out[i] = toPhotoTag(row)
	}
	return out, nil
}

func (r photoTagsRepo) ListAssetIDsForTag(ctx context.Context, ownerID, tagID core.ID, includeDescendants bool) ([]core.ID, error) {
	tag, err := r.s.read.PhotoTag.Get(ctx, tagID)
	if err != nil {
		return nil, mapErr(err, "get tag for asset ids")
	}
	tagIDs := []core.ID{tag.ID}
	if includeDescendants {
		if desc, err := r.s.read.PhotoTag.Query().Where(
			phototag.OwnerIDEQ(ownerID),
			phototag.ValueHasPrefix(tag.Value+"/"),
		).All(ctx); err == nil {
			for _, d := range desc {
				tagIDs = append(tagIDs, d.ID)
			}
		}
	}
	seen := make(map[core.ID]bool)
	var out []core.ID
	for chunk := range slices.Chunk(tagIDs, photoInChunk) {
		links, err := r.s.read.PhotoTagAsset.Query().Where(phototagasset.TagIDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, mapErr(err, "list asset ids for tag")
		}
		for _, l := range links {
			if !seen[l.ItemID] {
				seen[l.ItemID] = true
				out = append(out, l.ItemID)
			}
		}
	}
	return out, nil
}

func toPhotoTag(row *ent.PhotoTag) core.PhotoTag {
	return core.PhotoTag{
		ID:        row.ID,
		OwnerID:   row.OwnerID,
		Name:      row.Name,
		Value:     row.Value,
		ParentID:  row.ParentID,
		Color:     row.Color,
		UpdateSeq: row.UpdateSeq,
		CreatedAt: row.CreatedAt.UTC(),
		UpdatedAt: row.UpdatedAt.UTC(),
	}
}

// --- PhotoExtras ---

type photoExtrasRepo struct{ s *Store }

func (r photoExtrasRepo) PutUploadSession(ctx context.Context, s *core.PhotoUploadSession) error {
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	return r.s.writeTx(ctx, func(tx *Store) error {
		exists, err := tx.write.PhotoUploadSession.Query().Where(photouploadsession.IDEQ(s.ID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "check upload session")
		}
		if !exists {
			_, err = tx.write.PhotoUploadSession.Create().
				SetID(s.ID).
				SetUserID(s.UserID).
				SetLibraryID(s.LibraryID).
				SetTempPath(s.TempPath).
				SetFilename(s.Filename).
				SetContentType(s.ContentType).
				SetExpectedSha256(s.ExpectedSHA256).
				SetDeviceID(s.DeviceID).
				SetDeviceAssetID(s.DeviceAssetID).
				SetTakenAt(s.TakenAt.UTC()).
				SetLocalOffsetMinutes(s.LocalOffsetMinutes).
				SetNillableLivePhotoVideoID(s.LivePhotoVideoID).
				SetIsLivePhotoMotion(s.IsLivePhotoMotion).
				SetNillableAlbumID(s.AlbumID).
				SetExpectedLength(s.ExpectedLength).
				SetOffset(s.Offset).
				SetCreatedAt(s.CreatedAt.UTC()).
				SetUpdatedAt(now).
				Save(ctx)
			return mapErr(err, "create upload session")
		}
		up := tx.write.PhotoUploadSession.UpdateOneID(s.ID).
			SetTempPath(s.TempPath).
			SetFilename(s.Filename).
			SetContentType(s.ContentType).
			SetExpectedSha256(s.ExpectedSHA256).
			SetDeviceID(s.DeviceID).
			SetDeviceAssetID(s.DeviceAssetID).
			SetTakenAt(s.TakenAt.UTC()).
			SetLocalOffsetMinutes(s.LocalOffsetMinutes).
			SetIsLivePhotoMotion(s.IsLivePhotoMotion).
			SetExpectedLength(s.ExpectedLength).
			SetOffset(s.Offset).
			SetUpdatedAt(now)
		if s.LivePhotoVideoID != nil {
			up.SetLivePhotoVideoID(*s.LivePhotoVideoID)
		}
		if s.AlbumID != nil {
			up.SetAlbumID(*s.AlbumID)
		}
		_, err = up.Save(ctx)
		return mapErr(err, "update upload session")
	})
}

func (r photoExtrasRepo) GetUploadSession(ctx context.Context, id string) (core.PhotoUploadSession, error) {
	row, err := r.s.read.PhotoUploadSession.Get(ctx, id)
	if err != nil {
		return core.PhotoUploadSession{}, mapErr(err, "get upload session "+id)
	}
	return toPhotoUploadSession(row), nil
}

func (r photoExtrasRepo) FindUploadSession(ctx context.Context, userID core.ID, expectedSHA, deviceAssetID string) (*core.PhotoUploadSession, error) {
	q := r.s.read.PhotoUploadSession.Query().Where(photouploadsession.UserIDEQ(userID))
	switch {
	case expectedSHA != "":
		q = q.Where(photouploadsession.ExpectedSha256EQ(expectedSHA))
	case deviceAssetID != "":
		q = q.Where(photouploadsession.DeviceAssetIDEQ(deviceAssetID))
	default:
		return nil, nil
	}
	row, err := q.Order(ent.Desc(photouploadsession.FieldUpdatedAt)).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, mapErr(err, "find upload session")
	}
	res := toPhotoUploadSession(row)
	return &res, nil
}

func (r photoExtrasRepo) DeleteUploadSession(ctx context.Context, id string) error {
	_, err := r.s.write.PhotoUploadSession.Delete().Where(photouploadsession.IDEQ(id)).Exec(ctx)
	return mapErr(err, "delete upload session")
}

func (r photoExtrasRepo) DeleteStaleUploadSessions(ctx context.Context, olderThan time.Time) ([]core.PhotoUploadSession, error) {
	rows, err := r.s.read.PhotoUploadSession.Query().Where(photouploadsession.UpdatedAtLT(olderThan.UTC())).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list stale upload sessions")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]core.PhotoUploadSession, len(rows))
	ids := make([]string, len(rows))
	for i, row := range rows {
		out[i] = toPhotoUploadSession(row)
		ids[i] = row.ID
	}
	if _, err := r.s.write.PhotoUploadSession.Delete().Where(photouploadsession.IDIn(ids...)).Exec(ctx); err != nil {
		return nil, mapErr(err, "delete stale upload sessions")
	}
	return out, nil
}

func toPhotoUploadSession(row *ent.PhotoUploadSession) core.PhotoUploadSession {
	return core.PhotoUploadSession{
		ID:                 row.ID,
		UserID:             row.UserID,
		LibraryID:          row.LibraryID,
		TempPath:           row.TempPath,
		Filename:           row.Filename,
		ContentType:        row.ContentType,
		ExpectedSHA256:     row.ExpectedSha256,
		DeviceID:           row.DeviceID,
		DeviceAssetID:      row.DeviceAssetID,
		TakenAt:            row.TakenAt.UTC(),
		LocalOffsetMinutes: row.LocalOffsetMinutes,
		LivePhotoVideoID:   row.LivePhotoVideoID,
		IsLivePhotoMotion:  row.IsLivePhotoMotion,
		AlbumID:            row.AlbumID,
		ExpectedLength:     row.ExpectedLength,
		Offset:             row.Offset,
		CreatedAt:          row.CreatedAt.UTC(),
		UpdatedAt:          row.UpdatedAt.UTC(),
	}
}

func (r photoExtrasRepo) GetUserSettings(ctx context.Context, userID core.ID) (core.PhotoUserSettings, error) {
	row, err := r.s.read.PhotoUserSettings.Get(ctx, userID)
	if err != nil {
		if ent.IsNotFound(err) {
			return core.DefaultPhotoUserSettings(userID), nil
		}
		return core.PhotoUserSettings{}, mapErr(err, "get photo user settings")
	}
	return toPhotoUserSettings(row), nil
}

func (r photoExtrasRepo) PutUserSettings(ctx context.Context, s *core.PhotoUserSettings) error {
	now := time.Now().UTC()
	s.UpdatedAt = now
	if s.MemorySlideMs <= 0 {
		s.MemorySlideMs = 5000
	}
	if s.ArchiveSplitMB <= 0 {
		s.ArchiveSplitMB = 4096
	}
	if s.PeopleMinFaces <= 0 {
		s.PeopleMinFaces = 3
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		exists, err := tx.write.PhotoUserSettings.Query().Where(photousersettings.IDEQ(s.UserID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "check photo user settings")
		}
		if !exists {
			_, err = tx.write.PhotoUserSettings.Create().
				SetID(s.UserID).
				SetQuotaBytes(s.QuotaBytes).
				SetStorageLabel(s.StorageLabel).
				SetMemoriesEnabled(s.MemoriesEnabled).
				SetMemorySlideMs(s.MemorySlideMs).
				SetArchiveSplitMB(s.ArchiveSplitMB).
				SetIncludeMotionInDownload(s.IncludeMotionInDownload).
				SetHoverPlayLive(s.HoverPlayLive).
				SetShowOriginalInLightbox(s.ShowOriginalInLightbox).
				SetConfirmPermanentDelete(s.ConfirmPermanentDelete).
				SetPeopleMinFaces(s.PeopleMinFaces).
				SetUpdatedAt(now).
				Save(ctx)
			return mapErr(err, "create photo user settings")
		}
		_, err = tx.write.PhotoUserSettings.UpdateOneID(s.UserID).
			SetQuotaBytes(s.QuotaBytes).
			SetStorageLabel(s.StorageLabel).
			SetMemoriesEnabled(s.MemoriesEnabled).
			SetMemorySlideMs(s.MemorySlideMs).
			SetArchiveSplitMB(s.ArchiveSplitMB).
			SetIncludeMotionInDownload(s.IncludeMotionInDownload).
			SetHoverPlayLive(s.HoverPlayLive).
			SetShowOriginalInLightbox(s.ShowOriginalInLightbox).
			SetConfirmPermanentDelete(s.ConfirmPermanentDelete).
			SetPeopleMinFaces(s.PeopleMinFaces).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "update photo user settings")
	})
}

const photoSystemConfigKey = "photos.system_config"

func (r photoExtrasRepo) GetSystemConfig(ctx context.Context) (core.PhotoSystemConfig, error) {
	out := core.DefaultPhotoSystemConfig()
	row, err := r.s.read.Setting.Query().Where(setting.Key(photoSystemConfigKey)).Only(ctx)
	if ent.IsNotFound(err) {
		return out, nil
	}
	if err != nil {
		return out, mapErr(err, "get photo system config")
	}
	if err := json.Unmarshal([]byte(row.Value), &out); err != nil {
		return core.DefaultPhotoSystemConfig(), fmt.Errorf("unmarshal photo system config: %w", err)
	}
	return out, nil
}

func (r photoExtrasRepo) PutSystemConfig(ctx context.Context, cfg *core.PhotoSystemConfig) error {
	if cfg == nil {
		return fmt.Errorf("%w: nil photo system config", core.ErrInvalid)
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal photo system config: %w", err)
	}
	err = r.s.write.Setting.Create().
		SetKey(photoSystemConfigKey).
		SetValue(string(data)).
		SetUpdatedAt(time.Now().UTC()).
		OnConflictColumns(setting.FieldKey).
		UpdateNewValues().
		Exec(ctx)
	return mapErr(err, "put photo system config")
}

func toPhotoUserSettings(row *ent.PhotoUserSettings) core.PhotoUserSettings {
	return core.PhotoUserSettings{
		UserID:                  row.ID,
		QuotaBytes:              row.QuotaBytes,
		StorageLabel:            row.StorageLabel,
		MemoriesEnabled:         row.MemoriesEnabled,
		MemorySlideMs:           row.MemorySlideMs,
		ArchiveSplitMB:          row.ArchiveSplitMB,
		IncludeMotionInDownload: row.IncludeMotionInDownload,
		HoverPlayLive:           row.HoverPlayLive,
		ShowOriginalInLightbox:  row.ShowOriginalInLightbox,
		ConfirmPermanentDelete:  row.ConfirmPermanentDelete,
		PeopleMinFaces:          row.PeopleMinFaces,
		UpdatedAt:               row.UpdatedAt.UTC(),
	}
}

func (r photoExtrasRepo) ListWorkflows(ctx context.Context, ownerID core.ID) ([]core.PhotoWorkflow, error) {
	rows, err := r.s.read.PhotoWorkflow.Query().
		Where(photoworkflow.OwnerIDEQ(ownerID)).
		Order(ent.Desc(photoworkflow.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo workflows")
	}
	out := make([]core.PhotoWorkflow, len(rows))
	for i, row := range rows {
		out[i] = toPhotoWorkflow(row)
	}
	return out, nil
}

func (r photoExtrasRepo) GetWorkflow(ctx context.Context, id core.ID) (core.PhotoWorkflow, error) {
	row, err := r.s.read.PhotoWorkflow.Get(ctx, id)
	if err != nil {
		return core.PhotoWorkflow{}, mapErr(err, "get photo workflow")
	}
	return toPhotoWorkflow(row), nil
}

func (r photoExtrasRepo) CreateWorkflow(ctx context.Context, wf *core.PhotoWorkflow) error {
	if wf.ID.IsZero() {
		wf.ID = core.NewID()
	}
	if wf.Trigger == "" {
		wf.Trigger = "asset_create"
	}
	if wf.FiltersJSON == "" {
		wf.FiltersJSON = "{}"
	}
	if wf.ActionsJSON == "" {
		wf.ActionsJSON = "[]"
	}
	now := time.Now().UTC()
	wf.CreatedAt = now
	wf.UpdatedAt = now
	created, err := r.s.write.PhotoWorkflow.Create().
		SetID(wf.ID).
		SetOwnerID(wf.OwnerID).
		SetName(wf.Name).
		SetDescription(wf.Description).
		SetEnabled(wf.Enabled).
		SetTrigger(wf.Trigger).
		SetFiltersJSON(wf.FiltersJSON).
		SetActionsJSON(wf.ActionsJSON).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return mapErr(err, "create photo workflow")
	}
	*wf = toPhotoWorkflow(created)
	return nil
}

func (r photoExtrasRepo) UpdateWorkflow(ctx context.Context, wf *core.PhotoWorkflow) error {
	now := time.Now().UTC()
	updated, err := r.s.write.PhotoWorkflow.UpdateOneID(wf.ID).
		SetName(wf.Name).
		SetDescription(wf.Description).
		SetEnabled(wf.Enabled).
		SetTrigger(wf.Trigger).
		SetFiltersJSON(wf.FiltersJSON).
		SetActionsJSON(wf.ActionsJSON).
		SetUpdatedAt(now).
		Save(ctx)
	if err != nil {
		return mapErr(err, "update photo workflow")
	}
	*wf = toPhotoWorkflow(updated)
	return nil
}

func (r photoExtrasRepo) DeleteWorkflow(ctx context.Context, id core.ID) error {
	return r.s.writeTx(ctx, func(tx *Store) error {
		_, _ = tx.write.PhotoWorkflowLog.Delete().Where(photoworkflowlog.WorkflowIDEQ(id)).Exec(ctx)
		return mapErr(tx.write.PhotoWorkflow.DeleteOneID(id).Exec(ctx), "delete photo workflow")
	})
}

func (r photoExtrasRepo) AddWorkflowLog(ctx context.Context, log *core.PhotoWorkflowLog) error {
	if log.ID.IsZero() {
		log.ID = core.NewID()
	}
	if log.Status == "" {
		log.Status = "ok"
	}
	now := time.Now().UTC()
	log.CreatedAt = now
	_, err := r.s.write.PhotoWorkflowLog.Create().
		SetID(log.ID).
		SetWorkflowID(log.WorkflowID).
		SetItemID(log.ItemID).
		SetStatus(log.Status).
		SetMessage(log.Message).
		SetCreatedAt(now).
		Save(ctx)
	return mapErr(err, "add photo workflow log")
}

func (r photoExtrasRepo) ListWorkflowLogs(ctx context.Context, workflowID core.ID, limit int) ([]core.PhotoWorkflowLog, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.s.read.PhotoWorkflowLog.Query().
		Where(photoworkflowlog.WorkflowIDEQ(workflowID)).
		Order(ent.Desc(photoworkflowlog.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo workflow logs")
	}
	out := make([]core.PhotoWorkflowLog, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoWorkflowLog{
			ID:         row.ID,
			WorkflowID: row.WorkflowID,
			ItemID:     row.ItemID,
			Status:     row.Status,
			Message:    row.Message,
			CreatedAt:  row.CreatedAt.UTC(),
		}
	}
	return out, nil
}

func toPhotoWorkflow(row *ent.PhotoWorkflow) core.PhotoWorkflow {
	return core.PhotoWorkflow{
		ID:          row.ID,
		OwnerID:     row.OwnerID,
		Name:        row.Name,
		Description: row.Description,
		Enabled:     row.Enabled,
		Trigger:     row.Trigger,
		FiltersJSON: row.FiltersJSON,
		ActionsJSON: row.ActionsJSON,
		CreatedAt:   row.CreatedAt.UTC(),
		UpdatedAt:   row.UpdatedAt.UTC(),
	}
}

func (r photoExtrasRepo) ReplaceIntegrityReports(ctx context.Context, kind string, reports []core.PhotoIntegrityReport) error {
	now := time.Now().UTC()
	return r.s.writeTx(ctx, func(tx *Store) error {
		del := tx.write.PhotoIntegrityReport.Delete()
		if kind != "" {
			del = del.Where(photointegrityreport.KindEQ(kind))
		}
		if _, err := del.Exec(ctx); err != nil {
			return mapErr(err, "clear old integrity reports")
		}
		for _, rep := range reports {
			id := rep.ID
			if id.IsZero() {
				id = core.NewID()
			}
			_, err := tx.write.PhotoIntegrityReport.Create().
				SetID(id).
				SetKind(rep.Kind).
				SetLibraryID(rep.LibraryID).
				SetNillableItemID(rep.ItemID).
				SetPath(rep.Path).
				SetExpectedHash(rep.ExpectedHash).
				SetActualHash(rep.ActualHash).
				SetFileSize(rep.FileSize).
				SetResolved(rep.Resolved).
				SetCreatedAt(now).
				Save(ctx)
			if err != nil {
				return mapErr(err, "insert integrity report")
			}
		}
		return nil
	})
}

func (r photoExtrasRepo) ListIntegrityReports(ctx context.Context, kind string, includeResolved bool, limit, offset int) ([]core.PhotoIntegrityReport, int, error) {
	q := r.s.read.PhotoIntegrityReport.Query()
	if kind != "" {
		q = q.Where(photointegrityreport.KindEQ(kind))
	}
	if !includeResolved {
		q = q.Where(photointegrityreport.ResolvedEQ(false))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "count integrity reports")
	}
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := q.Order(ent.Desc(photointegrityreport.FieldCreatedAt)).Offset(offset).Limit(limit).All(ctx)
	if err != nil {
		return nil, 0, mapErr(err, "list integrity reports")
	}
	out := make([]core.PhotoIntegrityReport, len(rows))
	for i, row := range rows {
		out[i] = toPhotoIntegrityReport(row)
	}
	return out, total, nil
}

func (r photoExtrasRepo) GetIntegrityReport(ctx context.Context, id core.ID) (core.PhotoIntegrityReport, error) {
	row, err := r.s.read.PhotoIntegrityReport.Get(ctx, id)
	if err != nil {
		return core.PhotoIntegrityReport{}, mapErr(err, "get integrity report")
	}
	return toPhotoIntegrityReport(row), nil
}

func (r photoExtrasRepo) MarkIntegrityResolved(ctx context.Context, ids ...core.ID) error {
	if len(ids) == 0 {
		return nil
	}
	for chunk := range slices.Chunk(ids, photoInChunk) {
		if _, err := r.s.write.PhotoIntegrityReport.Update().
			Where(photointegrityreport.IDIn(chunk...)).
			SetResolved(true).
			Save(ctx); err != nil {
			return mapErr(err, "mark integrity resolved")
		}
	}
	return nil
}

func toPhotoIntegrityReport(row *ent.PhotoIntegrityReport) core.PhotoIntegrityReport {
	return core.PhotoIntegrityReport{
		ID:           row.ID,
		Kind:         row.Kind,
		LibraryID:    row.LibraryID,
		ItemID:       row.ItemID,
		Path:         row.Path,
		ExpectedHash: row.ExpectedHash,
		ActualHash:   row.ActualHash,
		FileSize:     row.FileSize,
		Resolved:     row.Resolved,
		CreatedAt:    row.CreatedAt.UTC(),
	}
}

func (r photoExtrasRepo) RecordStorageMove(ctx context.Context, mv *core.PhotoStorageMove) error {
	if mv.ID.IsZero() {
		mv.ID = core.NewID()
	}
	if mv.Status == "" {
		mv.Status = "done"
	}
	now := time.Now().UTC()
	mv.CreatedAt = now
	_, err := r.s.write.PhotoStorageMove.Create().
		SetID(mv.ID).
		SetItemID(mv.ItemID).
		SetOldPath(mv.OldPath).
		SetNewPath(mv.NewPath).
		SetStatus(mv.Status).
		SetCreatedAt(now).
		Save(ctx)
	return mapErr(err, "record storage move")
}

func (r photoExtrasRepo) ListStorageMoves(ctx context.Context, limit int) ([]core.PhotoStorageMove, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.s.read.PhotoStorageMove.Query().
		Order(ent.Desc(photostoragemove.FieldCreatedAt)).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list storage moves")
	}
	out := make([]core.PhotoStorageMove, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoStorageMove{
			ID:        row.ID,
			ItemID:    row.ItemID,
			OldPath:   row.OldPath,
			NewPath:   row.NewPath,
			Status:    row.Status,
			CreatedAt: row.CreatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoExtrasRepo) SharePerson(ctx context.Context, personID, sharedWithUserID core.ID) error {
	exists, err := r.s.read.PhotoPersonShare.Query().Where(
		photopersonshare.PersonIDEQ(personID),
		photopersonshare.SharedWithUserIDEQ(sharedWithUserID),
	).Exist(ctx)
	if err != nil {
		return mapErr(err, "check person share")
	}
	if exists {
		return nil
	}
	_, err = r.s.write.PhotoPersonShare.Create().
		SetID(core.NewID()).
		SetPersonID(personID).
		SetSharedWithUserID(sharedWithUserID).
		SetCreatedAt(time.Now().UTC()).
		Save(ctx)
	return mapErr(err, "share person")
}

func (r photoExtrasRepo) UnsharePerson(ctx context.Context, personID, sharedWithUserID core.ID) error {
	_, err := r.s.write.PhotoPersonShare.Delete().Where(
		photopersonshare.PersonIDEQ(personID),
		photopersonshare.SharedWithUserIDEQ(sharedWithUserID),
	).Exec(ctx)
	return mapErr(err, "unshare person")
}

func (r photoExtrasRepo) ListSharedPeopleForUser(ctx context.Context, userID core.ID) ([]core.ID, error) {
	rows, err := r.s.read.PhotoPersonShare.Query().
		Where(photopersonshare.SharedWithUserIDEQ(userID)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list shared people")
	}
	out := make([]core.ID, len(rows))
	for i, row := range rows {
		out[i] = row.PersonID
	}
	return out, nil
}

func (r photoExtrasRepo) ListClusterGroups(ctx context.Context, userID core.ID) ([]core.PhotoClusterGroup, map[core.ID][]core.PhotoClusterGroupMember, error) {
	memRows, err := r.s.read.PhotoClusterGroupMember.Query().
		Where(photoclustergroupmember.UserIDEQ(userID)).
		All(ctx)
	if err != nil {
		return nil, nil, mapErr(err, "list user cluster memberships")
	}
	gidSet := make(map[core.ID]bool, len(memRows))
	gids := make([]core.ID, 0, len(memRows))
	for _, m := range memRows {
		if !gidSet[m.GroupID] {
			gidSet[m.GroupID] = true
			gids = append(gids, m.GroupID)
		}
	}
	ownRows, err := r.s.read.PhotoClusterGroup.Query().Where(photoclustergroup.OwnerIDEQ(userID)).All(ctx)
	if err != nil {
		return nil, nil, mapErr(err, "list owned cluster groups")
	}
	for _, g := range ownRows {
		if !gidSet[g.ID] {
			gidSet[g.ID] = true
			gids = append(gids, g.ID)
		}
	}
	if len(gids) == 0 {
		return nil, map[core.ID][]core.PhotoClusterGroupMember{}, nil
	}
	gRows, err := r.s.read.PhotoClusterGroup.Query().Where(photoclustergroup.IDIn(gids...)).All(ctx)
	if err != nil {
		return nil, nil, mapErr(err, "load cluster groups")
	}
	allMems, err := r.s.read.PhotoClusterGroupMember.Query().Where(photoclustergroupmember.GroupIDIn(gids...)).All(ctx)
	if err != nil {
		return nil, nil, mapErr(err, "load cluster group members")
	}
	groups := make([]core.PhotoClusterGroup, len(gRows))
	for i, g := range gRows {
		groups[i] = core.PhotoClusterGroup{
			ID:        g.ID,
			Name:      g.Name,
			OwnerID:   g.OwnerID,
			CreatedAt: g.CreatedAt.UTC(),
		}
	}
	membersMap := make(map[core.ID][]core.PhotoClusterGroupMember, len(groups))
	for _, m := range allMems {
		membersMap[m.GroupID] = append(membersMap[m.GroupID], core.PhotoClusterGroupMember{
			GroupID:   m.GroupID,
			UserID:    m.UserID,
			Status:    m.Status,
			CreatedAt: m.CreatedAt.UTC(),
		})
	}
	return groups, membersMap, nil
}

func (r photoExtrasRepo) CreateClusterGroup(ctx context.Context, g *core.PhotoClusterGroup) error {
	if g.ID.IsZero() {
		g.ID = core.NewID()
	}
	now := time.Now().UTC()
	g.CreatedAt = now
	return r.s.writeTx(ctx, func(tx *Store) error {
		if _, err := tx.write.PhotoClusterGroup.Create().
			SetID(g.ID).
			SetName(g.Name).
			SetOwnerID(g.OwnerID).
			SetCreatedAt(now).
			Save(ctx); err != nil {
			return mapErr(err, "create cluster group")
		}
		_, err := tx.write.PhotoClusterGroupMember.Create().
			SetID(core.NewID()).
			SetGroupID(g.ID).
			SetUserID(g.OwnerID).
			SetStatus("active").
			SetCreatedAt(now).
			Save(ctx)
		return mapErr(err, "add cluster group owner")
	})
}

func (r photoExtrasRepo) UpsertClusterGroupMember(ctx context.Context, m *core.PhotoClusterGroupMember) error {
	if m.Status == "" {
		m.Status = "active"
	}
	now := time.Now().UTC()
	existing, err := r.s.read.PhotoClusterGroupMember.Query().Where(
		photoclustergroupmember.GroupIDEQ(m.GroupID),
		photoclustergroupmember.UserIDEQ(m.UserID),
	).First(ctx)
	if err != nil && !ent.IsNotFound(err) {
		return mapErr(err, "query cluster group member")
	}
	if existing == nil {
		m.CreatedAt = now
		_, err = r.s.write.PhotoClusterGroupMember.Create().
			SetID(core.NewID()).
			SetGroupID(m.GroupID).
			SetUserID(m.UserID).
			SetStatus(m.Status).
			SetCreatedAt(now).
			Save(ctx)
		return mapErr(err, "add cluster group member")
	}
	m.CreatedAt = existing.CreatedAt.UTC()
	_, err = r.s.write.PhotoClusterGroupMember.UpdateOneID(existing.ID).SetStatus(m.Status).Save(ctx)
	return mapErr(err, "update cluster group member")
}

func (r photoExtrasRepo) JoinClusterGroup(ctx context.Context, groupID, userID core.ID) error {
	// P0-04: Enforce that the cluster group exists AND the caller was explicitly
	// invited (status="invited" or already "active"); never auto-join uninvited users.
	if _, err := r.s.read.PhotoClusterGroup.Get(ctx, groupID); err != nil {
		return mapErr(err, "get cluster group")
	}
	existing, err := r.s.read.PhotoClusterGroupMember.Query().Where(
		photoclustergroupmember.GroupIDEQ(groupID),
		photoclustergroupmember.UserIDEQ(userID),
	).First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return fmt.Errorf("%w: you are not invited to this cluster group", core.ErrForbidden)
		}
		return mapErr(err, "query cluster group invitation")
	}
	if existing.Status == "active" {
		return nil
	}
	if existing.Status != "invited" {
		return fmt.Errorf("%w: cluster group membership is not pending invitation", core.ErrForbidden)
	}
	_, err = r.s.write.PhotoClusterGroupMember.UpdateOneID(existing.ID).SetStatus("active").Save(ctx)
	return mapErr(err, "accept cluster group invitation")
}

func (r photoExtrasRepo) RemoveClusterGroupMember(ctx context.Context, groupID, userID core.ID) error {
	_, err := r.s.write.PhotoClusterGroupMember.Delete().Where(
		photoclustergroupmember.GroupIDEQ(groupID),
		photoclustergroupmember.UserIDEQ(userID),
	).Exec(ctx)
	return mapErr(err, "remove cluster group member")
}
