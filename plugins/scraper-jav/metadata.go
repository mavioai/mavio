package main

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/genres"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/settle"
)

// work is a settled work and its code.
type work struct {
	settle.Work
	code string
}

// personKey is the key of a performer's ID on a site.
func personKey(site string) string { return site + "_actress" }

func (w work) externalIDs() map[string]string {
	ids := map[string]string{}
	for k, v := range w.IDs {
		if v != "" {
			ids[k] = v
		}
	}
	return ids
}

// title returns the title in the language: the Japanese title in
// Japanese, JavDB's Chinese title in Chinese, r18.dev's English title in
// English, else the Japanese one.
func (w work) title(language string) string {
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	switch {
	case lang == "zh" && w.TitleZH != "":
		return w.TitleZH
	case lang == "en" && w.TitleEN != "":
		return w.TitleEN
	}
	return w.Title
}

// metadata returns the work's metadata in the language, with the
// performers' headshots from Gfriends, else from the sites.
func (w work) metadata(language string, headshot func(names ...string) string) *pluginv1.Metadata {
	m := pluginv1.Metadata_builder{
		Name: proto.String(w.title(language)), OriginalTitle: proto.String(w.Title),
		Overview: proto.String(w.Overview), PremiereDate: proto.String(w.ReleaseDate),
		CollectionName: proto.String(w.Series), OriginalLanguage: proto.String("ja"),
		ExternalIds: w.externalIDs(),
	}
	if year, err := strconv.Atoi(firstN(w.ReleaseDate, 4)); err == nil {
		m.ProductionYear = proto.Int32(int32(year))
	}
	if w.Runtime > 0 {
		m.Runtime = durationpb.New(time.Duration(math.Round(w.Runtime*60)) * time.Second)
	}
	if w.Rating > 0 {
		m.CommunityRating = proto.Float64(w.Rating)
		m.VoteCount = proto.Int32(int32(w.Votes))
	}
	for _, c := range []struct {
		kind pluginv1.StudioKind
		name string
		ids  map[string]string
	}{{pluginv1.StudioKind_STUDIO_KIND_MAKER, w.Studio, w.StudioIDs}, {pluginv1.StudioKind_STUDIO_KIND_LABEL, w.Label, w.LabelIDs}} {
		if c.name != "" {
			m.StudioCredits = append(m.StudioCredits, pluginv1.StudioCredit_builder{
				Name: proto.String(c.name), OriginalName: proto.String(c.name), Kind: c.kind.Enum(), ExternalIds: c.ids,
			}.Build())
		}
	}
	slices.SortFunc(m.StudioCredits, func(a, b *pluginv1.StudioCredit) int { return int(a.GetKind() - b.GetKind()) })
	// Studios holds every credit's name, the label's too, for the host to
	// make both studios.
	for _, c := range m.StudioCredits {
		m.Studios = append(m.Studios, c.GetName())
	}
	for i, p := range w.Performers {
		ids := map[string]string{}
		for site, id := range p.IDs {
			ids[personKey(site)] = id
		}
		gender := pluginv1.Gender_GENDER_FEMALE
		if p.Male {
			gender = pluginv1.Gender_GENDER_MALE
		}
		var aliases []*pluginv1.PersonAlias
		names := []struct{ name, lang string }{{p.Kana, "ja-Hira"}, {p.Romaji, "ja-Latn"}, {p.Chinese, "zh"}}
		for _, a := range p.Aliases {
			names = append(names, struct{ name, lang string }{a, ""})
		}
		for _, a := range names {
			if a.name != "" && a.name != p.Name {
				aliases = append(aliases, pluginv1.PersonAlias_builder{Name: proto.String(a.name), Language: proto.String(a.lang)}.Build())
			}
		}
		image := p.Thumb
		if url := headshot(append([]string{p.Name, p.Chinese}, p.Aliases...)...); url != "" {
			image = url
		}
		m.People = append(m.People, pluginv1.PersonCredit_builder{
			Name: proto.String(p.Name), Kind: pluginv1.CreditKind_CREDIT_KIND_ACTOR.Enum(), Order: proto.Int32(int32(i)),
			ExternalIds: ids, ImageUrl: proto.String(image), Gender: gender.Enum(), Aliases: aliases,
		}.Build())
	}
	if w.Director != "" {
		m.People = append(m.People, pluginv1.PersonCredit_builder{Name: proto.String(w.Director), Kind: pluginv1.CreditKind_CREDIT_KIND_DIRECTOR.Enum()}.Build())
	}
	for _, word := range w.Tags {
		key, kind := genres.Map(word)
		switch kind {
		case genres.Content:
			if !slices.Contains(m.GenreKeys, key) {
				m.GenreKeys = append(m.GenreKeys, key)
				m.Genres = append(m.Genres, genreName(key, language))
			}
		case genres.Unknown:
			m.Candidates = append(m.Candidates, candidate("genres", word, []string{w.TagsFrom}, settle.ReasonUnmapped))
		}
	}
	for _, c := range w.Candidates {
		m.Candidates = append(m.Candidates, candidate(string(c.Field), c.Value, c.Sources, c.Reason))
	}
	m.Images = w.images()
	return m.Build()
}

func candidate(field, value string, sources []string, reason string) *pluginv1.MetadataCandidate {
	return pluginv1.MetadataCandidate_builder{Field: proto.String(field), Value: proto.String(value), Sources: sources, Reason: proto.String(reason)}.Build()
}

// genreName returns the genre's name in the language, Japanese without
// one.
func genreName(key, language string) string {
	g, ok := genres.Get(key)
	if !ok {
		return key
	}
	lang := language
	switch strings.ToLower(language) {
	case "zh", "zh-cn", "zh-sg", "zh-hans":
		lang = "zh-Hans"
	case "zh-tw", "zh-hk", "zh-hant":
		lang = "zh-Hant"
	}
	if n := g.Names[lang]; n != "" {
		return n
	}
	if n := g.Names[firstN(lang, 2)]; n != "" {
		return n
	}
	return g.Names["ja"]
}

// images returns the work's images: the portrait poster, the landscape
// cover as the backdrop with its front as the poster when no site
// gives a portrait one, and the sample images as screenshots.
func (w work) images() []*pluginv1.RemoteImage {
	var out []*pluginv1.RemoteImage
	img := func(kind pluginv1.ImageKind, url string, score float64, crop pluginv1.ImageCrop) {
		out = append(out, pluginv1.RemoteImage_builder{Kind: kind.Enum(), Url: proto.String(url), Score: proto.Float64(score), Crop: crop.Enum()}.Build())
	}
	if w.Cover != "" {
		if w.Portrait {
			img(pluginv1.ImageKind_IMAGE_KIND_PRIMARY, w.Cover, 1, pluginv1.ImageCrop_IMAGE_CROP_UNSPECIFIED)
		} else {
			img(pluginv1.ImageKind_IMAGE_KIND_PRIMARY, w.Cover, 1, pluginv1.ImageCrop_IMAGE_CROP_SLEEVE_FRONT)
			img(pluginv1.ImageKind_IMAGE_KIND_BACKDROP, w.Cover, 1, pluginv1.ImageCrop_IMAGE_CROP_UNSPECIFIED)
		}
	}
	for i, u := range w.Covers {
		if u != w.Cover && !w.Portrait {
			img(pluginv1.ImageKind_IMAGE_KIND_BACKDROP, u, 0.5/float64(i+1), pluginv1.ImageCrop_IMAGE_CROP_UNSPECIFIED)
		}
	}
	for i, u := range w.Samples {
		img(pluginv1.ImageKind_IMAGE_KIND_SCREENSHOT, u, 1/float64(i+1), pluginv1.ImageCrop_IMAGE_CROP_UNSPECIFIED)
	}
	return out
}

// ListGenres implements GenreProviderService.
func (p *plugin) ListGenres(context.Context, *pluginv1.ListGenresRequest) (*pluginv1.ListGenresResponse, error) {
	var out []*pluginv1.GenreDefinition
	for _, g := range genres.All() {
		out = append(out, pluginv1.GenreDefinition_builder{Key: proto.String(g.Key), Names: g.Names, Aliases: g.Aliases}.Build())
	}
	return pluginv1.ListGenresResponse_builder{Genres: out}.Build(), nil
}
