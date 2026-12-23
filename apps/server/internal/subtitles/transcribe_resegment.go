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
	// resegmentSplitWidth is the display width above which a single
	// word-timed cue is sent to the LLM for semantic splitting (25 CJK
	// characters or 50 Latin characters), preventing awkward mid-word line
	// wraps while never merging separate short dialogue cues together.
	resegmentSplitWidth = 50
	// resegmentMinSimilarity is the minimum normalized rune similarity
	// between the original cue and the LLM's <br>-split output; below this
	// the output is rejected and retried with corrective feedback.
	resegmentMinSimilarity = 0.96
	// resegmentMaxAttempts is the initial attempt plus up to 2 self-repair
	// rounds when the LLM alters text instead of only inserting <br>.
	resegmentMaxAttempts = 3
	// resegmentAlignLookahead bounds how many normalized runes ahead the
	// word-timestamp aligner peeks to tolerate minor 1–4% diffs.
	resegmentAlignLookahead = 4
)

// cleanTimedCues filters out silent-hallucination, made-up, pure-punctuation,
// and (for Japanese) non-linguistic breath/moan cues while preserving
// word-level timestamps on the surviving cues. When skipVAD is true (e.g.
// vocal separation was enabled so the plugin already ran VAD on separated
// vocals), the raw-audio VAD silence drop is skipped so BGM-masked dialogue
// recovered by vocal separation is not discarded.
func cleanTimedCues(cues []timedCue, s voice, audioLang string, skipVAD bool) []timedCue {
	isJA := speech.Base(audioLang) == "ja"
	out := make([]timedCue, 0, len(cues))
	for _, tc := range cues {
		c := tc.Cue
		if !skipVAD {
			heard := s.speakingAbove(c.Start, c.End, cleanThreshold)
			if heard < unheard && heard*unheardShare < c.End-c.Start {
				continue
			}
		}
		if invented(c.Text) {
			continue
		}
		c.Text = strings.TrimSpace(unrepeat(c.Text))
		if plainLetters(c.Text) == "" {
			continue
		}
		if isJA && isJapaneseNonverbal(c.Text) {
			continue
		}
		out = append(out, timedCue{Cue: c, Words: tc.Words})
	}
	return out
}

// resegmentTranscription asks the configured AI model to semantically
// split individual overly long or wide word-timed cues using <br> markers,
// then aligns each resulting line back to exact word timestamps. Separate
// short cues are never merged so rapid multi-speaker dialogue keeps its
// natural turn boundaries. When no AI model is configured, cues lack word
// timestamps, or splitting fails fidelity validation after self-repair
// retries, the original cue is preserved (with splitCues as VAD fallback).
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

	results := make([][]subtitle.Cue, len(cues))
	var todo []int
	for i, tc := range cues {
		if needsSemanticSplit(tc) {
			todo = append(todo, i)
		} else {
			results[i] = []subtitle.Cue{tc.Cue}
		}
	}
	if len(todo) == 0 {
		return plainOut()
	}

	lang := languageName(audio, false)
	limitRule := "at most 12 words per line"
	if isCJKAudio(audio) {
		limitRule = "at most 18 characters per line"
	}
	system := fmt.Sprintf(
		"You split a single long %s speech-to-text subtitle line into 2 or more natural, readable subtitle lines by inserting <br> markers. "+
			"Rules:\n"+
			"1. Keep EVERY word and character strictly identical to the input — do NOT fix, translate, add, or delete any text.\n"+
			"2. Insert <br> ONLY at natural semantic, clause, sentence-ending (?/!/。), or speaker-turn boundaries (%s).\n"+
			"3. Never split inside a word. Output ONLY the text with <br> markers, with no explanations, quotes, or markdown.",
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
		tc := cues[idx]
		g.Go(func() error {
			if gctx.Err() != nil {
				results[idx] = []subtitle.Cue{tc.Cue}
				return nil
			}
			if res, ok := r.resegmentCue(gctx, model, system, tc, &s.Translation); ok {
				results[idx] = res
				mu.Lock()
				resegCnt++
				mu.Unlock()
			} else {
				results[idx] = []subtitle.Cue{tc.Cue}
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
		r.logger().DebugContext(ctx, "semantic re-segmentation", "model", model.name, "split", resegCnt, "of", len(todo), "cues_in", len(cues), "cues_out", len(out))
	}
	return out
}

// needsSemanticSplit reports whether a single word-timed cue is long or
// wide enough to benefit from LLM semantic line splitting.
func needsSemanticSplit(tc timedCue) bool {
	if len(tc.Words) < 2 {
		return false
	}
	return tc.Cue.End-tc.Cue.Start > maxCue || textWidth(tc.Cue.Text) > resegmentSplitWidth
}

func isCJKAudio(audio string) bool {
	switch speech.Base(audio) {
	case "zh", "ja", "ko", "yue":
		return true
	}
	return false
}

func (r *Runtime) resegmentCue(ctx context.Context, model *translator, system string, tc timedCue, ts *core.SubtitleTranslationSettings) ([]subtitle.Cue, bool) {
	origText := strings.TrimSpace(strings.ReplaceAll(tc.Cue.Text, "\n", " "))
	origPlain := []rune(plainLetters(origText))
	if len(origPlain) == 0 || len(tc.Words) < 2 {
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
			r.logger().WarnContext(ctx, "resegment transcription cue", "attempt", attempt+1, "err", err)
			return nil, false
		}
		raw := strings.TrimSpace(cmp.Or(resp.GetText(), resp.GetOutputJson()))
		lines := splitBrLines(raw)
		if len(lines) < 2 {
			messages = append(messages, assistantMessage(raw), userMessage("Your output did not split the line into 2 or more parts. Return the exact input text with <br> markers inserted between clauses."))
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
		tooWide := false
		for _, line := range lines {
			if textWidth(line) > maxCueWidth {
				tooWide = true
				break
			}
		}
		if tooWide {
			messages = append(messages, assistantMessage(raw), userMessage("One of the split lines is still too long. Insert more <br> markers at natural clause boundaries while keeping the text identical."))
			continue
		}
		aligned, ok := alignLinesToWords(lines, tc.Words)
		if ok && len(aligned) >= 2 {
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
