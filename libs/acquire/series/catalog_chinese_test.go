package series

import (
	"testing"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/release"
)

func TestCatalogChineseTitles(t *testing.T) {
	joy := &Series{Target: acquire.Target{Title: "Joy of Life", Year: 2019}, AlternativeTitles: []string{"慶餘年"}}
	other := &Series{Target: acquire.Target{Title: "Other Show", Year: 2019}}
	c := &Catalog{List: []*Series{other, joy}}
	for _, name := range []string{
		"庆余年 第二季 第05集 2024 1080p WEB-DL H264 AAC-HHWEB",
		"[Joy of Life][庆余年 第二季][第05集][1080p]",
	} {
		p := release.ParseSeriesRelease(name, "")
		if p == nil {
			t.Fatalf("ParseSeriesRelease(%q) = nil", name)
		}
		var got *Series
		for _, title := range append([]string{p.SeriesTitle}, p.SeriesTitleInfo.AllTitles...) {
			if s, err := c.FindByTitle(t.Context(), title); err != nil {
				t.Fatal(err)
			} else if s != nil {
				got = s
				break
			}
		}
		if got != joy {
			t.Errorf("FindByTitle(%q) = %v, want = Joy of Life", name, got)
		}
	}
	if s, _ := c.FindByTitleInexact(t.Context(), "庆余年 S02E05"); s != joy {
		t.Errorf("FindByTitleInexact = %v, want = Joy of Life", s)
	}
}
