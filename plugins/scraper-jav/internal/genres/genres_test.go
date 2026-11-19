// Ported from https://github.com/peach-mitao/peach/blob/9ecef3d4ec4694218efabf03551eb40a48d559a4/tests/test_genre_taxonomy.py
// Each test is named after the Peach test method it ports. Peach's tags are
// the zh-Hans names of the genres here, so the wanted values are their keys.
// Assertions on Peach's catalog_rules, profile table, user decisions and
// warning lines have no counterpart here: the server keeps the review queue
// and its decisions, and the plugin has no profile tags.

package genres

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

// mapAll maps words as Peach's map_genres: keys deduplicated in order of first
// appearance, unknown words returned as written with whitespace collapsed,
// words that are not content in neither.
func mapAll(words ...string) (keys, unknown []string) {
	keys, unknown = []string{}, []string{}
	seen := map[string]bool{}
	for _, word := range words {
		norm := normalize(word)
		if norm == "" {
			continue
		}
		switch key, kind := Map(word); kind {
		case Content:
			if !slices.Contains(keys, key) {
				keys = append(keys, key)
			}
		case Unknown:
			if !seen[norm] {
				seen[norm] = true
				unknown = append(unknown, strings.Join(strings.Fields(word), " "))
			}
		case NotContent:
		}
	}
	return keys, unknown
}

func checkMapAll(t *testing.T, words, wantKeys, wantUnknown []string) {
	t.Helper()
	keys, unknown := mapAll(words...)
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("mapAll(%q) keys: got = %q, want = %q", words, keys, wantKeys)
	}
	if !slices.Equal(unknown, wantUnknown) {
		t.Errorf("mapAll(%q) unknown: got = %q, want = %q", words, unknown, wantUnknown)
	}
}

func checkMap(t *testing.T, word, wantKey string, wantKind Kind) {
	t.Helper()
	if key, kind := Map(word); key != wantKey || kind != wantKind {
		t.Errorf("Map(%q): got = %q, %v, want = %q, %v", word, key, kind, wantKey, wantKind)
	}
}

// keyCase is a word and the key it maps to.
type keyCase struct{ word, key string }

func checkKeys(t *testing.T, cases []keyCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.word, func(t *testing.T) {
			checkMap(t, tc.word, tc.key, Content)
		})
	}
}

// spellings maps every word to one key.
func spellings(key string, words ...string) []keyCase {
	cases := make([]keyCase, len(words))
	for i, w := range words {
		cases[i] = keyCase{w, key}
	}
	return cases
}

func checkNotContent(t *testing.T, words ...string) {
	t.Helper()
	for _, word := range words {
		if _, kind := Map(word); kind != NotContent {
			t.Errorf("Map(%q) kind: got = %v, want = %v", word, kind, NotContent)
		}
	}
}

func checkUnknown(t *testing.T, words ...string) {
	t.Helper()
	for _, word := range words {
		checkMap(t, word, "", Unknown)
	}
}

// --- Vocabulary invariants (not in Peach) ---

func TestEveryAliasMapsToItsOwnGenre(t *testing.T) {
	owner := map[string]string{}
	for _, g := range All() {
		if len(g.Aliases) == 0 {
			t.Errorf("%s aliases: got = none, want = at least one", g.Key)
		}
		for _, alias := range g.Aliases {
			norm := normalize(alias)
			if other, ok := owner[norm]; ok {
				t.Errorf("alias %q owner: got = %s and %s, want = one genre", alias, other, g.Key)
			}
			owner[norm] = g.Key
			checkMap(t, alias, g.Key, Content)
		}
	}
}

func TestEveryGenreHasAllFourNames(t *testing.T) {
	keys := map[string]bool{}
	for _, g := range All() {
		if keys[g.Key] {
			t.Errorf("key %s: got = twice, want = once", g.Key)
		}
		keys[g.Key] = true
		slug, ok := strings.CutPrefix(g.Key, "jav:")
		if !ok || slug == "" || strings.Trim(slug, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" ||
			strings.HasPrefix(slug, "-") || strings.HasSuffix(slug, "-") || strings.Contains(slug, "--") {
			t.Errorf("key: got = %q, want = jav:<lowercase kebab-case slug>", g.Key)
		}
		for _, lang := range []string{"ja", "zh-Hans", "zh-Hant", "en"} {
			if name := g.Names[lang]; strings.TrimSpace(name) == "" {
				t.Errorf("%s name in %s: got = %q, want = a name", g.Key, lang, name)
			}
		}
		if len(g.Names) != 4 {
			t.Errorf("%s names: got = %d, want = 4", g.Key, len(g.Names))
		}
	}
}

func TestNoNameIsAnotherGenresAlias(t *testing.T) {
	for _, g := range All() {
		for lang, name := range g.Names {
			if key, kind := Map(name); kind == Content && key != g.Key {
				t.Errorf("%s name %q in %s: got = alias of %s, want = its own or none", g.Key, name, lang, key)
			}
		}
	}
}

func TestEnglishNamesAreASCII(t *testing.T) {
	for _, g := range All() {
		if strings.ContainsFunc(g.Names["en"], func(r rune) bool { return r > unicode.MaxASCII }) {
			t.Errorf("%s en: got = %q, want = ASCII", g.Key, g.Names["en"])
		}
	}
}

func TestAllReturnsACopy(t *testing.T) {
	first := All()
	first[0].Names["en"] = "changed"
	first[0].Aliases[0] = "changed"
	if second := All(); second[0].Names["en"] == "changed" || second[0].Aliases[0] == "changed" {
		t.Errorf("All after a change: got = %v, want = the vocabulary unchanged", second[0])
	}
}

func TestEmptyWordIsNotContent(t *testing.T) {
	checkMap(t, "", "", NotContent)
	checkMap(t, " 　", "", NotContent)
}

func TestJavDBWords(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   int
		ids    []string
		want   []string
		wantOK bool
	}{
		{"known", 0, []string{"18", "17", " 18 "}, []string{"中出", "巨乳"}, true},
		{"hidden", 0, []string{"35", "72"}, []string{"口交"}, true},
		{"kind", 3, []string{"24"}, []string{"無碼"}, true},
		{"unknown id", 0, []string{"18", "9999"}, nil, false},
		{"not digits", 0, []string{"x1"}, nil, false},
		{"negative kind", -1, []string{"18"}, nil, false},
		{"none", 0, nil, []string{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := JavDBWords(tc.kind, tc.ids)
			if ok != tc.wantOK || !slices.Equal(got, tc.want) {
				t.Errorf("JavDBWords(%d, %q): got = %q, %v, want = %q, %v", tc.kind, tc.ids, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// --- SimplifiedSourceGenreTests ---

func TestEveryRegisteredChineseSpellingHasTheSameSimplifiedProjection(t *testing.T) {
	t.Skip("needs OpenCC's t2s conversion; the simplified spellings Peach generated with it are aliases here")
}

func TestSimplifiedSourcesKeepUserOverridesAndUnknownWords(t *testing.T) {
	// The user override half has no counterpart: decisions are the server's.
	checkMapAll(t, []string{"护士", "業餘", "业余", "无码破解", "4小时以上作品", "未知类别"},
		[]string{"jav:nurse", "jav:amateur"}, []string{"未知类别"})
}

// --- GenreTaxonomyTests ---

func TestOfficeRoleAndUniformKeepSeparateDimensions(t *testing.T) {
	// The catalog_rules half has no counterpart.
	checkMapAll(t, []string{"OL", "Secretary", "Office Lady", "スーツ", "Business Suit"},
		[]string{"jav:office-lady", "jav:business-suit"}, nil)
}

func TestCatEarsShareOneTargetAcrossSourceSpellings(t *testing.T) {
	checkMapAll(t, []string{"猫耳", "貓耳女"}, []string{"jav:cat-ears"}, nil)
}

func TestPublicJavdbSimplifiedCategoriesShareVerifiedTargets(t *testing.T) {
	checkMapAll(t, []string{"蕩婦", "荡妇", "戀腿癖", "恋腿癖"}, []string{"jav:slut", "jav:leg-fetish"}, nil)
}

func TestAnalRegionIsDistinctFromAnalIntercourse(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:anal-play", "Anal", "Anal Play", "アナル", "アナル責め", "アナルシリーズ", "肛門・肛交"),
		spellings("jav:anal-sex", "Anal Sex", "アナルセックス", "アナルファック", "アナル中出し"),
	))
}

func TestJavdbCategoriesHaveExplicitExistingVocabularyTargets(t *testing.T) {
	checkMapAll(t, []string{"高跟鞋", "絲襪、過膝襪", "白天出軌", "女大學生", "第一人稱攝影", "4小時以上作品", "單體作品", "尚未收錄的分類"},
		[]string{"jav:high-heels", "jav:pantyhose", "jav:cheating", "jav:student", "jav:pov"}, []string{"尚未收錄的分類"})
	checkMap(t, "靴子", "jav:boots", Content)
}

func TestJavdbAliasesShareTheExistingSemanticTargets(t *testing.T) {
	for _, tc := range []struct{ chinese, existing, key string }{
		{"溫泉", "Hot Spring", "jav:hot-spring"},
		{"女同性戀", "Lesbian", "jav:lesbian"},
		{"女同接吻", "レズキス", "jav:lesbian"},
		{"強姦", "レイプ", "jav:forced-scenario"},
		{"偷窺", "盗撮", "jav:voyeur"},
		{"處女", "Virgin", "jav:virgin"},
		{"爛醉如泥的", "泥酔", "jav:drunk"},
		{"黑人演員", "黒人男優", "jav:black-actor"},
		{"家教", "Private Tutor", "jav:private-tutor"},
		{"童年朋友", "幼なじみ", "jav:childhood-friend"},
		{"變性者", "Transsexual", "jav:transgender"},
		{"肉肉女", "Chubby", "jav:voluptuous"},
		{"水手服", "Sailor Uniform", "jav:uniform"},
		{"學校泳裝", "School Swimsuits", "jav:swimsuit"},
		{"手指插入", "Fingering", "jav:handjob"},
		{"手淫", "Masturbation", "jav:masturbation"},
		{"輪姦", "Gangbang", "jav:orgy"},
		{"兩男兩女", "Foursome", "jav:threesome"},
		{"打屁股", "Spanking", "jav:bdsm"},
		{"灌腸", "Enema", "jav:scat"},
		{"假陽具", "Dildo", "jav:sex-toys"},
		{"肛交", "Anal Sex", "jav:anal-sex"},
		{"薄馬賽克", "ギリモザ", "jav:light-mosaic"},
		{"數位馬賽克", "Digital Mosaic", "jav:censored"},
	} {
		t.Run(tc.chinese, func(t *testing.T) {
			checkMapAll(t, []string{tc.chinese, tc.existing, tc.chinese}, []string{tc.key}, nil)
		})
	}
}

func TestJavdbAliasesKeepDistinctOrUnsupportedMeaningsUnmapped(t *testing.T) {
	raw := []string{"口爆/吞精", "車站性交", "天賦", "觸摸打字", "養尊處優", "婆婆", "女主播", "女檢察官"}
	checkMapAll(t, raw, nil, raw)
}

func TestConfirmedJavdbTranslationsPreserveSemanticDimensions(t *testing.T) {
	checkMapAll(t, []string{
		"靴子", "高跟鞋", "濕身", "濕透", "流汗", "飲尿", "尿失禁",
		"妓女", "風俗嬢", "風俗", "雙性人", "變性者", "母親", "亂倫",
		"女醫生", "護士", "Female Investigator", "戀腿癖", "美腳", "戀乳癖", "美乳",
		"子宮頸", "正太控", "瘦小身型",
	}, []string{
		"jav:boots", "jav:high-heels", "jav:wet", "jav:sweaty", "jav:drinking-pee", "jav:peeing",
		"jav:sex-worker", "jav:adult-parlor", "jav:futanari", "jav:transgender", "jav:mother", "jav:stepfamily",
		"jav:female-doctor", "jav:nurse", "jav:female-investigator", "jav:leg-fetish", "jav:beautiful-legs",
		"jav:breast-fetish", "jav:beautiful-tits", "jav:cervix", "jav:shotacon", "jav:petite",
	}, nil)
}

func TestJavdbCategoryLinkIdentitiesShareChineseAndEnglishTargets(t *testing.T) {
	for _, tc := range []struct{ chinese, english, key string }{
		{"雙性人", "Futanari", "jav:futanari"},
		{"妓女", "Prostitutes", "jav:sex-worker"},
		{"戀腿癖", "Leg Fetish", "jav:leg-fetish"},
		{"戀乳癖", "Busty Fetish", "jav:breast-fetish"},
		{"蠻橫嬌羞", "Tsundere", "jav:tsundere"},
		{"子宮頸", "Cervix", "jav:cervix"},
	} {
		t.Run(tc.chinese, func(t *testing.T) {
			checkMapAll(t, []string{tc.chinese, tc.english, tc.chinese}, []string{tc.key}, nil)
		})
	}
}

func TestJavdbSourceVersionLabelsDoNotAssertLocalFileAttributes(t *testing.T) {
	checkMapAll(t, []string{"無碼流出", "無碼破解", "HDTV", "共演", "店長推薦"}, nil, nil)
	// A site's 4K says an official 4K release exists, not that the file is 4K.
	checkMapAll(t, []string{"4K", "4k", "4K撮影"}, nil, nil)
	checkMapAll(t, []string{"無修正", "肛交", "女醫生"}, []string{"jav:uncensored", "jav:anal-sex", "jav:female-doctor"}, nil)
}

func TestConfirmedTagsHaveFilterGroups(t *testing.T) {
	t.Skip("checks Peach's catalog_rules filter groups, which have no counterpart")
}

func TestJavdbAliasesPreserveSceneBehaviorAndAnalBoundaries(t *testing.T) {
	checkMapAll(t, []string{"戶外", "Exhibitionism", "洗澡", "溫泉", "手淫", "手指插入", "Anal", "肛交", "肛門・肛交"},
		[]string{
			"jav:outdoors", "jav:exhibitionism", "jav:bathroom", "jav:hot-spring", "jav:masturbation",
			"jav:handjob", "jav:anal-play", "jav:anal-sex",
		}, nil)
}

func TestEveryProjectionLandsInTheExistingCatalogVocabulary(t *testing.T) {
	t.Skip("checks Peach's catalog_rules vocabulary; TestEveryGenreHasAllFourNames checks the genres here")
}

func TestJapaneseAndEnglishKeysShareOneTableAndOneValueSpace(t *testing.T) {
	checkKeys(t, []keyCase{
		{"中出し", "jav:creampie"},
		{"パイパン", "jav:shaved-pussy"},
		{"女子校生", "jav:student"},
		{"寝取り・寝取られ", "jav:ntr"},
		{"巨乳", "jav:big-tits"},
		{"美乳", "jav:beautiful-tits"},
	})
	// Body measurements have no genre.
	for _, word := range []string{"Dカップ", "Gカップ", "Jカップ"} {
		if _, kind := Map(word); kind == Content {
			t.Errorf("Map(%q) kind: got = %v, want = not content", word, kind)
		}
	}
	// Release, marketing and format categories are not content.
	checkNotContent(t, "独占配信", "配信専用", "単体作品", "企画", "店長推薦作品",
		"ハイビジョン", "フルハイビジョン(FHD)", "1080p", "60fps", "4時間以上作品", "AV女優")
}

func TestNoGenreMapsIntoADroppedTag(t *testing.T) {
	// The catalog_rules half has no counterpart; おっぱい says no more than
	// "breasts" and is not content.
	checkMapAll(t, []string{"おっぱい"}, nil, nil)
}

func TestNoGenreMapsIntoARetiredName(t *testing.T) {
	t.Skip("checks Peach's catalog_rules retired names, which have no counterpart")
}

func TestContentAndNonContentTablesDoNotOverlap(t *testing.T) {
	for _, word := range notContent {
		if key, ok := vocab.content[normalize(word)]; ok {
			t.Errorf("%q: got = content of %s and not content, want = one of them", word, key)
		}
	}
	for _, g := range genres {
		for _, alias := range g.Aliases {
			if isNotContent(normalize(alias)) {
				t.Errorf("alias %q of %s: got = not content, want = content", alias, g.Key)
			}
		}
	}
}

func TestCaseAndWidthVariantsHitTheSameEntry(t *testing.T) {
	checkKeys(t, []keyCase{
		{"Deep Throat", "jav:deep-throat"},
		{"deep throat", "jav:deep-throat"},
		{"ＤＥＥＰ　ＴＨＲＯＡＴ", "jav:deep-throat"},
		{"３Ｐ", "jav:threesome"},
	})
}

func TestJapaneseAndEnglishSourcesProjectToOneTag(t *testing.T) {
	for _, pair := range [][2]string{
		{"Creampie", "中出し"},
		{"Blowjob", "フェラチオ"},
		{"Big Tits", "巨乳"},
		// Breast size has one grade: sites disagree where Big ends and Huge begins.
		{"Huge Tits", "巨乳"},
		{"Lunch Box Fuck", "駅弁"},
	} {
		left, _ := Map(pair[0])
		right, _ := Map(pair[1])
		if left == "" || left != right {
			t.Errorf("Map(%q): got = %q, want = Map(%q) = %q", pair[0], left, pair[1], right)
		}
	}
}

func TestMarketingAndFormatCategoriesAreExcludedNotMissing(t *testing.T) {
	checkMapAll(t, []string{"AV女優", "単体作品", "サンプル動画", "ハイビジョン"}, nil, nil)
	checkNotContent(t, "Featured Actress")
}

func TestUnrecognisedGenresComeBackForRegistration(t *testing.T) {
	checkMapAll(t, []string{"Creampie", "まだ知らない分類", "Creampie"}, []string{"jav:creampie"}, []string{"まだ知らない分類"})
}

func TestOrderIsFirstAppearanceAndDuplicatesCollapse(t *testing.T) {
	checkMapAll(t, []string{"巨乳", "Creampie", "Big Tits", "中出し"}, []string{"jav:big-tits", "jav:creampie"}, nil)
}

func TestCampaignNamesAreExcludedByShapeNotByEnumeration(t *testing.T) {
	checkNotContent(t, "プレステージ20周年特別企画", "春のBIGセール",
		"プレステージグループ秋の企画祭り", "プレステージ40％オフセール",
		"BIG Sale Part 2", "Summer BIG Sale", "Adult Summer Campaign", "MOODYZ Fan Campaign")
	checkMapAll(t, []string{"中出し", "春のBIGセール"}, []string{"jav:creampie"}, nil)
	// The shapes must not catch content.
	for _, word := range []string{"中出し", "巨乳", "コスプレ", "痴女"} {
		if _, kind := Map(word); kind != Content {
			t.Errorf("Map(%q) kind: got = %v, want = %v", word, kind, Content)
		}
	}
}

func TestAbw220ReproducesTheMgsProductPage(t *testing.T) {
	checkMapAll(t, []string{
		"MGS限定特典映像", "性教育", "中出し", "巨乳", "スレンダー",
		"単体作品", "フルハイビジョン(FHD)", "プレステージ20周年特別企画",
	}, []string{"jav:sex-education", "jav:creampie", "jav:big-tits", "jav:slender"}, nil)
}

func TestTraditionalNfoSpellingsShareTheSameTaxonomy(t *testing.T) {
	checkMapAll(t, []string{"主觀視角", "苗條", "單體作品", "MGSだけのおまけ映像付き", "フルハイビジョン(FHD)"},
		[]string{"jav:pov", "jav:slender"}, nil)
}

func TestNonContentPatternsStayNarrow(t *testing.T) {
	if got := len(notContentPatterns); got != 6 {
		t.Errorf("patterns: got = %d, want = 6", got)
	}
}

func TestNoPatternCarriesAControlCharacter(t *testing.T) {
	for _, re := range notContentPatterns {
		if strings.ContainsFunc(re.String(), func(r rune) bool { return r < 32 }) {
			t.Errorf("pattern %q: got = a control character, want = none", re.String())
		}
	}
}

func TestUncensoredSourceVocabulariesProjectToo(t *testing.T) {
	checkMapAll(t, []string{"オリジナル動画", "美乳", "中出し", "パイパン", "オナニー", "手コキ", "69", "クンニ", "初裏", "スレンダー"},
		[]string{
			"jav:beautiful-tits", "jav:creampie", "jav:shaved-pussy", "jav:masturbation", "jav:handjob",
			"jav:sixty-nine", "jav:cunnilingus", "jav:first-uncensored", "jav:slender",
		}, nil)
	checkMapAll(t, []string{"中出し", "潮吹き", "淫語", "騎乗位", "口内発射", "看護婦", "指マン"},
		[]string{
			"jav:creampie", "jav:squirting", "jav:dirty-talk", "jav:cowgirl", "jav:cum-in-mouth",
			"jav:nurse", "jav:handjob",
		}, nil)
	checkNotContent(t, "1080p", "60fps", "AV女優", "超VIP", "オリジナル動画")
}

// --- VocabularyHygieneTests ---

func TestNoRetiredNameSurvivesAnywhere(t *testing.T) {
	t.Skip("checks Peach's catalog_rules and taste dimensions, which have no counterpart")
}

func TestEveryRetiredNamePointsAtALiveTag(t *testing.T) {
	t.Skip("checks Peach's catalog_rules retired names, which have no counterpart")
}

func TestAnEnglishWordIsJudgedTheSameAsItsJapaneseOriginal(t *testing.T) {
	for _, pair := range [][2]string{
		{"企画", "Variety"},
		{"盗撮・のぞき", "Peeping"},
		{"美脚", "Legs"},
		{"足フェチ", "Foot Fetish"},
		{"家庭教師", "Private Tutor"},
	} {
		jaKey, jaKind := Map(pair[0])
		enKey, enKind := Map(pair[1])
		if enKey != jaKey || enKind != jaKind {
			t.Errorf("Map(%q): got = %q, %v, want = %q, %v", pair[1], enKey, enKind, jaKey, jaKind)
		}
	}
}

func TestAFootFetishGenreIsNotAPairOfNiceLegs(t *testing.T) {
	checkKeys(t, []keyCase{
		{"Foot Fetish", "jav:foot-fetish"},
		{"足フェチ", "jav:foot-fetish"},
		{"Legs", "jav:beautiful-legs"},
		{"美脚", "jav:beautiful-legs"},
	})
}

func TestTheNameTheLibraryActuallyUsesWins(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:compilation", "総集編", "ベスト・総集編", "Compilation"),
		spellings("jav:dirty-talk", "淫語", "Dirty Talk"),
	))
}

func TestASourceThatOnlyPublishesEnglishStillReachesOneTag(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:kissing", "Kiss", "キス"),
		spellings("jav:ahegao", "Ahegao", "アヘ顔"),
		spellings("jav:femdom", "Femdom", "女王様"),
		spellings("jav:petite", "Tiny Girl", "小柄"),
		spellings("jav:oil-lotion", "Oil", "ローション・オイル"),
		spellings("jav:facesitting", "Sitting on Face", "顔面騎乗"),
		spellings("jav:beautiful-skin", "Beautiful Skin", "美肌"),
	))
}

func TestEveryToyNameCollapsesIntoOneTag(t *testing.T) {
	checkKeys(t, spellings("jav:sex-toys", "Sex Toy", "Sex Toys", "大人のおもちゃ", "おもちゃ",
		"Vibrator", "Big Vibrator", "Egg Vibrator", "バイブ", "ローター", "電マ"))
}

func TestACatchAllBucketIsExcludedNotRegistered(t *testing.T) {
	checkNotContent(t, "Fetish", "フェチ", "その他フェチ", "Other Fetishes", "Various Professions", "職業色々")
	checkNotContent(t, "ジーンズ", "短パン", "店員", "買い物")
}

func TestTwoSourceWordsForOneThingLandOnOneTag(t *testing.T) {
	checkKeys(t, []keyCase{
		{"Peeping", "jav:voyeur"},
		{"Voyeur", "jav:voyeur"},
		{"High Heels", "jav:high-heels"},
		// A private tutor and a school teacher are two things.
		{"家庭教師", "jav:private-tutor"},
		{"女教師", "jav:teacher"},
	})
}

func TestEverySpellingASourceUsesReachesTheSameTag(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:doggy-style", "Doggystyle", "Doggy Style", "Doggy", "バック", "後背位"),
		spellings("jav:deep-throat", "Deep Throat", "Deepthroat", "Irrumatio", "イラマチオ"),
		spellings("jav:handjob", "Handjob", "Hand Job", "Fingering", "指マン", "手マン"),
		spellings("jav:titjob", "Titty Fuck", "Tit Fuck", "Paizuri", "パイズリ"),
		spellings("jav:squirting", "Squirting", "Squirt", "潮吹き"),
		spellings("jav:threesome", "Threesome", "Foursome", "3P・4P", "3P/4P", "4P"),
		spellings("jav:orgy", "Orgy", "Gangbang", "Gang Bang", "Group Sex", "乱交"),
		spellings("jav:sex-toys", "Sex Toy", "Toys", "Dildo", "おもちゃ", "オモチャ", "Pinkrotor", "ピンクローター"),
		spellings("jav:facesitting", "Facesitting", "Face Sitting", "顔面騎乗"),
		spellings("jav:big-tits", "Big Tits", "Big Boobs", "Busty", "巨乳"),
		spellings("jav:small-tits", "Small Tits", "Tiny Tits", "Flat Chest", "貧乳"),
		spellings("jav:slender", "Slender", "Slim", "Skinny", "細身", "スレンダー"),
		spellings("jav:petite", "Tiny Girl", "Petite", "小柄", "ミニマム"),
		spellings("jav:tall", "Tall Girl", "Tall", "長身", "高身長", "高身長グラマラス"),
		spellings("jav:pantyhose", "Pantyhose", "パンスト", "タイツ", "ストッキング", "網タイツ"),
		spellings("jav:kimono", "Kimono", "Yukata", "着物", "浴衣", "和服・浴衣"),
		spellings("jav:twintails", "Twintails", "Pigtails", "ツインテール"),
		spellings("jav:married-woman", "Married Woman", "Housewife", "Wife", "主婦", "人妻"),
		spellings("jav:student", "School Girls", "Schoolgirl", "Student", "女学生", "女子校生"),
		spellings("jav:nurse", "Nurse", "看護婦", "看護師", "ナース"),
		spellings("jav:flight-attendant", "Stewardess", "Flight Attendant", "キャビンアテンダント"),
		spellings("jav:bathroom", "Bath", "Shower", "Bathroom", "お風呂", "シャワー", "入浴"),
		spellings("jav:school", "School", "Classroom", "学校", "教室", "学園もの"),
		spellings("jav:hotel", "Hotel", "ホテル"),
		spellings("jav:office", "Office", "オフィス"),
		spellings("jav:bondage", "Bondage", "Shibari", "Tied Up", "緊縛", "縛り"),
		spellings("jav:ntr", "Cuckold", "Netorare", "寝取り", "寝取られ"),
		spellings("jav:cheating", "Cheating Wife", "Cheating", "不倫", "浮気"),
		spellings("jav:voyeur", "Voyeur", "盗撮", "盗撮・のぞき"),
		spellings("jav:uncensored", "Uncensored", "無修正"),
		spellings("jav:vr", "Virtual Reality", "VR", "VR専用"),
	))
}

func TestADebutIsFiledWithTheFirstShoot(t *testing.T) {
	checkKeys(t, spellings("jav:debut", "初撮り", "デビュー作品", "Debut"))
}

func TestFameAndMoodWordsAreExcludedNotRegistered(t *testing.T) {
	checkNotContent(t, "Famous Name", "Hardcore Fuck", "Scream for Joy", "Choker", "Kawaii Fashion")
	checkMapAll(t, []string{"Famous Name", "中出し"}, []string{"jav:creampie"}, nil)
}

func TestTheNewlyLocalisedWordsReachTheirTag(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:adult-parlor", "風俗", "ソープ", "Soapland", "デリヘル"),
		spellings("jav:hot-spring", "温泉", "Hot Spring"),
		spellings("jav:blonde", "金髪・ブロンド", "Blonde", "金髪", "ブロンド"),
		spellings("jav:short-hair", "Short Hair", "ショートヘア", "短髪"),
		spellings("jav:sports", "スポーツ", "Sports", "アスリート"),
		spellings("jav:virgin-man", "童貞", "Virgin Boy"),
		spellings("jav:virgin", "処女", "Virgin"),
		spellings("jav:sweaty", "汗だく", "Sweaty", "汗"),
		spellings("jav:drunk", "泥酔", "Drunk", "酔っ払い"),
		spellings("jav:aphrodisiac", "ドラッグ", "媚薬", "Aphrodisiac"),
		spellings("jav:genital-close-up", "局部アップ", "Close Up", "Close-Up"),
		spellings("jav:beautiful-pussy", "Nice Pussy", "Beautiful Pussy"),
		spellings("jav:voluptuous", "Glamorous Body", "グラマー"),
		spellings("jav:documentary", "ドキュメンタリー", "Documentary"),
		spellings("jav:image-video", "イメージビデオ", "Image Video", "グラビア"),
		spellings("jav:molester", "痴漢", "Molester", "Groping"),
		spellings("jav:pregnant", "妊婦", "妊娠", "Pregnant"),
		spellings("jav:big-cock", "巨根", "Big Cock", "デカチン"),
		spellings("jav:peeing", "放尿", "Peeing", "おしっこ"),
		spellings("jav:black-actor", "黒人", "Black Guy"),
	))
}

func TestTheFirstTimeIsToldApartByWhoseFirstTimeItIs(t *testing.T) {
	checkMapAll(t, []string{"童貞", "処女"}, []string{"jav:virgin-man", "jav:virgin"}, nil)
	checkKeys(t, []keyCase{{"Virgin", "jav:virgin"}, {"Virgin Boy", "jav:virgin-man"}})
}

func TestWordsWhoseMeaningIsNotSettledStayOnTheReviewPage(t *testing.T) {
	checkUnknown(t, "Inter")
}

// --- Fc2SellerTagTests ---

func TestTheVariantsOfOneActLandOnItsTag(t *testing.T) {
	for _, tc := range slices.Concat(
		spellings("jav:blowjob", "フェラ抜き", "仁王立ちフェラ", "ノーハンドフェラ", "馬乗りフェラ", "Ｗフェラ", "玉舐め", "裏筋舐め", "口淫"),
		spellings("jav:cleanup-blowjob", "お掃除フェラ", "お掃除", "掃除"),
		spellings("jav:cum-in-mouth", "舌上発射", "舌上射精"),
		spellings("jav:cum-swallowing", "精飲"),
		spellings("jav:titjob", "挟射", "馬乗りパイズリ", "着衣パイズリ"),
		spellings("jav:ejaculation", "2回射精", "大量射精", "大量発射", "ザーメン発射"),
		spellings("jav:cum-milking", "精子を搾り取", "搾り取", "ザーメン搾り取", "精液搾り"),
		spellings("jav:creampie", "濃厚中出し", "膣内射精", "生セックス", "生SEX", "ザーメン注入"),
		spellings("jav:anal-sex", "アナルファック", "AF", "アナル中出し"),
		spellings("jav:rimming", "アナル舐め"),
		spellings("jav:glans-teasing", "亀頭責め"),
		spellings("jav:missionary", "正常位"),
		spellings("jav:pounding", "ピストン", "ガン突き"),
		spellings("jav:armpit", "腋コキ", "わき"),
		spellings("jav:sex-toys", "オナホ", "ローター責め", "コックリング", "アナルプラグ"),
	) {
		t.Run(tc.word, func(t *testing.T) {
			checkMapAll(t, []string{tc.word}, []string{tc.key}, nil)
		})
	}
}

func TestSpellingVariantsAndCostumesReachTheExistingTags(t *testing.T) {
	for _, tc := range slices.Concat(
		spellings("jav:shaved-pussy", "ぱいぱん"),
		spellings("jav:beautiful-pussy", "スジマン"),
		spellings("jav:cat-ears", "猫耳"),
		spellings("jav:uniform", "セーラー"),
		spellings("jav:gym-clothes", "体操着", "体操服"),
		spellings("jav:bunny-girl", "バニー"),
		spellings("jav:swimsuit", "競泳水着"),
		spellings("jav:leather-latex", "ボンテージ", "エナメル"),
		spellings("jav:cosplay", "コス", "コスチューム", "サキュバス"),
		spellings("jav:massage", "メンズエステ", "メンエス"),
		spellings("jav:voyeur", "隠し撮り"),
		spellings("jav:ntr", "他人棒"),
		spellings("jav:married-woman", "奥様"),
		spellings("jav:uncensored", "無", "モ無し"),
	) {
		t.Run(tc.word, func(t *testing.T) {
			checkMapAll(t, []string{tc.word}, []string{tc.key}, nil)
		})
	}
}

func TestAGravureIdolIsAnIdolOnAWorkAndATradeOnAProfile(t *testing.T) {
	// The profile half has no counterpart: the plugin has no profile tags.
	checkMap(t, "グラドル", "jav:idol-celebrity", Content)
}

func TestReleaseWordingAndPraiseAreExcludedNotRegistered(t *testing.T) {
	checkNotContent(t, "個人撮影", "個撮", "オリジナル", "未公開", "限定", "長編", "VIP",
		"セックス", "SEX", "エッチ", "セクシー", "極上", "イキまくり",
		"Wピース", "ゴム", "着衣", "しょうなちゃん", "ＦＧ○")
	checkMapAll(t, []string{"個人撮影", "オリジナル", "お掃除フェラ"}, []string{"jav:cleanup-blowjob"}, nil)
}

func TestWordsTheCatalogHasNoSlotForStayOnTheReviewPage(t *testing.T) {
	checkUnknown(t, "神乳", "孕ませ", "排卵", "種付け", "Iカップ", "ハイレグ", "モザ")
}

// --- ResolveGenreTests ---

func TestTheThreeOutcomesAreToldApart(t *testing.T) {
	checkMap(t, "中出し", "jav:creampie", Content)
	checkMap(t, "単体作品", "", NotContent)
	checkMap(t, "まだ知らない分類", "", Unknown)
	checkMap(t, "", "", NotContent)
}

func TestADecisionOutranksBothStaticTables(t *testing.T) {
	t.Skip("user decisions are the server's review queue, not the plugin's")
}

// --- UserDecisionTests ---

func TestARecordedGenreStopsComingBackAsUnmapped(t *testing.T) {
	t.Skip("user decisions are the server's review queue, not the plugin's")
}

func TestAGenreJudgedNonContentIsExcludedNotAskedAgain(t *testing.T) {
	t.Skip("user decisions are the server's review queue, not the plugin's")
}

func TestTheWrittenFormDoesNotSplitOneDecisionIntoSeveral(t *testing.T) {
	t.Skip("user decisions are the server's review queue, not the plugin's")
}

func TestUserDecisionADecisionOutranksBothStaticTables(t *testing.T) {
	t.Skip("user decisions are the server's review queue, not the plugin's")
}

func TestTheWarningLineCanBeReadBackIntoTheWords(t *testing.T) {
	t.Skip("Peach's candidate-file warning line has no counterpart: unknown words are returned as candidates")
}

// --- LooksTests ---

func TestBeautyWordsThatMeanTheSameShareOneTag(t *testing.T) {
	checkKeys(t, spellings("jav:beautiful-girl", "美人", "美少女", "美女", "美顔", "Beautiful Girl", "Pretty Face"))
}

func TestSeisoAndCuteAreTheirOwnTags(t *testing.T) {
	checkKeys(t, slices.Concat(
		spellings("jav:neat-and-clean", "清楚", "清楚系", "清純", "Neat and Clean"),
		spellings("jav:cute", "可愛い", "かわいい", "Cute"),
	))
}

// --- ProfileTagTests ---

const noProfile = "Peach's profile table (PROFILE_GENRES) is not ported: the plugin has no profile tags"

func TestEachTradeKeepsItsOwnName(t *testing.T) { t.Skip(noProfile) }

func TestAStyleChangeKeepsBothEndsOfTheArrow(t *testing.T) { t.Skip(noProfile) }

func TestACellHoldingSeveralTagsIsSplit(t *testing.T) { t.Skip(noProfile) }

func TestLabelsAndCareerNotesAreNotTags(t *testing.T) { t.Skip(noProfile) }

func TestEverythingElseFallsBackToTheWorkTable(t *testing.T) {
	// The work table is the one table here.
	checkMap(t, "巨尻", "jav:big-ass", Content)
	checkMap(t, "単体作品", "", NotContent)
	checkMap(t, "まだ知らない分類", "", Unknown)
}

func TestADecisionOutranksTheProfileTable(t *testing.T) { t.Skip(noProfile) }

func TestTheProfileTableNeverOverlapsTheExclusions(t *testing.T) { t.Skip(noProfile) }

func TestAnR18devNameGoesWhereItsDmmCategoryGoes(t *testing.T) {
	for english, japanese := range map[string]string{
		"Asian Actress": "アジア女優", "Big Asses": "巨尻", "Breast Milk": "母乳",
		"Business Suit": "ビジネススーツ", "Caucasian Actress": "白人女優", "Cherry Boy": "童貞",
		"Club Hostess & Sex Worker": "キャバ嬢・風俗嬢", "Club Manager": "部活・マネージャー",
		"Confessional": "体験告白", "Confinement": "監禁", "Cross Dresser": "女装・男の娘",
		"Daydreamers": "妄想族", "Drinking Party/Mixer": "飲み会・合コン", "Embarrassment": "辱め",
		"Employee/Coworker": "部下・同僚", "Enema": "浣腸", "Female Boss": "女上司",
		"Female Detective": "女捜査官", "Flexible body": "軟体", "Foot Fetish": "脚フェチ",
		"G-Spot": "ポルチオ", "Genital Close-Up": "局部アップ", "Hard Sex": "鬼畜",
		"Hospital/Clinic": "病院・クリニック", "Hostess": "コンパニオン",
		"Huge Dick - Large Dick": "デカチン・巨根", "Kiss Kiss": "キス・接吻", "Light Skin": "色白",
		"Lookalike": "そっくりさん", "Love": "恋愛", "M-jo": "M女", "Masochist Man": "M男",
		"Masturbation Support": "オナサポ", "Miniskirt": "ミニスカ", "Muscular": "筋肉",
		"Non-nude Erotica": "着エロ", "Object Insertion": "異物挿入", "Old Playmates": "幼なじみ",
		"Pranks": "イタズラ", "Premature Ejaculation": "早漏", "Queen": "女王様", "Quickie": "即ハメ",
		"Race Queen": "レースクィーン", "S******n": "ショタ", "Shame": "羞恥",
		"Shemale": "ニューハーフ", "Sister": "姉・妹", "Soapland Girl": "ヘルス・ソープ",
		"Stepfamily": "近親相姦", "Stepmom": "義母", "Substance Use": "ドラッグ", "Sweating": "汗だく",
		"Tight Dress": "ボディコン", "Urination": "放尿・お漏らし", "Various Worker": "職業色々",
		"Youthful": "ミニ系",
	} {
		enKey, enKind := Map(english)
		jaKey, jaKind := Map(japanese)
		if enKey != jaKey || enKind != jaKind {
			t.Errorf("Map(%q): got = %q, %v, want = %q, %v as Map(%q)", english, enKey, enKind, jaKey, jaKind, japanese)
		}
		if enKind == Unknown {
			t.Errorf("Map(%q) kind: got = %v, want = content or not content", english, enKind)
		}
	}
}

func TestARaceQueenIsOneTagInEitherKanaSpelling(t *testing.T) {
	checkKeys(t, spellings("jav:race-queen", "レースクィーン", "レースクイーン"))
}

func TestDressingAsAGirlIsToldApartFromBeingTransgender(t *testing.T) {
	checkKeys(t, []keyCase{{"女装・男の娘", "jav:cross-dresser"}, {"ニューハーフ", "jav:transgender"}})
}
