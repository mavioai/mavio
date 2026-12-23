package subtitles

import (
	"slices"
	"strings"
	"unicode"
)

// Japanese non-linguistic / nonverbal lone-line filter inspired by WhisperJAV's
// NonlinguisticUtteranceFilter + NonverbalLineFilter.
//
// Two-layer design to drop pure moaning/breathing/gasp kana lines without
// false-positiving on real dialogue:
//  1. Linguistic evidence check: any Kanji, Latin letter/digit, common
//     particle, verb ending, question marker, or real-word whitelist hit is
//     kept unconditionally.
//  2. Sound-kana / lone-token check: if no linguistic evidence is present and
//     every kana in the line belongs to the sound-effect kana alphabet (or the
//     stripped line is a single nonverbal breath/truncation token), the cue is
//     dropped.

var jaLoneNonverbalTokens = map[string]bool{
	"つ": true, "ふ": true, "ふっ": true, "切": true,
	"は": true, "え": true, "あ": true, "ん": true,
}

var jaMultiParticles = []string{
	"から", "まで", "より", "ほど", "くらい", "ぐらい",
	"だけ", "しか", "ばかり", "なんて", "なんか", "って",
	"では", "には", "とは", "とも", "への", "での",
}

var jaVerbEndings = []string{
	"ます", "ません", "ました", "ましょう",
	"です", "でした", "でしょう",
	"ない", "なかった", "なくて",
	"たい", "たくない", "たがる",
	"ちゃう", "じゃう", "てしまう", "でしまう",
	"てる", "でる", "ている", "でいる",
	"ちゃった", "じゃった",
	"なきゃ", "なくちゃ", "なければ",
	"られる", "させる", "される",
	"だろう", "だった",
	"ておく", "てあげる", "てくれる", "てもらう",
}

var jaQuestionMarkers = []string{
	"の?", "の？", "のか", "ですか", "ますか", "ましたか",
	"だっけ", "っけ", "かな", "かしら",
}

// jaRealWords protects common all-kana words and all-sound-kana real words
// from being mistaken for nonverbal vocalizations.
var jaRealWords = []string{
	"はい", "うん", "いいえ", "ううん", "お願い", "すみません", "すいません",
	"ごめん", "ありがとう", "どうぞ", "こんにちは", "こんばんは", "おはよう",
	"おやすみ", "じゃあ", "バイバイ", "バイ",
	"あれ", "これ", "それ", "どれ", "ここ", "そこ", "あそこ", "どこ",
	"こう", "そう", "どう", "なん", "なに", "だれ", "いつ", "なぜ", "どうして",
	"わたし", "あたし", "あなた", "おまえ", "きみ", "ぼく", "おれ", "あいつ", "こいつ",
	"せんせい", "せんぱい", "おにい", "おねえ",
	"いい", "よい", "わるい", "やばい", "すごい", "かわいい", "きれい",
	"うれしい", "いたい", "あつい", "つめたい", "きもちいい", "ほしい", "こわい",
	"すき", "きらい", "だいじょうぶ", "だめ", "ダメ", "むり", "いや", "やだ",
	"ちょっと", "もっと", "ずっと", "もう", "まだ", "すぐ", "いま", "あと",
	"いじわる", "うそ", "ほんと", "まじ",
	// All-sound-kana real verbs and nouns (false-positive guards):
	"ふる", "ぬる", "ぬぐ", "つぐ", "ふく", "つく", "むく",
	"くぐる", "ふれる", "つれる", "くれる", "ぐれる",
	"ふるえる", "ふくれる", "くずれる", "つぶれる", "うごめく", "くずす", "ふくむ",
	"ちち", "うち", "おく", "こえ", "ふじ", "おふろ", "ふくろ",
	"ちず", "こぶ", "こめ", "おこめ", "くず", "ふち", "つち",
}

var jaSoundKana = func() map[rune]bool {
	const chars = "あぁいぃうぅえぇおぉ" +
		"アァイィウゥエェオォ" +
		"んンっッーゝゞ゛゜" +
		"はひふへほハヒフヘホ" +
		"ちぢつづチヂツヅ" +
		"すずスズ" +
		"くぐこごクグコゴ" +
		"ぺべれめペベレメ" +
		"ぷぱぶばプパブバ" +
		"むぬムヌ" +
		"ろるロル" +
		"じジ" +
		"ゃゅょャュョ"
	m := make(map[rune]bool, len([]rune(chars)))
	for _, r := range chars {
		m[r] = true
	}
	return m
}()

// isJapaneseNonverbal reports whether a Japanese cue is purely non-linguistic
// vocalization (breathing, moaning, gasps) or a single lone nonverbal token
// with no linguistic evidence of real dialogue.
func isJapaneseNonverbal(text string) bool {
	plain := plainLetters(text)
	if plain == "" {
		return true
	}
	if jaLoneNonverbalTokens[plain] {
		return true
	}
	// Layer 1: Linguistic evidence check — keep unconditionally.
	hasKanaChar := false
	for _, r := range plain {
		if unicode.In(r, unicode.Han) {
			return false
		}
		if unicode.In(r, unicode.Hiragana, unicode.Katakana) {
			hasKanaChar = true
			continue
		}
		// Latin letters or digits indicate non-sound content.
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	if !hasKanaChar {
		return false
	}
	for _, w := range jaRealWords {
		if strings.Contains(text, w) || strings.Contains(plain, w) {
			return false
		}
	}
	for _, p := range jaMultiParticles {
		if strings.Contains(plain, p) {
			return false
		}
	}
	for _, v := range jaVerbEndings {
		if strings.Contains(plain, v) {
			return false
		}
	}
	for _, q := range jaQuestionMarkers {
		if strings.Contains(text, q) {
			return false
		}
	}
	// Single-character grammatical particles in multi-character phrases
	// (e.g. "を", "が", "で", "と", "も", "に") are strong dialogue evidence.
	if len([]rune(plain)) >= 3 && slices.ContainsFunc([]rune(plain), func(r rune) bool {
		return strings.ContainsRune("をがでともに", r)
	}) {
		return false
	}
	// Layer 2: Every remaining kana must belong to the sound-kana alphabet.
	for _, r := range plain {
		if !jaSoundKana[r] {
			return false
		}
	}
	return true
}
