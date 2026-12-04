package release

import (
	_ "embed"
	"strings"
	"sync"
)

// Traditional characters are folded to Simplified ones for matching titles
// (docs/chinese.md §3.2), by OpenCC's character table, Apache-2.0:
// https://github.com/BYVoid/OpenCC/blob/ver.1.1.9/data/dictionary/TSCharacters.txt
//
//go:embed tables/opencc-tscharacters.txt
var tsCharacters string

var tsTable = sync.OnceValue(func() map[rune]rune {
	m := make(map[rune]rune, 4200)
	for line := range strings.SplitSeq(tsCharacters, "\n") {
		from, to, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		f, t := []rune(from), []rune(strings.Fields(to)[0])
		if len(f) == 1 && len(t) == 1 {
			m[f[0]] = t[0]
		}
	}
	return m
})

// FoldSimplified returns s with its Traditional Chinese characters written
// in Simplified ones, character by character: 慶餘年 is 庆余年.
func FoldSimplified(s string) string {
	if !hasHan(s) {
		return s
	}
	t := tsTable()
	return strings.Map(func(r rune) rune {
		if v, ok := t[r]; ok {
			return v
		}
		return r
	}, s)
}
