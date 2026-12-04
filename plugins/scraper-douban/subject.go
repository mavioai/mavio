package main

// The projection of subjects is ported from
// https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/domain/projection/douban.py
// (_poster, _aliases, _original_language, _DOUBAN_LANGUAGE_CODES and project's
// year, release date and runtime).

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// id is a Douban ID, given as a string or a number.
type id string

func (i *id) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*i = id(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*i = id(n.String())
	return nil
}

// year is a subject's year, given as a string or a number.
type year int

func (y *year) UnmarshalJSON(b []byte) error {
	var i id
	if err := i.UnmarshalJSON(b); err != nil {
		return err
	}
	*y = year(parseYear(string(i)))
	return nil
}

// parseYear returns the year a text starts with, 0 for none.
func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	n, err := strconv.Atoi(s[:4])
	if err != nil || n < 1800 {
		return 0
	}
	return n
}

// The kinds of subjects, as Frodo's paths and types name them.
const (
	kindMovie = "movie"
	kindTV    = "tv"
)

// subject is a movie or series subject of Frodo's details, searches and
// collections; a season of a series is a subject of its own.
type subject struct {
	ID            id          `json:"id"`
	Title         string      `json:"title"`
	OriginalTitle string      `json:"original_title"`
	Aka           []string    `json:"aka"`
	Intro         string      `json:"intro"`
	Year          year        `json:"year"`
	Genres        []string    `json:"genres"`
	Countries     []string    `json:"countries"`
	Languages     []string    `json:"languages"`
	Durations     []string    `json:"durations"`
	Pubdate       []string    `json:"pubdate"`
	ReleaseDate   string      `json:"release_date"`
	Rating        *rating     `json:"rating"`
	Pic           *picture    `json:"pic"`
	CoverURL      string      `json:"cover_url"`
	Type          string      `json:"type"`
	Subtype       string      `json:"subtype"`
	IsTV          bool        `json:"is_tv"`
	CardSubtitle  string      `json:"card_subtitle"`
	EpisodesCount int         `json:"episodes_count"`
	Directors     []celebrity `json:"directors"`
	Actors        []celebrity `json:"actors"`
	// IMDb is the IMDb ID, which some answers give.
	IMDb string `json:"imdb"`
}

type rating struct {
	Value float64 `json:"value"`
	Count int64   `json:"count"`
}

type picture struct {
	Large  string `json:"large"`
	Normal string `json:"normal"`
}

// celebrity is a person credited on a subject.
type celebrity struct {
	ID        id       `json:"id"`
	Name      string   `json:"name"`
	LatinName string   `json:"latin_name"`
	Character string   `json:"character"`
	Roles     []string `json:"roles"`
	Avatar    *picture `json:"avatar"`
}

// celebrities are a subject's directors and actors.
type celebrities struct {
	Directors []celebrity `json:"directors"`
	Actors    []celebrity `json:"actors"`
}

// kind is the subject's kind, movie or tv.
func (s subject) kind() string {
	switch {
	case s.Subtype == kindMovie || s.Subtype == kindTV:
		return s.Subtype
	case s.Type == kindMovie || s.Type == kindTV:
		return s.Type
	case s.IsTV:
		return kindTV
	}
	return ""
}

// coverSize is the size part of a cover_url, which poster rewrites.
var coverSize = regexp.MustCompile(`imageView2/\d/q/\d+/w/\d+/h/\d+/format/webp`)

// poster is the subject's poster: its large picture, else its cover
// at poster size.
func (s subject) poster() string {
	if s.Pic != nil && s.Pic.Large != "" {
		return s.Pic.Large
	}
	if s.CoverURL != "" {
		return coverSize.ReplaceAllString(s.CoverURL, "imageView2/1/w/500/h/750/format/webp")
	}
	if s.Pic != nil {
		return s.Pic.Normal
	}
	return ""
}

// regionalAlias marks an alias as a region's or a user's translation.
var regionalAlias = regexp.MustCompile(`\([港台豆友译名]+\)`)

// aliases are the subject's other names, without the marks of the regions
// using them.
func (s subject) aliases() []string {
	var out []string
	for _, a := range s.Aka {
		if a = strings.TrimSpace(regionalAlias.ReplaceAllString(a, "")); a != "" && a != s.Title && a != s.OriginalTitle {
			out = appendUnique(out, a)
		}
	}
	return out
}

// isoDate is a date in a text.
var isoDate = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)

// premiere is the subject's first release date, as ISO 8601.
func (s subject) premiere() string {
	if d := isoDate.FindString(s.ReleaseDate); d != "" {
		return d
	}
	if len(s.Pubdate) > 0 {
		return isoDate.FindString(s.Pubdate[0])
	}
	return ""
}

// digits is a number in a text.
var digits = regexp.MustCompile(`\d+`)

// runtimeMinutes is the subject's first duration, 0 when unknown.
func (s subject) runtimeMinutes() int {
	if len(s.Durations) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(digits.FindString(s.Durations[0]))
	return n
}

// languageCodes are the ISO 639-1 codes of Douban's names of languages,
// as MoviePilot maps them; Cantonese is "cn", as TMDB has it.
var languageCodes = map[string]string{
	"阿拉伯语": "ar", "孟加拉语": "bn", "保加利亚语": "bg", "藏语": "bo", "加泰罗尼亚语": "ca", "中文": "zh",
	"克罗地亚语": "hr", "捷克语": "cs", "丹麦语": "da", "荷兰语": "nl", "英语": "en", "芬兰语": "fi", "法语": "fr",
	"德语": "de", "希腊语": "el", "希伯来语": "he", "印地语": "hi", "匈牙利语": "hu", "冰岛语": "is",
	"印度尼西亚语": "id", "意大利语": "it", "日语": "ja", "韩语": "ko", "立陶宛语": "lt", "马来语": "ms",
	"蒙古语": "mn", "缅甸语": "my", "挪威语": "no", "波兰语": "pl", "葡萄牙语": "pt", "罗马尼亚语": "ro",
	"俄语": "ru", "斯洛伐克语": "sk", "西班牙语": "es", "瑞典语": "sv", "泰语": "th", "土耳其语": "tr",
	"乌克兰语": "uk", "越南语": "vi", "壮语": "za", "汉语": "zh", "汉语普通话": "zh", "普通话": "zh", "国语": "zh",
	"简体中文": "zh", "繁体中文": "zh", "粤语": "cn", "广东话": "cn", "藏文": "bo", "壮文": "za",
}

// isoLanguage is a code of the form "en" or "en-US".
var isoLanguage = regexp.MustCompile(`^[a-z]{2}(?:[-_]\w+)?$`)

// originalLanguage is the ISO 639-1 code of the subject's first language,
// empty when unknown.
func (s subject) originalLanguage() string {
	for _, l := range s.Languages {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if lower := strings.ToLower(l); isoLanguage.MatchString(lower) {
			return lower[:2]
		}
		return languageCodes[l]
	}
	return ""
}

// countryCodes are the ISO 3166-1 alpha-2 codes of Douban's names of the
// countries most titles come from.
var countryCodes = map[string]string{
	"中国大陆": "CN", "中国": "CN", "中国香港": "HK", "香港": "HK", "中国台湾": "TW", "台湾": "TW", "中国澳门": "MO",
	"美国": "US", "英国": "GB", "日本": "JP", "韩国": "KR", "法国": "FR", "德国": "DE", "意大利": "IT",
	"西班牙": "ES", "加拿大": "CA", "澳大利亚": "AU", "新西兰": "NZ", "爱尔兰": "IE", "印度": "IN", "泰国": "TH",
	"俄罗斯": "RU", "苏联": "SU", "瑞典": "SE", "丹麦": "DK", "挪威": "NO", "芬兰": "FI", "荷兰": "NL",
	"比利时": "BE", "瑞士": "CH", "奥地利": "AT", "波兰": "PL", "捷克": "CZ", "匈牙利": "HU", "希腊": "GR",
	"葡萄牙": "PT", "土耳其": "TR", "伊朗": "IR", "以色列": "IL", "墨西哥": "MX", "巴西": "BR", "阿根廷": "AR",
	"新加坡": "SG", "马来西亚": "MY", "印度尼西亚": "ID", "菲律宾": "PH", "越南": "VN", "南非": "ZA",
}

// countryCodesOf are the ISO 3166-1 codes of the countries Douban names,
// leaving out those it does not know.
func countryCodesOf(names []string) []string {
	var out []string
	for _, n := range names {
		if c, ok := countryCodes[strings.TrimSpace(n)]; ok {
			out = appendUnique(out, c)
		}
	}
	return out
}

// pageURL is the subject's page on Douban's site.
func pageURL(subjectID string) string {
	return "https://movie.douban.com/subject/" + url.PathEscape(subjectID) + "/"
}

// imdbSubject is the answer of an IMDb lookup, whose ID is the URL of the
// subject on the public API.
type imdbSubject struct {
	ID    id     `json:"id"`
	Title string `json:"title"`
}

// subjectID is the Douban ID the lookup found, empty for none.
func (s imdbSubject) subjectID() string {
	return digits.FindString(string(s.ID))
}

// detail fetches a subject of a kind.
func (f *frodo) detail(ctx context.Context, kind, subjectID string) (subject, error) {
	var s subject
	err := f.get(ctx, "/"+kind+"/"+url.PathEscape(subjectID), nil, subjectTTL, &s)
	if s.ID == "" {
		s.ID = id(subjectID)
	}
	return s, err
}

// credits fetches a subject's directors and actors.
func (f *frodo) credits(ctx context.Context, kind, subjectID string) (celebrities, error) {
	var c celebrities
	err := f.get(ctx, "/"+kind+"/"+url.PathEscape(subjectID)+"/celebrities", nil, subjectTTL, &c)
	return c, err
}

func appendUnique(list []string, s string) []string {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}
