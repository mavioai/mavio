package jav

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

// The rules are Peach's Python regular expressions. Those RE2 can express
// run on regexp, with \d and \s widened to Python's Unicode classes; those
// with lookaround run on regexp2, whose .NET classes are already Unicode.

// matchTimeout bounds one match of a backtracking expression, so a
// pathological name cannot stall a scan. A timed-out match is no match.
const matchTimeout = time.Second

// matcher finds the leftmost match in s and returns the byte offsets of
// its groups, as regexp's FindStringSubmatchIndex does, or nil.
type matcher interface {
	find(s string, from int) []int
}

type stdMatcher struct{ re *regexp.Regexp }

func (m stdMatcher) find(s string, from int) []int {
	idx := m.re.FindStringSubmatchIndex(s[from:])
	if idx == nil {
		return nil
	}
	for i := range idx {
		if idx[i] >= 0 {
			idx[i] += from
		}
	}
	return idx
}

type dotnetMatcher struct{ re *regexp2.Regexp }

func (m dotnetMatcher) find(s string, from int) []int {
	runes := []rune(s)
	start := utf8.RuneCountInString(s[:from])
	found, err := m.re.FindRunesMatchStartingAt(runes, start)
	if err != nil || found == nil {
		return nil
	}
	offsets := make([]int, len(runes)+1)
	at := 0
	for i, r := range runes {
		offsets[i] = at
		at += utf8.RuneLen(r)
	}
	offsets[len(runes)] = at
	groups := found.Groups()
	idx := make([]int, 2*len(groups))
	for i, group := range groups {
		if len(group.Captures) == 0 {
			idx[2*i], idx[2*i+1] = -1, -1
			continue
		}
		idx[2*i], idx[2*i+1] = offsets[group.Index], offsets[group.Index+group.Length]
	}
	return idx
}

// rx is one Python expression compiled for Python's three ways of
// matching: search (anywhere), match (at the start) and fullmatch.
type rx struct {
	search, match, full matcher
}

// compile compiles a Python expression; icase is Python's re.I.
func compile(pattern string, icase bool) *rx {
	flags := ""
	if icase {
		flags = "(?i)"
	}
	return &rx{
		search: compileOne(flags + pattern),
		match:  compileOne(flags + `\A(?:` + pattern + `)`),
		full:   compileOne(flags + `\A(?:` + pattern + `)\z`),
	}
}

// compileSearch compiles an expression built at run time, used only to
// search.
func compileSearch(pattern string, icase bool) *rx {
	if icase {
		pattern = "(?i)" + pattern
	}
	m := compileOne(pattern)
	return &rx{search: m, match: m, full: m}
}

func compileOne(pattern string) matcher {
	if lookaround(pattern) {
		re := regexp2.MustCompile(pattern, regexp2.None)
		re.MatchTimeout = matchTimeout
		return dotnetMatcher{re}
	}
	return stdMatcher{regexp.MustCompile(widen(pattern))}
}

func lookaround(pattern string) bool {
	for _, token := range []string{"(?=", "(?!", "(?<=", "(?<!"} {
		if strings.Contains(pattern, token) {
			return true
		}
	}
	return false
}

// pySpace is Python's \s for str patterns, spelt for the inside of a class.
const pySpace = `\s\v\p{Z}\x{1c}-\x{1f}\x{85}`

// widen rewrites \d and \s to the Unicode classes Python gives them.
func widen(pattern string) string {
	var b strings.Builder
	class := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '\\' && i+1 < len(pattern):
			next := pattern[i+1]
			i++
			switch {
			case next == 'd':
				b.WriteString(`\p{Nd}`)
			case next == 's' && class:
				b.WriteString(pySpace)
			case next == 's':
				b.WriteString("[" + pySpace + "]")
			default:
				b.WriteByte(c)
				b.WriteByte(next)
			}
		case c == '[' && !class:
			class = true
			b.WriteByte(c)
		case c == ']' && class:
			class = false
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// found is a match: the subject and its groups' byte offsets.
type found struct {
	s   string
	idx []int
}

func (f found) ok() bool { return f.idx != nil }

// group returns group i, empty when it took no part in the match.
func (f found) group(i int) string {
	if f.idx == nil || 2*i+1 >= len(f.idx) || f.idx[2*i] < 0 {
		return ""
	}
	return f.s[f.idx[2*i]:f.idx[2*i+1]]
}

func (f found) start() int { return f.idx[0] }
func (f found) end() int   { return f.idx[1] }

func (r *rx) Search(s string) found { return found{s, r.search.find(s, 0)} }
func (r *rx) Match(s string) found  { return found{s, r.match.find(s, 0)} }
func (r *rx) Full(s string) found   { return found{s, r.full.find(s, 0)} }

// all returns the non-overlapping matches in s, at most limit (all when
// limit < 0).
func (r *rx) all(s string, limit int) []found {
	var out []found
	for from := 0; from <= len(s) && (limit < 0 || len(out) < limit); {
		idx := r.search.find(s, from)
		if idx == nil {
			break
		}
		out = append(out, found{s, idx})
		if idx[1] > idx[0] {
			from = idx[1]
		} else {
			_, size := utf8.DecodeRuneInString(s[idx[1]:])
			from = idx[1] + max(size, 1)
		}
	}
	return out
}

// FindAll is Python's findall: group 1 when the expression has groups,
// else the whole match.
func (r *rx) FindAll(s string) []string {
	var out []string
	for _, f := range r.all(s, -1) {
		if len(f.idx) > 2 {
			out = append(out, f.group(1))
		} else {
			out = append(out, f.group(0))
		}
	}
	return out
}

// Sub is Python's sub with a literal replacement; count 0 replaces every
// match.
func (r *rx) Sub(s, repl string, count int) string {
	limit := -1
	if count > 0 {
		limit = count
	}
	matches := r.all(s, limit)
	if len(matches) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, f := range matches {
		b.WriteString(s[last:f.start()])
		b.WriteString(repl)
		last = f.end()
	}
	b.WriteString(s[last:])
	return b.String()
}

// Split is Python's split for an expression without groups.
func (r *rx) Split(s string) []string {
	var out []string
	last := 0
	for _, f := range r.all(s, -1) {
		out = append(out, s[last:f.start()])
		last = f.end()
	}
	return append(out, s[last:])
}

// strip is Python's str.strip().
func strip(s string) string { return strings.TrimFunc(s, isPySpace) }

func isPySpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// number is Python's str(int(digits)) for a run of decimal digits of any
// script, without its range limits.
func number(digits string) string {
	var b strings.Builder
	for _, r := range digits {
		v := digitValue(r)
		if v == 0 && b.Len() == 0 {
			continue
		}
		b.WriteByte(byte('0' + v))
	}
	if b.Len() == 0 {
		return "0"
	}
	return b.String()
}

// pad is Python's f"{int(digits):0{width}d}".
func pad(digits string, width int) string {
	n := number(digits)
	if len(n) < width {
		n = strings.Repeat("0", width-len(n)) + n
	}
	return n
}

// digitValue is a decimal digit's value. Unicode's decimal digits come in
// runs of ten from a zero, merged in the Nd table where they adjoin.
func digitValue(r rune) int {
	if r >= '0' && r <= '9' {
		return int(r - '0')
	}
	for _, rng := range unicode.Nd.R16 {
		if r >= rune(rng.Lo) && r <= rune(rng.Hi) {
			return int(r-rune(rng.Lo)) % 10
		}
	}
	for _, rng := range unicode.Nd.R32 {
		if r >= rune(rng.Lo) && r <= rune(rng.Hi) {
			return int(r-rune(rng.Lo)) % 10
		}
	}
	return 0
}

// isDigits is Python's str.isdigit() for decimal digits.
func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}
