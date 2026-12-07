package jav

import "github.com/mavioai/mavio/libs/core"

// Code is a JAV code.
type Code struct {
	// Display is the canonical display form: SSIS-001, 300MIUM-1239,
	// FC2-PPV-1234567, 092415_001, n1234.
	Display string
	// Key is the code key, the work's identity: two codes name the same
	// work when their keys are equal.
	Key string
	// System is a first guess from the shape alone; Classify refines it
	// with local evidence.
	System core.JAVSystem
}

// IsZero reports whether c is no code.
func (c Code) IsZero() bool { return c.Display == "" }

// Hints are what a name says besides its code.
type Hints struct {
	// Variant is the edition the name marks: Chinese hard subtitles
	// (zh-Hans), an uncensored leak or crack.
	Variant core.Variant
	// Part is the trailing part marker as written, lowercase ("1", "02",
	// "b"), or "".
	Part string
	// FC2Part is an FC2 collection file's explicit part ("main", "2",
	// "bonus-1"), or "".
	FC2Part string
}

func newCode(display string) Code {
	return Code{Display: display, Key: Identity(display), System: classify(display)}
}

// Parse reads a code written as one (from an NFO, a source, an
// administrator), normalized.
func Parse(code string) (Code, bool) {
	display := Normalize(code)
	if !IsCode(display) {
		return Code{}, false
	}
	return newCode(display), true
}

// FromFilename reads the code of a file name, with its hints.
func FromFilename(name string) (Code, Hints, bool) {
	display := filenameCode(name)
	if display == "" {
		return Code{}, Hints{}, false
	}
	c := newCode(display)
	return c, Hints{Variant: Variant(name, c), Part: PartMarker(name), FC2Part: FC2PartLabel(name, display)}, true
}

// FromRelease reads the code of a release title, the whole title first and
// then token by token, with the variant the title marks. A title the
// tokens do not give, a code followed by words it does not know
// (SSIS-338-4K-LTX, SSIS-338-AI, SSIS-338三上悠亞), is read as a file name
// when the code stands apart from other letters and digits.
func FromRelease(title string) (Code, Hints, bool) {
	display := scanCode(title, false)
	if display == "" {
		display = standingCode(title)
	}
	if display == "" {
		return Code{}, Hints{}, false
	}
	c := newCode(display)
	return c, Hints{Variant: Variant(title, c)}, true
}

// standingCode reads title's code as a file name's, if no letter or digit
// is written against it (not FOOABC-1234 or ABC-1234BAR), or "".
func standingCode(title string) string {
	display := filenameCode(title)
	pattern := codePattern(display)
	if pattern == "" || !compileSearch(`(?:^|[^A-Z0-9])`+pattern+`(?:[^A-Z0-9]|$)`, true).Search(title).ok() {
		return ""
	}
	return display
}

// FromProduct reads a site's product ID: a DMM cid (1sdjs00304v is
// SDJS-304) or a maker's code with its trailing letters.
func FromProduct(id string) (Code, bool) {
	text := strip(id)
	var display string
	if reCIDShape.Full(text).ok() {
		display = codeFromCID(text)
	} else {
		display = scanCode(text, true)
	}
	if display == "" {
		return Code{}, false
	}
	return newCode(display), true
}

// QueryVariants returns the forms c is searched by, its display form
// first; a label's other prefixed or bare form follows. They are search
// terms: what a source returns must still match c.
func QueryVariants(c Code) []string { return queryVariants(c.Display) }

// Variant reads the edition a name marks beside c. sources are the names
// the file came by (a torrent's, a download task's): they add Chinese
// subtitles, and the uncensored kind when the name says none or only a
// generic -U.
func Variant(name string, c Code, sources ...string) core.Variant {
	var v core.Variant
	for _, badge := range editionBadges(name, c.Display, sources...) {
		switch badge {
		case badgeChineseSubtitles:
			v.HardSubLanguage = "zh-Hans"
		case badgeCrack:
			v.Uncensored = core.UncensoredCrack
		case badgeLeak:
			v.Uncensored = core.UncensoredLeak
		}
	}
	return v
}
