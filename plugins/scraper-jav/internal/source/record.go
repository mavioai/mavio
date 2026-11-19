package source

import (
	"context"
	"strings"
)

// Performer is a performer a site credits.
type Performer struct {
	// Name is the performer's Japanese stage name.
	Name   string `json:"japanese_name"`
	Kana   string `json:"name_kana,omitempty"`
	Romaji string `json:"name_romaji,omitempty"`
	// Chinese is the name in Chinese, which JavDB gives.
	Chinese string `json:"name_zh,omitempty"`
	// ID is the performer's ID on the site, keyed by the site's ID kind
	// ("dmm", "javdb", …).
	IDs map[string]string `json:"ids,omitempty"`
	// Thumb is the performer's headshot on the site.
	Thumb string `json:"thumb_url,omitempty"`
	// Aliases are the performer's other names the site lists.
	Aliases []string `json:"aliases,omitempty"`
	// Male is whether the site lists the performer as an actor.
	Male bool `json:"male,omitempty"`
}

// Record is a work as a site gives it. Fields the site does not have are
// empty.
type Record struct {
	// Source is the site's name.
	Source string
	// Code is the code as the site writes it, which identifies the work.
	Code string
	URL  string
	// Title is the Japanese title.
	Title string
	// TitleZH and TitleEN are the work's titles in Chinese and English.
	TitleZH, TitleEN string
	Overview         string
	Performers       []Performer
	// Studio is the maker (メーカー).
	Studio, Label, Series, Director string
	// StudioIDs and LabelIDs are the maker's and the label's IDs on the
	// site, keyed by ID kind ("dmm_maker", "dmm_label").
	StudioIDs, LabelIDs map[string]string
	// ReleaseDate is an ISO 8601 calendar date.
	ReleaseDate string
	// Runtime is in minutes.
	Runtime float64
	// Tags are the site's genre words; nil when the site gives none, empty
	// when it gives them and there are none.
	Tags []string
	// Covers are the cover's URLs, the best first: landscape covers, or
	// portrait ones when Portrait.
	Covers []string
	// Portrait is whether Covers are portrait posters, which are used as
	// they are.
	Portrait bool
	// Samples are the URLs of sample images.
	Samples []string
	// IDs are the work's IDs on the site, keyed by ID kind ("dmm_cid",
	// "javdb", …).
	IDs map[string]string
	// Rating is the site's community rating, 0–10, and its votes.
	Rating float64
	Votes  int
}

// Source is a site.
type Source interface {
	// Config returns the site's configuration.
	Config() Config
	// Query returns the site's records of the code, the best first; a
	// Failure when it has none.
	Query(ctx context.Context, s *Session, code string) ([]Record, error)
}

// Clean collapses runs of white space and trims the text.
func Clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// Dedupe returns the non-empty values of vs, trimmed, each once, in order.
func Dedupe(vs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range vs {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
