// Package fc2 reads FC2's own product pages (adult.contents.fc2.com), the
// first site of the FC2 chain, and holds what the chain's sites share: the
// shop number of a code, runtimes, storage originals and the record's shape.
//
// FC2 is not JAV: its codes are the sellers' own product numbers, which the
// JAV catalogs either do not have or confuse with another work. The shop's
// page is the authority: without credentials, one request gives the title,
// the description, the seller, the product tags, the runtime, the sale date
// and the original cover. The page's body is the Product of its
// application/ld+json script; the DOM adds what that lacks. A delisted
// product still answers 200, without the Product, and is not found.
//
// A code with a part suffix (FC2-PPV-3312576-1) has no shop number, so it is
// asked nowhere: a collection's cover would be shown on every part. The shop
// page names no performers: the name in a title is the seller's slogan.
package fc2

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// PageLimit caps the pages of the FC2 chain's sites: a shop page measures
// 300–320 KB, descriptions and reviews included.
const PageLimit = 2 << 20

// Config is the site's configuration. Readable without logging in, so no
// cookie; the default interval.
var Config = source.Config{
	Name: "fc2", Label: "FC2", BaseURL: "https://adult.contents.fc2.com",
	Stage: source.StageOfficial, PageLimit: PageLimit,
}

// Studio is the studio every FC2 work is recorded under; the seller goes
// into the label, as evidence for people to review.
const Studio = "FC2-PPV"

// IDKind is the key of a work's shop number in Record.IDs.
const IDKind = "fc2"

// soldOn is the sale date line of a shop page (source_page_words.FC2_SOLD_ON).
const soldOn = `販売日\s*[:：]\s*(\d{4})/(\d{2})/(\d{2})`

var (
	videoID = regexp.MustCompile(`(?i)^FC2(?:[-_. ]?PPV)?[-_. ]?(\d{5,})$`)
	// Both 41:50 and 1:23:45 are written.
	runtimeRe = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})$`)
	soldOnRe  = regexp.MustCompile(soldOn)
	// https://contents-thumbnail2.fc2.com/w276/storage92000.contents.fc2.com/file/…:
	// a resizing service in front, the original's address behind.
	thumbnailWrapper = regexp.MustCompile(`(?i)^https?://contents-thumbnail\d*\.fc2\.com/w\d+/(storage[\w.-]+\.fc2\.com/.+)$`)
	// The mirrors' own placeholder for a product without an image, a
	// relative address.
	noImage = regexp.MustCompile(`(?i)/no-image\.\w+$`)
)

// VideoID returns the shop number of a code, empty when it has none.
func VideoID(code string) string {
	if m := videoID.FindStringSubmatch(strings.TrimSpace(code)); m != nil {
		return m[1]
	}
	return ""
}

// CanonicalCode returns the code of a shop number, FC2-PPV-<number>.
func CanonicalCode(video string) string {
	d := strings.TrimSpace(video)
	if d == "" || strings.Trim(d, "0123456789") != "" {
		return ""
	}
	return "FC2-PPV-" + d
}

// RuntimeMinutes reads 41:50 or 1:23:45 as minutes, rounded to two decimals;
// 0 when it is neither.
func RuntimeMinutes(raw string) float64 {
	m := runtimeRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	s, _ := strconv.Atoi(m[3])
	total := float64(h*60+mi) + float64(s)/60
	if total <= 0 {
		return 0
	}
	return math.Round(total*100) / 100
}

// StorageOriginal returns the original of a thumbnail's address: empty for
// a site's placeholder, the address itself when it is an original.
func StorageOriginal(raw string) string {
	address := strings.TrimSpace(raw)
	if u, err := url.Parse(address); err == nil && noImage.MatchString(u.Path) {
		return ""
	}
	if m := thumbnailWrapper.FindStringSubmatch(address); m != nil {
		return "https://" + m[1]
	}
	return address
}

// StripCode removes the code in front of a title, written FC2-PPV-4137487,
// FC2PPV 1863914 or [FC2-PPV-4898837].
func StripCode(title, wanted string) string {
	re := regexp.MustCompile(`(?i)^\s*\[?\s*FC2[-_. ]?(?:PPV)?[-_. ]?` + regexp.QuoteMeta(wanted) + `\s*\]?\s*[-—:：]?\s*`)
	return re.ReplaceAllString(title, "")
}

// Unrecognised is the failure of a code without a shop number, which every
// site of the chain gives before asking.
func Unrecognised() *source.Failure {
	return source.Fail(source.ReasonNotFound, "no FC2 shop number in the code")
}

// NotListed is the failure of a page that does not have the product.
func NotListed(c source.Config) *source.Failure {
	return source.Fail(source.ReasonNotFound, "%s does not list the product", c.Label)
}

// Fields are what a site of the chain read from its page.
type Fields struct {
	Title, Overview, ReleaseDate string
	Runtime                      float64
	Performers                   []source.Performer
	// Label is the seller's name.
	Label  string
	Tags   []string
	Covers []string
}

// NewRecord returns the record the chain's sites share, as Peach's
// fc2_record: the studio is always Studio, the shop number is IDs["fc2"],
// and covers are the storage's originals, which are used as they are.
func NewRecord(c source.Config, wanted, pageURL string, f Fields) source.Record {
	tags := source.Dedupe(f.Tags)
	if tags == nil {
		tags = []string{}
	}
	covers := source.Dedupe(f.Covers)
	return source.Record{
		Source: c.Name, Code: CanonicalCode(wanted), URL: pageURL,
		Title: f.Title, Overview: f.Overview, Performers: f.Performers,
		Studio: Studio, Label: f.Label, ReleaseDate: f.ReleaseDate, Runtime: f.Runtime,
		Tags: tags, Covers: covers, Portrait: len(covers) > 0,
		IDs: map[string]string{IDKind: wanted},
	}
}

// String returns a JSON value as Python's str does for the values pages
// hold: strings as they are, numbers in their written form, null empty.
func String(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		if v {
			return "True"
		}
		return "False"
	}
	return fmt.Sprint(v)
}

// Decode decodes JSON keeping numbers as written.
func Decode(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

// ScriptJSON returns the decoded JSON objects of the page's script elements
// of the type, those that parse.
func ScriptJSON(doc *xhtml.Node, kind string) []map[string]any {
	var out []map[string]any
	for _, n := range source.FindAll(doc, source.Element("script")) {
		if source.Attr(n, "type") != kind || n.FirstChild == nil {
			continue
		}
		var m map[string]any
		if Decode([]byte(n.FirstChild.Data), &m) == nil && m != nil {
			out = append(out, m)
		}
	}
	return out
}

// VisibleText returns the text of the page outside scripts and styles,
// its white space collapsed, as BeautifulSoup's get_text.
func VisibleText(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && (n.Data == "script" || n.Data == "style") {
			return
		}
		if n.Type == xhtml.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return source.Clean(b.String())
}

// HasClass matches elements with the class.
func HasClass(class string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode {
			return false
		}
		return strings.Contains(" "+strings.Join(strings.Fields(source.Attr(n, "class")), " ")+" ", " "+class+" ")
	}
}

// LinkTo matches links whose href contains part.
func LinkTo(part string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && n.Data == "a" && strings.Contains(source.Attr(n, "href"), part)
	}
}

// Site is FC2's shop.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// ArticleURL returns the code's product page, empty without a shop number.
func ArticleURL(code string) string {
	if v := VideoID(code); v != "" {
		return Config.BaseURL + "/article/" + v + "/"
	}
	return ""
}

// Query implements source.Source.
func (Site) Query(ctx context.Context, s *source.Session, code string) ([]source.Record, error) {
	u := ArticleURL(code)
	if u == "" {
		return nil, Unrecognised()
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

// Parse reads a product page. A delisted product, or another product's
// page (the shop reuses numbers), is not found.
func Parse(page *source.Page, code string) (source.Record, error) {
	wanted := VideoID(code)
	if wanted == "" {
		return source.Record{}, Unrecognised()
	}
	doc, err := source.ParseHTML(page.Body)
	if err != nil {
		return source.Record{}, source.Fail(source.ReasonParse, "%v", err)
	}
	var product map[string]any
	for _, m := range ScriptJSON(doc, "application/ld+json") {
		if m["@type"] == "Product" {
			product = m
			break
		}
	}
	if product == nil || strings.TrimSpace(String(product["sku"])) != wanted {
		return source.Record{}, NotListed(Config)
	}
	// The product image twice: the body's is a w276 thumbnail, the
	// Product's the storage original (measured 2350×2352).
	var cover string
	if image, ok := product["image"].(map[string]any); ok {
		cover = StorageOriginal(String(image["url"]))
	}
	var seller string
	if brand, ok := product["brand"].(map[string]any); ok {
		seller = strings.TrimSpace(String(brand["url"]))
	}
	var date string
	if m := soldOnRe.FindStringSubmatch(VisibleText(doc)); m != nil {
		date = m[1] + "-" + m[2] + "-" + m[3]
	}
	var tags []string
	for _, area := range source.FindAll(doc, HasClass("items_article_TagArea")) {
		for _, a := range source.FindAll(area, source.Element("a")) {
			tags = append(tags, source.Text(a))
		}
	}
	// The seller has a name and a page; without the name, the page.
	label := sellerName(doc)
	if label == "" {
		label = seller
	}
	return NewRecord(Config, wanted, ArticleURL(code), Fields{
		Title:       strings.TrimSpace(String(product["name"])),
		Overview:    strings.TrimSpace(String(product["description"])),
		ReleaseDate: date,
		Runtime:     RuntimeMinutes(source.Text(source.Find(doc, source.Element("p", "items_article_info")))),
		Label:       label,
		Tags:        tags,
		Covers:      []string{cover},
	}), nil
}

// sellerName is the name of the header's link to the seller's page: the
// Product's brand.name is often null.
func sellerName(doc *xhtml.Node) string {
	for _, h := range source.FindAll(doc, HasClass("items_article_headerInfo")) {
		if a := source.Find(h, LinkTo("/users/")); a != nil {
			return source.Text(a)
		}
	}
	return ""
}
