package acquire

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/release"
)

// TitleRules are the enabled title rules (识别词) compiled, which rewrite
// release and file names before they are parsed (docs/chinese.md §4): the
// global rules, then a movie's or series' own.
type TitleRules struct {
	Global []release.TitleRule
	Items  map[core.ID][]release.TitleRule
}

// CompileTitleRules compiles the enabled rules in order, global rules
// first. A rule whose line does not parse is left out and reported.
func CompileTitleRules(rules []core.TitleRule) (*TitleRules, []error) {
	t := &TitleRules{Items: map[core.ID][]release.TitleRule{}}
	var errs []error
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		parsed, err := release.ParseTitleRule(r.Line)
		if err != nil {
			errs = append(errs, fmt.Errorf("title rule %s: %w", r.ID, err))
			continue
		}
		if parsed.Kind == release.RuleComment {
			continue
		}
		if r.ItemID.IsZero() {
			t.Global = append(t.Global, parsed)
		} else {
			t.Items[r.ItemID] = append(t.Items[r.ItemID], parsed)
		}
	}
	return t, errs
}

// TitleRuleKind returns the kind of a rule's line, or an error wrapping
// core.ErrInvalid when it does not parse.
func TitleRuleKind(line string) (core.TitleRuleKind, error) {
	r, err := release.ParseTitleRule(line)
	if err != nil {
		return "", fmt.Errorf("%w: %w", core.ErrInvalid, err)
	}
	switch r.Kind {
	case release.RuleBlock:
		return core.TitleRuleBlock, nil
	case release.RuleReplace:
		return core.TitleRuleReplace, nil
	case release.RuleOffset:
		return core.TitleRuleOffset, nil
	case release.RuleReplaceOffset:
		return core.TitleRuleReplaceOffset, nil
	}
	return "", fmt.Errorf("%w: a title rule is not a comment", core.ErrInvalid)
}

// Apply applies the global rules, then the item's when item is not zero.
func (t *TitleRules) Apply(item core.ID, title, description string) release.RuleResult {
	if t == nil {
		return release.RuleResult{Title: title, Description: description}
	}
	rules := t.Global
	if !item.IsZero() && len(t.Items[item]) > 0 {
		rules = append(append([]release.TitleRule(nil), t.Global...), t.Items[item]...)
	}
	return release.ApplyTitleRules(rules, title, description)
}

// Rewrite is a release name rewritten by title rules for parsing.
type Rewrite struct {
	// Item is the movie or series whose rules applied; zero for the global
	// rules alone.
	Item core.ID
	release.RuleResult
	// IDs are the explicit IDs the rewritten name carries; Title no longer
	// holds them.
	IDs release.ExplicitIDs
}

// rewrites returns the rewrites of a release to try in order: for a search,
// the global and the target's rules; otherwise, each item's rules that
// change the name, kept only when the release then matches that item, and
// last the global rules alone.
func (t *TitleRules) rewrites(r *Release, s *Search) []Rewrite {
	if t == nil {
		return []Rewrite{rewriteOf(core.ID{}, release.RuleResult{Title: r.Title, Description: r.Description})}
	}
	if s != nil {
		return []Rewrite{rewriteOf(s.TargetID, t.Apply(s.TargetID, r.Title, r.Description))}
	}
	global := t.Apply(core.ID{}, r.Title, r.Description)
	var out []Rewrite
	for _, id := range slices.SortedFunc(maps.Keys(t.Items), func(a, b core.ID) int { return strings.Compare(a.String(), b.String()) }) {
		res := release.ApplyTitleRules(t.Items[id], global.Title, global.Description)
		if len(res.Applied) > 0 {
			res.Applied = append(append([]string(nil), global.Applied...), res.Applied...)
			out = append(out, rewriteOf(id, res))
		}
	}
	return append(out, rewriteOf(core.ID{}, global))
}

func rewriteOf(item core.ID, res release.RuleResult) Rewrite {
	ids, title := release.ExtractExplicitIDs(res.Title)
	res.Title = title
	return Rewrite{Item: item, RuleResult: res, IDs: ids}
}

// setIDs sets the explicit IDs of a rewrite on r where the indexer gave
// none, so that the release is found by them.
func (w Rewrite) setIDs(r *Release) {
	if v := w.IDs.IDs["tmdb"]; v != "" && r.TmdbID == 0 {
		r.TmdbID, _ = strconv.Atoi(v)
	}
	if v := w.IDs.IDs["tvdb"]; v != "" && r.TvdbID == 0 {
		r.TvdbID, _ = strconv.Atoi(v)
	}
	if v := w.IDs.IDs["imdb"]; v != "" && r.ImdbID == "" {
		r.ImdbID = v
	}
	if v := w.IDs.IDs["douban"]; v != "" && r.DoubanID == "" {
		r.DoubanID = v
	}
}

// RewriteRelease rewrites a release in place for decisions to parse: the
// name the title rules give, and the explicit IDs of the rewrite where the
// indexer gave none. It returns r. matches tells whether a rewrite by an
// item's rules makes a copy of the release that item's, for RSS syncs.
func (t *TitleRules) RewriteRelease(r *Release, s *Search, matches func(*Release, Rewrite) bool) *Release {
	rws := t.rewrites(r, s)
	chosen := rws[len(rws)-1]
	for _, rw := range rws[:len(rws)-1] {
		c := *r
		rw.apply(&c)
		if matches(&c, rw) {
			chosen = rw
			break
		}
	}
	chosen.apply(r)
	return r
}

// apply sets the rewrite on r.
func (w Rewrite) apply(r *Release) {
	w.setIDs(r)
	r.ParseTitle, r.ParseDescription, r.TitleRules = w.Title, w.Description, w.Applied
}
