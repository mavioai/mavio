package release

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chinese release names (docs/chinese.md §3): the numbering written in
// Chinese is rewritten into the forms Sonarr's and Radarr's expressions read,
// and a Chinese title beside a Latin one is split off as an alternative title,
// as MoviePilot's MetaVideo reads such names.

// hanNumeral is the pattern of a number written in Arabic or Chinese numerals.
const hanNumeral = `[0-9０-９零〇一二两三四五六七八九十百千]+`

var (
	// hanSeasonRangeRegex matches 第一季至第三季, 第1-3季.
	hanSeasonRangeRegex = re(`第\s*(?<a>` + hanNumeral + `)\s*季?\s*[-~～至到]\s*第?\s*(?<b>` + hanNumeral + `)\s*季`)
	// hanSeasonRegex matches 第二季, 第2季.
	hanSeasonRegex = re(`第\s*(?<a>` + hanNumeral + `)\s*季`)
	// hanAllSeasonsRegex matches 全三季, 三季全.
	hanAllSeasonsRegex = re(`[全共]\s*(?<b>` + hanNumeral + `)\s*季|(?<b>` + hanNumeral + `)\s*季\s*全`)
	// hanEpisodeRangeRegex matches 第05-08集, 第5至8集, 第5集-第8集.
	hanEpisodeRangeRegex = re(`第\s*(?<a>` + hanNumeral + `)\s*[集话話期]?\s*[-~～至到]\s*第?\s*(?<b>` + hanNumeral + `)\s*[集话話期]`)
	// hanEpisodeRegex matches 第05集, 第5话, 第十二話.
	hanEpisodeRegex = re(`第\s*(?<a>` + hanNumeral + `)\s*[集话話期]`)
	// hanCompleteRegex matches the marks of a whole season: 全36集, 36集全,
	// 全集, 完结, 完結, 全季.
	hanCompleteRegex = re(`[全共]\s*` + hanNumeral + `\s*[集话話期]|` + hanNumeral + `\s*[集话話]\s*全|全集|完结|完結|全季`)
)

// hasHan reports whether s holds Chinese characters.
func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// hanDigits are the values of Chinese digits.
var hanDigits = map[rune]int{
	'零': 0, '〇': 0, '一': 1, '二': 2, '两': 2, '三': 3, '四': 4,
	'五': 5, '六': 6, '七': 7, '八': 8, '九': 9,
}

// hanUnits are the values of Chinese units below ten thousand.
var hanUnits = map[rune]int{'十': 10, '百': 100, '千': 1000}

// ParseHanNumber returns the value of a number written in Arabic numerals,
// full-width or not, or in Chinese numerals: "12", "１２", "十二",
// "二十三", "一百零五", "两". It reports false for anything else.
func ParseHanNumber(s string) (int, bool) {
	s = strings.TrimSpace(foldWidth(s))
	if s == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n, n >= 0
	}
	total, digit, seen := 0, -1, false
	for _, r := range s {
		if d, ok := hanDigits[r]; ok {
			digit, seen = d, true
			continue
		}
		u, ok := hanUnits[r]
		if !ok {
			return 0, false
		}
		if digit < 0 {
			digit = 1 // 十二 is 12
		}
		total += digit * u
		digit, seen = -1, true
	}
	if digit > 0 {
		total += digit
	}
	return total, seen
}

// foldWidth turns full-width ASCII forms (digits, letters, brackets,
// punctuation) and the ideographic space into ASCII.
func foldWidth(s string) string {
	if isASCII(s) {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '！' && r <= '～':
			return r - '！' + '!'
		case r == '　':
			return ' '
		case r == '【' || r == '〖':
			return '['
		case r == '】' || r == '〗':
			return ']'
		}
		return r
	}, s)
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// chineseNumbering is the numbering of a Chinese release name.
type chineseNumbering struct {
	seasonStart, seasonEnd   int
	episodeStart, episodeEnd int
	complete                 bool
}

// rewriteChineseNumbering replaces the Chinese numbering of s by spaces and
// returns it.
func rewriteChineseNumbering(s string) (string, chineseNumbering) {
	var n chineseNumbering
	number := func(m *match, name string) int {
		v, _ := ParseHanNumber(m.value(name))
		return v
	}
	s = hanSeasonRangeRegex.replaceFunc(s, func(m *match) string {
		if n.seasonStart == 0 {
			n.seasonStart, n.seasonEnd = number(m, "a"), number(m, "b")
		}
		return " "
	})
	s = hanAllSeasonsRegex.replaceFunc(s, func(m *match) string {
		if n.seasonStart == 0 {
			n.seasonStart, n.seasonEnd = 1, number(m, "b")
		}
		return " "
	})
	s = hanSeasonRegex.replaceFunc(s, func(m *match) string {
		if n.seasonStart == 0 {
			n.seasonStart = number(m, "a")
		}
		return " "
	})
	s = hanEpisodeRangeRegex.replaceFunc(s, func(m *match) string {
		if n.episodeStart == 0 {
			n.episodeStart, n.episodeEnd = number(m, "a"), number(m, "b")
		}
		return " "
	})
	s = hanEpisodeRegex.replaceFunc(s, func(m *match) string {
		if n.episodeStart == 0 {
			n.episodeStart = number(m, "a")
		}
		return " "
	})
	s = hanCompleteRegex.replaceFunc(s, func(*match) string {
		n.complete = true
		return " "
	})
	if n.seasonEnd == n.seasonStart {
		n.seasonEnd = 0
	}
	if n.episodeEnd == n.episodeStart {
		n.episodeEnd = 0
	}
	return s, n
}

// present reports whether a numbering was found.
func (n chineseNumbering) present() bool {
	return n.seasonStart > 0 || n.episodeStart > 0 || n.complete
}

// latin returns the numbering in Sonarr's forms: S02E05, S02E05-E08, S02,
// S01-S03, or " - 128" for an episode without a season.
func (n chineseNumbering) latin(latinSeason int) string {
	season := n.seasonStart
	if season == 0 {
		season = latinSeason
	}
	switch {
	case n.episodeStart > 0 && season > 0:
		s := fmt.Sprintf("S%02dE%02d", season, n.episodeStart)
		if n.episodeEnd > 0 {
			s += fmt.Sprintf("-E%02d", n.episodeEnd)
		}
		return s
	case n.episodeStart > 0:
		s := fmt.Sprintf("- %02d", n.episodeStart)
		if n.episodeEnd > 0 {
			s += fmt.Sprintf("-%02d", n.episodeEnd)
		}
		return s
	case n.seasonStart > 0 && n.seasonEnd > 0:
		return fmt.Sprintf("S%02d-S%02d", n.seasonStart, n.seasonEnd)
	case n.seasonStart > 0:
		return fmt.Sprintf("S%02d", n.seasonStart)
	case n.complete:
		return "S01"
	}
	return ""
}

var (
	// latinSeasonRegex finds a Latin season or episode marker after the
	// title.
	latinMarkerRegex = re(`(?<![a-z0-9])(?:S(?<season>\d{1,2})(?:E\d{1,4})?|E\d{1,4}|EP?\d{1,4})(?![0-9])`, ignoreCase)
	// titleEndRegex finds where the title of a release name ends: a year, a
	// Latin season or episode, a resolution or a source.
	titleEndRegex = re(`(?<![a-z0-9])(?:(?:19|20)\d{2}(?![0-9p])|S\d{1,2}(?:E\d{1,4})?(?![0-9])|E\d{1,4}(?![0-9])|\d{3,4}[pi](?![a-z0-9])|4K|UHD|WEB-?DL|WEB-?Rip|Blu-?Ray|BDRip|HDTV|REMUX|HDR|- \d{2,4}(?![0-9])|(?<![a-z])(?:GB|BIG5|CHS|CHT)(?![a-z]))`, ignoreCase)
	// titleSeparatorRegex splits Chinese and Latin titles.
	titleSeparatorRegex = re(`\s*[/|｜·_]\s*`)
)

// chineseRelease is a Chinese release name rewritten for Sonarr's and
// Radarr's expressions.
type chineseRelease struct {
	// name is the rewritten name.
	name string
	// titles are the Chinese titles split off the name.
	titles []string
	// numbering is the Chinese numbering found.
	numbering chineseNumbering
	// fansub reports a name starting with a fansub group's bracket, which
	// Sonarr's own expressions read.
	fansub bool
}

// rewriteChinese rewrites a release name holding Chinese characters: the
// numbering of §3.1 into Sonarr's forms, a bracketed name
// ([片名][2023][4K], [字幕组][片名 第二季][01][1080p]) into a plain one, and a
// Chinese title beside a Latin one split off. It reports false when the name
// holds no Chinese title or numbering to rewrite.
func rewriteChinese(title string) (chineseRelease, bool) {
	if !hasHan(title) {
		return chineseRelease{}, false
	}
	s := strings.TrimSpace(foldWidth(title))
	if strings.HasPrefix(s, "[") {
		return rewriteBracketed(s)
	}
	return rewritePlain(s, "", "")
}

// rewritePlain rewrites a name whose title comes first. group, when not "",
// is put before it as a fansub group; extra is appended after it.
func rewritePlain(s, group, extra string) (chineseRelease, bool) {
	s, numbering := rewriteChineseNumbering(s)
	head, tail := splitTitle(s)
	var hanTitles, latinTitles []string
	for _, part := range splitScripts(head) {
		part = stripTitleNoise(part)
		if hasHan(part) {
			hanTitles = append(hanTitles, part)
		} else if strings.ContainsFunc(part, unicode.IsLetter) {
			latinTitles = append(latinTitles, part)
		}
	}
	if len(hanTitles) == 0 && !numbering.present() {
		return chineseRelease{}, false
	}
	if len(hanTitles)+len(latinTitles) == 0 {
		return chineseRelease{}, false
	}
	latinSeason := 0
	if m := latinMarkerRegex.match(tail); m != nil {
		latinSeason, _ = strconv.Atoi(m.value("season"))
	}
	main := strings.Join(latinTitles, " ")
	if main == "" {
		main = hanTitles[0]
	}
	// A year after the numbering ("庆余年 第47集 2024") goes with the title,
	// or Sonarr reads it as a season and an episode.
	if m := leadingYearRegex.match(strings.TrimSpace(tail)); m != nil && numbering.present() {
		main += " (" + m.String() + ")"
		tail = string([]rune(strings.TrimSpace(tail))[m.m.Length:])
	}
	var parts []string
	if group != "" {
		parts = append(parts, "["+group+"]")
	}
	parts = append(parts, main)
	if numbering.present() && !hasLatinNumbering(tail, numbering) {
		parts = append(parts, numbering.latin(latinSeason))
	}
	parts = append(parts, strings.TrimSpace(tail), extra)
	name := strings.Join(strings.Fields(strings.Join(slicesNonEmpty(parts), " ")), " ")
	return chineseRelease{name: name, titles: hanTitles, numbering: numbering}, true
}

var (
	// fansubGroupRegex marks a bracket holding a fansub or release group.
	fansubGroupRegex = re(`字幕|动漫|動漫|[组組社]$|发布|發佈|搬运|压制|Raws?\b|Sub(?:s|bers)?\b|Team|Studio|Fansub|&|^ANi$|^NC-Raws$|^xyx98$|^Hall_of_C$|^VCB`, ignoreCase)
	// bracketEpisodeRegex matches a bracket holding episodes: [01], [第01话],
	// [01v2], [01 END], [TV 22], [01-26 Fin], [TV 01-26 Fin].
	bracketEpisodeRegex = re(`^(?:TV\s*)?(?:第\s*)?(?<a>\d{1,4})(?:\s*[话話集])?(?:v\d)?(?:\s*-\s*(?<b>\d{1,4})(?:\s*[话話集])?)?(?:\s*(?:END|完|Fin|完结|完結))?$`, ignoreCase)
	// bracketJunkRegex marks a bracket to drop: seasons of release, genres,
	// languages of subtitles, recruitment notes.
	bracketJunkRegex = re(`新番|月番|年番|日剧|日劇|国漫|國漫|美剧|韩剧|动画|動畫|类型|類型|招募|内详|內詳|字幕|中字|中文|简|繁|双语|雙語|中日|国语|國語|粤语|^TV Series$|^Animations?\b|原盘|DIY|转载|轉載`, ignoreCase)
	// bracketQualityRegex marks a bracket of technical tokens.
	bracketQualityRegex = re(`^(?:[\d.]+\s*[GMT]i?B|GB|BIG5|CHS|CHT|JPN?|ENG|MP4|MKV|AVC|HEVC|AAC|FLAC|x26[45]|H\.?26[45]|\d{3,4}[pPiI]?|4K|UHD|WEB-?DL|WebRip|BDRip|BD|Baha|B-Global|CR|Ma10p.*|.*(?:1080|720|2160)[pP].*|.*(?:x26[45]|HEVC|AVC|10bit|FLAC|AAC).*)$`, ignoreCase)
	// seasonWordRegex matches "Season 1" in a Latin title.
	seasonWordRegex = re(`\s*\bSeason\s*(?<s>\d{1,2})\b\s*`, ignoreCase)
	// releaseNameRegex marks a bracket holding a whole release name.
	releaseNameRegex = re(`[._ ](?:19|20)\d{2}[._ ].*(?:\d{3,4}p|BluRay|Blu-ray|WEB-?DL|HDTV|UHD)`, ignoreCase)
)

// looksLikeFansubGroup reports whether a bracket's text names a fansub or
// release group rather than a title.
func looksLikeFansubGroup(s string) bool { return fansubGroupRegex.isMatch(s) }

// segment is a part of a name: a bracket's text or the text between brackets.
type segment struct {
	text    string
	bracket bool
}

// segments splits a name at its top-level brackets.
func segments(s string) []segment {
	var out []segment
	depth, start := 0, 0
	push := func(text string, bracket bool) {
		t := strings.TrimSpace(text)
		switch {
		case t == "":
		case bracket && strings.HasPrefix(t, "["):
			// [[片名][Title]...]: brackets in a bracket.
			out = append(out, segments(t)...)
		default:
			out = append(out, segment{t, bracket})
		}
	}
	for i, r := range s {
		switch r {
		case '[':
			if depth == 0 {
				push(s[start:i], false)
				start = i + 1
			}
			depth++
		case ']':
			if depth > 0 {
				depth--
				if depth == 0 {
					push(s[start:i], true)
					start = i + 1
				}
			}
		}
	}
	if depth == 0 {
		push(s[start:], false)
	} else {
		push(s[start:], true)
	}
	return out
}

// rewriteBracketed rewrites a name starting with a bracket.
func rewriteBracketed(s string) (chineseRelease, bool) {
	segs := segments(s)
	if len(segs) == 0 {
		return chineseRelease{}, false
	}
	// [The.Title.2023.1080p.BluRay-GRP][中文字幕][片名]: the first bracket is
	// the release name, the others its Chinese titles.
	if releaseNameRegex.isMatch(segs[0].text) && !hasHan(segs[0].text) {
		var titles []string
		for _, seg := range segs[1:] {
			if hasHan(seg.text) && !bracketJunkRegex.isMatch(seg.text) {
				titles = append(titles, stripTitleNoise(seg.text))
			}
		}
		return chineseRelease{name: segs[0].text, titles: slicesNonEmpty(titles)}, true
	}
	// A category first: [Animations(动画片)].
	for len(segs) > 1 && segs[0].bracket && bracketJunkRegex.isMatch(segs[0].text) && !looksLikeFansubGroup(segs[0].text) {
		segs = segs[1:]
	}
	group := ""
	rest := segs
	if segs[0].bracket && (looksLikeFansubGroup(segs[0].text) || (len(segs) > 1 && !segs[1].bracket && !hasHanNumbering(segs[0].text))) {
		group, rest = segs[0].text, segs[1:]
	}
	// Notes between brackets: ★7月新番.
	for len(rest) > 1 && !rest[0].bracket && bracketJunkRegex.isMatch(rest[0].text) && utf8.RuneCountInString(rest[0].text) <= 12 {
		rest = rest[1:]
	}
	// [组] 片名 第四季 - 17 (Baha 1920x1080 AVC AAC MP4): the title is plain text.
	if len(rest) > 0 && !rest[0].bracket {
		var extra []string
		for _, seg := range rest[1:] {
			if seg.bracket {
				extra = append(extra, "["+seg.text+"]")
			} else {
				extra = append(extra, seg.text)
			}
		}
		text := strings.TrimLeft(rest[0].text, "★☆ ")
		// A note in stars before the title: ★1月新番 Title.
		if i := strings.IndexAny(text, " "); i > 0 && bracketJunkRegex.isMatch(text[:i]) {
			text = text[i+1:]
		}
		cr, ok := rewritePlainFansub(text, group, strings.Join(extra, ""))
		cr.fansub = group != ""
		return cr, ok
	}
	var hanTitles, latinTitles, tail []string
	var numbering chineseNumbering
	year := ""
	for i, seg := range rest {
		text := seg.text
		last := i == len(rest)-1
		switch {
		case !seg.bracket:
			// Text after the brackets: a site's description, which may carry
			// the numbering.
			if _, n := rewriteChineseNumbering(text); n.present() && !numbering.present() {
				numbering = n
			}
		case len(text) == 4 && isInt(text) && year == "":
			year = text
		case bracketQualityRegex.isMatch(text) && (len(text) > 3 || !isInt(text)):
			tail = append(tail, "["+text+"]")
		case bracketJunkRegex.isMatch(text) && !hasHanNumbering(text) && len(hanTitles)+len(latinTitles) > 0:
		case bracketEpisodeRegex.isMatch(text) && numbering.episodeStart == 0 && (len(hanTitles)+len(latinTitles) > 0):
			m := bracketEpisodeRegex.match(text)
			numbering.episodeStart, _ = strconv.Atoi(m.value("a"))
			numbering.episodeEnd, _ = strconv.Atoi(m.value("b"))
		case bracketQualityRegex.isMatch(text):
			tail = append(tail, "["+text+"]")
		case hasHan(text):
			rewritten, n := rewriteChineseNumbering(text)
			if n.present() {
				if n.seasonStart > 0 && numbering.seasonStart == 0 {
					numbering.seasonStart, numbering.seasonEnd = n.seasonStart, n.seasonEnd
				}
				if n.episodeStart > 0 && numbering.episodeStart == 0 {
					numbering.episodeStart, numbering.episodeEnd = n.episodeStart, n.episodeEnd
				}
				numbering.complete = numbering.complete || n.complete
			}
			if bracketJunkRegex.isMatch(rewritten) && !n.present() {
				continue
			}
			for _, part := range splitScripts(rewritten) {
				part = stripTitleNoise(part)
				switch {
				case hasHan(part):
					if !bracketJunkRegex.isMatch(part) {
						hanTitles = append(hanTitles, part)
					}
				case strings.ContainsFunc(part, unicode.IsLetter):
					latinTitles = append(latinTitles, part)
				}
			}
		case group == "" && last && !strings.ContainsAny(text, " ") && strings.ContainsFunc(text, unicode.IsLetter):
			group = text
		case strings.ContainsFunc(text, unicode.IsLetter) && len(latinTitles) == 0 && !bracketJunkRegex.isMatch(text):
			if m := seasonWordRegex.match(text); m != nil {
				if numbering.seasonStart == 0 {
					numbering.seasonStart, _ = strconv.Atoi(m.value("s"))
				}
				text = seasonWordRegex.replace(text, " ")
			}
			latinTitles = append(latinTitles, strings.TrimSpace(text))
		default:
			tail = append(tail, "["+text+"]")
		}
	}
	hanTitles = slicesNonEmpty(hanTitles)
	if len(hanTitles)+len(latinTitles) == 0 {
		return chineseRelease{}, false
	}
	main := strings.Join(latinTitles, " ")
	if main == "" {
		main = hanTitles[0]
	}
	var parts []string
	if year != "" {
		year = "(" + year + ")"
	}
	if group != "" && numbering.episodeStart > 0 && numbering.seasonStart == 0 {
		// Anime form: [Group] Title (2022) - 01 [1080p].
		parts = append(parts, "["+group+"]", main, year, numbering.latin(0))
		parts = append(parts, tail...)
	} else {
		parts = append(parts, main, year, numbering.latin(0))
		parts = append(parts, tail...)
		if group != "" {
			parts = append(parts, "-"+group)
		}
	}
	name := strings.Join(strings.Fields(strings.Join(slicesNonEmpty(parts), " ")), " ")
	name = strings.Replace(name, " -"+group, "-"+group, 1)
	return chineseRelease{name: name, titles: hanTitles, numbering: numbering, fansub: group != "" && looksLikeFansubGroup(group)}, true
}

// rewritePlainFansub rewrites the plain text after a fansub group's bracket:
// [组] 片名 第四季 - 17 becomes [组] Title S04 - 17 or [组] 片名 - 17.
func rewritePlainFansub(text, group, extra string) (chineseRelease, bool) {
	text, numbering := rewriteChineseNumbering(text)
	// "Title - 17", "Title 17": the episode after the title.
	episode := ""
	if m := fansubEpisodeRegex.match(text); m != nil {
		episode = m.value("ep")
		runes := []rune(text)
		text = string(runes[:m.m.Index]) + " " + string(runes[m.m.Index+m.m.Length:])
	}
	head, tail := splitTitle(text)
	var hanTitles, latinTitles []string
	for _, part := range splitScripts(head) {
		part = stripTitleNoise(part)
		if hasHan(part) {
			if !bracketJunkRegex.isMatch(part) {
				hanTitles = append(hanTitles, part)
			}
		} else if strings.ContainsFunc(part, unicode.IsLetter) {
			latinTitles = append(latinTitles, part)
		}
	}
	// A Latin title is rewritten only for a single-digit episode, which
	// Sonarr's anime expressions do not read (title rules offset 30 to 2).
	if len(hanTitles) == 0 && !numbering.present() && !singleDigitEpisode(episode) {
		return chineseRelease{}, false
	}
	if len(hanTitles)+len(latinTitles) == 0 {
		return chineseRelease{}, false
	}
	main := strings.Join(latinTitles, " ")
	if main == "" {
		main = hanTitles[0]
	}
	parts := []string{"[" + group + "]", main}
	if numbering.seasonStart > 0 {
		parts = append(parts, fmt.Sprintf("S%02d", numbering.seasonStart))
	}
	switch {
	case numbering.episodeStart > 0 && numbering.seasonStart > 0:
		parts[len(parts)-1] += fmt.Sprintf("E%02d", numbering.episodeStart)
	case episode != "" && numbering.seasonStart > 0:
		parts[len(parts)-1] += "E" + strings.SplitN(strings.ToLower(episode), "v", 2)[0]
	case numbering.episodeStart > 0:
		parts = append(parts, fmt.Sprintf("- %02d", numbering.episodeStart))
	case episode != "":
		// Sonarr reads an anime episode of two digits at least.
		if len(episode) == 1 || (len(episode) > 1 && (episode[1] == 'v' || episode[1] == 'V')) {
			episode = "0" + episode
		}
		parts = append(parts, "- "+episode)
	}
	parts = append(parts, strings.TrimSpace(tail), extra)
	if group == "" {
		parts = parts[1:]
	}
	name := strings.Join(strings.Fields(strings.Join(slicesNonEmpty(parts), " ")), " ")
	return chineseRelease{name: name, titles: hanTitles, numbering: numbering}, true
}

var (
	// fansubEpisodeRegex matches the episode after a fansub title: " - 17",
	// " - 03v2", " 17 ", "- Episode 19".
	fansubEpisodeRegex = re(`(?:\s-\s*(?:Episode\s*)?|\s)(?<ep>\d{1,4}(?:v\d)?)(?=\s|$|\(|\[)`, ignoreCase)
	// titleNoiseRegex matches marks around a title: ★, brackets left over,
	// a trailing year in parentheses.
	titleNoiseRegex = re(`^[★☆\s\-:：]+|[★☆\s\-:：(（]+$`)
)

// stripTitleNoise trims the marks around a title.
func stripTitleNoise(s string) string {
	return strings.TrimSpace(titleNoiseRegex.replace(s, ""))
}

// hasHanNumbering reports whether s holds numbering written in Chinese.
func hasHanNumbering(s string) bool {
	_, n := rewriteChineseNumbering(s)
	return n.present()
}

// hasLatinNumbering reports whether the rest of a name already carries the
// numbering in Latin form, which then wins.
func hasLatinNumbering(tail string, n chineseNumbering) bool {
	m := latinMarkerRegex.match(tail)
	if m == nil {
		return false
	}
	// A Latin season alone does not hold the episodes written in Chinese.
	if n.episodeStart > 0 && !strings.ContainsAny(strings.ToUpper(m.String()), "E") {
		return false
	}
	return true
}

// splitTitle splits a name where its title ends.
func splitTitle(s string) (head, tail string) {
	s = strings.TrimSpace(s)
	m := titleEndRegex.match(s)
	if m == nil {
		return s, ""
	}
	i := m.m.Index
	// Index counts runes.
	runes := []rune(s)
	if i == 0 {
		return "", s
	}
	return string(runes[:i]), string(runes[i:])
}

// splitScripts splits the title part of a name into its Chinese and Latin
// titles: at "/", "|", "·" and "_", and where the script changes between
// words. Digits and Roman numerals stay with the title before them.
func splitScripts(head string) []string {
	var out []string
	for _, piece := range titleSeparatorRegex.split(head) {
		words := strings.FieldsFunc(piece, func(r rune) bool { return r == ' ' || r == '.' })
		var cur []string
		curHan := false
		flush := func() {
			if len(cur) > 0 {
				out = append(out, strings.Join(cur, " "))
			}
			cur = nil
		}
		for _, w := range words {
			han := hasHan(w)
			neutral := !han && !strings.ContainsFunc(w, unicode.IsLetter)
			if len(cur) > 0 && !neutral && han != curHan {
				flush()
			}
			if len(cur) == 0 || !neutral {
				curHan = han || (len(cur) > 0 && curHan)
				if len(cur) == 0 {
					curHan = han
				}
			}
			cur = append(cur, w)
		}
		flush()
	}
	for i, t := range out {
		out[i] = strings.Trim(t, " -_.:：")
	}
	return slicesNonEmpty(out)
}

func slicesNonEmpty(in []string) []string {
	out := in[:0:0]
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// appendTitles returns all with the series title, when all is empty, and the
// Chinese titles added.
func appendTitles(all []string, title string, han []string) []string {
	if len(all) == 0 && title != "" {
		all = append(all, title)
	}
	for _, t := range han {
		if !slices.Contains(all, t) {
			all = append(all, t)
		}
	}
	return all
}

var (
	// negatedNumberingRegex matches numbering a description excludes:
	// 不包含第二季, 不含第5集.
	negatedNumberingRegex = re(`(?:不包含|不包括|不含)\s*第?\s*` + hanNumeral + `\s*[季集话話期]`)
	// descriptionTitleEndRegex ends the title of a description.
	descriptionTitleEndRegex = re(`[/|｜\[\]【】(（]|第\s*` + hanNumeral + `\s*[季集话話期]|[全共]\s*` + hanNumeral + `\s*[集季]|` + hanNumeral + `\s*集\s*全`)
	// descriptionJunkRegex marks a description's first words that are not a
	// title.
	descriptionJunkRegex = re(`中字|字幕|国语|國語|粤语|粵語|内封|內封|内嵌|特效|杜比|官方|中英|双语|雙語|简繁|简体|繁体|无水印|高码|首发|原盘|原盤|合集|版本|更新`)
	// episodeRangeFinRegex matches 01-26Fin, [01-38 END], 01-12完.
	episodeRangeFinRegex = re(`(?<![0-9])(?<a>\d{1,4})\s*-\s*(?<b>\d{1,4})\s*(?:Fin|END|完)(?![a-z0-9])`, ignoreCase)
)

// Description is what a site's description (副标题) of a torrent says of
// its release: the Chinese titles and the numbering, read as MoviePilot's
// init_subtitle reads them (docs/chinese.md §3.3).
type Description struct {
	// Titles are the Chinese titles the description starts with.
	Titles []string
	// SeasonStart and SeasonEnd are the seasons, SeasonEnd 0 for one.
	SeasonStart, SeasonEnd int
	// EpisodeStart and EpisodeEnd are the episodes, EpisodeEnd 0 for one.
	EpisodeStart, EpisodeEnd int
	// Complete reports a whole season (全36集, 完结).
	Complete bool
}

// ParseDescription reads a torrent's description.
func ParseDescription(s string) Description {
	var d Description
	s = strings.TrimSpace(foldWidth(s))
	if s == "" {
		return d
	}
	s = negatedNumberingRegex.replace(s, " ")
	if m := descriptionTitleEndRegex.match(s); m != nil || s != "" {
		head := s
		if m != nil {
			head = string([]rune(s)[:m.m.Index])
		}
		head = strings.TrimSpace(head)
		if hasHan(head) && !descriptionJunkRegex.isMatch(head) && utf8.RuneCountInString(head) <= 40 {
			for _, part := range splitScripts(head) {
				if hasHan(part) {
					d.Titles = append(d.Titles, part)
				}
			}
		}
	}
	_, n := rewriteChineseNumbering(s)
	d.SeasonStart, d.SeasonEnd = n.seasonStart, n.seasonEnd
	d.EpisodeStart, d.EpisodeEnd = n.episodeStart, n.episodeEnd
	d.Complete = n.complete
	if d.EpisodeStart == 0 {
		if m := episodeRangeFinRegex.match(s); m != nil {
			d.EpisodeStart, _ = strconv.Atoi(m.value("a"))
			d.EpisodeEnd, _ = strconv.Atoi(m.value("b"))
		}
	}
	return d
}

// episodes returns the episodes of a description, or nil.
func (d Description) episodes() []int {
	if d.EpisodeStart <= 0 {
		return nil
	}
	end := max(d.EpisodeEnd, d.EpisodeStart)
	if end-d.EpisodeStart > 500 {
		return nil
	}
	out := make([]int, 0, end-d.EpisodeStart+1)
	for e := d.EpisodeStart; e <= end; e++ {
		out = append(out, e)
	}
	return out
}

func (d Description) numbering() chineseNumbering {
	return chineseNumbering{
		seasonStart: d.SeasonStart, seasonEnd: d.SeasonEnd,
		episodeStart: d.EpisodeStart, episodeEnd: d.EpisodeEnd,
		complete: d.Complete,
	}
}

// ParseSeriesRelease parses an episode release from its name and its
// description on the site, which may be "". The description fills only what
// the name lacks: a name's numbers win, a pack whose description names
// episodes is those episodes, and the description's titles are more
// alternative titles (docs/chinese.md §3.3).
func ParseSeriesRelease(title, description string) *ParsedEpisodeInfo {
	result := ParseSeriesTitle(title)
	if strings.TrimSpace(description) == "" {
		return result
	}
	d := ParseDescription(description)
	// Sonarr reads a year after the title as a season and an episode
	// (2022 as S20E22); a description with a season says otherwise.
	if result != nil && d.SeasonStart > 0 && yearAsEpisode(title, result) {
		result = nil
	}
	if result == nil {
		n := d.numbering()
		if !n.present() {
			return nil
		}
		head, tail := splitTitle(foldWidth(title))
		if strings.TrimSpace(head) == "" {
			return nil
		}
		if m := leadingYearRegex.match(tail); m != nil {
			head += " (" + m.String() + ")"
			tail = string([]rune(tail)[m.m.Length:])
		}
		result = ParseSeriesTitle(strings.TrimSpace(head) + " " + n.latin(0) + " " + tail)
		if result == nil {
			return nil
		}
		result.ReleaseTitle = RemoveFileExtension(title, Series)
	} else if result.FullSeason && !result.IsMultiSeason && len(result.EpisodeNumbers) == 0 {
		// The name's season wins over the description's, as MoviePilot's:
		// title rules rewrite the name's season and offset the description's
		// episodes to match.
		if eps := d.episodes(); eps != nil {
			result.EpisodeNumbers = eps
			result.FullSeason = false
		}
	}
	addChineseTitles(result, d.Titles)
	return result
}

// ParseMovieRelease parses a movie release from its name and its
// description on the site, which may be "": the description's titles are
// more alternative titles.
func ParseMovieRelease(title, description string) *ParsedMovieInfo {
	result := ParseMovieTitle(title, false)
	if result == nil || strings.TrimSpace(description) == "" {
		return result
	}
	for _, t := range ParseDescription(description).Titles {
		if !slices.Contains(result.MovieTitles, t) {
			result.MovieTitles = append(result.MovieTitles, t)
		}
	}
	return result
}

var leadingYearRegex = re(`^(?:19|20)\d{2}(?![0-9])`)

var seasonSuffixRegex = re(`\s+(?:S\d{1,2}|Season\s*\d{1,2}|第\s*`+hanNumeral+`\s*季)$`, ignoreCase)

// seasonless returns a title without a season at its end ("Made in Abyss
// S2", "Sword Quest Season 1"), or "" when it has none. Sonarr keeps the
// season in anime titles for its scene mappings; the title without it is one
// more alternative.
func seasonless(title string) string {
	t := seasonSuffixRegex.replace(title, "")
	if t == title || strings.TrimSpace(t) == "" {
		return ""
	}
	return strings.TrimSpace(t)
}

// yearAsEpisode reports whether a parse's single season and episode spell a
// year written in the name: 2022 read as season 20, episode 22.
func yearAsEpisode(title string, p *ParsedEpisodeInfo) bool {
	if len(p.EpisodeNumbers) != 1 {
		return false
	}
	year := p.SeasonNumber*100 + p.EpisodeNumbers[0]
	return year >= 1900 && year <= 2099 && strings.Contains(title, strconv.Itoa(year))
}

// singleDigitEpisode reports whether an episode is one digit, with or
// without a version: 5 or 5v2.
func singleDigitEpisode(ep string) bool {
	n, _, _ := strings.Cut(strings.ToLower(ep), "v")
	return len(n) == 1 && n[0] >= '0' && n[0] <= '9'
}
