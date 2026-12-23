package subtitle

import (
	"path"
	"regexp"
	"strings"
	"time"
)

// bilingualTerms are the Chinese words release groups name a subtitle
// holding Chinese and another language by, with that language.
var bilingualTerms = []struct {
	terms []string
	other string
}{
	{[]string{"中英", "简英", "簡英", "繁英"}, "eng"},
	{[]string{"中日", "简日", "簡日", "繁日"}, "jpn"},
	{[]string{"中韩", "中韓", "简韩", "簡韓", "繁韩", "繁韓"}, "kor"},
}

// bilingualPair matches two language codes or names joined by &, +, _ or
// ., or by a slash between words: a Chinese one and English, Japanese or
// Korean, in either order.
var bilingualPair = func() *regexp.Regexp {
	chinese := `chs|cht|sc|tc|chi|zho|zh|gb|big5|chinese|简体|繁体|繁體|简中|繁中|中文|简|繁`
	other := `eng|en|english|英文|英语|英語|jpn|ja|jp|japanese|日文|日语|日語|kor|ko|kr|korean|韩文|韓文|韩语|韓語`
	sep := `\s*[&+_./／]\s*`
	edge := `(?:^|[^a-z0-9])`
	end := `(?:[^a-z0-9]|$)`
	return regexp.MustCompile(edge + `(?:(` + chinese + `)` + sep + `(` + other + `)|(` + other + `)` + sep + `(` + chinese + `))` + end)
}()

// otherLanguages maps the other language's codes and names in a bilingual
// pair to ISO 639-2/B.
var otherLanguages = map[string]string{
	"eng": "eng", "en": "eng", "english": "eng", "英文": "eng", "英语": "eng", "英語": "eng",
	"jpn": "jpn", "ja": "jpn", "jp": "jpn", "japanese": "jpn", "日文": "jpn", "日语": "jpn", "日語": "jpn",
	"kor": "kor", "ko": "kor", "kr": "kor", "korean": "kor", "韩文": "kor", "韓文": "kor", "韩语": "kor", "韓語": "kor",
}

// Bilingual returns the two languages, as ISO 639-2/B codes with Chinese
// first, of a subtitle that holds both, as release groups' bilingual
// subtitles do, known by its title or the base name of its file: the
// words 中英, 简英, 中日, 中韩 and their kin, two languages joined as in
// "chs&eng", "sc.en" or "简体&英文", or 双语 alone, taken as Chinese and
// English. It returns nil for any other subtitle.
func Bilingual(title, file string) []string {
	if file != "" {
		file = path.Base(strings.ReplaceAll(file, `\`, "/"))
		file = strings.TrimSuffix(file, path.Ext(file))
	}
	for _, s := range []string{title, file} {
		s = strings.ToLower(s)
		if s == "" {
			continue
		}
		for _, t := range bilingualTerms {
			for _, term := range t.terms {
				if strings.Contains(s, term) {
					return []string{"chi", t.other}
				}
			}
		}
		if m := bilingualPair.FindStringSubmatch(s); m != nil {
			return []string{"chi", otherLanguages[m[2]+m[3]]}
		}
		if strings.Contains(s, "双语") || strings.Contains(s, "雙語") {
			return []string{"chi", "eng"}
		}
	}
	return nil
}

// SplitTrack is one single-language track extracted from a bilingual subtitle.
type SplitTrack struct {
	Subtitle *Subtitle
	// Language is the detected BCP 47 tag of the track (e.g. "en", "ko", "zh-Hans").
	Language string
}

const (
	minBilingualTrackCues = 10
	minTimeResetGap       = 30 * time.Second
)

var markupStripRe = regexp.MustCompile(`<[^>]+>|\{[^}]*\}`)

// SplitBilingual detects whether sub contains two distinct languages — either
// concatenated end-to-end with overlapping timestamps (e.g. full English track
// followed by full Korean track) or stacked two lines per cue — and splits it
// into two separate single-language tracks. Returns nil, false for normal
// single-language subtitles.
func SplitBilingual(sub *Subtitle) ([]SplitTrack, bool) {
	if sub == nil || len(sub.Cues) < minBilingualTrackCues {
		return nil, false
	}
	if tracks, ok := splitConcatenatedTracks(sub); ok {
		return tracks, true
	}
	if tracks, ok := splitStackedLines(sub); ok {
		return tracks, true
	}
	return nil, false
}

// splitConcatenatedTracks splits a subtitle whose cues reset back in time to
// start a second full track in another language over the same time range.
func splitConcatenatedTracks(sub *Subtitle) ([]SplitTrack, bool) {
	splitIdx := -1
	var maxDrop time.Duration
	for i := minBilingualTrackCues; i <= len(sub.Cues)-minBilingualTrackCues; i++ {
		drop := sub.Cues[i-1].Start - sub.Cues[i].Start
		if drop >= minTimeResetGap && drop > maxDrop {
			maxDrop = drop
			splitIdx = i
		}
	}
	if splitIdx < 0 {
		return nil, false
	}
	first := sub.Cues[:splitIdx]
	second := sub.Cues[splitIdx:]
	if !tracksOverlap(first, second) {
		return nil, false
	}
	langA := DetectLanguage(sampleCueText(first))
	langB := DetectLanguage(sampleCueText(second))
	if langA == "" || langB == "" || baseLangTag(langA) == baseLangTag(langB) {
		return nil, false
	}
	return []SplitTrack{
		{Subtitle: subWithCues(sub, first), Language: langA},
		{Subtitle: subWithCues(sub, second), Language: langB},
	}, true
}

// tracksOverlap reports whether at least half of the shorter track's cues
// overlap in time with cues in the other track.
func tracksOverlap(a, b []Cue) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	matched := 0
	j := 0
	for _, ca := range a {
		for j < len(b) && b[j].End <= ca.Start {
			j++
		}
		if j < len(b) && b[j].Start < ca.End && ca.Start < b[j].End {
			matched++
		}
	}
	return matched*2 >= len(a)
}

// splitStackedLines splits a subtitle where most cues have two non-empty lines
// in two different languages (e.g. Chinese on top, English on bottom).
func splitStackedLines(sub *Subtitle) ([]SplitTrack, bool) {
	var topSamples, botSamples []string
	twoLineCount := 0
	for _, c := range sub.Cues {
		lines := nonEmptyLines(c.Text)
		if len(lines) == 2 {
			twoLineCount++
			topSamples = append(topSamples, stripMarkup(lines[0]))
			botSamples = append(botSamples, stripMarkup(lines[1]))
		}
	}
	if twoLineCount < minBilingualTrackCues || twoLineCount*10 < len(sub.Cues)*6 {
		return nil, false
	}
	langTop := DetectLanguage(strings.Join(topSamples, "\n"))
	langBot := DetectLanguage(strings.Join(botSamples, "\n"))
	if langTop == "" || langBot == "" || baseLangTag(langTop) == baseLangTag(langBot) {
		return nil, false
	}
	topCues := make([]Cue, 0, len(sub.Cues))
	botCues := make([]Cue, 0, len(sub.Cues))
	for _, c := range sub.Cues {
		lines := nonEmptyLines(c.Text)
		if len(lines) == 2 {
			ct, cb := c, c
			ct.Text, cb.Text = lines[0], lines[1]
			topCues = append(topCues, ct)
			botCues = append(botCues, cb)
		} else {
			topCues = append(topCues, c)
			botCues = append(botCues, c)
		}
	}
	return []SplitTrack{
		{Subtitle: subWithCues(sub, topCues), Language: langTop},
		{Subtitle: subWithCues(sub, botCues), Language: langBot},
	}, true
}

func subWithCues(base *Subtitle, cues []Cue) *Subtitle {
	out := make([]Cue, len(cues))
	copy(out, cues)
	for i := range out {
		out[i].Index = i + 1
	}
	return &Subtitle{Cues: out, script: base.script}
}

func sampleCueText(cues []Cue) string {
	var b strings.Builder
	// Sample evenly across the track so mixed-language intros do not skew detection.
	step := max(len(cues)/200, 1)
	for i := 0; i < len(cues); i += step {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(stripMarkup(cues[i].Text))
	}
	return b.String()
}

func stripMarkup(s string) string {
	return strings.TrimSpace(markupStripRe.ReplaceAllString(s, ""))
}

func nonEmptyLines(s string) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func baseLangTag(tag string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
	return base
}
