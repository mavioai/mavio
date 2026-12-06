package store

import (
	"strings"
	"unicode/utf8"

	entsql "entgo.io/ent/dialect/sql"
)

// search is a parsed search term, matched as Jellyfin's built-in search
// provider matches it:
//
//   - the clean form of the term (cleanValue) as a substring of the clean
//     form of the name;
//   - the raw term (trimmed, lower case, no diacritics) as a LIKE pattern
//     against the original title, so % and _ act as wildcards there;
//   - the sort form of the term (sortKey) as a LIKE pattern against the
//     sort name, which finds "Spider-Man" from "spiderman" and Chinese
//     titles from spaced pinyin.
//
// A term of Latin letters and digits (spaces ignored) also matches Chinese
// names by pinyin (pinyinKeys): as a substring of their compact pinyin
// ("bawangbie") or as a prefix of their initials ("bwbj").
//
// A term of a single character matches only the start of names, sort
// names and original titles, as a substring of one character matches
// nearly everything.
type search struct {
	// clean is the clean form of the term, which ranks results.
	clean string
	// cleanPattern, rawPattern and sortPattern are LIKE patterns;
	// sortPattern is empty when the term has no sort form. For a single
	// character they are all the prefix pattern of its clean form.
	cleanPattern, rawPattern, sortPattern string
	// compact is the term in lower case without spaces when it is Latin
	// letters and digits that pinyin keys can match, otherwise empty.
	compact string
}

// searchCols are the columns a search matches; original, pinyin and
// initials are optional.
type searchCols struct {
	// clean holds the clean form of the name; original the lowerFold form
	// of the original title; sort the sort key; pinyin and initials the
	// pinyin keys (pinyinKeys).
	clean, original, sort, pinyin, initials string
}

// parseSearch parses term; ok is false when its clean form is empty.
func parseSearch(term string) (search, bool) {
	raw := strings.TrimSpace(term)
	clean := cleanValue(raw)
	if clean == "" {
		return search{}, false
	}
	if utf8.RuneCountInString(raw) == 1 {
		prefix := likeEscape(clean) + "%"
		return search{clean: clean, cleanPattern: prefix, rawPattern: prefix, sortPattern: prefix}, true
	}
	s := search{
		clean:        clean,
		cleanPattern: "%" + likeEscape(clean) + "%",
		rawPattern:   "%" + likeRaw(lowerFold(raw)) + "%",
		compact:      pinyinTerm(raw),
	}
	if sk := sortKey(raw); sk != "" {
		s.sortPattern = "%" + likeRaw(sk) + "%"
	}
	return s, true
}

// pinyinTerm returns term in lower case without spaces when it is Latin
// letters and digits with at least one letter, the form pinyin keys match;
// otherwise it returns "".
func pinyinTerm(term string) string {
	var b strings.Builder
	letter := false
	for _, r := range lowerFold(term) {
		switch {
		case r >= 'a' && r <= 'z':
			letter = true
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ':
		default:
			return ""
		}
	}
	if !letter {
		return ""
	}
	return b.String()
}

// match returns the search condition on cols.
func (q search) match(cols searchCols) *entsql.Predicate {
	return entsql.P(func(b *entsql.Builder) {
		b.WriteByte('(')
		like(b, cols.clean, q.cleanPattern)
		if cols.original != "" {
			b.WriteString(" OR (").WriteString(cols.original).WriteString(" <> '' AND ")
			like(b, cols.original, q.rawPattern)
			b.WriteByte(')')
		}
		if q.sortPattern != "" {
			b.WriteString(" OR ")
			like(b, cols.sort, q.sortPattern)
		}
		if q.compact != "" && cols.pinyin != "" {
			b.WriteString(" OR ")
			like(b, cols.pinyin, "%"+q.compact+"%")
		}
		if q.compact != "" && cols.initials != "" {
			b.WriteString(" OR ")
			like(b, cols.initials, "%"+pinyinSep+q.compact+"%")
		}
		b.WriteByte(')')
	})
}

// rank returns the relevance of a row by its clean name, with Jellyfin's
// tiers: 0 for an exact match, 1 when the name starts with the term, 2 when
// it contains the term followed by a space (a word prefix), 3 otherwise.
// Lower ranks sort first.
func (q search) rank(cleanCol string) entsql.Querier {
	escaped := likeEscape(q.clean)
	return entsql.ExprFunc(func(b *entsql.Builder) {
		b.WriteString("CASE WHEN ").WriteString(cleanCol).WriteString(" = ").Arg(q.clean).WriteString(" THEN 0 WHEN ")
		like(b, cleanCol, escaped+"%")
		b.WriteString(" THEN 1 WHEN ")
		like(b, cleanCol, "%"+escaped+" %")
		b.WriteString(" THEN 2 ELSE 3 END")
	})
}

// initialsRank returns the relevance of a row by its initials, which
// precedes rank: 0 when the term is one of the initials variants, 1 when it
// starts one, 2 otherwise. initials writes the condition that a row's
// initials match a LIKE pattern. It returns nil when the term cannot match
// initials.
func (q search) initialsRank(initials func(b *entsql.Builder, pattern string)) entsql.Querier {
	if q.compact == "" {
		return nil
	}
	return entsql.ExprFunc(func(b *entsql.Builder) {
		b.WriteString("CASE WHEN ")
		initials(b, "%"+pinyinSep+q.compact+pinyinSep+"%")
		b.WriteString(" THEN 0 WHEN ")
		initials(b, "%"+pinyinSep+q.compact+"%")
		b.WriteString(" THEN 1 ELSE 2 END")
	})
}

// likeCol returns an initials condition for initialsRank on a column.
func likeCol(col string) func(b *entsql.Builder, pattern string) {
	return func(b *entsql.Builder, pattern string) { like(b, col, pattern) }
}

// like writes "col LIKE pattern" with backslash as the escape character.
func like(b *entsql.Builder, col, pattern string) {
	b.WriteString(col).WriteString(" LIKE ").Arg(pattern).WriteString(` ESCAPE '\'`)
}
