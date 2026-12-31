package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetedit"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetexif"
	"github.com/mavioai/mavio/libs/store/internal/ent/assetocr"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoactivity"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoalbum"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoalbumasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoalbummember"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoasset"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoassetmetadata"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoface"
	"github.com/mavioai/mavio/libs/store/internal/ent/photomemory"
	"github.com/mavioai/mavio/libs/store/internal/ent/photopartner"
	"github.com/mavioai/mavio/libs/store/internal/ent/photoperson"
	"github.com/mavioai/mavio/libs/store/internal/ent/photopersonshare"
	"github.com/mavioai/mavio/libs/store/internal/ent/photosharedlink"
	"github.com/mavioai/mavio/libs/store/internal/ent/photostack"
	"github.com/mavioai/mavio/libs/store/internal/ent/photosynccursor"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototag"
	"github.com/mavioai/mavio/libs/store/internal/ent/phototombstone"
)

type photoAlbumsRepo struct{ s *Store }

func (r photoAlbumsRepo) Get(ctx context.Context, albumID core.ID) (core.PhotoAlbum, error) {
	a, err := r.s.read.PhotoAlbum.Get(ctx, albumID)
	if err != nil {
		return core.PhotoAlbum{}, mapErr(err, "get photo album "+albumID.String())
	}
	return toPhotoAlbum(a), nil
}

func (r photoAlbumsRepo) ListForUser(ctx context.Context, userID core.ID, homeMemberIDs []core.ID) ([]core.PhotoAlbum, error) {
	memberRows, err := r.s.read.PhotoAlbumMember.Query().Where(photoalbummember.UserIDEQ(userID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list album memberships")
	}
	memberAlbumIDs := make([]core.ID, len(memberRows))
	for i, m := range memberRows {
		memberAlbumIDs[i] = m.AlbumID
	}

	all, err := r.s.read.PhotoAlbum.Query().
		Order(ent.Desc(photoalbum.FieldPinned), ent.Desc(photoalbum.FieldUpdatedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo albums")
	}
	memberSet := make(map[core.ID]bool, len(memberAlbumIDs))
	for _, id := range memberAlbumIDs {
		memberSet[id] = true
	}
	homeSet := make(map[core.ID]bool, len(homeMemberIDs))
	for _, id := range homeMemberIDs {
		homeSet[id] = true
	}

	out := make([]core.PhotoAlbum, 0, len(all))
	for _, a := range all {
		if a.OwnerID == userID || memberSet[a.ID] || (a.AutoHome && homeSet[a.OwnerID]) {
			out = append(out, toPhotoAlbum(a))
		}
	}
	return out, nil
}

func (r photoAlbumsRepo) Create(ctx context.Context, album *core.PhotoAlbum) error {
	if album.ID.IsZero() {
		album.ID = core.NewID()
	}
	if album.SortOrder == "" {
		album.SortOrder = core.PhotoAlbumSortTakenDesc
	}
	if err := album.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	album.CreatedAt = now
	album.UpdatedAt = now
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		album.UpdateSeq = seq
		created, err := tx.write.PhotoAlbum.Create().
			SetID(album.ID).
			SetOwnerID(album.OwnerID).
			SetName(album.Name).
			SetDescription(album.Description).
			SetNillableCoverItemID(album.CoverItemID).
			SetSortOrder(string(album.SortOrder)).
			SetPinned(album.Pinned).
			SetActivityEnabled(album.ActivityEnabled).
			SetIsSmart(album.IsSmart).
			SetSmartRuleJSON(album.SmartRuleJSON).
			SetAutoHome(album.AutoHome).
			SetNillableStartDate(album.StartDate).
			SetNillableEndDate(album.EndDate).
			SetAssetCount(album.AssetCount).
			SetUpdateSeq(seq).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Save(ctx)
		if err != nil {
			return mapErr(err, "create photo album")
		}
		_, err = tx.write.PhotoAlbumMember.Create().
			SetID(core.NewID()).
			SetAlbumID(album.ID).
			SetUserID(album.OwnerID).
			SetRole(string(core.PhotoAlbumRoleOwner)).
			SetCreatedAt(now).
			SetUpdateSeq(seq).
			Save(ctx)
		if err != nil {
			return mapErr(err, "create owner album membership")
		}
		*album = toPhotoAlbum(created)
		return nil
	})
}

func (r photoAlbumsRepo) Update(ctx context.Context, album *core.PhotoAlbum) error {
	if err := album.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		up := tx.write.PhotoAlbum.UpdateOneID(album.ID).
			SetName(album.Name).
			SetDescription(album.Description).
			SetSortOrder(string(album.SortOrder)).
			SetPinned(album.Pinned).
			SetActivityEnabled(album.ActivityEnabled).
			SetIsSmart(album.IsSmart).
			SetSmartRuleJSON(album.SmartRuleJSON).
			SetAutoHome(album.AutoHome).
			SetUpdateSeq(seq).
			SetUpdatedAt(now)
		if album.CoverItemID != nil && !album.CoverItemID.IsZero() {
			up.SetCoverItemID(*album.CoverItemID)
		} else {
			up.ClearCoverItemID()
		}
		updated, err := up.Save(ctx)
		if err != nil {
			return mapErr(err, "update photo album")
		}
		*album = toPhotoAlbum(updated)
		return nil
	})
}

func (r photoAlbumsRepo) Delete(ctx context.Context, albumID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		a, err := tx.write.PhotoAlbum.Get(ctx, albumID)
		if err != nil {
			return mapErr(err, "get album for delete")
		}
		_, _ = tx.write.PhotoAlbumAsset.Delete().Where(photoalbumasset.AlbumIDEQ(albumID)).Exec(ctx)
		_, _ = tx.write.PhotoAlbumMember.Delete().Where(photoalbummember.AlbumIDEQ(albumID)).Exec(ctx)
		_, _ = tx.write.PhotoActivity.Delete().Where(photoactivity.AlbumIDEQ(albumID)).Exec(ctx)
		if err := recordPhotoTombstone(ctx, tx, a.OwnerID, core.PhotoSyncAlbums, albumID.String(), seq); err != nil {
			return mapErr(err, "record album tombstone")
		}
		return mapErr(tx.write.PhotoAlbum.DeleteOneID(albumID).Exec(ctx), "delete photo album")
	})
}

func (r photoAlbumsRepo) AddAssets(ctx context.Context, albumID, addedBy core.ID, itemIDs []core.ID) (int, error) {
	if len(itemIDs) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	added := 0
	err := r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		existing, err := tx.write.PhotoAlbumAsset.Query().Where(photoalbumasset.AlbumIDEQ(albumID)).All(ctx)
		if err != nil {
			return mapErr(err, "list existing album assets")
		}
		seen := make(map[core.ID]bool, len(existing))
		maxPos := 0
		for _, e := range existing {
			seen[e.ItemID] = true
			if e.Position > maxPos {
				maxPos = e.Position
			}
		}
		for _, itemID := range itemIDs {
			if seen[itemID] {
				continue
			}
			seen[itemID] = true
			maxPos++
			if _, err := tx.write.PhotoAlbumAsset.Create().
				SetID(core.NewID()).
				SetAlbumID(albumID).
				SetItemID(itemID).
				SetAddedByUserID(addedBy).
				SetPosition(maxPos).
				SetAddedAt(now).
				SetUpdateSeq(seq).
				Save(ctx); err != nil {
				return mapErr(err, "add album asset")
			}
			added++
		}
		return refreshAlbumStats(ctx, tx, albumID, seq, now)
	})
	return added, err
}

func (r photoAlbumsRepo) RemoveAssets(ctx context.Context, albumID core.ID, itemIDs []core.ID) error {
	if len(itemIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		album, err := tx.write.PhotoAlbum.Get(ctx, albumID)
		if err != nil {
			return mapErr(err, "get album for remove assets")
		}
		for chunk := range slices.Chunk(itemIDs, photoInChunk) {
			if _, err := tx.write.PhotoAlbumAsset.Delete().Where(
				photoalbumasset.AlbumIDEQ(albumID),
				photoalbumasset.ItemIDIn(chunk...),
			).Exec(ctx); err != nil {
				return mapErr(err, "remove album assets")
			}
			for _, itemID := range chunk {
				_ = recordPhotoTombstone(ctx, tx, album.OwnerID, core.PhotoSyncAlbumAssets, albumID.String()+":"+itemID.String(), seq)
			}
		}
		return refreshAlbumStats(ctx, tx, albumID, seq, now)
	})
}

func (r photoAlbumsRepo) ReorderAssets(ctx context.Context, albumID core.ID, orderedItemIDs []core.ID) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for idx, itemID := range orderedItemIDs {
			_, err := tx.write.PhotoAlbumAsset.Update().
				Where(photoalbumasset.AlbumIDEQ(albumID), photoalbumasset.ItemIDEQ(itemID)).
				SetPosition(idx + 1).
				SetUpdateSeq(seq).
				Save(ctx)
			if err != nil {
				return mapErr(err, "reorder album assets")
			}
		}
		_, err := tx.write.PhotoAlbum.UpdateOneID(albumID).
			SetSortOrder(string(core.PhotoAlbumSortCustom)).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		return mapErr(err, "set custom album order")
	})
}

func refreshAlbumStats(ctx context.Context, tx *Store, albumID core.ID, seq int64, now time.Time) error {
	links, err := tx.write.PhotoAlbumAsset.Query().Where(photoalbumasset.AlbumIDEQ(albumID)).Order(ent.Asc(photoalbumasset.FieldPosition)).All(ctx)
	if err != nil {
		return mapErr(err, "refresh album links")
	}
	album, err := tx.write.PhotoAlbum.Get(ctx, albumID)
	if err != nil {
		return mapErr(err, "load album for stats")
	}
	up := tx.write.PhotoAlbum.UpdateOneID(albumID).
		SetAssetCount(len(links)).
		SetUpdateSeq(seq).
		SetUpdatedAt(now)
	if len(links) == 0 {
		up.ClearStartDate().ClearEndDate()
	} else {
		ids := make([]core.ID, len(links))
		for i, l := range links {
			ids[i] = l.ItemID
		}
		var assets []*ent.PhotoAsset
		for chunk := range slices.Chunk(ids, photoInChunk) {
			part, err := tx.write.PhotoAsset.Query().Where(photoasset.IDIn(chunk...)).All(ctx)
			if err == nil {
				assets = append(assets, part...)
			}
		}
		if len(assets) > 0 {
			minT, maxT := assets[0].TakenAt, assets[0].TakenAt
			for _, a := range assets[1:] {
				if a.TakenAt.Before(minT) {
					minT = a.TakenAt
				}
				if a.TakenAt.After(maxT) {
					maxT = a.TakenAt
				}
			}
			up.SetStartDate(minT.UTC()).SetEndDate(maxT.UTC())
			if album.CoverItemID == nil {
				up.SetCoverItemID(links[0].ItemID)
			}
		}
	}
	_, err = up.Save(ctx)
	return mapErr(err, "save album stats")
}

func (r photoAlbumsRepo) ListAssetIDs(ctx context.Context, albumID core.ID) ([]core.ID, error) {
	rows, err := r.s.read.PhotoAlbumAsset.Query().
		Where(photoalbumasset.AlbumIDEQ(albumID)).
		Order(ent.Asc(photoalbumasset.FieldPosition), ent.Asc(photoalbumasset.FieldAddedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list album asset ids")
	}
	out := make([]core.ID, len(rows))
	for i, row := range rows {
		out[i] = row.ItemID
	}
	return out, nil
}

func (r photoAlbumsRepo) ListAlbumsForAsset(ctx context.Context, itemID core.ID) ([]core.PhotoAlbum, error) {
	links, err := r.s.read.PhotoAlbumAsset.Query().Where(photoalbumasset.ItemIDEQ(itemID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list albums for asset")
	}
	if len(links) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(links))
	for i, l := range links {
		ids[i] = l.AlbumID
	}
	rows, err := r.s.read.PhotoAlbum.Query().Where(photoalbum.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "load asset albums")
	}
	out := make([]core.PhotoAlbum, len(rows))
	for i, row := range rows {
		out[i] = toPhotoAlbum(row)
	}
	return out, nil
}

func (r photoAlbumsRepo) ListMembers(ctx context.Context, albumID core.ID) ([]core.PhotoAlbumMember, error) {
	rows, err := r.s.read.PhotoAlbumMember.Query().Where(photoalbummember.AlbumIDEQ(albumID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list album members")
	}
	out := make([]core.PhotoAlbumMember, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoAlbumMember{
			AlbumID:   row.AlbumID,
			UserID:    row.UserID,
			Role:      core.PhotoAlbumRole(row.Role),
			CreatedAt: row.CreatedAt.UTC(),
			UpdateSeq: row.UpdateSeq,
		}
	}
	return out, nil
}

func (r photoAlbumsRepo) UpsertMembers(ctx context.Context, albumID core.ID, members []core.PhotoAlbumMember) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for _, m := range members {
			existing, err := tx.write.PhotoAlbumMember.Query().Where(
				photoalbummember.AlbumIDEQ(albumID),
				photoalbummember.UserIDEQ(m.UserID),
			).First(ctx)
			if err != nil && !ent.IsNotFound(err) {
				return mapErr(err, "query album member")
			}
			role := m.Role
			if role == "" {
				role = core.PhotoAlbumRoleViewer
			}
			if existing == nil {
				_, err = tx.write.PhotoAlbumMember.Create().
					SetID(core.NewID()).
					SetAlbumID(albumID).
					SetUserID(m.UserID).
					SetRole(string(role)).
					SetCreatedAt(now).
					SetUpdateSeq(seq).
					Save(ctx)
			} else if existing.Role != string(core.PhotoAlbumRoleOwner) {
				_, err = tx.write.PhotoAlbumMember.UpdateOneID(existing.ID).
					SetRole(string(role)).
					SetUpdateSeq(seq).
					Save(ctx)
			}
			if err != nil {
				return mapErr(err, "upsert album member")
			}
		}
		return nil
	})
}

func (r photoAlbumsRepo) RemoveMember(ctx context.Context, albumID, userID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		n, err := tx.write.PhotoAlbumMember.Delete().Where(
			photoalbummember.AlbumIDEQ(albumID),
			photoalbummember.UserIDEQ(userID),
			photoalbummember.RoleNEQ(string(core.PhotoAlbumRoleOwner)),
		).Exec(ctx)
		if err != nil {
			return mapErr(err, "remove album member")
		}
		if n > 0 {
			entityID := albumID.String() + ":" + userID.String()
			_ = recordPhotoTombstone(ctx, tx, userID, core.PhotoSyncAlbumMembers, entityID, seq)
			if album, aerr := tx.write.PhotoAlbum.Get(ctx, albumID); aerr == nil {
				_ = recordPhotoTombstone(ctx, tx, album.OwnerID, core.PhotoSyncAlbumMembers, entityID, seq)
			}
		}
		return nil
	})
}

func (r photoAlbumsRepo) GetActivity(ctx context.Context, activityID core.ID) (core.PhotoActivity, error) {
	row, err := r.s.read.PhotoActivity.Get(ctx, activityID)
	if err != nil {
		return core.PhotoActivity{}, mapErr(err, "get album activity "+activityID.String())
	}
	return core.PhotoActivity{
		ID:        row.ID,
		AlbumID:   row.AlbumID,
		ItemID:    row.ItemID,
		UserID:    row.UserID,
		Kind:      core.PhotoActivityKind(row.Kind),
		Comment:   row.Comment,
		CreatedAt: row.CreatedAt.UTC(),
	}, nil
}

func (r photoAlbumsRepo) ListActivities(ctx context.Context, albumID core.ID, itemID *core.ID) ([]core.PhotoActivity, error) {
	q := r.s.read.PhotoActivity.Query().Where(photoactivity.AlbumIDEQ(albumID))
	if itemID != nil && !itemID.IsZero() {
		q = q.Where(photoactivity.ItemIDEQ(*itemID))
	}
	rows, err := q.Order(ent.Asc(photoactivity.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list album activities")
	}
	out := make([]core.PhotoActivity, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoActivity{
			ID:        row.ID,
			AlbumID:   row.AlbumID,
			ItemID:    row.ItemID,
			UserID:    row.UserID,
			Kind:      core.PhotoActivityKind(row.Kind),
			Comment:   row.Comment,
			CreatedAt: row.CreatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoAlbumsRepo) AddActivity(ctx context.Context, act *core.PhotoActivity) error {
	if act.ID.IsZero() {
		act.ID = core.NewID()
	}
	if act.Kind == core.PhotoActivityComment && act.Comment == "" {
		return fmt.Errorf("%w: comment cannot be empty", core.ErrInvalid)
	}
	now := time.Now().UTC()
	act.CreatedAt = now
	return r.s.writeTx(ctx, func(tx *Store) error {
		// Prevent duplicate likes from the same user on the same album/item.
		if act.Kind == core.PhotoActivityLike {
			q := tx.write.PhotoActivity.Query().Where(
				photoactivity.AlbumIDEQ(act.AlbumID),
				photoactivity.UserIDEQ(act.UserID),
				photoactivity.KindEQ(string(core.PhotoActivityLike)),
			)
			if act.ItemID != nil {
				q = q.Where(photoactivity.ItemIDEQ(*act.ItemID))
			} else {
				q = q.Where(photoactivity.ItemIDIsNil())
			}
			if existing, err := q.First(ctx); err == nil {
				act.ID = existing.ID
				act.CreatedAt = existing.CreatedAt.UTC()
				return nil
			}
		}
		_, err := tx.write.PhotoActivity.Create().
			SetID(act.ID).
			SetAlbumID(act.AlbumID).
			SetNillableItemID(act.ItemID).
			SetUserID(act.UserID).
			SetKind(string(act.Kind)).
			SetComment(act.Comment).
			SetCreatedAt(now).
			Save(ctx)
		return mapErr(err, "add album activity")
	})
}

func (r photoAlbumsRepo) DeleteActivity(ctx context.Context, activityID core.ID) error {
	return mapErr(r.s.write.PhotoActivity.DeleteOneID(activityID).Exec(ctx), "delete album activity")
}

// --- PhotoPeople ---

type photoPeopleRepo struct{ s *Store }

func (r photoPeopleRepo) Get(ctx context.Context, personID core.ID) (core.PhotoPerson, error) {
	p, err := r.s.read.PhotoPerson.Get(ctx, personID)
	if err != nil {
		return core.PhotoPerson{}, mapErr(err, "get photo person "+personID.String())
	}
	cnt, _ := r.s.read.PhotoFace.Query().
		Where(photoface.PersonIDEQ(personID), photoface.HiddenEQ(false), photoFaceVisibleAssetPred()).
		Count(ctx)
	res := toPhotoPerson(p)
	res.AssetCount = cnt
	return res, nil
}

func (r photoPeopleRepo) List(ctx context.Context, ownerID core.ID, includeHidden bool) ([]core.PhotoPerson, error) {
	q := r.s.read.PhotoPerson.Query().Where(photoperson.OwnerIDEQ(ownerID))
	if !includeHidden {
		q = q.Where(photoperson.HiddenEQ(false))
	}
	rows, err := q.Order(ent.Desc(photoperson.FieldFavorite), ent.Asc(photoperson.FieldName)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo people")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	faces, err := r.s.fetchFacesByPersonIDs(ctx, ids)
	counts := make(map[core.ID]int, len(rows))
	if err == nil {
		for _, f := range faces {
			if f.PersonID != nil {
				counts[*f.PersonID]++
			}
		}
	}
	out := make([]core.PhotoPerson, len(rows))
	for i, row := range rows {
		p := toPhotoPerson(row)
		p.AssetCount = counts[row.ID]
		out[i] = p
	}
	slices.SortStableFunc(out, func(a, b core.PhotoPerson) int {
		if a.Favorite != b.Favorite {
			if a.Favorite {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.AssetCount, a.AssetCount)
	})
	return out, nil
}

func (r photoPeopleRepo) Create(ctx context.Context, p *core.PhotoPerson) error {
	if p.ID.IsZero() {
		p.ID = core.NewID()
	}
	now := time.Now().UTC()
	p.CreatedAt = now
	p.UpdatedAt = now
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		p.UpdateSeq = seq
		created, err := tx.write.PhotoPerson.Create().
			SetID(p.ID).
			SetOwnerID(p.OwnerID).
			SetName(p.Name).
			SetNillableBirthDate(p.BirthDate).
			SetNillableCoverFaceID(p.CoverFaceID).
			SetNillableLinkedUserID(p.LinkedUserID).
			SetHidden(p.Hidden).
			SetFavorite(p.Favorite).
			SetIsPet(p.IsPet).
			SetUpdateSeq(seq).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Save(ctx)
		if err != nil {
			return mapErr(err, "create photo person")
		}
		*p = toPhotoPerson(created)
		return nil
	})
}

func (r photoPeopleRepo) Update(ctx context.Context, p *core.PhotoPerson) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		up := tx.write.PhotoPerson.UpdateOneID(p.ID).
			SetName(p.Name).
			SetHidden(p.Hidden).
			SetFavorite(p.Favorite).
			SetIsPet(p.IsPet).
			SetUpdateSeq(seq).
			SetUpdatedAt(now)
		if p.BirthDate != nil {
			up.SetBirthDate(p.BirthDate.UTC())
		} else {
			up.ClearBirthDate()
		}
		if p.CoverFaceID != nil && !p.CoverFaceID.IsZero() {
			up.SetCoverFaceID(*p.CoverFaceID)
		}
		if p.LinkedUserID != nil && !p.LinkedUserID.IsZero() {
			up.SetLinkedUserID(*p.LinkedUserID)
		} else {
			up.ClearLinkedUserID()
		}
		updated, err := up.Save(ctx)
		if err != nil {
			return mapErr(err, "update photo person")
		}
		*p = toPhotoPerson(updated)
		return nil
	})
}

func (r photoPeopleRepo) Delete(ctx context.Context, personID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		p, err := tx.write.PhotoPerson.Get(ctx, personID)
		if err != nil {
			return mapErr(err, "get photo person for delete")
		}
		_, _ = tx.write.PhotoFace.Update().Where(photoface.PersonIDEQ(personID)).ClearPersonID().SetUpdateSeq(seq).Save(ctx)
		// P2-03: Cascade-delete person share records so ListSharedPeopleForUser never returns dangling IDs.
		if _, err := tx.write.PhotoPersonShare.Delete().Where(photopersonshare.PersonIDEQ(personID)).Exec(ctx); err != nil {
			return mapErr(err, "delete photo person shares")
		}
		if err := recordPhotoTombstone(ctx, tx, p.OwnerID, core.PhotoSyncPeople, personID.String(), seq); err != nil {
			return mapErr(err, "record person tombstone")
		}
		return mapErr(tx.write.PhotoPerson.DeleteOneID(personID).Exec(ctx), "delete photo person")
	})
}

func (r photoPeopleRepo) Merge(ctx context.Context, targetID core.ID, sourceIDs []core.ID) error {
	if len(sourceIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		target, err := tx.write.PhotoPerson.Get(ctx, targetID)
		if err != nil {
			return mapErr(err, "get merge target person")
		}
		filtered := make([]core.ID, 0, len(sourceIDs))
		for _, id := range sourceIDs {
			if id != targetID {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) == 0 {
			return nil
		}
		for chunk := range slices.Chunk(filtered, photoInChunk) {
			if _, err := tx.write.PhotoFace.Update().
				Where(photoface.PersonIDIn(chunk...)).
				SetPersonID(targetID).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx); err != nil {
				return mapErr(err, "reassign merged faces")
			}
			// P2-03: Clean up photo_person_shares for merged source people.
			if _, err := tx.write.PhotoPersonShare.Delete().
				Where(photopersonshare.PersonIDIn(chunk...)).
				Exec(ctx); err != nil {
				return mapErr(err, "delete merged person shares")
			}
			for _, sid := range chunk {
				_ = recordPhotoTombstone(ctx, tx, target.OwnerID, core.PhotoSyncPeople, sid.String(), seq)
			}
			if _, err := tx.write.PhotoPerson.Delete().Where(photoperson.IDIn(chunk...)).Exec(ctx); err != nil {
				return mapErr(err, "delete merged people")
			}
		}
		return nil
	})
}

func (r photoPeopleRepo) GetFace(ctx context.Context, faceID core.ID) (core.PhotoFace, error) {
	row, err := r.s.read.PhotoFace.Get(ctx, faceID)
	if err != nil {
		return core.PhotoFace{}, mapErr(err, "get photo face "+faceID.String())
	}
	return toPhotoFace(row), nil
}

func (r photoPeopleRepo) ListFacesForAsset(ctx context.Context, itemID core.ID) ([]core.PhotoFace, error) {
	rows, err := r.s.read.PhotoFace.Query().Where(photoface.ItemIDEQ(itemID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list asset faces")
	}
	out := make([]core.PhotoFace, len(rows))
	for i, row := range rows {
		out[i] = toPhotoFace(row)
	}
	return out, nil
}

func (r photoPeopleRepo) ListFacesForPerson(ctx context.Context, personID core.ID) ([]core.PhotoFace, error) {
	rows, err := r.s.read.PhotoFace.Query().
		Where(photoface.PersonIDEQ(personID), photoface.HiddenEQ(false), photoFaceVisibleAssetPred()).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list person faces")
	}
	out := make([]core.PhotoFace, len(rows))
	for i, row := range rows {
		out[i] = toPhotoFace(row)
	}
	return out, nil
}

func (r photoPeopleRepo) ListAllFaces(ctx context.Context, ownerID core.ID) ([]core.PhotoFace, error) {
	assets, err := r.s.read.PhotoAsset.Query().Where(photoasset.OwnerIDEQ(ownerID)).Select(photoasset.FieldID).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list owner assets for faces")
	}
	if len(assets) == 0 {
		return nil, nil
	}
	ids := make([]core.ID, len(assets))
	for i, a := range assets {
		ids[i] = a.ID
	}
	rows, err := r.s.fetchFacesByItemIDs(ctx, ids)
	if err != nil {
		return nil, mapErr(err, "list owner faces")
	}
	out := make([]core.PhotoFace, len(rows))
	for i, row := range rows {
		out[i] = toPhotoFace(row)
	}
	return out, nil
}

func (r photoPeopleRepo) UpsertFace(ctx context.Context, face *core.PhotoFace) error {
	if face.ID.IsZero() {
		face.ID = core.NewID()
	}
	if face.Source == "" {
		face.Source = core.PhotoFaceSourceML
	}
	now := time.Now().UTC()
	face.UpdatedAt = now
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		face.UpdateSeq = seq
		exists, err := tx.write.PhotoFace.Query().Where(photoface.IDEQ(face.ID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "check photo face")
		}
		if !exists {
			_, err = tx.write.PhotoFace.Create().
				SetID(face.ID).
				SetItemID(face.ItemID).
				SetNillablePersonID(face.PersonID).
				SetX1(face.X1).SetY1(face.Y1).
				SetX2(face.X2).SetY2(face.Y2).
				SetSource(string(face.Source)).
				SetScore(face.Score).
				SetHidden(face.Hidden).
				SetEmbedding(face.Embedding).
				SetUpdateSeq(seq).
				SetUpdatedAt(now).
				Save(ctx)
			return mapErr(err, "create photo face")
		}
		up := tx.write.PhotoFace.UpdateOneID(face.ID).
			SetX1(face.X1).SetY1(face.Y1).
			SetX2(face.X2).SetY2(face.Y2).
			SetScore(face.Score).
			SetHidden(face.Hidden).
			SetEmbedding(face.Embedding).
			SetUpdateSeq(seq).
			SetUpdatedAt(now)
		if face.PersonID != nil {
			up.SetPersonID(*face.PersonID)
		} else {
			up.ClearPersonID()
		}
		_, err = up.Save(ctx)
		return mapErr(err, "update photo face")
	})
}

func (r photoPeopleRepo) ReassignFaces(ctx context.Context, faceIDs []core.ID, personID *core.ID) error {
	if len(faceIDs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		for chunk := range slices.Chunk(faceIDs, photoInChunk) {
			up := tx.write.PhotoFace.Update().Where(photoface.IDIn(chunk...)).SetUpdateSeq(seq).SetUpdatedAt(now)
			if personID != nil && !personID.IsZero() {
				up.SetPersonID(*personID)
			} else {
				up.ClearPersonID()
			}
			if _, err := up.Save(ctx); err != nil {
				return mapErr(err, "reassign faces")
			}
		}
		return nil
	})
}

func (r photoPeopleRepo) DeleteFace(ctx context.Context, faceID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		f, err := tx.write.PhotoFace.Get(ctx, faceID)
		if err != nil {
			return mapErr(err, "get photo face for delete")
		}
		if err := tx.write.PhotoFace.DeleteOneID(faceID).Exec(ctx); err != nil {
			return mapErr(err, "delete photo face")
		}
		if pa, perr := tx.write.PhotoAsset.Get(ctx, f.ItemID); perr == nil {
			_ = recordPhotoTombstone(ctx, tx, pa.OwnerID, core.PhotoSyncFaces, faceID.String(), seq)
		}
		return nil
	})
}

// --- PhotoShares ---

type photoSharesRepo struct{ s *Store }

func (r photoSharesRepo) ListPartners(ctx context.Context, userID core.ID) ([]core.PhotoPartner, error) {
	rows, err := r.s.read.PhotoPartner.Query().Where(
		photopartner.Or(
			photopartner.SharedByIDEQ(userID),
			photopartner.SharedWithIDEQ(userID),
		),
	).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo partners")
	}
	out := make([]core.PhotoPartner, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoPartner{
			SharedByID:   row.SharedByID,
			SharedWithID: row.SharedWithID,
			InTimeline:   row.InTimeline,
			CreatedAt:    row.CreatedAt.UTC(),
			UpdateSeq:    row.UpdateSeq,
		}
	}
	return out, nil
}

func (r photoSharesRepo) UpsertPartner(ctx context.Context, p *core.PhotoPartner) error {
	if p.SharedByID == p.SharedWithID {
		return fmt.Errorf("%w: cannot share with self", core.ErrInvalid)
	}
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		p.UpdateSeq = seq
		existing, err := tx.write.PhotoPartner.Query().Where(
			photopartner.SharedByIDEQ(p.SharedByID),
			photopartner.SharedWithIDEQ(p.SharedWithID),
		).First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			return mapErr(err, "query photo partner")
		}
		if existing == nil {
			p.CreatedAt = now
			_, err = tx.write.PhotoPartner.Create().
				SetID(core.NewID()).
				SetSharedByID(p.SharedByID).
				SetSharedWithID(p.SharedWithID).
				SetInTimeline(p.InTimeline).
				SetCreatedAt(now).
				SetUpdateSeq(seq).
				Save(ctx)
			return mapErr(err, "create photo partner")
		}
		p.CreatedAt = existing.CreatedAt.UTC()
		_, err = tx.write.PhotoPartner.UpdateOneID(existing.ID).
			SetInTimeline(p.InTimeline).
			SetUpdateSeq(seq).
			Save(ctx)
		return mapErr(err, "update photo partner")
	})
}

func (r photoSharesRepo) UpdatePartnerTimeline(ctx context.Context, sharedByID, sharedWithID core.ID, inTimeline bool) (core.PhotoPartner, error) {
	var out core.PhotoPartner
	err := r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		existing, err := tx.write.PhotoPartner.Query().Where(
			photopartner.SharedByIDEQ(sharedByID),
			photopartner.SharedWithIDEQ(sharedWithID),
		).First(ctx)
		if err != nil {
			return mapErr(err, "find existing photo partner")
		}
		updated, err := tx.write.PhotoPartner.UpdateOneID(existing.ID).
			SetInTimeline(inTimeline).
			SetUpdateSeq(seq).
			Save(ctx)
		if err != nil {
			return mapErr(err, "update photo partner timeline")
		}
		out = core.PhotoPartner{
			SharedByID:   updated.SharedByID,
			SharedWithID: updated.SharedWithID,
			InTimeline:   updated.InTimeline,
			CreatedAt:    updated.CreatedAt.UTC(),
			UpdateSeq:    updated.UpdateSeq,
		}
		return nil
	})
	return out, err
}

func (r photoSharesRepo) DeletePartner(ctx context.Context, sharedByID, sharedWithID core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		n, err := tx.write.PhotoPartner.Delete().Where(
			photopartner.SharedByIDEQ(sharedByID),
			photopartner.SharedWithIDEQ(sharedWithID),
		).Exec(ctx)
		if err != nil {
			return mapErr(err, "delete photo partner")
		}
		if n > 0 {
			entityID := sharedByID.String() + ":" + sharedWithID.String()
			_ = recordPhotoTombstone(ctx, tx, sharedByID, core.PhotoSyncPartners, entityID, seq)
			_ = recordPhotoTombstone(ctx, tx, sharedWithID, core.PhotoSyncPartners, entityID, seq)
		}
		return nil
	})
}

func (r photoSharesRepo) GetSharedLink(ctx context.Context, id core.ID) (core.SharedLink, error) {
	l, err := r.s.read.PhotoSharedLink.Get(ctx, id)
	if err != nil {
		return core.SharedLink{}, mapErr(err, "get shared link")
	}
	return toSharedLink(l), nil
}

func (r photoSharesRepo) GetSharedLinkByTokenHash(ctx context.Context, tokenHash string) (core.SharedLink, error) {
	l, err := r.s.read.PhotoSharedLink.Query().Where(photosharedlink.TokenHashEQ(tokenHash)).First(ctx)
	if err != nil {
		return core.SharedLink{}, mapErr(err, "get shared link by token")
	}
	return toSharedLink(l), nil
}

func (r photoSharesRepo) GetSharedLinkBySlug(ctx context.Context, slug string) (core.SharedLink, error) {
	l, err := r.s.read.PhotoSharedLink.Query().Where(photosharedlink.SlugEQ(slug)).First(ctx)
	if err != nil {
		return core.SharedLink{}, mapErr(err, "get shared link by slug")
	}
	return toSharedLink(l), nil
}

func (r photoSharesRepo) ListSharedLinks(ctx context.Context, ownerID core.ID) ([]core.SharedLink, error) {
	rows, err := r.s.read.PhotoSharedLink.Query().
		Where(photosharedlink.OwnerIDEQ(ownerID)).
		Order(ent.Desc(photosharedlink.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list shared links")
	}
	out := make([]core.SharedLink, len(rows))
	for i, row := range rows {
		out[i] = toSharedLink(row)
	}
	return out, nil
}

func (r photoSharesRepo) CreateSharedLink(ctx context.Context, link *core.SharedLink) error {
	if link.ID.IsZero() {
		link.ID = core.NewID()
	}
	now := time.Now().UTC()
	link.CreatedAt = now
	link.UpdatedAt = now
	cr := r.s.write.PhotoSharedLink.Create().
		SetID(link.ID).
		SetOwnerID(link.OwnerID).
		SetTokenHash(link.TokenHash).
		SetKind(string(link.Kind)).
		SetNillableAlbumID(link.AlbumID).
		SetItemIds(link.ItemIDs).
		SetTitle(link.Title).
		SetDescription(link.Description).
		SetPasswordHash(link.PasswordHash).
		SetNillableExpiresAt(link.ExpiresAt).
		SetAllowDownload(link.AllowDownload).
		SetShowExif(link.ShowExif).
		SetAllowUpload(link.AllowUpload).
		SetNillableUploadTargetAlbumID(link.UploadTargetAlbum).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	if link.Slug != "" {
		cr.SetSlug(link.Slug)
	}
	created, err := cr.Save(ctx)
	if err != nil {
		return mapErr(err, "create shared link")
	}
	*link = toSharedLink(created)
	return nil
}

func (r photoSharesRepo) UpdateSharedLink(ctx context.Context, link *core.SharedLink) error {
	now := time.Now().UTC()
	up := r.s.write.PhotoSharedLink.UpdateOneID(link.ID).
		SetTitle(link.Title).
		SetDescription(link.Description).
		SetPasswordHash(link.PasswordHash).
		SetAllowDownload(link.AllowDownload).
		SetShowExif(link.ShowExif).
		SetAllowUpload(link.AllowUpload).
		SetUpdatedAt(now)
	if link.ExpiresAt != nil {
		up.SetExpiresAt(link.ExpiresAt.UTC())
	} else {
		up.ClearExpiresAt()
	}
	updated, err := up.Save(ctx)
	if err != nil {
		return mapErr(err, "update shared link")
	}
	*link = toSharedLink(updated)
	return nil
}

func (r photoSharesRepo) DeleteSharedLink(ctx context.Context, id core.ID) error {
	return mapErr(r.s.write.PhotoSharedLink.DeleteOneID(id).Exec(ctx), "delete shared link")
}

// --- PhotoMemories ---

type photoMemoriesRepo struct{ s *Store }

func (r photoMemoriesRepo) Get(ctx context.Context, id core.ID) (core.PhotoMemory, error) {
	m, err := r.s.read.PhotoMemory.Get(ctx, id)
	if err != nil {
		return core.PhotoMemory{}, mapErr(err, "get photo memory")
	}
	return toPhotoMemory(m), nil
}

func (r photoMemoriesRepo) List(ctx context.Context, ownerID core.ID, activeAt *time.Time) ([]core.PhotoMemory, error) {
	rows, err := r.s.read.PhotoMemory.Query().
		Where(photomemory.OwnerIDEQ(ownerID)).
		Order(ent.Desc(photomemory.FieldMemoryDate), ent.Desc(photomemory.FieldCreatedAt)).
		All(ctx)
	if err != nil {
		return nil, mapErr(err, "list photo memories")
	}
	out := make([]core.PhotoMemory, 0, len(rows))
	for _, row := range rows {
		m := toPhotoMemory(row)
		if activeAt != nil {
			t := activeAt.UTC()
			if m.ShowAt != nil && t.Before(*m.ShowAt) {
				continue
			}
			if m.HideAt != nil && t.After(*m.HideAt) && !m.Saved {
				continue
			}
		}
		out = append(out, m)
	}
	return out, nil
}

func (r photoMemoriesRepo) Create(ctx context.Context, m *core.PhotoMemory) error {
	if m.ID.IsZero() {
		m.ID = core.NewID()
	}
	now := time.Now().UTC()
	m.CreatedAt = now
	m.UpdatedAt = now
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		m.UpdateSeq = seq
		created, err := tx.write.PhotoMemory.Create().
			SetID(m.ID).
			SetOwnerID(m.OwnerID).
			SetKind(string(m.Kind)).
			SetTitle(m.Title).
			SetSubtitle(m.Subtitle).
			SetMemoryDate(m.MemoryDate.UTC()).
			SetNillableShowAt(m.ShowAt).
			SetNillableHideAt(m.HideAt).
			SetSeen(m.Seen).
			SetSaved(m.Saved).
			SetItemIds(m.ItemIDs).
			SetUpdateSeq(seq).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Save(ctx)
		if err != nil {
			return mapErr(err, "create photo memory")
		}
		*m = toPhotoMemory(created)
		return nil
	})
}

func (r photoMemoriesRepo) Update(ctx context.Context, m *core.PhotoMemory) error {
	now := time.Now().UTC()
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		updated, err := tx.write.PhotoMemory.UpdateOneID(m.ID).
			SetTitle(m.Title).
			SetSubtitle(m.Subtitle).
			SetSeen(m.Seen).
			SetSaved(m.Saved).
			SetItemIds(m.ItemIDs).
			SetUpdateSeq(seq).
			SetUpdatedAt(now).
			Save(ctx)
		if err != nil {
			return mapErr(err, "update photo memory")
		}
		*m = toPhotoMemory(updated)
		return nil
	})
}

func (r photoMemoriesRepo) Delete(ctx context.Context, id core.ID) error {
	return r.s.photoWriteTx(ctx, func(tx *Store, seq int64) error {
		m, err := tx.write.PhotoMemory.Get(ctx, id)
		if err != nil {
			return mapErr(err, "get memory for delete")
		}
		_ = recordPhotoTombstone(ctx, tx, m.OwnerID, core.PhotoSyncMemories, id.String(), seq)
		return mapErr(tx.write.PhotoMemory.DeleteOneID(id).Exec(ctx), "delete photo memory")
	})
}

// --- PhotoSync ---

type photoSyncRepo struct{ s *Store }

func (r photoSyncRepo) GetCursors(ctx context.Context, sessionID core.ID) ([]core.PhotoSyncCursor, error) {
	rows, err := r.s.read.PhotoSyncCursor.Query().Where(photosynccursor.SessionIDEQ(sessionID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "get photo sync cursors")
	}
	out := make([]core.PhotoSyncCursor, len(rows))
	for i, row := range rows {
		out[i] = core.PhotoSyncCursor{
			SessionID: row.SessionID,
			Entity:    core.PhotoSyncEntity(row.Entity),
			LastSeq:   row.LastSeq,
			UpdatedAt: row.UpdatedAt.UTC(),
		}
	}
	return out, nil
}

func (r photoSyncRepo) AckCursors(ctx context.Context, sessionID core.ID, cursors []core.PhotoSyncCursor) error {
	now := time.Now().UTC()
	return r.s.writeTx(ctx, func(tx *Store) error {
		for _, c := range cursors {
			existing, err := tx.write.PhotoSyncCursor.Query().Where(
				photosynccursor.SessionIDEQ(sessionID),
				photosynccursor.EntityEQ(string(c.Entity)),
			).First(ctx)
			if err != nil && !ent.IsNotFound(err) {
				return mapErr(err, "query sync cursor")
			}
			if existing == nil {
				_, err = tx.write.PhotoSyncCursor.Create().
					SetID(core.NewID()).
					SetSessionID(sessionID).
					SetEntity(string(c.Entity)).
					SetLastSeq(c.LastSeq).
					SetUpdatedAt(now).
					Save(ctx)
			} else if c.LastSeq > existing.LastSeq {
				_, err = tx.write.PhotoSyncCursor.UpdateOneID(existing.ID).
					SetLastSeq(c.LastSeq).
					SetUpdatedAt(now).
					Save(ctx)
			}
			if err != nil {
				return mapErr(err, "ack sync cursor")
			}
		}
		return nil
	})
}

func (r photoSyncRepo) ListDelta(ctx context.Context, viewerID core.ID, partnerOwnerIDs []core.ID, afterSeq map[core.PhotoSyncEntity]int64, limit int) ([]core.PhotoDeltaEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	var events []core.PhotoDeltaEvent

	// 1. Assets:
	// - Viewer's own non-locked assets (Locked Folder is never pushed into the
	//   unencrypted timeline sync stream; clients fetch it explicitly after PIN unlock).
	// - Partners' assets are strictly limited to timeline & non-trashed.
	var assetRows []*ent.PhotoAsset
	if ownRows, err := r.s.read.PhotoAsset.Query().Where(
		photoasset.OwnerIDEQ(viewerID),
		photoasset.VisibilityNEQ(string(core.PhotoVisibilityLocked)),
		photoasset.UpdateSeqGT(afterSeq[core.PhotoSyncAssets]),
	).Order(ent.Asc(photoasset.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		assetRows = append(assetRows, ownRows...)
	}
	if len(partnerOwnerIDs) > 0 {
		if partnerRows, err := r.s.read.PhotoAsset.Query().Where(
			photoasset.OwnerIDIn(partnerOwnerIDs...),
			photoasset.VisibilityEQ(string(core.PhotoVisibilityTimeline)),
			photoasset.TrashedAtIsNil(),
			photoasset.UpdateSeqGT(afterSeq[core.PhotoSyncAssets]),
		).Order(ent.Asc(photoasset.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
			assetRows = append(assetRows, partnerRows...)
		}
	}
	if len(assetRows) > 0 {
		ids := make([]core.ID, len(assetRows))
		for i, row := range assetRows {
			ids[i] = row.ID
		}
		exifMap, _ := r.s.fetchAssetExifsByIDs(ctx, ids)
		for _, row := range assetRows {
			a := toPhotoAsset(row)
			var exPtr *core.AssetExif
			if ex := exifMap[row.ID]; ex != nil {
				e := toAssetExif(ex)
				exPtr = &e
			}
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncAssets, EntityID: row.ID.String(), Asset: &a, Exif: exPtr,
			})
		}
	}

	// Helper set of viewer's accessible non-locked asset IDs for child streams
	// (EXIF, Edits, Faces, OCR, Metadata).
	visibleOwnAssetIDs := func() []core.ID {
		rows, err := r.s.read.PhotoAsset.Query().Where(
			photoasset.OwnerIDEQ(viewerID),
			photoasset.VisibilityNEQ(string(core.PhotoVisibilityLocked)),
		).Select(photoasset.FieldID).All(ctx)
		if err != nil {
			return nil
		}
		ids := make([]core.ID, len(rows))
		for i, row := range rows {
			ids[i] = row.ID
		}
		return ids
	}
	var cachedOwnIDs []core.ID
	ownIDsLoaded := false
	getOwnIDs := func() []core.ID {
		if !ownIDsLoaded {
			cachedOwnIDs = visibleOwnAssetIDs()
			ownIDsLoaded = true
		}
		return cachedOwnIDs
	}

	// 2. EXIF updates.
	if ownIDs := getOwnIDs(); len(ownIDs) > 0 {
		for chunk := range slices.Chunk(ownIDs, photoInChunk) {
			if rows, err := r.s.read.AssetExif.Query().Where(
				assetexif.IDIn(chunk...),
				assetexif.UpdateSeqGT(afterSeq[core.PhotoSyncExif]),
			).Order(ent.Asc(assetexif.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					ex := toAssetExif(row)
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncExif, EntityID: row.ID.String(), Exif: &ex,
					})
				}
			}
		}
	}

	// 3. Non-destructive edits.
	if ownIDs := getOwnIDs(); len(ownIDs) > 0 {
		for chunk := range slices.Chunk(ownIDs, photoInChunk) {
			if rows, err := r.s.read.AssetEdit.Query().Where(
				assetedit.ItemIDIn(chunk...),
				assetedit.UpdateSeqGT(afterSeq[core.PhotoSyncEdits]),
			).Order(ent.Asc(assetedit.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					ed := toAssetEdit(row)
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncEdits, EntityID: row.ID.String(), Edit: &ed,
					})
				}
			}
		}
	}

	// 4. Stacks (viewer's own).
	if rows, err := r.s.read.PhotoStack.Query().Where(
		photostack.OwnerIDEQ(viewerID),
		photostack.UpdateSeqGT(afterSeq[core.PhotoSyncStacks]),
	).Order(ent.Asc(photostack.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			st := core.PhotoStack{
				ID:            row.ID,
				OwnerID:       row.OwnerID,
				PrimaryItemID: row.PrimaryItemID,
				Kind:          core.PhotoStackKind(row.Kind),
				UpdateSeq:     row.UpdateSeq,
				CreatedAt:     row.CreatedAt.UTC(),
				UpdatedAt:     row.UpdatedAt.UTC(),
			}
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncStacks, EntityID: row.ID.String(), Stack: &st,
			})
		}
	}

	// 5. Albums: viewer's own albums, explicit member albums, and AutoHome household albums.
	memberRows, _ := r.s.read.PhotoAlbumMember.Query().Where(photoalbummember.UserIDEQ(viewerID)).All(ctx)
	memberAlbumIDs := make([]core.ID, 0, len(memberRows))
	for _, m := range memberRows {
		memberAlbumIDs = append(memberAlbumIDs, m.AlbumID)
	}
	ownAlbums, _ := r.s.read.PhotoAlbum.Query().Where(
		photoalbum.Or(photoalbum.OwnerIDEQ(viewerID), photoalbum.AutoHomeEQ(true)),
	).Select(photoalbum.FieldID).All(ctx)
	accessibleAlbumSet := make(map[core.ID]bool, len(memberAlbumIDs)+len(ownAlbums))
	accessibleAlbumIDs := make([]core.ID, 0, len(memberAlbumIDs)+len(ownAlbums))
	for _, a := range ownAlbums {
		if !accessibleAlbumSet[a.ID] {
			accessibleAlbumSet[a.ID] = true
			accessibleAlbumIDs = append(accessibleAlbumIDs, a.ID)
		}
	}
	for _, id := range memberAlbumIDs {
		if !accessibleAlbumSet[id] {
			accessibleAlbumSet[id] = true
			accessibleAlbumIDs = append(accessibleAlbumIDs, id)
		}
	}

	albumQ := r.s.read.PhotoAlbum.Query().Where(photoalbum.UpdateSeqGT(afterSeq[core.PhotoSyncAlbums]))
	if len(accessibleAlbumIDs) > 0 && len(accessibleAlbumIDs) <= photoInChunk {
		albumQ = albumQ.Where(photoalbum.IDIn(accessibleAlbumIDs...))
	} else if len(accessibleAlbumIDs) == 0 {
		albumQ = albumQ.Where(photoalbum.OwnerIDEQ(viewerID))
	}
	if rows, err := albumQ.Order(ent.Asc(photoalbum.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			if !accessibleAlbumSet[row.ID] {
				continue
			}
			al := toPhotoAlbum(row)
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncAlbums, EntityID: row.ID.String(), Album: &al,
			})
		}
	}

	// 6. Album assets & members.
	if len(accessibleAlbumIDs) > 0 {
		for chunk := range slices.Chunk(accessibleAlbumIDs, photoInChunk) {
			if rows, err := r.s.read.PhotoAlbumAsset.Query().Where(
				photoalbumasset.AlbumIDIn(chunk...),
				photoalbumasset.UpdateSeqGT(afterSeq[core.PhotoSyncAlbumAssets]),
			).Order(ent.Asc(photoalbumasset.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					aa := core.PhotoAlbumAsset{
						AlbumID:       row.AlbumID,
						ItemID:        row.ItemID,
						AddedByUserID: row.AddedByUserID,
						Position:      row.Position,
						AddedAt:       row.AddedAt.UTC(),
						UpdateSeq:     row.UpdateSeq,
					}
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncAlbumAssets, EntityID: row.AlbumID.String() + ":" + row.ItemID.String(), AlbumItem: &aa,
					})
				}
			}
			if rows, err := r.s.read.PhotoAlbumMember.Query().Where(
				photoalbummember.AlbumIDIn(chunk...),
				photoalbummember.UpdateSeqGT(afterSeq[core.PhotoSyncAlbumMembers]),
			).Order(ent.Asc(photoalbummember.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					am := core.PhotoAlbumMember{
						AlbumID:   row.AlbumID,
						UserID:    row.UserID,
						Role:      core.PhotoAlbumRole(row.Role),
						CreatedAt: row.CreatedAt.UTC(),
						UpdateSeq: row.UpdateSeq,
					}
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncAlbumMembers, EntityID: row.AlbumID.String() + ":" + row.UserID.String(), Member: &am,
					})
				}
			}
		}
	}

	// 7. Partner shares.
	if rows, err := r.s.read.PhotoPartner.Query().Where(
		photopartner.Or(photopartner.SharedByIDEQ(viewerID), photopartner.SharedWithIDEQ(viewerID)),
		photopartner.UpdateSeqGT(afterSeq[core.PhotoSyncPartners]),
	).Order(ent.Asc(photopartner.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			pt := core.PhotoPartner{
				SharedByID:   row.SharedByID,
				SharedWithID: row.SharedWithID,
				InTimeline:   row.InTimeline,
				CreatedAt:    row.CreatedAt.UTC(),
				UpdateSeq:    row.UpdateSeq,
			}
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncPartners, EntityID: row.SharedByID.String() + ":" + row.SharedWithID.String(), Partner: &pt,
			})
		}
	}

	// 8. People (viewer's own only).
	if rows, err := r.s.read.PhotoPerson.Query().Where(
		photoperson.OwnerIDEQ(viewerID),
		photoperson.UpdateSeqGT(afterSeq[core.PhotoSyncPeople]),
	).Order(ent.Asc(photoperson.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			p := toPhotoPerson(row)
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncPeople, EntityID: row.ID.String(), Person: &p,
			})
		}
	}

	// 9. Faces (viewer's non-locked assets).
	if ownIDs := getOwnIDs(); len(ownIDs) > 0 {
		for chunk := range slices.Chunk(ownIDs, photoInChunk) {
			if rows, err := r.s.read.PhotoFace.Query().Where(
				photoface.ItemIDIn(chunk...),
				photoface.UpdateSeqGT(afterSeq[core.PhotoSyncFaces]),
			).Order(ent.Asc(photoface.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					fc := toPhotoFace(row)
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncFaces, EntityID: row.ID.String(), Face: &fc,
					})
				}
			}
		}
	}

	// 10. Memories (viewer's own only).
	if rows, err := r.s.read.PhotoMemory.Query().Where(
		photomemory.OwnerIDEQ(viewerID),
		photomemory.UpdateSeqGT(afterSeq[core.PhotoSyncMemories]),
	).Order(ent.Asc(photomemory.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			m := toPhotoMemory(row)
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncMemories, EntityID: row.ID.String(), Memory: &m,
			})
		}
	}

	// 11. OCR (viewer's non-locked assets).
	if ownIDs := getOwnIDs(); len(ownIDs) > 0 {
		for chunk := range slices.Chunk(ownIDs, photoInChunk) {
			if rows, err := r.s.read.AssetOcr.Query().Where(
				assetocr.ItemIDIn(chunk...),
				assetocr.UpdateSeqGT(afterSeq[core.PhotoSyncOcr]),
			).Order(ent.Asc(assetocr.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					o := toAssetOcr(row)
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncOcr, EntityID: row.ID.String(), Ocr: &o,
					})
				}
			}
		}
	}

	// 12. Hierarchical Tags (viewer's own).
	if rows, err := r.s.read.PhotoTag.Query().Where(
		phototag.OwnerIDEQ(viewerID),
		phototag.UpdateSeqGT(afterSeq[core.PhotoSyncTags]),
	).Order(ent.Asc(phototag.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
		for _, row := range rows {
			tg := toPhotoTag(row)
			events = append(events, core.PhotoDeltaEvent{
				Seq: row.UpdateSeq, Entity: core.PhotoSyncTags, EntityID: row.ID.String(), Tag: &tg,
			})
		}
	}

	// 13. Arbitrary Asset Metadata (viewer's non-locked assets).
	if ownIDs := getOwnIDs(); len(ownIDs) > 0 {
		for chunk := range slices.Chunk(ownIDs, photoInChunk) {
			if rows, err := r.s.read.PhotoAssetMetadata.Query().Where(
				photoassetmetadata.ItemIDIn(chunk...),
				photoassetmetadata.UpdateSeqGT(afterSeq[core.PhotoSyncMetadata]),
			).Order(ent.Asc(photoassetmetadata.FieldUpdateSeq)).Limit(limit).All(ctx); err == nil {
				for _, row := range rows {
					md := core.PhotoAssetMetadata{
						ItemID:    row.ItemID,
						Key:       row.Key,
						ValueJSON: row.ValueJSON,
						UpdateSeq: row.UpdateSeq,
						UpdatedAt: row.UpdatedAt.UTC(),
					}
					events = append(events, core.PhotoDeltaEvent{
						Seq: row.UpdateSeq, Entity: core.PhotoSyncMetadata, EntityID: row.ItemID.String() + ":" + row.Key, Metadata: &md,
					})
				}
			}
		}
	}

	// 14. Tombstones: push SeqGT(afterSeq[ent]) per entity into SQL so >500
	// historical deletions never stall delta sync.
	tombOwners := append([]core.ID{viewerID}, partnerOwnerIDs...)
	for _, entType := range []core.PhotoSyncEntity{
		core.PhotoSyncAssets,
		core.PhotoSyncStacks,
		core.PhotoSyncAlbums,
		core.PhotoSyncAlbumAssets,
		core.PhotoSyncAlbumMembers,
		core.PhotoSyncPartners,
		core.PhotoSyncPeople,
		core.PhotoSyncFaces,
		core.PhotoSyncMemories,
		core.PhotoSyncTags,
		core.PhotoSyncMetadata,
	} {
		owners := []core.ID{viewerID}
		if entType == core.PhotoSyncAssets {
			owners = tombOwners
		}
		if rows, err := r.s.read.PhotoTombstone.Query().Where(
			phototombstone.OwnerIDIn(owners...),
			phototombstone.EntityEQ(string(entType)),
			phototombstone.SeqGT(afterSeq[entType]),
		).Order(ent.Asc(phototombstone.FieldSeq)).Limit(limit).All(ctx); err == nil {
			for _, row := range rows {
				events = append(events, core.PhotoDeltaEvent{
					Seq: row.Seq, Entity: entType, Deleted: true, EntityID: row.EntityID,
				})
			}
		}
	}

	slices.SortFunc(events, func(a, b core.PhotoDeltaEvent) int {
		return cmp.Compare(a.Seq, b.Seq)
	})
	if len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func (r photoSyncRepo) PurgeTombstonesBefore(ctx context.Context, before time.Time) error {
	_, err := r.s.write.PhotoTombstone.Delete().Where(phototombstone.DeletedAtLT(before.UTC())).Exec(ctx)
	return mapErr(err, "purge photo tombstones")
}

func toPhotoAlbum(a *ent.PhotoAlbum) core.PhotoAlbum {
	return core.PhotoAlbum{
		ID:              a.ID,
		OwnerID:         a.OwnerID,
		Name:            a.Name,
		Description:     a.Description,
		CoverItemID:     a.CoverItemID,
		SortOrder:       core.PhotoAlbumSort(a.SortOrder),
		Pinned:          a.Pinned,
		ActivityEnabled: a.ActivityEnabled,
		IsSmart:         a.IsSmart,
		SmartRuleJSON:   a.SmartRuleJSON,
		AutoHome:        a.AutoHome,
		StartDate:       utcPtr(a.StartDate),
		EndDate:         utcPtr(a.EndDate),
		AssetCount:      a.AssetCount,
		UpdateSeq:       a.UpdateSeq,
		CreatedAt:       a.CreatedAt.UTC(),
		UpdatedAt:       a.UpdatedAt.UTC(),
	}
}

func toPhotoPerson(p *ent.PhotoPerson) core.PhotoPerson {
	return core.PhotoPerson{
		ID:           p.ID,
		OwnerID:      p.OwnerID,
		Name:         p.Name,
		BirthDate:    utcPtr(p.BirthDate),
		CoverFaceID:  p.CoverFaceID,
		LinkedUserID: p.LinkedUserID,
		Hidden:       p.Hidden,
		Favorite:     p.Favorite,
		IsPet:        p.IsPet,
		UpdateSeq:    p.UpdateSeq,
		CreatedAt:    p.CreatedAt.UTC(),
		UpdatedAt:    p.UpdatedAt.UTC(),
	}
}

func toPhotoFace(f *ent.PhotoFace) core.PhotoFace {
	return core.PhotoFace{
		ID:        f.ID,
		ItemID:    f.ItemID,
		PersonID:  f.PersonID,
		X1:        f.X1,
		Y1:        f.Y1,
		X2:        f.X2,
		Y2:        f.Y2,
		Source:    core.PhotoFaceSource(f.Source),
		Score:     f.Score,
		Hidden:    f.Hidden,
		Embedding: f.Embedding,
		UpdateSeq: f.UpdateSeq,
		UpdatedAt: f.UpdatedAt.UTC(),
	}
}

func toSharedLink(l *ent.PhotoSharedLink) core.SharedLink {
	slug := ""
	if l.Slug != nil {
		slug = *l.Slug
	}
	return core.SharedLink{
		ID:                l.ID,
		OwnerID:           l.OwnerID,
		TokenHash:         l.TokenHash,
		Slug:              slug,
		Kind:              core.SharedLinkKind(l.Kind),
		AlbumID:           l.AlbumID,
		ItemIDs:           l.ItemIds,
		Title:             l.Title,
		Description:       l.Description,
		PasswordHash:      l.PasswordHash,
		ExpiresAt:         utcPtr(l.ExpiresAt),
		AllowDownload:     l.AllowDownload,
		ShowExif:          l.ShowExif,
		AllowUpload:       l.AllowUpload,
		UploadTargetAlbum: l.UploadTargetAlbumID,
		CreatedAt:         l.CreatedAt.UTC(),
		UpdatedAt:         l.UpdatedAt.UTC(),
	}
}

func toPhotoMemory(m *ent.PhotoMemory) core.PhotoMemory {
	return core.PhotoMemory{
		ID:         m.ID,
		OwnerID:    m.OwnerID,
		Kind:       core.PhotoMemoryKind(m.Kind),
		Title:      m.Title,
		Subtitle:   m.Subtitle,
		MemoryDate: m.MemoryDate.UTC(),
		ShowAt:     utcPtr(m.ShowAt),
		HideAt:     utcPtr(m.HideAt),
		Seen:       m.Seen,
		Saved:      m.Saved,
		ItemIDs:    m.ItemIds,
		UpdateSeq:  m.UpdateSeq,
		CreatedAt:  m.CreatedAt.UTC(),
		UpdatedAt:  m.UpdatedAt.UTC(),
	}
}
