// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py
// (part_marker, PART_DURATION_SPREAD, _bare_first_part_plausible,
// names_without_shared_part_tail, ordered_multipart_items,
// fc2_collection_label, _fc2_bonus_collection, _ordered_by_markers,
// _explicit_fc2_collection)

package jav

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FC2 collections' part labels.
const (
	fc2MainPart    = "main"
	fc2BonusPrefix = "bonus-"
)

// partDurationSpread bounds how far an unmarked first part's duration may
// lie from the marked parts': a full version is at least their sum, an
// advertisement far below.
const partDurationSpread = 1.5

var (
	// rePartMarker is a trailing part marker: 01 and 1 alike (00 is none),
	// letters a–h, after cd, part, pt, disc, vol and the like.
	rePartMarker = compile(`(?:^|[^a-z0-9]|(?<=\d)(?=[a-h]\.|(?:part|pt|cd|disc|disk|dvd|vol)))`+
		`(?:part|pt|cd|disc|disk|dvd|vol|fhd)?[-_ ]?(0|0?[1-9]|[1-9]\d|[a-h])`+
		`(?=\.[a-z0-9]{2,4}$)`, true)
	reCircledPart     = compile(`[-_ ]([①-⑳])[^.]*\.[a-z0-9]{2,4}$`, true)
	reFC2Collection   = compile(`^FC(?:2)?[-_ ]?(?:PPV[-_ ]?)?(\d{5,})(?:【[^】]*】)?(.*?)\.[a-z0-9]{2,4}$`, true)
	reBonusPart       = compile(`(?:[-_ ](?:sp|gift)[-_ ]?(\d{1,2})?|[（(]特典[）)])$`, true)
	reNumberedPart    = compile(`[-_ ](\d{1,2})`, false)
	rePartTailStarter = compile(`[-_. ]`, false)
)

// PartMarker returns a file name's trailing part marker, lowercase as
// written ("1", "02", "b"; circled numbers as digits), or "".
func PartMarker(name string) string {
	if m := rePartMarker.Search(name); m.ok() {
		return strings.ToLower(m.group(1))
	}
	if circled := reCircledPart.Search(name); circled.ok() {
		r, _ := utf8.DecodeRuneInString(circled.group(1))
		return strconv.Itoa(int(r-'①') + 1)
	}
	return ""
}

// PartFile is one file of a work, as OrderParts orders it.
type PartFile struct {
	Name string
	// Code is the code the file was grouped by.
	Code string
	// Duration is in seconds, 0 when unknown.
	Duration float64
}

// OrderParts returns the indices of files in playback order when they are
// one unambiguous multipart release, or nil. Repeated or mixed markers are
// not parts; an unmarked file before -2, -3 is part 1 only when numbered
// parts run from 2 and its duration is similar; a tail all names share
// (-1-uncensored, -2-uncensored) is stripped to find the markers; FC2
// collections may lack parts but must mark each one.
func OrderParts(files []PartFile) []int {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	if ordered := orderedByMarkers(files, names); ordered != nil {
		return ordered
	}
	if stripped := namesWithoutSharedTail(names); stripped != nil {
		if ordered := orderedByMarkers(files, stripped); ordered != nil {
			return ordered
		}
	}
	return fc2BonusCollection(files)
}

func barePlausible(bare PartFile, parts []PartFile) bool {
	if bare.Duration <= 0 {
		return false
	}
	lo, hi := parts[0].Duration, parts[0].Duration
	for _, p := range parts {
		if p.Duration <= 0 {
			return false
		}
		lo, hi = min(lo, p.Duration), max(hi, p.Duration)
	}
	return lo/partDurationSpread <= bare.Duration && bare.Duration <= hi*partDurationSpread
}

// namesWithoutSharedTail strips the tail every name shares, from a
// separator on, so the part markers come back before the extension; nil
// when there is none.
func namesWithoutSharedTail(names []string) []string {
	stems := make([]string, len(names))
	for i, name := range names {
		stems[i], _, _ = rpartition(name)
	}
	if len(stems) < 2 || slices.Contains(stems, "") {
		return nil
	}
	common := stems[0]
	for _, stem := range stems[1:] {
		for common != "" && !strings.HasSuffix(stem, common) {
			_, size := utf8.DecodeRuneInString(common)
			common = common[size:]
		}
	}
	separator := rePartTailStarter.Search(common)
	if !separator.ok() {
		return nil
	}
	tail := common[separator.start():]
	stripped := make([]string, len(names))
	for i, name := range names {
		stem, dot, ext := rpartition(name)
		head := stem[:len(stem)-len(tail)]
		if head == "" {
			return nil
		}
		stripped[i] = head + dot + ext
	}
	return stripped
}

// rpartition is Python's str.rpartition(".").
func rpartition(name string) (head, dot, tail string) {
	i := strings.LastIndex(name, ".")
	if i < 0 {
		return "", "", name
	}
	return name[:i], ".", name[i+1:]
}

// FC2PartLabel returns an FC2 collection file's explicit part: "main",
// a number ("2"), a bonus ("bonus-1"), or "" when the name does not carry
// code's number.
func FC2PartLabel(name, code string) string {
	canonical := Normalize(code)
	m := reFC2Collection.Match(name)
	if !strings.HasPrefix(canonical, "FC2-PPV-") || !m.ok() || "FC2-PPV-"+m.group(1) != canonical {
		return ""
	}
	tail := m.group(2)
	if tail == "" {
		return fc2MainPart
	}
	if bonus := reBonusPart.Full(tail); bonus.ok() {
		n := "1"
		if bonus.group(1) != "" {
			n = number(bonus.group(1))
		}
		return fc2BonusPrefix + n
	}
	if numbered := reNumberedPart.Full(tail); numbered.ok() {
		return number(numbered.group(1))
	}
	return ""
}

func fc2BonusCollection(files []PartFile) []int {
	if len(files) < 2 {
		return nil
	}
	labels := make([]string, len(files))
	codes := map[string]bool{}
	bonus, main, numbered := false, false, false
	for i, f := range files {
		labels[i] = FC2PartLabel(f.Name, f.Code)
		if labels[i] == "" || slices.Contains(labels[:i], labels[i]) {
			return nil
		}
		codes[Normalize(f.Code)] = true
		bonus = bonus || strings.HasPrefix(labels[i], fc2BonusPrefix)
		main = main || labels[i] == fc2MainPart
		numbered = numbered || isDigits(labels[i])
	}
	if len(codes) != 1 || !bonus || (main && numbered) {
		return nil // a main part beside numbered parts may be a full version and its cuts
	}
	key := func(label string) (int, int) {
		if n, ok := strings.CutPrefix(label, fc2BonusPrefix); ok {
			return 1, smallInt(n)
		}
		if isDigits(label) {
			return 0, smallInt(label)
		}
		return 0, -1
	}
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		ga, na := key(labels[order[a]])
		gb, nb := key(labels[order[b]])
		return ga < gb || (ga == gb && na < nb)
	})
	return order
}

func orderedByMarkers(files []PartFile, names []string) []int {
	if len(files) < 2 {
		return nil
	}
	bare := -1
	var numbered []int
	var markers []string
	for i, name := range names {
		marker := PartMarker(name)
		if marker == "" {
			if bare >= 0 {
				return nil
			}
			bare = i
			continue
		}
		if slices.Contains(markers, marker) {
			return nil
		}
		numbered = append(numbered, i)
		markers = append(markers, marker)
	}
	numeric, alphabetic := true, true
	for _, m := range markers {
		numeric = numeric && isDigits(m)
		alphabetic = alphabetic && len(m) == 1 && m[0] >= 'a' && m[0] <= 'z'
	}
	if !numeric && !alphabetic {
		return nil
	}
	positions := make([]int, len(markers))
	for i, m := range markers {
		if numeric {
			positions[i] = smallInt(m)
		} else {
			positions[i] = int(m[0]-'a') + 1
		}
	}
	type part struct{ position, index int }
	ordered := make([]part, len(numbered))
	for i := range numbered {
		ordered[i] = part{positions[i], numbered[i]}
	}
	sortedPositions := slices.Sorted(slices.Values(positions))
	if bare >= 0 {
		if !numeric || !runsFrom(sortedPositions, 2) {
			return nil
		}
		parts := make([]PartFile, len(numbered))
		for i, n := range numbered {
			parts[i] = files[n]
		}
		if !barePlausible(files[bare], parts) {
			return nil
		}
		ordered = append(ordered, part{1, bare})
	} else if !runsFrom(sortedPositions, 1) {
		// FC2 collections may lack parts; the numbered files must say so.
		if !numeric || !explicitFC2Collection(files, names, positions) {
			return nil
		}
	}
	sort.SliceStable(ordered, func(a, b int) bool { return ordered[a].position < ordered[b].position })
	out := make([]int, len(ordered))
	for i, p := range ordered {
		out[i] = p.index
	}
	return out
}

func runsFrom(sorted []int, first int) bool {
	for i, p := range sorted {
		if p != first+i {
			return false
		}
	}
	return true
}

func explicitFC2Collection(files []PartFile, names []string, positions []int) bool {
	code := Normalize(files[0].Code)
	for _, f := range files[1:] {
		if Normalize(f.Code) != code {
			return false
		}
	}
	if !strings.HasPrefix(code, "FC2-PPV-") {
		return false
	}
	seen := map[int]bool{}
	for _, p := range positions {
		if seen[p] {
			return false
		}
		seen[p] = true
	}
	for _, name := range names {
		m := rePartMarker.Search(name)
		if !m.ok() {
			m = reCircledPart.Search(name)
		}
		if !m.ok() || Normalize(name[:m.start()]) != code {
			return false
		}
	}
	return true
}
