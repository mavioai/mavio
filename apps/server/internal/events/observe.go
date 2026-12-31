package events

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/library"
)

// Observe returns store with its writes of libraries, items, images,
// localizations, user data and jobs reported to the hub, once their
// transaction committed.
func Observe(store core.Store, hub *Hub) core.Store {
	return &observed{Store: store, hub: hub}
}

type observed struct {
	core.Store
	hub *Hub
	// pending holds the reports of an open transaction; nil outside one.
	pending *[]func()
}

// report reports now, or when the open transaction commits.
func (o *observed) report(f func()) {
	if o.pending != nil {
		*o.pending = append(*o.pending, f)
		return
	}
	f()
}

func (o *observed) InTx(ctx context.Context, fn func(tx core.Store) error) error {
	if o.pending != nil { // already in a transaction
		return o.Store.InTx(ctx, func(tx core.Store) error {
			return fn(&observed{Store: tx, hub: o.hub, pending: o.pending})
		})
	}
	var pending []func()
	err := o.Store.InTx(ctx, func(tx core.Store) error {
		pending = nil
		return fn(&observed{Store: tx, hub: o.hub, pending: &pending})
	})
	if err == nil {
		for _, f := range pending {
			f()
		}
	}
	return err
}

func (o *observed) Libraries() core.LibraryRepository {
	return observedLibraries{o.Store.Libraries(), o}
}
func (o *observed) Items() core.ItemRepository   { return observedItems{o.Store.Items(), o} }
func (o *observed) Images() core.ImageRepository { return observedImages{o.Store.Images(), o} }
func (o *observed) Localizations() core.LocalizationRepository {
	return observedLocalizations{o.Store.Localizations(), o}
}

func (o *observed) UserData() core.UserDataRepository { return observedUserData{o.Store.UserData(), o} }
func (o *observed) Jobs() core.JobQueue               { return observedJobs{o.Store.Jobs(), o} }
func (o *observed) PhotoAssets() core.PhotoAssetRepository {
	return observedPhotoAssets{o.Store.PhotoAssets(), o}
}

func (o *observed) PhotoAlbums() core.PhotoAlbumRepository {
	return observedPhotoAlbums{o.Store.PhotoAlbums(), o}
}

func (o *observed) PhotoPeople() core.PhotoPersonRepository {
	return observedPhotoPeople{o.Store.PhotoPeople(), o}
}

func (o *observed) PhotoMemories() core.PhotoMemoryRepository {
	return observedPhotoMemories{o.Store.PhotoMemories(), o}
}

func (o *observed) PhotoTags() core.PhotoTagRepository {
	return observedPhotoTags{o.Store.PhotoTags(), o}
}

type observedLibraries struct {
	core.LibraryRepository
	o *observed
}

func (r observedLibraries) libraryChanged(id core.ID) {
	r.o.report(func() { r.o.hub.ItemsChanged([]core.ID{id}, nil, nil) })
}

func (r observedLibraries) Create(ctx context.Context, lib *core.Library) error {
	err := r.LibraryRepository.Create(ctx, lib)
	if err == nil {
		r.libraryChanged(lib.ID)
	}
	return err
}

func (r observedLibraries) Update(ctx context.Context, lib *core.Library) error {
	err := r.LibraryRepository.Update(ctx, lib)
	if err == nil {
		r.libraryChanged(lib.ID)
	}
	return err
}

func (r observedLibraries) Delete(ctx context.Context, id core.ID) error {
	err := r.LibraryRepository.Delete(ctx, id)
	if err == nil {
		r.libraryChanged(id)
	}
	return err
}

type observedItems struct {
	core.ItemRepository
	o *observed
}

func (r observedItems) changed(ids ...core.ID) {
	r.o.report(func() { r.o.hub.ItemsChanged(nil, ids, nil) })
}

func (r observedItems) Upsert(ctx context.Context, items ...core.Item) error {
	// Plugins learn whether items were added or updated, which only the
	// rows before the write tell.
	hub := r.o.hub
	var existed []bool
	if hub.wants("item.added") || hub.wants("item.updated") {
		existed = make([]bool, len(items))
		for i := range items {
			_, err := r.Get(ctx, items[i].ID)
			if err != nil && !errors.Is(err, core.ErrNotFound) {
				return err
			}
			existed[i] = err == nil
		}
	}
	err := r.ItemRepository.Upsert(ctx, items...)
	if err != nil {
		return err
	}
	ids := make([]core.ID, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	r.changed(ids...)
	if existed != nil {
		var events []core.Activity
		for i := range items {
			t := "item.added"
			if existed[i] {
				t = "item.updated"
			}
			if hub.wants(t) {
				events = append(events, itemEvent(t, items[i].ID, items[i].LibraryID, items[i].Name))
			}
		}
		r.o.report(func() {
			for _, e := range events {
				hub.publish(e)
			}
		})
	}
	return nil
}

func (r observedItems) Delete(ctx context.Context, ids ...core.ID) error {
	// The libraries of deleted items tell who may learn of them.
	removed := map[core.ID]core.ID{}
	var events []core.Activity
	wants := r.o.hub.wants("item.removed")
	for _, id := range ids {
		if it, err := r.Get(ctx, id); err == nil {
			removed[id] = it.LibraryID
			if wants {
				events = append(events, itemEvent("item.removed", id, it.LibraryID, it.Name))
			}
		} else if !errors.Is(err, core.ErrNotFound) {
			return err
		}
	}
	err := r.ItemRepository.Delete(ctx, ids...)
	if err == nil {
		r.o.report(func() {
			r.o.hub.ItemsChanged(nil, nil, removed)
			for _, e := range events {
				r.o.hub.publish(e)
			}
		})
	}
	return err
}

func (r observedItems) MarkMissing(ctx context.Context, libraryID core.ID, generation int64, now time.Time) ([]core.ID, error) {
	ids, err := r.ItemRepository.MarkMissing(ctx, libraryID, generation, now)
	if err == nil && len(ids) > 0 {
		r.o.report(func() { r.o.hub.ItemsChanged([]core.ID{libraryID}, nil, nil) })
	}
	return ids, err
}

func (r observedItems) PurgeMissing(ctx context.Context, libraryID core.ID, before time.Time) ([]core.ID, error) {
	ids, err := r.ItemRepository.PurgeMissing(ctx, libraryID, before)
	if err == nil && len(ids) > 0 {
		removed := make(map[core.ID]core.ID, len(ids))
		for _, id := range ids {
			removed[id] = libraryID
		}
		r.o.report(func() {
			r.o.hub.ItemsChanged(nil, nil, removed)
			if r.o.hub.wants("item.removed") {
				for _, id := range ids {
					r.o.hub.publish(itemEvent("item.removed", id, libraryID, ""))
				}
			}
		})
	}
	return ids, err
}

func (r observedItems) ReplaceLinks(ctx context.Context, containerID core.ID, links []core.Link) error {
	err := r.ItemRepository.ReplaceLinks(ctx, containerID, links)
	if err == nil {
		r.changed(containerID)
	}
	return err
}

type observedImages struct {
	core.ImageRepository
	o *observed
}

func (r observedImages) Replace(ctx context.Context, ownerID core.ID, images []core.Image) error {
	err := r.ImageRepository.Replace(ctx, ownerID, images)
	if err == nil {
		// People own images too; the hub ignores IDs that are no items.
		r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{ownerID}, nil) })
	}
	return err
}

type observedLocalizations struct {
	core.LocalizationRepository
	o *observed
}

// Put reports the item changed, so that clients read it again in the
// language fetched.
func (r observedLocalizations) Put(ctx context.Context, l *core.ItemLocalization) error {
	err := r.LocalizationRepository.Put(ctx, l)
	if err == nil {
		r.o.report(func() { r.o.hub.ItemsChanged(nil, []core.ID{l.ItemID}, nil) })
	}
	return err
}

type observedUserData struct {
	core.UserDataRepository
	o *observed
}

func (r observedUserData) Put(ctx context.Context, d *core.UserData) error {
	err := r.UserDataRepository.Put(ctx, d)
	if err == nil {
		saved := *d
		r.o.report(func() {
			r.o.hub.UserDataChanged(saved)
			if r.o.hub.wants("userdata.changed") {
				r.o.hub.publish(userDataEvent(&saved))
			}
		})
	}
	return err
}

type observedJobs struct {
	core.JobQueue
	o *observed
}

func (q observedJobs) Enqueue(ctx context.Context, job *core.Job) (bool, error) {
	added, err := q.JobQueue.Enqueue(ctx, job)
	if err == nil && added {
		queued := *job
		q.o.report(func() { q.o.hub.jobEnqueued(queued) })
	}
	return added, err
}

func (q observedJobs) Lease(ctx context.Context, owner string, kinds []string, ttl time.Duration) (core.Job, error) {
	job, err := q.JobQueue.Lease(ctx, owner, kinds, ttl)
	if err == nil {
		q.o.report(func() { q.o.hub.JobLeased(job) })
	}
	return job, err
}

func (q observedJobs) Complete(ctx context.Context, id core.ID, owner, result string) error {
	err := q.JobQueue.Complete(ctx, id, owner, result)
	if err == nil {
		q.o.report(func() { q.o.hub.JobEnded(id, nil) })
	}
	return err
}

func (q observedJobs) Fail(ctx context.Context, id core.ID, owner string, cause error) error {
	err := q.JobQueue.Fail(ctx, id, owner, cause)
	if err == nil {
		q.o.report(func() { q.o.hub.JobEnded(id, cause) })
	}
	return err
}

// libraryOfJob returns the library a scan job scans.
func libraryOfJob(job core.Job) core.ID {
	var p library.LibraryPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return core.NilID
	}
	return p.LibraryID
}
