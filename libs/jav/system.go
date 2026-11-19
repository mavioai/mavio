// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/metadata_routes.py
// (classify, _censored_or_other, MGS_AMATEUR_PREFIXES), with OTHER_SYSTEM_MARKS from
// https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/content_words.py

package jav

import (
	"strings"

	"github.com/mavioai/mavio/libs/core"
)

// otherSystemMarks in a path mark a system no JAV source covers
// (Chinese productions, influencers).
var otherSystemMarks = []string{"国产", "國產", "网红", "網紅", "兔子先生", "麻豆"}

// westernSlug is a Western site's file name: two or more Latin words
// joined by - or _ before the code (wankzvr-elena-koshka-GFE-180).
const westernSlug = `(?<![a-z])(?:[a-z]{2,}[-_]){2,}`

var (
	// reMGSAmateur are MGStage's amateur labels without digit prefixes.
	reMGSAmateur = compile(`^(?:SIRO|STP|STN)-?\d+$`, true)
	reFC2Short   = compile(`^FC-\d{5,}$`, true)
	reCodeParts  = compile(`^([A-Z]+)-?0*(\d+)$`, false)
)

// Evidence is what is known locally about a code's work: the paths and
// file names it was found under, the makers recorded for it.
type Evidence struct {
	Paths  []string
	Makers []string
}

// Classify returns the system of a code from its shape and the local
// evidence, and None for codes of systems JAV does not cover: Chinese
// productions, Western sites, or no code. A censored-shaped code is
// amateur when the evidence writes it with a three-digit prefix, and
// unsure when the evidence has its letters but never the code, a file
// name misread.
func Classify(c Code, ev Evidence) core.JAVSystem {
	return classify(c.Display, append(append([]string(nil), ev.Paths...), ev.Makers...)...)
}

func classify(code string, hints ...string) core.JAVSystem {
	value := strip(code)
	switch {
	case value == "":
		return core.JAVSystemNone
	case IsKoreanMIB(value):
		return core.JAVSystemMIB
	case strings.HasPrefix(strings.ToUpper(value), "FC2") || reFC2Short.Match(value).ok():
		return core.JAVSystemFC2
	case IsUncensoredCode(value) || isUncensoredLabelCode(value):
		return core.JAVSystemUncensored
	case isAmateurCode(value) || reMGSAmateur.Match(strings.ToUpper(value)).ok():
		return core.JAVSystemAmateur
	}
	var given []string
	for _, hint := range hints {
		if hint != "" {
			given = append(given, hint)
		}
	}
	return censoredOrOther(strings.ToUpper(value), given)
}

func censoredOrOther(value string, hints []string) core.JAVSystem {
	parts := reCodeParts.Match(value)
	if !parts.ok() || len(hints) == 0 {
		return core.JAVSystemCensored
	}
	letters, serial := parts.group(1), number(parts.group(2))
	text := strings.Join(hints, "\n")
	// The hyphen matters: DMM's content IDs also begin with three digits.
	if compileSearch(`(?<![A-Z0-9])\d{3}`+letters+`-0*`+serial+`(?!\d)`, true).Search(text).ok() {
		return core.JAVSystemAmateur
	}
	for _, mark := range otherSystemMarks {
		if strings.Contains(text, mark) {
			return core.JAVSystemNone
		}
	}
	written := `(?<![A-Z])` + letters + `[-_ ]?0*` + serial + `(?!\d)(?:[A-Z]{0,3})(?![A-Z])`
	if compileSearch(westernSlug+written, true).Search(text).ok() {
		return core.JAVSystemNone
	}
	if compileSearch(written, true).Search(text).ok() {
		return core.JAVSystemCensored
	}
	if compileSearch(`(?<![A-Z])`+letters, true).Search(text).ok() {
		return core.JAVSystemUnsure
	}
	return core.JAVSystemCensored
}
