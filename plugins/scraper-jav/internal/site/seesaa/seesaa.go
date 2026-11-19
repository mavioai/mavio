// Package seesaa reads two community wikis on seesaawiki.jp that identify
// the performers of amateur works, as Peach's sources.seesaa: the amateur
// wiki (素人系総合 Wiki, "sougouwiki"), whose label pages hold a table of
// works, one row a work, and av_neme (このAV女優の名前教えてwiki), whose
// series and month pages hold an h5 section per work.
//
// Both share one host, one page skeleton (`#page-body .user-area`), a site
// search (`search?keywords=`) and EUC-JP. A work is found in the pages
// already read, else through the site search: its results are read in
// order, the label pages first (sougouwiki) or the code's own page first
// (av_neme), and on sougouwiki the label index a person page links to is
// read too. Only the work's row or section counts as evidence, matched by
// its exact code; a person page's history does not. The cast is taken
// only when every name in it links to a person page of the wiki: an
// unlinked name, a "？", "不明" or "未確認" leaves the cast empty.
package seesaa

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/html"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// SougouwikiConfig is the amateur wiki's configuration.
var SougouwikiConfig = source.Config{Name: "sougouwiki", Label: "素人系総合 Wiki", BaseURL: "https://seesaawiki.jp", Stage: source.StageCommunity}

// AVNemeConfig is av_neme's configuration. It shares sougouwiki's host.
var AVNemeConfig = source.Config{Name: "av_neme", Label: "このAV女優の名前教えてwiki", BaseURL: "https://seesaawiki.jp", Stage: source.StageCommunity}

// The wikis' roots; their detail pages are under d/.
const (
	sougouwikiRoot = "https://seesaawiki.jp/w/sougouwiki/"
	avNemeRoot     = "https://seesaawiki.jp/av_neme/"
)

const (
	// searchPages is how many search results are read.
	searchPages = 8
	// labelPages is how many label pages a person page's links lead to on
	// sougouwiki.
	labelPages = 4
	// remembered is how many pages' rows a site keeps between queries.
	remembered = 64
)

// The words of the wikis' pages (Peach's source_page_words).
const (
	labelIndex = "レーベル一覧"
	codeHeader = "品番"
	castHeader = "出演女優"
)

var (
	// uncertain marks a cast that is not sure; ▲ is av_neme's mark.
	uncertain = regexp.MustCompile(`[?？�▲]|不明|未確認`)
	// separators are what is left between linked names, which is not an
	// unidentified name.
	separators = regexp.MustCompile(`[\s\p{Z}\x{85}／/、,・]+|出演順`)
	photo      = regexp.MustCompile(`(?i)\.(?:jpg|png|webp)(?:\?|$)`)
	// castLabel starts a name wiki's cast line: 「出演女優:」 (av_name) or
	// 「名前(女優名)：」 (av_neme).
	castLabel = regexp.MustCompile(`^[\s\p{Z}]*(?:出演女優|名前[\s\p{Z}]*[(（]女優名[)）])[\s\p{Z}]*[:：]?`)
	// reading is a name's kana reading after it, which is not an
	// unidentified name.
	reading = regexp.MustCompile(`[（(][ぁ-ゟー\s\p{Z}]+[）)]`)
	// altSpelling is a person page's name with another writing after it;
	// the stage name is the part before.
	altSpelling = regexp.MustCompile(`^(.+?)[\s\p{Z}]*[（(][^（）()]+[）)]$`)
	whitespace  = regexp.MustCompile(`[\s\p{Z}\x{85}]+`)
	loginPath   = regexp.MustCompile(`(?i)/(?:login|signin|sign_in|users/sign_in|account/login|auth/login|age_?check)(?:[/?.]|$)`)
)

// Site is one of the wikis. Its copies share the pages it has read.
type Site struct{ w *wiki }

type wiki struct {
	config source.Config
	root   string
	// names is whether the wiki is a name wiki (av_neme): code pages'
	// tables and h5 sections instead of label tables.
	names bool
	// labels is how many label pages a person page leads to.
	labels int

	mu     sync.Mutex
	tables map[string][]row
	order  []string
}

// NewSougouwiki returns the amateur wiki.
func NewSougouwiki() Site {
	return Site{&wiki{config: SougouwikiConfig, root: sougouwikiRoot, labels: labelPages, tables: map[string][]row{}}}
}

// NewAVNeme returns av_neme.
func NewAVNeme() Site {
	return Site{&wiki{config: AVNemeConfig, root: avNemeRoot, names: true, tables: map[string][]row{}}}
}

// Config implements source.Source.
func (s Site) Config() source.Config { return s.w.config }

// Query implements source.Source: the work's row from the pages read, else
// from the pages the site search leads to.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	w := s.w
	code, ok := searchable(code)
	if !ok {
		return nil, source.Fail(source.ReasonNotFound, "%s searches only codes, not %q", w.config.Name, code)
	}
	if r, err := w.match(code); r != nil || err != nil {
		return records(r, err)
	}
	search, err := w.get(ctx, ss, w.searchURL(code))
	if err != nil {
		return nil, err
	}
	doc, err := parse(search.Body)
	if err != nil {
		return nil, source.Fail(source.ReasonParse, "search page: %v", err)
	}
	var links []string
	for box := range doc.Descendants() {
		if !hasClass(box, "result-box") {
			continue
		}
		for body := range box.Descendants() {
			if !hasClass(body, "body") {
				continue
			}
			for h3 := range body.Descendants() {
				if !isElement(h3, "h3") {
					continue
				}
				for a := range h3.Descendants() {
					if isElement(a, "a") && hasAttr(a, "href") {
						if u, err := w.pageURL(attr(a, "href")); err == nil && !slices.Contains(links, u) {
							links = append(links, u)
						}
					}
				}
			}
		}
	}
	links = w.rank(code, links)
	visits := 0
	for _, link := range links[:min(len(links), searchPages)] {
		body, err := w.load(ctx, ss, link)
		if err != nil {
			return nil, err
		}
		if r, err := w.match(code); r != nil || err != nil {
			return records(r, err)
		}
		if body == nil {
			continue
		}
		for _, target := range w.labelLinks(body) {
			if !w.read(target) {
				if visits >= w.labels {
					break
				}
				visits++
				if _, err := w.load(ctx, ss, target); err != nil {
					return nil, err
				}
			}
			if r, err := w.match(code); r != nil || err != nil {
				return records(r, err)
			}
		}
	}
	return nil, source.Fail(source.ReasonNotFound, "%s: no exact row of %s in the pages its search leads to", w.config.Name, code)
}

func records(r *row, err error) ([]source.Record, error) {
	if err != nil {
		return nil, err
	}
	return []source.Record{r.record()}, nil
}

// searchable is the code as Peach's validate_provider_code accepts it.
func searchable(code string) (string, bool) {
	raw := strings.TrimSpace(code)
	if tokyo := jav.TokyoHotCode(raw); tokyo != "" {
		return tokyo, true
	}
	raw = strings.ToUpper(raw)
	return raw, jav.IsCode(raw)
}

// pageURL accepts only a public detail page of the wiki, its EUC-JP
// percent-encoding kept.
func (w *wiki) pageURL(href string) (string, error) {
	base, err := url.Parse(w.root)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(href)
	if err != nil {
		return "", err
	}
	u := base.ResolveReference(ref)
	u.Fragment, u.RawFragment = "", ""
	if u.Scheme != "https" || u.Host != "seesaawiki.jp" || u.User != nil ||
		!strings.HasPrefix(u.EscapedPath(), base.EscapedPath()+"d/") || u.RawQuery != "" {
		return "", source.Fail(source.ReasonParse, "not a public detail page of %s: %s", w.config.Name, href)
	}
	u.ForceQuery = false
	return u.String(), nil
}

func (w *wiki) searchURL(code string) string {
	return w.root + "search?" + url.Values{"keywords": {code}}.Encode()
}

// rank orders the search results: on sougouwiki the label pages, whose
// addresses carry no percent-encoding, first; on av_neme the code's own
// page first. The rest keep the site's order.
func (w *wiki) rank(code string, links []string) []string {
	key := func(u string) bool { return strings.Contains(u, "%") }
	if w.names {
		key = func(u string) bool { return !jav.SameRelease(code, pageName(u)) }
	}
	slices.SortStableFunc(links, func(a, b string) int {
		switch ka, kb := key(a), key(b); {
		case ka == kb:
			return 0
		case !ka:
			return -1
		}
		return 1
	})
	return links
}

// pageName is a detail page's name, its EUC-JP percent-encoding decoded.
func pageName(u string) string {
	parsed, err := url.Parse(u)
	if err != nil {
		return ""
	}
	path := parsed.EscapedPath()
	if i := strings.LastIndex(path, "/d/"); i >= 0 {
		path = path[i+3:]
	}
	raw, err := url.PathUnescape(path)
	if err != nil {
		return path
	}
	return Decode([]byte(raw))
}

// get fetches a page of the wiki. A redirect anywhere but the page asked
// for, a page too large to have been read whole and a challenge are
// failures too, as Peach's WikiPages.
func (w *wiki) get(ctx context.Context, ss *source.Session, target string) (*source.Page, error) {
	p, err := ss.Get(ctx, w.config, target, nil)
	if err != nil {
		return nil, err
	}
	final, _ := url.Parse(p.URL)
	if final != nil && loginPath.MatchString(final.Path) {
		return nil, w.failed(ss, &source.Failure{Reason: source.ReasonAuthRequired, Status: 200, Message: "redirected to " + final.Path})
	}
	if asked, err := url.Parse(target); err == nil && final != nil && asked.String() != final.String() {
		return nil, source.Fail(source.ReasonParse, "%s redirected to %s, which is not verified", target, p.URL)
	}
	limit := w.config.PageLimit
	if limit == 0 {
		limit = source.DefaultPageLimit
	}
	if int64(len(p.Body)) >= limit {
		return nil, source.Fail(source.ReasonParse, "%s exceeds the page limit", target)
	}
	if bytes.Contains(p.Body, []byte("cf-chl-")) || bytes.Contains(p.Body, []byte("Just a moment")) {
		return nil, w.failed(ss, &source.Failure{Reason: source.ReasonChallenge, Status: 403, Message: "challenge page"})
	}
	return p, nil
}

// failed records a failure the session did not see with the gate.
func (w *wiki) failed(ss *source.Session, f *source.Failure) *source.Failure {
	if ss.Gate != nil {
		ss.Gate.Failed(w.config, f)
	}
	return f
}

// load reads a page's rows unless they were read, and returns its body,
// nil when the rows were read before.
func (w *wiki) load(ctx context.Context, ss *source.Session, target string) ([]byte, error) {
	if w.read(target) {
		return nil, nil
	}
	p, err := w.get(ctx, ss, target)
	if err != nil {
		return nil, err
	}
	rows, err := w.rows(&source.Page{URL: target, Body: p.Body})
	if err != nil {
		return nil, err
	}
	w.remember(target, rows)
	return p.Body, nil
}

func (w *wiki) read(target string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, ok := w.tables[target]
	return ok
}

// remember keeps a page's rows for the codes asked next, the oldest page
// forgotten past remembered.
func (w *wiki) remember(target string, rows []row) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.tables[target]; !ok {
		w.order = append(w.order, target)
	}
	w.tables[target] = rows
	for len(w.order) > remembered {
		delete(w.tables, w.order[0])
		w.order = w.order[1:]
	}
}

// match is the code's row among the pages read: nil when none has it, a
// Failure when rows of it disagree (title, cast or date).
func (w *wiki) match(code string) (*row, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var all []row
	for _, u := range w.order {
		all = append(all, w.tables[u]...)
	}
	return one(code, all)
}

func one(code string, rows []row) (*row, error) {
	var found []row
	for _, r := range rows {
		if jav.SameRelease(code, r.code) {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	first := found[0].signature()
	for _, r := range found[1:] {
		if r.signature() != first {
			return nil, source.Fail(source.ReasonParse, "conflicting rows of %s; the pages need review", code)
		}
	}
	return &found[0], nil
}

// labelLinks are the label index pages a page's user area links to.
func (w *wiki) labelLinks(body []byte) []string {
	doc, err := parse(body)
	if err != nil {
		return nil
	}
	area := userArea(doc)
	if area == nil {
		return nil
	}
	var out []string
	for a := range area.Descendants() {
		if !isElement(a, "a") || !hasAttr(a, "href") || !strings.Contains(rawText([]*html.Node{a}, nil), labelIndex) {
			continue
		}
		if u, err := w.pageURL(attr(a, "href")); err == nil {
			out = append(out, u)
		}
	}
	return out
}

// parsePage is the code's row on one page, a Failure of ReasonNotFound
// when the page has none.
func (w *wiki) parsePage(p *source.Page, code string) (*row, error) {
	code, ok := searchable(code)
	if !ok {
		return nil, source.Fail(source.ReasonNotFound, "not a code: %q", code)
	}
	rows, err := w.rows(p)
	if err != nil {
		return nil, err
	}
	r, err := one(code, rows)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, source.Fail(source.ReasonNotFound, "%s: no exact row of %s on %s", w.config.Name, code, p.URL)
	}
	return r, nil
}

// personLink is a name of the cast and the person page it links to.
type personLink struct {
	Name string `json:"name"`
	URL  string `json:"source_url"`
}

// row is a work as a page of the wiki gives it, with the evidence Peach
// keeps (wiki_evidence).
type row struct {
	source, code, url string
	title, date       string
	covers            []string
	// performers are empty unless complete.
	performers []source.Performer
	// complete is whether every name of the cast links to a person page.
	complete    bool
	links       []personLink
	actressText string
	// table is the table's ID and index the row's (sougouwiki); section
	// the h5's ID (av_neme).
	table, section string
	index          int
	notes, product string
	details        map[string]string
	entryText      string
}

func (r *row) signature() string {
	b, _ := json.Marshal(struct {
		Title      string             `json:"title"`
		Performers []source.Performer `json:"actresses"`
		Date       string             `json:"release_date"`
	}{r.title, r.performers, r.date})
	return string(b)
}

func (r *row) record() source.Record {
	return source.Record{
		Source: r.source, Code: r.code, URL: r.url, Title: r.title,
		Performers: r.performers, ReleaseDate: r.date, Covers: r.covers,
	}
}
