package seesaa

import (
	"regexp"
	"strings"
)

var (
	// nameSplit separates names in a name field; & joins two stage names
	// of one channel.
	nameSplit = regexp.MustCompile(`[／/、,，&＆]`)
	// annotation is a reading or note after a name: 美雲そら（みくもそら）,
	// 雫つむぎ(FC2), 美雲そら【旧名】.
	annotation   = regexp.MustCompile(`[（(【][^（()）【】]*[）)】]`)
	katakanaOnly = regexp.MustCompile(`^[゠-ヿ]+$`)
)

// SplitNames splits a name field into its writings, readings and notes
// removed, as Peach's split_names. The separators are ・, ／, 、 and &; a
// ・ between two runs of katakana is part of a foreign name (キラ・クィーン)
// and kept. A note is a boundary too: the site may write no separator
// after a reading.
func SplitNames(value string) []string {
	var names []string
	for _, chunk := range nameSplit.Split(annotation.ReplaceAllString(value, "/"), -1) {
		var merged []string
		for _, piece := range strings.Split(chunk, "・") {
			piece = pyStrip(piece)
			switch {
			case len(merged) > 0 && katakanaOnly.MatchString(piece) && katakanaOnly.MatchString(merged[len(merged)-1]):
				merged[len(merged)-1] += "・" + piece
			case piece != "":
				merged = append(merged, piece)
			}
		}
		names = append(names, merged...)
	}
	return names
}
