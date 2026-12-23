package subtitles

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/proto"

	"github.com/mavioai/mavio/apps/server/internal/speech"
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
	// proofreadMinRatio and proofreadMaxRatio bound how much a proofread fix
	// may shrink or grow a cue's normalized rune length.
	proofreadMinRatio = 0.5
	proofreadMaxRatio = 1.6
	// proofreadMinSimilarity is the minimum normalized edit similarity a
	// proofread fix must retain against the original cue.
	proofreadMinSimilarity = 0.45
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

	conc := s.Translation.Concurrency
	if conc <= 0 {
		conc = maxTranslationSegments
	}
	conc = min(conc, maxTranslationSegments, batches)

	var (
		mu       sync.Mutex
		done     int
		revised  int
		rejected int
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(conc)
	for b := range batches {
		g.Go(func() error {
			if gctx.Err() != nil {
				return nil
			}
			lo := b * proofreadBatch
			hi := min(lo+proofreadBatch, len(cues))
			var msg strings.Builder
			if lo > 0 {
				ctxLo := max(0, lo-proofreadContext)
				msg.WriteString("Previous context (do not modify):\n")
				for i := ctxLo; i < lo; i++ {
					msg.WriteString(strings.ReplaceAll(cues[i].Text, "\n", " "))
					msg.WriteByte('\n')
				}
				msg.WriteByte('\n')
			}
			msg.WriteString("Lines to proofread:\n")
			for i := lo; i < hi; i++ {
				fmt.Fprintf(&msg, "%d: %s\n", i+1, strings.ReplaceAll(cues[i].Text, "\n", " "))
			}
			req := pluginv1.CompleteAiRequest_builder{
				System:       proto.String(system),
				Messages:     []*pluginv1.AiMessage{userMessage(msg.String())},
				OutputSchema: proto.String(transcribeProofreadSchema),
			}.Build()
			var batchRec core.SubtitleTranslationRecord
			resp, err := r.complete(gctx, &s.Translation, &batchRec, model, req)
			if err != nil {
				r.logger().WarnContext(gctx, "proofread transcription batch", "batch", b+1, "of", batches, "err", err)
				mu.Lock()
				done++
				d := done
				mu.Unlock()
				prog.set(func() { prog.Proofread.Done = d })
				return nil
			}
			var answer struct {
				Fixes []struct {
					Index int    `json:"index"`
					Text  string `json:"text"`
				} `json:"fixes"`
			}
			raw := cmp.Or(resp.GetOutputJson(), strings.TrimSpace(resp.GetText()))
			if err := json.Unmarshal([]byte(raw), &answer); err != nil {
				r.logger().WarnContext(gctx, "parse transcription proofread batch", "batch", b+1, "err", err)
				mu.Lock()
				done++
				d := done
				mu.Unlock()
				prog.set(func() { prog.Proofread.Done = d })
				return nil
			}
			batchRevised, batchRejected := 0, 0
			for _, fix := range answer.Fixes {
				idx := fix.Index - 1
				text := strings.TrimSpace(fix.Text)
				if idx < lo || idx >= hi || text == "" {
					continue
				}
				orig := strings.ReplaceAll(cues[idx].Text, "\n", " ")
				if text == orig {
					continue
				}
				if !proofreadFixValid(orig, text, audio) {
					batchRejected++
					continue
				}
				out[idx].Text = wrapLine(text)
				batchRevised++
			}
			mu.Lock()
			done++
			d := done
			revised += batchRevised
			rejected += batchRejected
			mu.Unlock()
			prog.set(func() { prog.Proofread.Done = d })
			return nil
		})
	}
	_ = g.Wait()
	prog.finish(&prog.Proofread, fmt.Sprintf("%s (%d revised)", model.name, revised))
	r.logger().InfoContext(ctx, "transcription proofread", "item", t.item.ID, "model", model.name, "revised", revised, "rejected", rejected, "cues", len(out))
	return out
}

// proofreadFixValid checks that a proofread replacement preserves the cue's
// language, length scale, and textual similarity so an AI hallucination,
// accidental translation, or truncation cannot overwrite good speech.
func proofreadFixValid(orig, fixed, audioLang string) bool {
	origPlain := []rune(plainLetters(orig))
	fixedPlain := []rune(plainLetters(fixed))
	if len(fixedPlain) == 0 {
		return false
	}
	if len(origPlain) == 0 {
		return true
	}
	if !proofreadLanguageConsistent(orig, fixed, audioLang) {
		return false
	}
	origLen, fixedLen := len(origPlain), len(fixedPlain)
	if origLen >= 4 {
		ratio := float64(fixedLen) / float64(origLen)
		if ratio < proofreadMinRatio || ratio > proofreadMaxRatio {
			return false
		}
	} else if fixedLen > max(6, origLen*2) {
		return false
	}
	if max(origLen, fixedLen) >= 5 || (speech.Base(audioLang) != "ja" && max(origLen, fixedLen) >= 4) {
		if runeSimilarity(origPlain, fixedPlain) < proofreadMinSimilarity {
			return false
		}
	}
	return true
}

// proofreadLanguageConsistent rejects fixes that drift into a different
// script or language from the audio (e.g., translating Japanese into English
// or Chinese).
func proofreadLanguageConsistent(orig, fixed, audioLang string) bool {
	audioBase := speech.Base(audioLang)
	if audioBase == "" {
		return true
	}
	fixedLang := subtitle.DetectLanguage(fixed)
	fixedBase := speech.Base(fixedLang)
	if fixedBase != "" && fixedBase != audioBase {
		switch audioBase {
		case "ja":
			// Pure-Kanji Japanese words are classified as "zh" by script
			// detection; allow when the original had no Kana, the fix still
			// keeps Kana, or it is a short word (e.g. "うそ" -> "嘘").
			if fixedBase == "zh" && (!hasKana(orig) || hasKana(fixed) || len([]rune(plainLetters(fixed))) <= 3) {
				return true
			}
			return false
		case "zh", "ko":
			return false
		default:
			// For Latin-script audio, reject clear script jumps (e.g. CJK,
			// Cyrillic, Arabic) while letting edit similarity catch
			// same-script translations on short lines.
			if isNonLatinLanguage(fixedBase) {
				return false
			}
		}
	}
	// Catch very short cross-script translations where DetectLanguage
	// returns "" (e.g. "cat" -> "猫" or "はい" -> "yes").
	switch audioBase {
	case "ja", "zh", "ko":
		if hasCJKOrHangul(orig) && !hasCJKOrHangul(fixed) {
			return false
		}
	default:
		if !hasCJKOrHangul(orig) && hasCJKOrHangul(fixed) {
			return false
		}
	}
	return true
}

func hasKana(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			return true
		}
	}
	return false
}

func hasCJKOrHangul(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return true
		}
	}
	return false
}

func isNonLatinLanguage(base string) bool {
	switch base {
	case "zh", "ja", "ko", "ru", "uk", "bg", "sr", "mk", "kk", "ky", "mn", "ar", "fa", "ur", "he", "hi", "ne", "th", "el", "hy", "ka", "bn", "ta", "te", "ml", "kn", "gu", "pa", "my", "km", "lo", "bo":
		return true
	}
	return false
}

// runeSimilarity returns 1 - levenshtein(a, b) / max(len(a), len(b)) in [0, 1].
func runeSimilarity(a, b []rune) float64 {
	maxLen := max(len(a), len(b))
	if maxLen == 0 {
		return 1
	}
	return 1 - float64(levenshteinRunes(a, b))/float64(maxLen)
}

// levenshteinRunes returns the rune edit distance between a and b.
func levenshteinRunes(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, ra := range a {
		curr[0] = i + 1
		for j, rb := range b {
			cost := 1
			if ra == rb {
				cost = 0
			}
			curr[j+1] = min(curr[j]+1, prev[j+1]+1, prev[j]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
