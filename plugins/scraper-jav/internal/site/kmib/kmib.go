// Package kmib reads k-mib.com, Korean MIB's own site, as Peach's
// metadata_kmib: the only trusted source of MIB's codes, which JAV
// catalogs answer with other works. A work's page gives the title, the
// release date, the runtime, the cast, the code, the categories and the
// cover; an actor's page the name, the headshot and a profile.
//
// The site also releases its partner labels' works (JS MEDIA, Studio REAL
// and others), whose Actor field names the label instead of people: those
// names are the maker, not performers.
//
// Peach harvests the site by page index; a query here finds the work's
// index through the site's search (/site/search-list.php?keyword=).
package kmib

import (
	"context"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration; Peach harvests it at 1.5 seconds
// between requests.
var Config = source.Config{Name: "kmib", Label: "K-MIB", BaseURL: "https://www.k-mib.com", Stage: source.StageOfficial, Interval: 1500 * time.Millisecond}

// Studio is the maker of MIB's own works.
const Studio = "MIB"

// searchWorks is how many of the search's works are read for the code.
const searchWorks = 5

// partnerLabels are the partner labels written in the Actor field, keyed
// by labelKey (the site writes both JS MEDIA and JSMEDIA).
var partnerLabels = map[string]string{
	"JSMEDIA":    "JS MEDIA",
	"STUDIOREAL": "Studio REAL",
	"SETFLIX":    "SETFLIX",
	"PEEKO":      "PEEKO",
	"MMP":        "MMP",
	"JOGLOBAL":   "JO GLOBAL",
}

// partnerPrefixes are the partner labels' code prefixes: the Actor field
// does not always name the label (MMP-001 lists three people).
var partnerPrefixes = map[string]string{
	"JS": "JS MEDIA", "JES": "JS MEDIA",
	"STRC": "Studio REAL", "STRJ": "Studio REAL", "STRN": "Studio REAL", "STRS": "Studio REAL",
	"SFL": "SETFLIX", "PEO": "PEEKO", "MMP": "MMP", "SOOAH": "JO GLOBAL",
}

// placeholderDate is the release date of an index not yet released, whose
// fields are all empty.
const placeholderDate = "1970-01-01"

var (
	runtimeText = regexp.MustCompile(`^(\d{1,2}):(\d{2}):(\d{2})$`)
	detailLink  = regexp.MustCompile(`view\('(\d+)'\s*,\s*'([^']*)'\)`)
	actorLink   = regexp.MustCompile(`actorView\('(\d+)'\)`)
	spaces      = regexp.MustCompile(`\s+`)
)

// Site is k-mib.com.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// VideoURL is a work's page.
func VideoURL(idx string) string { return Config.BaseURL + "/video/video-view.php?idx=" + idx }

// StarURL is an actor's page.
func StarURL(idx string) string { return Config.BaseURL + "/star/star-view.php?idx=" + idx }

func searchURL(code string) string {
	return Config.BaseURL + "/site/search-list.php?" + url.Values{"keyword": {code}}.Encode()
}

// Query implements source.Source: the works the site's search finds for
// the code, read until one is the code's.
func (Site) Query(ctx context.Context, s *source.Session, code string) ([]source.Record, error) {
	search, err := s.Get(ctx, Config, searchURL(code), nil)
	if err != nil {
		return nil, err
	}
	ids := ParseList(search.Body).Video
	if len(ids) == 0 {
		return nil, source.Fail(source.ReasonNotFound, "k-mib.com finds no work for %s", code)
	}
	for _, idx := range ids[:min(len(ids), searchWorks)] {
		p, err := s.Get(ctx, Config, VideoURL(idx), nil)
		if err != nil {
			return nil, err
		}
		r, err := ParseVideo(p.Body, idx)
		if err != nil {
			return nil, err
		}
		if r != nil && source.Identifies(code, r.Code) {
			return []source.Record{*r}, nil
		}
	}
	return nil, source.Fail(source.ReasonNotFound, "none of k-mib.com's works found for %s is it", code)
}

// Star returns an actor's page, a Failure of ReasonNotFound when the page
// has no name.
func (Site) Star(ctx context.Context, s *source.Session, idx string) (*Star, error) {
	p, err := s.Get(ctx, Config, StarURL(idx), nil)
	if err != nil {
		return nil, err
	}
	star, err := ParseStar(p.Body, idx)
	if err != nil {
		return nil, err
	}
	if star == nil {
		return nil, source.Fail(source.ReasonNotFound, "k-mib.com has no actor %s", idx)
	}
	return star, nil
}

func labelKey(v string) string { return strings.ToUpper(spaces.ReplaceAllString(v, "")) }

// text is a node's text, its white space collapsed.
func text(n *html.Node) string { return source.Text(n) }

// splitList reads a comma-separated field: the categories wrap each item
// in a <p>, the cast is plain text; both are read, each item once.
func splitList(n *html.Node) []string {
	if n == nil {
		return nil
	}
	var items []string
	for _, p := range source.FindAll(n, source.Element("p")) {
		items = append(items, text(p))
	}
	if len(items) == 0 {
		items = strings.Split(text(n), ",")
	}
	return source.Dedupe(items)
}

// pairs reads the .head / .conts pairs of the rows rows matches, keyed by
// the head's text, the first of a key kept.
func pairs(doc *html.Node, rows func(*html.Node) bool) map[string]*html.Node {
	out := map[string]*html.Node{}
	for _, r := range source.FindAll(doc, rows) {
		head := source.Find(r, classed("head"))
		conts := source.Find(r, classed("conts"))
		if head == nil || conts == nil {
			continue
		}
		if k := text(head); out[k] == nil {
			out[k] = conts
		}
	}
	return out
}

func classed(class string) func(*html.Node) bool {
	return func(n *html.Node) bool {
		if n.Type != html.ElementNode {
			return false
		}
		for _, c := range strings.Fields(source.Attr(n, "class")) {
			if c == class {
				return true
			}
		}
		return false
	}
}

// within matches the nodes match accepts that have an ancestor outer
// accepts.
func within(outer, match func(*html.Node) bool) func(*html.Node) bool {
	return func(n *html.Node) bool {
		if !match(n) {
			return false
		}
		for p := n.Parent; p != nil; p = p.Parent {
			if outer(p) {
				return true
			}
		}
		return false
	}
}

// CanonicalCode is a code as the site writes it in its canonical form:
// SOY_101 uses an underscore, the rest PREFIX-NNN.
func CanonicalCode(raw string) string {
	return jav.Normalize(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
}

// RuntimeMinutes is a runtime of h:mm:ss in minutes, rounded to two
// places; 0 when it is not one.
func RuntimeMinutes(raw string) float64 {
	m := runtimeText.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	total := float64(h*60+mi) + float64(sec)/60
	return math.Round(total*100) / 100
}

func absolute(src string) string {
	if src == "" {
		return ""
	}
	base, _ := url.Parse(Config.BaseURL + "/")
	ref, err := url.Parse(src)
	if err != nil {
		return ""
	}
	return base.ResolveReference(ref).String()
}

// ParseVideo reads a work's page; nil for an index not yet released.
func ParseVideo(body []byte, idx string) (*source.Record, error) {
	doc, err := source.ParseHTML(body)
	if err != nil {
		return nil, source.Fail(source.ReasonParse, "work %s: %v", idx, err)
	}
	fields := pairs(doc, source.Element("div", "info-box"))
	code := CanonicalCode(text(fields["Code"]))
	date := text(fields["Release date"])
	if code == "" || date == "" || date == placeholderDate {
		return nil, nil
	}
	actor := fields["Actor"]
	names := splitList(actor)
	ids := map[string]string{}
	if actor != nil {
		for _, p := range source.FindAll(actor, source.Element("p")) {
			if m := actorLink.FindStringSubmatch(source.Attr(p, "onclick")); m != nil {
				ids[text(p)] = m[1]
			}
		}
	}
	var partners []string
	var performers []source.Performer
	for _, n := range names {
		if label, ok := partnerLabels[labelKey(n)]; ok {
			partners = append(partners, label)
			continue
		}
		p := source.Performer{Name: n}
		if id := ids[n]; id != "" {
			p.IDs = map[string]string{Config.Name: id}
		}
		performers = append(performers, p)
	}
	prefix, _, _ := strings.Cut(code, "-")
	studio := partnerPrefixes[prefix]
	if studio == "" && len(partners) > 0 {
		studio = partners[0]
	}
	if studio == "" {
		studio = Studio
	}
	r := &source.Record{
		Source: Config.Name, Code: code, URL: VideoURL(idx),
		Title: text(fields["Title"]), Overview: text(fields["Introduction"]),
		ReleaseDate: date, Runtime: RuntimeMinutes(text(fields["Playing time"])),
		Performers: performers, Studio: studio,
		Tags: splitList(fields["Category"]),
		IDs:  map[string]string{Config.Name: idx},
	}
	if r.Tags == nil {
		r.Tags = []string{}
	}
	cover := source.Find(doc, within(source.Element("div", "video-wrap"), within(classed("control"), source.Element("img"))))
	if src := absolute(strings.TrimSpace(source.Attr(cover, "src"))); src != "" {
		r.Covers = []string{src}
	}
	return r, nil
}

// Star is an actor of the site.
type Star struct {
	// Idx is the actor's index on the site.
	Idx  string
	Name string
	URL  string
	// Image is the headshot.
	Image string
	Tags  []string
	// The profile's fields, empty when the page has none.
	Introduction, Age, Height, Weight, BWH string
}

// ParseStar reads an actor's page; nil for a page without a name.
func ParseStar(body []byte, idx string) (*Star, error) {
	doc, err := source.ParseHTML(body)
	if err != nil {
		return nil, source.Fail(source.ReasonParse, "actor %s: %v", idx, err)
	}
	fields := pairs(doc, within(classed("profile-detail"), source.Element("li")))
	name := text(fields["Name"])
	if name == "" {
		name = text(source.Find(doc, within(classed("main-conts"), source.Element("em"))))
	}
	if name == "" {
		return nil, nil
	}
	image := source.Find(doc, within(classed("profile-img"), source.Element("img")))
	return &Star{
		Idx: idx, Name: name, URL: StarURL(idx),
		Image:        absolute(strings.TrimSpace(source.Attr(image, "src"))),
		Tags:         splitList(fields["Tag"]),
		Introduction: text(fields["Introduction"]), Age: text(fields["Age"]),
		Height: text(fields["Height"]), Weight: text(fields["Weight"]), BWH: text(fields["B-W-H"]),
	}, nil
}

// List is the indexes of the pages a list or search page links to.
type List struct{ Video, Star []string }

// ParseList reads the indexes of the work and actor pages a page links
// to, in order, each once.
func ParseList(body []byte) List {
	var l List
	seen := map[string]bool{}
	for _, m := range detailLink.FindAllStringSubmatch(string(body), -1) {
		idx, target := m[1], m[2]
		var list *[]string
		kind := ""
		switch {
		case strings.Contains(target, "video-view"):
			list, kind = &l.Video, "video"
		case strings.Contains(target, "star-view"):
			list, kind = &l.Star, "star"
		default:
			continue
		}
		if key := kind + "/" + idx; !seen[key] {
			seen[key] = true
			*list = append(*list, idx)
		}
	}
	return l
}
