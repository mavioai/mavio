package subtitles

import (
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/mavioai/mavio/apps/server/internal/speech"
	"github.com/mavioai/mavio/libs/media/vad"
	"github.com/mavioai/mavio/libs/subtitle"
)

// speechWindow is the length of the audio each probability of speech is
// of.
const speechWindow = time.Duration(vad.WindowSize) * time.Second / vad.SampleRate

const (
	// speechThreshold is the probability from which a window holds speech.
	speechThreshold = 0.5
	// cutSearch is how far before the longest segment a transcription is
	// sent in the audio is searched for a pause to cut it at.
	cutSearch = 30 * time.Second
	// minCleanCutPause is the shortest silence pause considered safe for a
	// zero-overlap segment cut. When no pause this long exists inside
	// cutSearch (continuous speech or music), adjacent segments overlap by
	// chunkOverlap and are stitched by text alignment.
	minCleanCutPause = 500 * time.Millisecond
	// chunkOverlap is how much audio two adjacent segments share when a
	// forced cut had to be placed inside continuous speech.
	chunkOverlap = 8 * time.Second
	// maxCue is the longest a transcribed cue is left. Transcribers time
	// what is said a sentence at a time, so that only a long sentence, or
	// one a transcriber did not time, is split: its text is shared by
	// guess.
	maxCue = 10 * time.Second
	// maxCueWidth is the widest a transcribed cue is left, a wide
	// character such as a Chinese or Japanese one counting 2: two lines
	// of 42 Latin characters, or about two of 20 Japanese ones.
	maxCueWidth = 84
	// minCueSplit is the shortest pause a cue is split at.
	minCueSplit = 200 * time.Millisecond
	// minCuePart is the shortest part a cue is split into.
	minCuePart = time.Second
	// snapRunes is how far from where its share of the speech ends the
	// text of a part may end to end at a better break.
	snapRunes = 6
	// scriptRunes is how far a part's text may end where hiragana gives
	// way to kanji or katakana rather than where its share ends.
	scriptRunes = 2
)

// speech is the probability of speech of each speechWindow of audio, as
// the VAD tells it; the audio past it is taken for silence.
type voice []float32

// silent reports whether window i holds no speech.
func (s voice) silent(i int) bool { return i < 0 || i >= len(s) || s[i] < speechThreshold }

// window returns the window t is in.
func window(t time.Duration) int { return int(t / speechWindow) }

// pause is a span of the audio without speech.
type pause struct{ start, end time.Duration }

// pauses returns the pauses within [from, to) at least min long, cut to
// that span.
func (s voice) pauses(from, to, minLength time.Duration) []pause {
	var out []pause
	first := -1
	for i := window(from); ; i++ {
		t := time.Duration(i) * speechWindow
		if t < to && s.silent(i) {
			if first < 0 {
				first = i
			}
			continue
		}
		if first >= 0 {
			p := pause{max(from, time.Duration(first)*speechWindow), min(to, t)}
			if p.end-p.start >= minLength && p.end > p.start {
				out = append(out, p)
			}
			first = -1
		}
		if t >= to {
			return out
		}
	}
}

// speaking returns how much of [from, to) holds speech at or above
// speechThreshold.
func (s voice) speaking(from, to time.Duration) time.Duration {
	return s.speakingAbove(from, to, speechThreshold)
}

// speakingAbove returns how much of [from, to) holds speech at or above
// threshold.
func (s voice) speakingAbove(from, to time.Duration, threshold float32) time.Duration {
	var d time.Duration
	for i := window(from); time.Duration(i)*speechWindow < to; i++ {
		if i >= 0 && i < len(s) && s[i] >= threshold {
			d += speechWindow
		}
	}
	return d
}

// segmentStarts returns where the segments of audio of a length, each at
// most maxLength long, that a transcription is sent start, as nextCut
// cuts them.
func segmentStarts(s voice, length, maxLength time.Duration) []time.Duration {
	starts := []time.Duration{0}
	for start := time.Duration(0); length-start > maxLength; {
		start = nextCut(s, start, maxLength)
		starts = append(starts, start)
	}
	return starts
}

// nextCut returns where the segment of audio from start, at most
// maxLength long, ends: at the whole second in the longest pause of the
// cutSearch before it reaches maxLength, so that no sentence is cut in
// two, else the whole second least likely to hold speech there.
func nextCut(s voice, start, maxLength time.Duration) time.Duration {
	end, _ := nextSegmentCut(s, start, maxLength)
	return end
}

// nextSegmentCut returns where the segment of audio from start ends and
// where the following segment starts. When a clean silence pause of at
// least minCleanCutPause exists within cutSearch, nextStart equals end
// (zero overlap). Otherwise, the forced cut overlaps by chunkOverlap so
// words straddling the boundary are heard intact and merged cleanly.
func nextSegmentCut(s voice, start, maxLength time.Duration) (end, nextStart time.Duration) {
	to := (start + maxLength).Truncate(time.Second)
	from := max(start+time.Second, to-cutSearch)
	cut, longest, quietest := to, time.Duration(-1), float32(math.MaxFloat32)
	for t := to; t >= from; t -= time.Second {
		p, q := s.pauseAround(t), s.probability(window(t))
		if p > longest || (p == 0 && longest == 0 && q < quietest) {
			cut, longest, quietest = t, p, q
		}
	}
	if longest >= minCleanCutPause {
		return cut, cut
	}
	return cut, max(start+time.Second, cut-chunkOverlap)
}

// densest returns where up to n spans of audio of a length, each span
// long and none overlapping another, hold the most speech, at whole
// seconds, the most first; those holding less than least are left out.
func densest(s voice, length, span time.Duration, n int, least time.Duration) []time.Duration {
	seconds := int(length / time.Second)
	width := max(int(span/time.Second), 1)
	perSecond := make([]time.Duration, seconds)
	for k := range perSecond {
		perSecond[k] = s.speaking(time.Duration(k)*time.Second, time.Duration(k+1)*time.Second)
	}
	sums := make([]time.Duration, max(seconds-width+1, 1))
	for k := range sums {
		for j := k; j < min(k+width, seconds); j++ {
			sums[k] += perSecond[j]
		}
	}
	var out []time.Duration
	taken := make([]bool, len(sums))
	for len(out) < n {
		best := -1
		for k, sum := range sums {
			if !taken[k] && sum >= least && (best < 0 || sum > sums[best]) {
				best = k
			}
		}
		if best < 0 {
			break
		}
		out = append(out, time.Duration(best)*time.Second)
		for k := max(best-width+1, 0); k < min(best+width, len(taken)); k++ {
			taken[k] = true
		}
	}
	return out
}

// probability returns the probability of speech of window i.
func (s voice) probability(i int) float32 {
	if i < 0 || i >= len(s) {
		return 0
	}
	return s[i]
}

// pauseAround returns the length of the pause t is in, 0 when t is in
// speech.
func (s voice) pauseAround(t time.Duration) time.Duration {
	i := window(t)
	if !s.silent(i) {
		return 0
	}
	first, last := i, i
	for first > 0 && s.silent(first-1) {
		first--
	}
	for last < len(s) && s.silent(last+1) {
		last++
	}
	return time.Duration(last-first+1) * speechWindow
}

// splitCue splits a transcribed cue too long or too wide at the pauses in
// its speech, the longest first, giving each part of its text the share
// of the speech it spans, ended at a punctuation mark or a space near
// where that share ends, else right by it where Japanese hiragana gives
// way to kanji or katakana, else there. A cue
// without such pauses is left whole.
func splitCue(c subtitle.Cue, s voice) []subtitle.Cue {
	width := textWidth(c.Text)
	total := s.speaking(c.Start, c.End)
	if total <= 0 {
		return []subtitle.Cue{c}
	}
	var parts []pause // the spans of the parts, in order
	var split func(p pause)
	split = func(p pause) {
		share := width * int(s.speaking(p.start, p.end)) / int(total)
		if p.end-p.start <= maxCue && share <= maxCueWidth {
			parts = append(parts, p)
			return
		}
		var best pause
		for _, q := range s.pauses(p.start+minCuePart, p.end-minCuePart, minCueSplit) {
			if q.end-q.start > best.end-best.start {
				best = q
			}
		}
		if best.end <= best.start {
			parts = append(parts, p)
			return
		}
		split(pause{p.start, best.start})
		split(pause{best.end, p.end})
	}
	split(pause{c.Start, c.End})
	if len(parts) < 2 {
		return []subtitle.Cue{c}
	}
	runes := []rune(c.Text)
	var out []subtitle.Cue
	var spoken time.Duration
	from := 0
	for k, p := range parts {
		spoken += s.speaking(p.start, p.end)
		to := len(runes)
		if k < len(parts)-1 {
			to = snapBreak(runes, int(math.Round(float64(len(runes))*float64(spoken)/float64(total))), from+1)
		}
		text := strings.TrimSpace(string(runes[from:to]))
		if text == "" {
			// Its share of the text went to its neighbours: it joins the
			// part before.
			if n := len(out); n > 0 {
				out[n-1].End = p.end
			}
			continue
		}
		out = append(out, subtitle.Cue{Start: p.start, End: p.end, Text: text})
		from = to
	}
	if len(out) > 0 {
		out[0].Start = c.Start
		out[len(out)-1].End = c.End
	}
	return out
}

// snapBreak returns the break of runes nearest to i, at least lowest,
// among the best within snapRunes of it.
func snapBreak(runes []rune, i, lowest int) int {
	i = min(max(i, lowest), len(runes))
	best, bestScore := i, -1
	for d := 0; d <= snapRunes; d++ {
		for _, j := range []int{i - d, i + d} {
			if j < lowest || j > len(runes) {
				continue
			}
			score := breakScore(runes, j)
			if score < 3 && d > scriptRunes {
				// Hiragana giving way to kanji or katakana is a weak
				// sign of a break, heeded only near where the share ends.
				score = 0
			}
			if score > bestScore {
				best, bestScore = j, score
			}
		}
	}
	return best
}

// breakScore tells how good a break of a line is before runes[j].
func breakScore(runes []rune, j int) int {
	if j <= 0 || j >= len(runes) {
		return 4
	}
	a, b := runes[j-1], runes[j]
	switch {
	case unicode.IsPunct(a):
		return 4
	case unicode.IsSpace(b):
		return 3
	case unicode.Is(unicode.Hiragana, a) && (unicode.Is(unicode.Han, b) || unicode.Is(unicode.Katakana, b)):
		return 2
	}
	return 0
}

// textWidth returns the width of text, a wide character counting 2.
func textWidth(text string) int {
	w := 0
	for _, r := range text {
		w++
		if r >= 0x1100 && (unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || (r >= 0xFF00 && r <= 0xFF60) || (r >= 0x3000 && r <= 0x303F)) {
			w++
		}
	}
	return w
}

// splitCues splits the cues too long or too wide of a transcription, see
// splitCue.
func splitCues(cues []subtitle.Cue, s voice) []subtitle.Cue {
	var out []subtitle.Cue
	for _, c := range cues {
		if c.End-c.Start <= maxCue && textWidth(c.Text) <= maxCueWidth {
			out = append(out, c)
			continue
		}
		out = append(out, splitCue(c, s)...)
	}
	for i := range out {
		out[i].Index = i + 1
	}
	return out
}

const (
	// tidyThreshold is the probability from which a window holds speech
	// a cue's timing is fitted to: lower than speechThreshold, so that
	// quiet speech keeps its cue.
	tidyThreshold = 0.25
	// leadIn and leadOut are how long a cue shows before the speech it
	// is of starts and after it ends.
	leadIn  = 200 * time.Millisecond
	leadOut = 400 * time.Millisecond
	// minShow and maxShow bound how long a cue shows at least, as long
	// as it can be read: perWidth for each unit of its width.
	minShow  = time.Second
	maxShow  = 3 * time.Second
	perWidth = 40 * time.Millisecond
	// lineWidth is the widest a line of a transcribed cue is left.
	lineWidth = maxCueWidth / 2
)

// speechBounds returns where the speech within [from, to) starts and
// ends, as windows of at least tidyThreshold tell; false without any.
func (s voice) speechBounds(from, to time.Duration) (time.Duration, time.Duration, bool) {
	first, last := -1, -1
	for i := window(from); time.Duration(i)*speechWindow < to; i++ {
		if i >= 0 && i < len(s) && s[i] >= tidyThreshold {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return 0, 0, false
	}
	return max(from, time.Duration(first)*speechWindow), min(to, time.Duration(last+1)*speechWindow), true
}

// tidyCues fits the cues of a transcription to the speech they are of,
// as transcribers time a cue until the next starts: each starts leadIn
// before its speech and ends leadOut after it, within its own times, and
// shows long enough to be read. A cue wider than a line is broken into
// two at the best break near its middle.
func tidyCues(cues []subtitle.Cue, s voice) []subtitle.Cue {
	out := make([]subtitle.Cue, len(cues))
	for i, c := range cues {
		if from, to, ok := s.speechBounds(c.Start, c.End); ok {
			show := showFor(c.Text)
			start, end := max(c.Start, from-leadIn), min(c.End, to+leadOut)
			if end-start < show {
				end = min(c.End, start+show)
				start = max(c.Start, end-show)
			}
			c.Start, c.End = start, end
		}
		c.Text = wrapLine(c.Text)
		out[i] = c
	}
	spreadShort(out)
	return out
}

// runGap is the most time between cues that follow each other closely.
const runGap = 100 * time.Millisecond

// showFor is how long a cue's text is shown to be read.
func showFor(text string) time.Duration {
	return min(max(time.Duration(textWidth(text))*perWidth, minShow), maxShow)
}

// spreadShort gives a run of cues following each other closely, among
// them one too short to be read — Whisper times sentences said quickly a
// few hundredths of a second apart — the time of the run and of the
// silence after it, up to what they need, shared by what each needs.
func spreadShort(cues []subtitle.Cue) {
	for i := 0; i < len(cues); {
		j := i + 1
		for j < len(cues) && cues[j].Start-cues[j-1].End < runGap {
			j++
		}
		run := cues[i:j]
		i = j
		need, short := time.Duration(0), false
		for _, c := range run {
			show := showFor(c.Text)
			need += show
			short = short || c.End-c.Start < show
		}
		if !short {
			continue
		}
		start, end := run[0].Start, run[len(run)-1].End
		limit := start + need
		if j < len(cues) {
			limit = min(limit, cues[j].Start)
		}
		end = max(end, limit)
		at, total := start, float64(end-start)
		for k := range run {
			d := time.Duration(total * float64(showFor(run[k].Text)) / float64(need))
			run[k].Start, run[k].End = at, at+d
			at += d
		}
		run[len(run)-1].End = end
	}
}

// wrapLine breaks a line wider than lineWidth into two at the best break
// near its middle; text with lines of its own is left as it is.
func wrapLine(text string) string {
	width := textWidth(text)
	if width <= lineWidth || strings.Contains(text, "\n") {
		return text
	}
	runes := []rune(text)
	middle, w := 0, 0
	for i, r := range runes {
		w += textWidth(string(r))
		if 2*w >= width {
			middle = i + 1
			break
		}
	}
	j := snapBreak(runes, middle, 1)
	if j <= 0 || j >= len(runes) {
		return text
	}
	a, b := strings.TrimSpace(string(runes[:j])), strings.TrimSpace(string(runes[j:]))
	if a == "" || b == "" {
		return text
	}
	return a + "\n" + b
}

const (
	// cpsMaxDuration is the duration above which a cue is treated as a
	// duration hallucination whose start was smeared backwards.
	cpsMaxDuration = 12 * time.Second
	// cpsRefDuration caps the duration term in the slow-CPS check so
	// legitimate slow delivery of longer sentences is not retimed while
	// tiny text smeared across a long span still is (WhisperJAV v1.9.0).
	cpsRefDuration = 5 * time.Second
	// cpsMinSafeCJK and cpsMinSafeLatin are the minimum safe characters per
	// second below which a cue's start is pulled in toward its end.
	cpsMinSafeCJK   = 1.0
	cpsMinSafeLatin = 2.0
	// cpsIdealCJK and cpsIdealLatin are the reading speeds used to compute
	// the expected duration when pulling an anomalous start forward.
	cpsIdealCJK   = 4.0
	cpsIdealLatin = 12.0
)

// retimeAnomalousStarts fixes cues whose start timestamp was smeared
// backwards over silence or breathing while their end timestamp stayed
// accurate (WhisperJAV CpsStartRetimer). It keeps End fixed and only ever
// moves Start later, so it never introduces new overlaps with previous cues.
func retimeAnomalousStarts(cues []subtitle.Cue, audioLang string) []subtitle.Cue {
	cjk := false
	switch speech.Base(audioLang) {
	case "zh", "ja", "ko", "yue":
		cjk = true
	}
	minSafe, idealCPS := cpsMinSafeLatin, cpsIdealLatin
	if cjk {
		minSafe, idealCPS = cpsMinSafeCJK, cpsIdealCJK
	}
	for i := range cues {
		dur := cues[i].End - cues[i].Start
		if dur <= 0 {
			continue
		}
		textLen := len([]rune(strings.TrimSpace(strings.ReplaceAll(cues[i].Text, "\n", ""))))
		if textLen == 0 {
			continue
		}
		durS := dur.Seconds()
		refS := min(durS, cpsRefDuration.Seconds())
		anomalous := dur > cpsMaxDuration || float64(textLen) < minSafe*refS
		if !anomalous {
			continue
		}
		ideal := time.Duration(float64(textLen) / idealCPS * float64(time.Second))
		ideal = min(max(ideal, minShow), cpsMaxDuration)
		if newStart := cues[i].End - ideal; newStart > cues[i].Start {
			cues[i].Start = newStart
		}
	}
	return cues
}
