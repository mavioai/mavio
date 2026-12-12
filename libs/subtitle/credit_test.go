package subtitle

import (
	"reflect"
	"testing"
	"time"
)

func TestWithoutCredit(t *testing.T) {
	cue := func(i int, text string) Cue {
		return Cue{Index: i, Start: time.Duration(i) * time.Second, End: time.Duration(i+1) * time.Second, Text: text}
	}
	tests := []struct {
		name       string
		cues, want []Cue
	}{
		{"none", nil, nil},
		{"credited", []Cue{cue(1, CreditPrefix+"DeepSeek # "), cue(2, "Un"), cue(3, "Deux")}, []Cue{{Index: 1, Start: 2 * time.Second, End: 3 * time.Second, Text: "Un"}, {Index: 2, Start: 3 * time.Second, End: 4 * time.Second, Text: "Deux"}}},
		{"credited in a tag", []Cue{cue(1, "<i>"+CreditPrefix+"M #</i>"), cue(2, "Un")}, []Cue{{Index: 1, Start: 2 * time.Second, End: 3 * time.Second, Text: "Un"}}},
		{"not first", []Cue{cue(1, "Un"), cue(2, CreditPrefix+"M # ")}, []Cue{cue(1, "Un"), cue(2, CreditPrefix+"M # ")}},
		{"uncredited", []Cue{cue(1, "# Un #")}, []Cue{cue(1, "# Un #")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WithoutCredit(tt.cues); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("WithoutCredit() = %+v, want = %+v", got, tt.want)
			}
		})
	}
}
