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
	"github.com/mavioai/mavio/libs/store/internal/ent/credit"
	"github.com/mavioai/mavio/libs/store/internal/ent/image"
	"github.com/mavioai/mavio/libs/store/internal/ent/item"
	"github.com/mavioai/mavio/libs/store/internal/ent/person"
	"github.com/mavioai/mavio/libs/store/internal/ent/personalias"
	"github.com/mavioai/mavio/libs/store/internal/ent/predicate"
)

func itemID(id core.ID) predicate.Item     { return item.ID(id) }
func personID(id core.ID) predicate.Person { return person.ID(id) }

type people struct{ s *Store }

func (r people) Get(ctx context.Context, id core.ID) (core.Person, error) {
	p, err := r.s.read.Person.Query().Where(person.ID(id)).WithAliases(orderAliases).Only(ctx)
	if err != nil {
		return core.Person{}, mapErr(err, "get person "+id.String())
	}
	return toPerson(p), nil
}

func (r people) FindByName(ctx context.Context, name string) (core.Person, error) {
	p, err := r.s.read.Person.Query().Where(person.NameKey(strings.ToLower(name))).
		WithAliases(orderAliases).Order(ent.Asc(person.FieldID)).First(ctx)
	if err != nil {
		return core.Person{}, mapErr(err, "find person "+name)
	}
	return toPerson(p), nil
}

func (r people) Upsert(ctx context.Context, list ...core.Person) error {
	for i := range list {
		if err := list[i].Validate(); err != nil {
			return err
		}
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		for chunk := range slices.Chunk(list, upsertBatch) {
			builders := make([]*ent.PersonCreate, len(chunk))
			for i, p := range chunk {
				pinyinKey, initialsKey := pinyinKeys(p.Name)
				builders[i] = tx.write.Person.Create().
					SetID(p.ID).
					SetName(p.Name).
					SetNameKey(strings.ToLower(p.Name)).
					SetSortName(p.SortName).
					SetSearchKey(cleanValue(p.Name)).
					SetSortKey(sortKey(cmp.Or(p.SortName, p.Name))).
					SetPinyinKey(pinyinKey).
					SetInitialsKey(initialsKey).
					SetOverview(p.Overview).
					SetNillableBirthDate(p.BirthDate).
					SetNillableDeathDate(p.DeathDate).
					SetBirthPlace(p.BirthPlace).
					SetGender(string(p.Gender)).
					SetExternalIds(fromProviderMap(p.ExternalIDs)).
					SetNillableDetailsFetchedAt(p.DetailsFetchedAt)
			}
			err := tx.write.Person.CreateBulk(builders...).OnConflictColumns(person.FieldID).UpdateNewValues().Exec(ctx)
			if err != nil {
				return mapErr(err, "upsert people")
			}
		}
		return tx.replaceAliases(ctx, list)
	})
}

// replaceAliases sets the aliases of the people as given.
func (s *Store) replaceAliases(ctx context.Context, list []core.Person) error {
	ids := make([]core.ID, len(list))
	var builders []*ent.PersonAliasCreate
	for i, p := range list {
		ids[i] = p.ID
		for j, a := range p.Aliases {
			builders = append(builders, s.write.PersonAlias.Create().
				SetPersonID(p.ID).SetName(a.Name).SetNameKey(strings.ToLower(a.Name)).
				SetLanguage(a.Language).SetOrd(j))
		}
	}
	for chunk := range slices.Chunk(ids, upsertBatch) {
		if _, err := s.write.PersonAlias.Delete().Where(personalias.PersonIDIn(chunk...)).Exec(ctx); err != nil {
			return mapErr(err, "delete person aliases")
		}
	}
	for chunk := range slices.Chunk(builders, upsertBatch) {
		if err := s.write.PersonAlias.CreateBulk(chunk...).Exec(ctx); err != nil {
			return mapErr(err, "insert person aliases")
		}
	}
	return nil
}

func orderAliases(q *ent.PersonAliasQuery) { q.Order(ent.Asc(personalias.FieldOrd)) }

func (r people) Match(ctx context.Context, name string, externalIDs map[core.Provider]string) ([]core.Person, error) {
	query := func(ps ...predicate.Person) ([]core.Person, error) {
		list, err := r.s.read.Person.Query().Where(ps...).WithAliases(orderAliases).
			Order(ent.Asc(person.FieldID)).Limit(matchLimit).All(ctx)
		if err != nil {
			return nil, mapErr(err, "match people")
		}
		out := make([]core.Person, len(list))
		for i, p := range list {
			out[i] = toPerson(p)
		}
		return out, nil
	}
	if len(externalIDs) > 0 {
		var anyOf []predicate.Person
		for _, p := range slices.Sorted(maps.Keys(externalIDs)) {
			if externalIDs[p] == "" {
				continue
			}
			anyOf = append(anyOf, func(s *entsql.Selector) {
				s.Where(sqljson.ValueEQ(s.C(person.FieldExternalIds), externalIDs[p], sqljson.Path(string(p))))
			})
		}
		if len(anyOf) > 0 {
			found, err := query(person.Or(anyOf...))
			if err != nil || len(found) > 0 {
				return found, err
			}
		}
	}
	name = strings.TrimSpace(name)
	if name == "" || core.SingleWordName(name) {
		return nil, nil
	}
	key := strings.ToLower(name)
	found, err := query(person.NameKey(key))
	if err != nil || len(found) > 0 {
		return found, err
	}
	return query(person.HasAliasesWith(personalias.NameKey(key)))
}

// matchLimit bounds the entities a match returns: more than one is
// already ambiguous.
const matchLimit = 10

func (r people) Merge(ctx context.Context, sourceID, targetID core.ID) error {
	if sourceID == targetID {
		return fmt.Errorf("%w: a person cannot be merged into itself", core.ErrInvalid)
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		src, err := people{tx}.Get(ctx, sourceID)
		if err != nil {
			return err
		}
		dst, err := people{tx}.Get(ctx, targetID)
		if err != nil {
			return err
		}
		dst.AddAlias(core.PersonAlias{Name: src.Name})
		for _, a := range src.Aliases {
			dst.AddAlias(a)
		}
		dst.ExternalIDs = mergeIDs(dst.ExternalIDs, src.ExternalIDs)
		dst.Overview = cmp.Or(dst.Overview, src.Overview)
		dst.BirthDate = cmp.Or(dst.BirthDate, src.BirthDate)
		dst.DeathDate = cmp.Or(dst.DeathDate, src.DeathDate)
		dst.BirthPlace = cmp.Or(dst.BirthPlace, src.BirthPlace)
		dst.Gender = cmp.Or(dst.Gender, src.Gender)
		// Credits the target already has on an item are dropped.
		have, err := tx.write.Credit.Query().Where(credit.PersonID(targetID)).All(ctx)
		if err != nil {
			return mapErr(err, "list credits")
		}
		dup := make([]predicate.Credit, 0, len(have))
		for _, c := range have {
			dup = append(dup, credit.And(credit.ItemID(c.ItemID), credit.Kind(c.Kind)))
		}
		if len(dup) > 0 {
			if _, err := tx.write.Credit.Delete().Where(credit.PersonID(sourceID), credit.Or(dup...)).Exec(ctx); err != nil {
				return mapErr(err, "delete credits")
			}
		}
		if _, err := tx.write.Credit.Update().Where(credit.PersonID(sourceID)).SetPersonID(targetID).Save(ctx); err != nil {
			return mapErr(err, "move credits")
		}
		hasImages, err := tx.write.Image.Query().Where(image.PersonID(targetID)).Exist(ctx)
		if err != nil {
			return mapErr(err, "find images")
		}
		if !hasImages {
			if _, err := tx.write.Image.Update().Where(image.PersonID(sourceID)).SetPersonID(targetID).Save(ctx); err != nil {
				return mapErr(err, "move images")
			}
		}
		if err := (importLists{tx}).SetSubject(ctx, sourceID, targetID); err != nil {
			return err
		}
		if err := tx.write.Person.DeleteOneID(sourceID).Exec(ctx); err != nil {
			return mapErr(err, "delete person")
		}
		return people{tx}.Upsert(ctx, dst)
	})
}

// mergeIDs adds the external IDs of from that into lacks.
func mergeIDs(into, from map[core.Provider]string) map[core.Provider]string {
	out := maps.Clone(into)
	if out == nil {
		out = make(map[core.Provider]string, len(from))
	}
	for p, id := range from {
		if out[p] == "" {
			out[p] = id
		}
	}
	return out
}

func (r people) Search(ctx context.Context, q core.PersonQuery) ([]core.PersonCount, error) {
	if err := q.Validate(); err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit == 0 {
		limit = core.MaxPageSize
	}
	ps := []predicate.Credit{credit.HasItemWith(items(r).filter(q.Items)...)}
	if len(q.CreditKinds) > 0 {
		kinds := make([]string, len(q.CreditKinds))
		for i, k := range q.CreditKinds {
			kinds[i] = string(k)
		}
		ps = append(ps, credit.KindIn(kinds...))
	}
	srch, searching := parseSearch(q.Search)
	var rows []struct {
		ID    core.ID `sql:"person_id"`
		Count int     `sql:"item_count"`
	}
	err := r.s.read.Credit.Query().Where(ps...).Modify(func(s *entsql.Selector) {
		p := entsql.Table(person.Table).As("p")
		s.Join(p).On(s.C(credit.FieldPersonID), p.C(person.FieldID))
		key := p.C(person.FieldSearchKey)
		if searching {
			s.Where(srch.match(searchCols{
				clean: key, sort: p.C(person.FieldSortKey),
				pinyin: p.C(person.FieldPinyinKey), initials: p.C(person.FieldInitialsKey),
			}))
		}
		// Grouping by the people's key lets PostgreSQL order by their
		// other columns.
		s.Select(entsql.As(p.C(person.FieldID), "person_id"),
			entsql.As("COUNT(DISTINCT "+s.C(credit.FieldItemID)+")", "item_count"),
		).GroupBy(p.C(person.FieldID))
		if searching {
			if r := srch.initialsRank(likeCol(p.C(person.FieldInitialsKey))); r != nil {
				s.OrderExpr(r)
			}
			s.OrderExpr(srch.rank(key))
		}
		s.OrderBy(p.C(person.FieldSortKey), p.C(person.FieldID)).Limit(limit).Offset(q.Offset)
	}).Scan(ctx, &rows)
	if err != nil {
		return nil, mapErr(err, "search people")
	}
	ids := make([]core.ID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	list, err := r.s.read.Person.Query().Where(person.IDIn(ids...)).WithAliases(orderAliases).All(ctx)
	if err != nil {
		return nil, mapErr(err, "get people")
	}
	byID := make(map[core.ID]*ent.Person, len(list))
	for _, p := range list {
		byID[p.ID] = p
	}
	out := make([]core.PersonCount, 0, len(rows))
	for _, row := range rows {
		if p, ok := byID[row.ID]; ok {
			out = append(out, core.PersonCount{Person: toPerson(p), Count: row.Count})
		}
	}
	return out, nil
}

func (r people) CreditsForItem(ctx context.Context, itemID core.ID) ([]core.Credit, error) {
	list, err := r.s.read.Credit.Query().Where(credit.ItemID(itemID)).
		Order(ent.Asc(credit.FieldOrd), ent.Asc(credit.FieldID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list credits")
	}
	out := make([]core.Credit, len(list))
	for i, c := range list {
		out[i] = core.Credit{ItemID: c.ItemID, PersonID: c.PersonID, Kind: core.CreditKind(c.Kind), Role: c.Role, Order: c.Ord}
	}
	return out, nil
}

func (r people) ReplaceCredits(ctx context.Context, itemID core.ID, credits []core.Credit) error {
	for i := range credits {
		credits[i].ItemID = itemID
		if err := credits[i].Validate(); err != nil {
			return err
		}
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		if _, err := tx.write.Credit.Delete().Where(credit.ItemID(itemID)).Exec(ctx); err != nil {
			return mapErr(err, "delete credits")
		}
		for chunk := range slices.Chunk(credits, upsertBatch) {
			builders := make([]*ent.CreditCreate, len(chunk))
			for i, c := range chunk {
				builders[i] = tx.write.Credit.Create().
					SetItemID(itemID).
					SetPersonID(c.PersonID).
					SetKind(string(c.Kind)).
					SetRole(c.Role).
					SetOrd(c.Order)
			}
			if err := tx.write.Credit.CreateBulk(builders...).Exec(ctx); err != nil {
				return mapErr(err, "insert credits")
			}
		}
		return nil
	})
}

func toPerson(p *ent.Person) core.Person {
	return core.Person{
		ID:               p.ID,
		Name:             p.Name,
		SortName:         p.SortName,
		Overview:         p.Overview,
		BirthDate:        utcPtr(p.BirthDate),
		DeathDate:        utcPtr(p.DeathDate),
		BirthPlace:       p.BirthPlace,
		Gender:           core.Gender(p.Gender),
		Aliases:          toAliases(p.Edges.Aliases),
		ExternalIDs:      toProviderMap(p.ExternalIds),
		DetailsFetchedAt: utcPtr(p.DetailsFetchedAt),
	}
}

func toAliases(list []*ent.PersonAlias) []core.PersonAlias {
	if len(list) == 0 {
		return nil
	}
	out := make([]core.PersonAlias, len(list))
	for i, a := range list {
		out[i] = core.PersonAlias{Name: a.Name, Language: a.Language}
	}
	return out
}
