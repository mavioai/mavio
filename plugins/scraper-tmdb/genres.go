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
	for id, ns := range names {
		fillGenreNames(ns, builtinGenreNames[id])
	}
	out := make([]*pluginv1.GenreDefinition, 0, len(names))
	for _, id := range slices.Sorted(maps.Keys(names)) {
		out = append(out, pluginv1.GenreDefinition_builder{Key: proto.String(genreKey(id)), Names: names[id]}.Build())
	}
	return pluginv1.ListGenresResponse_builder{Genres: out}.Build(), nil
}

// builtinGenreNames name the genres TMDB leaves untranslated in some of
// genreLanguages: its series-only genres, which it gives in English, and
// in zh-Hant every genre, which it gives in simplified Chinese.
var builtinGenreNames = map[int]map[string]string{
	12:    {"zh-Hant": "冒險"},
	14:    {"zh-Hant": "奇幻"},
	16:    {"zh-Hant": "動畫"},
	18:    {"zh-Hant": "劇情"},
	27:    {"zh-Hant": "恐怖"},
	28:    {"zh-Hant": "動作"},
	35:    {"zh-Hant": "喜劇"},
	36:    {"zh-Hant": "歷史"},
	37:    {"zh-Hant": "西部"},
	53:    {"zh-Hant": "驚悚"},
	80:    {"zh-Hant": "犯罪"},
	99:    {"zh-Hant": "紀錄"},
	878:   {"zh-Hant": "科幻"},
	9648:  {"zh-Hant": "懸疑"},
	10402: {"zh-Hant": "音樂"},
	10749: {"zh-Hant": "愛情"},
	10751: {"zh-Hant": "家庭"},
	10752: {"zh-Hant": "戰爭"},
	10770: {"zh-Hant": "電視電影"},
	10759: {"zh-Hans": "动作冒险", "zh-Hant": "動作冒險", "ja": "アクション＆アドベンチャー", "ko": "액션 & 어드벤처", "de": "Action & Abenteuer", "fr": "Action & Aventure", "es": "Acción y aventura", "it": "Azione e avventura", "pt": "Ação e aventura"},
	10762: {"zh-Hans": "儿童", "zh-Hant": "兒童", "ja": "キッズ", "ko": "키즈", "de": "Kinder", "fr": "Enfants", "es": "Infantil", "it": "Bambini", "pt": "Infantil"},
	10763: {"zh-Hans": "新闻", "zh-Hant": "新聞", "ja": "ニュース", "ko": "뉴스", "de": "Nachrichten", "fr": "Actualités", "es": "Noticias", "it": "Notiziario", "pt": "Notícias"},
	10764: {"zh-Hans": "真人秀", "zh-Hant": "真人秀", "ja": "リアリティ番組", "ko": "리얼리티", "de": "Reality-TV", "fr": "Téléréalité", "pt": "Reality show"},
	10765: {"zh-Hans": "科幻奇幻", "zh-Hant": "科幻奇幻", "ja": "SF＆ファンタジー", "ko": "SF & 판타지", "de": "Science-Fiction & Fantasy", "fr": "Science-Fiction & Fantastique", "es": "Ciencia ficción y fantasía", "it": "Fantascienza e fantasy", "pt": "Ficção científica e fantasia"},
	10766: {"zh-Hans": "肥皂剧", "zh-Hant": "肥皂劇", "ja": "ソープオペラ", "ko": "연속극", "de": "Seifenoper", "fr": "Feuilleton", "es": "Telenovela", "it": "Soap opera", "pt": "Novela"},
	10767: {"zh-Hans": "脱口秀", "zh-Hant": "脫口秀", "ja": "トーク番組", "ko": "토크쇼", "de": "Talkshow", "fr": "Talk-show", "es": "Programa de entrevistas", "it": "Talk show", "pt": "Talk show"},
	10768: {"zh-Hans": "战争政治", "zh-Hant": "戰爭政治", "ja": "戦争＆政治", "ko": "전쟁 & 정치", "de": "Krieg & Politik", "fr": "Guerre & Politique", "es": "Bélica y política", "it": "Guerra e politica", "pt": "Guerra e política"},
}

// fillGenreNames names a genre from builtin in the languages TMDB leaves
// it untranslated in: missing, the same as its English name, or in zh-Hant
// the same as its simplified Chinese one.
func fillGenreNames(names, builtin map[string]string) {
	en := names["en"]
	for lang, name := range builtin {
		got, ok := names[lang]
		if !ok || got == en || (lang == "zh-Hant" && got == names["zh-Hans"] && got != name) {
			names[lang] = name
		}
	}
}
