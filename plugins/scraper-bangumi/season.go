package main

import (
	"regexp"
	"strconv"
	"strings"
)

// seasonMarker matches the season a title names: "第二季", "第2期",
// "2期", "Season 2" or "2nd Season".
var seasonMarker = regexp.MustCompile(`(?i)第\s*([0-9０-９]+|[一二三四五六七八九十]+)\s*[季期部]|([0-9]+)\s*期|season\s*([0-9]+)|([0-9]+)(?:st|nd|rd|th)\s*season`)

// seasonOf is the season a subject is of its anime: the one its Chinese
// title, original title or first alias naming one names, else 1.
func seasonOf(s *subject) int {
	for _, t := range append([]string{s.NameCN, s.Name}, s.aliases()...) {
		if n, ok := titleSeason(t); ok {
			return n
		}
	}
	return 1
}

// titleSeason is the season a title names, if any.
func titleSeason(t string) (int, bool) {
	m := seasonMarker.FindStringSubmatch(t)
	if m == nil {
		return 0, false
	}
	for _, g := range m[1:] {
		if g == "" {
			continue
		}
		if n := parseNumber(g); n > 0 {
			return n, true
		}
	}
	return 0, false
}

// chineseDigits are the values of Chinese numerals' digits.
var chineseDigits = map[rune]int{'一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// parseNumber parses a number in ASCII or full-width digits, or in
// Chinese numerals below a hundred; 0 when it is none.
func parseNumber(s string) int {
	var b strings.Builder
	for _, r := range s {
		if r >= '０' && r <= '９' {
			r -= '０' - '0'
		}
		b.WriteRune(r)
	}
	if n, err := strconv.Atoi(b.String()); err == nil {
		return n
	}
	tens, units, seen := 0, 0, false
	for _, r := range s {
		switch d, ok := chineseDigits[r]; {
		case ok:
			units, seen = d, true
		case r == '十':
			tens, units, seen = max(units, 1), 0, true
		default:
			return 0
		}
	}
	if !seen {
		return 0
	}
	return tens*10 + units
}

// chineseNumber writes a number below a hundred in Chinese numerals.
func chineseNumber(n int) string {
	digits := []string{"", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	switch {
	case n <= 0 || n >= 100:
		return strconv.Itoa(n)
	case n < 10:
		return digits[n]
	}
	s := "十"
	if n >= 20 {
		s = digits[n/10] + s
	}
	return s + digits[n%10]
}

// seasonQueries are the searches for a season of a series: by the
// names Bangumi gives later seasons, "<series> 第二季" and
// "<series> 第2季", then by the series' name; the first season by the
// series' name alone.
func seasonQueries(series string, n int) []string {
	if n <= 1 {
		return []string{series}
	}
	return []string{series + " 第" + chineseNumber(n) + "季", series + " 第" + strconv.Itoa(n) + "季", series}
}

// matchSeason returns the first of the first ten search results that is
// an anime series of the year (when both are known) and of season n of
// the series: first one whose title without its season is the series'
// name, then one whose title contains it, under match's rules for years.
func matchSeason(found []subject, series string, n, year int) *subject {
	query := normalizeTitle(series)
	if query == "" {
		return nil
	}
	found = found[:min(len(found), searchLimit)]
	for _, exact := range []bool{true, false} {
		for i := range found {
			s := &found[i]
			if !exact && year > 0 && s.year() == 0 {
				continue
			}
			if !acceptable(s, year) || seasonOf(s) != n {
				continue
			}
			for _, t := range append([]string{s.NameCN, s.Name}, s.aliases()...) {
				t = normalizeTitle(seasonMarker.ReplaceAllString(t, ""))
				if t != "" && (t == query || !exact && strings.Contains(t, query)) {
					return s
				}
			}
		}
	}
	return nil
}
