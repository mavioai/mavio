package subtitles

import (
	"strings"
	"time"
	"unicode"

	"github.com/mavioai/mavio/libs/subtitle"
)

const (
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
)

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
		heard := s.speaking(c.Start, c.End)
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
	return out
}

// invented reports whether text holds one of madeUp.
func invented(text string) bool {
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

// unrepeat cuts each run of the same runes repeated more than maxRepeats
// times in a row down to maxRepeats, the shortest runs first.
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
	return string(runes)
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
