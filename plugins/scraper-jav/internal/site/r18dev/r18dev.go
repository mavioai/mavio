// Package r18dev reads r18.dev's work JSON, a mirror of DMM's digital
// catalog: the first official mirror of the censored and amateur chains.
// The dvd_id page is in English; the combined page gives the Japanese
// title, series, cast and genres, and only those are taken.
package r18dev

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration.
var Config = source.Config{Name: "r18dev", Label: "r18.dev", BaseURL: "https://r18.dev", Stage: source.StageMirror, PageLimit: 2 << 20}

const actressImage = "https://pics.dmm.co.jp/mono/actjpgs/"

// Site is r18.dev.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

type named struct {
	Name string `json:"name"`
}

type detail struct {
	ContentID   string `json:"content_id"`
	Title       string `json:"title"`
	Actresses   []named
	Maker       *named  `json:"maker"`
	Label       *named  `json:"label"`
	Series      *named  `json:"series"`
	Director    string  `json:"director"`
	ReleaseDate string  `json:"release_date"`
	Runtime     float64 `json:"runtime_minutes"`
	Categories  []named `json:"categories"`
	Images      struct {
		Jacket json.RawMessage `json:"jacket_image"`
	} `json:"images"`
}

type combined struct {
	ContentID string `json:"content_id"`
	TitleJA   string `json:"title_ja"`
	TitleEN   string `json:"title_en"`
	// Machine is whether the English title is a machine translation,
	// which is not kept.
	Machine  bool   `json:"title_en_is_machine_translation"`
	SeriesJA string `json:"series_name_ja"`
	// MakerID and LabelID are DMM's IDs of the maker and the label.
	MakerID   json.Number `json:"maker_id"`
	LabelID   json.Number `json:"label_id"`
	Actresses []struct {
		ID         json.Number `json:"id"`
		NameKanji  string      `json:"name_kanji"`
		NameKana   string      `json:"name_kana"`
		NameRomaji string      `json:"name_romaji"`
		ImageURL   string      `json:"image_url"`
	} `json:"actresses"`
	Categories []struct {
		NameJA string `json:"name_ja"`
		NameEN string `json:"name_en"`
	} `json:"categories"`
	Gallery []struct {
		ImageFull string `json:"image_full"`
	} `json:"gallery"`
}

func name(n *named) string {
	if n == nil {
		return ""
	}
	return n.Name
}

// Query implements source.Source.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	page, err := ss.Get(ctx, Config, Config.BaseURL+"/videos/vod/movies/detail/-/dvd_id="+url.PathEscape(code)+"/json", nil)
	if err != nil {
		return nil, err
	}
	r, cid, err := parse(page, code)
	if err != nil {
		return nil, err
	}
	// The Japanese side: without it the title, series and cast stay empty,
	// for the chain to ask the next site.
	r.Title, r.Series, r.Performers = "", "", nil
	if cid != "" {
		if p, err := ss.Get(ctx, Config, Config.BaseURL+"/videos/vod/movies/detail/-/combined="+url.PathEscape(cid)+"/json", nil); err == nil {
			var c combined
			if json.Unmarshal(p.Body, &c) == nil && c.ContentID == cid {
				japanese(&r, &c)
			}
		} else if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return []source.Record{r}, nil
}

func parse(page *source.Page, code string) (source.Record, string, error) {
	var d detail
	if err := json.Unmarshal(page.Body, &d); err != nil {
		return source.Record{}, "", source.Fail(source.ReasonParse, "not a work's JSON")
	}
	if !source.Identifies(code, d.ContentID) {
		return source.Record{}, "", source.Fail(source.ReasonParse, "r18.dev returned %s for %s", d.ContentID, code)
	}
	r := source.Record{
		Source: Config.Name, Code: code, URL: page.URL, Title: d.Title,
		Studio: name(d.Maker), Label: name(d.Label), Series: name(d.Series), Director: d.Director,
		ReleaseDate: d.ReleaseDate, Runtime: d.Runtime, Tags: []string{},
		IDs: map[string]string{"dmm_cid": d.ContentID},
	}
	for _, a := range d.Actresses {
		r.Performers = append(r.Performers, source.Performer{Name: a.Name})
	}
	for _, c := range d.Categories {
		r.Tags = append(r.Tags, c.Name)
	}
	// {"large": " ", "large2": "https://…pl.jpg"}: in order, the ones set.
	r.Covers = source.Dedupe(orderedStrings(d.Images.Jacket))
	return r, d.ContentID, nil
}

// dmmID is an ID of DMM's of the kind, or nil when r18.dev gives none.
func dmmID(kind string, id json.Number) map[string]string {
	if id == "" || id == "0" {
		return nil
	}
	return map[string]string{kind: id.String()}
}

func japanese(r *source.Record, c *combined) {
	r.Title = source.Clean(c.TitleJA)
	r.Series = source.Clean(c.SeriesJA)
	r.TitleEN = ""
	if c.TitleEN != "" && !c.Machine {
		r.TitleEN = source.Clean(c.TitleEN)
	}
	r.StudioIDs, r.LabelIDs = dmmID("dmm_maker", c.MakerID), dmmID("dmm_label", c.LabelID)
	r.Performers = nil
	for _, a := range c.Actresses {
		if a.NameKanji == "" {
			continue
		}
		p := source.Performer{Name: a.NameKanji, Kana: a.NameKana, Romaji: a.NameRomaji}
		if id := a.ID.String(); id != "" && id != "0" {
			p.IDs = map[string]string{"dmm": id}
		}
		if img := strings.TrimSpace(a.ImageURL); img != "" && !strings.ContainsAny(img, `/\`) {
			p.Thumb = actressImage + url.PathEscape(img)
		}
		r.Performers = append(r.Performers, p)
	}
	var tags []string
	for _, cat := range c.Categories {
		if n := cmpOr(cat.NameJA, cat.NameEN); n != "" {
			tags = append(tags, n)
		}
	}
	if len(tags) > 0 {
		r.Tags = tags
	}
	for _, g := range c.Gallery {
		if g.ImageFull != "" {
			r.Samples = append(r.Samples, g.ImageFull)
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// orderedStrings returns the string values of a JSON object in the order
// they are written.
func orderedStrings(raw json.RawMessage) []string {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []string
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return out
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return out
		}
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
