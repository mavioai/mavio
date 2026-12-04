package library

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mavioai/mavio/libs/core"
)

// seasonFor returns the item an episode found under parent goes in:
// parent itself, unless it is a series. A series' episodes outside season
// folders go in its season of their number, which is made without a
// folder when the series has none, as Jellyfin's
// SeriesMetadataService.CreateSeasonsAsync makes a season for every season
// number of a series' episodes: a series always holds seasons, and
// seasons episodes.
func (p *saver) seasonFor(ctx context.Context, n Node, parent core.ID) (core.ID, error) {
	if n.Kind != core.KindEpisode || n.Extra != "" || parent.IsZero() {
		return parent, nil
	}
	series, err := p.tx.Items().Get(ctx, parent)
	if errors.Is(err, core.ErrNotFound) {
		return parent, nil
	}
	if err != nil {
		return core.NilID, err
	}
	if series.Kind != core.KindSeries {
		return parent, nil
	}
	seasons, err := seasonsOf(ctx, p.tx, series.ID)
	if err != nil {
		return core.NilID, err
	}
	if s, ok := seasonNumbered(seasons, n.ParentIndex); ok {
		if s.Virtual || s.MissingSince != nil {
			// A virtual season becomes a season of files, and a season
			// without a folder whose episodes were gone has one again.
			s.Virtual, s.MissingSince, s.ScanGeneration = false, nil, p.scan.gen
			if err := p.tx.Items().Upsert(ctx, s); err != nil {
				return core.NilID, fmt.Errorf("season %s: %w", s.ID, err)
			}
			p.saved++
		}
		return s.ID, nil
	}
	s := core.Item{
		ID: core.NewID(), LibraryID: series.LibraryID, ParentID: series.ID, Kind: core.KindSeason,
		Name: "Season Unknown", IndexNumber: n.ParentIndex, DateAdded: p.scan.now(), ScanGeneration: p.scan.gen,
	}
	if n.ParentIndex != nil {
		s.Name = seasonName(*n.ParentIndex)
	}
	if s.Monitored, err = p.monitored(ctx, Node{Kind: core.KindSeason, Index: n.ParentIndex}, series.ID); err != nil {
		return core.NilID, err
	}
	if err := p.tx.Items().Upsert(ctx, s); err != nil {
		return core.NilID, fmt.Errorf("season %v of %s: %w", n.ParentIndex, series.Name, err)
	}
	p.saved++
	*p.refreshes = append(*p.refreshes, s.ID)
	return s.ID, nil
}

// seasonsOf lists a series' seasons, virtual and missing ones too.
func seasonsOf(ctx context.Context, st core.Store, seriesID core.ID) ([]core.Item, error) {
	var out []core.Item
	q := core.ItemQuery{ParentID: seriesID, Kinds: []core.ItemKind{core.KindSeason}, IncludeVirtual: true, IncludeMissing: true}
	for it, err := range st.Items().Walk(ctx, q) {
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// seasonNumbered picks the season of a number an episode outside season
// folders goes in: a present season, else a virtual one, else a season
// without a folder that is missing. A season folder that is gone is not
// taken, for its items are purged with it.
func seasonNumbered(seasons []core.Item, number *int) (core.Item, bool) {
	rank := func(s core.Item) int {
		switch {
		case s.MissingSince == nil && !s.Virtual:
			return 0
		case s.Virtual:
			return 1
		case s.Path == "":
			return 2
		}
		return -1
	}
	var best core.Item
	found := false
	for _, s := range seasons {
		r := rank(s)
		if r < 0 || !sameNumber(s.IndexNumber, number) {
			continue
		}
		if !found || r < rank(best) {
			best, found = s, true
		}
	}
	return best, found
}

func sameNumber(a, b *int) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// folderless tells whether an item is a season without a folder: one a
// scan made for episodes outside season folders.
func folderless(it core.Item) bool {
	return it.Kind == core.KindSeason && it.Path == "" && !it.Virtual
}

// folderlessSeasons keeps the seasons without folders in step with their
// episodes once a scan has marked what is gone: one left without episodes
// is deleted, one whose episodes are all gone is missing with them, one
// whose episodes are all virtual becomes virtual, and one with an episode
// file is present.
func (sc *scan) folderlessSeasons(ctx context.Context, now time.Time) error {
	var seasons []core.Item
	q := core.ItemQuery{LibraryIDs: []core.ID{sc.lib.ID}, Kinds: []core.ItemKind{core.KindSeason}, IncludeMissing: true}
	for it, err := range sc.Store.Items().Walk(ctx, q) {
		if err != nil {
			return err
		}
		if folderless(it) {
			seasons = append(seasons, it)
		}
	}
	var empty []core.ID
	for _, s := range seasons {
		var present, virtual, gone bool
		q := core.ItemQuery{ParentID: s.ID, Kinds: []core.ItemKind{core.KindEpisode}, IncludeVirtual: true, IncludeMissing: true}
		for ep, err := range sc.Store.Items().Walk(ctx, q) {
			if err != nil {
				return err
			}
			switch {
			case ep.Virtual:
				virtual = true
			case ep.MissingSince != nil:
				gone = true
			default:
				present = true
			}
		}
		next := s
		switch {
		case present:
			next.MissingSince = nil
		case virtual:
			next.Virtual, next.MissingSince = true, nil
		case gone:
			if next.MissingSince == nil {
				next.MissingSince = &now
			}
		default:
			empty = append(empty, s.ID)
			continue
		}
		if next.Virtual == s.Virtual && (next.MissingSince == nil) == (s.MissingSince == nil) {
			continue
		}
		if err := sc.Store.Items().Upsert(ctx, next); err != nil {
			return fmt.Errorf("season %s: %w", s.ID, err)
		}
	}
	if len(empty) == 0 {
		return nil
	}
	sc.logger().InfoContext(ctx, "removing seasons without episodes", "count", len(empty))
	return sc.Store.Items().Delete(ctx, empty...)
}
