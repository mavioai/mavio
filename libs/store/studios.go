package store

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/image"
	"github.com/mavioai/mavio/libs/store/internal/ent/itemvalue"
	"github.com/mavioai/mavio/libs/store/internal/ent/predicate"
	"github.com/mavioai/mavio/libs/store/internal/ent/studio"
	"github.com/mavioai/mavio/libs/store/internal/ent/studioname"
)

type studios struct{ s *Store }

// Studios returns the studio repository.
func (s *Store) Studios() core.StudioRepository { return studios{s} }

func (r studios) Get(ctx context.Context, id core.ID) (core.Studio, error) {
	row, err := r.s.read.Studio.Get(ctx, id)
	if err != nil {
		return core.Studio{}, mapErr(err, "get studio "+id.String())
	}
	return toStudio(row), nil
}

func (r studios) GetMany(ctx context.Context, ids []core.ID) ([]core.Studio, error) {
	var out []core.Studio
	for chunk := range slices.Chunk(ids, upsertBatch) {
		rows, err := r.s.read.Studio.Query().Where(studio.IDIn(chunk...)).All(ctx)
		if err != nil {
			return nil, mapErr(err, "get studios")
		}
		for _, row := range rows {
			out = append(out, toStudio(row))
		}
	}
	return out, nil
}

func (r studios) List(ctx context.Context, q core.StudioQuery) (core.Page[core.Studio], error) {
	if err := q.Validate(); err != nil {
		return core.Page[core.Studio]{}, err
	}
	limit, err := pageSize(q.Limit, q.Offset)
	if err != nil {
		return core.Page[core.Studio]{}, err
	}
	query := r.s.read.Studio.Query()
	if len(q.Kinds) > 0 {
		kinds := make([]string, len(q.Kinds))
		for i, k := range q.Kinds {
			kinds[i] = string(k)
		}
		query = query.Where(studio.KindIn(kinds...))
	}
	if s := strings.ToLower(strings.TrimSpace(q.Search)); s != "" {
		query = query.Where(studio.HasNamesWith(studioname.NameKeyContains(s)))
	}
	total, err := query.Clone().Count(ctx)
	if err != nil {
		return core.Page[core.Studio]{}, mapErr(err, "count studios")
	}
	rows, err := query.Order(ent.Asc(studio.FieldSortKey), ent.Asc(studio.FieldID)).Limit(limit).Offset(q.Offset).All(ctx)
	if err != nil {
		return core.Page[core.Studio]{}, mapErr(err, "list studios")
	}
	out := core.Page[core.Studio]{Total: total, Items: make([]core.Studio, len(rows))}
	for i, row := range rows {
		out.Items[i] = toStudio(row)
	}
	return out, nil
}

// Create stores a studio; a zero time is now.
func (r studios) Create(ctx context.Context, s *core.Studio) error {
	if err := s.Validate(); err != nil {
		return err
	}
	s.CreatedAt = orNow(s.CreatedAt).UTC()
	return r.s.writeTx(ctx, func(tx *Store) error {
		if err := (studios{tx}).checkExternalIDs(ctx, s); err != nil {
			return err
		}
		err := tx.write.Studio.Create().
			SetID(s.ID).
			SetKind(string(s.Kind)).
			SetName(s.Name).
			SetOriginalName(s.OriginalName).
			SetSortKey(sortKey(s.Name)).
			SetAliases(s.Aliases).
			SetExternalIds(fromProviderMap(s.ExternalIDs)).
			SetCreatedAt(s.CreatedAt).
			Exec(ctx)
		if err != nil {
			return mapErr(err, "create studio")
		}
		return (studios{tx}).replaceNames(ctx, s)
	})
}

func (r studios) Update(ctx context.Context, s *core.Studio) error {
	if err := s.Validate(); err != nil {
		return err
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		if err := (studios{tx}).checkExternalIDs(ctx, s); err != nil {
			return err
		}
		err := tx.write.Studio.UpdateOneID(s.ID).
			SetKind(string(s.Kind)).
			SetName(s.Name).
			SetOriginalName(s.OriginalName).
			SetSortKey(sortKey(s.Name)).
			SetAliases(s.Aliases).
			SetExternalIds(fromProviderMap(s.ExternalIDs)).
			Exec(ctx)
		if err != nil {
			return mapErr(err, "update studio "+s.ID.String())
		}
		return (studios{tx}).replaceNames(ctx, s)
	})
}

// checkExternalIDs returns ErrConflict when another studio has one of the
// external IDs of s.
func (r studios) checkExternalIDs(ctx context.Context, s *core.Studio) error {
	if len(s.ExternalIDs) == 0 {
		return nil
	}
	ps := externalIDPredicates(s.ExternalIDs)
	if len(ps) == 0 {
		return nil
	}
	taken, err := r.s.write.Studio.Query().Where(studio.IDNEQ(s.ID), studio.Or(ps...)).Exist(ctx)
	if err != nil {
		return mapErr(err, "check studio external IDs")
	}
	if taken {
		return fmt.Errorf("studio %q: another studio has one of its external IDs: %w", s.Name, core.ErrConflict)
	}
	return nil
}

func externalIDPredicates(ids map[core.Provider]string) []predicate.Studio {
	var ps []predicate.Studio
	for _, p := range slices.Sorted(maps.Keys(ids)) {
		if ids[p] == "" {
			continue
		}
		ps = append(ps, func(s *entsql.Selector) {
			s.Where(sqljson.ValueEQ(s.C(studio.FieldExternalIds), ids[p], sqljson.Path(string(p))))
		})
	}
	return ps
}

// replaceNames sets the names a studio is matched by.
func (r studios) replaceNames(ctx context.Context, s *core.Studio) error {
	if _, err := r.s.write.StudioName.Delete().Where(studioname.StudioID(s.ID)).Exec(ctx); err != nil {
		return mapErr(err, "delete studio names")
	}
	seen := map[string]bool{}
	var builders []*ent.StudioNameCreate
	add := func(name string, alias bool) {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		builders = append(builders, r.s.write.StudioName.Create().SetStudioID(s.ID).SetNameKey(key).SetAlias(alias))
	}
	add(s.Name, false)
	add(s.OriginalName, false)
	for _, a := range s.Aliases {
		add(a, true)
	}
	return mapErr(r.s.write.StudioName.CreateBulk(builders...).Exec(ctx), "insert studio names")
}

func (r studios) Delete(ctx context.Context, id core.ID) error {
	return r.s.writeTx(ctx, func(tx *Store) error {
		if _, err := tx.write.ItemValue.Delete().
			Where(itemvalue.Kind(valueStudioID), itemvalue.Value(id.String())).Exec(ctx); err != nil {
			return mapErr(err, "delete studio references")
		}
		if err := tx.write.Studio.DeleteOneID(id).Exec(ctx); err != nil {
			return mapErr(err, "delete studio "+id.String())
		}
		return nil
	})
}

func (r studios) Match(ctx context.Context, ref core.StudioRef) ([]core.Studio, error) {
	query := func(ps ...predicate.Studio) ([]core.Studio, error) {
		rows, err := r.s.read.Studio.Query().Where(ps...).Order(ent.Asc(studio.FieldID)).Limit(matchLimit).All(ctx)
		if err != nil {
			return nil, mapErr(err, "match studios")
		}
		out := make([]core.Studio, len(rows))
		for i, row := range rows {
			out[i] = toStudio(row)
		}
		return out, nil
	}
	if ps := externalIDPredicates(ref.ExternalIDs); len(ps) > 0 {
		found, err := query(studio.Or(ps...))
		if err != nil || len(found) > 0 {
			return found, err
		}
	}
	var keys []string
	for _, n := range []string{ref.Name, ref.OriginalName} {
		if k := strings.ToLower(strings.TrimSpace(n)); k != "" {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	kind := studio.Kind(string(cmp.Or(ref.Kind, core.StudioGeneric)))
	found, err := query(kind, studio.HasNamesWith(studioname.NameKeyIn(keys...), studioname.Alias(false)))
	if err != nil || len(found) > 0 {
		return found, err
	}
	return query(kind, studio.HasNamesWith(studioname.NameKeyIn(keys...), studioname.Alias(true)))
}

func (r studios) Merge(ctx context.Context, sourceID, targetID core.ID) error {
	if sourceID == targetID {
		return fmt.Errorf("%w: a studio cannot be merged into itself", core.ErrInvalid)
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		src, err := studios{tx}.Get(ctx, sourceID)
		if err != nil {
			return err
		}
		dst, err := studios{tx}.Get(ctx, targetID)
		if err != nil {
			return err
		}
		for _, n := range src.Names() {
			if !slices.ContainsFunc(dst.Names(), func(m string) bool { return strings.EqualFold(m, n) }) {
				dst.Aliases = append(dst.Aliases, n)
			}
		}
		dst.ExternalIDs = mergeIDs(dst.ExternalIDs, src.ExternalIDs)
		// Items that have both keep the target once.
		both, err := tx.write.ItemValue.Query().
			Where(itemvalue.Kind(valueStudioID), itemvalue.Value(targetID.String())).
			Select(itemvalue.FieldItemID).Strings(ctx)
		if err != nil {
			return mapErr(err, "list studio references")
		}
		ids := make([]core.ID, 0, len(both))
		for _, s := range both {
			if id, err := core.ParseID(s); err == nil {
				ids = append(ids, id)
			}
		}
		for chunk := range slices.Chunk(ids, upsertBatch) {
			if _, err := tx.write.ItemValue.Delete().Where(itemvalue.Kind(valueStudioID),
				itemvalue.Value(sourceID.String()), itemvalue.ItemIDIn(chunk...)).Exec(ctx); err != nil {
				return mapErr(err, "delete studio references")
			}
		}
		if _, err := tx.write.ItemValue.Update().Where(itemvalue.Kind(valueStudioID), itemvalue.Value(sourceID.String())).
			SetValue(targetID.String()).SetValueKey(targetID.String()).Save(ctx); err != nil {
			return mapErr(err, "move studio references")
		}
		hasLogo, err := tx.write.Image.Query().Where(image.StudioID(targetID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "find studio images")
		}
		if !hasLogo {
			if _, err := tx.write.Image.Update().Where(image.StudioID(sourceID)).SetStudioID(targetID).Save(ctx); err != nil {
				return mapErr(err, "move studio images")
			}
		}
		if err := (importLists{tx}).SetSubject(ctx, sourceID, targetID); err != nil {
			return err
		}
		// The source goes first, so that its external IDs do not conflict.
		if err := tx.write.Studio.DeleteOneID(sourceID).Exec(ctx); err != nil {
			return mapErr(err, "delete studio")
		}
		return studios{tx}.Update(ctx, &dst)
	})
}

func toStudio(s *ent.Studio) core.Studio {
	return core.Studio{
		ID:           s.ID,
		Kind:         core.StudioKind(s.Kind),
		Name:         s.Name,
		OriginalName: s.OriginalName,
		Aliases:      s.Aliases,
		ExternalIDs:  toProviderMap(s.ExternalIds),
		CreatedAt:    s.CreatedAt.UTC(),
	}
}
