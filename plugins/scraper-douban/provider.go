package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// External ID keys, as the host names providers: a series' douban ID is
// the subject of its first season, a season's its own.
const (
	keyDouban = "douban"
	keyIMDb   = "imdb"
)

// Relevance of search results: a subject accepted as the title sought,
// one of its kind named as sought, and another of its kind.
const (
	scoreAccepted = 1.0
	scoreNamed    = 0.7
	scoreOther    = 0.3
)

// Search finds the subjects of a movie or series: the one its IMDb ID
// finds first, then those Douban's search finds by its name and year,
// those accepted as the title first.
func (p *plugin) Search(ctx context.Context, req *pluginv1.SearchRequest) (*pluginv1.SearchResponse, error) {
	l := req.GetLookup()
	resp := &pluginv1.SearchResponse{}
	w, ok := wantedOf(l)
	if !ok || w.season > 1 {
		// Seasons are found through their series.
		return resp, nil
	}
	var results []*pluginv1.SearchResult
	seen := map[string]bool{}
	add := func(s subject, score float64) {
		if s.ID == "" || seen[string(s.ID)] {
			return
		}
		seen[string(s.ID)] = true
		results = append(results, searchResultOf(s, score))
	}
	if w.imdb != "" {
		found, err := p.frodo.imdb(ctx, w.imdb)
		if err != nil && !errors.Is(err, errNotFound) {
			return nil, err
		}
		if found.subjectID() != "" {
			s, err := p.frodo.detail(ctx, w.kind, found.subjectID())
			switch {
			case err == nil:
				add(s, scoreAccepted)
			case !errors.Is(err, errNotFound):
				return nil, err
			}
		}
	}
	if query := w.query(l.GetName()); query != "" {
		r, err := p.frodo.search(ctx, query, 0, 20)
		if err != nil {
			return nil, err
		}
		for _, item := range r.Items {
			kind := item.kind()
			switch {
			case kind != w.kind:
			case w.accepts(kind, item.Target):
				add(item.Target, scoreAccepted)
			case w.named(parseTitle(item.Target.Title).name):
				add(item.Target, scoreNamed)
			default:
				add(item.Target, scoreOther)
			}
		}
	}
	// Best match first; equal scores keep Douban's order.
	slices.SortStableFunc(results, func(a, b *pluginv1.SearchResult) int { return cmp.Compare(b.GetScore(), a.GetScore()) })
	if limit := int(req.GetLimit()); limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	resp.SetResults(results)
	return resp, nil
}

func searchResultOf(s subject, score float64) *pluginv1.SearchResult {
	r := pluginv1.SearchResult_builder{
		Name:        proto.String(s.Title),
		Overview:    proto.String(cmp.Or(s.Intro, s.CardSubtitle)),
		ExternalIds: map[string]string{keyDouban: string(s.ID)},
		ImageUrl:    proto.String(s.poster()),
		Score:       proto.Float64(score),
	}.Build()
	if s.Year > 0 {
		r.SetYear(int32(s.Year))
	}
	return r
}

// wantedOf is what a lookup of a movie, series or season seeks; false for
// other kinds.
func wantedOf(l *pluginv1.Lookup) (wanted, bool) {
	w := wanted{names: []string{l.GetName()}, year: int(l.GetYear())}
	switch l.GetKind() {
	case pluginv1.MediaKind_MEDIA_KIND_MOVIE:
		w.kind = kindMovie
		w.imdb = l.GetExternalIds()[keyIMDb]
	case pluginv1.MediaKind_MEDIA_KIND_SERIES:
		w.kind, w.season = kindTV, 1
		w.imdb = l.GetExternalIds()[keyIMDb]
	case pluginv1.MediaKind_MEDIA_KIND_SEASON:
		w.kind, w.season = kindTV, max(int(l.GetSeasonNumber()), 1)
		// A season's own name is often only its number; its series' name
		// is searched first.
		if n := l.GetSeriesName(); n != "" {
			w.names = []string{n, l.GetName()}
		}
		if w.season == 1 {
			w.imdb = l.GetSeriesExternalIds()[keyIMDb]
		}
	default:
		return wanted{}, false
	}
	return w, true
}

// GetMetadata fetches a movie, series or season by its douban ID, else
// finds it as match does; seasons past the first by their series' title
// with the season. Douban knows no episodes.
func (p *plugin) GetMetadata(ctx context.Context, req *pluginv1.GetMetadataRequest) (*pluginv1.GetMetadataResponse, error) {
	l := req.GetLookup()
	s, err := p.subjectOf(ctx, l)
	if errors.Is(err, errNotFound) {
		return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(false)}.Build(), nil
	}
	if err != nil {
		return nil, err
	}
	credits, err := p.frodo.credits(ctx, s.kind(), string(s.ID))
	switch {
	case errors.Is(err, errNotFound):
		credits = celebrities{Directors: s.Directors, Actors: s.Actors}
	case err != nil:
		return nil, err
	}
	if l.GetKind() == pluginv1.MediaKind_MEDIA_KIND_SERIES {
		// A series is its first season's subject, titled with the season
		// on Douban, as 庆余年 第一季.
		s.Title, s.OriginalTitle = cmp.Or(withoutSeason(s.Title), s.Title), cmp.Or(withoutSeason(s.OriginalTitle), s.OriginalTitle)
	}
	md := metadataOf(s, credits)
	if s.IMDb == "" && l.GetKind() != pluginv1.MediaKind_MEDIA_KIND_SEASON {
		if imdb := l.GetExternalIds()[keyIMDb]; imdb != "" {
			md.GetExternalIds()[keyIMDb] = imdb
		}
	}
	return pluginv1.GetMetadataResponse_builder{Found: proto.Bool(true), Metadata: md}.Build(), nil
}

// subjectOf finds the subject of a lookup; errNotFound for none.
func (p *plugin) subjectOf(ctx context.Context, l *pluginv1.Lookup) (subject, error) {
	w, ok := wantedOf(l)
	if !ok {
		return subject{}, errNotFound
	}
	s, err := p.findSubject(ctx, l, w)
	if err != nil {
		return subject{}, err
	}
	if s.kind() == "" {
		s.Type = w.kind
	}
	return s, nil
}

func (p *plugin) findSubject(ctx context.Context, l *pluginv1.Lookup, w wanted) (subject, error) {
	if subjectID := l.GetExternalIds()[keyDouban]; subjectID != "" {
		return p.frodo.detail(ctx, w.kind, subjectID)
	}
	if l.GetKind() != pluginv1.MediaKind_MEDIA_KIND_SEASON {
		return p.frodo.match(ctx, w)
	}
	// A season: the series' subject is its first season's; the others are
	// found by its name with the season and the season's year.
	series := l.GetSeriesExternalIds()
	if subjectID := series[keyDouban]; subjectID != "" {
		first, err := p.frodo.detail(ctx, kindTV, subjectID)
		if err != nil || w.season == 1 {
			return first, err
		}
		w.names = append(seriesNames(first), w.names...)
		return p.frodo.match(ctx, w)
	}
	if imdb := series[keyIMDb]; imdb != "" {
		first, err := p.frodo.match(ctx, wanted{kind: kindTV, season: 1, imdb: imdb})
		if err != nil || w.season == 1 {
			return first, err
		}
		w.names = append(seriesNames(first), w.names...)
		return p.frodo.match(ctx, w)
	}
	return p.frodo.match(ctx, w)
}

// seriesNames are the names of a series by its first season's subject,
// without the season.
func seriesNames(first subject) []string {
	var names []string
	for _, t := range []string{first.Title, first.OriginalTitle} {
		if t = withoutSeason(t); t != "" {
			names = appendUnique(names, t)
		}
	}
	return names
}

// withoutSeason is a title without its season and what follows it, nor a
// year in brackets: 庆余年 of 庆余年 第一季.
func withoutSeason(t string) string {
	return strings.TrimSpace(seasonMarks.Split(yearMark.ReplaceAllString(t, " "), 2)[0])
}

// metadataOf is what Douban tells of a subject.
func metadataOf(s subject, credits celebrities) *pluginv1.Metadata {
	md := pluginv1.Metadata_builder{
		Name:                proto.String(s.Title),
		OriginalTitle:       proto.String(s.OriginalTitle),
		Overview:            proto.String(strings.TrimSpace(s.Intro)),
		Genres:              s.Genres,
		ProductionLocations: s.Countries,
		ProductionCountries: countryCodesOf(s.Countries),
		OriginalLanguage:    proto.String(s.originalLanguage()),
		AlternativeTitles:   s.aliases(),
		ExternalIds:         map[string]string{keyDouban: string(s.ID)},
		People:              people(credits),
	}.Build()
	if s.Title != "" && s.Title != s.OriginalTitle {
		md.SetTranslatedTitles([]string{s.Title})
	}
	if s.IMDb != "" {
		md.GetExternalIds()[keyIMDb] = s.IMDb
	}
	if s.Year > 0 {
		md.SetProductionYear(int32(s.Year))
	}
	if d := s.premiere(); d != "" {
		md.SetPremiereDate(d)
	}
	if m := s.runtimeMinutes(); m > 0 {
		md.SetRuntime(durationpb.New(time.Duration(m) * time.Minute))
	}
	if s.Rating != nil && s.Rating.Value > 0 {
		md.SetCommunityRating(s.Rating.Value)
		md.SetVoteCount(int32(min(s.Rating.Count, 1<<31-1)))
	}
	if poster := s.poster(); poster != "" {
		md.SetImages([]*pluginv1.RemoteImage{pluginv1.RemoteImage_builder{
			Kind: pluginv1.ImageKind_IMAGE_KIND_PRIMARY.Enum(), Url: proto.String(poster),
		}.Build()})
	}
	return md
}

// people are a subject's directors and actors, in Douban's order.
func people(c celebrities) []*pluginv1.PersonCredit {
	var out []*pluginv1.PersonCredit
	credit := func(p celebrity, kind pluginv1.CreditKind, role string, order int) {
		if p.Name == "" {
			return
		}
		pc := pluginv1.PersonCredit_builder{
			Name: proto.String(p.Name), Kind: kind.Enum(), Role: proto.String(role), Order: proto.Int32(int32(order)),
		}.Build()
		if p.LatinName != "" && p.LatinName != p.Name {
			pc.SetAliases([]*pluginv1.PersonAlias{pluginv1.PersonAlias_builder{Name: proto.String(p.LatinName)}.Build()})
		}
		if p.Avatar != nil {
			pc.SetImageUrl(cmp.Or(p.Avatar.Large, p.Avatar.Normal))
		}
		out = append(out, pc)
	}
	for i, d := range c.Directors {
		credit(d, pluginv1.CreditKind_CREDIT_KIND_DIRECTOR, "", i)
	}
	for i, a := range c.Actors {
		credit(a, pluginv1.CreditKind_CREDIT_KIND_ACTOR, character(a.Character), i)
	}
	return out
}

// character is the part an actor plays, without Douban's "饰 " ("as").
func character(s string) string {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"饰 ", "饰"} {
		if rest, ok := strings.CutPrefix(s, prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	if s == "演员" || s == "导演" {
		return ""
	}
	return s
}
