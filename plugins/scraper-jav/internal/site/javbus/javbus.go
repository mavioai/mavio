// Package javbus reads JavBus's work page, /<code>: its fields are lines
// such as <p><span class="header">識別碼:</span> …</p>, its cover the
// bigImage link and its actresses the star-name blocks. The site has an
// age gate, passed with the cookie of the plugin's settings; the gate page
// has no 識別碼 line. JavBus answers a code it does not have with its first
// near match, so the code read back from the page must be the one asked.
package javbus

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// Config is the site's configuration: the default interval; the age gate
// is passed with a cookie.
var Config = source.Config{Name: "javbus", Label: "JavBus", BaseURL: "https://www.javbus.com", Stage: source.StageCommunity, Cookie: true}

// The labels of the work page's fields, Peach's JAVBUS_FIELDS.
const (
	FieldCode        = "識別碼"
	FieldRuntime     = "長度"
	FieldStudio      = "製作商"
	FieldLabel       = "發行商"
	FieldSeries      = "系列"
	FieldDirector    = "導演"
	FieldReleaseDate = "發行日期"
)

var (
	field   = regexp.MustCompile(`(?s)<p><span class="header">([^<:：]+)[:：]</span>(.*?)</p>`)
	heading = regexp.MustCompile(`<h3>([^<]*)</h3>`)
	cover   = regexp.MustCompile(`<a class="bigImage" href="([^"]+)"`)
	actress = regexp.MustCompile(`<div class="star-name"><a[^>]*>([^<]+)</a>`)
	number  = regexp.MustCompile(`\d+`)
)

// Site is JavBus.
type Site struct{}

// New returns the site.
func New() Site { return Site{} }

// Config implements source.Source.
func (Site) Config() source.Config { return Config }

// WorkURL is the work page of a code.
func WorkURL(code string) string { return Config.BaseURL + "/" + quote(code) }

// AcceptLanguage is the language JavBus is asked in: the fields' labels
// are its Chinese ones. Peach's scraping transport sets it on every request
// to the site, its cover images too.
const AcceptLanguage = "zh-CN,zh;q=0.9"

// Query implements source.Source. A 404 is the session's ReasonNotFound.
func (s Site) Query(ctx context.Context, ss *source.Session, code string) ([]source.Record, error) {
	page, err := ss.Get(ctx, Config, WorkURL(code), map[string]string{"Accept-Language": AcceptLanguage})
	if err != nil {
		return nil, err
	}
	r, err := parse(page, code)
	if err != nil {
		return nil, err
	}
	return []source.Record{r}, nil
}

func parse(page *source.Page, code string) (source.Record, error) {
	text := page.Text()
	fields := map[string]string{}
	for _, m := range field.FindAllStringSubmatch(text, -1) {
		fields[source.StripTags(m[1])] = source.StripTags(m[2])
	}
	shown := strings.ReplaceAll(fields[FieldCode], " ", "")
	if shown == "" {
		return source.Record{}, source.Fail(source.ReasonAuthRequired, "JavBus's age gate: paste the browser's cookie into the settings")
	}
	if !jav.SameRelease(code, shown) {
		return source.Record{}, source.Fail(source.ReasonNotFound, "JavBus does not have the code")
	}
	r := source.Record{
		Source: Config.Name, Code: shown, URL: page.URL,
		Studio: fields[FieldStudio], Label: fields[FieldLabel], Series: fields[FieldSeries],
		Director: fields[FieldDirector], ReleaseDate: fields[FieldReleaseDate],
	}
	if m := heading.FindStringSubmatch(text); m != nil {
		r.Title = strings.TrimSpace(strings.TrimPrefix(source.StripTags(m[1]), shown))
	}
	for _, m := range actress.FindAllStringSubmatch(text, -1) {
		r.Performers = append(r.Performers, source.Performer{Name: source.StripTags(m[1])})
	}
	if n := number.FindString(fields[FieldRuntime]); n != "" {
		v, _ := strconv.Atoi(n)
		r.Runtime = float64(v)
	}
	if m := cover.FindStringSubmatch(text); m != nil {
		base, _ := url.Parse(Config.BaseURL)
		if ref, err := url.Parse(m[1]); err == nil {
			r.Covers = []string{base.ResolveReference(ref).String()}
		}
	}
	return r, nil
}

// quote escapes s as Python's urllib.parse.quote(s): everything but
// letters, digits and "_.-~/".
func quote(s string) string {
	var b bytes.Buffer
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
