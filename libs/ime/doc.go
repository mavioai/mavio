// Package ime converts pinyin typed on an on-screen keyboard into Chinese
// candidates: words that cover the whole input, words that cover a prefix of
// it, so that the rest can be typed on, and characters for its first
// syllable. Input may be full pinyin ("yinyishashou"), initials ("yyss", zh,
// ch and sh counting as initials), a mix of both ("yinyss"), and may end in
// an incomplete syllable ("yiny"); an apostrophe separates syllables
// explicitly ("xi'an").
//
// The dictionary is AOSP PinyinIME's (data/NOTICE), embedded and loaded
// once on first use. Callers add phrases of their own, such as the titles of
// a library, which rank above the dictionary's words. The package is pure:
// it depends only on the standard library and does no I/O.
package ime
