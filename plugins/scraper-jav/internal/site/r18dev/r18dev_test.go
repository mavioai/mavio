package r18dev

import (
	"maps"
	"testing"

	"github.com/mavioai/mavio/plugins/scraper-jav/internal/replay"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

func TestReplay(t *testing.T) { replay.Run(t, replay.Dir(), New()) }

// TestStudioIDs takes the maker's and the label's DMM IDs from the
// combined JSON, which identify them for following.
func TestStudioIDs(t *testing.T) {
	for _, tc := range []struct {
		name         string
		c            combined
		maker, label map[string]string
	}{
		{"both", combined{MakerID: "3152", LabelID: "3474"}, map[string]string{"dmm_maker": "3152"}, map[string]string{"dmm_label": "3474"}},
		{"none", combined{MakerID: "0"}, nil, nil},
	} {
		var r source.Record
		japanese(&r, &tc.c)
		if !maps.Equal(r.StudioIDs, tc.maker) || !maps.Equal(r.LabelIDs, tc.label) {
			t.Errorf("%s: IDs = %v, %v, want = %v, %v", tc.name, r.StudioIDs, r.LabelIDs, tc.maker, tc.label)
		}
	}
}
