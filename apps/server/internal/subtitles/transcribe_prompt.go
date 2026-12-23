package subtitles

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/libs/core"
)

const (
	// namesRunes bounds the names a segment is prompted with, well within
	// Whisper's prompt of at most 224 tokens, where a Chinese or Japanese
	// character may take two. Neither the title nor what was said before
	// is in it: distilled models such as kotoba-whisper, given either,
	// leave most of the speech out.
	namesRunes = 120
	// titleRunes bounds the title among the names a translation's
	// glossary asks about.
	titleRunes = 40
	// promptCast is how many of the cast are named in it.
	promptCast = 8
)

// promptNames returns the names the transcription of the target's audio
// in a language is prompted with, so that the transcriber writes them as
// they are written: the names of its cast and the characters they play,
// those written in a script the language uses. Adult/JAV titles omit
// Whisper initial prompts so actor names are not hallucinated over quiet
// or non-speech spans (cast names are still supplied to LLM proofreading).
func (r *Runtime) promptNames(ctx context.Context, t *target, language string) string {
	if t.item.Kind == core.KindJAV || t.item.Adult || t.lib.Kind.Adult() {
		return ""
	}
	var names []string
	for _, name := range r.castNames(ctx, t, promptCast, false) {
		if writtenFor(name, language) {
			names = append(names, name)
		}
	}
	sep := ", "
	if cjk(language) {
		sep = "、"
	}
	out := ""
	for _, n := range names {
		next := n
		if out != "" {
			next = out + sep + n
		}
		if len([]rune(next)) > namesRunes {
			break
		}
		out = next
	}
	return out
}

// castNames returns the names of at most n of the target's cast and of
// the characters they play, each once, after its title, truncated, when
// withTitle.
func (r *Runtime) castNames(ctx context.Context, t *target, n int, withTitle bool) []string {
	var names []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if withTitle {
		add(truncateRunes(cmp.Or(t.owner.OriginalTitle, t.owner.Name), titleRunes))
	}
	if r.Store == nil {
		return names
	}
	credits, err := r.Store.People().CreditsForItem(ctx, t.owner.ID)
	if err != nil {
		r.logger().WarnContext(ctx, "credits of the item", "item", t.owner.ID, "err", err)
	}
	slices.SortStableFunc(credits, func(a, b core.Credit) int { return cmp.Compare(a.Order, b.Order) })
	cast := 0
	for _, c := range credits {
		if (c.Kind != core.CreditActor && c.Kind != core.CreditGuestStar) || cast == n {
			continue
		}
		cast++
		if p, err := r.Store.People().Get(ctx, c.PersonID); err == nil {
			add(p.Name)
		}
		add(c.Role)
	}
	return names
}

// cjk reports whether a language is written in Chinese characters, kana
// or hangul.
func cjk(language string) bool {
	switch speech.Base(language) {
	case "ja", "zh", "ko", "yue":
		return true
	}
	return false
}

// writtenFor reports whether a name is written in a script a language
// uses: a name in Chinese characters, kana or hangul is only for those
// written in them.
func writtenFor(name, language string) bool {
	if cjk(language) {
		return true
	}
	for _, r := range name {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return false
		}
	}
	return true
}

// truncateRunes cuts s to at most n runes.
func truncateRunes(s string, n int) string {
	if runes := []rune(s); len(runes) > n {
		return strings.TrimSpace(string(runes[:n]))
	}
	return s
}
