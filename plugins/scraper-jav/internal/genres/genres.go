// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/genre_taxonomy.py
// (NON_CONTENT_PATTERNS, normalise_genre, is_non_content_genre, resolve_genre
// without user decisions)

package genres

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Genre is one canonical genre of the vocabulary.
type Genre struct {
	// Key is the stable canonical key, such as jav:creampie.
	Key string
	// Names are the display names by language: ja, zh-Hans, zh-Hant and en.
	Names map[string]string
	// Aliases are the raw words that map to the genre, as the sites write them.
	Aliases []string
}

// Kind is what Map makes of a raw word.
type Kind int

// The kinds of raw words.
const (
	// Unknown is a word in neither table, returned as a candidate for review.
	Unknown Kind = iota
	// Content is a word mapped to a genre's key.
	Content
	// NotContent is a word that describes no content, such as 4K, 単体作品 or
	// セール, and is dropped.
	NotContent
)

// String returns the kind's name.
func (k Kind) String() string {
	switch k {
	case Content:
		return "content"
	case NotContent:
		return "not content"
	default:
		return "unknown"
	}
}

// notContentPatterns are the shapes of promotion names, which are made up per
// release and cannot be listed.
var notContentPatterns = [...]*regexp.Regexp{
	regexp.MustCompile(`セール`),
	regexp.MustCompile(`キャンペーン`),
	regexp.MustCompile(`企画祭り`),
	regexp.MustCompile(`特別企画`),
	regexp.MustCompile(`(?i)\bbig sale\b`),
	regexp.MustCompile(`(?i)campaign`),
}

// vocabulary is the lookup built from the tables.
type vocabulary struct {
	content    map[string]string
	notContent map[string]bool
}

var vocab = newVocabulary()

func newVocabulary() vocabulary {
	v := vocabulary{content: map[string]string{}, notContent: map[string]bool{}}
	for _, g := range genres {
		for _, alias := range g.Aliases {
			v.content[normalize(alias)] = g.Key
		}
	}
	for _, word := range notContent {
		v.notContent[normalize(word)] = true
	}
	return v
}

// All returns the vocabulary in a stable order. The result is a copy.
func All() []Genre {
	out := make([]Genre, len(genres))
	for i, g := range genres {
		out[i] = Genre{Key: g.Key, Names: maps.Clone(g.Names), Aliases: slices.Clone(g.Aliases)}
	}
	return out
}

// Get returns the genre of a key.
func Get(key string) (Genre, bool) {
	for _, g := range genres {
		if g.Key == key {
			return Genre{Key: g.Key, Names: maps.Clone(g.Names), Aliases: slices.Clone(g.Aliases)}, true
		}
	}
	return Genre{}, false
}

// Map maps a raw word a site gives to a genre. It returns the genre's key and
// Content, or "" and NotContent for a word that is not content (and for an
// empty word, which has nothing to judge), or "" and Unknown.
func Map(word string) (key string, kind Kind) {
	norm := normalize(word)
	if norm == "" || isNotContent(norm) {
		return "", NotContent
	}
	if key, ok := vocab.content[norm]; ok {
		return key, Content
	}
	return "", Unknown
}

// isNotContent reports whether a normalized word is not content, by the table
// or by shape.
func isNotContent(norm string) bool {
	if vocab.notContent[norm] {
		return true
	}
	return slices.ContainsFunc(notContentPatterns[:], func(re *regexp.Regexp) bool {
		return re.MatchString(norm)
	})
}

// halfwidthKana are the fullwidth forms of U+FF61 to U+FF9F.
const halfwidthKana = "。「」、・ヲァィゥェォャュョッーアイウエオカキクケコサシスセソタチツテトナニヌネノハヒフヘホマミムメモヤユヨラリルレロワン゙゚"

var (
	halfwidthTable = []rune(halfwidthKana)
	voiced         = pairs("カガキギクグケゲコゴサザシジスズセゼソゾタダチヂツヅテデトドハバヒビフブヘベホボウヴ")
	semiVoiced     = pairs("ハパヒピフプヘペホポ")
)

func pairs(s string) map[rune]rune {
	r := []rune(s)
	m := make(map[rune]rune, len(r)/2)
	for i := 0; i+1 < len(r); i += 2 {
		m[r[i]] = r[i+1]
	}
	return m
}

// normalize folds a word as Peach's normalise_genre does, so that one way a
// site writes a word is one key: the width folds of NFKC (fullwidth ASCII,
// the ideographic space, halfwidth katakana with their voiced marks and the
// ellipses), whitespace collapsed to single spaces, and lower case.
func normalize(word string) string {
	var b strings.Builder
	b.Grow(len(word))
	runes := []rune(word)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		case r == 0x3000:
			b.WriteByte(' ')
		case r == 0x2026:
			b.WriteString("...")
		case r == 0x2025:
			b.WriteString("..")
		case r >= 0xFF61 && r <= 0xFF9F:
			full := halfwidthTable[r-0xFF61]
			if i+1 < len(runes) {
				var table map[rune]rune
				switch runes[i+1] {
				case 0xFF9E:
					table = voiced
				case 0xFF9F:
					table = semiVoiced
				}
				if composed, ok := table[full]; ok {
					full = composed
					i++
				}
			}
			b.WriteRune(full)
		default:
			b.WriteRune(r)
		}
	}
	return strings.ToLower(strings.Join(strings.Fields(b.String()), " "))
}
