package subtitles

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/language"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/zhconv"
	"github.com/mavioai/mavio/libs/acquire/subtitles"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

// JobTranslate translates a subtitle of a movie or episode; the payload is
// a TranslatePayload.
const JobTranslate = "subtitles.translate"

// TranslatePayload is the payload of JobTranslate jobs: the subtitle
// translated, an external file at Path or the embedded stream at
// StreamIndex, the language translated into and the first translator,
// "<plugin>/<translator>" or "ai/<provider>/<model>", or empty for the
// settings'.
type TranslatePayload struct {
	ItemID      core.ID               `json:"item_id"`
	Path        string                `json:"path,omitempty"`
	StreamIndex *int                  `json:"stream_index,omitempty"`
	Language    core.SubtitleLanguage `json:"language"`
	Translator  string                `json:"translator,omitempty"`
	// Transcribed tells AI models that speech recognition wrote the
	// subtitle, with the errors and fragments it leaves.
	Transcribed bool `json:"transcribed,omitempty"`
}

// TranslatorState is a translator of a translator plugin.
type TranslatorState struct {
	// ID is "<plugin>/<translator>".
	ID, PluginID, Name, DisplayName string
	Enabled                         bool
}

func (r *Runtime) translators() []Translator {
	if r.Translators == nil {
		return nil
	}
	return r.Translators()
}

// preferredFor is the translator tried first for a target's subtitle
// when a translation names none: for adult content the AI settings'
// AdultModel, the model allowed it (docs/jav.md §8.6); "" for others.
func (r *Runtime) preferredFor(t *target, name string) string {
	if name != "" || r.AdultModel == nil || !t.lib.Kind.Adult() && !t.item.Adult {
		return ""
	}
	return r.AdultModel()
}

// ListTranslators lists the translators of the translator plugins, with
// the plugins that failed to list theirs.
func (r *Runtime) ListTranslators(ctx context.Context) ([]TranslatorState, []string) {
	var out []TranslatorState
	var failed []string
	for _, p := range r.translators() {
		resp, err := p.Client.ListSubtitleTranslators(ctx, &pluginv1.ListSubtitleTranslatorsRequest{})
		if err != nil {
			r.logger().WarnContext(ctx, "list subtitle translators", "plugin", p.ID, "err", err)
			failed = append(failed, p.ID)
			continue
		}
		for _, t := range resp.GetTranslators() {
			out = append(out, TranslatorState{
				ID: providerName(p.ID, t.GetName()), PluginID: p.ID, Name: t.GetName(),
				DisplayName: t.GetDisplayName(), Enabled: t.GetEnabled(),
			})
		}
	}
	return out, failed
}

// QueueTranslate checks a translation and queues it, returning its job's
// ID.
func (r *Runtime) QueueTranslate(ctx context.Context, p TranslatePayload) (core.ID, error) {
	s := r.settings()
	t, err := r.load(ctx, p.ItemID, &s)
	if err != nil {
		return core.ID{}, err
	}
	if err := p.Language.Validate(); err != nil {
		return core.ID{}, err
	}
	src, err := r.translationSource(ctx, t, p)
	if err != nil {
		return core.ID{}, err
	}
	if _, err := r.chain(ctx, p.Translator, r.preferredFor(t, p.Translator), &s.Translation, src.language.Language, p.Language.Language); err != nil {
		return core.ID{}, err
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return core.ID{}, err
	}
	job := core.Job{ID: core.NewID(), Kind: JobTranslate, Payload: payload, Priority: core.JobPriorityHigh, MaxAttempts: 1, RunAt: r.now()}
	if _, err := r.Store.Jobs().Enqueue(ctx, &job); err != nil {
		return core.ID{}, fmt.Errorf("queue subtitle translation: %w", err)
	}
	return job.ID, nil
}

// translationSource is a subtitle translated.
type translationSource struct {
	language core.SubtitleLanguage
	// name is the file's name, or describes the stream.
	name string
	// read returns the subtitle and its format.
	read func(ctx context.Context) ([]byte, string, error)
}

// translationSource returns the subtitle a translation translates: an
// external file of the target, or an embedded text subtitle stream from
// the extraction cache, which videos on cloud drives are not read for.
func (r *Runtime) translationSource(ctx context.Context, t *target, p TranslatePayload) (translationSource, error) {
	var src translationSource
	switch {
	case p.Path != "":
		sub, err := t.fileOf(p.Path)
		if err != nil {
			return src, err
		}
		format := strings.TrimPrefix(strings.ToLower(path.Ext(p.Path)), ".")
		if !subtitle.CanParse(format) {
			return src, fmt.Errorf("%w: %s subtitles are not translated", ErrUnavailable, format)
		}
		src = translationSource{language: sub.language, name: path.Base(p.Path), read: func(ctx context.Context) ([]byte, string, error) {
			data, err := r.Subtitles.ReadFile(ctx, t.item.ID, p.Path)
			return data, format, err
		}}
	case p.StreamIndex != nil:
		video := t.source()
		i := slices.IndexFunc(video.Streams, func(st core.MediaStream) bool { return st.Index == *p.StreamIndex })
		if i < 0 {
			return src, fmt.Errorf("%w: %s has no stream %d", core.ErrNotFound, t.item.Name, *p.StreamIndex)
		}
		st := video.Streams[i]
		if st.Kind != core.StreamSubtitle || st.ExternalPath != "" || !st.IsTextSubtitle() {
			return src, fmt.Errorf("%w: stream %d of %s is not an embedded text subtitle", core.ErrInvalid, st.Index, t.item.Name)
		}
		if r.Extracted == nil {
			return src, fmt.Errorf("%w: embedded subtitles of %s cannot be extracted", ErrUnavailable, t.item.Name)
		}
		src = translationSource{
			language: core.SubtitleLanguage{Language: Tag(st.Language), Forced: st.Forced, HearingImpaired: st.HearingImpaired && !st.Forced},
			name:     fmt.Sprintf("stream %d", st.Index),
			read: func(ctx context.Context) ([]byte, string, error) {
				return r.Extracted(ctx, t.item.ID, video, &st)
			},
		}
	default:
		return src, fmt.Errorf("%w: a translation needs a subtitle file or stream", core.ErrInvalid)
	}
	if src.language.Language == "" {
		return src, fmt.Errorf("%w: the language of %s is unknown", core.ErrInvalid, src.name)
	}
	return src, nil
}

// translateFormats are the formats translations keep with the profile's
// original format; others are saved as SubRip.
var translateFormats = []string{"srt", "ass", "ssa", "vtt"}

// Translate translates a subtitle of a movie or episode into another
// language, as Lingarr's translation: each cue's text, plain, with
// SubRip's markup or as the subtitle holds it, as the translators take it,
// by the first of the translators that does not fail; timing and styles
// are kept. The translation keeps the subtitle's format when the profile
// keeps original formats and the cues need not become SubRip's, else it is
// SubRip, with a first cue crediting the translator when the settings say
// so. It is saved as subtitles are and recorded with the settings' score
// and what it translated.
func (r *Runtime) Translate(ctx context.Context, p TranslatePayload) (core.SubtitleHistoryEvent, error) {
	s := r.settings()
	ts := &s.Translation
	t, err := r.load(ctx, p.ItemID, &s)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	src, err := r.translationSource(ctx, t, p)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	candidates, err := r.chain(ctx, p.Translator, r.preferredFor(t, p.Translator), ts, src.language.Language, p.Language.Language)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	data, format, err := src.read(ctx)
	if err != nil {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("read %s: %w", src.name, err)
	}
	text, _, err := subtitle.ToUTF8(data)
	if err != nil {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("%w: %s: %w", core.ErrInvalid, src.name, err)
	}
	sub, err := subtitle.Parse(text, format)
	if err != nil {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("%w: %s: %w", core.ErrInvalid, src.name, err)
	}
	if tracks, ok := subtitle.SplitBilingual(sub); ok {
		picked := tracks[0]
		for _, tr := range tracks {
			if sameLanguage(tr.Language, src.language.Language) {
				picked = tr
				break
			}
		}
		r.logger().InfoContext(ctx, "selected single track from bilingual subtitle for translation",
			"item", t.item.ID, "source", src.name, "language", picked.Language, "cues", len(picked.Subtitle.Cues), "original_cues", len(sub.Cues))
		sub = picked.Subtitle
	}
	if ts.Validation.Enabled {
		if err := validateSubtitle(len(data), sub.Cues, &ts.Validation); err != nil {
			return core.SubtitleHistoryEvent{}, fmt.Errorf("%s: %w", src.name, err)
		}
	}

	// The cues go as the subtitle holds them to AI models, with SubRip's
	// markup when a translator keeps it, else as plain text.
	out := format
	if ts.StripFormatting || t.profile == nil || !t.profile.OriginalFormat || !slices.Contains(translateFormats, format) {
		out = subtitle.SRT
	}
	mode := textPlain
	if !ts.StripFormatting {
		allAI := !slices.ContainsFunc(candidates, func(c chained) bool { return !c.isAI() })
		markup := !slices.ContainsFunc(candidates, func(c chained) bool { return !c.isAI() && !c.info.GetMarkup() })
		switch {
		case allAI && out == format:
			mode = textAsIs
		case markup:
			mode, out = textSubRip, subtitle.SRT
		}
	}
	if mode == textSubRip && format != subtitle.SRT {
		if text, err = subtitle.Write(sub, subtitle.SRT); err == nil {
			sub, err = subtitle.Parse(text, subtitle.SRT)
		}
		if err != nil {
			return core.SubtitleHistoryEvent{}, fmt.Errorf("%w: %s: %w", core.ErrInvalid, src.name, err)
		}
	}
	stem := strings.TrimSuffix(path.Base(t.source().Path), path.Ext(t.source().Path))
	tr := &translation{
		r: r, s: ts, source: src.language.Language, target: p.Language.Language, candidates: candidates,
		transcribed: p.Transcribed || r.transcribed(ctx, t, p.Path), convert: r.chineseConverter(ctx, p.Language.Language),
		media:  r.translationMedia(t, src.name, fileName(stem, p.Language, out, &s)),
		logger: r.logger().With("item", t.item.ID, "source", src.name), record: &core.SubtitleTranslationRecord{SourceLanguage: src.language.Language},
	}
	for i, c := range sub.Cues {
		// Cues without spoken text, such as SSA drawings, keep theirs.
		spoken := subtitle.SpokenText(c.Text)
		content := c.Text
		if mode == textPlain {
			content = spoken
		}
		if strings.TrimSpace(spoken) != "" {
			tr.items = append(tr.items, &cueItem{cue: i, position: len(tr.items) + 1, start: c.Start, end: c.End, lines: strings.Split(content, "\n")})
		}
	}
	known := r.seriesKnowledge(ctx, t, p.Language.Language)
	tr.terms = r.glossary(ctx, t, tr, known.terms)
	tr.background = background(t, known.previous)
	if err := tr.run(ctx); err != nil {
		return core.SubtitleHistoryEvent{}, fmt.Errorf("translate %s: %w", src.name, err)
	}
	tr.record.Glossary, tr.record.Summary = tr.terms, tr.summary
	for _, it := range tr.items {
		if it.translated != nil {
			sub.Cues[it.cue].Text = strings.Join(it.translated, "\n")
		}
	}
	if ts.FixOverlaps {
		fixOverlaps(sub.Cues)
	}
	result, err := subtitle.Write(sub, out)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	saved, err := r.save(ctx, t, p.Language, out, result, &s)
	if err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	tr.record.Credit = tr.credit
	if p.Path != "" {
		tr.record.SourcePath = p.Path
	} else {
		tr.record.SourceStreamIndex = *p.StreamIndex
	}
	maxScore := subtitles.MaxScore(t.episode())
	e := core.SubtitleHistoryEvent{
		ID: core.NewID(), Action: core.SubtitleTranslated, ItemID: t.item.ID, Date: r.now(), Language: p.Language,
		Score: ts.DefaultScore * maxScore / 100, MaxScore: maxScore, Path: saved, VideoPath: t.source().Path,
		Description: translatedDescription(src.language, p.Language, tr.credit, tr.record),
		Translation: tr.record,
	}
	if t.series != nil {
		e.ParentID = t.series.ID
	}
	if err := r.record(ctx, t, &e); err != nil {
		return core.SubtitleHistoryEvent{}, err
	}
	return e, nil
}

// translationMedia describes what the target is to translators.
func (r *Runtime) translationMedia(t *target, source, name string) *pluginv1.SubtitleTranslationMedia {
	kind := pluginv1.MediaKind_MEDIA_KIND_MOVIE
	if t.episode() {
		kind = pluginv1.MediaKind_MEDIA_KIND_EPISODE
	}
	b := pluginv1.SubtitleTranslationMedia_builder{
		Kind: kind.Enum(), Title: proto.String(t.owner.Name), Year: proto.Int32(int32(t.owner.ProductionYear)),
		ExternalIds: ids(t.owner.ExternalIDs), Overview: proto.String(t.owner.Overview),
		SourceFileName: proto.String(source), FileName: proto.String(name),
	}
	if t.episode() {
		b.Season, b.Episode = proto.Int32(int32(t.video.Season)), proto.Int32(int32(t.video.EpisodeNumber))
		b.EpisodeTitle = proto.String(t.item.Name)
	}
	return b.Build()
}

// transcribed reports whether the subtitle at a path was written by a
// transcription, as the last of its history that wrote it tells.
func (r *Runtime) transcribed(ctx context.Context, t *target, subtitlePath string) bool {
	if subtitlePath == "" {
		return false
	}
	page, err := r.Store.SubtitleHistory().List(ctx, core.SubtitleHistoryQuery{ItemIDs: []core.ID{t.item.ID}, Limit: 200})
	if err != nil {
		r.logger().WarnContext(ctx, "subtitle history", "item", t.item.ID, "err", err)
		return false
	}
	for _, e := range page.Items {
		if e.Path != subtitlePath {
			continue
		}
		switch e.Action {
		case core.SubtitleSynced, core.SubtitleDeleted:
			// Synchronizing keeps what wrote it.
			continue
		case core.SubtitleManual, core.SubtitleDownloaded, core.SubtitleUpgraded:
			return strings.HasPrefix(e.Provider, TranscriptionID+"/")
		default:
			return false
		}
	}
	return false
}

// chineseConverter returns the conversion of translations into the
// Chinese characters a target language is written in: Traditional for
// zh-Hant and the regions writing them (zh-TW, zh-HK), else Simplified;
// nil for other languages.
func (r *Runtime) chineseConverter(ctx context.Context, target string) func(string) string {
	tag, err := language.Parse(target)
	if err != nil {
		return nil
	}
	if base, _ := tag.Base(); base.String() != "zh" {
		return nil
	}
	script, conf := tag.Script()
	if conf == language.No {
		return nil
	}
	d := zhconv.ToSimplified
	switch script.String() {
	case "Hant":
		d = zhconv.ToTraditional
	case "Hans":
	default:
		return nil
	}
	conv, err := r.zhConverter(d)
	if err != nil {
		r.logger().WarnContext(ctx, "chinese conversion", "err", err)
		return nil
	}
	return conv.Convert
}

// zhConverter returns the Chinese converter of a direction, reading its
// dictionaries once.
func (r *Runtime) zhConverter(d zhconv.Direction) (*zhconv.Converter, error) {
	r.zhMu.Lock()
	defer r.zhMu.Unlock()
	if c, ok := r.zh[d]; ok {
		return c, nil
	}
	c, err := zhconv.New(d)
	if err != nil {
		return nil, err
	}
	if r.zh == nil {
		r.zh = map[zhconv.Direction]*zhconv.Converter{}
	}
	r.zh[d] = c
	return c, nil
}

// translatedDescription describes a translation in its history event:
// the languages, the translator, and the cues translated again.
func translatedDescription(from, to core.SubtitleLanguage, credit string, rec *core.SubtitleTranslationRecord) string {
	d := fmt.Sprintf("%s subtitles translated to %s with %s.", from, to, credit)
	if rec.Retranslated > 0 {
		d += fmt.Sprintf(" %d cues translated again, %d of them kept untranslated.", rec.Retranslated, rec.Kept)
	}
	return d
}
