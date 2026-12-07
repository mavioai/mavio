package acquisition

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/core"
)

// AddDefaultProfiles adds the default quality profiles of movies and of
// series when there are none of the kind, as Radarr's and Sonarr's
// QualityProfileService do on ApplicationStartedEvent: Any, SD, HD-720p,
// HD-1080p, Ultra-HD and HD - 720p/1080p, scoring every custom format 0.
// JAV works get theirs as addJAVProfiles tells.
func (r *Runtime) AddDefaultProfiles(ctx context.Context) error {
	stored, err := r.Store.CustomFormats().List(ctx)
	if err != nil {
		return fmt.Errorf("list custom formats: %w", err)
	}
	formats := make([]acquire.CustomFormat, 0, len(stored))
	for _, f := range stored {
		cf, err := acquire.CustomFormatFromCore(f)
		if err != nil {
			return err
		}
		formats = append(formats, cf)
	}
	added := map[core.ItemKind]bool{}
	for _, kind := range []core.ItemKind{core.KindMovie, core.KindSeries} {
		existing, err := r.Store.QualityProfiles().List(ctx, kind)
		if err != nil {
			return fmt.Errorf("list %s quality profiles: %w", kind, err)
		}
		if len(existing) > 0 {
			continue
		}
		k, err := acquire.KindFromCore(kind)
		if err != nil {
			return err
		}
		r.logger().InfoContext(ctx, "setting up default quality profiles", "kind", kind)
		if err := r.putProfiles(ctx, kind, acquire.DefaultProfiles(k, formats)); err != nil {
			return err
		}
		added[kind] = true
	}
	return r.addJAVProfiles(ctx, formats, added[core.KindMovie])
}

// putProfiles stores new profiles of a kind.
func (r *Runtime) putProfiles(ctx context.Context, kind core.ItemKind, profiles []acquire.QualityProfile) error {
	for _, p := range profiles {
		cp, err := acquire.QualityProfileToCore(p, kind)
		if err != nil {
			return err
		}
		cp.ID = core.NewID()
		if err := r.Store.QualityProfiles().Put(ctx, &cp); err != nil {
			return fmt.Errorf("add quality profile %q: %w", cp.Name, err)
		}
	}
	return nil
}

// addJAVProfiles adds the quality profiles of JAV works when there are
// none: the defaults of libs/acquire on a new server, whose movie
// profiles were just added; else copies of the movie profiles and
// definitions, JAV works before ranked as movies, the JAV works wanted
// and the JAV import lists moving from each movie profile to its copy.
func (r *Runtime) addJAVProfiles(ctx context.Context, formats []acquire.CustomFormat, newServer bool) error {
	existing, err := r.Store.QualityProfiles().List(ctx, core.KindJAV)
	if err != nil {
		return fmt.Errorf("list JAV quality profiles: %w", err)
	}
	if len(existing) > 0 {
		return nil
	}
	if newServer {
		r.logger().InfoContext(ctx, "setting up default quality profiles", "kind", core.KindJAV)
		return r.putProfiles(ctx, core.KindJAV, acquire.DefaultJAVProfiles(formats))
	}
	r.logger().InfoContext(ctx, "setting up JAV quality profiles from the movie profiles")
	return r.Store.InTx(ctx, func(tx core.Store) error {
		movies, err := tx.QualityProfiles().List(ctx, core.KindMovie)
		if err != nil {
			return err
		}
		copies := map[core.ID]core.ID{}
		for _, p := range movies {
			c := p
			c.ID, c.Kind = core.NewID(), core.KindJAV
			c.Items = slices.Clone(p.Items)
			c.FormatScores = slices.Clone(p.FormatScores)
			if err := tx.QualityProfiles().Put(ctx, &c); err != nil {
				return fmt.Errorf("add JAV quality profile %q: %w", c.Name, err)
			}
			copies[p.ID] = c.ID
		}
		defs, err := tx.QualityDefinitions().List(ctx, core.KindJAV)
		if err != nil {
			return err
		}
		if len(defs) == 0 {
			if defs, err = tx.QualityDefinitions().List(ctx, core.KindMovie); err != nil {
				return err
			}
			for i := range defs {
				defs[i].Kind = core.KindJAV
			}
			if len(defs) > 0 {
				if err := tx.QualityDefinitions().Replace(ctx, core.KindJAV, defs); err != nil {
					return fmt.Errorf("add JAV quality definitions: %w", err)
				}
			}
		}
		wanted, err := tx.Wanted().List(ctx)
		if err != nil {
			return err
		}
		for _, w := range wanted {
			c, ok := copies[w.QualityProfileID]
			if !ok {
				continue
			}
			it, err := tx.Items().Get(ctx, w.ItemID)
			if errors.Is(err, core.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if it.Kind != core.KindJAV {
				continue
			}
			w.QualityProfileID = c
			if err := tx.Wanted().Put(ctx, &w); err != nil {
				return fmt.Errorf("move %s to a JAV quality profile: %w", it.Code, err)
			}
		}
		lists, err := tx.ImportLists().List(ctx, core.ImportListQuery{})
		if err != nil {
			return err
		}
		for _, l := range lists {
			c, ok := copies[l.QualityProfileID]
			if !ok || l.Kind != core.KindJAV {
				continue
			}
			l.QualityProfileID = c
			if err := tx.ImportLists().Update(ctx, &l); err != nil {
				return fmt.Errorf("move import list %q to a JAV quality profile: %w", l.Name, err)
			}
		}
		return nil
	})
}
