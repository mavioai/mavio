package library

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/metadata"
)

// resolveGenres gives an item the canonical genres its genre names map
// to, when its metadata gave none: each name's keys, by alias or name.
func resolveGenres(ctx context.Context, tx core.Store, it *core.Item) error {
	if len(it.GenreKeys) > 0 || len(it.Genres) == 0 {
		return nil
	}
	for _, name := range it.Genres {
		keys, err := tx.Genres().MatchAlias(ctx, name)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if !slices.Contains(it.GenreKeys, k) {
				it.GenreKeys = append(it.GenreKeys, k)
			}
		}
	}
	return nil
}

// resolveStudios matches an item's studio names to studio entities, in
// order, creating those that match none: by the studios the most trusted
// source with any credits, which identify them, else by name. Studios a
// source identifies gain the external IDs and logo it gives. A name that
// may be several studios is credited to the first and returned as a
// candidate for review. Locked studios keep their entities.
func resolveStudios(ctx context.Context, tx core.Store, it *core.Item, results []*metadata.Result) ([]core.MetadataCandidate, error) {
	if slices.Contains(it.LockedFields, core.FieldStudios) && len(it.StudioIDs) > 0 {
		// Studios locked keep the entities they were given, as a review
		// chose them.
		return nil, nil
	}
	var credited []metadata.Studio
	for i := len(results) - 1; i >= 0 && credited == nil; i-- {
		credited = results[i].Studios
	}
	it.StudioIDs = nil
	var candidates []core.MetadataCandidate
	used := make([]bool, len(credited))
	for _, name := range it.Studios {
		s := metadata.Studio{StudioRef: core.StudioRef{Name: name}}
		// Names pair with credits in order, so that a JAV work's maker and
		// label of the same name stay two studios; a name given again
		// takes its first credit.
		i := -1
		for j, c := range credited {
			if strings.EqualFold(c.Name, name) && (i < 0 || used[i] && !used[j]) {
				i = j
			}
		}
		if i >= 0 {
			s, used[i] = credited[i], true
		}
		s.Kind = cmp.Or(s.Kind, core.StudioGeneric)
		id, ambiguous, err := matchStudio(ctx, tx, s)
		if err != nil {
			return nil, err
		}
		if len(ambiguous) > 1 {
			candidates = append(candidates, core.MetadataCandidate{
				Field: core.FieldStudios, Value: name, Matches: ambiguous, Reason: core.ReasonAmbiguous,
			})
		}
		if !slices.Contains(it.StudioIDs, id) {
			it.StudioIDs = append(it.StudioIDs, id)
		}
	}
	return candidates, nil
}

// editStudios matches an item's studios again after their names were
// edited: a name it had keeps its studio, the others are matched by name,
// as studios of no particular kind are.
func editStudios(ctx context.Context, tx core.Store, it *core.Item, names []string, ids []core.ID) error {
	// A name given more than once, as a JAV work's maker and label of the
	// same name, keeps its studios in order.
	kept := map[string][]core.ID{}
	if len(names) == len(ids) {
		for i, n := range names {
			kept[strings.ToLower(n)] = append(kept[strings.ToLower(n)], ids[i])
		}
	}
	it.StudioIDs = nil
	for _, name := range it.Studios {
		var id core.ID
		queue, ok := kept[strings.ToLower(name)]
		if ok {
			id = queue[0]
			if len(queue) > 1 {
				kept[strings.ToLower(name)] = queue[1:]
			}
		} else {
			var err error
			if id, _, err = matchStudio(ctx, tx, metadata.Studio{StudioRef: core.StudioRef{Name: name, Kind: core.StudioGeneric}}); err != nil {
				return err
			}
		}
		if !slices.Contains(it.StudioIDs, id) {
			it.StudioIDs = append(it.StudioIDs, id)
		}
	}
	return nil
}

// matchStudio returns the studio s is, creating it when it matches none,
// and the IDs of all it matches when it matches several.
func matchStudio(ctx context.Context, tx core.Store, s metadata.Studio) (core.ID, []core.ID, error) {
	matches, err := tx.Studios().Match(ctx, s.StudioRef)
	if err != nil {
		return core.ID{}, nil, err
	}
	if len(matches) == 0 {
		st := core.Studio{
			ID: core.NewID(), Kind: s.Kind, Name: s.Name, OriginalName: s.OriginalName, ExternalIDs: maps.Clone(s.ExternalIDs),
		}
		if err := tx.Studios().Create(ctx, &st); err != nil {
			return core.ID{}, nil, err
		}
		return st.ID, nil, keepLogo(ctx, tx, st.ID, s.LogoURL)
	}
	st := matches[0]
	var ids []core.ID
	if len(matches) > 1 {
		for _, m := range matches {
			ids = append(ids, m.ID)
		}
		return st.ID, ids, nil
	}
	merged := mergeIDs(maps.Clone(st.ExternalIDs), s.ExternalIDs)
	if !maps.Equal(merged, st.ExternalIDs) || st.OriginalName == "" && s.OriginalName != "" {
		st.ExternalIDs, st.OriginalName = merged, cmp.Or(st.OriginalName, s.OriginalName)
		// Another studio holding one of the IDs leaves this one as it is,
		// for an administrator to merge.
		if err := tx.Studios().Update(ctx, &st); err != nil && !errors.Is(err, core.ErrConflict) {
			return core.ID{}, nil, err
		}
	}
	return st.ID, nil, keepLogo(ctx, tx, st.ID, s.LogoURL)
}

// keepLogo gives a studio without images the logo a source names.
func keepLogo(ctx context.Context, tx core.Store, studioID core.ID, url string) error {
	if url == "" {
		return nil
	}
	existing, err := tx.Images().ListForOwner(ctx, studioID)
	if err != nil || len(existing) > 0 {
		return err
	}
	return tx.Images().Replace(ctx, studioID, []core.Image{{ID: core.NewID(), OwnerID: studioID, Kind: core.ImageLogo, RemoteURL: url}})
}

// candidatesOf collects the candidates of results, each value of a field
// once.
func candidatesOf(results []*metadata.Result, more ...core.MetadataCandidate) []core.MetadataCandidate {
	var out []core.MetadataCandidate
	add := func(c core.MetadataCandidate) {
		if !slices.ContainsFunc(out, func(o core.MetadataCandidate) bool { return o.Field == c.Field && o.Value == c.Value }) {
			out = append(out, c)
		}
	}
	for _, res := range results {
		for _, c := range res.Candidates {
			add(c)
		}
	}
	for _, c := range more {
		add(c)
	}
	return out
}
