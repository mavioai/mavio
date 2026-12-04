package releases

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mavioai/mavio/libs/core"

	"github.com/mavioai/mavio/libs/release"
)

// parse parses a release's name, as the criteria's title rules rewrite it,
// with its description: as a movie or an episode by kind; without one, by
// its categories, and else as an episode when it numbers episodes or a
// season by other than a movie's year, which Sonarr's rules read as a
// season and an episode.
func parse(r Release, c *criteria) Release {
	title, description := r.GetTitle(), Description(r.GetDescription())
	if c.rules != nil {
		if res := c.rules.Apply(c.target, title, description); len(res.Applied) > 0 {
			_, title = release.ExtractExplicitIDs(res.Title)
			description, r.TitleRules = res.Description, res.Applied
		}
	}
	kind := c.kind
	if kind == 0 {
		switch {
		case slices.ContainsFunc(r.GetCategories(), func(c int32) bool { return c/1000 == 5 }):
			kind = release.Series
		case slices.ContainsFunc(r.GetCategories(), func(c int32) bool { return c/1000 == 2 }):
			kind = release.Movie
		}
	}
	switch kind {
	case release.Movie:
		r.Movie = release.ParseMovieRelease(title, description)
		return r
	case release.Series:
		r.Episode = release.ParseSeriesRelease(title, description)
		return r
	}
	movie := release.ParseMovieRelease(title, description)
	if e := release.ParseSeriesRelease(title, description); e != nil && numbered(e) && (movie == nil || !fromYear(e, movie.Year)) {
		r.Episode = e
		return r
	}
	r.Movie = movie
	return r
}

// numbered reports whether an episode release names its episodes or
// season.
func numbered(e *release.ParsedEpisodeInfo) bool {
	return len(e.EpisodeNumbers) > 0 || len(e.AbsoluteEpisodeNumbers) > 0 || e.IsDaily() || e.FullSeason
}

// fromYear reports whether an episode release's season and episode are a
// year, as "Name.2010" reads as season 20, episode 10.
func fromYear(e *release.ParsedEpisodeInfo, year int) bool {
	return year > 0 && len(e.EpisodeNumbers) == 1 && e.SeasonNumber*100+e.EpisodeNumbers[0] == year
}

// Description returns an indexer's description of a release as names are
// parsed with it: its whitespace collapsed, and "" for markup or a text
// longer than a subtitle.
func Description(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || strings.ContainsAny(s, "<>") || utf8.RuneCountInString(s) > 500 {
		return ""
	}
	return s
}

// Parse parses a release as searches do: by kind, or guessed when zero,
// with the title rules applied for target when rules is not nil.
func Parse(r Release, kind release.Kind, rules TitleRules, target core.ID) Release {
	return parse(r, &criteria{kind: kind, rules: rules, target: target})
}
