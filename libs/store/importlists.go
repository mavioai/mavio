package store

import (
	"context"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/importlist"
)

type importLists struct{ s *Store }

// ImportLists returns the import list repository.
func (s *Store) ImportLists() core.ImportListRepository { return importLists{s} }

func (r importLists) Get(ctx context.Context, id core.ID) (core.ImportList, error) {
	row, err := r.s.read.ImportList.Get(ctx, id)
	if err != nil {
		return core.ImportList{}, mapErr(err, "get import list "+id.String())
	}
	return toImportList(row), nil
}

func (r importLists) List(ctx context.Context, q core.ImportListQuery) ([]core.ImportList, error) {
	query := r.s.read.ImportList.Query()
	if !q.Subject.IsZero() {
		query = query.Where(importlist.Subject(q.Subject))
	}
	if q.Follows != nil {
		if *q.Follows {
			query = query.Where(importlist.SubjectNotNil())
		} else {
			query = query.Where(importlist.SubjectIsNil())
		}
	}
	if q.Enabled {
		query = query.Where(importlist.Enabled(true))
	}
	rows, err := query.Order(ent.Asc(importlist.FieldName), ent.Asc(importlist.FieldID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list import lists")
	}
	out := make([]core.ImportList, len(rows))
	for i, row := range rows {
		out[i] = toImportList(row)
	}
	return out, nil
}

// Create stores an import list; a zero time is now.
func (r importLists) Create(ctx context.Context, l *core.ImportList) error {
	if err := l.Validate(); err != nil {
		return err
	}
	l.CreatedAt = orNow(l.CreatedAt).UTC()
	err := r.s.write.ImportList.Create().
		SetID(l.ID).
		SetKind(string(l.Kind)).
		SetName(l.Name).
		SetPlugin(l.Plugin).
		SetList(l.List).
		SetParams(l.Params).
		SetNillableSubject(nonZeroID(l.Subject)).
		SetLibraryID(l.LibraryID).
		SetNillableQualityProfileID(nonZeroID(l.QualityProfileID)).
		SetTags(l.Tags).
		SetMonitor(string(l.Monitor)).
		SetSearchOnAdd(l.SearchOnAdd).
		SetNillableAfter(nonZero(l.After)).
		SetFilters(l.Filters).
		SetEnabled(l.Enabled).
		SetNillableLastSyncedAt(nonZero(l.LastSyncedAt)).
		SetLastError(l.LastError).
		SetCreatedAt(l.CreatedAt).
		Exec(ctx)
	return mapErr(err, "create import list")
}

func (r importLists) Update(ctx context.Context, l *core.ImportList) error {
	if err := l.Validate(); err != nil {
		return err
	}
	u := r.s.write.ImportList.UpdateOneID(l.ID).
		SetKind(string(l.Kind)).
		SetName(l.Name).
		SetPlugin(l.Plugin).
		SetList(l.List).
		SetParams(l.Params).
		SetLibraryID(l.LibraryID).
		SetTags(l.Tags).
		SetMonitor(string(l.Monitor)).
		SetSearchOnAdd(l.SearchOnAdd).
		SetFilters(l.Filters).
		SetEnabled(l.Enabled).
		SetLastError(l.LastError)
	if l.Subject.IsZero() {
		u.ClearSubject()
	} else {
		u.SetSubject(l.Subject)
	}
	if l.QualityProfileID.IsZero() {
		u.ClearQualityProfileID()
	} else {
		u.SetQualityProfileID(l.QualityProfileID)
	}
	if l.After.IsZero() {
		u.ClearAfter()
	} else {
		u.SetAfter(l.After.UTC())
	}
	if l.LastSyncedAt.IsZero() {
		u.ClearLastSyncedAt()
	} else {
		u.SetLastSyncedAt(l.LastSyncedAt.UTC())
	}
	return mapErr(u.Exec(ctx), "update import list "+l.ID.String())
}

func (r importLists) Delete(ctx context.Context, id core.ID) error {
	return mapErr(r.s.write.ImportList.DeleteOneID(id).Exec(ctx), "delete import list "+id.String())
}

func (r importLists) SetSubject(ctx context.Context, from, to core.ID) error {
	_, err := r.s.write.ImportList.Update().Where(importlist.Subject(from)).SetSubject(to).Save(ctx)
	return mapErr(err, "move import lists")
}

func toImportList(l *ent.ImportList) core.ImportList {
	return core.ImportList{
		ID:               l.ID,
		Kind:             core.ItemKind(l.Kind),
		Name:             l.Name,
		Plugin:           l.Plugin,
		List:             l.List,
		Params:           l.Params,
		Subject:          zeroIDIfNil(l.Subject),
		LibraryID:        l.LibraryID,
		QualityProfileID: zeroIDIfNil(l.QualityProfileID),
		Tags:             l.Tags,
		Monitor:          core.ImportListMonitor(l.Monitor),
		SearchOnAdd:      l.SearchOnAdd,
		After:            zeroIfNil(l.After),
		Filters:          l.Filters,
		Enabled:          l.Enabled,
		LastSyncedAt:     zeroIfNil(l.LastSyncedAt),
		LastError:        l.LastError,
		CreatedAt:        l.CreatedAt.UTC(),
	}
}
