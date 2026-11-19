package store

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	entsql "entgo.io/ent/dialect/sql"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/store/internal/ent"
	"github.com/mavioai/mavio/libs/store/internal/ent/genre"
	"github.com/mavioai/mavio/libs/store/internal/ent/genrealias"
	"github.com/mavioai/mavio/libs/store/internal/ent/itemvalue"
)

type genres struct{ s *Store }

// Genres returns the genre repository.
func (s *Store) Genres() core.GenreRepository { return genres{s} }

func (r genres) Get(ctx context.Context, key string) (core.Genre, error) {
	row, err := r.s.read.Genre.Query().Where(genre.ID(key)).WithAliases(orderGenreAliases).Only(ctx)
	if err != nil {
		return core.Genre{}, mapErr(err, "get genre "+key)
	}
	return toGenre(row), nil
}

func (r genres) List(ctx context.Context, prefix string) ([]core.Genre, error) {
	query := r.s.read.Genre.Query()
	if prefix != "" {
		query = query.Where(func(s *entsql.Selector) { s.Where(entsql.HasPrefix(s.C(genre.FieldID), prefix)) })
	}
	rows, err := query.WithAliases(orderGenreAliases).Order(ent.Asc(genre.FieldID)).All(ctx)
	if err != nil {
		return nil, mapErr(err, "list genres")
	}
	out := make([]core.Genre, len(rows))
	for i, row := range rows {
		out[i] = toGenre(row)
	}
	return out, nil
}

func (r genres) Merge(ctx context.Context, list ...core.Genre) error {
	for i := range list {
		if err := list[i].Validate(); err != nil {
			return err
		}
	}
	return r.s.writeTx(ctx, func(tx *Store) error {
		for _, g := range list {
			old, err := genres{tx}.Get(ctx, g.Key)
			switch {
			case err == nil:
				maps.Copy(old.Names, g.Names)
				for _, a := range g.Aliases {
					if !slices.ContainsFunc(old.Aliases, func(b string) bool { return strings.EqualFold(a, b) }) {
						old.Aliases = append(old.Aliases, a)
					}
				}
				g = old
			case !errors.Is(err, core.ErrNotFound):
				return err
			}
			if err := (genres{tx}).put(ctx, &g); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r genres) Replace(ctx context.Context, g *core.Genre) error {
	if err := g.Validate(); err != nil {
		return err
	}
	return r.s.writeTx(ctx, func(tx *Store) error { return genres{tx}.put(ctx, g) })
}

// put writes a genre with its names and aliases.
func (r genres) put(ctx context.Context, g *core.Genre) error {
	err := r.s.write.Genre.Create().SetID(g.Key).SetNames(g.Names).
		OnConflictColumns(genre.FieldID).UpdateNewValues().Exec(ctx)
	if err != nil {
		return mapErr(err, "put genre "+g.Key)
	}
	if _, err := r.s.write.GenreAlias.Delete().Where(genrealias.GenreID(g.Key)).Exec(ctx); err != nil {
		return mapErr(err, "delete genre aliases")
	}
	var builders []*ent.GenreAliasCreate
	seen := map[string]bool{}
	add := func(word string, name bool) {
		key := strings.ToLower(strings.TrimSpace(word))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		builders = append(builders, r.s.write.GenreAlias.Create().SetGenreID(g.Key).
			SetAlias(word).SetAliasKey(key).SetName(name).SetOrd(len(builders)))
	}
	for _, a := range g.Aliases {
		add(a, false)
	}
	for _, lang := range slices.Sorted(maps.Keys(g.Names)) {
		add(g.Names[lang], true)
	}
	return mapErr(r.s.write.GenreAlias.CreateBulk(builders...).Exec(ctx), "insert genre aliases")
}

func (r genres) Delete(ctx context.Context, key string) error {
	return r.s.writeTx(ctx, func(tx *Store) error {
		if _, err := tx.write.ItemValue.Delete().Where(itemvalue.Kind(valueGenreKey), itemvalue.Value(key)).Exec(ctx); err != nil {
			return mapErr(err, "delete genre references")
		}
		return mapErr(tx.write.Genre.DeleteOneID(key).Exec(ctx), "delete genre "+key)
	})
}

func (r genres) MatchAlias(ctx context.Context, word string) ([]string, error) {
	key := strings.ToLower(strings.TrimSpace(word))
	if key == "" {
		return nil, nil
	}
	keys, err := r.s.read.GenreAlias.Query().Where(genrealias.AliasKey(key)).
		Unique(true).Select(genrealias.FieldGenreID).Strings(ctx)
	if err != nil {
		return nil, mapErr(err, "match genre "+word)
	}
	slices.Sort(keys)
	return slices.Compact(keys), nil
}

func orderGenreAliases(q *ent.GenreAliasQuery) { q.Order(ent.Asc(genrealias.FieldOrd)) }

func toGenre(g *ent.Genre) core.Genre {
	out := core.Genre{Key: g.ID, Names: g.Names}
	for _, a := range g.Edges.Aliases {
		if !a.Name {
			out.Aliases = append(out.Aliases, a.Alias)
		}
	}
	return out
}
