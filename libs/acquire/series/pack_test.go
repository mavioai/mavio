package series

import (
	"context"
	"slices"
	"testing"

	"github.com/mavioai/mavio/libs/acquire"
	"github.com/mavioai/mavio/libs/release"
)

// TestSelectPack narrows packs to the episodes monitored and improved on
// disk when packs' files are selected, and only torrents with a torrent
// file.
func TestSelectPack(t *testing.T) {
	tests := []struct {
		name        string
		on, torrent bool
		build       func() []*Episode
		want        []int
		pack        int
	}{
		{"off", false, true, packEpisodes, []int{1, 2, 3, 4}, 0},
		{"magnet", true, false, packEpisodes, []int{1, 2, 3, 4}, 0},
		{"narrowed", true, true, packEpisodes, []int{2, 4}, 4},
		{"all wanted", true, true, func() []*Episode { return []*Episode{ep(1, 1, 1), ep(2, 1, 2)} }, []int{1, 2}, 0},
		{"none wanted", true, true, func() []*Episode {
			a, b := ep(1, 1, 1), ep(2, 1, 2)
			a.Monitored, b.Monitored = false, false
			return []*Episode{a, b}
		}, []int{1, 2}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, _, _ := newTestEnv()
			env.Config.SelectPackFiles = tt.on
			e := &Engine{Env: env}
			s := testSeries(testProfile(release.Bluray1080p, release.HDTV720p, release.WEBDL1080p, release.Bluray1080p))
			c := testCandidate(s, model(release.WEBDL1080p, 1), tt.build()...)
			c.Release.Size = 4 << 30
			c.Release.Protocol, c.Release.TorrentFile = acquire.ProtocolTorrent, tt.torrent
			if err := e.selectPack(context.Background(), c, nil); err != nil {
				t.Fatal(err)
			}
			var got []int
			for _, ep := range c.Episodes {
				got = append(got, ep.EpisodeNumber)
			}
			if !slices.Equal(got, tt.want) || c.PackEpisodes != tt.pack {
				t.Errorf("episodes = %v of %d, want = %v of %d", got, c.PackEpisodes, tt.want, tt.pack)
			}
			if tt.pack > 0 {
				if got, want := c.size(), int64(2<<30); got != want {
					t.Errorf("size() = %d, want = %d", got, want)
				}
			}
		})
	}
}

// packEpisodes are four episodes: the first unmonitored, the third with a
// file at the cutoff, the others missing.
func packEpisodes() []*Episode {
	e1, e2, e3, e4 := ep(1, 1, 1), ep(2, 1, 2), ep(3, 1, 3), ep(4, 1, 4)
	e1.Monitored = false
	e3.File = file(30, model(release.Bluray1080p, 1))
	return []*Episode{e1, e2, e3, e4}
}
