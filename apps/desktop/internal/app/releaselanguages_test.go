package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestReleaseLanguageName checks that the languages the server names in
// English are named in the app's language.
func TestReleaseLanguageName(t *testing.T) {
	for _, tc := range []struct {
		locale string
		names  []string
		want   string
	}{
		{"en", []string{"English", "Portuguese (Brazil)", "Unknown"}, "English, Brazilian Portuguese, Unknown"},
		{"zh-Hans", []string{"English", "Japanese", "Original", "Any"}, "英语, 日语, 原始语言, 任意"},
		{"en", []string{"Klingon"}, "Klingon"},
	} {
		var got string
		tt := ui.NewTester(func(c *ui.Context) { got = releaseLanguageList(c, tc.names) }, 100, 100)
		tt.SetLocale(tc.locale)
		tt.Frame()
		if got != tc.want {
			t.Errorf("releaseLanguageList(%s, %q) = %q, want = %q", tc.locale, tc.names, got, tc.want)
		}
	}
}
