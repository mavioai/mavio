package organize

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/jav"
)

func TestJAVNames(t *testing.T) {
	n := DefaultNaming()
	j := JAV{Code: "SSIS-001", Title: "Title: one", Maker: "エスワン ナンバーワンスタイル", ReleaseDate: time.Date(2021, 2, 19, 0, 0, 0, 0, time.UTC)}
	if got, want := JAVFolder(n, DefaultJAVFolderFormat, j), "エスワン ナンバーワンスタイル/SSIS-001"; got != want {
		t.Errorf("folder: got = %q, want = %q", got, want)
	}
	if got, want := JAVFolder(n, DefaultJAVFolderFormat, JAV{Code: "FC2-PPV-1234567"}), "FC2-PPV-1234567"; got != want {
		t.Errorf("folder without a maker: got = %q, want = %q", got, want)
	}
	if got, want := JAVFolder(n, "{Release Year}/{Code} {Title}", j), "2021/SSIS-001 Title - one"; got != want {
		t.Errorf("folder with a title: got = %q, want = %q", got, want)
	}
	tests := []struct {
		f    JAVFile
		want string
	}{
		{JAVFile{}, "SSIS-001"},
		{JAVFile{Variant: core.Variant{HardSubLanguage: "zh-Hans"}}, "SSIS-001-C"},
		{JAVFile{Variant: core.Variant{Uncensored: core.UncensoredLeak}}, "SSIS-001-leak"},
		{JAVFile{Variant: core.Variant{HardSubLanguage: "zh-Hans", Uncensored: core.UncensoredLeak}}, "SSIS-001-C-leak"},
		{JAVFile{Variant: core.Variant{Uncensored: core.UncensoredCrack}}, "SSIS-001-U"},
		{JAVFile{Part: 2}, "SSIS-001-cd2"},
	}
	for _, tt := range tests {
		got := JAVFileName(n, DefaultJAVFileFormat, j, tt.f)
		if got != tt.want {
			t.Errorf("%+v: got = %q, want = %q", tt.f, got, tt.want)
		}
		c, h, ok := jav.FromFilename(got + ".mp4")
		if !ok || c.Display != j.Code || h.Variant.Uncensored != tt.f.Variant.Uncensored || h.Variant.HardSubLanguage != tt.f.Variant.HardSubLanguage {
			t.Errorf("%q read back: got = %v %+v, want = %s %+v", got, c.Display, h.Variant, j.Code, tt.f.Variant)
		}
	}
}
