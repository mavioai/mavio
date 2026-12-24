package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// Pinyin on the TV mode search's keyboard (docs/tv.md §6.4), as the web
// UI's (libs/client-ts/src/pinyin.ts): in its Chinese mode the letters
// typed are pinyin, pending after the query, which a server converts into
// Chinese candidates, its own library's titles first.

// pinyinDelay is how long the pinyin rests before it is converted.
const pinyinDelay = 100 * time.Millisecond

// pinyinMaxLength is the most pinyin a server converts at once.
const pinyinMaxLength = 64

// tvKeyboardChinese is the TV mode search keyboard's Chinese mode, as
// preferences.TVKeyboard keeps it.
const tvKeyboardChinese = "chinese"

// pinyinAnswer is a server's candidates for some pinyin.
type pinyinAnswer struct {
	input      string
	candidates []*libraryv1.PinyinCandidate
}

// pinyinCandidatesFor returns the candidates of an answer that convert the
// start of input: all of them when it answered input or a start of it, as
// the pinyin is typed on; when it answered a longer input that input
// starts, as letters are deleted, those that consume no more than input
// has; none otherwise.
func pinyinCandidatesFor(input string, answer pinyinAnswer) []*libraryv1.PinyinCandidate {
	if input == "" || answer.input == "" {
		return nil
	}
	switch {
	case strings.HasPrefix(input, answer.input):
		return answer.candidates
	case strings.HasPrefix(answer.input, input):
		var shown []*libraryv1.PinyinCandidate
		for _, c := range answer.candidates {
			if n := int(c.GetConsumed()); n > 0 && n <= len(input) {
				shown = append(shown, c)
			}
		}
		return shown
	}
	return nil
}

// convertible reports whether a server converts input: letters and
// apostrophes alone.
func convertible(input string) bool {
	return input != "" && strings.Trim(input, "abcdefghijklmnopqrstuvwxyz'") == ""
}

// commitPinyin puts the pending pinyin into the query as typed.
func (s *searchState) commitPinyin() {
	s.query += s.pinyin
	s.pinyin = ""
}

// typeKey types the key k of the keyboard: in the Chinese mode a letter
// goes into the pending pinyin; anything else commits the pinyin first.
func (s *searchState) typeKey(k string, chinese bool) {
	s.toCandidates = false
	if chinese && len(k) == 1 && k[0] >= 'a' && k[0] <= 'z' {
		s.pinyin += k
		return
	}
	s.commitPinyin()
	s.query += k
}

// eraseKey is the keyboard's Delete: the pinyin's last letter while any
// is pending, else the query's last character.
func (s *searchState) eraseKey() {
	s.toCandidates = false
	if s.pinyin != "" {
		s.pinyin = s.pinyin[:len(s.pinyin)-1]
		return
	}
	s.query = dropLast(s.query)
}

// spaceKey is the keyboard's Space: while pinyin is pending, it picks the
// first candidate, or commits the pinyin as typed without one; else it
// types a space.
func (s *searchState) spaceKey(candidates []*libraryv1.PinyinCandidate) {
	switch {
	case s.pinyin == "":
		s.query += " "
	case len(candidates) > 0:
		s.choose(candidates[0])
	default:
		s.commitPinyin()
	}
}

// clearKey is the keyboard's Clear: the pinyin and the query both.
func (s *searchState) clearKey() {
	s.query, s.pinyin, s.toCandidates = "", "", false
}

// choose puts candidate c into the query in place of the pinyin it
// consumes, and an apostrophe following it, and reports whether pinyin
// remains.
func (s *searchState) choose(c *libraryv1.PinyinCandidate) bool {
	n := min(max(int(c.GetConsumed()), 1), len(s.pinyin))
	s.query += c.GetText()
	s.pinyin = strings.TrimPrefix(s.pinyin[n:], "'")
	return s.pinyin != ""
}

// pinyinCandidates returns the candidates of the pending pinyin, best
// first, from the first server, asked once the pinyin rests for
// pinyinDelay, the latest answer winning; none while there is no server,
// nothing to convert, or the server fails.
func (a *App) pinyinCandidates() []*libraryv1.PinyinCandidate {
	c := ui.Current()
	s := &a.searchState
	input := s.pinyin[:min(len(s.pinyin), pinyinMaxLength)]
	now := c.Now()
	if input != s.pinyinTyped {
		s.pinyinTyped, s.pinyinChanged = input, now
	}
	if input != s.pinyinAsked {
		if wait := pinyinDelay - now.Sub(s.pinyinChanged); wait > 0 {
			afterDirty(c, wait)
		} else {
			s.pinyinAsked = input
		}
	}
	if input == "" || len(a.servers) == 0 {
		return nil
	}
	if asked := s.pinyinAsked; convertible(asked) {
		server := a.servers[0].GetId()
		load(a, &s.converted, key("pinyin", server, asked, a.generation), func(ctx context.Context) (pinyinAnswer, error) {
			res, err := a.itemService(server).ConvertPinyin(ctx, libraryv1.ConvertPinyinRequest_builder{Input: &asked}.Build())
			return pinyinAnswer{asked, res.GetCandidates()}, err
		})
	}
	t := &s.converted
	if !t.loaded || t.err != nil {
		return nil
	}
	return pinyinCandidatesFor(input, t.value)
}

// setTVKeyboard switches the TV mode search's keyboard to the Chinese mode
// or letters, kept on the device; the pending pinyin goes into the query as
// typed.
func (a *App) setTVKeyboard(chinese bool) {
	a.searchState.commitPinyin()
	a.prefs.TVKeyboard = ""
	if chinese {
		a.prefs.TVKeyboard = tvKeyboardChinese
	}
	a.savePreferences()
}

// chooseCandidate picks a candidate on the candidates' row: focus returns
// to the key used last, and goes on to the first candidate of the pinyin
// left once they show.
func (a *App) chooseCandidate(c *libraryv1.PinyinCandidate) {
	s := &a.searchState
	s.toCandidates = s.choose(c)
	s.refocus = cmp.Or(s.lastKey, s.middleKey)
	s.refocusWait = true
}

// tvCandidates builds the candidates of the pending pinyin, best first, in
// a row that scrolls sideways as focus moves along it, each made a key by
// key, and returns their elements.
func (a *App) tvCandidates(candidates []*libraryv1.PinyinCandidate, key func(ui.Element)) []uint64 {
	s := &a.searchState
	scroll := a.shelfScroll("pinyin")
	// New candidates start at the row's start.
	if shown := s.pinyin + "\x00" + s.converted.key; shown != s.candidatesShown {
		s.candidatesShown = shown
		scroll.ScrollTo(0, 0, ui.Animation{})
	}
	var ids []uint64
	row := ui.ScrollView().Style(mygostyle.Direction(mygostyle.Horizontal), mygostyle.Overflow(mygostyle.ScrollX)).Key("candidates").TrackScroll(scroll).Scrollbars(false).Label(style.T("search.candidates"))
	row.Children(func() {
		a.inScrollRow(row.Bounds(), scroll, func() {
			ui.Row().Style(mygostyle.Gap(8)).Children(func() {
				for i, cand := range candidates {
					b := tvKey(fmt.Sprintf("candidate%d", i), cand.GetText(), false, false).Style(mygostyle.Height(48), mygostyle.Radius(24), mygostyle.Padding(0, 16), mygostyle.NoShrink(true))
					key(b)
					ids = append(ids, b.ID())
					b.OnClick(func() {
						a.chooseCandidate(cand)
						a.dirty()
					})
				}
			})
		})
	})
	return ids
}

// tvSearchRefocus moves focus, the frame after a candidate was picked, to
// the key used last, and once the candidates of the pinyin left show, to
// their first, unless focus moved on meanwhile.
func (a *App) tvSearchRefocus(shown []uint64) {
	c := ui.Current()
	s := &a.searchState
	f := &a.focus
	if s.refocusWait {
		// The frame a candidate was picked in still built the candidates
		// before.
		s.refocusWait = false
		afterDirty(c, 0)
		return
	}
	index := func(id uint64) int {
		return slices.IndexFunc(f.items, func(it focusItem) bool { return id != 0 && it.id == id })
	}
	if s.toCandidates && len(shown) > 0 {
		s.toCandidates, s.refocus = false, 0
		at := f.focused()
		if at < 0 || f.items[at].id == s.lastKey || slices.Contains(shown, f.items[at].id) {
			a.focusTo(index(shown[0]))
		}
		return
	}
	if id := s.refocus; id != 0 {
		s.refocus = 0
		a.focusTo(index(id))
	}
}
