package subtitles

import (
	"cmp"
	"context"
	"strings"

	"github.com/mavioai/mavio/libs/core"
)

const (
	// seriesHistory is how many translations of a series' episodes its
	// glossary and the previous episode's summary are looked for in.
	seriesHistory = 200
	// overviewRunes bounds each overview the first batch is told of.
	overviewRunes = 600
)

// seriesKnowledge is what the translations of a series' other episodes
// into a language left: the names of their glossaries, the newest
// first, and the summary of the episode before the target's.
type seriesKnowledge struct {
	terms    []glossaryTerm
	previous string
}

// seriesKnowledge returns what the translations of the target's series'
// other episodes into a language left; none for a movie.
func (r *Runtime) seriesKnowledge(ctx context.Context, t *target, target string) seriesKnowledge {
	var k seriesKnowledge
	if t.series == nil || r.Store == nil {
		return k
	}
	page, err := r.Store.SubtitleHistory().List(ctx, core.SubtitleHistoryQuery{
		ItemIDs: []core.ID{t.series.ID}, Actions: []core.SubtitleAction{core.SubtitleTranslated}, Limit: seriesHistory,
	})
	if err != nil {
		r.logger().WarnContext(ctx, "subtitle history of the series", "series", t.series.ID, "err", err)
		return k
	}
	known := map[string]bool{}
	here := episodeOrder(t.item)
	var best [2]int
	found := false
	items := map[core.ID]core.Item{}
	for _, e := range page.Items {
		if e.Translation == nil || !sameLanguage(e.Language.Language, target) {
			continue
		}
		for _, term := range e.Translation.Glossary {
			if !known[term.Source] {
				known[term.Source] = true
				k.terms = append(k.terms, term)
			}
		}
		if e.ItemID == t.item.ID || e.Translation.Summary == "" {
			continue
		}
		it, ok := items[e.ItemID]
		if !ok {
			if it, err = r.Store.Items().Get(ctx, e.ItemID); err != nil {
				continue
			}
			items[e.ItemID] = it
		}
		// The newest summary of the latest episode before the target's.
		if o := episodeOrder(it); compareOrder(o, here) < 0 && (!found || compareOrder(o, best) > 0) {
			best, found, k.previous = o, true, e.Translation.Summary
		}
	}
	return k
}

// episodeOrder is an episode's season and number.
func episodeOrder(it core.Item) [2]int {
	var o [2]int
	if it.ParentIndexNumber != nil {
		o[0] = *it.ParentIndexNumber
	}
	if it.IndexNumber != nil {
		o[1] = *it.IndexNumber
	}
	return o
}

// compareOrder compares episodes' orders.
func compareOrder(a, b [2]int) int {
	return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
}

// background is what AI models translating the first batch are told the
// story is about: the overviews of the series and of the movie or
// episode, and what happened in the episode before.
func background(t *target, previous string) string {
	var parts []string
	if t.series != nil && t.series.Overview != "" {
		parts = append(parts, "The series: "+truncateRunes(strings.TrimSpace(t.series.Overview), overviewRunes))
	}
	if o := strings.TrimSpace(cmp.Or(t.item.Overview, t.owner.Overview)); o != "" && (t.series == nil || o != strings.TrimSpace(t.series.Overview)) {
		what := "This"
		if t.episode() {
			what = "This episode"
		}
		parts = append(parts, what+": "+truncateRunes(o, overviewRunes))
	}
	if previous != "" {
		parts = append(parts, "What happened by the end of the episode before: "+previous)
	}
	return strings.Join(parts, "\n")
}
