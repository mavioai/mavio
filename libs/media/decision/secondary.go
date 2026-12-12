package decision

import (
	"cmp"
	"slices"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/subtitle"
)

// Bilingual returns the two languages of a subtitle stream holding both,
// as a release group's bilingual subtitle does, known by its title or
// file name; nil for other streams.
func Bilingual(st *core.MediaStream) []string {
	if st.Kind != core.StreamSubtitle {
		return nil
	}
	return subtitle.Bilingual(st.Title, st.ExternalPath)
}

// FallbackSubtitleIndex returns the subtitle stream to play when
// DefaultSubtitleIndex finds none in the preferred languages although
// mode shows subtitles — always, or smart with audio in no preferred
// language: the best scored full subtitle in any language. It returns nil
// in other modes and without full subtitles.
func FallbackSubtitleIndex(streams []core.MediaStream, languages []string, mode SubtitleMode, audioLanguage string) *int {
	switch {
	case mode == SubtitlesAlways:
	case mode == SubtitlesSmart && !containsFold(languages, audioLanguage):
	default:
		return nil
	}
	full := filter(sortedByScore(streams, core.StreamSubtitle, nil), func(s *core.MediaStream) bool { return !s.Forced })
	if len(full) == 0 {
		return nil
	}
	return ptr(full[0].Index)
}

// SecondarySubtitleIndex returns the secondary subtitle shown under
// primary: of the candidates, the best scored text subtitle in a
// secondary language and a language other than the primary's, neither
// forced nor bilingual. It returns nil without secondary languages,
// without a primary, or when the primary is bilingual.
func SecondarySubtitleIndex(candidates []*core.MediaStream, primary *core.MediaStream, languages []string) *int {
	if len(languages) == 0 || primary == nil || Bilingual(primary) != nil {
		return nil
	}
	var kept []*core.MediaStream
	for _, st := range candidates {
		if st.Kind == core.StreamSubtitle && st.Index != primary.Index && st.IsTextSubtitle() && !st.Forced &&
			Bilingual(st) == nil && matchesLanguage(st.Language, languages) && !SameLanguage(st.Language, primary.Language) {
			kept = append(kept, st)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return ptr(slices.MaxFunc(kept, func(x, y *core.MediaStream) int {
		// The first of equals wins.
		return cmp.Or(cmp.Compare(StreamScore(x, languages), StreamScore(y, languages)), cmp.Compare(y.Index, x.Index))
	}).Index)
}

// SameLanguage reports whether two subtitle languages are one, Chinese
// variants all Chinese; undefined languages are no language.
func SameLanguage(a, b string) bool {
	if undefinedLanguage(a) || undefinedLanguage(b) {
		return false
	}
	return containsFold([]string{a}, b) || subtitle.MatchesLanguage(a, b) || subtitle.MatchesLanguage(b, a) ||
		(subtitle.IsChinese(a) && subtitle.IsChinese(b))
}
