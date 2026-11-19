package source

import (
	"bytes"
	"html"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
)

// ParseHTML parses a page's HTML.
func ParseHTML(body []byte) (*xhtml.Node, error) { return xhtml.Parse(bytes.NewReader(body)) }

// FindAll returns the nodes under n that match, in document order.
func FindAll(n *xhtml.Node, match func(*xhtml.Node) bool) []*xhtml.Node {
	var out []*xhtml.Node
	for d := range n.Descendants() {
		if match(d) {
			out = append(out, d)
		}
	}
	return out
}

// Find returns the first node under n that matches, nil when none does.
func Find(n *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	for d := range n.Descendants() {
		if match(d) {
			return d
		}
	}
	return nil
}

// Element matches elements of the tag that have every class of classes.
func Element(tag string, classes ...string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || n.Data != tag {
			return false
		}
		have := strings.Fields(Attr(n, "class"))
		for _, c := range classes {
			found := false
			for _, h := range have {
				found = found || h == c
			}
			if !found {
				return false
			}
		}
		return true
	}
}

// Attr returns an attribute of n.
func Attr(n *xhtml.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// Text returns the text under n, its white space collapsed.
func Text(n *xhtml.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == xhtml.TextNode {
			b.WriteString(d.Data)
			b.WriteByte(' ')
		}
	}
	if n.Type == xhtml.TextNode {
		b.WriteString(n.Data)
	}
	return Clean(b.String())
}

var tags = regexp.MustCompile(`<[^>]*>`)

// StripTags returns HTML's text: its tags removed, its entities unescaped
// and its white space collapsed, as Peach's clean.
func StripTags(s string) string { return Clean(html.UnescapeString(tags.ReplaceAllString(s, " "))) }
