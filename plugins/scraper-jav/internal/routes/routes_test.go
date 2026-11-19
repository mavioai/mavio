package routes

import (
	"reflect"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestStages(t *testing.T) {
	got := Stages(Chains[core.JAVSystemFC2])
	want := [][]string{{"javdb"}, {"fc2"}, {"fc2cmadb"}, {"fc2ppvdb"}, {"javten"}, {"javarchive"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fc2: got = %v, want = %v", got, want)
	}
	got = Stages(Chains[core.JAVSystemAmateur])
	want = [][]string{{"sougouwiki"}, {"av_neme"}, {"avbase", "javbus", "javdb"}, {"r18dev"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("amateur: got = %v, want = %v", got, want)
	}
}

func TestSettled(t *testing.T) {
	all := map[string]bool{FieldTitle: true, FieldPerformers: true, FieldStudio: true, FieldReleaseDate: true}
	noCast := map[string]bool{FieldTitle: true, FieldStudio: true, FieldReleaseDate: true}
	tests := []struct {
		name  string
		given map[string]bool
		next  []string
		want  bool
	}{
		{"complete", all, Community, true},
		{"missing cast before the indexes", noCast, Community, false},
		{"missing cast before a wiki", noCast, []string{"av_neme"}, false},
		{"nothing", map[string]bool{}, nil, false},
	}
	for _, tc := range tests {
		if got := Settled(Required(core.JAVSystemCensored), tc.given, tc.next); got != tc.want {
			t.Errorf("%s: got = %v, want = %v", tc.name, got, tc.want)
		}
	}
	if !Settled(Required(core.JAVSystemFC2), map[string]bool{FieldTitle: true, FieldPerformers: true, FieldReleaseDate: true}, nil) {
		t.Errorf("fc2 without a maker: got = false, want = true")
	}
}
