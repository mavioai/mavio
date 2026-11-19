// Package fc2ppvdb reads FC2PPV Database's video pages (fc2ppv-db.com): a
// database of FC2 products whose performers, sellers and leak marks its
// users maintain.
//
// The video page /ja/videos/<video_id> is rendered on the server: the <h1>
// is `FC2-PPV-<id> title`, the details block gives the sale date, the leak
// and mosaic marks, the cast (linking /ja/actresses/<uuid>), the seller
// (linking /ja/sellers/<slug>) and the tags; the description meta ends with
// `販売者: X / 公開日: 2026年9月21日 / 再生時間: 53:52`, the only place of the
// runtime. A product the site does not have answers a 200 page whose <h1>
// has no code. The site is behind Cloudflare: requests carry the cookie of
// the plugin's settings. No cover is given: the site's is a 360×360
// thumbnail.
package fc2ppvdb

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: a community site; the default
// interval.
var Config = source.Config{
	Name: "fc2ppvdb", Label: "FC2PPV-DB", BaseURL: "https://fc2ppv-db.com",
	Stage: source.StageCommunity, Cookie: true, PageLimit: fc2.PageLimit,
}

// ageGatePath is the age check a new session is sent to.
const ageGatePath = "/age-verify"

// The words of the site's pages (source_page_words.FC2PPVDB_*).
const (
	metaTail      = `販売者:\s*(?P<seller>.*?)\s*/\s*公開日:\s*(?P<date>[^/]*?)\s*/\s*再生時間:\s*(?P<runtime>[\d:]+)\s*$`
	japaneseDate  = `(\d{4})年(\d{1,2})月(\d{1,2})日`
	noInformation = "情報がありません"
	castLabel     = "出演女優"
	sellerLabel   = "販売者"
	tagsLabel     = "タグ"
	soldOnLabel   = "販売日"
)

var (
	metaTailRe     = regexp.MustCompile(metaTail)
	japaneseDateRe = regexp.MustCompile(japaneseDate)
	actressID      = regexp.MustCompile(`/actresses/([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})/?(?:[?#]|$)`)
)

// VideoURL returns the code's video page, empty without a shop number.
func VideoURL(code string) string {
	if v := fc2.VideoID(code); v != "" {
		return Config.BaseURL + "/ja/videos/" + v
	}
	return ""
}

// JapaneseDate reads 2026年9月21日 as 2026-09-21, empty when it is none.
func JapaneseDate(text string) string {
	m := japaneseDateRe.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	var month, day int
	_, _ = fmt.Sscan(m[2], &month)
	_, _ = fmt.Sscan(m[3], &day)
	return fmt.Sprintf("%s-%02d-%02d", m[1], month, day)
}

// Site is FC2PPV Database.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// Query implements source.Source.
func (Site) Query(ctx context.Context, s *source.Session, code string) ([]source.Record, error) {
	u := VideoURL(code)
	if u == "" {
		return nil, fc2.Unrecognised()
	}
	page, err := s.Get(ctx, Config, u, nil)
	if err != nil {
		return nil, err
	}
	r, err := Parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

// Parse reads a video page. The <h1> identifies the work: a missing
// product is not found, a challenge page a challenge, the age check an
// authentication wall. The title loses its code; the seller is the label.
func Parse(page *source.Page, code string) (source.Record, error) {
	wanted := fc2.VideoID(code)
	if wanted == "" {
		return source.Record{}, fc2.Unrecognised()
	}
	if source.Challenge(page.Body) {
		return source.Record{}, &source.Failure{Reason: source.ReasonChallenge, Status: 403, Message: Config.Label + " asks for a Cloudflare check; update the cookie"}
	}
	if strings.Contains(page.URL, ageGatePath) {
		return source.Record{}, source.Fail(source.ReasonAuthRequired, "%s sent the age check", Config.Label)
	}
	doc, err := source.ParseHTML(page.Body)
	if err != nil {
		return source.Record{}, source.Fail(source.ReasonParse, "%v", err)
	}
	heading := source.Find(doc, under("main", source.Element("h1")))
	if heading == nil {
		heading = source.Find(doc, source.Element("h1"))
	}
	title := source.Text(heading)
	number := regexp.MustCompile(`FC2-PPV-` + regexp.QuoteMeta(wanted) + `(?:\D|$)`)
	if title == "" || !number.MatchString(title) {
		return source.Record{}, fc2.NotListed(Config)
	}
	var tail []string
	if meta := source.Find(doc, func(n *xhtml.Node) bool {
		return source.Element("meta")(n) && source.Attr(n, "name") == "description"
	}); meta != nil {
		tail = metaTailRe.FindStringSubmatch(source.Attr(meta, "content"))
	}
	group := func(name string) string {
		if tail == nil {
			return ""
		}
		return tail[metaTailRe.SubexpIndex(name)]
	}
	date := labelled(doc, soldOnLabel)
	if date == "" {
		date = group("date")
	}
	// Peach also keeps the seller's shop page and the leak mark, which a
	// Record has no field for.
	seller := sellerName(doc)
	if seller == "" {
		seller = strings.TrimSpace(group("seller"))
	}
	return fc2.NewRecord(Config, wanted, VideoURL(code), fc2.Fields{
		Title:       fc2.StripCode(title, wanted),
		ReleaseDate: JapaneseDate(date),
		Runtime:     fc2.RuntimeMinutes(group("runtime")),
		Performers:  performers(doc),
		Label:       seller,
		Tags:        tags(doc),
	}), nil
}

// under matches the nodes match matches that have an ancestor of the tag.
func under(tag string, match func(*xhtml.Node) bool) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		if !match(n) {
			return false
		}
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Type == xhtml.ElementNode && p.Data == tag {
				return true
			}
		}
		return false
	}
}

// labelled is the value of `<p>販売日</p><p>2026年9月21日</p>`: the next
// <p> after the label's.
func labelled(doc *xhtml.Node, label string) string {
	for _, n := range source.FindAll(doc, source.Element("p")) {
		if source.Text(n) != label {
			continue
		}
		for s := n.NextSibling; s != nil; s = s.NextSibling {
			if source.Element("p")(s) {
				return source.Text(s)
			}
		}
		return ""
	}
	return ""
}

// blockAfter is the block holding a label's value: the label's
// grandparent, so that links elsewhere on the page (promotions, related
// videos) are not read.
func blockAfter(doc *xhtml.Node, label string) *xhtml.Node {
	for _, tag := range []string{"p", "span"} {
		for _, n := range source.FindAll(doc, source.Element(tag)) {
			if source.Text(n) == label && n.Parent != nil && n.Parent.Parent != nil {
				return n.Parent.Parent
			}
		}
	}
	return nil
}

// performers reads the cast block, each once by name, with the site's
// actress page uuid as IDs["fc2ppvdb"].
func performers(doc *xhtml.Node) []source.Performer {
	block := blockAfter(doc, castLabel)
	if block == nil {
		return nil
	}
	var out []source.Performer
	seen := map[string]bool{}
	for _, a := range source.FindAll(block, fc2.LinkTo("/actresses/")) {
		var name string
		if img := source.Find(a, withAlt); img != nil {
			name = strings.TrimSpace(source.Attr(img, "alt"))
		}
		if name == "" {
			name = source.Text(a)
		}
		if name == "" || name == noInformation || seen[name] {
			continue
		}
		seen[name] = true
		p := source.Performer{Name: name}
		if m := actressID.FindStringSubmatch(source.Attr(a, "href")); m != nil {
			p.IDs = map[string]string{Config.Name: strings.ToLower(m[1])}
		}
		out = append(out, p)
	}
	return out
}

func withAlt(n *xhtml.Node) bool {
	if !source.Element("img")(n) {
		return false
	}
	for _, a := range n.Attr {
		if a.Key == "alt" {
			return true
		}
	}
	return false
}

// sellerName returns the seller's name: the avatar's alt, or the end of
// the link's text.
func sellerName(doc *xhtml.Node) string {
	link := source.Find(doc, under("main", fc2.LinkTo("/sellers/")))
	if link == nil {
		link = source.Find(doc, fc2.LinkTo("/sellers/"))
	}
	if link == nil {
		return ""
	}
	var name string
	if img := source.Find(link, withAlt); img != nil {
		name = strings.TrimSpace(source.Attr(img, "alt"))
	}
	if name == "" {
		name = strings.TrimSpace(strings.Replace(source.Text(link), sellerLabel, "", 1))
	}
	return name
}

func tags(doc *xhtml.Node) []string {
	block := blockAfter(doc, tagsLabel)
	if block == nil {
		return nil
	}
	var out []string
	for _, a := range source.FindAll(block, source.Element("a")) {
		out = append(out, source.Text(a))
	}
	return out
}
