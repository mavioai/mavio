// Forced alignment of transcribed text to its speech, as WhisperX does it:
// a CTC model of speech, MMS's forced aligner of 1,130 languages, tells the
// probability of each letter in each 20 milliseconds of the audio, and the most
// likely path through them of a segment's text, romanized, tells when each of
// its words is said.

package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	anyascii "github.com/anyascii/go"
	"golang.org/x/text/unicode/norm"
)

const (
	alignerRepository = "https://huggingface.co/onnx-community/mms-300m-1130-forced-aligner-ONNX/resolve/main/"
	alignerModelFile  = "onnx/model_int8.onnx"
	alignerVocabFile  = "vocab.json"

	alignerRate            = 16000
	alignerPad             = 0.2
	alignerLongest         = 120.0
	alignerShortest        = 0.05
	alignerLeastConfidence = -4.0
	alignerPause           = 1.0
	alignerNegInf          = float32(-1e30)
)

// timedWord is a single aligned word or character unit with its times in seconds.
type timedWord struct {
	start float64
	end   float64
	text  string
}

// timedSegment is something said, with its times in seconds and optional word times.
type timedSegment struct {
	start float64
	end   float64
	text  string
	words []timedWord
}

type alignUnit struct {
	text    string
	letters []int
	joined  bool
	at      int
	hasTime bool
	start   float64
	end     float64
}

func alignBaseLang(lang string) string {
	return strings.Split(strings.ReplaceAll(strings.ToLower(lang), "_", "-"), "-")[0]
}

func plainASCII(text string) string {
	decomposed := norm.NFKD.String(strings.ToLower(text))
	var b strings.Builder
	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isSentenceEnd(r rune) bool {
	switch r {
	case '\u3002', '\uff01', '\uff1f', '!', '?', '\u2026':
		return true
	}
	return false
}

func isKana(r rune) bool {
	return r >= '\u3041' && r <= '\u30ff'
}

func isAttachedKana(r rune) bool {
	switch r {
	case '\u3041', '\u3043', '\u3045', '\u3047', '\u3049',
		'\u3083', '\u3085', '\u3087', '\u308e',
		'\u30a1', '\u30a3', '\u30a5', '\u30a7', '\u30a9',
		'\u30e3', '\u30e5', '\u30e7', '\u30ee', '\u30fc':
		return true
	}
	return false
}

func isUnspacedScript(base string) bool {
	switch base {
	case "th", "lo", "km", "my":
		return true
	}
	return false
}

func splitClusters(word string) []string {
	var out []string
	for _, r := range word {
		if len(out) > 0 && (unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r)) {
			out[len(out)-1] += string(r)
		} else {
			out = append(out, string(r))
		}
	}
	return out
}

func splitMorae(kana string) []string {
	var out []string
	for _, r := range kana {
		if len(out) > 0 && isAttachedKana(r) {
			out[len(out)-1] += string(r)
		} else {
			out = append(out, string(r))
		}
	}
	return out
}

func romanizeUnits(text, language string, vocab map[rune]int) []alignUnit {
	toLetters := func(roman string) []int {
		var out []int
		for _, r := range plainASCII(roman) {
			if idx, ok := vocab[r]; ok {
				out = append(out, idx)
			}
		}
		return out
	}

	base := alignBaseLang(language)
	switch {
	case base == "ja":
		// Split contiguous kana runs into morae and non-kana into individual segments.
		var out []alignUnit
		runes := []rune(text)
		for i := 0; i < len(runes); {
			if unicode.IsSpace(runes[i]) {
				i++
				continue
			}
			if isKana(runes[i]) {
				j := i + 1
				for j < len(runes) && isKana(runes[j]) {
					j++
				}
				for k, m := range splitMorae(string(runes[i:j])) {
					out = append(out, alignUnit{
						text:    m,
						letters: toLetters(anyascii.Transliterate(m)),
						joined:  k > 0,
					})
				}
				i = j
				continue
			}
			j := i + 1
			for j < len(runes) && !isKana(runes[j]) && !unicode.IsSpace(runes[j]) {
				j++
			}
			piece := string(runes[i:j])
			prefixed := len(out) > 0 && (out[len(out)-1].text == "ご" || out[len(out)-1].text == "お")
			out = append(out, alignUnit{
				text:    piece,
				letters: toLetters(anyascii.Transliterate(piece)),
				joined:  prefixed,
			})
			i = j
		}
		return out

	case base == "zh" || base == "yue":
		var out []alignUnit
		for _, r := range text {
			if unicode.IsSpace(r) {
				continue
			}
			s := string(r)
			out = append(out, alignUnit{
				text:    s,
				letters: toLetters(anyascii.Transliterate(s)),
			})
		}
		return out

	case isUnspacedScript(base):
		var out []alignUnit
		for _, w := range strings.Fields(text) {
			for i, c := range splitClusters(w) {
				out = append(out, alignUnit{
					text:    c,
					letters: toLetters(anyascii.Transliterate(c)),
					joined:  i > 0,
				})
			}
		}
		return out

	default:
		fields := strings.Fields(text)
		out := make([]alignUnit, 0, len(fields))
		for _, w := range fields {
			out = append(out, alignUnit{
				text:    w,
				letters: toLetters(anyascii.Transliterate(w)),
			})
		}
		return out
	}
}

// ctcPath computes the most likely CTC path of tokens through emission
// (row-major [frames, vocab] log-probabilities with blank at index 0),
// returning each token's start frame, end frame, and mean confidence.
func ctcPath(emission []float32, frames, vocab int, tokens []int) (first []int, last []int, confidence float64) {
	n := len(tokens)
	states := 2*n + 1
	ext := make([]int, states)
	for i, tok := range tokens {
		ext[2*i+1] = tok
	}
	skip := make([]bool, states)
	for s := 3; s < states; s += 2 {
		skip[s] = ext[s] != ext[s-2]
	}

	score := make([]float32, states)
	nextScore := make([]float32, states)
	for s := range score {
		score[s] = alignerNegInf
	}
	score[0] = emission[0]
	if states > 1 {
		score[1] = emission[ext[1]]
	}

	back := make([]uint8, frames*states)
	for t := 1; t < frames; t++ {
		row := emission[t*vocab : (t+1)*vocab]
		bRow := back[t*states : (t+1)*states]
		for s := range states {
			best := score[s]
			move := uint8(0)
			if s >= 1 && score[s-1] > best {
				best = score[s-1]
				move = 1
			}
			if s >= 2 && skip[s] && score[s-2] > best {
				best = score[s-2]
				move = 2
			}
			nextScore[s] = best + row[ext[s]]
			bRow[s] = move
		}
		score, nextScore = nextScore, score
	}

	s := states - 1
	if states >= 2 && score[states-2] > score[states-1] {
		s = states - 2
	}
	first = make([]int, n)
	last = make([]int, n)
	for i := range n {
		first[i] = -1
		last[i] = -1
	}
	for t := frames - 1; t >= 0; t-- {
		if s%2 == 1 {
			i := s / 2
			first[i] = t
			if last[i] < 0 {
				last[i] = t
			}
		}
		s -= int(back[t*states+s])
	}

	frameMax := make([]float32, frames)
	for t := range frames {
		row := emission[t*vocab : (t+1)*vocab]
		m := row[0]
		for _, v := range row[1:] {
			if v > m {
				m = v
			}
		}
		frameMax[t] = m
	}

	var sumConf float64
	for i := range n {
		bestGap := float32(-math.MaxFloat32)
		for t := first[i]; t <= last[i]; t++ {
			gap := emission[t*vocab+tokens[i]] - frameMax[t]
			if gap > bestGap {
				bestGap = gap
			}
		}
		sumConf += float64(bestGap)
	}
	confidence = sumConf / float64(n)
	return first, last, confidence
}

func trimAlignWords(units []alignUnit) {
	for i := 0; i < len(units); {
		j := i + 1
		for j < len(units) && units[j].joined {
			j++
		}
		cut := i
		hasPrev := false
		var prevEnd float64
		for k := i; k < j; k++ {
			u := units[k]
			if !u.hasTime {
				continue
			}
			if hasPrev && u.start-prevEnd >= alignerPause {
				cut = k
			}
			prevEnd = u.end
			hasPrev = true
		}
		for k := i; k < cut; k++ {
			units[k].hasTime = false
		}
		i = j
	}
}

func splitAlignSentences(text string, units []alignUnit) []timedSegment {
	groups := [][]alignUnit{{}}
	hasPrev := false
	var prevEnd float64
	for _, u := range units {
		cur := groups[len(groups)-1]
		if len(cur) > 0 && !u.joined && u.hasTime && hasPrev && u.start-prevEnd >= alignerPause {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], u)
		if u.hasTime {
			prevEnd = u.end
			hasPrev = true
		}
		trimmed := strings.TrimSpace(u.text)
		if trimmed != "" {
			runes := []rune(trimmed)
			if isSentenceEnd(runes[len(runes)-1]) {
				groups = append(groups, nil)
			}
		}
	}

	var out []timedSegment
	pending := 0
	for _, g := range groups {
		var firstStart, lastEnd float64
		hasStart := false
		for _, u := range g {
			if !u.hasTime {
				continue
			}
			if !hasStart {
				firstStart = u.start
				hasStart = true
			}
			lastEnd = u.end
		}
		if !hasStart {
			continue
		}
		lastU := g[len(g)-1]
		endAt := lastU.at + len(lastU.text)
		if endAt > len(text) {
			endAt = len(text)
		}
		piece := strings.TrimSpace(text[pending:endAt])
		pending = endAt
		if piece != "" {
			var words []timedWord
			for _, u := range g {
				if u.hasTime && strings.TrimSpace(u.text) != "" {
					end := u.end
					if end < u.start {
						end = u.start
					}
					words = append(words, timedWord{start: u.start, end: end, text: u.text})
				}
			}
			if lastEnd < firstStart {
				lastEnd = firstStart
			}
			out = append(out, timedSegment{start: firstStart, end: lastEnd, text: piece, words: words})
		}
	}
	if len(out) > 0 && pending < len(text) {
		if tail := strings.TrimSpace(text[pending:]); tail != "" {
			last := &out[len(out)-1]
			last.text = strings.TrimSpace(last.text + text[pending:])
		}
	}
	return out
}

// forcedAligner runs MMS's ONNX CTC forced aligner on demand.
type forcedAligner struct {
	modelPath string
	vocabPath string
	libDir    string

	mu      sync.Mutex
	sess    *ortSession
	letters map[rune]int
}

func newForcedAligner(folder, libDir string) *forcedAligner {
	return &forcedAligner{
		modelPath: filepath.Join(folder, filepath.Base(alignerModelFile)),
		vocabPath: filepath.Join(folder, alignerVocabFile),
		libDir:    libDir,
	}
}

func (a *forcedAligner) ready() bool {
	if _, err := os.Stat(a.modelPath); err != nil {
		return false
	}
	if _, err := os.Stat(a.vocabPath); err != nil {
		return false
	}
	return findORTLibrary(a.libDir) != ""
}

func (a *forcedAligner) release() {
	a.mu.Lock()
	if a.sess != nil {
		a.sess.close()
		a.sess = nil
	}
	a.mu.Unlock()
}

func (a *forcedAligner) loadLocked() error {
	if a.sess != nil {
		return nil
	}
	rawVocab, err := os.ReadFile(a.vocabPath)
	if err != nil {
		return err
	}
	var vocab map[string]int
	if err := json.Unmarshal(rawVocab, &vocab); err != nil {
		return err
	}
	letters := make(map[rune]int, len(vocab))
	for k, v := range vocab {
		runes := []rune(k)
		if len(runes) == 1 {
			letters[runes[0]] = v
		}
	}
	sess, err := newORTSession(a.modelPath, false, a.libDir)
	if err != nil {
		return err
	}
	a.letters = letters
	a.sess = sess
	return nil
}

func (a *forcedAligner) emissionLocked(audio []float32) ([]float32, int, int, error) {
	var sum float64
	for _, v := range audio {
		sum += float64(v)
	}
	mean := sum / float64(len(audio))
	var varSum float64
	for _, v := range audio {
		d := float64(v) - mean
		varSum += d * d
	}
	invStd := float32(1.0 / math.Sqrt(varSum/float64(len(audio))+1e-7))
	normAudio := make([]float32, len(audio))
	m32 := float32(mean)
	for i, v := range audio {
		normAudio[i] = (v - m32) * invStd
	}
	logits, shape, err := a.sess.runFloat32(normAudio, []int64{1, int64(len(normAudio))})
	if err != nil {
		return nil, 0, 0, err
	}
	if len(shape) != 3 {
		return nil, 0, 0, err
	}
	frames := int(shape[1])
	vocab := int(shape[2])
	// Log-softmax along the last axis.
	for t := range frames {
		row := logits[t*vocab : (t+1)*vocab]
		maxV := row[0]
		for _, v := range row[1:] {
			if v > maxV {
				maxV = v
			}
		}
		var sumExp float64
		for i, v := range row {
			shifted := v - maxV
			row[i] = shifted
			sumExp += math.Exp(float64(shifted))
		}
		logSum := float32(math.Log(sumExp))
		for i := range row {
			row[i] -= logSum
		}
	}
	return logits, frames, vocab, nil
}

func (a *forcedAligner) align(pcm []byte, segments []timedSegment, language string) ([]timedSegment, error) {
	nSamples := len(pcm) / 2
	audio := make([]float32, nSamples)
	for i := range nSamples {
		audio[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:2*i+2]))) / 32768.0
	}
	length := float64(nSamples) / alignerRate

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.loadLocked(); err != nil {
		return nil, err
	}

	var out []timedSegment
	for i, seg := range segments {
		lowest := 0.0
		if i > 0 {
			lowest = segments[i-1].end
		}
		highest := length
		if i+1 < len(segments) {
			highest = segments[i+1].start
		}
		from := max(seg.start-alignerPad, min(lowest, seg.start), 0.0)
		to := min(seg.end+alignerPad, max(highest, seg.end), length)
		aligned, err := a.alignSegmentLocked(audio, from, to, seg, language)
		if err != nil {
			return nil, err
		}
		for _, t := range aligned {
			start := t.start
			if len(out) > 0 && start < out[len(out)-1].end {
				start = out[len(out)-1].end
			}
			end := max(t.end, start)
			words := make([]timedWord, len(t.words))
			for j, w := range t.words {
				ws := max(start, min(w.start, end))
				we := max(ws, min(w.end, end))
				words[j] = timedWord{start: ws, end: we, text: w.text}
			}
			out = append(out, timedSegment{start: start, end: end, text: t.text, words: words})
		}
	}
	return out, nil
}

func (a *forcedAligner) alignSegmentLocked(audio []float32, from, to float64, seg timedSegment, language string) ([]timedSegment, error) {
	if to-from < alignerShortest || to-from > alignerLongest {
		return []timedSegment{seg}, nil
	}
	units := romanizeUnits(seg.text, language, a.letters)
	var tokens []int
	for _, u := range units {
		tokens = append(tokens, u.letters...)
	}
	if len(tokens) == 0 {
		return []timedSegment{seg}, nil
	}
	lo := int(from * alignerRate)
	hi := int(to * alignerRate)
	if hi <= lo || hi > len(audio) {
		return []timedSegment{seg}, nil
	}
	emission, frames, vocab, err := a.emissionLocked(audio[lo:hi])
	if err != nil {
		return nil, err
	}
	repeats := 0
	for i := 1; i < len(tokens); i++ {
		if tokens[i] == tokens[i-1] {
			repeats++
		}
	}
	if frames < len(tokens)+repeats {
		return []timedSegment{seg}, nil
	}
	first, last, conf := ctcPath(emission, frames, vocab, tokens)
	if conf < alignerLeastConfidence {
		return nil, nil
	}
	frameDur := (to - from) / float64(frames)
	tokIdx := 0
	cursor := 0
	for i := range units {
		u := &units[i]
		if pos := strings.Index(seg.text[cursor:], u.text); pos >= 0 {
			u.at = cursor + pos
		} else {
			u.at = cursor
		}
		cursor = u.at + len(u.text)
		if len(u.letters) > 0 {
			n := len(u.letters)
			u.start = from + float64(first[tokIdx])*frameDur
			u.end = from + float64(last[tokIdx+n-1]+1)*frameDur
			u.hasTime = true
			tokIdx += n
		}
	}
	trimAlignWords(units)
	sentences := splitAlignSentences(seg.text, units)
	if len(sentences) == 0 {
		return []timedSegment{seg}, nil
	}
	return sentences, nil
}
