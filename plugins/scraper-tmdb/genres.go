package main

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
)

// genreLanguages are the languages TMDB's genres are named in for the
// vocabulary: TMDB's language codes, and the BCP 47 tags they are given as.
var genreLanguages = [][2]string{
	{"en-US", "en"},
	{"zh-CN", "zh-Hans"},
	{"zh-TW", "zh-Hant"},
	{"ja-JP", "ja"},
	{"ko-KR", "ko"},
	{"de-DE", "de"},
	{"fr-FR", "fr"},
	{"es-ES", "es"},
	{"it-IT", "it"},
	{"pt-BR", "pt"},
	{"ru-RU", "ru"},
}

// genreKey is the canonical key of a TMDB genre; movies' and series'
// genres share TMDB's IDs.
func genreKey(id int) string { return "tmdb:" + strconv.Itoa(id) }

func genreKeys(ns []tmdbName) []string {
	var out []string
	for _, n := range ns {
		if n.ID > 0 && !slices.Contains(out, genreKey(n.ID)) {
			out = append(out, genreKey(n.ID))
		}
	}
	return out
}

// ListGenres returns TMDB's movie and series genres, named in
// genreLanguages.
func (p *plugin) ListGenres(ctx context.Context, _ *pluginv1.ListGenresRequest) (*pluginv1.ListGenresResponse, error) {
	s, err := p.session()
	if err != nil {
		return nil, err
	}
	names := map[int]map[string]string{}
	for _, kind := range []string{"movie", "tv"} {
		for _, lang := range genreLanguages {
			var list struct {
				Genres []tmdbName `json:"genres"`
			}
			if err := s.get(ctx, "/genre/"+kind+"/list", url.Values{"language": {lang[0]}}, &list); err != nil {
				return nil, fmt.Errorf("list %s genres in %s: %w", kind, lang[0], err)
			}
			for _, g := range list.Genres {
				name := strings.TrimSpace(g.Name)
				if g.ID <= 0 || name == "" {
					continue
				}
				if names[g.ID] == nil {
					names[g.ID] = map[string]string{}
				}
				if _, ok := names[g.ID][lang[1]]; !ok {
					names[g.ID][lang[1]] = name
				}
			}
		}
	}
	out := make([]*pluginv1.GenreDefinition, 0, len(names))
	for _, id := range slices.Sorted(maps.Keys(names)) {
		out = append(out, pluginv1.GenreDefinition_builder{Key: proto.String(genreKey(id)), Names: names[id]}.Build())
	}
	return pluginv1.ListGenresResponse_builder{Genres: out}.Build(), nil
}
