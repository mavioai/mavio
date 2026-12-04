package main

// Matching is ported from
// https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/douban/__init__.py
// (match_doubaninfo, _process_imdbid_result, _process_search_results): a
// title is found by its IMDb ID first, then by searching its names with
// its year, accepting a subject only when its kind, its name parsed as a
// release name is, its season and its year are the title's.

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// searchResult is an answer of Frodo's search.
type searchResult struct {
	Items []searchItem `json:"items"`
	Total int          `json:"total"`
}

// searchItem is a found subject.
type searchItem struct {
	TypeName   string  `json:"type_name"`
	TargetType string  `json:"target_type"`
	Target     subject `json:"target"`
}

// The type names of search results, MoviePilot's MediaType values.
const (
	typeNameMovie = "电影"
	typeNameTV    = "电视剧"
)

// kind is the found subject's kind, movie or tv; empty for others, such
// as books.
func (i searchItem) kind() string {
	switch {
	case i.TypeName == typeNameMovie || i.TargetType == kindMovie && i.TypeName == "":
		return kindMovie
	case i.TypeName == typeNameTV || i.TargetType == kindTV && i.TypeName == "":
		return kindTV
	}
	return ""
}

// search asks Frodo's search, as MoviePilot's DoubanApi.search.
func (f *frodo) search(ctx context.Context, query string, start, count int) (searchResult, error) {
	var r searchResult
	q := url.Values{"q": {query}, "start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}
	return r, f.get(ctx, "/search/weixin", q, searchTTL, &r)
}

// wanted is a title sought on Douban.
type wanted struct {
	// kind is movie or tv.
	kind string
	// names are its names, in the order searched: Chinese, original,
	// English.
	names []string
	// year is the title's, or the season's; 0 for any.
	year int
	// season is the season sought, 1 for a series as a whole; 0 for a
	// movie.
	season int
	// imdb is its IMDb ID, for a movie or a series as a whole.
	imdb string
}

// parsedTitle is a subject's title as a release name is parsed: its name
// and its season.
type parsedTitle struct {
	name   string
	season int
}

// seasonMarks are the seasons written in titles: "第二季", "第2季",
// "Season 2" and "S2".
var seasonMarks = regexp.MustCompile(`(?i)第\s*([0-9零〇一二两三四五六七八九十百]+)\s*季|\bseason\s*(\d{1,3})\b|\bS(\d{1,2})\b`)

// yearMark is a year in brackets.
var yearMark = regexp.MustCompile(`[(（\[【]\s*(19|20)\d{2}\s*[)）\]】]`)

// parseTitle parses a title as a release name: its season, removed with
// what follows it, and the year in brackets, removed.
func parseTitle(title string) parsedTitle {
	t := yearMark.ReplaceAllString(title, " ")
	var p parsedTitle
	if m := seasonMarks.FindStringSubmatchIndex(t); m != nil {
		for g := 1; g <= 3; g++ {
			if m[2*g] >= 0 {
				p.season = parseNumber(t[m[2*g]:m[2*g+1]])
				break
			}
		}
		t = t[:m[0]]
	}
	p.name = normalize(t)
	return p
}

// chineseDigits are the values of Chinese numerals' digits.
var chineseDigits = map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// parseNumber reads a number in Arabic or Chinese numerals below 1000,
// 0 when it is neither.
func parseNumber(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	total, digit := 0, -1
	for _, r := range s {
		switch r {
		case '十', '百':
			unit := 10
			if r == '百' {
				unit = 100
			}
			if digit < 0 {
				digit = 1
			}
			total += digit * unit
			digit = -1
		default:
			d, ok := chineseDigits[r]
			if !ok {
				return 0
			}
			digit = d
		}
	}
	if digit > 0 {
		total += digit
	}
	return total
}

// chineseNumber writes a season number in Chinese numerals, as Douban's
// titles do, up to 99.
func chineseNumber(n int) string {
	const ones = "零一二三四五六七八九"
	r := []rune(ones)
	switch {
	case n <= 0 || n >= 100:
		return strconv.Itoa(n)
	case n < 10:
		return string(r[n])
	case n < 20:
		if n == 10 {
			return "十"
		}
		return "十" + string(r[n-10])
	case n%10 == 0:
		return string(r[n/10]) + "十"
	}
	return string(r[n/10]) + "十" + string(r[n%10])
}

// normalize folds a name for comparison: full-width forms to their ASCII
// equivalents, letters to lower case, without punctuation and spaces.
func normalize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '　':
			continue
		case r >= '！' && r <= '～':
			r -= 0xfee0
		}
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// accepts tells whether a found subject is the title sought: of its kind,
// named one of its names, of its season and of its year.
func (w wanted) accepts(kind string, s subject) bool {
	return w.sameKindSeasonYear(kind, s) && w.named(parseTitle(s.Title).name)
}

// sameKindSeasonYear tells whether a found subject is of the title's
// kind, season and year, whatever its name.
func (w wanted) sameKindSeasonYear(kind string, s subject) bool {
	if kind != w.kind {
		return false
	}
	season := parseTitle(s.Title).season
	if kind == kindTV && season == 0 {
		season = 1
	}
	if season != w.season {
		return false
	}
	return w.year == 0 || int(s.Year) == w.year
}

// named tells whether a parsed name is one of the title's.
func (w wanted) named(name string) bool {
	if name == "" {
		return false
	}
	for _, n := range w.names {
		if parseTitle(n).name == name {
			return true
		}
	}
	return false
}

// maxCloseCandidates is how many subjects of the title's kind, season and
// year but another name are fetched to compare their original titles and
// aliases, which searches do not give.
const maxCloseCandidates = 3

// match finds the subject of a title and fetches it; errNotFound when
// Douban has none.
func (f *frodo) match(ctx context.Context, w wanted) (subject, error) {
	if w.imdb != "" && w.season <= 1 {
		found, err := f.imdb(ctx, w.imdb)
		switch {
		case err == nil && found.subjectID() != "":
			s, err := f.detail(ctx, w.kind, found.subjectID())
			if err == nil {
				if s.IMDb == "" {
					s.IMDb = w.imdb
				}
				return s, nil
			}
			if !errors.Is(err, errNotFound) {
				return subject{}, err
			}
		case err != nil && !errors.Is(err, errNotFound):
			return subject{}, err
		}
	}

	var others []string
	searched := map[string]bool{}
	for _, name := range w.names {
		query := w.query(name)
		if query == "" || searched[query] {
			continue
		}
		searched[query] = true
		r, err := f.search(ctx, query, 0, 20)
		if err != nil {
			return subject{}, err
		}
		for _, item := range r.Items {
			kind := item.kind()
			switch {
			case w.accepts(kind, item.Target):
				return f.detail(ctx, kind, string(item.Target.ID))
			case w.sameKindSeasonYear(kind, item.Target) && len(others) < maxCloseCandidates:
				others = appendUnique(others, string(item.Target.ID))
			}
		}
	}
	// Names in other languages are those of the subjects' original titles
	// and aliases.
	for _, subjectID := range others {
		s, err := f.detail(ctx, w.kind, subjectID)
		if errors.Is(err, errNotFound) {
			continue
		}
		if err != nil {
			return subject{}, err
		}
		names := append([]string{s.OriginalTitle}, s.aliases()...)
		for _, n := range names {
			if w.named(parseTitle(n).name) {
				return s, nil
			}
		}
	}
	return subject{}, errNotFound
}

// query is the search for a name: the name, the season of a series past
// its first as "第N季", and the year.
func (w wanted) query(name string) string {
	name = strings.TrimSpace(name)
	// A season named only by its number is not searched by that name.
	if n := parseTitle(name).name; n == "" || w.kind == kindTV && n == strconv.Itoa(w.season) {
		return ""
	}
	if w.season > 1 {
		name += " 第" + chineseNumber(w.season) + "季"
	}
	if w.year > 0 {
		name += " " + strconv.Itoa(w.year)
	}
	return name
}
