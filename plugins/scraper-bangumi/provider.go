package main

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// keyBangumi is the external ID key of Bangumi subjects, as the host names
// the provider (core.ProviderBangumi). Each season of an anime is a
// subject, so the ID belongs on the season.
const keyBangumi = "bangumi"

// Search finds the anime subjects a series or season may be, best match
// first.
func (p *plugin) Search(ctx context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	l := req.GetLookup()
	resp := &pluginv1.SearchResponse{}
	name := strings.TrimSpace(l.GetName())
	if name == "" || genericSeason.MatchString(name) {
		// A season named by its number is searched for by its series'
		// name, which finds the series' subjects.
		name = ""
		if l.GetKind() == pluginv1.MediaKind_MEDIA_KIND_SEASON {
			name = strings.TrimSpace(l.GetSeriesName())
		}
	}
	if !supported(l.GetKind()) || name == "" {
		return resp, nil
	}
	found, err := p.client().search(ctx, name)
	if err != nil {
		return nil, err
	}
	query, year := normalizeTitle(name), int(l.GetYear())
	var results []*pluginv1.SearchResult
	for i := range found {
		s := &found[i]
		if !acceptable(s, 0) {
			continue
		}
		score := 0.3
		switch {
		case titleMatch(s, query, true):
			score = 1
		case titleMatch(s, query, false):
			score = 0.7
		}
		if year > 0 && s.year() > 0 && s.year() != year {
			score /= 2
		}
		r := pluginv1.SearchResult_builder{
			Name:        proto.String(s.title()),
			Overview:    proto.String(overview(s.Summary)),
			ExternalIds: map[string]string{keyBangumi: strconv.Itoa(s.ID)},
			Score:       proto.Float64(score),
		}.Build()
		if y := s.year(); y > 0 {
			r.SetYear(int32(y))
		}
		if u := s.poster(); u != "" {
			r.SetImageUrl(u)
		}
		results = append(results, r)
	}
	// Best match first; equal scores keep Bangumi's order.
	slices.SortStableFunc(results, func(a, b *pluginv1.SearchResult) int { return cmp.Compare(b.GetScore(), a.GetScore()) })
	if limit := int(req.GetLimit()); limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	resp.SetResults(results)
	return resp, nil
}

// GetMetadata describes an anime series or season by its subject: the one
// of its bangumi ID, else the one its title and year match.
func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	l := req.GetLookup()
	notFound := pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build()
	if !supported(l.GetKind()) {
		return notFound, nil
	}
	s, err := p.find(ctx, l)
	if errors.Is(err, errNotFound) {
		return notFound, nil
	}
	if err != nil {
		return nil, err
	}
	if s == nil {
		return notFound, nil
	}
	md := metadata(s, l.GetKind() == pluginv1.MediaKind_MEDIA_KIND_SEASON)
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: md}.Build(), nil
}

// supported reports whether the provider describes items of a kind.
func supported(k pluginv1.MediaKind) bool {
	return k == pluginv1.MediaKind_MEDIA_KIND_SERIES || k == pluginv1.MediaKind_MEDIA_KIND_SEASON
}

// find returns the subject of a lookup, nil when there is none: the
// subject of its bangumi ID, else the one its name matches, else, for a
// season, the one of its number among its series' subjects.
func (p *plugin) find(ctx context.Context, l *pluginv1.Lookup) (*subject, error) {
	c := p.client()
	if id, err := strconv.Atoi(strings.TrimSpace(l.GetExternalIds()[keyBangumi])); err == nil && id > 0 {
		return c.subject(ctx, id)
	}
	year := int(l.GetYear())
	var m *subject
	// A season named only by its number tells nothing to search Bangumi
	// for by itself.
	if name := strings.TrimSpace(l.GetName()); name != "" && !genericSeason.MatchString(name) {
		found, err := c.search(ctx, name)
		if err != nil {
			return nil, err
		}
		m = match(found, name, year)
	}
	if series := strings.TrimSpace(l.GetSeriesName()); m == nil && series != "" &&
		l.GetKind() == pluginv1.MediaKind_MEDIA_KIND_SEASON && l.HasSeasonNumber() && l.GetSeasonNumber() > 0 {
		n := int(l.GetSeasonNumber())
		for _, q := range seasonQueries(series, n) {
			found, err := c.search(ctx, q)
			if err != nil {
				return nil, err
			}
			if m = matchSeason(found, series, n, year); m != nil {
				break
			}
		}
	}
	if m == nil {
		return nil, nil
	}
	// Search results are whole subjects, but the subject's page is the
	// one to describe it by.
	s, err := c.subject(ctx, m.ID)
	if errors.Is(err, errNotFound) {
		return m, nil
	}
	return s, err
}

// genericSeason matches the names seasons are given by their numbers
// alone, such as "Season 2", "第 2 季" or "Specials".
var genericSeason = regexp.MustCompile(`(?i)^(?:(?:season|series|staffel|saison|temporada|第)\s*[0-9０-９一二三四五六七八九十]+\s*(?:季|期|部)?|specials?|特别篇|特別編|番外篇)$`)

// match returns the first of the first ten search results that is an
// anime series of the year (when both are known) whose title, original
// title or an alias is name; else the first of the year whose titles
// contain name; else nil.
//
// Ported from https://github.com/jxxghp/MoviePilot/blob/39e6617a975078f17c1ab649cc6afdd6235f9e72/app/modules/bangumi/__init__.py (BangumiModule._match_by_meta, _matches_meta, _candidate_ids, _project_search_results).
// MoviePilot fetches each candidate's page to check it; Bangumi's v0
// search returns whole subjects, so only the match's page is fetched. It
// also trusts the search for the title, which is checked here, as its
// search_medias filters results by their titles containing the name.
func match(found []subject, name string, year int) *subject {
	query := normalizeTitle(name)
	if query == "" {
		return nil
	}
	found = found[:min(len(found), searchLimit)]
	for _, exact := range []bool{true, false} {
		for i := range found {
			s := &found[i]
			// A subject not yet dated passes the year only by its exact
			// title, lest a later season containing the title match a
			// series of another year.
			if !exact && year > 0 && s.year() == 0 {
				continue
			}
			if acceptable(s, year) && titleMatch(s, query, exact) {
				return s
			}
		}
	}
	return nil
}

// acceptable reports whether a subject is an anime series, aired in year
// when both are known.
func acceptable(s *subject, year int) bool {
	if s.Type != subjectAnime || s.isMovie() {
		return false
	}
	return year == 0 || s.year() == 0 || s.year() == year
}

// titleMatch reports whether a normalized query is, or when not exact is
// contained in, the subject's original or Chinese title or an alias.
func titleMatch(s *subject, query string, exact bool) bool {
	for _, t := range append([]string{s.Name, s.NameCN}, s.aliases()...) {
		t = normalizeTitle(t)
		if t == "" {
			continue
		}
		if t == query || !exact && strings.Contains(t, query) {
			return true
		}
	}
	return false
}

// normalizeTitle lowercases a title and keeps only its letters and
// digits, full-width ones folded to their ASCII forms.
func normalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// metadata describes a subject; season puts its ID on the item, which a
// series, spanning several subjects, does not take.
func metadata(s *subject, season bool) *pluginv1.Metadata {
	name, original := s.title(), strings.TrimSpace(s.Name)
	md := pluginv1.Metadata_builder{
		Name:          proto.String(name),
		OriginalTitle: proto.String(original),
		Overview:      proto.String(overview(s.Summary)),
		ExternalIds:   map[string]string{},
	}.Build()
	if season {
		md.GetExternalIds()[keyBangumi] = strconv.Itoa(s.ID)
	}
	if y := s.year(); y > 0 {
		md.SetProductionYear(int32(y))
	}
	if _, err := time.Parse(time.DateOnly, s.Date); err == nil {
		md.SetPremiereDate(s.Date)
	}
	if s.Rating.Score > 0 {
		md.SetCommunityRating(s.Rating.Score)
		md.SetVoteCount(int32(s.Rating.Total))
	}
	var alt []string
	for _, a := range append([]string{strings.TrimSpace(s.NameCN)}, s.aliases()...) {
		if a != "" && a != name && a != original && !slices.Contains(alt, a) {
			alt = append(alt, a)
		}
	}
	md.SetAlternativeTitles(alt)
	if u := s.poster(); u != "" {
		md.SetImages([]*pluginv1.RemoteImage{pluginv1.RemoteImage_builder{
			Kind: pluginv1.ImageKind_IMAGE_KIND_PRIMARY.Enum(), Url: proto.String(u),
		}.Build()})
	}
	return md
}

// overview is a subject's summary with its line breaks as "\n".
func overview(summary string) string {
	return strings.TrimSpace(strings.ReplaceAll(summary, "\r\n", "\n"))
}
