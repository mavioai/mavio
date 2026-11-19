package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/access"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/routes"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/settle"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// applier is a site asked only when the local evidence points to it, such
// as 1pondo, whose dated codes another maker shares.
type applier interface {
	Applies(code string, evidence []string) bool
}

// errNoSource is a code no site of its system's chain answered.
var errNoSource = errors.New("no site has the code")

// querier runs a code's chain.
type querier struct {
	log   *slog.Logger
	sites map[string]source.Source
	sess  *source.Session
	cache *access.Cache
}

// chain returns the sites asked of the code, in order.
func (q *querier) chain(system core.JAVSystem, code string, evidence []string) []string {
	var out []string
	for _, name := range routes.Chains[system] {
		s, ok := q.sites[name]
		if !ok {
			continue
		}
		if a, ok := s.(applier); ok && !a.Applies(code, evidence) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// query asks the code's chain stage by stage, stopping once the required
// fields are complete, and settles the records.
func (q *querier) query(ctx context.Context, c jav.Code, system core.JAVSystem, evidence []string) (settle.Work, error) {
	if system == core.JAVSystemNone {
		system = c.System
	}
	stages := routes.Stages(q.chain(system, c.Display, evidence))
	required := routes.Required(system)
	given := map[string]bool{}
	var records []source.Record
	var errs []error
	for i, stage := range stages {
		for _, name := range stage {
			recs, err := q.ask(ctx, name, c)
			if err != nil {
				if ctx.Err() != nil {
					return settle.Work{}, ctx.Err()
				}
				if !source.ReasonOf(err).Missing() {
					errs = append(errs, fmt.Errorf("%s: %w", name, err))
				}
				continue
			}
			records = append(records, recs...)
			for _, r := range recs {
				mark(given, r)
			}
		}
		var next []string
		if i+1 < len(stages) {
			next = stages[i+1]
		}
		if routes.Settled(required, given, next) {
			break
		}
	}
	if len(records) == 0 {
		if len(errs) > 0 {
			return settle.Work{}, errors.Join(errs...)
		}
		return settle.Work{}, errNoSource
	}
	st := settle.Settler{Stages: map[string]source.Stage{}, System: system}
	for name, s := range q.sites {
		st.Stages[name] = s.Config().Stage
	}
	return st.Settle(records), nil
}

// mark records the fields a record gives.
func mark(given map[string]bool, r source.Record) {
	given[routes.FieldTitle] = given[routes.FieldTitle] || r.Title != ""
	given[routes.FieldPerformers] = given[routes.FieldPerformers] || slices.ContainsFunc(r.Performers, func(p source.Performer) bool { return !p.Male })
	given[routes.FieldStudio] = given[routes.FieldStudio] || r.Studio != ""
	given[routes.FieldReleaseDate] = given[routes.FieldReleaseDate] || r.ReleaseDate != ""
	given[routes.FieldTags] = given[routes.FieldTags] || len(r.Tags) > 0
}

// ask asks one site, answering from the cache when it answered in the last
// week, and remembering its answer or its having nothing.
func (q *querier) ask(ctx context.Context, name string, c jav.Code) ([]source.Record, error) {
	if recs, missing, ok := q.cache.Get(name, c.Key); ok {
		if missing {
			return nil, source.Fail(source.ReasonNotFound, "%s had no %s", name, c.Display)
		}
		return recs, nil
	}
	recs, err := q.sites[name].Query(ctx, q.sess, c.Display)
	switch {
	case err == nil && len(recs) > 0:
		for i := range recs {
			recs[i].Source = name
		}
		if err := q.cache.Put(name, c.Key, recs); err != nil {
			q.log.WarnContext(ctx, "cache a record", "site", name, "code", c.Display, "err", err)
		}
		return recs, nil
	case err == nil:
		err = source.Fail(source.ReasonNoMetadata, "%s gave nothing for %s", name, c.Display)
	}
	if source.ReasonOf(err).Missing() {
		if err := q.cache.Put(name, c.Key, nil); err != nil {
			q.log.WarnContext(ctx, "cache a miss", "site", name, "code", c.Display, "err", err)
		}
	} else {
		q.log.InfoContext(ctx, "site failed", "site", name, "code", c.Display, "err", err)
	}
	return nil, err
}

// codeOf returns the lookup's code: its code, else its name read as one.
func codeOf(code, name string) (jav.Code, bool) {
	for _, v := range []string{code, name} {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if c, ok := jav.Parse(v); ok {
			return c, true
		}
		if c, _, ok := jav.FromFilename(v); ok {
			return c, true
		}
	}
	return jav.Code{}, false
}
