// Package onepondo reads 1pondo.tv's own work JSON,
// /dyn/phpauto/movie_details/movie_id/<id>.json: the title, description,
// cast in Japanese and romaji, series, release date, runtime and the site's
// tags, without credentials. A withdrawn work answers 404. 1pondo and
// Caribbeancom both number by MMDDYY_nnn, so the site is asked only when
// local evidence names 1pondo (Applies), and the returned MovieID is
// checked.
//
// Ported from Peach's sources/onepondo.py.
package onepondo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration.
var Config = source.Config{Name: "1pondo", Label: Studio, BaseURL: "https://www.1pondo.tv", Stage: source.StageOfficial, PageLimit: 1 << 20}

// Studio is the studio every 1pondo work is recorded under.
const Studio = "一本道"

// marks are 1pondo's writings in paths, file names and studios.
// IDKey is the key of a work's ID on 1pondo; external ID keys start with
// a letter.
const IDKey = "onepondo"

var marks = []string{"1pon", "一本道", "1pondo"}

var dated = regexp.MustCompile(`^(\d{6})[-_](\d{2,4})$`)

// Site is 1pondo.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// Applies reports whether the site is asked for the code: the code is a
// dated 1pondo-shaped code and the evidence (the lookup's name and other
// local text) names 1pondo.
func (Site) Applies(code string, evidence []string) bool {
	return movieID(code) != "" && namesThisStudio(evidence...)
}

// movieID is the site's movie ID of a code, empty when the code is not dated.
func movieID(code string) string {
	m := dated.FindStringSubmatch(strings.TrimSpace(code))
	if m == nil || !jav.IsUncensoredCode(m[1]+"_"+m[2]) {
		return ""
	}
	return m[1] + "_" + m[2]
}

// namesThisStudio reports whether any of the texts says the work is 1pondo's.
func namesThisStudio(evidence ...string) bool {
	text := strings.ToLower(strings.Join(evidence, " "))
	for _, m := range marks {
		if strings.Contains(text, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

func detailURL(code string) string {
	if id := movieID(code); id != "" {
		return Config.BaseURL + "/dyn/phpauto/movie_details/movie_id/" + id + ".json"
	}
	return ""
}

func pageURL(id string) string { return Config.BaseURL + "/movies/" + id + "/" }

func unrecognised() *source.Failure {
	return source.Fail(source.ReasonNotFound, "not a 1pondo code")
}

// Query implements source.Source.
func (Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	u := detailURL(code)
	if u == "" {
		return nil, unrecognised()
	}
	page, err := ss.Get(ctx, Config, u, nil)
	if err != nil {
		if source.ReasonOf(err) == source.ReasonNotFound {
			return nil, source.Fail(source.ReasonNotFound, "1pondo does not have the work")
		}
		return nil, err
	}
	r, err := parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

// str is Python's str(value or "").strip().
func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case bool:
		if !x {
			return ""
		}
		return "True"
	case float64:
		if x == 0 {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(x))
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func strs(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, str(x))
	}
	return out
}

func parse(page *source.Page, code string) (source.Record, error) {
	wanted := movieID(code)
	if wanted == "" {
		return source.Record{}, unrecognised()
	}
	var raw any
	if err := json.Unmarshal(page.Body, &raw); err != nil {
		return source.Record{}, source.Fail(source.ReasonParse, "1pondo did not return a work's JSON")
	}
	m, ok := raw.(map[string]any)
	if !ok || str(m["MovieID"]) != wanted {
		return source.Record{}, source.Fail(source.ReasonNotFound, "1pondo's movie ID is not %s", wanted)
	}
	r := source.Record{
		Source: Config.Name, Code: wanted, URL: pageURL(wanted),
		Title: str(m["Title"]), Overview: str(m["Desc"]),
		Performers: performers(m), Studio: Studio, Series: str(m["Series"]),
		ReleaseDate: str(m["Release"]), Tags: []string{},
		IDs: map[string]string{IDKey: wanted},
	}
	// The site counts seconds.
	if d, ok := m["Duration"].(float64); ok && d > 0 {
		r.Runtime = math.Round(d/60*100) / 100
	}
	for _, t := range strs(m["UCNAME"]) {
		if t != "" {
			r.Tags = append(r.Tags, t)
		}
	}
	// The 16:9 still; the four Thumb fields are one address.
	for _, f := range []string{"ThumbUltra", "ThumbHigh", "ThumbMed", "ThumbLow", "MovieThumb"} {
		if u := str(m[f]); u != "" {
			r.Covers = []string{u}
			break
		}
	}
	return r, nil
}

// performers are the Japanese names, with the romaji at the same index.
func performers(m map[string]any) []source.Performer {
	var japanese []string
	for _, n := range strs(m["ActressesJa"]) {
		if n != "" {
			japanese = append(japanese, n)
		}
	}
	english := strs(m["ActressesEn"])
	if len(japanese) == 0 {
		if n := str(m["Actor"]); n != "" {
			japanese = []string{n}
		}
	}
	var out []source.Performer
	for i, n := range japanese {
		p := source.Performer{Name: n}
		if i < len(english) {
			p.Romaji = english[i]
		}
		out = append(out, p)
	}
	return out
}
