package store

import (
	"slices"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

// Limits of the pinyin keys of a name.
const (
	// maxReadings is the number of readings kept per polyphonic character.
	maxReadings = 2
	// maxPinyinVariants is the number of readings of a whole name kept.
	maxPinyinVariants = 8
	// pinyinSep separates and encloses the variants of a pinyin key. Search
	// terms matched against the keys are letters and digits only, so a match
	// never crosses from one variant into the next.
	pinyinSep = "|"
)

// reading is one way to type a token: its compact pinyin (or word) and its
// initials.
type reading struct{ full, initial string }

// pinyinKeys returns the pinyin key and the initials key of names, which
// search matches against terms typed in Latin letters: the compact full
// pinyin of each name ("银翼杀手" → "yinyishashou") and its initials
// ("yyss"). Each key lists the variants of every name between pinyinSep
// ("|yinyishashou|"): polyphonic characters keep their first maxReadings
// readings, and each name contributes at most maxPinyinVariants variants,
// those with the fewest secondary readings first. Latin letters and digits in
// a name are kept as words, contributing their first letter (a run of digits
// in full) to the initials, so "银翼杀手2049" is "yinyishashou2049" and
// "yyss2049"; other characters are dropped. Names without Chinese characters
// have no pinyin keys, as their existing search keys already match them.
func pinyinKeys(names ...string) (full, initials string) {
	var fulls, inits []string
	for _, name := range names {
		f, i := pinyinVariants(name)
		fulls = append(fulls, f...)
		inits = append(inits, i...)
	}
	return joinVariants(fulls), joinVariants(inits)
}

// pinyinVariants returns the compact pinyin and initials variants of name,
// or none when it has no Chinese characters.
func pinyinVariants(name string) (fulls, inits []string) {
	tokens, han := pinyinTokens(name)
	if !han {
		return nil, nil
	}
	var poly []int
	for i, t := range tokens {
		if len(t) > 1 {
			poly = append(poly, i)
		}
	}
	// Variants with fewer secondary readings come first: none, then each
	// polyphonic character's alone, then each pair, and so on.
	choice := make([]int, len(tokens))
	var full, init strings.Builder
	emit := func() {
		full.Reset()
		init.Reset()
		for i, t := range tokens {
			full.WriteString(t[choice[i]].full)
			init.WriteString(t[choice[i]].initial)
		}
		fulls = append(fulls, full.String())
		inits = append(inits, init.String())
	}
	count := 0
	var pick func(from, left int) bool
	pick = func(from, left int) bool {
		if left == 0 {
			emit()
			count++
			return count < maxPinyinVariants
		}
		for j := from; j <= len(poly)-left; j++ {
			choice[poly[j]] = 1
			more := pick(j+1, left-1)
			choice[poly[j]] = 0
			if !more {
				return false
			}
		}
		return true
	}
	for k := 0; k <= len(poly); k++ {
		if !pick(0, k) {
			break
		}
	}
	return dedupe(fulls), dedupe(inits)
}

// pinyinTokens splits name into tokens with their readings: a Chinese
// character with up to maxReadings readings, or a run of Latin letters or of
// digits with one. han reports whether name has a Chinese character with a
// reading.
func pinyinTokens(name string) (tokens [][]reading, han bool) {
	args := pinyin.NewArgs()
	args.Heteronym = true
	s := lowerFold(name)
	var word strings.Builder
	digits := false
	flush := func() {
		if word.Len() == 0 {
			return
		}
		w := word.String()
		initial := w[:1]
		if digits {
			initial = w
		}
		tokens = append(tokens, []reading{{w, initial}})
		word.Reset()
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			d := r <= '9'
			if word.Len() > 0 && d != digits {
				flush()
			}
			digits = d
			word.WriteRune(r)
		case unicode.Is(unicode.Han, r):
			flush()
			var rs []reading
			readings := pinyin.Pinyin(string(r), args)
			if len(readings) == 0 {
				continue
			}
			for _, py := range readings[0] {
				if py == "" || len(rs) == maxReadings || slices.ContainsFunc(rs, func(x reading) bool { return x.full == py }) {
					continue
				}
				rs = append(rs, reading{py, py[:1]})
			}
			if len(rs) > 0 {
				tokens = append(tokens, rs)
				han = true
			}
		default:
			flush()
		}
	}
	flush()
	return tokens, han
}

// dedupe removes repeated variants, keeping the first of each.
func dedupe(list []string) []string {
	out := list[:0]
	for _, v := range list {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// joinVariants encloses each distinct variant in pinyinSep.
func joinVariants(list []string) string {
	list = dedupe(list)
	if len(list) == 0 {
		return ""
	}
	return pinyinSep + strings.Join(list, pinyinSep) + pinyinSep
}
