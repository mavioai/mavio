package events

import (
	"context"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

type observedPhotoAssets struct {
	core.PhotoAssetRepository
	o *observed
}

func (r observedPhotoAssets) notify(ids ...core.ID) {
	if len(ids) == 0 {
		return
	}
	r.o.report(func() { r.o.hub.ItemsChanged(nil, ids, nil) })
}

func (r observedPhotoAssets) Upsert(ctx context.Context, asset *core.PhotoAsset, exif *core.AssetExif) error {
	err := r.PhotoAssetRepository.Upsert(ctx, asset, exif)
	if err == nil && asset != nil {
		r.o.report(func() { r.o.hub.ItemsChanged([]core.ID{asset.LibraryID}, []core.ID{asset.ItemID}, nil) })
	}
	return err
}

func (r observedPhotoAssets) UpdateMeta(ctx context.Context, itemIDs []core.ID, patch core.PhotoMetaPatch) error {
	err := r.PhotoAssetRepository.UpdateMeta(ctx, itemIDs, patch)
	if err == nil {
		r.notify(itemIDs...)
	}
	return err
}

func (r observedPhotoAssets) SetEdits(ctx context.Context, itemID core.ID, edits []core.AssetEdit) error {
	err := r.PhotoAssetRepository.SetEdits(ctx, itemID, edits)
	if err == nil {
		r.notify(itemID)
	}
	return err
}

func (r observedPhotoAssets) SetTrashed(ctx context.Context, itemIDs []core.ID, trashedAt *time.Time) error {
	err := r.PhotoAssetRepository.SetTrashed(ctx, itemIDs, trashedAt)
	if err == nil {
		r.notify(itemIDs...)
	}
	return err
}

func (r observedPhotoAssets) Delete(ctx context.Context, itemIDs ...core.ID) error {
	err := r.PhotoAssetRepository.Delete(ctx, itemIDs...)
	if err == nil {
		r.notify(itemIDs...)
	}
	return err
}

type observedPhotoAlbums struct {
	core.PhotoAlbumRepository
	o *observed
}

func (r observedPhotoAlbums) notify(id core.ID) {
	r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{id}, nil) })
}

func (r observedPhotoAlbums) Create(ctx context.Context, album *core.PhotoAlbum) error {
	err := r.PhotoAlbumRepository.Create(ctx, album)
	if err == nil && album != nil {
		r.notify(album.ID)
	}
	return err
}

func (r observedPhotoAlbums) Update(ctx context.Context, album *core.PhotoAlbum) error {
	err := r.PhotoAlbumRepository.Update(ctx, album)
	if err == nil && album != nil {
		r.notify(album.ID)
	}
	return err
}

func (r observedPhotoAlbums) Delete(ctx context.Context, albumID core.ID) error {
	err := r.PhotoAlbumRepository.Delete(ctx, albumID)
	if err == nil {
		r.notify(albumID)
	}
	return err
}

func (r observedPhotoAlbums) AddAssets(ctx context.Context, albumID, addedBy core.ID, itemIDs []core.ID) (int, error) {
	n, err := r.PhotoAlbumRepository.AddAssets(ctx, albumID, addedBy, itemIDs)
	if err == nil && n > 0 {
		r.notify(albumID)
	}
	return n, err
}

func (r observedPhotoAlbums) RemoveAssets(ctx context.Context, albumID core.ID, itemIDs []core.ID) error {
	err := r.PhotoAlbumRepository.RemoveAssets(ctx, albumID, itemIDs)
	if err == nil {
		r.notify(albumID)
	}
	return err
}

type observedPhotoPeople struct {
	core.PhotoPersonRepository
	o *observed
}

func (r observedPhotoPeople) notify(id core.ID) {
	r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{id}, nil) })
}

func (r observedPhotoPeople) Update(ctx context.Context, p *core.PhotoPerson) error {
	err := r.PhotoPersonRepository.Update(ctx, p)
	if err == nil && p != nil {
		r.notify(p.ID)
	}
	return err
}

func (r observedPhotoPeople) Merge(ctx context.Context, targetID core.ID, sourceIDs []core.ID) error {
	err := r.PhotoPersonRepository.Merge(ctx, targetID, sourceIDs)
	if err == nil {
		r.notify(targetID)
	}
	return err
}

type observedPhotoMemories struct {
	core.PhotoMemoryRepository
	o *observed
}

func (r observedPhotoMemories) Create(ctx context.Context, m *core.PhotoMemory) error {
	err := r.PhotoMemoryRepository.Create(ctx, m)
	if err == nil && m != nil {
		r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{m.ID}, nil) })
	}
	return err
}

func (r observedPhotoMemories) Delete(ctx context.Context, id core.ID) error {
	err := r.PhotoMemoryRepository.Delete(ctx, id)
	if err == nil {
		r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{id}, nil) })
	}
	return err
}

type observedPhotoTags struct {
	core.PhotoTagRepository
	o *observed
}

func (r observedPhotoTags) TagAssets(ctx context.Context, tagID core.ID, itemIDs []core.ID) (int, error) {
	n, err := r.PhotoTagRepository.TagAssets(ctx, tagID, itemIDs)
	if err == nil && n > 0 {
		r.o.report(func() { r.o.hub.ItemsChanged(nil, itemIDs, nil) })
	}
	return n, err
}

func (r observedPhotoTags) UntagAssets(ctx context.Context, tagID core.ID, itemIDs []core.ID) (int, error) {
	n, err := r.PhotoTagRepository.UntagAssets(ctx, tagID, itemIDs)
	if err == nil && n > 0 {
		r.o.report(func() { r.o.hub.ItemsChanged(nil, itemIDs, nil) })
	}
	return n, err
}
