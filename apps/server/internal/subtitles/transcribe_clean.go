package subtitles

import (
	"strings"
	"time"
	"unicode"

	"github.com/mavioai/mavio/libs/subtitle"
)

const (
	// cleanThreshold is the VAD probability from which a window counts as
	// speech when checking whether a cue was made up over silence: lower
	// than speechThreshold so quiet or BGM-masked speech recovered by the
	// transcriber is kept.
	cleanThreshold = 0.20
	// unheard is how little speech a cue may span before it is taken for
	// one a transcriber made up over silence: less than this, and less
	// than unheardShare of the cue.
	unheard      = 300 * time.Millisecond
	unheardShare = 10
	// maxRepeats is how often a run of the same words in a cue is kept;
	// a transcriber stuck in a loop repeats them far more often.
	maxRepeats = 3
	// longestRepeat is the longest run of runes looked for repeated.
	longestRepeat = 12
	// tailDupGap is the longest gap between a cue and an immediate
	// strict-suffix echo of its ending (such as "ぜひ見てください" followed
	// by "ください") that is collapsed into the first cue.
	tailDupGap = 300 * time.Millisecond
	// fragmentGap is the longest gap across which a tiny grammatical
	// continuation fragment (such as "で" or "ます") is merged with its
	// neighbour.
	fragmentGap = time.Second
	// consecDedupMin is the smallest run of consecutive near-identical cues
	// treated as a stuck Whisper loop and collapsed into one cue.
	consecDedupMin = 3
	// consecDedupGap is the largest silence gap between cues in a stuck
	// consecutive repetition run.
	consecDedupGap = 1500 * time.Millisecond
	// consecDedupSimilarity is the minimum normalized rune similarity for
	// consecutive cues to be considered duplicates in a stuck loop.
	consecDedupSimilarity = 0.85
)

// continuationSuffixes are Japanese grammatical suffixes that cannot stand
// alone as a subtitle cue when split off by a pause or clip boundary.
var continuationSuffixes = map[string]bool{
	"ます": true, "です": true, "した": true, "ない": true, "てる": true, "ている": true,
	"から": true, "けど": true, "けれど": true, "ので": true, "のに": true,
	"て": true, "で": true, "に": true, "を": true, "が": true, "は": true, "の": true, "も": true, "と": true,
}

// leadingParticles are short Japanese particles that belong to the cue
// immediately following them when split off with a short gap.
var leadingParticles = map[string]bool{
	"で": true, "が": true, "は": true, "を": true, "に": true, "と": true, "も": true,
}

// madeUp are what Whisper writes over silence, music or breathing: the
// closing lines and credits of the videos it learned from, as they are
// written without spaces or punctuation and in lower case. A cue holding
// one is left out.
var madeUp = []string{
	"ご視聴ありがとうございました", "ご視聴ありがとうございます", "チャンネル登録", "高評価よろしく",
	"thankyouforwatching", "thanksforwatching", "pleasesubscribe", "likeandsubscribe",
	"subtitlesby", "subtitledby", "captionsby", "transcribedby", "amaraorg",
	"字幕by", "字幕提供", "字幕制作", "字幕志愿者", "字幕志願者", "请不吝点赞", "請不吝點贊", "订阅我的频道", "訂閱我的頻道",
	"明镜与点点栏目", "感谢观看", "感謝觀看",
	"자막제공", "시청해주셔서감사합니다",
}

// cleanCues leaves out of a transcription the cues a transcriber likely
// made up: those over too little speech, as the VAD tells it, and those
// holding Whisper's usual inventions; and cuts a run of the same words
// repeated over and over down to maxRepeats.
func cleanCues(cues []subtitle.Cue, s voice) []subtitle.Cue {
	var out []subtitle.Cue
	for _, c := range cues {
		heard := s.speakingAbove(c.Start, c.End, cleanThreshold)
		if heard < unheard && heard*unheardShare < c.End-c.Start {
			continue
		}
		if invented(c.Text) {
			continue
		}
		c.Text = strings.TrimSpace(unrepeat(c.Text))
		if c.Text != "" {
			out = append(out, c)
		}
	}
	return mergeFragments(out)
}

// plainLetters returns the lowercase letters and digits of text.
func plainLetters(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mergeFragments drops immediate strict-suffix echoes (such as "ぜひ見てください"
// followed by "ください") and merges tiny grammatical continuation fragments
// (such as "で" or "ます") into the adjacent cue when the gap is small.
func mergeFragments(cues []subtitle.Cue) []subtitle.Cue {
	if len(cues) < 2 {
		return cues
	}
	// Pass 1: collapse immediate strict-suffix echoes into the previous cue.
	dedup := make([]subtitle.Cue, 0, len(cues))
	for _, c := range cues {
		if len(dedup) > 0 {
			prev := &dedup[len(dedup)-1]
			cp, pp := plainLetters(c.Text), plainLetters(prev.Text)
			if cp != "" && len(cp) < len(pp) && strings.HasSuffix(pp, cp) && c.Start-prev.End <= tailDupGap {
				prev.End = max(prev.End, c.End)
				continue
			}
		}
		dedup = append(dedup, c)
	}
	// Pass 2: merge tiny continuation fragments with their closer neighbour.
	out := make([]subtitle.Cue, 0, len(dedup))
	for i := 0; i < len(dedup); i++ {
		c := dedup[i]
		cp := plainLetters(c.Text)
		if i+1 < len(dedup) && leadingParticles[cp] {
			next := dedup[i+1]
			gapNext := next.Start - c.End
			gapPrev := fragmentGap + 1
			if len(out) > 0 {
				gapPrev = c.Start - out[len(out)-1].End
			}
			if gapNext <= tailDupGap && gapNext <= gapPrev && next.End-c.Start <= maxCue && textWidth(c.Text+next.Text) <= maxCueWidth {
				dedup[i+1].Start = c.Start
				dedup[i+1].Text = joinFragment(c.Text, next.Text)
				continue
			}
		}
		if len(out) > 0 && continuationSuffixes[cp] {
			prev := &out[len(out)-1]
			if c.Start-prev.End <= fragmentGap && c.End-prev.Start <= maxCue && textWidth(prev.Text+c.Text) <= maxCueWidth {
				prev.End = max(prev.End, c.End)
				prev.Text = joinFragment(prev.Text, c.Text)
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// joinFragment joins two adjacent text fragments, adding a space only when
// both sides are non-CJK scripts.
func joinFragment(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + b
}

// invented reports whether text holds one of madeUp or pathological
// emoji/symbol watermarks that ASR models leak from training subtitles.
func invented(text string) bool {
	if hasWatermarkSymbol(text) {
		return true
	}
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	plain := b.String()
	for _, m := range madeUp {
		if strings.Contains(plain, m) {
			return true
		}
	}
	return false
}

// hasWatermarkSymbol reports whether text contains emoji or decorative
// symbols (★ ☆ ♡ ♥ ♪ ♫ etc.) that never arise from spoken dialogue.
func hasWatermarkSymbol(text string) bool {
	for _, r := range text {
		if (r >= 0x2600 && r <= 0x26FF) || (r >= 0x2702 && r <= 0x27B0) || (r >= 0x1F300 && r <= 0x1FAFF) {
			return true
		}
	}
	return false
}

// unrepeat cuts each run of the same runes repeated more than maxRepeats
// times in a row down to maxRepeats, the shortest runs first, and then
// collapses longer punctuation-separated phrase loops (up to 30 runes).
func unrepeat(text string) string {
	runes := []rune(text)
	for n := 1; n <= longestRepeat; n++ {
		var out []rune
		for i := 0; i < len(runes); {
			k := 1
			for i+(k+1)*n <= len(runes) && equalRunes(runes[i:i+n], runes[i+k*n:i+(k+1)*n]) {
				k++
			}
			if k > maxRepeats && !blank(runes[i:i+n]) && !numeric(runes[i:i+n]) {
				out = append(out, runes[i:i+maxRepeats*n]...)
				i += k * n
				continue
			}
			out = append(out, runes[i])
			i++
		}
		runes = out
	}
	// Longer phrase loops (13–30 runes, e.g. "はい、はい、はい…。" repeated 3+ times).
	for n := longestRepeat + 1; n <= 30 && n*3 <= len(runes); n++ {
		var out []rune
		for i := 0; i < len(runes); {
			k := 1
			for i+(k+1)*n <= len(runes) && equalRunes(runes[i:i+n], runes[i+k*n:i+(k+1)*n]) {
				k++
			}
			if k >= 3 && !blank(runes[i:i+n]) && !numeric(runes[i:i+n]) {
				out = append(out, runes[i:i+n]...)
				i += k * n
				continue
			}
			out = append(out, runes[i])
			i++
		}
		runes = out
	}
	return string(runes)
}

// dedupConsecutiveCues collapses runs of >= consecDedupMin consecutive
// near-identical cues separated by short gaps (Whisper stuck in a
// cross-cue repetition loop) into a single cue.
func dedupConsecutiveCues(cues []subtitle.Cue) []subtitle.Cue {
	if len(cues) < consecDedupMin {
		return cues
	}
	out := make([]subtitle.Cue, 0, len(cues))
	for i := 0; i < len(cues); {
		baseNorm := []rune(plainLetters(cues[i].Text))
		if len(baseNorm) == 0 {
			out = append(out, cues[i])
			i++
			continue
		}
		j := i + 1
		for j < len(cues) {
			if cues[j].Start-cues[j-1].End > consecDedupGap {
				break
			}
			nextNorm := []rune(plainLetters(cues[j].Text))
			if len(nextNorm) == 0 || runeSimilarity(baseNorm, nextNorm) < consecDedupSimilarity {
				break
			}
			j++
		}
		if j-i >= consecDedupMin {
			merged := cues[i]
			merged.End = min(cues[j-1].End, merged.Start+maxCue)
			out = append(out, merged)
			i = j
			continue
		}
		out = append(out, cues[i])
		i++
	}
	return out
}

func equalRunes(a, b []rune) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// numeric reports whether runes hold a digit: numbers repeat digits.
func numeric(runes []rune) bool {
	for _, r := range runes {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// blank reports whether runes are only spaces.
func blank(runes []rune) bool {
	for _, r := range runes {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}
