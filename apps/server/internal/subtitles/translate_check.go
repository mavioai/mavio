package subtitles

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The scripts languages are written in, by their base codes; others are
// written in the Latin script.
var languageScripts = map[string][]*unicode.RangeTable{
	"zh": {unicode.Han},
	"ja": {unicode.Han, unicode.Hiragana, unicode.Katakana},
	"ko": {unicode.Hangul, unicode.Han},
	"ru": {unicode.Cyrillic}, "uk": {unicode.Cyrillic}, "be": {unicode.Cyrillic}, "bg": {unicode.Cyrillic},
	"sr": {unicode.Cyrillic, unicode.Latin}, "mk": {unicode.Cyrillic}, "kk": {unicode.Cyrillic}, "mn": {unicode.Cyrillic},
	"el": {unicode.Greek},
	"ar": {unicode.Arabic}, "fa": {unicode.Arabic}, "ur": {unicode.Arabic},
	"he": {unicode.Hebrew}, "yi": {unicode.Hebrew},
	"th": {unicode.Thai}, "lo": {unicode.Lao}, "km": {unicode.Khmer}, "my": {unicode.Myanmar},
	"hi": {unicode.Devanagari}, "mr": {unicode.Devanagari}, "ne": {unicode.Devanagari},
	"bn": {unicode.Bengali}, "ta": {unicode.Tamil}, "te": {unicode.Telugu}, "kn": {unicode.Kannada},
	"ml": {unicode.Malayalam}, "gu": {unicode.Gujarati}, "pa": {unicode.Gurmukhi},
	"ka": {unicode.Georgian}, "hy": {unicode.Armenian}, "am": {unicode.Ethiopic},
}

// scriptsOf returns the scripts a language is written in.
func scriptsOf(language string) []*unicode.RangeTable {
	if s, ok := languageScripts[baseLanguage(language)]; ok {
		return s
	}
	return []*unicode.RangeTable{unicode.Latin}
}

// baseLanguage is a language code without its script and region.
func baseLanguage(language string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(language, "_", "-")), "-")
	return base
}

// foreignLetter reports whether text holds a letter of none of scripts,
// nor of the Latin script when latin is set: Latin letters, as names,
// brands and abbreviations, are at home in every language's subtitles.
func foreignLetter(text string, scripts []*unicode.RangeTable, latin bool) bool {
	for _, r := range text {
		if !unicode.IsLetter(r) || latin && unicode.Is(unicode.Latin, r) {
			continue
		}
		if !unicode.In(r, scripts...) {
			return true
		}
	}
	return false
}

// letters is text's letters and digits, lowercased.
func letters(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// textWeight is how much text says, for comparing the lengths of a line
// and its translation across scripts: a character of Chinese, Japanese
// or Korean says about as much as three letters of an alphabet.
func textWeight(text string) float64 {
	w := 0.0
	for _, r := range text {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul):
			w += 3
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			w++
		}
	}
	return w
}

// lengthRatio is the median of the ratios of the translations' weights
// to their lines', for telling a translation far longer than the others
// of its batch; 0 when there are none.
func lengthRatio(items []*cueItem, translations map[int]string) float64 {
	var ratios []float64
	for _, it := range items {
		if t, ok := translations[it.position]; ok {
			ratios = append(ratios, textWeight(t)/max(textWeight(it.text(false)), 1))
		}
	}
	if len(ratios) == 0 {
		return 0
	}
	slices.Sort(ratios)
	return ratios[len(ratios)/2]
}

// minCopied is how many letters a line in a language written in the same
// script as the target's holds before it is told left untranslated, when
// it is not of several words: shorter, it may be a name or an
// interjection that reads the same.
const minCopied = 8

// untranslated is why a line left as it is was translated wrongly.
const untranslated = "it was left untranslated"

// checkTranslation returns why a cue's translation by an AI model is
// wrong, as llm-subtrans validates its batches, or "" when it looks
// right: the line left as it is; letters of a script the target language
// is not written in, as when a model copies part of the line or of its
// instructions, or none of the scripts Japanese and Korean cannot do
// without; far longer than the line and than the batch's translations
// (ratio, their median length ratio), as a model's remarks ("Sure, here
// is the translation:") are; a refusal to translate it; or a name of the
// glossary the line does not say.
func (tr *translation) checkTranslation(it *cueItem, translated string, ratio float64) string {
	source := it.text(false)
	if tr.copied(source, translated) {
		return untranslated
	}
	if refusal(translated) && !refusal(source) {
		return "it is a refusal to translate, not a translation"
	}
	scripts := scriptsOf(tr.target)
	if foreignLetter(translated, scripts, true) {
		return "it holds text that is not " + tr.targetName()
	}
	if why := tr.missingScript(source, translated); why != "" {
		return why
	}
	ws, wt := textWeight(source), textWeight(translated)
	if wt > 2*ws+10 && (ratio == 0 || wt/max(ws, 1) > 3*ratio) {
		return "it is far longer than the line, as a comment would be"
	}
	for _, term := range tr.terms {
		if strings.Contains(translated, term.Target) && !glossaryTermMentioned(source, term.Source, term.Target) {
			return "it names " + term.Target + ", which the line does not say"
		}
	}
	return ""
}

// glossaryTermMentioned reports whether source can reasonably refer to a
// glossary term: directly, ignoring case/spaces/punctuation (e.g. "Park Tae-young"
// vs "Park Taeyoung"), or across writing systems where names are transliterated
// (e.g. Latin TMDB names against Korean or Japanese lines).
func glossaryTermMentioned(source, termSource, termTarget string) bool {
	if strings.Contains(source, termSource) || strings.Contains(source, termTarget) {
		return true
	}
	if ls, lt := letters(source), letters(termSource); lt != "" && strings.Contains(ls, lt) {
		return true
	}
	return !sharesScript(source, termSource)
}

// sharesScript reports whether a and b contain letters from at least one common
// writing system (Latin, Han, Kana, Hangul, Cyrillic, Greek, Arabic, Hebrew).
func sharesScript(a, b string) bool {
	return scriptMask(a)&scriptMask(b) != 0
}

func scriptMask(s string) uint16 {
	var m uint16
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Latin, r):
			m |= 1 << 0
		case unicode.Is(unicode.Han, r):
			m |= 1 << 1
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			m |= 1 << 2
		case unicode.Is(unicode.Hangul, r):
			m |= 1 << 3
		case unicode.Is(unicode.Cyrillic, r):
			m |= 1 << 4
		case unicode.Is(unicode.Greek, r):
			m |= 1 << 5
		case unicode.Is(unicode.Arabic, r):
			m |= 1 << 6
		case unicode.Is(unicode.Hebrew, r):
			m |= 1 << 7
		case unicode.IsLetter(r):
			m |= 1 << 8
		}
	}
	return m
}

// targetName is the name of the target language.
func (tr *translation) targetName() string {
	return languageName(tr.target, tr.s.LanguageCodes)
}

// copied reports whether a translation is its line as it is, the
// languages being different: always for a line of a script the target
// language is not written in (but for Latin letters, names and loans,
// in a language of another script), and for a line of several words or
// of at least minCopied letters otherwise, unless it is a name of the
// glossary.
func (tr *translation) copied(source, translated string) bool {
	if baseLanguage(tr.source) == baseLanguage(tr.target) {
		return false
	}
	l := letters(source)
	if l == "" || l != letters(translated) {
		return false
	}
	latin := !slices.Contains(scriptsOf(tr.source), unicode.Latin)
	if foreignLetter(source, scriptsOf(tr.target), latin) {
		return true
	}
	for _, term := range tr.terms {
		if letters(term.Source) == l || letters(term.Target) == l {
			return false
		}
	}
	return len(strings.Fields(source)) >= 2 || utf8.RuneCountInString(l) >= minCopied
}

// kanaOrHangul is how many letters a translation into Japanese or Korean
// holds before it must hold kana or Hangul: a longer one of Chinese
// characters alone is Chinese.
const kanaOrHangul = 6

// missingScript returns why a translation into Japanese or Korean of a
// line in another language is not in it: none of its kana or Hangul in a
// translation of kanaOrHangul letters or more.
func (tr *translation) missingScript(source, translated string) string {
	var need []*unicode.RangeTable
	switch baseLanguage(tr.target) {
	case "ja":
		need = []*unicode.RangeTable{unicode.Hiragana, unicode.Katakana}
	case "ko":
		need = []*unicode.RangeTable{unicode.Hangul}
	default:
		return ""
	}
	if baseLanguage(tr.source) == baseLanguage(tr.target) || utf8.RuneCountInString(letters(translated)) < kanaOrHangul {
		return ""
	}
	for _, r := range translated {
		if unicode.In(r, need...) {
			return ""
		}
	}
	return "it is not " + tr.targetName()
}
