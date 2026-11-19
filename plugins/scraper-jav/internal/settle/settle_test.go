package settle

import (
	"reflect"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

var stages = map[string]source.Stage{
	"r18dev": source.StageMirror, "dmm": source.StageOfficial, "javdb": source.StageCommunity,
	"javbus": source.StageCommunity, "avbase": source.StageCommunity, "fc2cmadb": source.StageCommunity,
}

func TestSettle(t *testing.T) {
	s := Settler{Stages: stages, System: core.JAVSystemCensored}
	records := []source.Record{
		{Source: "javbus", Title: "B", Studio: "S1", ReleaseDate: "2021-02-18", Tags: []string{"巨乳"}, Covers: []string{"bus.jpg"}},
		{
			Source: "r18dev", Title: "A", Studio: "S1 NO.1 STYLE", ReleaseDate: "2021-02-19", Tags: []string{"美乳"},
			Performers: []source.Performer{{Name: "葵つかさ", IDs: map[string]string{"dmm": "1"}}}, Covers: []string{"pl.jpg"},
		},
		{
			Source: "javdb", Title: "A2", Studio: "S1", ReleaseDate: "2021-02-19", Tags: []string{"美少女"},
			Performers: []source.Performer{{Name: "葵つかさ", IDs: map[string]string{"javdb": "x"}}, {Name: "男優", Male: true}},
		},
	}
	w := s.Settle(records)
	if w.Title != "A" || w.Studio != "S1 NO.1 STYLE" || w.ReleaseDate != "2021-02-19" {
		t.Errorf("official values: got = %q %q %q, want = A, S1 NO.1 STYLE, 2021-02-19", w.Title, w.Studio, w.ReleaseDate)
	}
	if w.TagsFrom != "javdb" {
		t.Errorf("tags of censored works: got = %s, want = javdb", w.TagsFrom)
	}
	if w.Cover != "pl.jpg" || !reflect.DeepEqual(w.Covers, []string{"pl.jpg", "bus.jpg"}) {
		t.Errorf("covers: got = %v %v, want = pl.jpg first", w.Cover, w.Covers)
	}
	if want := map[string]string{"dmm": "1", "javdb": "x"}; len(w.Performers) != 1 || !reflect.DeepEqual(w.Performers[0].IDs, want) {
		t.Errorf("cast: got = %+v, want = one actress with ids %v", w.Performers, want)
	}
	var conflicts int
	for _, c := range w.Candidates {
		if c.Reason == ReasonConflict {
			conflicts++
		}
	}
	if conflicts != 3 { // the titles B and A2, the studio S1
		t.Errorf("candidates: got = %d (%+v), want = 3", conflicts, w.Candidates)
	}
}

func TestAgreementBeatsOneCommunitySite(t *testing.T) {
	s := Settler{Stages: stages, System: core.JAVSystemUnsure}
	w := s.Settle([]source.Record{
		{Source: "javdb", Studio: "X"},
		{Source: "avbase", Studio: "Y"},
		{Source: "javbus", Studio: "Y"},
	})
	if w.Studio != "Y" {
		t.Errorf("studio: got = %s, want = Y", w.Studio)
	}
}

func TestCastPriority(t *testing.T) {
	s := Settler{Stages: stages, System: core.JAVSystemFC2}
	w := s.Settle([]source.Record{
		{Source: "javdb", Performers: []source.Performer{{Name: "Chisa"}}},
		{Source: "fc2cmadb", Performers: []source.Performer{{Name: "大村阿美香"}}},
	})
	if len(w.Performers) != 1 || w.Performers[0].Name != "大村阿美香" {
		t.Errorf("cast: got = %+v, want = 大村阿美香", w.Performers)
	}
}
