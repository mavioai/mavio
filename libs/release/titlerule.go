package release

// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/meta/words.py (WordsMatcher, calculate_episode_offset)

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
)

// Title rules (识别词, docs/chinese.md §4) rewrite a release name before it
// is parsed, in MoviePilot's syntax, ported from its WordsMatcher
// (app/domain/meta/words.py):
//
//	<pattern>                                  block: remove the matches
//	<pattern> => <replacement>                 replace
//	<before> <> <after> >> <expression>        offset the episode numbers
//	<pattern> => <replacement> && <before> <> <after> >> <expression>
//
// Patterns are regular expressions run by regexp2 with a match timeout of
// 100 ms; replacements take group references as $1, ${name}, \1 or
// \g<name>. An expression uses EP for the episode number with integers,
// + - * / // %, unary signs and parentheses. Lines starting with "#" are
// comments.

// RuleKind is the kind of a title rule.
type RuleKind int

// Kinds of title rules.
const (
	RuleComment RuleKind = iota
	RuleBlock
	RuleReplace
	RuleOffset
	RuleReplaceOffset
)

// String returns the kind's name.
func (k RuleKind) String() string {
	switch k {
	case RuleBlock:
		return "block"
	case RuleReplace:
		return "replace"
	case RuleOffset:
		return "offset"
	case RuleReplaceOffset:
		return "replace_offset"
	}
	return "comment"
}

// ErrInvalidRule is returned for a title rule that does not parse.
var ErrInvalidRule = errors.New("invalid title rule")

// ruleTimeout bounds a single match of a rule's pattern.
const ruleTimeout = 100 * time.Millisecond

// TitleRule is a parsed title rule.
type TitleRule struct {
	// Line is the rule as written.
	Line string
	// Kind is its kind.
	Kind RuleKind

	pattern     *regexp2.Regexp
	replacement string
	before      string
	after       string
	beforeRe    *regexp2.Regexp
	afterRe     *regexp2.Regexp
	span        *regexp2.Regexp
	expression  string
}

var combinedRuleRegex = regexp.MustCompile(`^\s*(.*?)\s*=>\s*(.*?)\s*&&\s*(.*?)\s*<>\s*(.*?)\s*>>\s*(.*?)\s*$`)

// ParseTitleRule parses a line. A blank line or one starting with "#" is a
// comment; a pattern that does not compile or an expression that is not of
// the grammar is ErrInvalidRule.
func ParseTitleRule(line string) (TitleRule, error) {
	r := TitleRule{Line: line}
	if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
		return r, nil
	}
	var err error
	switch {
	case strings.Contains(line, " => ") && strings.Contains(line, " && ") && strings.Contains(line, " >> ") && strings.Contains(line, " <> "):
		m := combinedRuleRegex.FindStringSubmatch(line)
		if m == nil {
			return r, fmt.Errorf("%w: %q", ErrInvalidRule, line)
		}
		r.Kind = RuleReplaceOffset
		if r.pattern, err = compileRule(m[1]); err == nil {
			r.replacement = pythonReplacement(m[2])
			err = r.setOffset(m[3], m[4], m[5])
		}
	case strings.Contains(line, " => "):
		parts := strings.SplitN(line, " => ", 3)
		r.Kind = RuleReplace
		if r.pattern, err = compileRule(parts[0]); err == nil {
			r.replacement = pythonReplacement(parts[1])
		}
	case strings.Contains(line, " >> ") && strings.Contains(line, " <> "):
		before, rest, _ := strings.Cut(line, " <> ")
		after, expression, _ := strings.Cut(rest, " >> ")
		if i := strings.Index(expression, " >> "); i >= 0 {
			expression = expression[:i]
		}
		r.Kind = RuleOffset
		err = r.setOffset(before, after, expression)
	default:
		r.Kind = RuleBlock
		r.pattern, err = compileRule(line)
	}
	if err != nil {
		return r, fmt.Errorf("%w: %q: %w", ErrInvalidRule, line, err)
	}
	return r, nil
}

func (r *TitleRule) setOffset(before, after, expression string) error {
	r.before, r.after, r.expression = strings.TrimSpace(before), strings.TrimSpace(after), strings.TrimSpace(expression)
	if _, err := EvalEpisodeExpression(r.expression, 1); err != nil {
		return err
	}
	var err error
	if r.before != "" {
		if r.beforeRe, err = compileRule(r.before); err != nil {
			return err
		}
	}
	if r.after != "" {
		if r.afterRe, err = compileRule(r.after); err != nil {
			return err
		}
	}
	if r.before != "" && r.after != "" {
		r.span, err = compileRule(`(?:` + r.before + `)(?<mid>.*?)(?:` + r.after + `)`)
	} else {
		r.span, err = compileRule(`(?<=` + r.before + `.*?)(?<mid>` + ruleNumber + `)(?=.*?` + r.after + `)`)
	}
	return err
}

func compileRule(pattern string) (*regexp2.Regexp, error) {
	re, err := regexp2.Compile(pattern, regexp2.None)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = ruleTimeout
	return re, nil
}

var pythonGroupRegex = regexp.MustCompile(`\\(\d{1,2})|\\g<(\w+)>`)

// pythonReplacement turns a replacement of Python's re into regexp2's:
// \1 and \g<name> become ${1} and ${name}, and "$" is escaped.
func pythonReplacement(s string) string {
	s = strings.ReplaceAll(s, "$", "$$")
	return pythonGroupRegex.ReplaceAllStringFunc(s, func(m string) string {
		sub := pythonGroupRegex.FindStringSubmatch(m)
		if sub[1] != "" {
			return "${" + sub[1] + "}"
		}
		return "${" + sub[2] + "}"
	})
}

// RuleResult is the outcome of applying title rules.
type RuleResult struct {
	// Title and Description are the rewritten name and description.
	Title, Description string
	// Applied lists the lines of the rules that changed them, in order.
	Applied []string
}

// ApplyTitleRules applies rules in order to a release name and its
// description, which may be "". A replace-and-offset rule offsets only when
// its replacement matched; an offset applies to the description when the
// name has no numbers between its anchors.
func ApplyTitleRules(rules []TitleRule, title, description string) RuleResult {
	res := RuleResult{Title: title, Description: description}
	for _, r := range rules {
		ok := false
		switch r.Kind {
		case RuleBlock:
			res.Title, ok = replaceRule(r.pattern, res.Title, "")
		case RuleReplace:
			res.Title, ok = replaceRule(r.pattern, res.Title, r.replacement)
		case RuleOffset:
			ok = r.offsetBoth(&res)
		case RuleReplaceOffset:
			if res.Title, ok = replaceRule(r.pattern, res.Title, r.replacement); ok {
				ok = r.offsetBoth(&res)
			}
		}
		if ok {
			res.Applied = append(res.Applied, r.Line)
		}
	}
	return res
}

// ParseTitleRules parses lines, skipping comments; the first line that does
// not parse is an error.
func ParseTitleRules(lines []string) ([]TitleRule, error) {
	var out []TitleRule
	for _, line := range lines {
		r, err := ParseTitleRule(line)
		if err != nil {
			return nil, err
		}
		if r.Kind != RuleComment {
			out = append(out, r)
		}
	}
	return out, nil
}

func replaceRule(re *regexp2.Regexp, s, replacement string) (string, bool) {
	if ok, err := re.MatchString(s); err != nil || !ok {
		return s, false
	}
	out, err := re.Replace(s, replacement, -1, -1)
	if err != nil {
		return s, false
	}
	return out, true
}

func (r TitleRule) offsetBoth(res *RuleResult) bool {
	if t, ok := r.offset(res.Title); ok {
		res.Title = t
		return true
	}
	if res.Description == "" {
		return false
	}
	if d, ok := r.offset(res.Description); ok {
		res.Description = d
		return true
	}
	if !r.locatorsMatch(res.Title + " " + res.Description) {
		return false
	}
	if d, ok := r.offsetDescriptionEpisodes(res.Description); ok {
		res.Description = d
		return true
	}
	return false
}

func (r TitleRule) locatorsMatch(s string) bool {
	for _, re := range []*regexp2.Regexp{r.beforeRe, r.afterRe} {
		if re == nil {
			continue
		}
		if ok, err := re.MatchString(s); err != nil || !ok {
			return false
		}
	}
	return true
}

// ruleNumber is a number an offset rewrites.
const ruleNumber = `[0-9一二三四五六七八九十]+`

var ruleNumberRegex = regexp2.MustCompile(ruleNumber, regexp2.None)

// offset rewrites the numbers between the rule's anchors in s.
func (r TitleRule) offset(s string) (string, bool) {
	if !r.locatorsMatch(s) {
		return s, false
	}
	var failed bool
	count := 0
	shift := func(m regexp2.Match) string {
		out, err := r.shift(m.String())
		if err != nil {
			failed = true
			return m.String()
		}
		count++
		return out
	}
	var out string
	var err error
	if r.before != "" && r.after != "" {
		// Only the numbers inside each before…after span, so that 2160p or
		// 2.0 after the span are left alone.
		out, err = r.span.ReplaceFunc(s, func(m regexp2.Match) string {
			mid := m.GroupByName("mid")
			text := m.String()
			start := mid.Index - m.Index
			runes := []rune(text)
			replaced, rerr := ruleNumberRegex.ReplaceFunc(string(runes[start:start+mid.Length]), shift, -1, -1)
			if rerr != nil {
				failed = true
				return text
			}
			return string(runes[:start]) + replaced + string(runes[start+mid.Length:])
		}, -1, -1)
	} else {
		out, err = r.span.ReplaceFunc(s, shift, -1, -1)
	}
	if err != nil || failed || count == 0 {
		return s, false
	}
	return out, true
}

func (r TitleRule) shift(number string) (string, error) {
	n, ok := ParseHanNumber(number)
	if !ok {
		return "", fmt.Errorf("not a number: %q", number)
	}
	v, err := EvalEpisodeExpression(r.expression, n)
	if err != nil {
		return "", err
	}
	return formatShifted(number, v), nil
}

// formatShifted writes a shifted number as the original was written:
// Chinese numerals stay Chinese, leading zeros keep their width.
func formatShifted(orig string, v int) string {
	if !isDigits(orig) {
		return HanNumeral(v)
	}
	width := 0
	if strings.HasPrefix(orig, "0") {
		width = len(orig)
	}
	if v < 0 {
		return "-" + fmt.Sprintf("%0*d", width, -v)
	}
	return fmt.Sprintf("%0*d", width, v)
}

func isDigits(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }) < 0
}

var descriptionEpisodeRegexes = []*regexp2.Regexp{
	regexp2.MustCompile(`(?<!\d)\[?\s*(?<begin>\d{1,4})\s*-\s*(?<end>\d{1,4})\s*(?:(?:Fin|End)(?![a-z0-9])|完结(?![一-鿿]))(?:\s*\](?!\d)|(?!\s*(?:\]\d|\d))\s*)`, regexp2.IgnoreCase),
	regexp2.MustCompile(`(?<![全共])(?<episode>[0-9一二三四五六七八九十百零]+)\s*[集话話期幕](?!\s*[全共])`, regexp2.IgnoreCase),
	regexp2.MustCompile(`(?<![A-Za-z0-9_])Episode\s+(?<episode>\d{1,4})(?![A-Za-z0-9_])`, regexp2.IgnoreCase),
	regexp2.MustCompile(`(?<![A-Za-z0-9_])(?:EP|E)(?<episode>\d{1,4})(?![A-Za-z0-9_])`, regexp2.IgnoreCase),
}

// offsetDescriptionEpisodes shifts only the episode numbers of a
// description, leaving its seasons and years.
func (r TitleRule) offsetDescriptionEpisodes(s string) (string, bool) {
	type span struct{ start, end int }
	var spans []span
	runes := []rune(s)
	for _, re := range descriptionEpisodeRegexes {
		m, err := re.FindRunesMatch(runes)
		for err == nil && m != nil {
			for _, name := range []string{"begin", "end", "episode"} {
				g := m.GroupByName(name)
				if g == nil || len(g.Captures) == 0 {
					continue
				}
				sp := span{g.Index, g.Index + g.Length}
				overlap := false
				for _, o := range spans {
					if sp.start < o.end && sp.end > o.start {
						overlap = true
					}
				}
				if !overlap {
					spans = append(spans, sp)
				}
			}
			m, err = re.FindNextMatch(m)
		}
	}
	if len(spans) == 0 {
		return s, false
	}
	// Replace from the end so earlier positions stay valid.
	for i := range spans {
		for j := i + 1; j < len(spans); j++ {
			if spans[j].start > spans[i].start {
				spans[i], spans[j] = spans[j], spans[i]
			}
		}
	}
	for _, sp := range spans {
		shifted, err := r.shift(string(runes[sp.start:sp.end]))
		if err != nil {
			return s, false
		}
		runes = append(runes[:sp.start:sp.start], append([]rune(shifted), runes[sp.end:]...)...)
	}
	return string(runes), true
}

// HanNumeral writes n in Chinese numerals, as cn2an's an2cn does in its
// "low" mode: 12 is 十二, 105 is 一百零五, -3 is 负三.
func HanNumeral(n int) string {
	if n < 0 {
		return "负" + HanNumeral(-n)
	}
	if n == 0 {
		return "零"
	}
	digits := []string{"零", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	units := []string{"", "十", "百", "千"}
	if n >= 10000 {
		high, low := n/10000, n%10000
		s := HanNumeral(high) + "万"
		if low == 0 {
			return s
		}
		if low < 1000 {
			s += "零"
		}
		return s + HanNumeral(low)
	}
	var b strings.Builder
	s := strconv.Itoa(n)
	zero := false
	for i, c := range s {
		d := int(c - '0')
		unit := units[len(s)-1-i]
		if d == 0 {
			zero = true
			continue
		}
		if zero {
			b.WriteString("零")
			zero = false
		}
		if d != 1 || unit != "十" || i != 0 {
			b.WriteString(digits[d])
		}
		b.WriteString(unit)
	}
	return b.String()
}

// EvalEpisodeExpression evaluates an offset expression with EP standing for
// episode: integers, + - * / // %, unary signs and parentheses. "/" divides
// exactly and the result is truncated, as MoviePilot's int() of Python's
// arithmetic; "2EP" without an operator is an error.
func EvalEpisodeExpression(expr string, episode int) (int, error) {
	p := exprParser{src: []rune(expr), ep: float64(episode)}
	v, err := p.parse()
	if err != nil {
		return 0, fmt.Errorf("expression %q: %w", expr, err)
	}
	return int(v), nil
}

type exprParser struct {
	src []rune
	pos int
	ep  float64
}

func (p *exprParser) parse() (float64, error) {
	if len(strings.TrimSpace(string(p.src))) == 0 {
		return 0, errors.New("empty")
	}
	v, err := p.sum()
	if err != nil {
		return 0, err
	}
	p.space()
	if p.pos < len(p.src) {
		return 0, fmt.Errorf("unexpected %q", string(p.src[p.pos:]))
	}
	return v, nil
}

func (p *exprParser) space() {
	for p.pos < len(p.src) && unicode.IsSpace(p.src[p.pos]) {
		p.pos++
	}
}

func (p *exprParser) peek(s string) bool {
	p.space()
	return strings.HasPrefix(string(p.src[p.pos:]), s)
}

func (p *exprParser) sum() (float64, error) {
	v, err := p.product()
	for err == nil {
		switch {
		case p.peek("+"):
			p.pos++
			var r float64
			if r, err = p.product(); err == nil {
				v += r
			}
		case p.peek("-"):
			p.pos++
			var r float64
			if r, err = p.product(); err == nil {
				v -= r
			}
		default:
			return v, nil
		}
	}
	return 0, err
}

func (p *exprParser) product() (float64, error) {
	v, err := p.unary()
	for err == nil {
		switch {
		case p.peek("//"):
			p.pos += 2
			var r float64
			if r, err = p.unary(); err == nil {
				if r == 0 {
					return 0, errors.New("division by zero")
				}
				v = floorDiv(v, r)
			}
		case p.peek("*"):
			p.pos++
			var r float64
			if r, err = p.unary(); err == nil {
				v *= r
			}
		case p.peek("/"):
			p.pos++
			var r float64
			if r, err = p.unary(); err == nil {
				if r == 0 {
					return 0, errors.New("division by zero")
				}
				v /= r
			}
		case p.peek("%"):
			p.pos++
			var r float64
			if r, err = p.unary(); err == nil {
				if r == 0 {
					return 0, errors.New("division by zero")
				}
				v -= r * floorDiv(v, r)
			}
		default:
			return v, nil
		}
	}
	return 0, err
}

func floorDiv(a, b float64) float64 {
	q := a / b
	if q < 0 && q != float64(int64(q)) {
		return float64(int64(q) - 1)
	}
	return float64(int64(q))
}

func (p *exprParser) unary() (float64, error) {
	switch {
	case p.peek("-"):
		p.pos++
		v, err := p.unary()
		return -v, err
	case p.peek("+"):
		p.pos++
		return p.unary()
	}
	return p.atom()
}

func (p *exprParser) atom() (float64, error) {
	p.space()
	switch {
	case p.peek("("):
		p.pos++
		v, err := p.sum()
		if err != nil {
			return 0, err
		}
		if !p.peek(")") {
			return 0, errors.New("missing )")
		}
		p.pos++
		return v, p.noImplicit()
	case p.peek("EP"):
		p.pos += 2
		if p.pos < len(p.src) && (unicode.IsLetter(p.src[p.pos]) || unicode.IsDigit(p.src[p.pos]) || p.src[p.pos] == '_') {
			return 0, errors.New("EP must stand alone")
		}
		return p.ep, p.noImplicit()
	case p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9':
		start := p.pos
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
		n, err := strconv.Atoi(string(p.src[start:p.pos]))
		if err != nil {
			return 0, err
		}
		return float64(n), p.noImplicit()
	}
	if p.pos >= len(p.src) {
		return 0, errors.New("unexpected end")
	}
	return 0, fmt.Errorf("unexpected %q", string(p.src[p.pos]))
}

// noImplicit rejects an operand followed by another without an operator
// (2EP, EP2, (EP)3).
func (p *exprParser) noImplicit() error {
	save := p.pos
	p.space()
	defer func() { p.pos = save }()
	if p.pos < len(p.src) && (p.src[p.pos] == '(' || p.src[p.pos] == 'E' || (p.src[p.pos] >= '0' && p.src[p.pos] <= '9')) {
		return errors.New("an operator is missing")
	}
	return nil
}
