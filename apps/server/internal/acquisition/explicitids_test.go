package acquisition

import (
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func TestParseEpisodePathExplicitIDs(t *testing.T) {
	tests := []struct {
		path     string
		season   int
		episodes []int
	}{
		{"/dl/Show {[tmdbid=1;type=tv;s=2]}/Show S01E05 1080p.mkv", 2, []int{5}},
		{"/dl/Show/Show S01E05 1080p {[tmdbid=1;type=tv;s=3]}.mkv", 3, []int{5}},
		{"/dl/Show/片段 {[tmdbid=1;type=tv;s=2;e=7]}.mkv", 2, []int{7}},
		{"/dl/Show/片段 {[tmdbid=1;type=tv;s=2;e=7-8]}.mkv", 2, []int{7, 8}},
		{"/dl/Show {[tmdbid=1;type=tv;s=1-2]}/Show S01E05.mkv", 1, []int{5}},
		{"/dl/Show/Show S01E05.mkv", 1, []int{5}},
	}
	var rn *run
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			p := rn.parseEpisodePath(core.ID{}, tt.path)
			if p == nil {
				t.Fatalf("parseEpisodePath(%q) = nil", tt.path)
			}
			if p.SeasonNumber != tt.season || !slices.Equal(p.EpisodeNumbers, tt.episodes) {
				t.Errorf("parseEpisodePath(%q) = S%d %v, want = S%d %v", tt.path, p.SeasonNumber, p.EpisodeNumbers, tt.season, tt.episodes)
			}
		})
	}
}
