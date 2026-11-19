// Package routes decides which sites a code is asked of, in which order,
// and when to stop (docs/jav.md §8.2), as Peach's metadata_routes: sites
// of a system's own come first and indexes last; the official sites are
// asked one by one, stopping once the required fields are complete; the
// community indexes are asked together, so two can agree.
package routes

import (
	"slices"

	"github.com/mavioai/mavio/libs/core"
)

// Chains are the sites each system is asked of, in order.
var Chains = map[core.JAVSystem][]string{
	core.JAVSystemCensored: {"r18dev", "dmm", "avbase", "javbus", "javdb"},
	// The wikis come before the indexes: official sites give amateurs' cast
	// by their aliases in the work, the wikis by their stage names.
	core.JAVSystemAmateur:    {"sougouwiki", "av_neme", "avbase", "javbus", "javdb", "r18dev"},
	core.JAVSystemUncensored: {"1pondo", "avbase", "javbus", "javdb"},
	core.JAVSystemFC2:        {"javdb", "fc2", "fc2cmadb", "fc2ppvdb", "javten", "javarchive"},
	core.JAVSystemMIB:        {"kmib"},
	core.JAVSystemUnsure:     {"avbase", "javbus", "javdb"},
}

// Community are the indexes, asked as one stage: they do not stop one by
// one, so their values can be compared.
var Community = []string{"avbase", "javbus", "javdb"}

// Wikis identify the performers of amateur works; they are asked while the
// cast is missing, even when the official sites gave the other fields.
var Wikis = []string{"sougouwiki", "av_neme"}

// CastSites are FC2's archives with a cast, asked while it is missing.
var CastSites = []string{"fc2cmadb", "fc2ppvdb"}

// Field names, as the settlement names them.
const (
	FieldTitle       = "title"
	FieldPerformers  = "performers"
	FieldStudio      = "studio"
	FieldReleaseDate = "release_date"
	FieldTags        = "tags"
)

// Required are the fields a stage must complete for the chain to stop;
// FC2's works have no maker.
func Required(system core.JAVSystem) []string {
	if system == core.JAVSystemFC2 {
		return []string{FieldTitle, FieldPerformers, FieldReleaseDate}
	}
	return []string{FieldTitle, FieldPerformers, FieldStudio, FieldReleaseDate}
}

// Stages splits a chain into the stages asked in turn: the community
// indexes together, every other site alone.
func Stages(chain []string) [][]string {
	var out [][]string
	community := -1
	for _, s := range chain {
		if slices.Contains(Community, s) {
			if community < 0 {
				community = len(out)
				out = append(out, nil)
			}
			out[community] = append(out[community], s)
			continue
		}
		out = append(out, []string{s})
	}
	return out
}

// Settled reports whether the chain may stop before the stage next: every
// required field is given, the cast found when next identifies casts.
func Settled(required []string, given map[string]bool, next []string) bool {
	if !given[FieldPerformers] && len(next) == 1 && (slices.Contains(Wikis, next[0]) || slices.Contains(CastSites, next[0])) {
		return false
	}
	for _, f := range required {
		if !given[f] {
			return false
		}
	}
	return true
}
