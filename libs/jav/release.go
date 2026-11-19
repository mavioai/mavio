// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/feeds.py
// (scan_code) and the matching of https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/src/peach/resource_search.py
// (candidate)

package jav

// reToken splits a title into tokens at spaces, brackets and list
// punctuation.
var reToken = compile(`[^\s\[\]()（）【】{}、,，/|_+]+`, false)

// scanCode finds the code in a text: the whole text first, then token by
// token, the first code found deciding. product keeps trailing letters.
func scanCode(text string, product bool) string {
	if text == "" {
		return ""
	}
	parse := textCode
	if product {
		parse = productCode
	}
	if whole := parse(text); whole != "" {
		return whole
	}
	for _, token := range reToken.FindAll(text) {
		if found := parse(token); found != "" {
			return found
		}
	}
	return ""
}

// MatchesRelease reports whether a release title names the work of c,
// read either as a file name or as a product ID.
func MatchesRelease(title string, c Code) bool { return matchesRelease(title, c.Display) }

func matchesRelease(title, code string) bool {
	return SameRelease(scanCode(title, false), code) || SameRelease(scanCode(title, true), code)
}
