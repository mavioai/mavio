package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

const (
	// proofreadBatch is how many transcribed cues are proofread in one AI
	// request: large enough for dialogue context while keeping responses fast.
	proofreadBatch = 50
	// proofreadContext is how many cues before a batch are included as
	// read-only context.
	proofreadContext = 4
)

// transcribeProofreadSchema asks the AI model to return only the cues that
// have obvious ASR recognition errors, avoiding echoing unchanged lines.
const transcribeProofreadSchema = `{"type":"object","properties":{"fixes":{"type":"array","items":{"type":"object",` +
	`"properties":{"index":{"type":"integer"},"text":{"type":"string"}},"required":["index","text"],` +
	`"additionalProperties":false}}},"required":["fixes"],"additionalProperties":false}`

// transcriptionProofreader returns the first AI model configured among the
// subtitle translation settings, or nil when none is configured.
func (r *Runtime) transcriptionProofreader(ctx context.Context, ts *core.SubtitleTranslationSettings) *translator {
	if r.AI == nil {
		return nil
	}
	for _, name := range slices.Concat([]string{ts.Translator}, ts.FallbackTranslators) {
		rest, ok := strings.CutPrefix(name, aiPrefix)
		if !ok {
			continue
		}
		m, err := r.aiTranslator(ctx, rest)
		if err != nil {
			r.logger().WarnContext(ctx, "transcription proofreader unavailable", "translator", name, "err", err)
			continue
		}
		return m
	}
	return nil
}

// proofreadTranscription asks the configured AI model to fix obvious speech
// recognition mistakes (homophones, misspelled names or domain terms) in
// cues in batches, using the item's title, cast and surrounding lines as
// context. It is best-effort: when no AI model is configured or a batch
// fails, the original cues are kept.
func (r *Runtime) proofreadTranscription(ctx context.Context, t *target, audio string, cues []subtitle.Cue, prog *progress, s *core.SubtitleSettings) []subtitle.Cue {
	if len(cues) == 0 {
		return cues
	}
	model := r.transcriptionProofreader(ctx, &s.Translation)
	if model == nil {
		return cues
	}
	out := slices.Clone(cues)
	lang := languageName(audio, false)
	names := r.castNames(ctx, t, glossaryCast, true)
	system := fmt.Sprintf(
		"You proofread %s speech-to-text subtitles. Fix ONLY obvious ASR recognition mistakes "+
			"(wrong homophones, garbled words, or misspelled names/terms) using the surrounding dialogue context. "+
			"Keep the exact same language (%s), natural spoken tone, and line boundaries; do not translate, "+
			"paraphrase, add, or remove dialogue. Return only the lines that need a fix, using their exact 1-based index.",
		lang, lang,
	)
	if len(names) > 0 {
		system += "\nTitle and cast/character names for reference: " + strings.Join(names, ", ")
	}
	batches := (len(out) + proofreadBatch - 1) / proofreadBatch
	prog.start(&prog.Proofread, model.name)
	prog.set(func() { prog.Proofread.Done, prog.Proofread.Total = 0, batches })

	var rec core.SubtitleTranslationRecord
	revised := 0
	for b := range batches {
		if ctx.Err() != nil {
			break
		}
		lo := b * proofreadBatch
		hi := min(lo+proofreadBatch, len(out))
		var msg strings.Builder
		if lo > 0 {
			ctxLo := max(0, lo-proofreadContext)
			msg.WriteString("Previous context (do not modify):\n")
			for i := ctxLo; i < lo; i++ {
				msg.WriteString(strings.ReplaceAll(out[i].Text, "\n", " "))
				msg.WriteByte('\n')
			}
			msg.WriteByte('\n')
		}
		msg.WriteString("Lines to proofread:\n")
		for i := lo; i < hi; i++ {
			fmt.Fprintf(&msg, "%d: %s\n", i+1, strings.ReplaceAll(out[i].Text, "\n", " "))
		}
		req := pluginv1.CompleteAiRequest_builder{
			System:       proto.String(system),
			Messages:     []*pluginv1.AiMessage{userMessage(msg.String())},
			OutputSchema: proto.String(transcribeProofreadSchema),
		}.Build()
		resp, err := r.complete(ctx, &s.Translation, &rec, model, req)
		if err != nil {
			r.logger().WarnContext(ctx, "proofread transcription batch", "batch", b+1, "of", batches, "err", err)
			prog.set(func() { prog.Proofread.Done = b + 1 })
			continue
		}
		var answer struct {
			Fixes []struct {
				Index int    `json:"index"`
				Text  string `json:"text"`
			} `json:"fixes"`
		}
		raw := cmp.Or(resp.GetOutputJson(), strings.TrimSpace(resp.GetText()))
		if err := json.Unmarshal([]byte(raw), &answer); err != nil {
			r.logger().WarnContext(ctx, "parse transcription proofread batch", "batch", b+1, "err", err)
			prog.set(func() { prog.Proofread.Done = b + 1 })
			continue
		}
		for _, fix := range answer.Fixes {
			idx := fix.Index - 1
			text := strings.TrimSpace(fix.Text)
			if idx < lo || idx >= hi || text == "" || text == strings.ReplaceAll(out[idx].Text, "\n", " ") {
				continue
			}
			out[idx].Text = wrapLine(text)
			revised++
		}
		prog.set(func() { prog.Proofread.Done = b + 1 })
	}
	prog.finish(&prog.Proofread, fmt.Sprintf("%s (%d revised)", model.name, revised))
	r.logger().InfoContext(ctx, "transcription proofread", "item", t.item.ID, "model", model.name, "revised", revised, "cues", len(out))
	return out
}
