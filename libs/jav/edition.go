// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/catalog_rules.py
// (is_uncensored_code, is_uncensored_label_code, is_uncensored_release,
// jav_edition_badges without tags, _censored_release, _edition_evidence)

package jav

import "slices"

// Edition badges, Peach's edition ids.
const (
	badgeChineseSubtitles = "chinese-subtitles"
	badgeUncensored       = "uncensored"
	badgeLeak             = "uncensored-leak"
	badgeCrack            = "uncensored-crack"
)

// uncensoredEditions are ordered by how specific they are.
var uncensoredEditions = []string{badgeCrack, badgeLeak, badgeUncensored}

// gluedEdition is an edition mark written against the code (PPPD-937CH).
const gluedEdition = `(?:CH|C|SUB|UC|U)`

const markStart, markEnd = `(?:^|[-_.\s\[])`, `(?:$|[-_.\s\]])`

var (
	// uncensoredCodeShapes are the uncensored makers' own numbering.
	uncensoredCodeShapes = []*rx{reCodeDate, reKirariCode, compile(`^HEYZO-\d{2,5}$`, true), reTokyoHotBody}
	// reUncensoredLabel are labels shaped like censored codes whose makers
	// publish only uncensored works.
	reUncensoredLabel = compile(`^(?:SMBD|SMD|SMDV|S2M|S2MBD|SKY|SKYHD|CWP|CWPBD|DRG|DRGBD|LAF|LAFBD)-\d{2,5}$`, true)
	reUncensoredSite  = compile(`(?i)(?<![A-Z0-9])(?:`+
		`carib(?:bean(?:com)?(?:pr)?)?|1pon(?:do)?|10mu(?:sume)?|heyzo|`+
		`pacopacomama|paco|muramura|`+tokyoHotSiteToken+
		`)(?![A-Z0-9])`, false)
	reCensoredRelease = compile(`^(?:\d{3})?[A-Z]{2,8}-\d{2,5}$`, false)
	reCrackedCU       = compile(`(?:^|[-_.\s\[])c[-_.\s]u(?=$|[-_.\s\]])`, true)
	reCrackedText     = compile(`无码\s*破解|無碼\s*破解|AI\s*去码|`+markStart+`破解`+markEnd, true)
	reCrackedSuffix   = compile(markStart+`(?:ltx|umr)`+markEnd, true)
	reLeakedSuffix    = compile(markStart+`(?:流出|无码流出|無碼流出|leak|leaked)`+markEnd, true)
	reMarkedSuffix    = compile(markStart+`(?:uc|un|u|uncen(?:sored)?|uncensored|无码|無碼)`+markEnd, true)
	reSubtitledSuffix = compile(markStart+`(?:c|ch|sub|中字|中文字幕)`+markEnd, true)
)

// IsUncensoredCode reports whether code has the shape of an uncensored
// maker's numbering: a date code, KIRARI, HEYZO, Tokyo-Hot.
func IsUncensoredCode(code string) bool {
	value := strip(code)
	for _, shape := range uncensoredCodeShapes {
		if shape.Full(value).ok() {
			return true
		}
	}
	return false
}

func isUncensoredLabelCode(code string) bool { return reUncensoredLabel.Full(strip(code)).ok() }

func isUncensoredRelease(name, code string) bool {
	return IsUncensoredCode(code) || isUncensoredLabelCode(code) || reUncensoredSite.Search(name).ok()
}

func censoredRelease(code string) bool {
	value := Normalize(code)
	return reCensoredRelease.Full(value).ok() && !isUncensoredLabelCode(value)
}

type editionEvidence struct {
	subtitled bool
	kind      string
	generic   bool // kind rests only on a generic uncensored mark
}

// editionBadges reads the editions a file name gives beside its code. The
// names of where the file came from (a torrent's, a download task's) add
// Chinese subtitles, and the uncensored kind when the file says nothing or
// only a generic -U.
func editionBadges(name, code string, sources ...string) []string {
	own := edition(name, code)
	subtitled, kind := own.subtitled, own.kind
	var explicit, fallback []string
	for _, source := range sources {
		ev := edition(source, code)
		subtitled = subtitled || ev.subtitled
		if ev.kind != "" {
			fallback = append(fallback, ev.kind)
			if !ev.generic {
				explicit = append(explicit, ev.kind)
			}
		}
	}
	if kind == "" || own.generic {
		candidates := explicit
		if len(candidates) == 0 && kind == "" {
			candidates = fallback
		}
		for _, preferred := range uncensoredEditions {
			if slices.Contains(candidates, preferred) {
				kind = preferred
				break
			}
		}
	}
	var badges []string
	if subtitled {
		badges = append(badges, badgeChineseSubtitles)
	}
	if kind != "" {
		badges = append(badges, kind)
	}
	return badges
}

// edition reads one name's evidence of its edition. Uncensored makers'
// works are uncensored whatever the name says; an explicit crack (破解,
// -LTX, -UMR, -C-U) or leak (流出, leak) says which; a generic -U is a
// crack of a censored maker's code and uncensored otherwise.
func edition(name, code string) editionEvidence {
	text := reMediaExtension.Sub(name, "", 0)
	suffix := ""
	if pattern := codePattern(code); pattern != "" {
		after := compileSearch(`(?:^|[^A-Z0-9])`+pattern+`((?:`+gluedEdition+`)?(?:[^A-Z0-9].*)?)$`, true).Search(text)
		suffix = after.group(1)
	}
	cracked := reCrackedText.Search(text).ok() || reCrackedSuffix.Search(suffix).ok() || reCrackedCU.Search(suffix).ok()
	suffix = reCrackedCU.Sub(suffix, "", 0)
	leaked := reLeakedSuffix.Search(suffix).ok()
	marked := reMarkedSuffix.Search(suffix).ok()
	subtitled := reSubtitledSuffix.Search(suffix).ok()
	switch {
	case isUncensoredRelease(name, code):
		return editionEvidence{subtitled, badgeUncensored, false}
	case cracked:
		return editionEvidence{subtitled, badgeCrack, false}
	case leaked:
		return editionEvidence{subtitled, badgeLeak, false}
	case marked && censoredRelease(code):
		return editionEvidence{subtitled, badgeCrack, true}
	case marked:
		return editionEvidence{subtitled, badgeUncensored, true}
	}
	return editionEvidence{subtitled: subtitled}
}
