package store

import (
	"strings"
	"testing"
)

func TestPinyinKeys(t *testing.T) {
	tests := []struct {
		names          []string
		full, initials string
	}{
		{[]string{"银翼杀手"}, "|yinyishashou|", "|yyss|"},
		{[]string{"长安"}, "|zhangan|changan|", "|za|ca|"},
		// Three polyphonic characters: every combination of their first two
		// readings, those with fewer secondary readings first.
		{
			[]string{"霸王别姬"},
			"|bawangbieji|powangbieji|bayubieji|bawangbieyi|poyubieji|powangbieyi|bayubieyi|poyubieyi|",
			"|bwbj|pwbj|bybj|bwby|pybj|pwby|byby|pyby|",
		},
		{[]string{"银翼杀手2049"}, "|yinyishashou2049|", "|yyss2049|"},
		{[]string{"X战警：天启"}, "|xzhanjingtianqi|", "|xzjtq|"},
		{[]string{"Ｘ战警"}, "|xzhanjing|", "|xzj|"},
		{[]string{"张国荣"}, "|zhangguorong|", "|zgr|"},
		// Names without Chinese characters have no pinyin keys.
		{[]string{"Blade Runner 2049"}, "", ""},
		// Kana are dropped.
		{[]string{"千と千尋の神隠し"}, "|qianqianxunshenyin|qianqianxinshenyin|", "|qqxsy|"},
		{[]string{""}, "", ""},
		// An item's name and original title.
		{[]string{"Farewell My Concubine", "霸王"}, "|bawang|powang|bayu|poyu|", "|bw|pw|by|py|"},
	}
	for _, tt := range tests {
		full, initials := pinyinKeys(tt.names...)
		if full != tt.full || initials != tt.initials {
			t.Errorf("pinyinKeys(%q) = %q, %q, want = %q, %q", tt.names, full, initials, tt.full, tt.initials)
		}
	}
}

func TestPinyinKeysLimit(t *testing.T) {
	// Many polyphonic characters still give at most maxPinyinVariants
	// variants, the first with every first reading.
	full, initials := pinyinKeys("长长长长长长长长长长")
	variants := strings.Split(strings.Trim(full, pinyinSep), pinyinSep)
	if len(variants) != maxPinyinVariants || variants[0] != strings.Repeat("zhang", 10) {
		t.Errorf("full = %q, want %d variants starting with all first readings", full, maxPinyinVariants)
	}
	if n := len(strings.Split(strings.Trim(initials, pinyinSep), pinyinSep)); n > maxPinyinVariants {
		t.Errorf("initials = %q, want at most %d variants", initials, maxPinyinVariants)
	}
}

func TestPinyinTerm(t *testing.T) {
	for in, want := range map[string]string{
		"yyss":        "yyss",
		"Ba Wang Bie": "bawangbie",
		"BR2049":      "br2049",
		"2049":        "",
		"银翼":          "",
		"spider-man":  "",
		"ＹＹＳＳ":        "yyss",
	} {
		if got := pinyinTerm(in); got != want {
			t.Errorf("pinyinTerm(%q) = %q, want = %q", in, got, want)
		}
	}
}
