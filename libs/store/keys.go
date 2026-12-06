package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/item"
	"github.com/mavioai/mavio/libs/store/internal/ent/itemlocalization"
	"github.com/mavioai/mavio/libs/store/internal/ent/itemvalue"
	"github.com/mavioai/mavio/libs/store/internal/ent/person"
)

// keysVersion identifies how the stored search and sort keys are derived
// (cleanValue, lowerFold, sortKey, pinyinKeys). Bump it whenever their output
// changes: Open then recomputes the keys of every existing row once,
// recording the version in schema_migrations. Version 2 added the pinyin keys
// of items, their localized names and people.
const keysVersion = "keys-2"

// ratingsVersion identifies how ratings are stored and inherited
// (inherit). Bump it whenever that changes: Open then recomputes
// the inherited ratings of every item once. Version 2 made unrated NULL
// instead of zero, in items and in policies' maximum ratings.
const ratingsVersion = "ratings-2"

// labelsVersion identifies how tags are kept for label filters (tagKeys,
// inherit). Bump it whenever that changes: Open then recomputes the tag
// keys and inherited tags of every item once.
const labelsVersion = "labels-1"

// backfillBatch is the number of rows read per backfill query.
const backfillBatch = 500

// backfillKeys recomputes the derived keys, inherited ratings and tags of all
// rows unless their current versions have been applied already.
func (s *Store) backfillKeys(ctx context.Context) error {
	err := s.backfill(ctx, keysVersion, func(tx *Store) error {
		if err := backfillItems(ctx, tx.write); err != nil {
			return err
		}
		if err := backfillValues(ctx, tx.write); err != nil {
			return err
		}
		if err := backfillLocalizations(ctx, tx.write); err != nil {
			return err
		}
		return backfillPeople(ctx, tx.write)
	})
	if err != nil {
		return err
	}
	err = s.backfill(ctx, ratingsVersion, func(tx *Store) error {
		if _, err := tx.write.Item.Update().Where(item.ParentalRating(0)).ClearParentalRating().Save(ctx); err != nil {
			return err
		}
		users, err := tx.write.User.Query().All(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			if a := u.Access; a.MaxParentalRating != nil && *a.MaxParentalRating == 0 {
				a.MaxParentalRating = nil
				if err := tx.write.User.UpdateOneID(u.ID).SetAccess(a).Exec(ctx); err != nil {
					return err
				}
			}
		}
		return tx.inherit(ctx, "c.parent_id IS NULL")
	})
	if err != nil {
		return err
	}
	return s.backfill(ctx, labelsVersion, func(tx *Store) error {
		if err := backfillTagKeys(ctx, tx.write); err != nil {
			return err
		}
		return tx.inherit(ctx, "c.parent_id IS NULL")
	})
}

// backfillTagKeys sets the tag_keys of every item from its tags.
func backfillTagKeys(ctx context.Context, c *ent.Client) error {
	var after core.ID
	for {
		list, err := c.Item.Query().Where(item.IDGT(after)).Order(ent.Asc(item.FieldID)).Limit(backfillBatch).
			WithValues(func(q *ent.ItemValueQuery) { q.Where(itemvalue.Kind(valueTag)).Order(ent.Asc(itemvalue.FieldOrd)) }).
			Select(item.FieldID).All(ctx)
		if err != nil {
			return err
		}
		for _, it := range list {
			tags := make([]string, len(it.Edges.Values))
			for i, v := range it.Edges.Values {
				tags[i] = v.Value
			}
			if err := c.Item.UpdateOneID(it.ID).SetTagKeys(tagKeys(tags)).Exec(ctx); err != nil {
				return err
			}
		}
		if len(list) < backfillBatch {
			return nil
		}
		after = list[len(list)-1].ID
	}
}

// backfill runs fn in a transaction that records version in
// schema_migrations, unless it is recorded already.
func (s *Store) backfill(ctx context.Context, version string, fn func(tx *Store) error) error {
	query := `SELECT version FROM schema_migrations WHERE version = ?`
	insert := `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`
	if s.dialect == DialectPostgres {
		query = `SELECT version FROM schema_migrations WHERE version = $1`
		insert = `INSERT INTO schema_migrations (version, applied_at) VALUES ($1, $2)`
	}
	var v string
	err := s.dbs[0].QueryRowContext(ctx, query, version).Scan(&v)
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("check %s: %w", version, err)
	}
	err = s.writeTx(ctx, func(tx *Store) error {
		if err := fn(tx); err != nil {
			return err
		}
		_, err := tx.tx.ExecContext(ctx, insert, version, time.Now().Unix())
		return err
	})
	if err != nil {
		return fmt.Errorf("backfill %s: %w", version, err)
	}
	return nil
}

func backfillItems(ctx context.Context, c *ent.Client) error {
	var after core.ID
	for {
		list, err := c.Item.Query().Where(item.IDGT(after)).Order(ent.Asc(item.FieldID)).
			Limit(backfillBatch).Select(item.FieldName, item.FieldSortName, item.FieldOriginalTitle).All(ctx)
		if err != nil {
			return err
		}
		for _, it := range list {
			pinyinKey, initialsKey := pinyinKeys(it.Name, it.OriginalTitle)
			err := c.Item.UpdateOneID(it.ID).
				SetSortKey(sortKey(cmp.Or(it.SortName, it.Name))).
				SetSearchKey(cleanValue(it.Name)).
				SetOriginalKey(lowerFold(it.OriginalTitle)).
				SetPinyinKey(pinyinKey).
				SetInitialsKey(initialsKey).
				Exec(ctx)
			if err != nil {
				return err
			}
		}
		if len(list) < backfillBatch {
			return nil
		}
		after = list[len(list)-1].ID
	}
}

func backfillValues(ctx context.Context, c *ent.Client) error {
	after := 0
	for {
		list, err := c.ItemValue.Query().Where(itemvalue.IDGT(after)).Order(ent.Asc(itemvalue.FieldID)).
			Limit(backfillBatch).Select(itemvalue.FieldValue).All(ctx)
		if err != nil {
			return err
		}
		for _, v := range list {
			if err := c.ItemValue.UpdateOneID(v.ID).SetValueKey(cleanValue(v.Value)).SetSortKey(sortKey(v.Value)).Exec(ctx); err != nil {
				return err
			}
		}
		if len(list) < backfillBatch {
			return nil
		}
		after = list[len(list)-1].ID
	}
}

func backfillLocalizations(ctx context.Context, c *ent.Client) error {
	var after core.ID
	for {
		list, err := c.ItemLocalization.Query().Where(itemlocalization.IDGT(after)).Order(ent.Asc(itemlocalization.FieldID)).
			Limit(backfillBatch).Select(itemlocalization.FieldName).All(ctx)
		if err != nil {
			return err
		}
		for _, l := range list {
			pinyinKey, initialsKey := pinyinKeys(l.Name)
			err := c.ItemLocalization.UpdateOneID(l.ID).
				SetSearchKey(cleanValue(l.Name)).
				SetSortKey(sortKey(l.Name)).
				SetPinyinKey(pinyinKey).
				SetInitialsKey(initialsKey).
				Exec(ctx)
			if err != nil {
				return err
			}
		}
		if len(list) < backfillBatch {
			return nil
		}
		after = list[len(list)-1].ID
	}
}

func backfillPeople(ctx context.Context, c *ent.Client) error {
	var after core.ID
	for {
		list, err := c.Person.Query().Where(person.IDGT(after)).Order(ent.Asc(person.FieldID)).
			Limit(backfillBatch).Select(person.FieldName, person.FieldSortName).All(ctx)
		if err != nil {
			return err
		}
		for _, p := range list {
			pinyinKey, initialsKey := pinyinKeys(p.Name)
			err := c.Person.UpdateOneID(p.ID).
				SetSearchKey(cleanValue(p.Name)).
				SetSortKey(sortKey(cmp.Or(p.SortName, p.Name))).
				SetPinyinKey(pinyinKey).
				SetInitialsKey(initialsKey).
				Exec(ctx)
			if err != nil {
				return err
			}
		}
		if len(list) < backfillBatch {
			return nil
		}
		after = list[len(list)-1].ID
	}
}
