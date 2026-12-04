package release

// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/metainfo.py (_find_metainfo_python)

import (
	"regexp"
	"strconv"
	"strings"
)

// ExplicitIDs are the provider IDs a name carries (docs/chinese.md §4.5):
// tags such as {tmdb-123}, [tmdbid=123], (tmdb-123), [doubanid=123] or
// {imdb-tt123}, and MoviePilot's {[tmdbid=123;type=tv;s=2;e=1-10]}, whose
// title rules use to name what a release is.
type ExplicitIDs struct {
	// IDs are by provider: tmdb, tvdb, imdb, douban, bangumi, anilist. An ID
	// of 0 is no ID.
	IDs map[string]string
	// Series is true for type=tv, Movie for type=movie or movies.
	Series, Movie bool
	// SeasonStart and SeasonEnd are s=N or s=N-M; -1 when not given.
	SeasonStart, SeasonEnd int
	// EpisodeStart and EpisodeEnd are e=N or e=N-M; 0 when not given.
	EpisodeStart, EpisodeEnd int
	// EpisodeGroup is g=<TMDB episode group>.
	EpisodeGroup string
}

// Empty reports whether no ID, type, season or episode was given.
func (e ExplicitIDs) Empty() bool {
	return len(e.IDs) == 0 && !e.Series && !e.Movie && e.SeasonStart < 0 && e.EpisodeStart == 0 && e.EpisodeGroup == ""
}

// Primary returns the provider and ID that names the title, in MoviePilot's
// order of preference: TMDB, Douban, Bangumi, AniList, then TVDB and IMDb.
func (e ExplicitIDs) Primary() (provider, id string) {
	for _, p := range idPreference {
		if v := e.IDs[p]; v != "" {
			return p, v
		}
	}
	return "", ""
}

var idPreference = []string{"tmdb", "douban", "bangumi", "anilist", "tvdb", "imdb"}

var (
	bracedIDsRegex   = regexp.MustCompile(`\{\[([^\]{}]+)\]\}`)
	bracedValueRegex = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)
	tagIDRegex       = regexp.MustCompile(`(?i)(?:\[(tmdb|tvdb|imdb|douban|bangumi|anilist)(?:id)?[=-]\s*(tt\d+|\d+)\s*\]|\{(tmdb|tvdb|imdb|douban|bangumi|anilist)(?:id)?[=-]\s*(tt\d+|\d+)\s*\}|\((tmdb|tvdb|imdb|douban|bangumi|anilist)(?:id)?[=-]\s*(tt\d+|\d+)\s*\))`)
	idValueRegex     = map[string]*regexp.Regexp{
		"imdb": regexp.MustCompile(`^tt\d+$`),
	}
	digitsRegex = regexp.MustCompile(`^\d+$`)
)

// ExtractExplicitIDs returns the IDs a name carries and the name without
// them. A tag outside {[…]} wins over the same provider inside it, as
// MoviePilot's [tmdbid=…] overrides an earlier rule's; an ID of 0 is
// dropped with its tag.
func ExtractExplicitIDs(name string) (ExplicitIDs, string) {
	e := ExplicitIDs{IDs: map[string]string{}, SeasonStart: -1, SeasonEnd: -1}
	name = bracedIDsRegex.ReplaceAllStringFunc(name, func(m string) string {
		body := bracedIDsRegex.FindStringSubmatch(m)[1]
		known := false
		for part := range strings.SplitSeq(body, ";") {
			key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
			switch key {
			case "tmdbid", "tvdbid", "imdbid", "doubanid", "bangumiid", "anilistid":
				known = true
				e.setID(strings.TrimSuffix(key, "id"), value)
			case "type":
				known = true
				switch value {
				case "movie", "movies":
					e.Movie = true
				case "tv":
					e.Series = true
				}
			case "g":
				if isHex(value) {
					known = true
					e.EpisodeGroup = value
				}
			case "s", "e":
				r := bracedValueRegex.FindStringSubmatch(value)
				if r == nil {
					continue
				}
				known = true
				start, _ := strconv.Atoi(r[1])
				end := start
				if r[2] != "" {
					end, _ = strconv.Atoi(r[2])
				}
				start, end = min(start, end), max(start, end)
				if key == "s" {
					e.SeasonStart, e.SeasonEnd = start, end
				} else {
					e.EpisodeStart, e.EpisodeEnd = start, end
				}
			}
		}
		if !known {
			return m
		}
		return ""
	})
	name = tagIDRegex.ReplaceAllStringFunc(name, func(m string) string {
		s := tagIDRegex.FindStringSubmatch(m)
		for i := 1; i < len(s); i += 2 {
			if s[i] != "" {
				e.setID(strings.ToLower(s[i]), s[i+1])
				break
			}
		}
		return ""
	})
	return e, strings.TrimSpace(name)
}

func (e *ExplicitIDs) setID(provider, value string) {
	value = strings.ToLower(value)
	re := idValueRegex[provider]
	if re == nil {
		re = digitsRegex
	}
	if !re.MatchString(value) || strings.TrimLeft(strings.TrimPrefix(value, "tt"), "0") == "" {
		return
	}
	e.IDs[provider] = value
}

func isHex(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F')
	}) < 0
}
