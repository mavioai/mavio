// Package javarchive reads JavArchive, the FC2 chain's last resort for works
// FC2 took down. A work's address (/926949-FC2-PPV-4137487-<title>-pn.html)
// cannot be built, so /search?q=<code> is asked first. The same product is
// often posted several times, each repost with its own title and pictures,
// so every hit is read and becomes its own record.
//
// Ported from Peach's sources/javarchive.py.
package javarchive

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration; its reposted covers are on
// javstore.net.
var Config = source.Config{Name: "javarchive", Label: "JavArchive", BaseURL: "https://javarchive.com", Stage: source.StageCommunity, PageLimit: fc2PageLimit}

var (
	link    = regexp.MustCompile(`href="(/\d+-[^"]+\.html)"`)
	preview = regexp.MustCompile(`(?i)_s\.(?:jpe?g|png)$`)
	// The body block's rows: 标签, 日期 and 时长.
	rowGenres  = regexp.MustCompile(`标签\s*[:：]\s*([^<]*)`)
	rowRelease = regexp.MustCompile(`日期\s*[:：]\s*(\d{4})/(\d{2})/(\d{2})`)
	rowRuntime = regexp.MustCompile(`时长\s*[:：]\s*([\d:]+)`)
	bar        = regexp.MustCompile(`[｜|]`)
)

// Site is JavArchive.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

func searchURL(code string) string {
	if id := videoID(code); id != "" {
		return Config.BaseURL + "/search?q=" + url.QueryEscape(canonicalCode(id))
	}
	return ""
}

// hasNumber reports whether s holds the number between non-digits:
// 4137487 is not 41374870.
func hasNumber(s, number string) bool {
	for i := 0; ; {
		j := strings.Index(s[i:], number)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(number)
		if (start == 0 || !isDigit(s[start-1])) && (end == len(s) || !isDigit(s[end])) {
			return true
		}
		i = start + 1
	}
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// links are the search page's addresses that carry the code's number, in
// the site's order.
func links(text, code string) []string {
	wanted := videoID(code)
	if wanted == "" {
		return nil
	}
	var found []string
	for _, m := range link.FindAllStringSubmatch(text, -1) {
		decoded, err := url.PathUnescape(m[1])
		if err != nil {
			decoded = m[1]
		}
		if hasNumber(decoded, wanted) {
			found = append(found, m[1])
		}
	}
	return source.Dedupe(found)
}

// workURL is a site address's page, its title encoded once.
func workURL(l string) string {
	var b strings.Builder
	for i := 0; i < len(l); i++ {
		c := l[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || isDigit(c) || strings.IndexByte("_.-~/%", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return Config.BaseURL + b.String()
}

func missing() *source.Failure {
	return source.Fail(source.ReasonNotFound, "JavArchive does not list the product")
}

// Query implements source.Source: a record of every hit; a hit that is 404
// or another work's is skipped.
func (Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	search := searchURL(code)
	if search == "" {
		return nil, unrecognised()
	}
	page, err := ss.Get(ctx, Config, search, nil)
	if err != nil {
		return nil, err
	}
	var found []source.Record
	for _, l := range links(page.Text(), code) {
		p, err := ss.Get(ctx, Config, workURL(l), nil)
		if err == nil {
			var r source.Record
			if r, err = parse(p, code); err == nil {
				found = append(found, r)
				continue
			}
		}
		if f, ok := errors.AsType[*source.Failure](err); ok && f.Reason == source.ReasonNotFound {
			continue
		}
		return nil, err
	}
	if len(found) == 0 {
		return nil, missing()
	}
	return found, nil
}

func parse(page *source.Page, code string) (source.Record, error) {
	wanted := videoID(code)
	if wanted == "" {
		return source.Record{}, unrecognised()
	}
	doc, err := source.ParseHTML(page.Body)
	if err != nil {
		return source.Record{}, source.Fail(source.ReasonParse, "unreadable page")
	}
	heading := source.Find(doc, source.Element("h1"))
	title := source.Text(heading)
	if title == "" || !hasNumber(title, wanted) {
		return source.Record{}, missing()
	}
	sourceURL := ""
	if a := source.Find(heading, func(n *xhtml.Node) bool { return source.Element("a")(n) && hasAttr(n, "href") }); a != nil {
		sourceURL = join(source.Attr(a, "href"))
	}
	// The covers' two slots, the first one first; a stitched preview is not
	// a cover.
	var covers []string
	slots := []func(*xhtml.Node) bool{
		func(n *xhtml.Node) bool {
			return source.Element("img")(n) && hasAttr(n, "src") && within(n, source.Element("div", "fisrst_sc"))
		},
		func(n *xhtml.Node) bool {
			return source.Element("img")(n) && hasAttr(n, "src") && source.Attr(n, "itemprop") == "image"
		},
	}
	for _, slot := range slots {
		for _, img := range source.FindAll(doc, slot) {
			if u := strings.TrimSpace(source.Attr(img, "src")); u != "" && !preview.MatchString(u) {
				covers = append(covers, u)
			}
		}
	}
	tags, release, runtime := rows(doc)
	return fc2Record(wanted, sourceURL, stripCode(title, wanted), release, runtimeMinutes(runtime), "", tags, covers), nil
}

// rows reads the body block only: the head's description holds a truncated
// copy of the same words.
func rows(doc *xhtml.Node) (tags []string, release, runtime string) {
	block := source.Find(doc, source.Element("div", "news"))
	if block == nil {
		return nil, "", ""
	}
	var b strings.Builder
	if err := xhtml.Render(&b, block); err != nil {
		return nil, "", ""
	}
	text := b.String()
	if m := rowGenres.FindStringSubmatch(text); m != nil {
		for _, name := range bar.Split(m[1], -1) {
			// An empty row is written --.
			if name = strings.TrimSpace(name); name != "" && name != "--" {
				tags = append(tags, name)
			}
		}
	}
	if m := rowRelease.FindStringSubmatch(text); m != nil {
		release = m[1] + "-" + m[2] + "-" + m[3]
	}
	if m := rowRuntime.FindStringSubmatch(text); m != nil {
		runtime = m[1]
	}
	return source.Dedupe(tags), release, runtime
}

func within(n *xhtml.Node, match func(*xhtml.Node) bool) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if match(p) {
			return true
		}
	}
	return false
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

// join resolves a page's link against the site, keeping its writing.
func join(href string) string {
	switch {
	case strings.HasPrefix(href, "http://"), strings.HasPrefix(href, "https://"):
		return href
	case strings.HasPrefix(href, "/"):
		return Config.BaseURL + href
	}
	base, _ := url.Parse(Config.Referer())
	ref, err := url.Parse(href)
	if err != nil {
		return Config.Referer() + href
	}
	return base.ResolveReference(ref).String()
}
