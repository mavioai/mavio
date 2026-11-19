// Package dmm reads DMM / FANZA's own catalog through its GraphQL API
// (api.video.dmm.co.jp, the one behind video.dmm.co.jp's product pages):
// the official fallback of the censored chain after r18.dev, which mirrors
// most of it but not all.
//
// A work's product ID (cid) is guessed from the code first, the letters
// lowercased and the number padded to five digits (SSIS-057 is ssis00057);
// when DMM has no such cid, the catalog is searched by "letters number" and
// only cids whose letters and number both match are tried, the plain ones
// before the suffixed (an AI remaster, 48midv00012ai, after midv00012).
// Every detail is checked against the code by its cid and makerContentId.
package dmm

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: no cookies, the default interval, a
// response of a few KiB under a 1 MiB cap.
var Config = source.Config{
	Name: "dmm", Label: "DMM / FANZA", BaseURL: "https://api.video.dmm.co.jp",
	Stage: source.StageOfficial, PageLimit: 1 << 20,
}

// GraphQLPath is the API's path under the base URL.
const GraphQLPath = "/graphql"

// ContentPage is the product page people see, the record's URL, followed by
// the cid, escaped.
const ContentPage = "https://video.dmm.co.jp/av/content/?id="

// DetailQuery is the query of a product.
const DetailQuery = "query PeachContent($id: ID!) { ppvContent(id: $id) { id title description makerContentId makerReleasedAt" +
	" duration maker { id name } label { id name } series { id name } actresses { id name }" +
	" directors { id name } genres { id name } packageImage { largeUrl mediumUrl } sampleImages { imageUrl } } }"

// SearchQuery is the query of a search by keyword.
const SearchQuery = "query PeachSearch($limit: Int!, $sort: ContentSearchPPVSort!, $queryWord: String)" +
	" { legacySearchPPV(limit: $limit, sort: $sort, queryWord: $queryWord) { result { contents { id } } } }"

// SearchLimit is how many results a search asks for: sorted by release
// date, ssis00057 is the 11th result of "SSIS 057".
const SearchLimit = 30

// DetailAttempts is how many search hits are checked at most: "MIDV 012"
// finds both midv00012 and the AI remaster 48midv00012ai.
const DetailAttempts = 2

var headers = map[string]string{"Content-Type": "application/json", "Accept": "application/json"}

// jst is Japan's time: makerReleasedAt is midnight there, written in UTC.
var jst = time.FixedZone("JST", 9*3600)

// Site is DMM.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// Endpoint is the GraphQL API's address.
func Endpoint() string { return Config.BaseURL + GraphQLPath }

// ContentURL is the product page of a cid.
func ContentURL(cid string) string { return ContentPage + quote(cid) }

var (
	codeShape = regexp.MustCompile(`^(\d{3})?([A-Z]{2,8})-?(\d{1,5})([A-Z]{0,2})$`)
	cidShape  = regexp.MustCompile(`^(?:h_\d+|\d+)?([a-z]+)(\d+)([a-z]*)$`)
	serial    = regexp.MustCompile(`^(\d+)([A-Z]*)$`)
)

// Parts are a code's parts: its numeric prefix, its letters, and its
// number with its trailing letters as written (DANDY-851C is "", "DANDY",
// "851C").
type Parts struct {
	Prefix, Letters, Number string
}

// CodeParts splits a code, false when it is not a code DMM can be asked.
func CodeParts(code string) (Parts, bool) {
	m := codeShape.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(code)))
	if m == nil {
		return Parts{}, false
	}
	return Parts{Prefix: m[1], Letters: m[2], Number: m[3] + m[4]}, true
}

// GuessedCID is the cid DMM most often gives the code: the letters
// lowercased, the number padded to five digits; empty when there is none.
func GuessedCID(code string) string {
	p, ok := CodeParts(code)
	if !ok {
		return ""
	}
	m := serial.FindStringSubmatch(p.Number)
	n, _ := strconv.Atoi(m[1])
	return p.Prefix + strings.ToLower(p.Letters) + pad5(n) + strings.ToLower(m[2])
}

func pad5(n int) string {
	s := strconv.Itoa(n)
	if len(s) < 5 {
		s = strings.Repeat("0", 5-len(s)) + s
	}
	return s
}

// MatchingCIDs returns the cids among a search's results whose letters and
// number are the code's, the ones without a suffix first, in the results'
// order otherwise.
func MatchingCIDs(code string, cids []string) []string {
	p, ok := CodeParts(code)
	if !ok {
		return nil
	}
	sm := serial.FindStringSubmatch(p.Number)
	want, _ := strconv.Atoi(sm[1])
	type hit struct {
		suffixed bool
		cid      string
	}
	var found []hit
	for _, cid := range cids {
		text := strings.ToLower(cid)
		m := cidShape.FindStringSubmatch(text)
		if m == nil || m[1] != strings.ToLower(p.Letters) {
			continue
		}
		if n, err := strconv.Atoi(m[2]); err != nil || n != want {
			continue
		}
		if sm[2] != "" && m[3] != strings.ToLower(sm[2]) {
			continue
		}
		if p.Prefix != "" && !strings.HasPrefix(text, p.Prefix) {
			continue
		}
		found = append(found, hit{m[3] != "", cid})
	}
	slices.SortStableFunc(found, func(a, b hit) int {
		switch {
		case a.suffixed == b.suffixed:
			return 0
		case a.suffixed:
			return 1
		}
		return -1
	})
	out := make([]string, len(found))
	for i, h := range found {
		out[i] = h.cid
	}
	return out
}

// ReleaseDate is makerReleasedAt as a day in Japan; its first ten
// characters when it is not a time.
func ReleaseDate(value string) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return t.In(jst).Format(time.DateOnly)
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04:05", time.DateOnly} {
		if t, err := time.Parse(layout, text); err == nil {
			return t.Format(time.DateOnly)
		}
	}
	r := []rune(text)
	return string(r[:min(len(r), 10)])
}

// text is a JSON value read as Python's str(value or ""): a string, a
// number written as it is, empty for null and false.
type text string

func (t *text) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch v := v.(type) {
	case string:
		*t = text(v)
	case float64:
		if v != 0 {
			*t = text(strconv.FormatFloat(v, 'f', -1, 64))
		}
	case bool:
		if v {
			*t = "True"
		}
	}
	return nil
}

// idOf returns a named thing's ID keyed by kind, nil when it has none.
func idOf(kind string, n *named) map[string]string {
	if n == nil || n.ID == "" {
		return nil
	}
	return map[string]string{kind: string(n.ID)}
}

type named struct {
	ID   text `json:"id"`
	Name text `json:"name"`
}

type item struct {
	ID              text     `json:"id"`
	Title           text     `json:"title"`
	Description     text     `json:"description"`
	MakerContentID  text     `json:"makerContentId"`
	MakerReleasedAt text     `json:"makerReleasedAt"`
	Duration        any      `json:"duration"`
	Maker           *named   `json:"maker"`
	Label           *named   `json:"label"`
	Series          *named   `json:"series"`
	Actresses       []*named `json:"actresses"`
	Directors       []*named `json:"directors"`
	Genres          []*named `json:"genres"`
	PackageImage    *struct {
		LargeURL text `json:"largeUrl"`
	} `json:"packageImage"`
	SampleImages []*struct {
		ImageURL text `json:"imageUrl"`
	} `json:"sampleImages"`
}

func name(n *named) string {
	if n == nil {
		return ""
	}
	return string(n.Name)
}

func rows(ns []*named) []*named {
	var out []*named
	for _, n := range ns {
		if n != nil && n.Name != "" {
			out = append(out, n)
		}
	}
	return out
}

// Query implements source.Source.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	if _, ok := CodeParts(code); !ok {
		return nil, source.Fail(source.ReasonNotFound, "not a code DMM can be asked")
	}
	guess := GuessedCID(code)
	raw, err := identified(ctx, ss, code, guess)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		cids, err := search(ctx, ss, code)
		if err != nil {
			return nil, err
		}
		cids = slices.DeleteFunc(cids, func(c string) bool { return c == guess })
		for _, cid := range cids[:min(len(cids), DetailAttempts)] {
			if raw, err = identified(ctx, ss, code, cid); err != nil {
				return nil, err
			}
			if raw != nil {
				break
			}
		}
	}
	if raw == nil {
		return nil, source.Fail(source.ReasonNotFound, "DMM does not have the code")
	}
	var head item
	_ = json.Unmarshal(raw, &head)
	r, err := parse(raw, ContentURL(string(head.ID)), code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

// graphql posts a query and returns its data; a reply that is not JSON or
// a refused query (errors and no data) is a parse failure.
func graphql(ctx context.Context, ss *source.Session, body []byte) (map[string]json.RawMessage, error) {
	page, err := ss.Post(ctx, Config, Endpoint(), body, headers)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(page.Body, &raw); err != nil || raw == nil {
		return nil, source.Fail(source.ReasonParse, "DMM did not return a work's JSON")
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(raw["data"], &data) != nil || data == nil {
		var errs []struct {
			Message text `json:"message"`
		}
		_ = json.Unmarshal(raw["errors"], &errs)
		if len(errs) > 0 && errs[0].Message != "" {
			return nil, source.Fail(source.ReasonParse, "DMM refused the query: %s", errs[0].Message)
		}
		return nil, source.Fail(source.ReasonParse, "DMM refused the query")
	}
	return data, nil
}

// identified returns the product of the cid when it is the code's, nil
// when DMM has no such cid or it is another work's.
func identified(ctx context.Context, ss *source.Session, code, cid string) (json.RawMessage, error) {
	data, err := graphql(ctx, ss, detailBody(cid))
	if err != nil {
		return nil, err
	}
	raw := data["ppvContent"]
	var it item
	if json.Unmarshal(raw, &it) != nil || it.ID == "" {
		return nil, nil
	}
	if !source.Identifies(code, string(it.ID), string(it.MakerContentID)) {
		return nil, nil
	}
	return raw, nil
}

// search returns the matching cids of a search by "letters number". Under
// a region restriction the API answers an empty list, as for a code it
// does not have.
func search(ctx context.Context, ss *source.Session, code string) ([]string, error) {
	p, _ := CodeParts(code)
	data, err := graphql(ctx, ss, searchBody(p.Letters+" "+p.Number))
	if err != nil {
		return nil, err
	}
	var result struct {
		Result *struct {
			Contents []*struct {
				ID text `json:"id"`
			} `json:"contents"`
		} `json:"result"`
	}
	_ = json.Unmarshal(data["legacySearchPPV"], &result)
	var cids []string
	if result.Result != nil {
		for _, c := range result.Result.Contents {
			if c != nil {
				cids = append(cids, string(c.ID))
			}
		}
	}
	return MatchingCIDs(code, cids), nil
}

// detailBody and searchBody are the request bodies as Peach writes them
// (Python's json.dumps), byte for byte.
func detailBody(cid string) []byte {
	return []byte(`{"query": ` + pyString(DetailQuery) + `, "variables": {"id": ` + pyString(cid) + `}}`)
}

func searchBody(word string) []byte {
	return []byte(`{"query": ` + pyString(SearchQuery) + `, "variables": {"limit": ` + strconv.Itoa(SearchLimit) +
		`, "sort": "RELEASE_DATE", "queryWord": ` + pyString(word) + `}}`)
}

func parse(body []byte, pageURL, code string) (source.Record, error) {
	var it item
	if err := json.Unmarshal(body, &it); err != nil || it.ID == "" {
		return source.Record{}, source.Fail(source.ReasonParse, "DMM did not return a work's JSON")
	}
	cid := string(it.ID)
	if !source.Identifies(code, cid, string(it.MakerContentID)) {
		return source.Record{}, source.Fail(source.ReasonParse, "DMM returned %s for %s", cid, code)
	}
	r := source.Record{
		Source: Config.Name, Code: code, URL: pageURL, Title: string(it.Title), Overview: string(it.Description),
		Studio: name(it.Maker), Label: name(it.Label), Series: name(it.Series),
		ReleaseDate: ReleaseDate(string(it.MakerReleasedAt)), Tags: []string{},
		IDs: map[string]string{"dmm_cid": cid}, StudioIDs: idOf("dmm_maker", it.Maker), LabelIDs: idOf("dmm_label", it.Label),
	}
	for _, a := range rows(it.Actresses) {
		p := source.Performer{Name: string(a.Name)}
		if a.ID != "" {
			p.IDs = map[string]string{"dmm": string(a.ID)}
		}
		r.Performers = append(r.Performers, p)
	}
	if ds := rows(it.Directors); len(ds) > 0 {
		r.Director = string(ds[0].Name)
	}
	if d, ok := it.Duration.(float64); ok && d > 0 {
		r.Runtime, _ = strconv.ParseFloat(strconv.FormatFloat(d/60, 'f', 2, 64), 64)
	}
	for _, g := range rows(it.Genres) {
		r.Tags = append(r.Tags, string(g.Name))
	}
	if it.PackageImage != nil && it.PackageImage.LargeURL != "" {
		r.Covers = []string{string(it.PackageImage.LargeURL)}
	}
	for _, s := range it.SampleImages {
		if s != nil && s.ImageURL != "" {
			r.Samples = append(r.Samples, string(s.ImageURL))
		}
	}
	return r, nil
}

// pyString writes s as Python's json.dumps does with ensure_ascii: every
// character outside printable ASCII escaped as \uXXXX.
func pyString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			writeU(&b, 0xd800+(r>>10))
			writeU(&b, 0xdc00+(r&0x3ff))
		default:
			writeU(&b, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func writeU(b *strings.Builder, r rune) {
	h := strconv.FormatInt(int64(r), 16)
	b.WriteString(`\u` + strings.Repeat("0", 4-len(h)) + h)
}

// quote escapes s as Python's urllib.parse.quote(s, safe=""): everything
// but letters, digits and "_.-~".
func quote(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)|0x100, 16)[1:]))
		}
	}
	return b.String()
}
