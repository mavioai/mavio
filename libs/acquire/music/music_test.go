package music

import (
	"testing"
	"time"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/release"
)

func TestScoreCandidateAndUpgrades(t *testing.T) {
	prof := DefaultProfiles()[0] // Lossless FLAC
	if !ShouldUpgrade(prof, release.AudioTierLossy320, release.AudioTierLossless16) {
		t.Error("expected upgrade from lossy high to lossless")
	}
	if ShouldUpgrade(prof, release.AudioTierLossless16, release.AudioTierHiRes24) {
		t.Error("should stop upgrading once cutoff AudioTierLossless16 is met")
	}

	want := TrackIdentity{
		ISRC:        "TWK970300403",
		Artist:      "Jay Chou",
		Title:       "Qingtian",
		DurationSec: 269,
	}
	good := ScoreCandidate(want, MusicCandidate{
		Title:       "Qingtian",
		Artist:      "Chou Jay", // reversed romanized East Asian order
		ISRC:        "TWK970300403",
		ReleaseName: "Jay Chou - Ye Hui Mei (2003) [FLAC 16-44.1]",
		DurationSec: 269,
		Source:      "slskd",
	}, prof)
	if good.Rejected || good.ReviewHold || good.Score < 150 {
		t.Fatalf("good candidate = %+v", good)
	}

	karaoke := ScoreCandidate(want, MusicCandidate{
		Title:       "Qingtian (Karaoke Version)",
		Artist:      "Jay Chou",
		ReleaseName: "Karaoke [FLAC]",
		DurationSec: 269,
	}, prof)
	if !karaoke.Rejected {
		t.Fatalf("karaoke should be rejected: %+v", karaoke)
	}
}

func TestSongBridgeAndTasteGroups(t *testing.T) {
	a := core.AudioAnalysis{ItemID: core.NewID(), BPM: 72, Energy: 0.2, Danceability: 0.3, Valence: 0.25, Acousticness: 0.85}
	mid1 := core.AudioAnalysis{ItemID: core.NewID(), BPM: 95, Energy: 0.45, Danceability: 0.5, Valence: 0.45, Acousticness: 0.55}
	mid2 := core.AudioAnalysis{ItemID: core.NewID(), BPM: 118, Energy: 0.7, Danceability: 0.72, Valence: 0.65, Acousticness: 0.25}
	b := core.AudioAnalysis{ItemID: core.NewID(), BPM: 138, Energy: 0.92, Danceability: 0.85, Valence: 0.85, Acousticness: 0.08}

	bridge := BridgeTwoSongs(a, b, []core.AudioAnalysis{mid2, mid1}, map[core.ID]string{
		a.ItemID:    "ArtistA",
		mid1.ItemID: "ArtistB",
		mid2.ItemID: "ArtistC",
		b.ItemID:    "ArtistD",
	}, 2)
	if len(bridge) != 4 || bridge[0] != a.ItemID || bridge[1] != mid1.ItemID || bridge[2] != mid2.ItemID || bridge[3] != b.ItemID {
		t.Fatalf("unexpected bridge order: %v (want a -> mid1 -> mid2 -> b)", bridge)
	}

	sim := FindSimilarByEar(a, []core.AudioAnalysis{mid1, mid2, b}, 3)
	if len(sim) != 3 || sim[0].ItemID != mid1.ItemID {
		t.Fatalf("expected mid1 closest to a, got %+v", sim)
	}

	groups := ClusterTasteGroups([]core.AudioAnalysis{a, mid1, mid2, b}, map[core.ID]core.Item{})
	if len(groups) == 0 {
		t.Fatal("expected at least 1 taste group")
	}
}

func TestNavidromeNSPImportAndEvaluate(t *testing.T) {
	nsp := []byte(`{
		"all": [
			{"contains": {"genre": "Mandopop"}},
			{"gt": {"playCount": 3}},
			{"is": {"loved": true}}
		],
		"sort": "playCount",
		"order": "desc",
		"limit": 10
	}`)
	g, err := ParseNavidromeNSP(nsp)
	if err != nil {
		t.Fatalf("ParseNavidromeNSP: %v", err)
	}
	now := time.Now()
	t1 := SmartTrackFact{
		Item:      core.Item{ID: core.NewID(), Name: "晴天", Genres: []string{"Mandopop"}, DateAdded: now},
		PlayCount: 15,
		Favorite:  true,
	}
	t2 := SmartTrackFact{
		Item:      core.Item{ID: core.NewID(), Name: "七里香", Genres: []string{"Mandopop"}, DateAdded: now},
		PlayCount: 8,
		Favorite:  true,
	}
	t3 := SmartTrackFact{
		Item:      core.Item{ID: core.NewID(), Name: "Skip Me", Genres: []string{"Jazz"}, DateAdded: now},
		PlayCount: 20,
		Favorite:  true,
	}
	got := EvaluateSmartRules(g, []SmartTrackFact{t2, t3, t1}, now)
	if len(got) != 2 || got[0] != t1.Item.ID || got[1] != t2.Item.ID {
		t.Fatalf("EvaluateSmartRules = %v, want [t1, t2]", got)
	}
}
