package core

import "slices"

// JAVSystem is the publishing system a JAV code belongs to, deciding which
// sources are asked for its metadata.
type JAVSystem string

// JAV systems.
const (
	JAVSystemNone       JAVSystem = ""
	JAVSystemCensored   JAVSystem = "censored"
	JAVSystemAmateur    JAVSystem = "amateur"
	JAVSystemUncensored JAVSystem = "uncensored"
	JAVSystemFC2        JAVSystem = "fc2"
	JAVSystemMIB        JAVSystem = "mib"
	// JAVSystemUnsure is a name shaped like a code with too little
	// evidence of its system.
	JAVSystemUnsure JAVSystem = "unsure"
)

// JAVSystems lists every JAV system.
var JAVSystems = []JAVSystem{JAVSystemCensored, JAVSystemAmateur, JAVSystemUncensored, JAVSystemFC2, JAVSystemMIB, JAVSystemUnsure}

// Valid reports whether s is empty or a known JAV system.
func (s JAVSystem) Valid() bool { return s == JAVSystemNone || slices.Contains(JAVSystems, s) }

// AdultRating is the ParentalRating score of adult content, which the
// store derives for every item of an adult library.
const AdultRating = 1000
