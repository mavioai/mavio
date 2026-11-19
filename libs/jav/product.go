// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/sources/dmm.py
// (code_from_cid) and https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/jav_editions.py
// (bonus_cid)

package jav

import "strings"

var (
	// reCID is DMM's content ID: a catalogue's digits or h_ label, the
	// letters, the serial, trailing letters.
	reCID      = compile(`^(?:h_\d+|\d+)?([a-z]+)(\d+)([a-z]*)$`, false)
	reBonusCID = compile(`(?:h_\d+|\d+)?[a-z]+\d+v`, false)
	// reCIDShape is an ID written as a cid: lowercase, digits after the
	// letters. Any other product ID is a maker's code.
	reCIDShape = compile(`^(?:h_\d+|\d+)?[a-z]+\d+[a-z]*$`, false)
)

// codeFromCID reads a DMM content ID. Its digit head belongs to the
// catalogue; trailing letters stay, except SOD's v of a special edition
// (1sdjs00304v), which joins the regular work.
func codeFromCID(value string) string {
	m := reCID.Full(strings.ToLower(value))
	if !m.ok() {
		return ""
	}
	suffix := m.group(3)
	if suffix == "v" {
		suffix = ""
	}
	return Normalize(m.group(1) + "-" + m.group(2) + suffix)
}

// IsBonusCID reports whether a DMM content ID is a special edition's
// (a v after the serial): the regular edition with bonus footage.
func IsBonusCID(cid string) bool { return reBonusCID.Full(strings.ToLower(cid)).ok() }
