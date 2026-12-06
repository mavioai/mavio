package ime

import (
	"cmp"
	"slices"
	"strings"
)

// Limits of Convert.
const (
	// DefaultLimit is the number of candidates when the caller does not
	// say.
	DefaultLimit = 30
	// MaxLimit is the most candidates returned.
	MaxLimit = 100
	// maxPhraseSyllables is the most syllables of a phrase matched; longer
	// phrases are ignored.
	maxPhraseSyllables = 32
)

// Phrase is a word of the caller's, such as a title, with its reading.
type Phrase struct {
	// Text is the phrase as written.
	Text string
	// Syllables are its reading, a syllable per character, without tones;
	// ü may be written ü, u: or v.
	Syllables []string
}

// Candidate is a conversion of the input, or of the input's start.
type Candidate struct {
	// Text is the Chinese text.
	Text string
	// Consumed is the number of bytes of the input Text stands for, from
	// its start; an apostrophe that follows them is counted with them.
	Consumed int
}

// Convert returns up to limit candidates for input (DefaultLimit when limit
// is not positive, at most MaxLimit), best first, without repeated texts:
//
//  1. words and phrases that cover the whole input: phrases first, then
//     words that match only whole syllables, then by frequency;
//  2. words of two or more syllables and phrases that cover a prefix of
//     the input, each of their syllables ending where one of the input's
//     best reading (Segment) ends: those that match only whole syllables first, then the
//     longest, then phrases, then by frequency;
//  3. characters for the first syllable of the input's best reading:
//     those that match it whole first, then by frequency.
//
// Each syllable typed matches a syllable of a word that it equals or, when
// it is an initial (a letter, or zh, ch or sh) or ends the input or comes
// before an apostrophe, that it starts. Input other than letters a–z and
// apostrophes has no candidates.
func Convert(input string, limit int, phrases []Phrase) []Candidate {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	d := load()
	in, ok := parseInput(d, input)
	if !ok {
		return nil
	}
	stop, firstEnd := in.stops()
	var cands []candidate
	add := func(c candidate) { cands = append(cands, c) }
	m := matcher{in: in, stop: stop}
	syls := make([]string, 0, d.maxSyllables)
	for _, key := range in.keys(d.maxSyllables) {
		for i := range key.bucket {
			e := &key.bucket[i]
			syls = syls[:0]
			for _, id := range d.syllablesOf(e) {
				syls = append(syls, d.names[id])
			}
			for _, r := range m.match(syls) {
				c := candidate{text: d.text(e), end: r.end, exact: r.inexact == 0, freq: e.freq}
				switch {
				case r.end == len(in.s):
					c.group = groupWhole
				case e.n >= 2 && r.aligned:
					c.group = groupPrefix
				case r.end == firstEnd:
					c.group = groupFirst
				default:
					continue
				}
				add(c)
			}
		}
	}
	for i, p := range phrases {
		syls = syls[:0]
		for _, s := range p.Syllables {
			s = spelling(s)
			if !isLetters(s) {
				syls = syls[:0]
				break
			}
			syls = append(syls, s)
		}
		if p.Text == "" || len(syls) == 0 || len(syls) > maxPhraseSyllables {
			continue
		}
		for _, r := range m.match(syls) {
			c := candidate{text: p.Text, end: r.end, exact: r.inexact == 0, phrase: true, order: i, group: groupPrefix}
			switch {
			case r.end == len(in.s):
				c.group = groupWhole
			case !r.aligned:
				continue
			}
			add(c)
		}
	}
	slices.SortFunc(cands, compareCandidates)
	out := make([]Candidate, 0, min(limit, len(cands)))
	seen := make(map[string]bool, limit)
	for _, c := range cands {
		if len(out) == limit {
			break
		}
		if seen[c.text] {
			continue
		}
		seen[c.text] = true
		out = append(out, Candidate{Text: c.text, Consumed: in.consumed(c.end)})
	}
	return out
}

// spelling returns a syllable as the dictionary spells it: in lower case,
// ü as v, except in lüe and nüe, spelled lue and nue.
func spelling(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(s), "ü", "v"), "u:", "v")
	if s == "lve" || s == "nve" {
		s = s[:1] + "ue"
	}
	return s
}

// Segment returns the best reading of input as syllables typed: the fewest,
// then the fewest that are not whole syllables, longer ones first. It
// returns nil when input is not letters and apostrophes or has no reading.
func Segment(input string) []string {
	d := load()
	in, ok := parseInput(d, input)
	if !ok {
		return nil
	}
	cost := in.costs()
	if !cost[0].ok {
		return nil
	}
	var out []string
	for i := 0; i < len(in.s); i = cost[i].next {
		out = append(out, in.s[i:cost[i].next])
	}
	return out
}

// Candidate groups, in the order they are listed.
const (
	groupWhole = iota
	groupPrefix
	groupFirst
)

// candidate is a match being ranked.
type candidate struct {
	text   string
	group  int
	end    int
	exact  bool
	phrase bool
	order  int
	freq   float32
}

// compareCandidates orders candidates as Convert lists them.
func compareCandidates(a, b candidate) int {
	if c := cmp.Compare(a.group, b.group); c != 0 {
		return c
	}
	first := func(x, y bool) int {
		switch {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	}
	var c int
	switch a.group {
	case groupWhole:
		c = cmp.Or(first(a.phrase, b.phrase), first(a.exact, b.exact))
	case groupPrefix:
		c = cmp.Or(first(a.exact, b.exact), cmp.Compare(b.end, a.end), first(a.phrase, b.phrase))
	default:
		c = first(a.exact, b.exact)
	}
	return cmp.Or(c, cmp.Compare(a.order, b.order), cmp.Compare(b.freq, a.freq), cmp.Compare(b.end, a.end), strings.Compare(a.text, b.text))
}

// input is parsed input: its letters, and where apostrophes separate them.
type input struct {
	d *dict
	// s is the letters of the input.
	s string
	// pos[i] is the offset in the input of s[i]; pos[len(s)] is the
	// input's length.
	pos []int
	// sep[i] reports an apostrophe before s[i], which a syllable cannot
	// span; sep[len(s)] is true.
	sep []bool
	// longest[i] is the end of the longest whole syllable at s[i:], or 0.
	longest []int
}

// parseInput parses raw; ok is false when it has characters other than
// a–z and apostrophes, or no letter.
func parseInput(d *dict, raw string) (input, bool) {
	in := input{d: d}
	var b strings.Builder
	apostrophe := false
	for i := range len(raw) {
		switch c := raw[i]; {
		case c >= 'a' && c <= 'z':
			b.WriteByte(c)
			in.pos = append(in.pos, i)
			in.sep = append(in.sep, apostrophe)
			apostrophe = false
		case c == '\'':
			apostrophe = true
		default:
			return input{}, false
		}
	}
	if b.Len() == 0 {
		return input{}, false
	}
	in.s = b.String()
	in.pos = append(in.pos, len(raw))
	in.sep = append(in.sep, true)
	in.longest = make([]int, len(in.s))
	for i := range in.s {
		for j := i + 1; j <= len(in.s) && j-i <= d.maxLen && (j == i+1 || !in.sep[j-1]); j++ {
			if d.syllables[in.s[i:j]] {
				in.longest[i] = j
			}
		}
	}
	return in, true
}

// consumed returns the number of bytes of the input before s[end], the
// apostrophes before it included.
func (in *input) consumed(end int) int {
	return in.pos[end]
}

// initial reports whether s[i:j] may be typed as an initial: a letter
// that starts a syllable, or zh, ch or sh, that the input does not go on
// into a whole syllable ("f" in "fang" is not an initial).
func (in *input) initial(i, j int) bool {
	p := in.s[i:j]
	return (len(p) == 1 && in.d.prefixes[p] || p == "zh" || p == "ch" || p == "sh") && in.longest[i] <= j
}

// pieces calls yield with the end of each syllable that may be typed at
// s[i:], and whether it is a whole syllable: a whole syllable, an initial,
// or, before the end of the input or an apostrophe, the start of a
// syllable.
func (in *input) pieces(i int, yield func(end int, whole bool)) {
	for j := i + 1; j <= len(in.s) && j-i <= in.d.maxLen; j++ {
		if j > i+1 && in.sep[j-1] {
			break
		}
		p := in.s[i:j]
		if !in.d.prefixes[p] {
			break
		}
		whole := in.d.syllables[p]
		if whole || in.initial(i, j) || in.sep[j] {
			yield(j, whole)
		}
	}
}

// cost is the cost of the best reading of a suffix of the input.
type cost struct {
	ok           bool
	pieces, part int
	next         int
}

// costs returns the cost of the best reading of each suffix s[i:]: the
// fewest syllables, then the fewest that are not whole, the first syllable
// longest.
func (in *input) costs() []cost {
	n := len(in.s)
	out := make([]cost, n+1)
	out[n] = cost{ok: true}
	for i := n - 1; i >= 0; i-- {
		in.pieces(i, func(j int, whole bool) {
			rest := out[j]
			if !rest.ok {
				return
			}
			c := cost{ok: true, pieces: rest.pieces + 1, part: rest.part, next: j}
			if !whole {
				c.part++
			}
			if cur := out[i]; !cur.ok || c.pieces < cur.pieces || c.pieces == cur.pieces && c.part <= cur.part {
				out[i] = c
			}
		})
	}
	return out
}

// stops returns where the syllables of the input's best reading end, which
// words that cover a prefix of the input must end at, and the end of its
// first syllable. When the input has no reading, the first syllable is the
// longest that may be typed at its start, and words may end anywhere after
// it.
func (in *input) stops() (stop []bool, first int) {
	stop = make([]bool, len(in.s)+1)
	if c := in.costs(); c[0].ok {
		for i := 0; i < len(in.s); i = c[i].next {
			stop[c[i].next] = true
		}
		return stop, c[0].next
	}
	in.pieces(0, func(j int, _ bool) { first = max(first, j) })
	for i := first; i <= len(in.s); i++ {
		stop[i] = true
	}
	return stop, first
}

// keyed is a dictionary bucket to match against the input.
type keyed struct {
	bucket []entry
}

// keys returns the buckets of the dictionary whose words may match the
// input: those keyed by the first letters of up to n syllables that may be
// typed from the input's start.
func (in *input) keys(n int) []keyed {
	seen := map[uint32]bool{}
	var out []keyed
	letters := make([]byte, 0, n)
	var walk func(i int)
	walk = func(i int) {
		if len(letters) == n || i == len(in.s) {
			return
		}
		in.pieces(i, func(j int, _ bool) {
			letters = append(letters, in.s[i])
			if k := keyOf(letters); !seen[k] {
				seen[k] = true
				if b := in.d.bucket(k); len(b) > 0 {
					out = append(out, keyed{b})
				}
			}
			walk(j)
			letters = letters[:len(letters)-1]
		})
	}
	walk(0)
	return out
}

// match is where a word's syllables, typed from the input's start, end.
type match struct {
	end     int
	inexact int
	// aligned reports that each syllable ends where one of the input's
	// best reading does.
	aligned bool
}

// matcher matches words against the input.
type matcher struct {
	in   input
	stop []bool
	out  []match
}

// match returns where syls may end when typed from the start of the input,
// each end once with the fewest syllables matched by their start, and once
// more if aligned. The result is valid until the next call.
func (m *matcher) match(syls []string) []match {
	m.out = m.out[:0]
	m.walk(syls, 0, 0, true)
	return m.out
}

func (m *matcher) walk(syls []string, i, inexact int, aligned bool) {
	if len(syls) == 0 {
		for k := range m.out {
			if r := &m.out[k]; r.end == i && r.aligned == aligned {
				r.inexact = min(r.inexact, inexact)
				return
			}
		}
		m.out = append(m.out, match{i, inexact, aligned})
		return
	}
	in, w := &m.in, syls[0]
	for j := i + 1; j <= len(in.s) && j-i <= len(w); j++ {
		if in.s[j-1] != w[j-i-1] || j > i+1 && in.sep[j-1] {
			return
		}
		switch {
		case j-i == len(w):
			m.walk(syls[1:], j, inexact, aligned && m.stop[j])
		case in.initial(i, j) || in.sep[j]:
			m.walk(syls[1:], j, inexact+1, aligned && m.stop[j])
		}
	}
}
