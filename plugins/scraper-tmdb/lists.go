package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// The kinds of lists the plugin provides, each of a subject identified by
// its TMDB ID, the "id" parameter.
const (
	listPersonMovies     = "person_movies"
	listPersonSeries     = "person_series"
	listCompanyMovies    = "company_movies"
	listNetworkSeries    = "network_series"
	listCollectionMovies = "collection_movies"
)

// departments are the departments a person's lists may keep to, as TMDB
// names them; "" keeps every credit.
var departments = []string{"", "Acting", "Directing", "Writing", "Production"}

// ListSources lists the plugin's kinds of lists.
func (p *plugin) ListSources(context.Context, *pluginv1.ListSourcesRequest) (*pluginv1.ListSourcesResponse, error) {
	id := func(label string) *pluginv1.SettingField {
		return pluginv1.SettingField_builder{
			Name: proto.String("id"), Label: proto.String(label), Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT.Enum(),
		}.Build()
	}
	department := pluginv1.SettingField_builder{
		Name: proto.String("department"), Label: proto.String("Department"),
		HelpText: proto.String("Only the titles the person is credited on in this department"),
		Type:     pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT.Enum(), DefaultJson: proto.String(`""`),
	}.Build()
	for _, d := range departments {
		department.SetOptions(append(department.GetOptions(), pluginv1.SettingFieldOption_builder{
			ValueJson: proto.String(strconv.Quote(d)), Label: proto.String(cmp.Or(d, "Any")),
		}.Build()))
	}
	source := func(id, name, description string, kind pluginv1.MediaKind, subject pluginv1.ListSubject, provider string, params ...*pluginv1.SettingField) *pluginv1.ListSource {
		return pluginv1.ListSource_builder{
			Id: proto.String(id), Name: proto.String(name), Description: proto.String(description),
			Kinds: []pluginv1.MediaKind{kind}, Subject: subject.Enum(), SubjectProvider: proto.String(provider), Params: params,
		}.Build()
	}
	movie, series := pluginv1.MediaKind_MEDIA_KIND_MOVIE, pluginv1.MediaKind_MEDIA_KIND_SERIES
	person, studio := pluginv1.ListSubject_LIST_SUBJECT_PERSON, pluginv1.ListSubject_LIST_SUBJECT_STUDIO
	return pluginv1.ListSourcesResponse_builder{Sources: []*pluginv1.ListSource{
		source(listPersonMovies, "Person's movies", "The movies a person is credited on", movie, person, keyTMDB, id("TMDB person ID"), department),
		source(listPersonSeries, "Person's series", "The series a person is credited on", series, person, keyTMDB, id("TMDB person ID"), department),
		source(listCompanyMovies, "Company's movies", "The movies a production company made", movie, studio, keyTMDBCompany, id("TMDB company ID")),
		source(listNetworkSeries, "Network's series", "The series a network airs", series, studio, keyTMDBNetwork, id("TMDB network ID")),
		source(listCollectionMovies, "Collection", "The movies of a collection", movie, pluginv1.ListSubject_LIST_SUBJECT_COLLECTION, keyTMDBCollection, id("TMDB collection ID")),
	}}.Build(), nil
}

// FetchList returns a page of a list: a person's or collection's titles
// in one page, newest first; a company's or network's by TMDB's pages,
// newest first.
func (p *plugin) FetchList(ctx context.Context, req *pluginv1.FetchListRequest) (*pluginv1.FetchListResponse, error) {
	s, err := p.session()
	if err != nil {
		return nil, err
	}
	id, ok := parseTMDBID(param(req, "id"))
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("list without a TMDB ID"))
	}
	page := 1
	if req.GetPage() != "" {
		if page, err = strconv.Atoi(req.GetPage()); err != nil || page < 1 {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("page %q", req.GetPage()))
		}
	}
	q := url.Values{}
	setLanguage(q, req.GetLanguage())
	switch req.GetSource() {
	case listPersonMovies, listPersonSeries:
		mediaType, path := "movie", "/movie_credits"
		if req.GetSource() == listPersonSeries {
			mediaType, path = "tv", "/tv_credits"
		}
		var credits struct {
			Cast []tmdbPersonCredit `json:"cast"`
			Crew []struct {
				tmdbPersonCredit
				Department string `json:"department"`
			} `json:"crew"`
		}
		if err := s.get(ctx, "/person/"+strconv.Itoa(id)+path, q, &credits); err != nil {
			return nil, err
		}
		department := param(req, "department")
		var titles []tmdbPersonCredit
		if department == "" || department == "Acting" {
			titles = credits.Cast
		}
		for _, c := range credits.Crew {
			if department == "" || c.Department == department {
				titles = append(titles, c.tmdbPersonCredit)
			}
		}
		return s.listPage(titles, mediaType), nil
	case listCollectionMovies:
		var c tmdbCollection
		if err := s.get(ctx, "/collection/"+strconv.Itoa(id), q, &c); err != nil {
			return nil, err
		}
		titles := make([]tmdbPersonCredit, len(c.Parts))
		for i, r := range c.Parts {
			titles[i] = tmdbPersonCredit{tmdbListResult: r}
		}
		return s.listPage(titles, "movie"), nil
	case listCompanyMovies, listNetworkSeries:
		mediaType, filter, sort := "movie", "with_companies", "primary_release_date.desc"
		if req.GetSource() == listNetworkSeries {
			mediaType, filter, sort = "tv", "with_networks", "first_air_date.desc"
		}
		q.Set(filter, strconv.Itoa(id))
		q.Set("sort_by", sort)
		q.Set("page", strconv.Itoa(page))
		q.Set("include_adult", strconv.FormatBool(s.adult))
		var res tmdbPage
		if err := s.get(ctx, "/discover/"+mediaType, q, &res); err != nil {
			return nil, err
		}
		out := pluginv1.FetchListResponse_builder{}.Build()
		for _, r := range res.Results {
			if e := listEntry(r, mediaType, ""); e != nil && (s.adult || !r.Adult) {
				out.SetEntries(append(out.GetEntries(), e))
			}
		}
		if res.Page < res.TotalPages {
			out.SetNextPage(strconv.Itoa(res.Page + 1))
		}
		return out, nil
	}
	return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown list %q", req.GetSource()))
}

// listPage lists titles each once, their roles joined, newest first and
// those without a date last.
func (s session) listPage(titles []tmdbPersonCredit, mediaType string) *pluginv1.FetchListResponse {
	var order []int
	byID := map[int]*pluginv1.ListEntry{}
	for _, c := range titles {
		if c.Adult && !s.adult {
			continue
		}
		role := cmp.Or(strings.TrimSpace(c.Job), strings.TrimSpace(c.Character))
		if e := byID[c.ID]; e != nil {
			if role != "" && !slices.Contains(strings.Split(e.GetRole(), ", "), role) {
				e.SetRole(strings.TrimPrefix(e.GetRole()+", "+role, ", "))
			}
			continue
		}
		if e := listEntry(c.tmdbListResult, mediaType, role); e != nil {
			byID[c.ID] = e
			order = append(order, c.ID)
		}
	}
	out := make([]*pluginv1.ListEntry, len(order))
	for i, id := range order {
		out[i] = byID[id]
	}
	slices.SortStableFunc(out, func(a, b *pluginv1.ListEntry) int {
		return strings.Compare(cmp.Or(b.GetReleaseDate(), "0000"), cmp.Or(a.GetReleaseDate(), "0000"))
	})
	return pluginv1.FetchListResponse_builder{Entries: out}.Build()
}

// listEntry is a movie ("movie") or series ("tv") of a list.
func listEntry(r tmdbListResult, mediaType, role string) *pluginv1.ListEntry {
	t := r.title(mediaType)
	if t == nil || r.ID <= 0 {
		return nil
	}
	e := pluginv1.ListEntry_builder{
		Kind: t.GetMediaKind().Enum(), Name: proto.String(t.GetName()), OriginalName: proto.String(t.GetOriginalTitle()),
		Year: proto.Int32(t.GetYear()), ReleaseDate: proto.String(t.GetPremiereDate()),
		ExternalIds: map[string]string{keyTMDB: strconv.Itoa(r.ID)}, ImageUrl: proto.String(t.GetPosterUrl()),
		Role: proto.String(role),
	}.Build()
	return e
}

// param returns a list's parameter: a JSON string or number, as text.
func param(req *pluginv1.FetchListRequest, name string) string {
	raw := req.GetParamsJson()[name]
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return strings.TrimSpace(raw)
	}
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}
