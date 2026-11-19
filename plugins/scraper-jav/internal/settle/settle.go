// Package settle settles the sites' records of a work field by field
// (docs/jav.md §8.2), as Peach's metadata_policy: the sites are ranked by
// tier, the official sites first, then JavDB, the other community sites
// and JavBus last; a value two sites agree on beats one site alone below
// the official tier; the losing values are returned as candidates.
package settle

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// The tiers, the most trusted first.
const (
	tierPriority = iota - 1
	tierOfficial
	tierPreferred
	tierCommunity
	tierFallback
)

// Preferred is the community site trusted over the others.
const Preferred = "javdb"

// Fallback sites are taken only when no other site gives a field: JavBus
// often answers with another work's values.
var Fallback = []string{"javbus"}

// priority lifts sites to the head of a field's order: FC2's archives and
// the amateur wikis credit the people in the work by their stage names.
var priority = map[string][]string{
	"performers": {"fc2cmadb", "fc2ppvdb", "sougouwiki", "av_neme"},
}

// order ranks the sites of one tier per field.
var order = map[string][]string{
	"title":        {"dmm", "r18dev", "1pondo", "fc2", "kmib", "javdb", "javbus"},
	"performers":   {"dmm", "r18dev", "1pondo", "fc2", "kmib", "javdb", "javbus"},
	"studio":       {"dmm", "r18dev", "1pondo", "fc2", "kmib", "javdb", "javbus"},
	"series":       {"dmm", "r18dev", "1pondo", "fc2", "kmib", "javdb", "javbus"},
	"release_date": {"dmm", "1pondo", "fc2", "kmib", "r18dev", "javdb", "javbus"},
	"tags":         {"dmm", "1pondo", "fc2", "kmib", "r18dev", "javdb", "javbus"},
}

// Candidate is a value not taken.
type Candidate struct {
	// Field is Mavio's MetadataField of the value.
	Field   core.MetadataField
	Value   string
	Sources []string
	Reason  string
}

// The reasons a value is not taken.
const (
	ReasonConflict = "sources conflict"
	ReasonUnmapped = "genre not mapped"
)

// Work is a work settled.
type Work struct {
	Title, TitleZH, TitleEN, Overview string
	Performers                        []source.Performer
	Studio, Label, Series, Director   string
	// StudioIDs and LabelIDs are the maker's and the label's IDs on every
	// site.
	StudioIDs, LabelIDs map[string]string
	ReleaseDate         string
	Runtime             float64
	Tags                []string
	// TagsFrom is the site the tags are from.
	TagsFrom string
	// Cover is the best cover, Portrait whether it is a portrait poster.
	Cover    string
	Portrait bool
	// Covers are the covers of every site, for the images.
	Covers  []string
	Samples []string
	// IDs are the work's IDs on every site.
	IDs        map[string]string
	Rating     float64
	Votes      int
	Candidates []Candidate
	// Sources are the sites that gave a record.
	Sources []string
}

// Settler ranks sites by their stages.
type Settler struct {
	// Stages are the sites' stages by name.
	Stages map[string]source.Stage
	System core.JAVSystem
}

func (s Settler) tier(site string) int {
	switch {
	case slices.Contains(Fallback, site):
		return tierFallback
	case site == Preferred:
		return tierPreferred
	}
	if st, ok := s.Stages[site]; ok && st != source.StageCommunity {
		return tierOfficial
	}
	return tierCommunity
}

// rank orders the sites of a field, the lowest first.
func (s Settler) rank(field, site string) [3]int {
	if field == "tags" && s.System == core.JAVSystemCensored && site == Preferred {
		return [3]int{tierPriority, 0, 0}
	}
	if i := slices.Index(priority[field], site); i >= 0 {
		return [3]int{tierPriority, i, 0}
	}
	o := order[field]
	i := slices.Index(o, site)
	if i < 0 {
		i = len(o)
	}
	return [3]int{s.tier(site), i, 0}
}

func (s Settler) sorted(field string, records []source.Record) []source.Record {
	out := slices.Clone(records)
	slices.SortStableFunc(out, func(a, b source.Record) int {
		ra, rb := s.rank(field, a.Source), s.rank(field, b.Source)
		for i := range ra {
			if c := cmp.Compare(ra[i], rb[i]); c != 0 {
				return c
			}
		}
		return strings.Compare(a.Source, b.Source)
	})
	return out
}

type group struct {
	value   string
	shown   string
	sources []string
	first   source.Record
}

// pick settles a field whose value get reads from a record, adding the
// losing values to the work's candidates.
func (s Settler) pick(w *Work, field string, mf core.MetadataField, records []source.Record, get func(source.Record) string) (source.Record, bool) {
	var groups []*group
	for _, r := range s.sorted(field, records) {
		v := get(r)
		if v == "" {
			continue
		}
		k := normalize(v)
		i := slices.IndexFunc(groups, func(g *group) bool { return g.value == k })
		if i < 0 {
			groups = append(groups, &group{value: k, shown: v, first: r})
			i = len(groups) - 1
		}
		groups[i].sources = append(groups[i].sources, r.Source)
	}
	if len(groups) == 0 {
		return source.Record{}, false
	}
	win := 0
	if t := s.tier(groups[0].first.Source); len(groups[0].sources) == 1 && t > tierOfficial && s.rank(field, groups[0].first.Source)[0] != tierPriority {
		if i := slices.IndexFunc(groups, func(g *group) bool { return len(g.sources) > 1 }); i > 0 {
			win = i
		}
	}
	for i, g := range groups {
		if i != win && mf != "" {
			w.Candidates = append(w.Candidates, Candidate{Field: mf, Value: g.shown, Sources: g.sources, Reason: ReasonConflict})
		}
	}
	return groups[win].first, true
}

func normalize(v string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.NewReplacer("・", "", "　", " ").Replace(v)), " "))
}

func names(ps []source.Performer) string {
	var ns []string
	for _, p := range ps {
		if !p.Male {
			ns = append(ns, p.Name)
		}
	}
	slices.Sort(ns)
	return strings.Join(ns, "、")
}

// Settle settles the records.
func (s Settler) Settle(records []source.Record) Work {
	w := Work{IDs: map[string]string{}}
	for _, r := range records {
		if !slices.Contains(w.Sources, r.Source) {
			w.Sources = append(w.Sources, r.Source)
		}
		addIDs(w.IDs, r.IDs)
		w.StudioIDs = addIDs(w.StudioIDs, r.StudioIDs)
		w.LabelIDs = addIDs(w.LabelIDs, r.LabelIDs)
	}
	str := func(field string, mf core.MetadataField, get func(source.Record) string) string {
		r, ok := s.pick(&w, field, mf, records, get)
		if !ok {
			return ""
		}
		return get(r)
	}
	w.Title = str("title", core.FieldName, func(r source.Record) string { return r.Title })
	w.TitleZH = str("title", "", func(r source.Record) string { return r.TitleZH })
	w.TitleEN = str("title", "", func(r source.Record) string { return r.TitleEN })
	w.Overview = str("title", "", func(r source.Record) string { return r.Overview })
	w.Studio = str("studio", core.FieldStudios, func(r source.Record) string { return r.Studio })
	w.Label = str("studio", "", func(r source.Record) string { return r.Label })
	w.Series = str("series", "", func(r source.Record) string { return r.Series })
	w.Director = str("studio", "", func(r source.Record) string { return r.Director })
	w.ReleaseDate = str("release_date", "", func(r source.Record) string { return r.ReleaseDate })
	if r, ok := s.pick(&w, "title", "", records, func(r source.Record) string {
		if r.Runtime <= 0 {
			return ""
		}
		return fmt.Sprint(r.Runtime)
	}); ok {
		w.Runtime = r.Runtime
	}
	if r, ok := s.pick(&w, "performers", core.FieldCast, records, func(r source.Record) string { return names(r.Performers) }); ok {
		w.Performers = merge(r, records)
	}
	for _, r := range s.sorted("tags", records) {
		if len(r.Tags) > 0 {
			w.Tags, w.TagsFrom = r.Tags, r.Source
			break
		}
	}
	for _, r := range s.sorted("title", records) {
		if len(r.Covers) > 0 && w.Cover == "" {
			w.Cover, w.Portrait = r.Covers[0], r.Portrait
		}
		w.Covers = append(w.Covers, r.Covers...)
		if len(w.Samples) == 0 {
			w.Samples = r.Samples
		}
		if r.Rating > 0 && w.Rating == 0 {
			w.Rating, w.Votes = r.Rating, r.Votes
		}
	}
	w.Covers = source.Dedupe(w.Covers)
	return w
}

// merge returns the cast of the record taken, each performer completed
// with what the other records know of the same name: readings, IDs and
// headshots.
func merge(taken source.Record, records []source.Record) []source.Performer {
	out := slices.Clone(taken.Performers)
	for i := range out {
		p := &out[i]
		ids := map[string]string{}
		for k, v := range p.IDs {
			ids[k] = v
		}
		for _, r := range records {
			for _, o := range r.Performers {
				if o.Name != p.Name {
					continue
				}
				p.Kana = cmp.Or(p.Kana, o.Kana)
				p.Romaji = cmp.Or(p.Romaji, o.Romaji)
				p.Chinese = cmp.Or(p.Chinese, o.Chinese)
				p.Thumb = cmp.Or(p.Thumb, o.Thumb)
				for k, v := range o.IDs {
					if _, ok := ids[k]; !ok {
						ids[k] = v
					}
				}
			}
		}
		if len(ids) > 0 {
			p.IDs = ids
		}
	}
	return out
}

// addIDs adds the IDs of from that to lacks, making to when it is nil and
// from has any.
func addIDs(to, from map[string]string) map[string]string {
	for k, v := range from {
		if v == "" {
			continue
		}
		if to == nil {
			to = map[string]string{}
		}
		if _, ok := to[k]; !ok {
			to[k] = v
		}
	}
	return to
}
