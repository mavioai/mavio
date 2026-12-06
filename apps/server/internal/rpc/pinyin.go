package rpc

import (
	"context"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/ime"
	libraryv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/library/v1"
)

// Titles offered by ConvertPinyin.
const (
	// pinyinTitles is the number of items whose titles are looked up per
	// search.
	pinyinTitles = 20
	// maxTitleReadings is the most readings of a title offered, its
	// polyphonic characters read otherwise one at a time.
	maxTitleReadings = 4
)

// pinyinKinds are the kinds whose titles ConvertPinyin offers: those a
// search is typed for, without episodes, tracks and JAV works, whose
// titles are many and seldom typed.
var pinyinKinds = []core.ItemKind{
	core.KindMovie, core.KindSeries, core.KindVideo, core.KindMusicArtist, core.KindMusicAlbum,
	core.KindMusicVideo, core.KindAudioBook, core.KindBook, core.KindCollection,
}

// ConvertPinyin converts pinyin into Chinese candidates, the titles of the
// items the caller may access first.
func (s *ItemService) ConvertPinyin(ctx context.Context, req *libraryv1.ConvertPinyinRequest) (*libraryv1.ConvertPinyinResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	input := req.GetInput()
	phrases, err := s.titlePhrases(ctx, &p.User, input)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	cands := ime.Convert(input, int(req.GetLimit()), phrases)
	out := make([]*libraryv1.PinyinCandidate, len(cands))
	for i, c := range cands {
		out[i] = libraryv1.PinyinCandidate_builder{Text: &c.Text, Consumed: new(int32(c.Consumed))}.Build()
	}
	return libraryv1.ConvertPinyinResponse_builder{Candidates: out}.Build(), nil
}

// titlePhrases returns the Chinese titles of the items u may access that a
// search finds by the pinyin input, as typed and as the initials of its
// best reading, as phrases to convert it into.
func (s *ItemService) titlePhrases(ctx context.Context, u *core.User, input string) ([]ime.Phrase, error) {
	access := u.EffectiveAccess()
	ids, ok := libraryScope(&access, nil)
	if !ok {
		return nil, nil
	}
	terms := []string{strings.ReplaceAll(input, "'", "")}
	if syls := ime.Segment(input); len(syls) > 1 {
		var b strings.Builder
		for _, syl := range syls {
			b.WriteByte(syl[0])
		}
		if t := b.String(); t != terms[0] {
			terms = append(terms, t)
		}
	}
	seen := map[string]bool{}
	var out []ime.Phrase
	for _, term := range terms {
		page, err := s.store.Items().Query(ctx, core.ItemQuery{
			LibraryIDs: ids, Kinds: pinyinKinds, Search: term, Limits: scopeLimits(&access, nil), UserID: u.ID, Limit: pinyinTitles,
		})
		if err != nil {
			return nil, err
		}
		// The search matches Chinese localized names as well, as an
		// English item's.
		itemIDs := make([]core.ID, len(page.Items))
		for i, it := range page.Items {
			itemIDs[i] = it.ID
		}
		zh, err := s.store.Localizations().GetMany(ctx, itemIDs, "zh")
		if err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			for _, name := range []string{it.Name, it.OriginalTitle, zh[it.ID].Name} {
				for _, ph := range titleReadings(name) {
					if key := ph.Text + "\x00" + strings.Join(ph.Syllables, " "); !seen[key] {
						seen[key] = true
						out = append(out, ph)
					}
				}
			}
		}
	}
	return out, nil
}

// titleReadings returns the readings of the Chinese characters of a title,
// as phrases: the characters with a reading, read first by their first
// readings, then with each polyphonic character's second reading in turn,
// up to maxTitleReadings. A title without Chinese characters has none.
func titleReadings(title string) []ime.Phrase {
	args := pinyin.NewArgs()
	args.Heteronym = true
	var text strings.Builder
	var readings [][]string
	for _, r := range title {
		if !unicode.Is(unicode.Han, r) {
			continue
		}
		rs := pinyin.SinglePinyin(r, args)
		if len(rs) == 0 || rs[0] == "" {
			continue
		}
		text.WriteRune(r)
		readings = append(readings, rs)
	}
	if len(readings) == 0 {
		return nil
	}
	first := make([]string, len(readings))
	for i, rs := range readings {
		first[i] = rs[0]
	}
	out := []ime.Phrase{{Text: text.String(), Syllables: first}}
	for i, rs := range readings {
		if len(out) == maxTitleReadings {
			break
		}
		if len(rs) < 2 || rs[1] == rs[0] {
			continue
		}
		syls := append([]string(nil), first...)
		syls[i] = rs[1]
		out = append(out, ime.Phrase{Text: text.String(), Syllables: syls})
	}
	return out
}
