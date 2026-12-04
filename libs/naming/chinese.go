package naming

import (
	"fmt"
	"strings"
)

// Chinese numbering in library file and folder names (docs/chinese.md
// §3.5): 第二季 第05集 is rewritten to S02E05, 第05集 to EP05 and 第二季 to
// Season 2 before the episode and season expressions run, so files named in
// Chinese are found without renaming.

const hanNumber = `(?:[0-9０-９]+|[零〇一二两三四五六七八九十百]+)`

var (
	hanSeasonEpisode = mustCompile(`第\s*(?<s>`+hanNumber+`)\s*季\s*[ ._\-]*\s*第\s*(?<e>`+hanNumber+`)\s*[集话話期]`, false)
	hanEpisode       = mustCompile(`\s*第\s*(?<e>`+hanNumber+`)\s*[集话話期]`, false)
	hanSeason        = mustCompile(`第\s*(?<s>`+hanNumber+`)\s*季`, false)
)

// foldChineseNumbering rewrites the Chinese seasons and episodes of a path
// in the forms the expressions read; a path without them is returned as is.
func foldChineseNumbering(path string) string {
	if !strings.Contains(path, "第") {
		return path
	}
	path = hanSeasonEpisode.replaceFunc(path, func(m *match) string {
		s, ok1 := hanValue(m, "s")
		e, ok2 := hanValue(m, "e")
		if !ok1 || !ok2 {
			return m.text()
		}
		return fmt.Sprintf("S%02dE%02d", s, e)
	})
	path = hanEpisode.replaceFunc(path, func(m *match) string {
		e, ok := hanValue(m, "e")
		if !ok {
			return m.text()
		}
		return fmt.Sprintf(" EP%02d", e)
	})
	return hanSeason.replaceFunc(path, func(m *match) string {
		s, ok := hanValue(m, "s")
		if !ok {
			return m.text()
		}
		return fmt.Sprintf("Season %d", s)
	})
}

func hanValue(m *match, name string) (int, bool) {
	s, ok := m.group(name)
	if !ok {
		return 0, false
	}
	return parseHanNumber(s)
}

// parseHanNumber reads a number in digits, full-width digits or Chinese
// numerals below a thousand.
func parseHanNumber(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	digits := map[rune]int{'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	var n int
	allDigits := true
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n = n*10 + int(r-'0')
		case r >= '０' && r <= '９':
			n = n*10 + int(r-'０')
		default:
			allDigits = false
		}
	}
	if allDigits {
		return n, true
	}
	total, current := 0, -1
	for _, r := range s {
		if d, ok := digits[r]; ok {
			current = d
			continue
		}
		var unit int
		switch r {
		case '十':
			unit = 10
		case '百':
			unit = 100
		default:
			return 0, false
		}
		if current < 0 {
			current = 1
		}
		total += current * unit
		current = -1
	}
	if current > 0 {
		total += current
	}
	return total, true
}
