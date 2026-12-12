package subtitle

import "strings"

// CreditPrefix begins the cue that SubRip translations made with
// Bazarr's add_translator_info, and by earlier Mavio servers, put before
// their first to credit their translator: "# Subtitles translated with
// <translator> # ".
const CreditPrefix = "# Subtitles translated with "

// IsCredit reports whether a cue credits a translator (CreditPrefix).
func IsCredit(c Cue) bool {
	return strings.HasPrefix(strings.TrimSpace(PlainText(c.Text)), CreditPrefix)
}

// WithoutCredit returns cues without a first cue crediting a translator,
// numbered again; cues themselves when there is none.
func WithoutCredit(cues []Cue) []Cue {
	if len(cues) == 0 || !IsCredit(cues[0]) {
		return cues
	}
	out := make([]Cue, len(cues)-1)
	copy(out, cues[1:])
	for i := range out {
		out[i].Index = i + 1
	}
	return out
}
