package subtitles

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/subtitle"
)

// JobSplitBilingual is the kind of the job, queued once, that splits the
// bilingual translations earlier versions wrote.
const JobSplitBilingual = "subtitles.splitBilingual"

// The original text of a bilingual translation's cue, below its
// translation in the color #C0C0C0: a font tag in SubRip, an override
// block to the end of the cue in SSA and ASS.
var (
	bilingualFont     = regexp.MustCompile(`(?is)\s*<font color="#C0C0C0">(.*?)</font>`)
	bilingualOverride = regexp.MustCompile(`(?is)\s*\{\\c&HC0C0C0&\}(.*)$`)
)

// QueueSplitBilingual queues JobSplitBilingual unless a job of its kind
// was ever queued.
func (r *Runtime) QueueSplitBilingual(ctx context.Context) error {
	page, err := r.Store.Jobs().List(ctx, core.JobQuery{Kinds: []string{JobSplitBilingual}, Limit: 1})
	if err != nil {
		return err
	}
	if len(page.Items) > 0 {
		return nil
	}
	job := core.Job{ID: core.NewID(), Kind: JobSplitBilingual, Payload: []byte("{}"), MaxAttempts: 3, RunAt: r.now(), UniqueKey: JobSplitBilingual}
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return fmt.Errorf("queue splitting bilingual translations: %w", err)
	}
	return nil
}

// SplitBilingual rewrites the bilingual translations earlier versions
// wrote, each cue's original text under its translation, to hold their
// translation alone, as translations now do: the original stays the
// subtitle translated, which players show as the secondary subtitle. When
// that external file is gone, and the item has no subtitle in its
// language, the original text is saved as a subtitle of its own. It
// reports how many files it split.
func (r *Runtime) SplitBilingual(ctx context.Context) (int, error) {
	seen := map[string]bool{}
	split := 0
	q := core.SubtitleHistoryQuery{Actions: []core.SubtitleAction{core.SubtitleTranslated}, Limit: core.MaxPageSize}
	for {
		page, err := r.Store.SubtitleHistory().List(ctx, q)
		if err != nil {
			return split, err
		}
		for _, e := range page.Items {
			// The latest translation into a file is the one it holds.
			if e.Translation == nil || e.Path == "" || seen[e.Path] {
				continue
			}
			seen[e.Path] = true
			ok, err := r.splitFile(ctx, e)
			switch {
			case err != nil && ctx.Err() != nil:
				return split, ctx.Err()
			case err != nil:
				r.logger().WarnContext(ctx, "split bilingual translation", "item", e.ItemID, "path", e.Path, "err", err)
			case ok:
				split++
			}
		}
		q.Offset += len(page.Items)
		if len(page.Items) < q.Limit {
			return split, nil
		}
	}
}

// splitFile splits one translation's file, reporting whether it was
// bilingual. Files no longer of the item are left alone.
func (r *Runtime) splitFile(ctx context.Context, e core.SubtitleHistoryEvent) (bool, error) {
	format := strings.TrimPrefix(strings.ToLower(path.Ext(e.Path)), ".")
	if !subtitle.CanParse(format) || !subtitle.CanWrite(format) {
		return false, nil
	}
	data, err := r.Subtitles.ReadFile(ctx, e.ItemID, e.Path)
	if errors.Is(err, core.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	text, _, err := subtitle.ToUTF8(data)
	if err != nil {
		return false, nil
	}
	sub, err := subtitle.Parse(text, format)
	if err != nil {
		return false, nil
	}
	translation, original, ok := splitBilingualCues(sub)
	if !ok {
		return false, nil
	}
	if err := r.keepOriginal(ctx, e, original, format); err != nil {
		return false, err
	}
	out, err := subtitle.Write(translation, format)
	if err != nil {
		return false, err
	}
	return true, r.Subtitles.WriteFile(ctx, e.ItemID, e.Path, out)
}

// splitBilingualCues returns a bilingual subtitle's translation and original
// text, cues without an original keeping their text in both; ok is false
// for a subtitle with no bilingual cue.
func splitBilingualCues(sub *subtitle.Subtitle) (translation, original *subtitle.Subtitle, ok bool) {
	translation, original = sub.Clone(), sub.Clone()
	for i, c := range sub.Cues {
		re := bilingualFont
		if !re.MatchString(c.Text) {
			re = bilingualOverride
		}
		var origs []string
		for _, m := range re.FindAllStringSubmatch(c.Text, -1) {
			origs = append(origs, strings.TrimSpace(m[1]))
		}
		if origs == nil {
			continue
		}
		ok = true
		translation.Cues[i].Text = strings.TrimSpace(re.ReplaceAllString(c.Text, ""))
		original.Cues[i].Text = strings.Join(origs, "\n")
	}
	return translation, original, ok
}

// keepOriginal saves a bilingual translation's original text as a
// subtitle of its own when the external file it was translated from is
// gone and the item has no subtitle in its language.
func (r *Runtime) keepOriginal(ctx context.Context, e core.SubtitleHistoryEvent, original *subtitle.Subtitle, format string) error {
	rec := e.Translation
	if rec.SourcePath == "" || rec.SourceLanguage == "" {
		return nil
	}
	if _, err := r.Subtitles.ReadFile(ctx, e.ItemID, rec.SourcePath); err == nil {
		return nil
	} else if !errors.Is(err, core.ErrNotFound) {
		return err
	}
	s := r.settings()
	t, err := r.load(ctx, e.ItemID, &s)
	if err != nil {
		return err
	}
	l := core.SubtitleLanguage{Language: rec.SourceLanguage}
	for _, st := range t.subs {
		if sameLanguage(st.language.Language, l.Language) && !st.language.Forced {
			return nil
		}
	}
	data, err := subtitle.Write(original, format)
	if err != nil {
		return err
	}
	_, err = r.save(ctx, t, l, format, data, &s)
	return err
}

// splitDownloadedBilingual checks whether a freshly downloaded subtitle
// contains two distinct languages (concatenated overlapping tracks or stacked
// bilingual lines). When it does and one track matches lang, it saves the
// other language track as its own subtitle (if the item does not already have
// one) and returns the clean single-language bytes for lang.
func (r *Runtime) splitDownloadedBilingual(ctx context.Context, t *target, lang core.SubtitleLanguage, format string, data []byte, s *core.SubtitleSettings) []byte {
	if !subtitle.CanParse(format) || !subtitle.CanWrite(format) {
		return data
	}
	text, _, err := subtitle.ToUTF8(data)
	if err != nil {
		return data
	}
	sub, err := subtitle.Parse(text, format)
	if err != nil {
		return data
	}
	tracks, ok := subtitle.SplitBilingual(sub)
	if !ok || len(tracks) < 2 {
		return data
	}
	primaryIdx := -1
	for i, tr := range tracks {
		if sameLanguage(tr.Language, lang.Language) {
			primaryIdx = i
			break
		}
	}
	if primaryIdx < 0 {
		return data
	}
	primaryOut, err := subtitle.Write(tracks[primaryIdx].Subtitle, format)
	if err != nil {
		return data
	}
	for i, tr := range tracks {
		if i == primaryIdx {
			continue
		}
		otherLang := core.SubtitleLanguage{
			Language:        tr.Language,
			Forced:          lang.Forced,
			HearingImpaired: lang.HearingImpaired,
		}
		alreadyHas := false
		for _, st := range t.subs {
			if sameLanguage(st.language.Language, otherLang.Language) && st.language.Forced == otherLang.Forced {
				alreadyHas = true
				break
			}
		}
		if alreadyHas {
			continue
		}
		otherOut, err := subtitle.Write(tr.Subtitle, format)
		if err != nil {
			continue
		}
		if savedPath, err := r.save(ctx, t, otherLang, format, otherOut, s); err != nil {
			r.logger().WarnContext(ctx, "save secondary track of bilingual subtitle", "item", t.item.ID, "language", otherLang.Language, "err", err)
		} else {
			r.logger().InfoContext(ctx, "split bilingual downloaded subtitle", "item", t.item.ID, "primary", lang.Language, "secondary", otherLang.Language, "secondary_path", savedPath)
		}
	}
	return primaryOut
}
