// Package javdb reads JavDB's work pages, a community catalog: the search
// page /search?q=<code>&f=all gives cards with codes, and only when one
// work's ID matches is its detail page (?locale=zh) read. The detail page
// gives the Chinese display title, the hidden Japanese original title, the
// panel fields, the cast with genders, the genres, the cover, samples and the
// community score. Some pages answer with the login page instead of a 401 or
// 403, and a browsing-too-fast account is suspended for a while.
//
// Ported from Peach's sources/javdb.py (JavDBSource, the detail-page path).
package javdb

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: three seconds between pages, as the
// user set, and the cookies of the plugin's settings.
var Config = source.Config{Name: "javdb", Label: "javdb", BaseURL: "https://javdb.com", Stage: source.StageCommunity, Interval: 3 * time.Second, Cookie: true}

// The detail panel's field names, the traditional words of ?locale=zh.
const (
	fieldRuntime  = "時長"
	fieldGenres   = "類別"
	fieldCode     = "番號"
	fieldActors   = "演員"
	fieldStudio   = "片商"
	fieldLabel    = "發行"
	fieldSeries   = "系列"
	fieldDirector = "導演"
	fieldDate     = "日期"
)

// cdn is the API's image CDN: the same paths as c*.jdbstatic.com, outside
// javdb.com's per-address quota.
const cdn = "https://tp.spfcas.com/rhe951l4q/"

var (
	box      = regexp.MustCompile(`(?s)<a href="(/v/[A-Za-z0-9]+)" class="box" title="[^"]*">.*?<strong>([^<]+)</strong>`)
	panel    = regexp.MustCompile(`(?s)<div class="panel-block[^"]*">\s*<strong>([^<:：]+)[:：]</strong>\s*(?:&nbsp;)?\s*<span class="value">(.*?)</span>`)
	cover    = regexp.MustCompile(`<img\b[^>]*\bclass="video-cover"[^>]*>`)
	imgSrc   = regexp.MustCompile(`\bsrc="(https://[^"]+)"`)
	actor    = regexp.MustCompile(`<a\s([^>]*)>([^<]+)</a>`)
	actorRef = regexp.MustCompile(`href="/actors/([A-Za-z0-9]+)"`)
	japanese = regexp.MustCompile(`[\x{3040}-\x{30ff}\x{4e00}-\x{9fff}]`)
	static   = regexp.MustCompile(`^https://c\d+\.jdbstatic\.com/((?:covers|samples)/[a-z0-9]{2}/[A-Za-z0-9_]+\.jpg)$`)
	score    = regexp.MustCompile(`(?s)class="score-stars".*?</span>&nbsp;([0-9]+(?:\.[0-9]+)?)`)
	digits   = regexp.MustCompile(`\d+`)
	// login is the login page JavDB answers some pages with.
	login = regexp.MustCompile(`<title>\s*登入\s*\|`)
)

// Site is JavDB.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// SearchURL is the search page of the code.
func SearchURL(code string) string {
	return Config.BaseURL + "/search?q=" + url.QueryEscape(code) + "&f=all"
}

// Query implements source.Source.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	page, err := s.fetch(ctx, ss, code)
	if err != nil {
		return nil, err
	}
	r, err := Parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

func (Site) fetch(ctx context.Context, ss *source.Session, code string) (*source.Page, error) {
	search, err := get(ctx, ss, SearchURL(code))
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, m := range box.FindAllStringSubmatch(search.Text(), -1) {
		if jav.SameRelease(code, source.StripTags(m[2])) {
			paths = append(paths, m[1])
		}
	}
	paths = source.Dedupe(paths)
	switch {
	case len(paths) == 0:
		return nil, source.Fail(source.ReasonNotFound, "javdb has no %s", code)
	case len(paths) > 1:
		return nil, source.Fail(source.ReasonParse, "identity ambiguous: %s", strings.Join(paths, "、"))
	}
	detail, err := get(ctx, ss, Config.BaseURL+paths[0]+"?locale=zh")
	if err != nil {
		return nil, err
	}
	// The record's URL is the detail page without the locale.
	return &source.Page{URL: Config.BaseURL + paths[0], Body: detail.Body}, nil
}

// get fetches a page; a suspended account and the login page are failures.
func get(ctx context.Context, ss *source.Session, u string) (*source.Page, error) {
	page, err := ss.Get(ctx, Config, u, nil)
	if page != nil {
		if suspended, until := source.Suspension(page.Body); suspended {
			f := &source.Failure{Reason: source.ReasonAccountSuspended, Message: "the account is suspended for a while", Until: until}
			if ss.Gate != nil {
				ss.Gate.Failed(Config, f)
			}
			return nil, f
		}
	}
	if err != nil {
		return nil, err
	}
	if login.Match(page.Body) {
		return nil, source.Fail(source.ReasonAuthRequired, "javdb requires a login")
	}
	return page, nil
}

// fields are the detail page's panel and title.
type fields struct {
	code, display, origin, cover, actors         string
	studio, label, series, director, releaseDate string
	runtime                                      float64
	genres                                       []string
	samples                                      []string
	rating                                       float64
}

func detail(text string) fields {
	values := map[string]string{}
	for _, m := range panel.FindAllStringSubmatch(text, -1) {
		// The last of a name wins, as Peach's dict.
		values[source.StripTags(m[1])] = m[2]
	}
	f := fields{
		code:        strings.ReplaceAll(source.StripTags(values[fieldCode]), " ", ""),
		actors:      values[fieldActors],
		studio:      makerWriting(source.StripTags(values[fieldStudio])),
		label:       source.StripTags(values[fieldLabel]),
		series:      source.StripTags(values[fieldSeries]),
		director:    source.StripTags(values[fieldDirector]),
		releaseDate: source.StripTags(values[fieldDate]),
	}
	if m := digits.FindString(source.StripTags(values[fieldRuntime])); m != "" {
		n, _ := strconv.Atoi(m)
		f.runtime = float64(n)
	}
	if tag := cover.FindString(text); tag != "" {
		if m := imgSrc.FindStringSubmatch(tag); m != nil {
			f.cover = m[1]
		}
	}
	if m := score.FindStringSubmatch(text); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			// JavDB scores out of five.
			f.rating = v * 2
		}
	}
	if doc, err := source.ParseHTML([]byte(values[fieldGenres])); err == nil {
		var words []string
		for _, a := range source.FindAll(doc, source.Element("a")) {
			words = append(words, source.Text(a))
		}
		f.genres = source.Dedupe(words)
	}
	if f.genres == nil {
		f.genres = []string{}
	}
	if doc, err := source.ParseHTML([]byte(text)); err == nil {
		f.display = source.Text(source.Find(doc, source.Element("strong", "current-title")))
		f.origin = source.Text(source.Find(doc, withClass("origin-title")))
		for _, area := range source.FindAll(doc, withClass("preview-images")) {
			for _, a := range source.FindAll(area, source.Element("a", "tile-item")) {
				if u := cdnURL(source.Attr(a, "href")); u != "" {
					f.samples = append(f.samples, u)
				}
			}
		}
	}
	return f
}

func withClass(class string) func(*xhtml.Node) bool {
	return func(n *xhtml.Node) bool {
		return n.Type == xhtml.ElementNode && source.Element(n.Data, class)(n)
	}
}

// cdnURL is a jdbstatic.com cover or sample on the API's CDN, empty for
// anything else.
func cdnURL(u string) string {
	if m := static.FindStringSubmatch(u); m != nil {
		return cdn + m[1]
	}
	return ""
}

// makerWriting picks the Japanese writing of a maker JavDB lists in both
// English and Japanese ("PRESTIGE,プレステージ").
func makerWriting(value string) string {
	var parts []string
	for p := range strings.SplitSeq(value, ",") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	for _, p := range parts {
		if japanese.MatchString(p) {
			return p
		}
	}
	if len(parts) > 0 {
		return parts[0]
	}
	return ""
}

// performers reads the cast field: the women carry actor-female, the men do
// not; each with the actor's JavDB ID and headshot when linked. The order of
// href and class in the tag is not fixed.
func performers(value string) []source.Performer {
	var out []source.Performer
	for _, m := range actor.FindAllStringSubmatch(value, -1) {
		name := source.StripTags(m[2])
		if name == "" {
			continue
		}
		p := source.Performer{Name: name, Male: !strings.Contains(m[1], "actor-female")}
		if id := actorRef.FindStringSubmatch(m[1]); id != nil {
			p.IDs = map[string]string{Config.Name: id[1]}
			p.Thumb = cdn + "avatars/" + strings.ToLower(id[1][:min(2, len(id[1]))]) + "/" + id[1] + ".jpg"
		}
		out = append(out, p)
	}
	return out
}

// Parse reads a detail page. A page whose code is not the code is a parse
// failure: the search led to it.
func Parse(page *source.Page, code string) (source.Record, error) {
	f := detail(page.Text())
	if !jav.SameRelease(code, f.code) {
		return source.Record{}, source.Fail(source.ReasonParse, "the detail page's code %s is not %s", f.code, code)
	}
	r := source.Record{
		Source: Config.Name, Code: f.code, URL: page.URL,
		Title:      cmpOr(f.origin, f.display),
		Performers: performers(f.actors),
		Studio:     f.studio, Label: f.label, Series: f.series, Director: f.director,
		ReleaseDate: f.releaseDate, Runtime: f.runtime, Tags: f.genres,
		Samples: f.samples, Rating: f.rating,
	}
	// With a hidden original, the shown title is the Chinese one.
	if f.origin != "" && f.display != f.origin {
		r.TitleZH = f.display
	}
	if f.cover != "" {
		r.Covers = []string{f.cover}
	}
	if u, err := url.Parse(page.URL); err == nil {
		if id := u.Path[strings.LastIndex(u.Path, "/")+1:]; id != "" {
			r.IDs = map[string]string{Config.Name: id}
		}
	}
	return r, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
