// What of an answer's text the voice speaks: its emoji and pictographs are
// left out, since no TTS service pronounces them, and a sentence of nothing
// else is not sent at all.

package main

import (
	"regexp"
	"strings"
)

var (
	emojiPattern = regexp.MustCompile(
		"[#*0-9]\ufe0f?\u20e3" + // keycaps
			"|[" +
			"\U0001f000-\U0001faff" + // pictographs, emoticons, flags, skin tones
			"\u2300-\u23ff" + // technical symbols
			"\u2600-\u27bf" + // symbols and dingbats
			"\u2b00-\u2bff" + // stars and arrows
			"\ufe0e\ufe0f\u200d" + // presentation selectors and joiners
			"\U000e0020-\U000e007f" + // tags of subdivision flags
			"]+",
	)
	multiSpacePattern = regexp.MustCompile(`[ \t]{2,}`)
)

// spokenText returns text with its emoji left out; spaces they leave doubled
// are joined, and nothing but whitespace remains of a text of emoji only.
func spokenText(text string) string {
	if !emojiPattern.MatchString(text) {
		return text
	}
	cleaned := emojiPattern.ReplaceAllString(text, "")
	cleaned = multiSpacePattern.ReplaceAllString(cleaned, " ")
	if strings.TrimSpace(cleaned) == "" {
		return ""
	}
	return cleaned
}
