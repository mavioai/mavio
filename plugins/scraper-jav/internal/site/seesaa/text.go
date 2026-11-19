package seesaa

import (
	"bytes"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/japanese"
)

// metaCharset is a page's own charset declaration, in either form of
// <meta>, matched on the bytes as Peach's body_text does.
var metaCharset = regexp.MustCompile(`(?i)<meta[^>]+charset\s*=\s*["']?\s*([\w.:-]+)`)

// metaSniff is how much of a page its charset declaration is looked for in.
const metaSniff = 4096

// Decode returns a page's text: in the charset the page declares, else in
// EUC-JP, the wiki's historical encoding, as Peach's body_text. A charset
// that does not decode the page is passed over; when none does, EUC-JP
// with replacement characters.
func Decode(body []byte) string {
	var names []string
	if m := metaCharset.FindSubmatch(body[:min(len(body), metaSniff)]); m != nil {
		names = append(names, string(m[1]))
	}
	names = append(names, "euc-jp")
	for _, name := range names {
		if s, ok := decodeStrict(body, name); ok {
			return s
		}
	}
	s, _ := japanese.EUCJP.NewDecoder().Bytes(body)
	return string(s)
}

// decodeStrict decodes body in the charset, failing when the charset is
// unknown or the body is not valid in it.
func decodeStrict(body []byte, name string) (string, bool) {
	enc, err := htmlindex.Get(name)
	if err != nil {
		return "", false
	}
	if canonical, _ := htmlindex.Name(enc); canonical == "utf-8" {
		return string(body), utf8.Valid(body)
	}
	out, err := enc.NewDecoder().Bytes(body)
	if err != nil {
		return "", false
	}
	// x/text replaces what it cannot decode instead of failing.
	if bytes.ContainsRune(out, utf8.RuneError) && !bytes.ContainsRune(body, utf8.RuneError) {
		return "", false
	}
	return string(out), true
}

// parse parses a page of the wiki.
func parse(body []byte) (*html.Node, error) {
	return html.Parse(strings.NewReader(Decode(body)))
}

// hasClass reports whether n is an element with the class.
func hasClass(n *html.Node, class string) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func isElement(n *html.Node, tags ...string) bool {
	if n.Type != html.ElementNode {
		return false
	}
	for _, t := range tags {
		if n.Data == t {
			return true
		}
	}
	return false
}

func classed(class string) func(*html.Node) bool {
	return func(n *html.Node) bool { return hasClass(n, class) }
}

// userArea is the page's `#page-body .user-area`, nil when it has none.
func userArea(doc *html.Node) *html.Node {
	for d := range doc.Descendants() {
		if d.Type != html.ElementNode || !hasClass(d, "user-area") {
			continue
		}
		for p := d.Parent; p != nil; p = p.Parent {
			if attr(p, "id") == "page-body" {
				return d
			}
		}
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// textNodes yields the text of n's text nodes in document order, as
// BeautifulSoup's strings: script and style contents are not text.
func textNodes(n *html.Node, skip func(*html.Node) bool, yield func(string)) {
	if skip != nil && skip(n) {
		return
	}
	switch {
	case n.Type == html.TextNode:
		yield(n.Data)
		return
	case isElement(n, "script", "style", "template"):
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		textNodes(c, skip, yield)
	}
}

// rawText is BeautifulSoup's get_text() of the nodes: their text joined
// as it is, the subtrees skip matches left out.
func rawText(nodes []*html.Node, skip func(*html.Node) bool) string {
	var b strings.Builder
	for _, n := range nodes {
		textNodes(n, skip, func(s string) { b.WriteString(s) })
	}
	return b.String()
}

// getText is BeautifulSoup's get_text(sep, strip=True): every piece of
// text stripped, the empty ones dropped, joined with sep.
func getText(n *html.Node, sep string) string {
	if n == nil {
		return ""
	}
	var parts []string
	textNodes(n, nil, func(s string) {
		if s = pyStrip(s); s != "" {
			parts = append(parts, s)
		}
	})
	return strings.Join(parts, sep)
}

// pyStrip is Python's str.strip.
func pyStrip(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }
