package core

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Genre is a canonical genre: a stable key items reference by
// Item.GenreKeys, its names in each language, and the raw words that
// map to it.
type Genre struct {
	// Key is "<namespace>:<name>", such as "tmdb:878" or "jav:creampie".
	Key string
	// Names are the genre's display names by language (BCP 47, such as
	// "en", "zh-Hans").
	Names map[string]string
	// Aliases are raw words, as metadata gives genres, that map to the
	// genre; they match case-insensitively.
	Aliases []string
}

// Validate checks the genre's invariants.
func (g *Genre) Validate() error {
	ns, name, ok := strings.Cut(g.Key, ":")
	switch {
	case !ok || ns == "" || name == "":
		return fmt.Errorf("%w: genre key %q is not <namespace>:<name>", ErrInvalid, g.Key)
	case len(g.Names) == 0:
		return fmt.Errorf("%w: genre %s has no name", ErrInvalid, g.Key)
	}
	for _, a := range g.Aliases {
		if strings.TrimSpace(a) == "" {
			return fmt.Errorf("%w: genre %s has an empty alias", ErrInvalid, g.Key)
		}
	}
	return nil
}

// NameIn returns the genre's name in the language, falling back to the
// language without its region or script ("zh" for "zh-Hans"), then to
// English, then to any name.
func (g *Genre) NameIn(lang string) string {
	for l := lang; l != ""; {
		if n, ok := g.Names[l]; ok && n != "" {
			return n
		}
		i := strings.LastIndexByte(l, '-')
		if i < 0 {
			break
		}
		l = l[:i]
	}
	if n := g.Names["en"]; n != "" {
		return n
	}
	langs := slices.Sorted(maps.Keys(g.Names))
	if len(langs) == 0 {
		return ""
	}
	return g.Names[langs[0]]
}

// GenreRepository stores the genre vocabulary.
type GenreRepository interface {
	// Get returns ErrNotFound for an unknown key.
	Get(ctx context.Context, key string) (Genre, error)
	// List returns the genres whose keys start with prefix (all for an
	// empty one), ordered by key.
	List(ctx context.Context, prefix string) ([]Genre, error)
	// Merge adds genres or merges them into those with the same keys:
	// names given replace those of their languages, and aliases are
	// added.
	Merge(ctx context.Context, genres ...Genre) error
	// Replace sets a genre's names and aliases as given.
	Replace(ctx context.Context, g *Genre) error
	// Delete removes a genre and its references from items.
	Delete(ctx context.Context, key string) error
	// MatchAlias returns the keys of the genres one of whose aliases or
	// names is word, ignoring case.
	MatchAlias(ctx context.Context, word string) ([]string, error)
}
