// Package javten reads JAVten (javten.com, formerly fc2hub.com), a repost
// site of FC2 works: another title, the tags, the seller and the storage
// originals of works FC2 took down. A work's address,
// /video/<inner>/id<video_id>/<title>, cannot be built, so /search?kw=<id>
// is asked first: with one hit the site lands on the work page, otherwise
// the hit for id<video_id> is picked, and only the Japanese original page,
// never the machine-translated /tw/, /en/ or /ko/ ones.
//
// Ported from Peach's sources/javten.py.
package javten

import (
	"context"
	"net/url"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: behind Cloudflare, so requests carry
// the cookies of the plugin's settings.
var Config = source.Config{Name: "javten", Label: "JAVten", BaseURL: "https://javten.com", Stage: source.StageCommunity, Cookie: true, PageLimit: fc2PageLimit}

var (
	work        = regexp.MustCompile(`https?://javten\.com/((?:tw|en|ko)/)?video/(\d+)/id(\d+)/([^"'\s#?]*)`)
	workAt      = regexp.MustCompile(`^` + work.String())
	description = regexp.MustCompile(`\|\s*By\s+(.*?)\s*\|\s*(\d{1,2}:\d{2}(?::\d{2})?)\s*\|`)
	datePrefix  = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})`)
)

// Site is JAVten.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

func searchURL(code string) string {
	if id := videoID(code); id != "" {
		return Config.BaseURL + "/search?kw=" + id
	}
	return ""
}

// quote is Python's urllib.parse.quote with safe="".
func quote(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// links are the search page's Japanese original pages of the code, in the
// site's order; the translated ones fold onto the original.
func links(text, code string) []string {
	wanted := videoID(code)
	if wanted == "" {
		return nil
	}
	var found []string
	for _, m := range work.FindAllStringSubmatch(text, -1) {
		if m[3] != wanted {
			continue
		}
		slug, err := url.PathUnescape(m[4])
		if err != nil {
			slug = m[4]
		}
		found = append(found, "https://javten.com/video/"+m[2]+"/id"+wanted+"/"+quote(slug))
	}
	return source.Dedupe(found)
}

func meta(doc *xhtml.Node, name string) string {
	for _, key := range []string{"property", "name"} {
		if n := source.Find(doc, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && n.Data == "meta" && source.Attr(n, key) == name
		}); n != nil {
			return strings.TrimSpace(source.Attr(n, "content"))
		}
	}
	return ""
}

// landing is the work a page is, from og:url or the canonical link; nil
// when neither is a work's address. Its groups are the language prefix,
// the inner number, the video ID and the slug.
func landing(doc *xhtml.Node) []string {
	canonical := source.Attr(source.Find(doc, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "link" && source.Attr(n, "rel") == "canonical" && source.Attr(n, "href") != ""
	}), "href")
	for _, address := range []string{meta(doc, "og:url"), canonical} {
		if m := workAt.FindStringSubmatch(strings.TrimSpace(address)); m != nil {
			return m
		}
	}
	return nil
}

func absolute(u string) string {
	u = strings.TrimSpace(u)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return u
}

func missing() *source.Failure {
	return source.Fail(source.ReasonNotFound, "JAVten does not list the product")
}

// Query implements source.Source.
func (Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	page, err := fetch(ctx, ss, code)
	if err != nil {
		return nil, err
	}
	r, err := parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

func fetch(ctx context.Context, ss *source.Session, code string) (*source.Page, error) {
	search := searchURL(code)
	if search == "" {
		return nil, unrecognised()
	}
	wanted := videoID(code)
	page, err := ss.Get(ctx, Config, search, nil)
	if err != nil {
		return nil, err
	}
	doc, err := source.ParseHTML(page.Body)
	if err != nil {
		return nil, source.Fail(source.ReasonParse, "unreadable search page")
	}
	referer := map[string]string{"Referer": search}
	if landed := landing(doc); landed != nil && landed[3] == wanted {
		if landed[1] == "" {
			return &source.Page{URL: landed[0], Body: page.Body}, nil
		}
		return ss.Get(ctx, Config, "https://javten.com/video/"+landed[2]+"/id"+wanted+"/"+landed[4], referer)
	}
	found := links(page.Text(), code)
	if len(found) == 0 {
		return nil, missing()
	}
	return ss.Get(ctx, Config, found[0], referer)
}

func parse(page *source.Page, code string) (source.Record, error) {
	wanted := videoID(code)
	if wanted == "" {
		return source.Record{}, unrecognised()
	}
	if source.Challenge(page.Body) {
		return source.Record{}, &source.Failure{Reason: source.ReasonChallenge, Status: 403, Message: "challenge page: update the cookie"}
	}
	doc, err := source.ParseHTML(page.Body)
	if err != nil {
		return source.Record{}, source.Fail(source.ReasonParse, "unreadable page")
	}
	heading := source.Text(source.Find(doc, source.Element("h1", "fc2-id")))
	if strings.ToUpper(heading) != canonicalCode(wanted) {
		return source.Record{}, missing()
	}
	address := landing(doc)
	if address != nil && address[1] != "" {
		return source.Record{}, source.Fail(source.ReasonParse, "JAVten returned a translated page; only the Japanese original is read")
	}
	var runtime float64
	label := ""
	if m := description.FindStringSubmatch(meta(doc, "description")); m != nil {
		runtime = runtimeMinutes(m[2])
		label = strings.TrimSpace(m[1])
	} else {
		label = source.Text(source.Find(doc, func(n *xhtml.Node) bool {
			return n.Type == xhtml.ElementNode && n.Data == "a" && strings.Contains(source.Attr(n, "href"), "/seller/")
		}))
	}
	published := meta(doc, "videos:published_time")
	release := ""
	if datePrefix.MatchString(published) {
		release = published[:10]
	}
	covers := []string{storageOriginal(absolute(meta(doc, "og:image")))}
	if g := source.Find(doc, func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "a" && hasAttr(n, "data-fancybox") && hasAttr(n, "href")
	}); g != nil {
		covers = append(covers, storageOriginal(absolute(source.Attr(g, "href"))))
	}
	var tags []string
	for _, a := range source.FindAll(doc, func(n *xhtml.Node) bool {
		return source.Element("a", "badge")(n) && strings.Contains(source.Attr(n, "href"), "/tag/")
	}) {
		tags = append(tags, source.Text(a))
	}
	title := meta(doc, "og:title")
	if title == "" {
		title = source.Text(source.Find(doc, func(n *xhtml.Node) bool {
			return source.Element("h1", "card-title")(n) && !source.Element("h1", "fc2-id")(n)
		}))
	}
	sourceURL := page.URL
	if address != nil {
		sourceURL = strings.Replace(address[0], "http://", "https://", 1)
	}
	return fc2Record(wanted, sourceURL, stripCode(title, wanted), release, runtime, label, tags, covers), nil
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}
