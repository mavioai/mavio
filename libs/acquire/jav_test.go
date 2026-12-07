package acquire

import (
	"context"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/release"
)

func TestDecideJAV(t *testing.T) {
	e, _ := newTestEnv()
	engine := &Engine{Env: e, Specs: []Spec{&rkSpec{name: "pass"}}}
	want := &Target{ID: tid(1), Kind: release.Movie, Title: "SSIS-001", OriginalLanguage: release.Japanese}
	var keys []string
	find := func(_ context.Context, key string, _ *Release, _ *Search) (*Target, *Item, error) {
		keys = append(keys, key)
		if key == "SSIS-001" {
			return want, &Item{ID: want.ID, Monitored: true}, nil
		}
		return nil, nil, nil
	}
	tests := []struct {
		title   string
		search  bool
		left    bool
		reason  Reason
		variant core.Variant
	}{
		{title: "SSIS-001 1080p", reason: ""},
		{title: "[ThZu.Cc]ssis001-C.mp4", variant: core.Variant{HardSubLanguage: "zh-Hans"}},
		{title: "SSIS-002 1080p", reason: ReasonUnknownTarget},
		{title: "SSIS-001 trailer", reason: ReasonSample},
		{title: "SSIS-001 + SSIS-002 合集", reason: ReasonCompilation},
		{title: "Trolls.2016.720p.WEB-DL", left: true},
		{title: "Trolls.2016.720p.WEB-DL", search: true, reason: ReasonUnableToParse},
	}
	for _, tt := range tests {
		var s *Search
		if tt.search {
			s = &Search{TargetID: want.ID}
		}
		got := engine.DecideJAV(context.Background(), []*Release{{Title: tt.title}}, s, false, find)
		if tt.left {
			if len(got) != 0 {
				t.Errorf("%q: got = %d decisions, want = none", tt.title, len(got))
			}
			continue
		}
		if len(got) != 1 {
			t.Fatalf("%q: got = %d decisions, want = 1", tt.title, len(got))
		}
		d := got[0]
		var reason Reason
		if len(d.Rejections) > 0 {
			reason = d.Rejections[0].Reason
		}
		if reason != tt.reason {
			t.Errorf("%q: reason got = %q, want = %q", tt.title, reason, tt.reason)
		}
		if d.Candidate.Variant != tt.variant {
			t.Errorf("%q: variant got = %+v, want = %+v", tt.title, d.Candidate.Variant, tt.variant)
		}
		if tt.reason == "" && !slices.Equal(d.Candidate.Languages, []release.Language{release.Japanese}) {
			t.Errorf("%q: languages got = %v, want = [Japanese]", tt.title, d.Candidate.Languages)
		}
	}
	// An extension alone gives no quality; a resolution in the name does.
	for title, want := range map[string]release.Quality{
		"SSIS-001C.mp4": release.Unknown, "SSIS-001-4K-LTX": release.Unknown, "SSIS-001 1080p.mp4": release.ParseQuality("x 1080p.mp4", release.Movie).Quality,
	} {
		if got := engine.DecideJAV(context.Background(), []*Release{{Title: title}}, nil, false, find); len(got) != 1 || got[0].Candidate.Quality.Quality != want {
			t.Errorf("%q: quality got = %v, want = %v", title, got[0].Candidate.Quality.Quality, want)
		}
	}
	if !slices.Contains(keys, "SSIS-001") {
		t.Errorf("keys found by: got = %v, want SSIS-001 among them", keys)
	}
}
