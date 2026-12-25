package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestTokenize(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"Prefers the ORIGINAL audio.", []string{"prefers", "the", "original", "audio"}},
		{"喜欢原声", []string{"喜欢", "欢原", "原声"}},
	}
	for _, tc := range tests {
		got := tokenize(tc.in)
		if !slices.Equal(got, tc.want) {
			t.Errorf("tokenize(%q): got = %v, want = %v", tc.in, got, tc.want)
		}
	}
}

func TestRankMemories(t *testing.T) {
	docs := []rankDoc{
		{id: "a", text: "Has a daughter called Mia."},
		{id: "b", text: "Prefers the original audio."},
		{id: "c", text: "Watches anime with the original Japanese audio and English subtitles."},
		{id: "d", text: "不看恐怖片"},
	}
	tests := []struct {
		query string
		want  []string
	}{
		{"original audio", []string{"b", "c"}},
		{"daughter", []string{"a"}},
		{"恐怖", []string{"d"}},
		{"cooking", nil},
	}
	for _, tc := range tests {
		got := rankMemories(tc.query, docs, 10)
		if !slices.Equal(got, tc.want) {
			t.Errorf("rankMemories(%q): got = %v, want = %v", tc.query, got, tc.want)
		}
	}
}

func TestShownMemories(t *testing.T) {
	many := make(map[string]memoryEntry, 200)
	text := strings.Repeat("x", 100)
	for i := range 200 {
		many[fmt.Sprintf("m%d", i)] = memoryEntry{Text: text, Used: int64(i)}
	}
	ids, more := shownMemories(many)
	if !more {
		t.Fatal("more = false, want true")
	}
	if len(ids) == 0 || ids[0] != "m199" {
		t.Fatalf("ids[0] = %v, want m199", ids)
	}
	if len(ids) >= 200 {
		t.Fatalf("len(ids) = %d, want < 200", len(ids))
	}
}
