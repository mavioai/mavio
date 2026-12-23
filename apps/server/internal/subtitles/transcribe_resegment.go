package subtitles

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/subtitle"
)

const (
	// resegmentPauseGap starts a new speech paragraph when adjacent cues
	// are separated by more than this silence gap.
	resegmentPauseGap = 1500 * time.Millisecond
	// resegmentMaxParagraphRunes caps the normalized text length of one
	// paragraph sent to the LLM for semantic line breaking.
	resegmentMaxParagraphRunes = 240
	// resegmentMinSimilarity is the minimum normalized rune similarity
	// between the original paragraph and the LLM's <br>-split output; below
	// this the output is rejected and retried with corrective feedback.
	resegmentMinSimilarity = 0.96
	// resegmentMaxAttempts is the initial attempt plus up to 2 self-repair
	// rounds when the LLM alters text instead of only inserting <br>.
	resegmentMaxAttempts = 3
	// resegmentAlignLookahead bounds how many normalized runes ahead the
	// word-timestamp aligner peeks to tolerate minor 1–4% diffs.
	resegmentAlignLookahead = 4
)

// cleanTimedCues filters out silent-hallucination and made-up cues while
// preserving word-level timestamps on the surviving cues.
func cleanTimedCues(cues []timedCue, s voice) []timedCue {
	out := make([]timedCue, 0, len(cues))
	for _, tc := range cues {
		c := tc.Cue
		heard := s.speakingAbove(c.Start, c.End, cleanThreshold)
		if heard < unheard && heard*unheardShare < c.End-c.Start {
			continue
		}
		if invented(c.Text) {
			continue
		}
		c.Text = strings.TrimSpace(unrepeat(c.Text))
		if c.Text != "" {
			out = append(out, timedCue{Cue: c, Words: tc.Words})
		}
	}
	return out
}

// resegmentTranscription groups word-timed cues into natural speech
// paragraphs and asks the configured AI model to insert semantic <br>
// breaks, then aligns each resulting subtitle line back to exact word
// timestamps. When no AI model is configured, cues lack word timestamps,
// or a paragraph fails fidelity validation after self-repair retries, the
// original cues are preserved (and splitCues remains as the VAD fallback).
func (r *Runtime) resegmentTranscription(ctx context.Context, audio string, cues []timedCue, s *core.SubtitleSettings) []subtitle.Cue {
	if len(cues) == 0 {
		return nil
	}
	plainOut := func() []subtitle.Cue {
		out := make([]subtitle.Cue, len(cues))
		for i, tc := range cues {
			out[i] = tc.Cue
		}
		return out
	}
	if s == nil {
		return plainOut()
	}
	model := r.transcriptionProofreader(ctx, &s.Translation)
	if model == nil {
		return plainOut()
	}

	paragraphs := groupTimedParagraphs(cues)
	results := make([][]subtitle.Cue, len(paragraphs))
	var todo []int
	for i, p := range paragraphs {
		if needsResegment(p) {
			todo = append(todo, i)
		} else {
			results[i] = extractCues(p)
		}
	}
	if len(todo) == 0 {
		return plainOut()
	}

	lang := languageName(audio, false)
	cjk := isCJKAudio(audio)
	limitRule := "at most 12 words per line"
	if cjk {
		limitRule = "at most 20 characters per line"
	}
	system := fmt.Sprintf(
		"You split %s speech-to-text transcripts into natural, readable subtitle lines by inserting <br> markers. "+
			"Rules:\n"+
			"1. Keep EVERY word and character strictly identical to the input — do NOT fix, translate, add, or delete any text.\n"+
			"2. Insert <br> ONLY at natural semantic or clause boundaries (%s).\n"+
			"3. Output ONLY the text with <br> markers, with no explanations, quotes, or markdown.",
		lang, limitRule,
	)

	conc := s.Translation.Concurrency
	if conc <= 0 {
		conc = maxTranslationSegments
	}
	conc = min(conc, maxTranslationSegments, len(todo))

	var (
		mu       sync.Mutex
		resegCnt int
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for _, idx := range todo {
		p := paragraphs[idx]
		g.Go(func() error {
			if gctx.Err() != nil {
				results[idx] = extractCues(p)
				return nil
			}
			if res, ok := r.resegmentParagraph(gctx, model, system, p, cjk, &s.Translation); ok {
				results[idx] = res
				mu.Lock()
				resegCnt++
				mu.Unlock()
			} else {
				results[idx] = extractCues(p)
			}
			return nil
		})
	}
	_ = g.Wait()

	var out []subtitle.Cue
	for _, part := range results {
		out = append(out, part...)
	}
	if resegCnt > 0 {
		r.logger().DebugContext(ctx, "semantic re-segmentation", "model", model.name, "paragraphs", resegCnt, "of", len(todo), "cues_in", len(cues), "cues_out", len(out))
	}
	return out
}

// groupTimedParagraphs partitions cues into contiguous word-timed speech
// paragraphs separated by long pauses, length limits, or untimed cues.
func groupTimedParagraphs(cues []timedCue) [][]timedCue {
	var groups [][]timedCue
	var cur []timedCue
	curRunes := 0
	flush := func() {
		if len(cur) > 0 {
			groups = append(groups, cur)
			cur = nil
			curRunes = 0
		}
	}
	for _, tc := range cues {
		if len(tc.Words) == 0 {
			flush()
			groups = append(groups, []timedCue{tc})
			continue
		}
		n := len([]rune(plainLetters(tc.Cue.Text)))
		if len(cur) > 0 {
			gap := tc.Cue.Start - cur[len(cur)-1].Cue.End
			if gap > resegmentPauseGap || curRunes+n > resegmentMaxParagraphRunes {
				flush()
			}
		}
		cur = append(cur, tc)
		curRunes += n
	}
	flush()
	return groups
}

// needsResegment reports whether a word-timed paragraph would benefit from
// semantic line breaking: at least one cue is too long/wide, or the
// paragraph has multiple closely-spaced cues with short fragments.
func needsResegment(p []timedCue) bool {
	if len(p) == 0 || len(p[0].Words) == 0 {
		return false
	}
	for i, tc := range p {
		if tc.Cue.End-tc.Cue.Start > maxCue || textWidth(tc.Cue.Text) > maxCueWidth {
			return true
		}
		if len(p) >= 2 && i > 0 {
			gap := tc.Cue.Start - p[i-1].Cue.End
			if gap < 600*time.Millisecond && (len([]rune(plainLetters(tc.Cue.Text))) < 6 || len([]rune(plainLetters(p[i-1].Cue.Text))) < 6) {
				return true
			}
		}
	}
	return false
}

func extractCues(p []timedCue) []subtitle.Cue {
	out := make([]subtitle.Cue, len(p))
	for i, tc := range p {
		out[i] = tc.Cue
	}
	return out
}

func isCJKAudio(audio string) bool {
	switch speech.Base(audio) {
	case "zh", "ja", "ko", "yue":
		return true
	}
	return false
}

func joinParagraphText(p []timedCue, cjk bool) string {
	sep := " "
	if cjk {
		sep = ""
	}
	parts := make([]string, 0, len(p))
	for _, tc := range p {
		if t := strings.TrimSpace(strings.ReplaceAll(tc.Cue.Text, "\n", " ")); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, sep)
}

func (r *Runtime) resegmentParagraph(ctx context.Context, model *translator, system string, p []timedCue, cjk bool, ts *core.SubtitleTranslationSettings) ([]subtitle.Cue, bool) {
	origText := joinParagraphText(p, cjk)
	origPlain := []rune(plainLetters(origText))
	if len(origPlain) == 0 {
		return nil, false
	}
	var allWords []timedWord
	for _, tc := range p {
		allWords = append(allWords, tc.Words...)
	}
	if len(allWords) == 0 {
		return nil, false
	}

	messages := []*pluginv1.AiMessage{userMessage(origText)}
	var rec core.SubtitleTranslationRecord
	for attempt := range resegmentMaxAttempts {
		req := pluginv1.CompleteAiRequest_builder{
			System:   proto.String(system),
			Messages: messages,
		}.Build()
		resp, err := r.complete(ctx, ts, &rec, model, req)
		if err != nil {
			r.logger().WarnContext(ctx, "resegment transcription paragraph", "attempt", attempt+1, "err", err)
			return nil, false
		}
		raw := strings.TrimSpace(cmp.Or(resp.GetText(), resp.GetOutputJson()))
		lines := splitBrLines(raw)
		if len(lines) == 0 {
			messages = append(messages, assistantMessage(raw), userMessage("Your output was empty. Return the exact input text with <br> markers inserted between subtitle lines."))
			continue
		}
		joinedOut := strings.Join(lines, "")
		outPlain := []rune(plainLetters(joinedOut))
		sim := runeSimilarity(origPlain, outPlain)
		if sim < resegmentMinSimilarity {
			messages = append(messages, assistantMessage(raw), userMessage(fmt.Sprintf(
				"Your output altered the original text (similarity %.1f%%, required >= 96%%). "+
					"Keep every word and character strictly identical to the input and ONLY insert <br>.",
				sim*100,
			)))
			continue
		}
		aligned, ok := alignLinesToWords(lines, allWords)
		if ok && len(aligned) > 0 {
			return aligned, true
		}
		return nil, false
	}
	return nil, false
}

func assistantMessage(text string) *pluginv1.AiMessage {
	return pluginv1.AiMessage_builder{
		Role: pluginv1.AiRole_AI_ROLE_ASSISTANT.Enum(),
		Text: proto.String(text),
	}.Build()
}

// splitBrLines splits an LLM response on <br> (case-insensitive, with
// optional self-closing slash) and trims each non-empty line.
func splitBrLines(s string) []string {
	replacer := strings.NewReplacer("<BR>", "<br>", "<Br>", "<br>", "<br/>", "<br>", "<br />", "<br>", "<BR/>", "<br>", "<BR />", "<br>")
	normalized := replacer.Replace(s)
	var out []string
	for part := range strings.SplitSeq(normalized, "<br>") {
		if line := strings.TrimSpace(strings.ReplaceAll(part, "\n", " ")); line != "" {
			out = append(out, line)
		}
	}
	return out
}

type timedRune struct {
	r     rune
	start time.Duration
	end   time.Duration
}

// alignLinesToWords maps each semantically split line back onto the
// flattened word-level timestamps by matching normalized runes in order.
func alignLinesToWords(lines []string, words []timedWord) ([]subtitle.Cue, bool) {
	var stream []timedRune
	for _, w := range words {
		for _, r := range strings.ToLower(w.Text) {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				stream = append(stream, timedRune{r: r, start: w.Start, end: w.End})
			}
		}
	}
	if len(stream) == 0 {
		return nil, false
	}

	out := make([]subtitle.Cue, 0, len(lines))
	cursor := 0
	for i, line := range lines {
		target := []rune(plainLetters(line))
		if len(target) == 0 {
			continue
		}
		firstIdx, lastIdx := -1, -1
		for _, tr := range target {
			if cursor >= len(stream) {
				break
			}
			// Exact match at cursor or within a tiny lookahead window.
			matched := -1
			limit := min(len(stream), cursor+1+resegmentAlignLookahead)
			for k := cursor; k < limit; k++ {
				if stream[k].r == tr {
					matched = k
					break
				}
			}
			if matched >= 0 {
				if firstIdx < 0 {
					firstIdx = matched
				}
				lastIdx = matched
				cursor = matched + 1
			}
		}
		if firstIdx < 0 || lastIdx < 0 {
			return nil, false
		}
		start, end := stream[firstIdx].start, stream[lastIdx].end
		if i == len(lines)-1 && cursor < len(stream) {
			end = max(end, stream[len(stream)-1].end)
		}
		if len(out) > 0 && start < out[len(out)-1].End {
			start = out[len(out)-1].End
		}
		if end < start {
			end = start
		}
		out = append(out, subtitle.Cue{
			Index: len(out) + 1,
			Start: start,
			End:   end,
			Text:  line,
		})
	}
	return out, len(out) > 0
}
