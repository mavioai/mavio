package fc2cmadb

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	// commentVideoID is a shop number in a comment: six to eight digits;
	// shorter ones are floor numbers or years.
	commentVideoID = regexp.MustCompile(`\d{6,8}`)
	// performerLine is `2724256　未歩なな　皐月`: the number, then only names.
	performerLine = regexp.MustCompile(`^(\d{6,8})[\s\x{3000}]+(\S.*)$`)
	// equivToken is `3312576-4`, `3312576_4` or `2471432`.
	equivToken = regexp.MustCompile(`(\d{6,8})(?:[-_](\d{1,2}))?`)
	// badHeader starts the parts a comment lists as not matching; an `=`
	// after it is no equivalence.
	badHeader = regexp.MustCompile(`(?i)^\s*bad\s*[:：]`)
	// articleLink is the other performer marking: a name, then links to
	// works, mostly on the sister site fc2ppvdb.
	articleLink = regexp.MustCompile(`https?://[\w.]*fc2(?:ppvdb|cmadb)\.com/articles/(\d{6,8})`)
	nameSpaces  = regexp.MustCompile(`[\s\x{3000}]+`)
	// fullWidth maps the full-width signs a Japanese input method types.
	fullWidth = strings.NewReplacer("＝", "=", "－", "-", "＿", "_", "０", "0", "１", "1", "２", "2", "３", "3",
		"４", "4", "５", "5", "６", "6", "７", "7", "８", "8", "９", "9")
)

// Token is a shop number in an equivalence and its part, empty when none.
type Token struct{ Video, Part string }

// PageComments returns the comments of a page's props, each once by ID:
// comments.data and article.comments overlap, and a comment counted twice
// would vote twice.
func PageComments(props map[string]any) []map[string]any {
	var both []any
	if c, ok := props["comments"].(map[string]any); ok {
		if d, ok := c["data"].([]any); ok {
			both = append(both, d...)
		}
	}
	if a, ok := props["article"].(map[string]any); ok {
		if d, ok := a["comments"].([]any); ok {
			both = append(both, d...)
		}
	}
	seen := map[string]bool{}
	var out []map[string]any
	for i, c := range both {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		key := fmt.Sprintf("#%d", i)
		if id, ok := m["id"]; ok {
			key = "id:" + fmt.Sprint(id)
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, m)
		}
	}
	return out
}

func lines(body string) []string { return strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") }

// ParsePerformers reads a comment's performer markings, by shop number:
// lines `2724256　未歩なな`, and a single line of name followed by links to
// works.
func ParsePerformers(body string) map[string][]string {
	body = fullWidth.Replace(body)
	found := map[string][]string{}
	if linked := articleLink.FindAllStringSubmatch(body, -1); linked != nil {
		var heads []string
		for _, l := range lines(body) {
			l = strings.TrimSpace(l)
			if l != "" && !strings.HasPrefix(l, "http") && !commentVideoID.MatchString(l) && !strings.Contains(l, "=") {
				heads = append(heads, l)
			}
		}
		if len(heads) == 1 {
			for _, m := range linked {
				found[m[1]] = append(found[m[1]], heads[0])
			}
		}
	}
	for _, l := range lines(body) {
		l = strings.TrimSpace(l)
		// An `=` line is an equivalence; `*` is a separator.
		if l == "" || strings.Contains(l, "=") || l == "*" {
			continue
		}
		m := performerLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		var names []string
		for _, n := range nameSpaces.Split(strings.TrimSpace(m[2]), -1) {
			if n != "" && !isVideoID(n) {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			found[m[1]] = append(found[m[1]], names...)
		}
	}
	return found
}

func isVideoID(s string) bool {
	loc := commentVideoID.FindStringIndex(s)
	return loc != nil && loc[0] == 0 && loc[1] == len(s)
}

// ParseEquivalences reads a comment's equivalence groups. A line starting
// with `=` continues the one before it, or, first in the comment, has the
// page's own shop number, subject, for its subject; without a subject it
// is dropped. Parsing stops at `bad:`.
func ParseEquivalences(body, subject string) [][]Token {
	body = fullWidth.Replace(body)
	var joined []string
	for _, raw := range lines(body) {
		l := strings.TrimSpace(raw)
		if badHeader.MatchString(l) {
			break
		}
		switch {
		case l == "":
		case strings.HasPrefix(l, "=") && len(joined) > 0:
			joined[len(joined)-1] += " " + l
		case strings.HasPrefix(l, "=") && subject != "":
			joined = append(joined, subject+" "+l)
		default:
			joined = append(joined, l)
		}
	}
	var groups [][]Token
	for _, l := range joined {
		if !strings.Contains(l, "=") || strings.HasPrefix(l, "#") {
			continue
		}
		var tokens []Token
		for _, m := range equivToken.FindAllStringSubmatch(l, -1) {
			tokens = append(tokens, Token{m[1], m[2]})
		}
		if len(tokens) >= 2 {
			groups = append(groups, tokens)
		}
	}
	return groups
}

// CollectionParts returns the parts of the shop number and the standalone
// shop number each is.
func CollectionParts(video string, groups [][]Token) map[string]string {
	parts := map[string]string{}
	for _, g := range groups {
		var mine, others []Token
		for _, t := range g {
			switch {
			case t.Video == video && t.Part != "":
				mine = append(mine, t)
			case t.Video != video:
				others = append(others, t)
			}
		}
		if len(mine) == 1 && len(others) > 0 {
			if _, ok := parts[mine[0].Part]; !ok {
				parts[mine[0].Part] = others[0].Video
			}
		}
	}
	return parts
}
