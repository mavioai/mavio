// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/javdb_genres.py
// (genre_key, page_genres)

package genres

import (
	"slices"
	"strconv"
	"strings"
)

// JavDBWords turns the category IDs JavDB's API gives for a work of a kind
// into the words its detail page shows, which Map maps. The API names
// categories in translations that differ from work to work, so the IDs are
// looked up instead. Categories the detail page hides are left out and
// repeated words are given once. ok is false when a category is not in the
// table: the site then gives no genres this time, rather than some of them.
func JavDBWords(kind int, ids []string) (words []string, ok bool) {
	words = []string{}
	for _, id := range ids {
		key := javdbKey(kind, id)
		if javdbHidden[key] {
			continue
		}
		word := javdbWords[key]
		if word == "" {
			return nil, false
		}
		if !slices.Contains(words, word) {
			words = append(words, word)
		}
	}
	return words, true
}

// javdbKey is the table's key "<kind>:<category id>", or "" when the kind or
// the ID is not what JavDB writes.
func javdbKey(kind int, id string) string {
	id = strings.TrimSpace(id)
	if kind < 0 || id == "" || strings.Trim(id, "0123456789") != "" {
		return ""
	}
	return strconv.Itoa(kind) + ":" + id
}
