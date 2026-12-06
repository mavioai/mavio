package ime

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// dictData is the dictionary: gzip of "word<TAB>frequency<TAB>syllables"
// lines, written by internal/cmd/dictgen.
//
//go:embed data/dict.tsv.gz
var dictData []byte

// maxKeyLetters is the most syllables a key encodes: 27^6 fits in a uint32.
const maxKeyLetters = 6

// dict is the loaded dictionary. Its entries are sorted by key, the first
// letters of their syllables, so that the entries of a key are a range.
type dict struct {
	// texts holds the entries' texts back to back.
	texts string
	// syls holds the entries' syllables back to back, as indexes into
	// names.
	syls []uint16
	// names are the distinct syllables.
	names []string
	// entries are sorted by key, then by frequency, highest first.
	entries []entry
	// keys are the distinct keys, ascending; starts[i] is the first entry
	// of keys[i], and starts[len(keys)] is len(entries).
	keys   []uint32
	starts []int32
	// syllables are the full syllables; prefixes are the non-empty
	// prefixes of syllables, full ones included.
	syllables, prefixes map[string]bool
	// maxSyllables is the most syllables of a word; maxLen the longest
	// syllable.
	maxSyllables, maxLen int
}

// entry is a dictionary word.
type entry struct {
	text uint32
	syl  uint32
	freq float32
	tlen uint8
	n    uint8
}

// load returns the embedded dictionary, parsed on first use.
var load = sync.OnceValue(func() *dict {
	d, err := parseDict(dictData)
	if err != nil {
		panic(fmt.Sprintf("ime: embedded dictionary: %v", err))
	}
	return d
})

// parseDict parses a gzip-compressed dictionary.
func parseDict(data []byte) (*dict, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	d := &dict{syllables: map[string]bool{}, prefixes: map[string]bool{}}
	ids := map[string]uint16{}
	var texts strings.Builder
	type keyed struct {
		key uint32
		e   entry
	}
	var all []keyed
	sc := bufio.NewScanner(zr)
	line := 0
	for sc.Scan() {
		line++
		text, rest, ok1 := strings.Cut(sc.Text(), "\t")
		freq, syls, ok2 := strings.Cut(rest, "\t")
		if !ok1 || !ok2 || text == "" || len(text) > 255 {
			return nil, fmt.Errorf("line %d: malformed", line)
		}
		f, err := strconv.ParseUint(freq, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("line %d: frequency: %w", line, err)
		}
		e := entry{text: uint32(texts.Len()), syl: uint32(len(d.syls)), freq: float32(f), tlen: uint8(len(text))}
		texts.WriteString(text)
		var key []byte
		for s := range strings.SplitSeq(syls, " ") {
			if !isLetters(s) {
				return nil, fmt.Errorf("line %d: bad syllable %q", line, s)
			}
			id, ok := ids[s]
			if !ok {
				id = uint16(len(d.names))
				ids[s] = id
				d.names = append(d.names, s)
				d.addSyllable(s)
			}
			d.syls = append(d.syls, id)
			key = append(key, s[0])
		}
		if len(key) > maxKeyLetters {
			return nil, fmt.Errorf("line %d: %d syllables", line, len(key))
		}
		e.n = uint8(len(key))
		d.maxSyllables = max(d.maxSyllables, len(key))
		all = append(all, keyed{keyOf(key), e})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no words")
	}
	slices.SortStableFunc(all, func(a, b keyed) int {
		return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(b.e.freq, a.e.freq))
	})
	d.texts = texts.String()
	d.entries = make([]entry, len(all))
	for i, k := range all {
		d.entries[i] = k.e
		if i == 0 || k.key != all[i-1].key {
			d.keys = append(d.keys, k.key)
			d.starts = append(d.starts, int32(i))
		}
	}
	d.starts = append(d.starts, int32(len(all)))
	return d, nil
}

// addSyllable records s as a full syllable and its prefixes.
func (d *dict) addSyllable(s string) {
	d.syllables[s] = true
	for i := 1; i <= len(s); i++ {
		d.prefixes[s[:i]] = true
	}
	d.maxLen = max(d.maxLen, len(s))
}

// keyOf encodes first letters (a–z, at most maxKeyLetters) as a key.
func keyOf(letters []byte) uint32 {
	var k uint32
	for _, c := range letters {
		k = k*27 + uint32(c-'a'+1)
	}
	return k
}

// bucket returns the entries whose key is key.
func (d *dict) bucket(key uint32) []entry {
	i, ok := slices.BinarySearch(d.keys, key)
	if !ok {
		return nil
	}
	return d.entries[d.starts[i]:d.starts[i+1]]
}

// text returns the text of e.
func (d *dict) text(e *entry) string {
	return d.texts[e.text : e.text+uint32(e.tlen)]
}

// syllablesOf returns the syllables of e as indexes into names.
func (d *dict) syllablesOf(e *entry) []uint16 {
	return d.syls[e.syl : e.syl+uint32(e.n)]
}

// isLetters reports whether s is non-empty and only lower-case Latin
// letters.
func isLetters(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < 'a' || r > 'z' })
}
