package subtitles

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	"github.com/mavioai/mavio/libs/subtitle"
)

// aiPrefix starts the names of the AI gateway's models as translators.
const aiPrefix = "ai/"

// translator is a translator of translations: a translator plugin's, or a
// model of the AI gateway.
type translator struct {
	// name is "<plugin>/<translator>" or "ai/<provider>/<model>"; credit
	// is what translations credit.
	name, credit string
	// sources and targets are the languages it translates from and into;
	// empty for any.
	sources, targets []string
	// plugin and info are a translator plugin's translator.
	plugin Translator
	info   *pluginv1.SubtitleTranslatorInfo
	// ai, provider and model are a model's.
	ai              pluginv1connect.AiGatewayServiceClient
	provider, model string
}

func (t *translator) isAI() bool { return t.ai != nil }

// chained is a translator of a translation with the languages it
// translates between: those asked for, or the closest it knows.
type chained struct {
	*translator
	source, target string
	tier           matchTier
}

// pluginTranslators lists the translators of the translator plugins by
// name, with the first enabled one and the plugins that failed to list
// theirs.
type pluginTranslators struct {
	byName map[string]translator
	first  string
	failed map[string]error
}

func (r *Runtime) pluginTranslators(ctx context.Context) pluginTranslators {
	out := pluginTranslators{byName: map[string]translator{}, failed: map[string]error{}}
	for _, p := range r.translators() {
		resp, err := p.Client.ListSubtitleTranslators(ctx, &pluginv1.ListSubtitleTranslatorsRequest{})
		if err != nil {
			out.failed[p.ID] = err
			continue
		}
		for _, t := range resp.GetTranslators() {
			name := providerName(p.ID, t.GetName())
			out.byName[name] = translator{
				name: name, credit: t.GetDisplayName(), sources: t.GetSourceLanguages(), targets: t.GetTargetLanguages(),
				plugin: p, info: t,
			}
			if out.first == "" && t.GetEnabled() {
				out.first = name
			}
		}
	}
	return out
}

// aiGateway returns the AI gateway plugin's client.
func (r *Runtime) aiGateway() (pluginv1connect.AiGatewayServiceClient, error) {
	if r.AI != nil {
		if c, ok := r.AI(); ok {
			return c, nil
		}
	}
	return nil, fmt.Errorf("%w: no AI gateway plugin is running", ErrUnavailable)
}

// resolveTranslator returns the translator a name names.
func (r *Runtime) resolveTranslator(ctx context.Context, name string, plugins *pluginTranslators) (*translator, error) {
	if rest, ok := strings.CutPrefix(name, aiPrefix); ok {
		return r.aiTranslator(ctx, rest)
	}
	if t, ok := plugins.byName[name]; ok {
		if !t.info.GetEnabled() {
			return nil, fmt.Errorf("%w: subtitle translator %s is not enabled", ErrUnavailable, name)
		}
		return &t, nil
	}
	for id, err := range plugins.failed {
		if strings.HasPrefix(name, id+"/") {
			return nil, fmt.Errorf("%w: subtitle translator plugin %s: %w", ErrUnavailable, id, err)
		}
	}
	return nil, fmt.Errorf("subtitle translator %s: %w", name, core.ErrNotFound)
}

// aiTranslator returns a model of the AI gateway, "<provider>/<model>",
// which must be usable.
func (r *Runtime) aiTranslator(ctx context.Context, name string) (*translator, error) {
	provider, model, ok := strings.Cut(name, "/")
	if !ok || provider == "" || model == "" {
		return nil, fmt.Errorf("%w: translator %q is not \"ai/<provider>/<model>\"", core.ErrInvalid, aiPrefix+name)
	}
	ai, err := r.aiGateway()
	if err != nil {
		return nil, err
	}
	find := func(available bool) (*pluginv1.AiModel, error) {
		resp, err := ai.ListAiModels(ctx, pluginv1.ListAiModelsRequest_builder{Provider: &provider, Available: &available}.Build())
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil, fmt.Errorf("AI provider %s: %w", provider, core.ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: AI gateway: %w", ErrUnavailable, err)
		}
		i := slices.IndexFunc(resp.GetModels(), func(m *pluginv1.AiModel) bool { return m.GetId() == model })
		if i < 0 {
			return nil, nil
		}
		return resp.GetModels()[i], nil
	}
	m, err := find(false)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("AI model %s: %w", name, core.ErrNotFound)
	}
	if usable, err := find(true); err != nil || usable == nil {
		return nil, cmp.Or(err, fmt.Errorf("%w: AI provider %s has no credential", ErrUnavailable, provider))
	}
	return &translator{name: aiPrefix + name, credit: cmp.Or(m.GetName(), model), ai: ai, provider: provider, model: model}, nil
}

// chain returns the translators of a translation from source to target:
// one preferred, then the one named, else the settings', else the first
// enabled one of a plugin, then the settings' fallbacks; those
// translating between the languages exactly come first, as Lingarr's.
// The one preferred or a fallback that cannot be used is left out.
func (r *Runtime) chain(ctx context.Context, name, preferred string, s *core.SubtitleTranslationSettings, source, target string) ([]chained, error) {
	plugins := r.pluginTranslators(ctx)
	first := cmp.Or(name, s.Translator, plugins.first)
	if first == "" {
		return nil, fmt.Errorf("%w: no subtitle translator is enabled", ErrUnavailable)
	}
	names := []string{first}
	if preferred != "" && preferred != first {
		names = []string{preferred, first}
	}
	if s.Translator != "" && !slices.Contains(names, s.Translator) {
		// A translator named in place of the settings' falls back to it.
		names = append(names, s.Translator)
	}
	for _, n := range s.FallbackTranslators {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	var out []chained
	for _, n := range names {
		t, err := r.resolveTranslator(ctx, n, &plugins)
		if err != nil {
			if n == first {
				return nil, err
			}
			r.logger().WarnContext(ctx, "fallback subtitle translator", "translator", n, "err", err)
			continue
		}
		src, st := matchLanguage(source, t.sources)
		tgt, tt := matchLanguage(target, t.targets)
		if st == matchNone || tt == matchNone {
			r.logger().InfoContext(ctx, "subtitle translator skipped", "translator", n, "source", source, "target", target)
			continue
		}
		out = append(out, chained{translator: t, source: src, target: tgt, tier: max(st, tt)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: no subtitle translator translates %s to %s", ErrUnavailable, source, target)
	}
	slices.SortStableFunc(out, func(a, b chained) int { return cmp.Compare(a.tier, b.tier) })
	return out, nil
}

// textMode is how cues are given to translators.
type textMode int

const (
	// textPlain is the cues' plain text.
	textPlain textMode = iota
	// textSubRip is with SubRip's markup.
	textSubRip
	// textAsIs is as the subtitle holds it.
	textAsIs
)

// cueItem is a cue of a translation with text.
type cueItem struct {
	// cue is its index in the subtitle, position its number among those
	// translated, from 1.
	cue, position int
	start, end    time.Duration
	lines         []string
	// translated is its translation's lines; nil until translated.
	translated []string
	// kept is set when the translator answered nothing and the cue kept
	// its text.
	kept bool
}

// text is the cue's text as translators get it: its lines, joined with
// spaces unless line breaks are kept.
func (it *cueItem) text(preserve bool) string {
	if preserve {
		return strings.Join(it.lines, "\n")
	}
	return strings.Join(it.lines, " ")
}

// translation is a translation running.
type translation struct {
	r              *Runtime
	s              *core.SubtitleTranslationSettings
	source, target string
	candidates     []chained
	media          *pluginv1.SubtitleTranslationMedia
	logger         *slog.Logger
	items          []*cueItem
	// credit is that of the first translator that translated.
	credit string
	record *core.SubtitleTranslationRecord
	// terms are how AI models are told to translate the names of the
	// subtitle, alike in every cue.
	terms []glossaryTerm
	// transcribed is set when speech recognition wrote the subtitle.
	transcribed bool
	// summary is what has happened in the cues translated so far, as the
	// model translating the last batch told it.
	summary string
	// background is what the story is about, which batches are told
	// until there is a summary.
	background string
	// ratio is the median length ratio of the last batch's translations
	// to their lines (lengthRatio).
	ratio float64
	// convert, when set, converts translations into the Chinese
	// characters the target language is written in.
	convert func(string) string
}

const (
	// batchInstructions are those of AI models translating batches.
	batchInstructions = "You receive subtitle lines as JSON, each with its position. Translate each line on its own into {targetLanguage}, " +
		"giving one translation for each position: never merge lines or split one, never leave one out or as it is, and never add a comment. " +
		"Lines in another foreign language mixed into the source (such as English or Japanese in a Korean film) must also be translated into {targetLanguage}. " +
		"In summary, give in {targetLanguage} one or two sentences on what has happened so far, the summary given before included, " +
		"to help translate the lines after these."
	// transcribedInstructions are added for subtitles written by speech
	// recognition.
	transcribedInstructions = "Speech recognition wrote these lines: they may hold misheard words, and a line may be only an interjection " +
		"or a fragment of a word cut from the line next to it. Translate what the speaker most likely said, given the lines around it: " +
		"an interjection as its equivalent in {targetLanguage}, a fragment as the word it belongs to when the line next to it does not say it."
)

// system returns the instructions of AI models translating with a
// translator: the settings' prompt, those of batches when batch, those
// of transcriptions, and the glossary.
func (tr *translation) system(c chained, values map[string]string, batch bool) string {
	parts := []string{fillPrompt(tr.s.Prompt, values)}
	if batch {
		parts = append(parts, fillPrompt(batchInstructions, values))
	}
	if tr.transcribed {
		parts = append(parts, fillPrompt(transcribedInstructions, values))
	}
	if g := glossaryText(tr.terms); g != "" {
		parts = append(parts, g)
	}
	return strings.Join(parts, "\n\n")
}

// maxTranslationSegments is the maximum number of contiguous segments an AI
// batch translation runs in parallel; each segment keeps its own rolling story
// summary across its chunks.
const maxTranslationSegments = 4

// run translates the items in chunks of the first translator's size,
// each by the first translator that does not fail.
func (tr *translation) run(ctx context.Context) error {
	// Cues stacked with the same timing and text, as fansub ASS files
	// layer them, are translated once.
	seen := map[string]*cueItem{}
	var todo []*cueItem
	dup := map[*cueItem]*cueItem{}
	for _, it := range tr.items {
		key := fmt.Sprint(it.start, "|", it.end, "|", it.text(true))
		if first, ok := seen[key]; ok {
			dup[it] = first
			continue
		}
		seen[key] = it
		todo = append(todo, it)
	}
	size := tr.chunkSize(tr.candidates[0], len(todo))
	var chunks [][]*cueItem
	for start, end := 0, 0; start < len(todo); start = end {
		end = sceneEnd(todo, start, size)
		chunks = append(chunks, todo[start:end])
	}
	if err := tr.runChunks(ctx, chunks, len(todo)); err != nil {
		return err
	}
	for it, first := range dup {
		it.translated = first.translated
	}
	tr.record.Cues = len(tr.items)
	return nil
}

func (tr *translation) concurrency() int {
	c := tr.s.Concurrency
	if c <= 0 {
		return maxTranslationSegments
	}
	return min(c, maxTranslationSegments)
}

func (tr *translation) runChunks(ctx context.Context, chunks [][]*cueItem, total int) error {
	if conc := tr.concurrency(); conc > 1 && len(chunks) >= 4 && tr.candidates[0].isAI() && tr.s.Batch && !tr.s.TranslatedContext {
		return tr.runConcurrentSegments(ctx, chunks, total, conc)
	}
	doneCount := 0
	for _, chunk := range chunks {
		if err := tr.runChunk(ctx, chunk); err != nil {
			return err
		}
		doneCount += len(chunk)
		tr.logger.DebugContext(ctx, "translating subtitle", "done", doneCount, "of", total)
	}
	return nil
}

func (tr *translation) runConcurrentSegments(ctx context.Context, chunks [][]*cueItem, total, conc int) error {
	nSeg := min(conc, len(chunks)/2)
	segs := make([]*translation, nSeg)
	g, gctx := errgroup.WithContext(ctx)
	for s := range nSeg {
		lo := s * len(chunks) / nSeg
		hi := (s + 1) * len(chunks) / nSeg
		seg := *tr
		seg.summary = ""
		seg.ratio = 0
		seg.credit = ""
		seg.record = &core.SubtitleTranslationRecord{}
		segs[s] = &seg
		segChunks := chunks[lo:hi]
		g.Go(func() error {
			for _, chunk := range segChunks {
				if err := seg.runChunk(gctx, chunk); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	for _, seg := range segs {
		if tr.credit == "" && seg.credit != "" {
			tr.credit = seg.credit
		}
		if seg.summary != "" {
			tr.summary = seg.summary
		}
		tr.record.InputTokens += seg.record.InputTokens
		tr.record.OutputTokens += seg.record.OutputTokens
		tr.record.Cost += seg.record.Cost
		tr.record.Characters += seg.record.Characters
		tr.record.Retranslated += seg.record.Retranslated
		tr.record.Kept += seg.record.Kept
		for _, name := range seg.record.Translators {
			if !slices.Contains(tr.record.Translators, name) {
				tr.record.Translators = append(tr.record.Translators, name)
			}
		}
	}
	tr.logger.DebugContext(ctx, "translating subtitle", "done", total, "of", total, "segments", nSeg)
	return nil
}

func (tr *translation) runChunk(ctx context.Context, chunk []*cueItem) error {
	var errs []error
	for _, c := range tr.candidates {
		err := tr.translateWith(ctx, c, chunk)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		tr.logger.WarnContext(ctx, "subtitle translator failed", "translator", c.name, "err", err)
		errs = append(errs, fmt.Errorf("%s: %w", c.name, err))
	}
	return fmt.Errorf("every translator failed for cues %d–%d: %w", chunk[0].position, chunk[len(chunk)-1].position, errors.Join(errs...))
}

// sceneEnd returns where the chunk of at most size items from start ends:
// at the longest pause between cues in the last third of it, so that a
// chunk holds a scene's lines together rather than cut it in two.
func sceneEnd(items []*cueItem, start, size int) int {
	if start+size >= len(items) {
		return len(items)
	}
	best, gap := start+size, time.Duration(-1)
	for k := start + size; k >= max(start+1, start+size-size/3); k-- {
		if g := items[k].start - items[k-1].end; g > gap {
			best, gap = k, g
		}
	}
	return best
}

// chunkSize is how many cues a translator takes at once.
func (tr *translation) chunkSize(c chained, n int) int {
	size := 0
	switch {
	case c.isAI() && !tr.s.Batch:
		size = 1
	case c.isAI():
		size = tr.s.MaxBatchSize
	default:
		size = int(c.info.GetBatchSize())
	}
	if size <= 0 {
		size = n
	}
	return max(size, 1)
}

// translateWith translates the items of a chunk not yet translated with
// a translator, in its own chunks.
func (tr *translation) translateWith(ctx context.Context, c chained, chunk []*cueItem) error {
	var todo []*cueItem
	for _, it := range chunk {
		if it.translated == nil {
			todo = append(todo, it)
		}
	}
	size := tr.chunkSize(c, len(todo))
	for start := 0; start < len(todo); start += size {
		part := todo[start:min(start+size, len(todo))]
		var err error
		switch {
		case c.isAI() && !tr.s.Batch:
			err = tr.translateCue(ctx, c, part[0])
		case c.isAI():
			err = tr.translateBatch(ctx, c, part)
		default:
			err = tr.translatePlugin(ctx, c, part)
		}
		if err != nil {
			return err
		}
		if !slices.Contains(tr.record.Translators, c.name) {
			tr.record.Translators = append(tr.record.Translators, c.name)
		}
		if tr.credit == "" {
			tr.credit = c.credit
		}
		for _, it := range part {
			tr.record.Characters += int64(utf8.RuneCountInString(it.text(tr.s.PreserveLineBreaks)))
		}
	}
	return nil
}

// finish sets an item's translation from what a translator answered, in
// the Chinese characters of the target language; an empty answer keeps
// the cue.
func (tr *translation) finish(it *cueItem, translated string) {
	if tr.s.StripFormatting {
		translated = subtitle.PlainText(translated)
	}
	if strings.TrimSpace(translated) == "" {
		it.translated, it.kept = it.lines, true
		return
	}
	if tr.convert != nil {
		translated = tr.convert(translated)
	}
	it.translated = subtitleLines(translated, len(it.lines), tr.s.PreserveLineBreaks, tr.s.StripFormatting)
}

// values are the placeholders of prompts for a translator.
func (tr *translation) values(c chained) map[string]string {
	return map[string]string{
		"sourceLanguage":  languageName(c.source, tr.s.LanguageCodes),
		"targetLanguage":  languageName(c.target, tr.s.LanguageCodes),
		"lineToTranslate": "", "contextBefore": "", "contextAfter": "",
	}
}

// contextLine is a cue given to AI models as context, with its
// translation when it has one.
type contextLine struct {
	Position    int    `json:"position"`
	Line        string `json:"line"`
	Translation string `json:"translation,omitempty"`
}

// context returns the cues before or after an item given as context, as
// Lingarr's BuildContext.
func (tr *translation) context(it *cueItem, before bool) string {
	i := it.position - 1
	from, to := i+1, min(len(tr.items), i+1+tr.s.ContextAfter)
	if before {
		from, to = max(0, i-tr.s.ContextBefore), i
	}
	var lines []string
	for _, c := range tr.items[from:to] {
		line := strings.Join(c.lines, " ")
		if !tr.s.TranslatedContext {
			lines = append(lines, line)
			continue
		}
		cl := contextLine{Position: c.position, Line: line}
		// A cue kept untranslated is no example of a translation.
		if before && c.translated != nil && !c.kept {
			cl.Translation = strings.TrimSpace(strings.Join(c.translated, " "))
		}
		lines = append(lines, marshalJSON(cl))
	}
	return strings.Join(lines, "\n")
}

// marshalJSON encodes v without escaping HTML.
func marshalJSON(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// translateCue translates a cue with an AI model, line by line when line
// breaks are kept, with the cues around it as context.
func (tr *translation) translateCue(ctx context.Context, c chained, it *cueItem) error {
	values := tr.values(c)
	values["contextBefore"], values["contextAfter"] = tr.context(it, true), tr.context(it, false)
	lines := []string{it.text(false)}
	if tr.s.PreserveLineBreaks && len(it.lines) > 1 {
		lines = it.lines
	}
	var out []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			out = append(out, line)
			continue
		}
		values["lineToTranslate"] = line
		resp, err := tr.r.complete(ctx, tr.s, tr.record, c.translator, pluginv1.CompleteAiRequest_builder{
			System:   proto.String(tr.system(c, values, false)),
			Messages: []*pluginv1.AiMessage{userMessage(fillPrompt(tr.s.UserPrompt, values))},
		}.Build())
		if err != nil {
			return err
		}
		text := strings.TrimSpace(resp.GetText())
		if refusal(text) && tr.hasNext(c) {
			return fmt.Errorf("%w: %q", errRefused, text)
		}
		out = append(out, text)
	}
	if len(out) > 1 {
		it.translated = out
		return nil
	}
	tr.finish(it, out[0])
	return nil
}

// batchItem is a cue of a batch, and of its translation.
type batchItem struct {
	Position int    `json:"position"`
	Line     string `json:"line"`
}

// batchSchema is the JSON schema of batches' translations.
const batchSchema = `{"type":"object","properties":{"translations":{"type":"array","items":{"type":"object",` +
	`"properties":{"position":{"type":"integer"},"line":{"type":"string"}},"required":["position","line"],` +
	`"additionalProperties":false}},"summary":{"type":"string"}},"required":["translations","summary"],"additionalProperties":false}`

// batchReply is a batch's translations.
type batchReply struct {
	Translations []batchItem `json:"translations"`
	Summary      string      `json:"summary"`
}

// translateBatch translates cues with an AI model at once, as Lingarr's
// batches: the cues go as JSON, after what has happened so far and the
// cues before them, and come back by position. The cues translated
// wrongly (checkTranslation) are asked for again once, told why; those
// still wrong, or missing, keep their text.
func (tr *translation) translateBatch(ctx context.Context, c chained, items []*cueItem) error {
	messages := tr.storySoFar()
	if before := tr.batchContext(items[0]); before != "" {
		// The lines before the batch, with their translations, so that
		// it goes on as they went.
		messages = append(messages, userMessage("The lines before these, for context only; do not translate them:\n"+before))
	}
	messages = append(messages, userMessage(marshalJSON(tr.batch(items))))
	answer, err := tr.askBatch(ctx, c, messages)
	if err != nil {
		return err
	}
	if tr.hasNext(c) && refusedBatch(items, answer, func(it *cueItem, text string) string { return tr.checkTranslation(it, text, 0) }) {
		// The next translator may translate what this one would not.
		return fmt.Errorf("%w: most of the cues were refused, left out or left untranslated", errRefused)
	}
	if s := strings.TrimSpace(answer.Summary); s != "" {
		tr.summary = s
	}
	byPosition := answer.byPosition()
	tr.ratio = lengthRatio(items, byPosition)
	var wrong []*cueItem
	reasons := map[*cueItem]string{}
	for _, it := range items {
		text, ok := byPosition[it.position]
		if !ok {
			reasons[it] = "it was left out"
		} else if why := tr.checkTranslation(it, text, tr.ratio); why != "" {
			reasons[it] = why
		} else {
			tr.finish(it, text)
			continue
		}
		wrong = append(wrong, it)
	}
	if len(wrong) == 0 {
		return nil
	}
	tr.record.Retranslated += len(wrong)
	tr.retranslate(ctx, c, items, wrong, reasons)
	return nil
}

// errRefused is a translator refusing to translate cues, which the next
// translator of the chain is asked for.
var errRefused = errors.New("the translator refused")

// hasNext reports whether a translator is followed by another in the
// translation's chain; the last one translates what it can.
func (tr *translation) hasNext(c chained) bool {
	i := slices.IndexFunc(tr.candidates, func(o chained) bool { return o.name == c.name })
	return i >= 0 && i < len(tr.candidates)-1
}

// refusals are what AI models answer in place of translations they will
// not make, lowercase.
var refusals = []string{
	"i can't assist", "i cannot assist", "i can't help with", "i cannot help with",
	"i can't translate", "i cannot translate", "i'm unable to", "i am unable to",
	"i won't be able to", "i can't provide", "i cannot provide", "i'm not able to",
	"against my guidelines", "content policy",
	"无法协助", "无法提供", "无法翻译", "不能协助", "不能提供", "我不能翻译",
	"お手伝いできません", "翻訳できません", "対応できません",
	"도와드릴 수 없", "번역할 수 없",
}

// refusal reports whether a model's answer is a refusal rather than a
// translation.
func refusal(text string) bool {
	lower := strings.ToLower(text)
	return slices.ContainsFunc(refusals, func(r string) bool { return strings.Contains(lower, r) })
}

// refusedBatch reports whether a model refused a batch: it answered
// none of the cues, or most of them with a refusal, nothing, or the cue
// itself (check).
func refusedBatch(items []*cueItem, answer batchReply, check func(*cueItem, string) string) bool {
	byPosition := answer.byPosition()
	if len(byPosition) == 0 {
		return true
	}
	bad := 0
	for _, it := range items {
		text, ok := byPosition[it.position]
		if !ok || refusal(text) || check(it, text) == untranslated {
			bad++
		}
	}
	return len(items) >= 4 && bad*2 > len(items)
}

// storySoFar is what a batch is told of the story, for context: the
// summary so far, or before there is one what the story is about.
func (tr *translation) storySoFar() []*pluginv1.AiMessage {
	switch {
	case tr.summary != "":
		return []*pluginv1.AiMessage{userMessage("What has happened so far, for context only:\n" + tr.summary)}
	case tr.background != "":
		return []*pluginv1.AiMessage{userMessage("What the story is about, for context only:\n" + tr.background)}
	}
	return nil
}

// batch is items as a batch's JSON.
func (tr *translation) batch(items []*cueItem) []batchItem {
	batch := make([]batchItem, len(items))
	for i, it := range items {
		batch[i] = batchItem{Position: it.position, Line: it.text(tr.s.PreserveLineBreaks)}
	}
	return batch
}

// askBatch asks an AI model for a batch's translations; a malformed
// answer is asked again, as a service unavailable.
func (tr *translation) askBatch(ctx context.Context, c chained, messages []*pluginv1.AiMessage) (batchReply, error) {
	req := pluginv1.CompleteAiRequest_builder{
		System:       proto.String(tr.system(c, tr.values(c), true)),
		Messages:     messages,
		OutputSchema: proto.String(batchSchema),
	}.Build()
	var answer batchReply
	err := tr.r.retry(ctx, tr.s, func(ctx context.Context) error {
		resp, err := tr.r.completeOnce(ctx, tr.record, c.translator, req)
		if err != nil {
			return err
		}
		answer = batchReply{}
		if err := json.Unmarshal([]byte(resp.GetOutputJson()), &answer); err != nil {
			return connect.Errorf(connect.CodeUnavailable, "the model's translations: %v", err).WithCause(err)
		}
		return nil
	})
	return answer, err
}

// byPosition is the translations of an answer by position, those of a
// position given in several parts joined by line breaks.
func (a batchReply) byPosition() map[int]string {
	parts := map[int][]string{}
	for _, t := range a.Translations {
		if strings.TrimSpace(t.Line) != "" {
			parts[t.Position] = append(parts[t.Position], t.Line)
		}
	}
	out := make(map[int]string, len(parts))
	for p, lines := range parts {
		out[p] = strings.Join(lines, "\n")
	}
	return out
}

// retranslate asks an AI model once more for the cues of a batch
// translated wrongly, with the batch and its translations as context and
// why each was wrong; a cue still wrong keeps its text.
func (tr *translation) retranslate(ctx context.Context, c chained, items, wrong []*cueItem, reasons map[*cueItem]string) {
	var context, why []string
	for _, it := range items {
		cl := contextLine{Position: it.position, Line: strings.Join(it.lines, " ")}
		if it.translated != nil && !it.kept {
			cl.Translation = strings.TrimSpace(strings.Join(it.translated, " "))
		}
		context = append(context, marshalJSON(cl))
	}
	for _, it := range wrong {
		why = append(why, fmt.Sprintf("position %d: %s", it.position, reasons[it]))
	}
	messages := tr.storySoFar()
	messages = append(messages,
		userMessage("The lines of this scene, with the translations kept, for context only; do not translate them:\n"+strings.Join(context, "\n")),
		userMessage("The translations of these lines were wrong:\n"+strings.Join(why, "\n")+
			"\nTranslate each of them again, on its own, into "+tr.values(c)["targetLanguage"]+":\n"+marshalJSON(tr.batch(wrong))))
	answer, err := tr.askBatch(ctx, c, messages)
	if err != nil {
		tr.logger.WarnContext(ctx, "subtitle cues translated again", "translator", c.name, "err", err)
	}
	byPosition := answer.byPosition()
	for _, it := range wrong {
		text, ok := byPosition[it.position]
		why := "it was left out"
		if ok {
			why = tr.checkTranslation(it, text, tr.ratio)
		}
		if why == "" {
			tr.finish(it, text)
			continue
		}
		tr.logger.WarnContext(ctx, "subtitle cue kept untranslated", "position", it.position, "line", it.text(false), "translation", text, "why", why)
		it.translated, it.kept = it.lines, true
		tr.record.Kept++
	}
}

// translatePlugin translates cues with a translator plugin.
func (tr *translation) translatePlugin(ctx context.Context, c chained, items []*cueItem) error {
	lines := make([]string, len(items))
	for i, it := range items {
		lines[i] = it.text(tr.s.PreserveLineBreaks)
	}
	var resp *pluginv1.TranslateSubtitleLinesResponse
	err := tr.r.retry(ctx, tr.s, func(ctx context.Context) error {
		var err error
		resp, err = c.plugin.Client.TranslateSubtitleLines(ctx, pluginv1.TranslateSubtitleLinesRequest_builder{
			Translator: proto.String(c.info.GetName()), SourceLanguage: proto.String(c.source),
			TargetLanguage: proto.String(c.target), Lines: lines, Media: tr.media,
		}.Build())
		return err
	})
	if err != nil {
		return err
	}
	if n := len(resp.GetLines()); n != len(items) {
		return fmt.Errorf("%d lines translated instead of %d", n, len(items))
	}
	for i, line := range resp.GetLines() {
		tr.finish(items[i], line)
	}
	if tr.credit == "" {
		tr.credit = cmp.Or(resp.GetCredit(), c.credit)
	}
	return nil
}

func userMessage(text string) *pluginv1.AiMessage {
	return pluginv1.AiMessage_builder{Role: pluginv1.AiRole_AI_ROLE_USER.Enum(), Text: &text}.Build()
}

// complete asks an AI model, retrying as the settings say, and adds what
// it used to a record.
func (r *Runtime) complete(ctx context.Context, s *core.SubtitleTranslationSettings, rec *core.SubtitleTranslationRecord, t *translator, req *pluginv1.CompleteAiRequest) (*pluginv1.CompleteAiResponse, error) {
	var resp *pluginv1.CompleteAiResponse
	err := r.retry(ctx, s, func(ctx context.Context) error {
		var err error
		resp, err = r.completeOnce(ctx, rec, t, req)
		return err
	})
	return resp, err
}

// completeOnce asks an AI model once, and adds what it used to a record.
func (r *Runtime) completeOnce(ctx context.Context, rec *core.SubtitleTranslationRecord, t *translator, req *pluginv1.CompleteAiRequest) (*pluginv1.CompleteAiResponse, error) {
	req.SetProvider(t.provider)
	req.SetModel(t.model)
	resp, err := t.ai.CompleteAi(ctx, req)
	if err != nil {
		return nil, err
	}
	u := resp.GetUsage()
	rec.InputTokens += u.GetInputTokens()
	rec.OutputTokens += u.GetOutputTokens()
	rec.Cost += u.GetCost()
	return resp, nil
}

// retry runs a request to a translator, each attempt bounded by the
// request timeout, until it succeeds, fails for a reason not worth
// retrying, or has been attempted MaxRetries times, waiting RetryDelay
// multiplied by RetryMultiplier after each attempt, as Lingarr's.
// Rate limits and unavailable services are worth retrying.
func (r *Runtime) retry(ctx context.Context, s *core.SubtitleTranslationSettings, do func(context.Context) error) error {
	delay := s.RetryDelay
	for attempt := 1; ; attempt++ {
		actx, cancel := context.WithTimeout(ctx, s.RequestTimeout)
		err := do(actx)
		cancel()
		code := connect.CodeOf(err)
		if err == nil || attempt >= s.MaxRetries || ctx.Err() != nil ||
			code != connect.CodeUnavailable && code != connect.CodeResourceExhausted {
			return err
		}
		r.logger().WarnContext(ctx, "subtitle translation retried", "attempt", attempt, "of", s.MaxRetries, "delay", delay, "err", err)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		delay *= time.Duration(s.RetryMultiplier)
	}
}
