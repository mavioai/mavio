package jav

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestFromFilename(t *testing.T) {
	tests := []struct {
		name  string
		code  Code
		hints Hints
		ok    bool
	}{
		{
			"MKBD-S94-C 作品标题.mkv",
			Code{"MKBD-S94", "MKBDS-094", core.JAVSystemUncensored},
			Hints{Variant: core.Variant{HardSubLanguage: "zh-Hans"}},
			true,
		},
		{
			"SSIS-001-U.mp4",
			Code{"SSIS-001", "SSIS-001", core.JAVSystemCensored},
			Hints{Variant: core.Variant{Uncensored: core.UncensoredCrack}},
			true,
		},
		{"abp762-2.mp4", Code{"ABP-762", "ABP-762", core.JAVSystemCensored}, Hints{Part: "2"}, true},
		{"259LUXU-1004.mp4", Code{"259LUXU-1004", "LUXU-1004", core.JAVSystemAmateur}, Hints{}, true},
		{"092415_001-1pon.mp4", Code{"092415_001", "092415_001", core.JAVSystemUncensored}, Hints{}, true},
		{"FC2-PPV-1234567 特典 gift1.mp4", Code{"FC2-PPV-1234567", "FC2-1234567", core.JAVSystemFC2}, Hints{}, true},
		{"VID_20241015_071039_730.mp4", Code{}, Hints{}, false},
		{"DorcelClub.24.12.02.Christy.White.XXX.1080p.mp4", Code{}, Hints{}, false},
	}
	for _, tt := range tests {
		code, hints, ok := FromFilename(tt.name)
		if code != tt.code || hints != tt.hints || ok != tt.ok {
			t.Errorf("FromFilename(%q) = %+v, %+v, %v, want = %+v, %+v, %v",
				tt.name, code, hints, ok, tt.code, tt.hints, tt.ok)
		}
	}
}

func TestFromReleaseAndProduct(t *testing.T) {
	code, hints, ok := FromRelease("[FHD] SONE-804ch 中文字幕")
	if !ok || code.Display != "SONE-804" || hints.Variant.HardSubLanguage != "zh-Hans" {
		t.Errorf("FromRelease = %+v, %+v, %v, want = SONE-804 with zh-Hans", code, hints, ok)
	}
	for id, want := range map[string]string{"1sdjs00304v": "SDJS-304", "h_1234abc00012": "ABC-012", "IBW-483z": "IBW-483Z"} {
		if got, _ := FromProduct(id); got.Display != want {
			t.Errorf("FromProduct(%q) = %q, want = %q", id, got.Display, want)
		}
	}
	for title, want := range map[string]Hints{
		"SSIS-338-4K-LTX":     {Variant: core.Variant{Uncensored: core.UncensoredCrack}},
		"SSIS-338-C-LTX":      {Variant: core.Variant{HardSubLanguage: "zh-Hans", Uncensored: core.UncensoredCrack}},
		"SSIS-338-AI":         {},
		"SSIS-338-ENGSUB.mp4": {},
		"SSIS-338三上悠亞♀":       {},
	} {
		if code, hints, ok := FromRelease(title); !ok || code.Display != "SSIS-338" || hints != want {
			t.Errorf("FromRelease(%q) = %+v, %+v, %v, want = SSIS-338, %+v", title, code, hints, ok, want)
		}
	}
	if _, _, ok := FromRelease("合集 30 部打包"); ok {
		t.Errorf("FromRelease(合集 30 部打包) found a code, want = none")
	}
	if !MatchesRelease("[FHD] ABC-123", Code{Display: "ABC-123"}) {
		t.Errorf("MatchesRelease = false, want = true")
	}
}

func TestClassifyAndQueryVariants(t *testing.T) {
	luxu, _ := Parse("LUXU-688")
	tests := []struct {
		ev   Evidence
		want core.JAVSystem
	}{
		{Evidence{}, core.JAVSystemCensored},
		{Evidence{Paths: []string{`B:\番号\259LUXU-688.mp4`}}, core.JAVSystemAmateur},
		{Evidence{Paths: []string{`B:\网红\LUXU-688.mp4`}}, core.JAVSystemNone},
		{Evidence{Paths: []string{`B:\LUXUxyz.mp4`}}, core.JAVSystemUnsure},
	}
	for _, tt := range tests {
		if got := Classify(luxu, tt.ev); got != tt.want {
			t.Errorf("Classify(%v) = %q, want = %q", tt.ev, got, tt.want)
		}
	}
	if got, want := QueryVariants(luxu), []string{"LUXU-688", "259LUXU-688"}; !slices.Equal(got, want) {
		t.Errorf("QueryVariants = %v, want = %v", got, want)
	}
}

func TestOrderParts(t *testing.T) {
	files := []PartFile{
		{Name: "TRE-080-2.mp4", Duration: 11255},
		{Name: "TRE-080.mp4", Duration: 9163},
		{Name: "TRE-080-3.mp4", Duration: 8530},
	}
	if got, want := OrderParts(files), []int{1, 0, 2}; !slices.Equal(got, want) {
		t.Errorf("OrderParts = %v, want = %v", got, want)
	}
}
