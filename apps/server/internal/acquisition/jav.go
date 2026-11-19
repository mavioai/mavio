package acquisition

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
)

// javKeyIndex returns the wanted JAV works by code key, read once per run.
func (rn *run) javKeyIndex(ctx context.Context) (map[string]core.ID, error) {
	if rn.javRead {
		return rn.javKeys, nil
	}
	wanted, err := rn.rt.Store.Wanted().List(ctx)
	if err != nil {
		return nil, err
	}
	keys := map[string]core.ID{}
	for _, w := range wanted {
		it, err := rn.rt.Store.Items().Get(ctx, w.ItemID)
		if errors.Is(err, core.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if it.Kind == core.KindJAV && it.CodeKey != "" {
			keys[it.CodeKey] = it.ID
		}
	}
	rn.javKeys, rn.javRead = keys, true
	return keys, nil
}

// findJAV returns the FindJAV of decisions: a pending release's own work,
// else the wanted work of the release's code.
func (rn *run) findJAV(b *batch) acquire.FindJAV {
	return func(ctx context.Context, key string, r *acquire.Release, _ *acquire.Search) (*acquire.Target, *acquire.Item, error) {
		if id, ok := b.targets[r]; ok {
			return rn.targetOf(ctx, id)
		}
		keys, err := rn.javKeyIndex(ctx)
		if err != nil {
			return nil, nil, err
		}
		id, ok := keys[key]
		if !ok {
			return nil, nil, nil
		}
		return rn.targetOf(ctx, id)
	}
}

// decideMovies decides on releases for wanted movies and JAV works: those
// of a search for a JAV work, a JAV work's pending releases and those
// whose code a wanted JAV work has are decided on by code, the rest as
// movies'. s is nil for RSS syncs and pushed releases.
func (rn *run) decideMovies(ctx context.Context, b *batch, s *acquire.Search, pushed bool) ([]acquire.Decision, error) {
	if s != nil {
		m, err := rn.movie(ctx, s.TargetID)
		if err != nil {
			return nil, err
		}
		if m.item.Kind == core.KindJAV {
			return rn.engine.DecideJAV(ctx, b.releases, s, pushed, rn.findJAV(b)), nil
		}
		return rn.engine.DecideMovies(ctx, b.releases, s, pushed, rn.findMovie(b)), nil
	}
	keys, err := rn.javKeyIndex(ctx)
	if err != nil {
		return nil, err
	}
	var movies, javs []*acquire.Release
	for _, r := range b.releases {
		if rn.isJAV(ctx, b, r, keys) {
			javs = append(javs, r)
		} else {
			movies = append(movies, r)
		}
	}
	decisions := rn.engine.DecideMovies(ctx, movies, nil, pushed, rn.findMovie(b))
	return append(decisions, rn.engine.DecideJAV(ctx, javs, nil, pushed, rn.findJAV(b))...), nil
}

// isJAV reports whether a release is decided on by code: a pending
// release of a JAV work, or one whose code a wanted work has.
func (rn *run) isJAV(ctx context.Context, b *batch, r *acquire.Release, keys map[string]core.ID) bool {
	if id, ok := b.targets[r]; ok {
		m, err := rn.movie(ctx, id)
		return err == nil && m.item.Kind == core.KindJAV
	}
	if len(keys) == 0 {
		return false
	}
	code, _, ok := jav.FromRelease(r.Title)
	_, wanted := keys[code.Key]
	return ok && wanted
}

// javFile reports whether a downloaded file is of a JAV work, by the code
// of its name, else of its download's title, and returns the variant its
// names mark.
func javFile(it core.Item, d *core.Download, f importFile) (core.Variant, bool) {
	name := filepath.Base(f.path)
	code, _, ok := jav.FromFilename(name)
	if !ok {
		code, _, ok = jav.FromRelease(d.Title)
	}
	if !ok || code.Key != it.CodeKey {
		return core.Variant{}, false
	}
	return jav.Variant(name, code, d.Title), true
}

// NewJAV is a JAV work to add by its code.
type NewJAV struct {
	LibraryID        core.ID
	Code             string
	QualityProfileID core.ID
	Tags             []string
	// Unmonitored adds the work without monitoring it.
	Unmonitored bool
	// AddedBy is the import list adding the work.
	AddedBy core.ID
	// Search searches for the work once added.
	Search bool
	// Title and ReleaseDate (an ISO 8601 calendar date) are what a list
	// knows of the work, kept until it is scraped.
	Title, ReleaseDate string
}

// AddJAV adds a JAV work to a JAV library by its code, as AddMovie adds a
// movie: a virtual monitored work scraped by the library's metadata
// providers and wanted with a movie quality profile. A library that has
// the work fails with core.ErrConflict. A work the providers fail to
// scrape is kept, named by its code, for a later refresh; an unmonitored
// one is not scraped until it is wanted or opened.
func (r *Runtime) AddJAV(ctx context.Context, n NewJAV) (core.Item, core.Wanted, error) {
	lib, err := r.Store.Libraries().Get(ctx, n.LibraryID)
	if err != nil {
		return core.Item{}, core.Wanted{}, err
	}
	if lib.Kind != core.LibraryJAV {
		return core.Item{}, core.Wanted{}, fmt.Errorf("%w: library %s is not a JAV library", core.ErrInvalid, lib.Name)
	}
	code, ok := jav.Parse(n.Code)
	if !ok {
		return core.Item{}, core.Wanted{}, fmt.Errorf("%w: %q is not a JAV code", core.ErrInvalid, n.Code)
	}
	if err := r.checkProfile(ctx, n.QualityProfileID, core.KindMovie); err != nil {
		return core.Item{}, core.Wanted{}, err
	}
	for _, err := range r.Store.Items().Walk(ctx, core.ItemQuery{
		LibraryIDs: []core.ID{lib.ID}, Kinds: []core.ItemKind{core.KindJAV}, CodeKey: code.Key,
		IncludeVirtual: true, IncludeMissing: true,
	}) {
		if err != nil {
			return core.Item{}, core.Wanted{}, err
		}
		return core.Item{}, core.Wanted{}, fmt.Errorf("%w: library %s has %s", core.ErrConflict, lib.Name, code.Display)
	}
	now := r.now()
	it := core.Item{
		ID: core.NewID(), LibraryID: lib.ID, Kind: core.KindJAV, Name: code.Display, DateAdded: now,
		Virtual: true, Monitored: !n.Unmonitored, Code: code.Display, CodeKey: code.Key, JAVSystem: code.System,
		OriginalTitle: n.Title,
	}
	if d, err := time.Parse(time.DateOnly, n.ReleaseDate); err == nil {
		it.PremiereDate = &d
		it.ProductionYear = d.Year()
	}
	if err := r.Store.Items().Upsert(ctx, it); err != nil {
		return core.Item{}, core.Wanted{}, err
	}
	if r.Scrape != nil && !n.Unmonitored {
		scraped, err := r.Scrape(ctx, lib, it.ID)
		if err != nil {
			if ctx.Err() != nil {
				return core.Item{}, core.Wanted{}, ctx.Err()
			}
			r.logger().WarnContext(ctx, "couldn't scrape added JAV work", "item", it.ID, "code", code.Display, "err", err)
		} else {
			it = scraped
		}
	}
	w := core.Wanted{
		ItemID: it.ID, QualityProfileID: n.QualityProfileID, MinimumAvailability: core.AvailabilityReleased,
		Tags: n.Tags, AddedAt: now, AddedBy: n.AddedBy,
	}
	if err := r.Store.Wanted().Put(ctx, &w); err != nil {
		return core.Item{}, core.Wanted{}, err
	}
	r.logger().InfoContext(ctx, "added JAV work", "item", it.ID, "code", code.Display)
	if n.Search && !n.Unmonitored {
		if _, err := r.QueueSearch(ctx, []core.ID{it.ID}, false); err != nil {
			return it, w, err
		}
	}
	return it, w, nil
}
