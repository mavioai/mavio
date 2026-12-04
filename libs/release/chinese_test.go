package release

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Goldens exported from MoviePilot by tools/testport/moviepilot/export.py,
// with MoviePilot as the oracle (docs/chinese.md §9.3). The tests compare
// what both models have: the type, the titles, the year, seasons, episodes
// and the release group. Cases Mavio does not match are skipped by ID with a
// reason.

type golden struct {
	ID     string `json:"id"`
	Fn     string `json:"fn"`
	Origin string `json:"origin"`
	Input  struct {
		Title       string   `json:"title"`
		Subtitle    string   `json:"subtitle"`
		Path        string   `json:"path"`
		CustomWords []string `json:"custom_words"`
	} `json:"input"`
	Output map[string]json.RawMessage `json:"output"`
}

func (g golden) str(key string) string {
	var s string
	_ = json.Unmarshal(g.Output[key], &s)
	return s
}

func (g golden) num(key string) (int, bool) {
	var n *int
	if err := json.Unmarshal(g.Output[key], &n); err != nil || n == nil {
		return 0, false
	}
	return *n, true
}

func (g golden) ints(key string) []int {
	var n []int
	_ = json.Unmarshal(g.Output[key], &n)
	return n
}

func readGoldens(t *testing.T, folder string) []golden {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "chinese", folder, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []golden
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var g golden
		if err := json.Unmarshal(sc.Bytes(), &g); err != nil {
			t.Fatal(err)
		}
		out = append(out, g)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// sameTitle reports whether a parsed title is MoviePilot's, ignoring case,
// punctuation and spacing.
func sameTitle(got []string, want string) bool {
	key := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune(" .-_:'!,?()", r) {
				return -1
			}
			return r
		}, strings.ToLower(foldWidth(s)))
	}
	for _, g := range got {
		if key(g) == key(want) {
			return true
		}
	}
	return false
}

// checkName compares Mavio's parse of a release name with MoviePilot's.
func checkName(t *testing.T, g golden) {
	t.Helper()
	title := g.Input.Title
	isTV := g.str("type") == "电视剧"
	if g.Fn == "meta_path" {
		title = g.Input.Path
	}
	var titles []string
	var year int
	var group string
	if isTV {
		var p *ParsedEpisodeInfo
		if g.Fn == "meta_path" {
			p = ParseSeriesPath(title)
		} else {
			p = ParseSeriesRelease(title, g.Input.Subtitle)
		}
		if p == nil {
			t.Fatalf("ParseSeriesRelease(%q) = nil, want a series (%s)", title, g.Origin)
		}
		titles = append(p.SeriesTitleInfo.AllTitles, p.SeriesTitleInfo.TitleWithoutYear, p.SeriesTitle)
		year, group = p.SeriesTitleInfo.Year, p.ReleaseGroup
		if season, ok := g.num("begin_season"); ok {
			if p.FullSeason || len(p.EpisodeNumbers) > 0 {
				if p.SeasonNumber != season {
					t.Errorf("season = %d, want = %d (%s)", p.SeasonNumber, season, g.Origin)
				}
			}
		}
		if want := g.ints("episode_list"); len(want) > 0 {
			got := p.EpisodeNumbers
			if len(got) == 0 {
				got = p.AbsoluteEpisodeNumbers
			}
			if !slices.Equal(got, want) {
				t.Errorf("episodes = %v, want = %v (%s)", got, want, g.Origin)
			}
		} else if !p.FullSeason && len(p.EpisodeNumbers) > 0 {
			t.Errorf("episodes = %v, want a season (%s)", p.EpisodeNumbers, g.Origin)
		}
	} else {
		var p *ParsedMovieInfo
		if g.Fn == "meta_path" {
			p = ParseMoviePath(title)
		} else {
			p = ParseMovieRelease(title, g.Input.Subtitle)
		}
		if p == nil {
			t.Fatalf("ParseMovieRelease(%q) = nil, want a movie (%s)", title, g.Origin)
		}
		titles, year, group = p.MovieTitles, p.Year, p.ReleaseGroup
	}
	for _, key := range []string{"cn_name", "en_name"} {
		if want := g.str(key); want != "" && !sameTitle(titles, want) {
			t.Errorf("titles = %q, want %s = %q (%s)", titles, key, want, g.Origin)
		}
	}
	if want := g.str("year"); want != "" && year != 0 && want != itoa(year) {
		t.Errorf("year = %d, want = %s (%s)", year, want, g.Origin)
	}
	if want := g.str("resource_team"); want != "" && !strings.Contains(want, "@") && !strings.EqualFold(group, want) {
		t.Errorf("group = %q, want = %q (%s)", group, want, g.Origin)
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// chineseSkips gives the reason a golden is not compared.
var chineseSkips = map[string]string{
	"metainfo_music_round_trip_preserves_fields-7cf301edcf":                 "MoviePilot reads audio files as music, which libs/release does not parse",
	"metainfo_routes_ape_filename_to_music-0b1f398ab2":                      "MoviePilot reads audio files as music, which libs/release does not parse",
	"metainfo_routes_audio_filename_to_music-f15bf0fe88":                    "MoviePilot reads audio files as music, which libs/release does not parse",
	"metainfo_routes_audio_path_to_music_without_parent_merge-4db332412c":   "MoviePilot reads audio files as music, which libs/release does not parse",
	"metainfopath_auxiliary_chinese_stem_uses_parent_title-123c4c0a49":      "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"metainfopath_chinese_parent_not_replaced_by_auxiliary_rule-853a5fcf59": "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"metainfopath_cn_title_containing_keyword_not_cleared-79b37c08ed":       "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"metainfopath_with_empty_custom_words-9de1388de4":                       "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"metainfopath_without_custom_words-d35cb074a8":                          "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"titles-6fa5acb21b": "MoviePilot takes an auxiliary file's Chinese stem or its extension for the title; Mavio reads the movie's folder",
	"numeric_video_filename_sets_single_episode_total-de3e904516": "A bare episode number without a folder is no release to Radarr or Sonarr",
	"titles-23a9bf73d7": "Sonarr's expressions do not read a bare episode range after the season (S01 13-14)",
	"titles-30c041f52a": "Sonarr reads E13-14 as episode 13 only",
	"titles-266aeb3bd4": "A season without a title is no release to Sonarr",
	"titles-5489e57351": "A season without a title is no release to Sonarr",
	"titles-aeea4bb891": "A season without a title is no release to Sonarr",
	"titles-3dde14469a": "A season folder without a file is no release; library scans read folders through libs/naming",
	"titles-32a4d161b7": "A bracketed Latin title without a group or Chinese characters is left to Sonarr, which does not read it",
	"titles-336ab2ff44": "MoviePilot takes the Japanese title for the Latin one; Mavio keeps the romaji and the Chinese title",
	"titles-337d3ac2ab": "Radarr reads Ultimate Cut as the edition, not as part of the title",
	"titles-488337a295": "Sonarr keeps the season in anime titles (Made in Abyss S2) for its scene mappings",
	"titles-48ae273aca": "Sonarr takes 3000 in the title for the year",
	"titles-6549839c00": "MoviePilot keeps the year joined to the Chinese title (新精武门1991)",
	"titles-76406b44c1": "Radarr keeps the leading date in the title",
	"titles-771a02c502": "MoviePilot keeps the year inside the title (哆啦A梦：大雄的宇宙小战争 2021) while Radarr takes 2021 as the year",
	"torrent_title_match_rejects_season_absent_from_target_series-9cb086bdbd": "MoviePilot's pattern for TrollHD carries a trailing space",
	"releasegroups-others-5e714cf584":                                         "MoviePilot's pattern for TrollHD carries a trailing space",
	"python_subtitle_episode_range_fin_rejects_numeric_suffix-3d8c3e651a":     "MoviePilot rejects 01-26Fin followed by a digit after the bracket; Mavio reads the range",
	"python_subtitle_episode_range_fin_rejects_numeric_suffix-a4fe5fef9f":     "MoviePilot rejects 01-26Fin followed by a digit; Mavio reads the range",
	"python_subtitle_negated_season_is_ignored-2831a41fae":                    "Radarr does not read a movie name without a year",
	"python_subtitle_negated_season_is_ignored-357a62caae":                    "Radarr does not read a movie name without a year",
	"python_subtitle_negated_season_is_ignored-d046e4333a":                    "Radarr does not read a movie name without a year",
	"custom_release_group_matches_multiple_adjacent_groups-97026da1fc":        "The upstream test adds DMG and VCB-Studio as custom groups, which the export leaves out; Sonarr reads the fansub bracket",
}

func runGoldens(t *testing.T, folder string, check func(*testing.T, golden)) {
	for _, g := range readGoldens(t, folder) {
		t.Run(g.ID, func(t *testing.T) {
			if reason := chineseSkips[g.ID]; reason != "" {
				t.Skip(reason)
			}
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("input: %q %q %q", g.Input.Title+g.Input.Path, g.Input.Subtitle, g.Input.CustomWords)
				}
			})
			check(t, g)
		})
	}
}

func TestChineseNames(t *testing.T) { runGoldens(t, "names", checkName) }

func TestChineseDescriptions(t *testing.T) { runGoldens(t, "descriptions", checkName) }

func TestChineseReleaseGroups(t *testing.T) {
	runGoldens(t, "groups", func(t *testing.T, g golden) {
		want := g.str("group")
		got := ParseReleaseGroup(g.Input.Title, Series)
		// MoviePilot joins several groups with "@"; Mavio keeps one of them.
		if !strings.EqualFold(got, want) && (!strings.Contains(want, "@") || !containsFoldAny(strings.Split(want, "@"), got)) {
			t.Errorf("ParseReleaseGroup(%q) = %q, want = %q (%s)", g.Input.Title, got, want, g.Origin)
		}
	})
}

func TestParseHanNumber(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want int
		ok   bool
	}{
		{"12", 12, true},
		{"１２", 12, true},
		{"十", 10, true},
		{"十二", 12, true},
		{"二十", 20, true},
		{"二十三", 23, true},
		{"一百零五", 105, true},
		{"两", 2, true},
		{"〇", 0, true},
		{"", 0, false},
		{"十a", 0, false},
	} {
		got, ok := ParseHanNumber(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ParseHanNumber(%q) = %d, %v, want = %d, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

// ruleSkips gives the reason a rule golden is not compared.
var ruleSkips = map[string]string{
	"custom_words_episode_offset_rejects_implicit_ep_expression-b63a851c9e": "Mavio refuses a rule whose expression is not of the grammar when it is saved; MoviePilot still applies its replacement",
	"metainfopath_with_custom_words-21471996b7":                             "A path's file name alone is no release name; library scans read paths through libs/naming",
}

func TestChineseRules(t *testing.T) {
	for _, g := range readGoldens(t, "rules") {
		t.Run(g.ID, func(t *testing.T) {
			if reason := ruleSkips[g.ID]; reason != "" {
				t.Skip(reason)
			}
			var lines []string
			for _, l := range g.Input.CustomWords {
				if !strings.HasPrefix(l, "@") { // MoviePilot's markers of shared rules
					lines = append(lines, l)
				}
			}
			var rules []TitleRule
			for _, l := range lines {
				r, err := ParseTitleRule(l)
				if err != nil {
					continue // MoviePilot ignores a rule that does not compile
				}
				rules = append(rules, r)
			}
			res := ApplyTitleRules(rules, g.Input.Title, g.Input.Subtitle)
			_, name := ExtractExplicitIDs(res.Title)
			if want := strings.TrimSpace(g.str("org_string")); name != want {
				t.Errorf("name = %q, want = %q (%s)", name, want, g.Origin)
			}
			var want []string
			_ = json.Unmarshal(g.Output["apply_words"], &want)
			if !slices.Equal(res.Applied, want) && (len(res.Applied) != 0 || len(want) != 0) {
				t.Errorf("applied = %q, want = %q (%s)", res.Applied, want, g.Origin)
			}
			if g.str("type") != "电视剧" {
				return
			}
			p := ParseSeriesRelease(name, res.Description)
			if p == nil {
				t.Fatalf("ParseSeriesRelease(%q, %q) = nil (%s)", name, res.Description, g.Origin)
			}
			if wantEps := g.ints("episode_list"); len(wantEps) > 0 {
				got := p.EpisodeNumbers
				if len(got) == 0 {
					got = p.AbsoluteEpisodeNumbers
				}
				if !slices.Equal(got, wantEps) {
					t.Errorf("episodes = %v, want = %v (%s)", got, wantEps, g.Origin)
				}
			}
		})
	}
}

func TestChineseIDs(t *testing.T) {
	for _, g := range readGoldens(t, "ids") {
		t.Run(g.ID, func(t *testing.T) {
			var source, id, rest string
			var ids ExplicitIDs
			if g.Fn == "meta_path" {
				// The ID is on the folder of the title.
				for part := range strings.SplitSeq(g.Input.Path, "/") {
					if e, _ := ExtractExplicitIDs(part); len(e.IDs) > 0 {
						ids = e
					}
				}
				source, id = g.str("media_source"), g.str("media_id")
			} else {
				ids, rest = ExtractExplicitIDs(g.Input.Title)
				var out struct {
					Title    string `json:"title"`
					Metainfo struct {
						Source       *string `json:"media_source"`
						ID           *string `json:"media_id"`
						Type         *string `json:"type"`
						BeginSeason  *int    `json:"begin_season"`
						EpisodeGroup *string `json:"episode_group"`
					} `json:"metainfo"`
				}
				raw, _ := json.Marshal(g.Output)
				_ = json.Unmarshal(raw, &out)
				if rest != strings.TrimSpace(out.Title) {
					t.Errorf("rest = %q, want = %q (%s)", rest, out.Title, g.Origin)
				}
				if out.Metainfo.Source != nil {
					source, id = *out.Metainfo.Source, *out.Metainfo.ID
				}
				if tp := out.Metainfo.Type; tp != nil && (*tp == "电视剧") != ids.Series {
					t.Errorf("series = %v, want type = %s (%s)", ids.Series, *tp, g.Origin)
				}
				if s := out.Metainfo.BeginSeason; s != nil && *s != ids.SeasonStart {
					t.Errorf("season = %d, want = %d (%s)", ids.SeasonStart, *s, g.Origin)
				}
				if eg := out.Metainfo.EpisodeGroup; eg != nil && *eg != ids.EpisodeGroup {
					t.Errorf("episode group = %q, want = %q (%s)", ids.EpisodeGroup, *eg, g.Origin)
				}
			}
			gotSource, gotID := ids.Primary()
			if source == "themoviedb" {
				source = "tmdb"
			}
			if gotSource != source || gotID != id {
				t.Errorf("Primary() = %s %s, want = %s %s (%s)", gotSource, gotID, source, id, g.Origin)
			}
		})
	}
}

func TestEvalEpisodeExpression(t *testing.T) {
	for _, tt := range []struct {
		expr string
		ep   int
		want int
		err  bool
	}{
		{"EP+1", 3, 4, false},
		{"EP-46", 47, 1, false},
		{"2*EP-1", 3, 5, false},
		{"EP+EP-1", 3, 5, false},
		{"EP//2", 7, 3, false},
		{"EP/2", 7, 3, false},
		{"(EP+1)%3", 4, 2, false},
		{"-EP", 2, -2, false},
		{"2EP", 1, 0, true},
		{"EP2", 1, 0, true},
		{"EP+", 1, 0, true},
		{"", 1, 0, true},
		{"EP/0", 1, 0, true},
	} {
		got, err := EvalEpisodeExpression(tt.expr, tt.ep)
		if got != tt.want || (err != nil) != tt.err {
			t.Errorf("EvalEpisodeExpression(%q, %d) = %d, %v, want = %d, error %v", tt.expr, tt.ep, got, err, tt.want, tt.err)
		}
	}
}

func TestHanNumeral(t *testing.T) {
	for n, want := range map[int]string{0: "零", 1: "一", 10: "十", 12: "十二", 20: "二十", 105: "一百零五", 110: "一百一十", -44: "负四十四", 1001: "一千零一"} {
		if got := HanNumeral(n); got != want {
			t.Errorf("HanNumeral(%d) = %q, want = %q", n, got, want)
		}
	}
}

func TestCleanChineseTitles(t *testing.T) {
	for _, tt := range []struct{ a, b string }{
		{"慶餘年", "庆余年"}, {"流浪地球２", "流浪地球2"}, {"葬送的芙莉蓮", "葬送的芙莉莲"}, {"進擊的巨人：最終季", "进击的巨人 最终季"},
	} {
		if a, b := CleanSeriesTitle(tt.a), CleanSeriesTitle(tt.b); a != b || a == "" {
			t.Errorf("CleanSeriesTitle(%q) = %q, CleanSeriesTitle(%q) = %q, want equal", tt.a, a, tt.b, b)
		}
		if a, b := CleanMovieTitle(tt.a), CleanMovieTitle(tt.b); a != b || a == "" {
			t.Errorf("CleanMovieTitle(%q) = %q, CleanMovieTitle(%q) = %q, want equal", tt.a, a, tt.b, b)
		}
	}
}
