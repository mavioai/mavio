// Package fc2cmadb reads fc2cmadb's article pages: a mirror of FC2 that
// keeps delisted products, and whose comments carry the performer and
// equivalence markings its users maintain.
//
// The site is Laravel with Inertia: the whole props tree is in a
// <script type="application/json">, its fields matching the shop page's.
// The cover is the same storage file as the shop's, sometimes behind the
// thumbnail service, which fc2.StorageOriginal unwraps; the site's own
// placeholder is no cover. The performers are a deferred Inertia prop,
// absent from the page's HTML: a second request, naming the page's own
// version, asks for that prop alone. Requests carry the cookie of the
// plugin's settings, as the page a logged-in user sees.
//
// The comment markings (`2724256　未歩なな`, a name followed by article
// links, and equivalences like `3312576-4 = 2471432`) are parsed by
// ParsePerformers and ParseEquivalences.
package fc2cmadb

import (
	"context"
	"strings"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/site/fc2"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: a community site, as its users
// maintain the titles and tags; the default interval.
var Config = source.Config{
	Name: "fc2cmadb", Label: "FC2CMADB", BaseURL: "https://fc2cmadb.com",
	Stage: source.StageCommunity, Cookie: true, PageLimit: fc2.PageLimit,
}

// Component is the Inertia component of an article page; a product the
// site does not have answers Error.
const Component = "Articles/Show"

// ArticleURL returns the code's article page, empty without a shop number.
func ArticleURL(code string) string {
	if v := fc2.VideoID(code); v != "" {
		return Config.BaseURL + "/articles/" + v
	}
	return ""
}

// InertiaPage returns the page's Inertia data (component, version, props),
// nil when it has none. The page is UTF-8.
func InertiaPage(body []byte) map[string]any {
	doc, err := source.ParseHTML(body)
	if err != nil {
		return nil
	}
	for _, m := range fc2.ScriptJSON(doc, "application/json") {
		if _, ok := m["props"].(map[string]any); ok {
			return m
		}
	}
	return nil
}

// InertiaProps returns the page's Inertia props, nil when it has none.
func InertiaProps(body []byte) map[string]any {
	p, _ := InertiaPage(body)["props"].(map[string]any)
	return p
}

// PartialHeaders returns the headers asking the page again for its
// performers alone, nil when it is not an article page. The version is
// the page's own, as a stale one gets the whole page.
func PartialHeaders(body []byte) map[string]string {
	page := InertiaPage(body)
	version := strings.TrimSpace(fc2.String(page["version"]))
	if version == "" || strings.TrimSpace(fc2.String(page["component"])) != Component {
		return nil
	}
	return map[string]string{
		"X-Inertia":                   "true",
		"X-Inertia-Version":           version,
		"X-Inertia-Partial-Component": Component,
		"X-Inertia-Partial-Data":      "actresses",
		"Accept":                      "text/html, application/xhtml+xml",
	}
}

// ParseActresses reads the partial response's performers, each once by
// name, with the site's person ID as IDs["fc2cmadb"]. The aliases the site
// lists (alias_name), which mix in the sellers' product names, are not
// kept: a Performer has no field for them.
func ParseActresses(payload []byte) []source.Performer {
	var data map[string]any
	if fc2.Decode(payload, &data) != nil {
		return nil
	}
	props, _ := data["props"].(map[string]any)
	listed, _ := props["actresses"].([]any)
	var out []source.Performer
	seen := map[string]bool{}
	for _, one := range listed {
		m, ok := one.(map[string]any)
		if !ok {
			continue
		}
		name := strings.TrimSpace(fc2.String(m["name"]))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		p := source.Performer{Name: name}
		if id := strings.TrimSpace(fc2.String(m["id"])); id != "" && strings.Trim(id, "0123456789") == "" {
			p.IDs = map[string]string{Config.Name: id}
		}
		out = append(out, p)
	}
	return out
}

// Site is fc2cmadb.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// Query implements source.Source: the article page, then its performers.
// A failed second request keeps the rest, the most complete record of
// the chain, without performers.
func (Site) Query(ctx context.Context, s *source.Session, code string) ([]source.Record, error) {
	u := ArticleURL(code)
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
	if h := PartialHeaders(page.Body); h != nil {
		h["Referer"] = page.URL
		partial, err := s.Get(ctx, Config, page.URL, h)
		switch {
		case err == nil:
			r.Performers = ParseActresses(partial.Body)
		case ctx.Err() != nil:
			return nil, ctx.Err()
		}
	}
	return []source.Record{r}, nil
}

// Parse reads an article page; another product's page is not found. The
// performers are not on it.
func Parse(page *source.Page, code string) (source.Record, error) {
	wanted := fc2.VideoID(code)
	if wanted == "" {
		return source.Record{}, fc2.Unrecognised()
	}
	article, ok := InertiaProps(page.Body)["article"].(map[string]any)
	if !ok || strings.TrimSpace(fc2.String(article["video_id"])) != wanted {
		return source.Record{}, fc2.NotListed(Config)
	}
	writer, _ := article["writer"].(map[string]any)
	var tags []string
	if list, ok := article["tags"].([]any); ok {
		for _, t := range list {
			m, _ := t.(map[string]any)
			tags = append(tags, strings.TrimSpace(fc2.String(m["name"])))
		}
	}
	return fc2.NewRecord(Config, wanted, Config.BaseURL+"/articles/"+wanted, fc2.Fields{
		Title:       strings.TrimSpace(fc2.String(article["title"])),
		ReleaseDate: strings.TrimSpace(fc2.String(article["release_date"])),
		Runtime:     fc2.RuntimeMinutes(fc2.String(article["duration"])),
		Label:       strings.TrimSpace(fc2.String(writer["name"])),
		Tags:        tags,
		Covers:      []string{fc2.StorageOriginal(fc2.String(article["image_url"]))},
	}), nil
}
