// Package avbase reads AVBase's work search (/works?q=<code>), a Next.js
// page whose __NEXT_DATA__ holds the works found: each with its work_id,
// its Japanese title, its actors and its listings in the shops that sell
// it (products[], from fanza, mgstage, duga…, each with its image, maker,
// label, series, date and director). One request is enough. A work's
// listings may include a compilation that contains it, whose title and
// product ID are not the work's; those are left out. AVBase gives no
// runtime.
package avbase

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: readable without logging in, the
// default interval, no cookies.
var Config = source.Config{Name: "avbase", Label: "AVBase", BaseURL: "https://www.avbase.net", Stage: source.StageCommunity}

// ProductOrder is the order of the shops a work's fields are taken from:
// FANZA first, from the same catalog as r18.dev; shops not named go last.
var ProductOrder = []string{"fanza", "mgstage", "duga"}

var (
	nextData = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__" type="application/json">(.*?)</script>`)
	dateRe   = regexp.MustCompile(`^[A-Za-z]{3} ([A-Za-z]{3}) (\d{1,2}) (\d{4})`)
	months   = map[string]int{
		"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
		"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
	}
)

// Site is AVBase.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// SearchURL is the search of a code.
func SearchURL(code string) string { return Config.BaseURL + "/works?q=" + quote(code, "/") }

// Query implements source.Source.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	page, err := ss.Get(ctx, Config, SearchURL(code), nil)
	if err != nil {
		return nil, err
	}
	r, err := parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

// ListingDate is a listing's date, "Fri May 26 2023 09:00:00 GMT+0900",
// a time in Japan whose calendar day is taken as written.
func ListingDate(raw string) string {
	m := dateRe.FindStringSubmatch(raw)
	if m == nil {
		return ""
	}
	month, ok := months[m[1]]
	if !ok {
		return ""
	}
	day, _ := strconv.Atoi(m[2])
	return fmt.Sprintf("%s-%02d-%02d", m[3], month, day)
}

type obj = map[string]any

// str is Python's str(v or ""): a string, a number as written, empty for
// null, false, zero and empty values.
func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		if f, err := v.Float64(); err == nil && f == 0 {
			return ""
		}
		return v.String()
	case bool:
		if v {
			return "True"
		}
	}
	return ""
}

func named(v any) string {
	if m, ok := v.(obj); ok {
		return strings.TrimSpace(str(m["name"]))
	}
	return ""
}

func objects(v any) []obj {
	list, _ := v.([]any)
	var out []obj
	for _, e := range list {
		if m, ok := e.(obj); ok {
			out = append(out, m)
		}
	}
	return out
}

func parse(page *source.Page, code string) (source.Record, error) {
	text := page.Text()
	var props obj
	if m := nextData.FindStringSubmatch(text); m != nil {
		dec := json.NewDecoder(strings.NewReader(m[1]))
		dec.UseNumber()
		var root obj
		if dec.Decode(&root) == nil {
			if p, ok := root["props"].(obj); ok {
				props, _ = p["pageProps"].(obj)
			}
		}
	}
	if props == nil {
		if source.Challenge(page.Body) {
			return source.Record{}, source.Fail(source.ReasonChallenge, "AVBase's page is not understood")
		}
		return source.Record{}, source.Fail(source.ReasonParse, "AVBase's page is not understood")
	}
	var work obj
	for _, w := range objects(props["works"]) {
		if jav.SameRelease(code, str(w["work_id"])) {
			work = w
			break
		}
	}
	if work == nil {
		return source.Record{}, source.Fail(source.ReasonNotFound, "AVBase does not have the code")
	}
	products := ownProducts(code, work)
	first := func(pick func(obj) string) string {
		for _, p := range products {
			if v := pick(p); v != "" {
				return v
			}
		}
		return ""
	}
	r := source.Record{
		Source: Config.Name, Code: cmpOr(str(work["work_id"]), code), URL: workURL(work),
		Title:    cmpOr(first(func(p obj) string { return strings.TrimSpace(str(p["title"])) }), strings.TrimSpace(str(work["title"]))),
		Studio:   first(func(p obj) string { return named(p["maker"]) }),
		Label:    first(func(p obj) string { return named(p["label"]) }),
		Series:   first(func(p obj) string { return named(p["series"]) }),
		Director: first(func(p obj) string { info, _ := p["iteminfo"].(obj); return strings.TrimSpace(str(info["director"])) }),
		Covers:   covers(code, products),
	}
	for _, a := range objects(work["actors"]) {
		if n := named(a); n != "" {
			r.Performers = append(r.Performers, source.Performer{Name: n})
		}
	}
	if len(products) > 0 {
		r.ReleaseDate = ListingDate(str(products[0]["date"]))
	} else {
		r.ReleaseDate = ListingDate(str(work["min_date"]))
	}
	return r, nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func workURL(work obj) string {
	key := str(work["work_id"])
	if p := str(work["prefix"]); p != "" {
		key = p + ":" + key
	}
	return Config.BaseURL + "/works/" + quote(key, ":")
}

// ownProducts are the work's own listings, in ProductOrder. A product ID
// that is the code decides; equal titles are the fallback only when no
// product ID is: a work's title may be a compilation's (259LUXU-1514's is
// the FANZA compilation 118sng013's), while DUGA's own IDs (prestige-6584)
// have nothing to do with the code.
func ownProducts(code string, work obj) []obj {
	products := objects(work["products"])
	var own []obj
	for _, p := range products {
		if source.Identifies(code, str(p["product_id"])) {
			own = append(own, p)
		}
	}
	if len(own) == 0 {
		title := strings.TrimSpace(str(work["title"]))
		for _, p := range products {
			if strings.TrimSpace(str(p["title"])) == title {
				own = append(own, p)
			}
		}
	}
	rank := func(p obj) int {
		if i := slices.Index(ProductOrder, str(p["source"])); i >= 0 {
			return i
		}
		return len(ProductOrder)
	}
	slices.SortStableFunc(own, func(a, b obj) int { return rank(a) - rank(b) })
	return own
}

func covers(code string, products []obj) []string {
	var urls []string
	for _, p := range products {
		u := strings.TrimSpace(str(p["image_url"]))
		if strings.HasPrefix(u, "https://") && !thumbnail.MatchString(u) && !CrossProductCover(code, u) {
			urls = append(urls, u)
		}
	}
	return source.Dedupe(urls)
}

// thumbnail matches the URLs of thumbnails, which are not covers.
var thumbnail = regexp.MustCompile(`(?i)(thumb|small|icon|/ts/|-s\d|_s\.)`)

var (
	dmmCID     = regexp.MustCompile(`(?i)/(?:pics_dig/|dig/)?(?:digital/(?:video|amateur)|mono/movie)(?:/adult)?/([^/]+)/`)
	codeNumber = regexp.MustCompile(`(\d+)\D*$`)
	cidNumber  = regexp.MustCompile(`(\d+)[a-z]*$`)
	digitRun   = regexp.MustCompile(`\d+`)
	uploadHash = regexp.MustCompile(`(?i)[0-9a-f]{13,}`)
	digitLabel = regexp.MustCompile(`^(?:CW3D2DBD|S2MCR|S2M|T28|T38)-\d{2,5}$`)
	nonLetter  = regexp.MustCompile(`[^A-Z]`)
)

// shortSerialPrefixes keep a short number as written (MCDV-24 is not
// MCDV-024); serialWidths are the labels padded to a width other than 3.
var (
	shortSerialPrefixes = []string{"MCDV"}
	serialWidths        = map[string]int{"HEYZO": 4, "S2MCR": 2, "CW3D2DBD": 2}
)

// CrossProductCover reports whether the URL is another work's cover: an
// amateur code linked to a DVD compilation on AVBase (259LUXU-1475's
// picture is SNG-021's sleeve, 118sng021), or an FC2 picture named after
// another work.
func CrossProductCover(code, u string) bool {
	path := u
	if p, err := url.Parse(u); err == nil {
		path = p.Path
	}
	if fc2NamesAnotherWork(code, path) {
		return true
	}
	stem := letterStem(code)
	m := dmmCID.FindStringSubmatch(path)
	if stem == "" || m == nil {
		return false
	}
	cid := strings.ToLower(m[1])
	i := strings.Index(cid, stem)
	if i < 0 {
		return true
	}
	want, got := codeNumber.FindStringSubmatch(code), cidNumber.FindStringSubmatch(cid[i+len(stem):])
	return want != nil && got != nil && codeSerial(stem, want[1]) != codeSerial(stem, got[1])
}

func fc2NamesAnotherWork(code, path string) bool {
	key := jav.Normalize(code)
	if !strings.HasPrefix(key, "FC2") {
		return false
	}
	wanted := codeNumber.FindStringSubmatch(key)
	name := uploadHash.ReplaceAllString(path[strings.LastIndex(path, "/")+1:], "")
	var numbers []int
	for _, run := range digitRun.FindAllString(name, -1) {
		if len(run) >= 5 && len(run) <= 7 {
			n, _ := strconv.Atoi(run)
			numbers = append(numbers, n)
		}
	}
	if wanted == nil || len(numbers) == 0 {
		return false
	}
	n, _ := strconv.Atoi(wanted[1])
	return !slices.Contains(numbers, n)
}

// letterStem is the code's letters, as they appear in a DMM cid (ABW-232
// is abw).
func letterStem(code string) string {
	v := jav.Normalize(code)
	if v == "" || strings.HasPrefix(v, "FC2") {
		return ""
	}
	head, _, _ := strings.Cut(v, "-")
	if digitLabel.MatchString(v) {
		return strings.ToLower(head)
	}
	return strings.ToLower(nonLetter.ReplaceAllString(head, ""))
}

// codeSerial is the number as a code writes it: padded to three digits,
// or the label's width, a short serial prefix's short number as written.
func codeSerial(letters, digits string) string {
	if len(digits) < 3 && slices.Contains(shortSerialPrefixes, strings.ToUpper(letters)) {
		return digits
	}
	width, ok := serialWidths[strings.ToUpper(letters)]
	if !ok {
		width = 3
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return digits
	}
	return fmt.Sprintf("%0*d", width, n)
}

// quote escapes s as Python's urllib.parse.quote(s, safe): everything but
// letters, digits, "_.-~" and the safe characters.
func quote(s, safe string) string {
	var b bytes.Buffer
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~"+safe, c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
