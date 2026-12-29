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

func TestScoreCandidateTradSimpMultiArtistAndCanonicalKey(t *testing.T) {
	prof := DefaultProfiles()[0]
	// Traditional Cantonese/Mandarin query matches Simplified Chinese candidate.
	want := TrackIdentity{Artist: "陳奕迅", Title: "浮誇", DurationSec: 283}
	got := ScoreCandidate(want, MusicCandidate{
		Title:       "浮夸 (Live)",
		Artist:      "陈奕迅 / 合唱团",
		DurationSec: 283,
	}, prof)
	if got.Rejected || got.ReviewHold {
		t.Fatalf("expected traditional/simplified multi-artist match to pass, got %+v", got)
	}

	// CanonicalTrackKey distinguishes 2m30s vs 12m30s and preserves 5s buckets.
	k1 := CanonicalTrackKey(TrackIdentity{Artist: "Jay Chou", Title: "Test", DurationSec: 150})
	k2 := CanonicalTrackKey(TrackIdentity{Artist: "Jay Chou", Title: "Test", DurationSec: 750})
	k3 := CanonicalTrackKey(TrackIdentity{Artist: "Jay Chou", Title: "Test", DurationSec: 155})
	if k1 == k2 {
		t.Fatalf("CanonicalTrackKey collided across 10-minute boundary: %q == %q", k1, k2)
	}
	if k1 == k3 {
		t.Fatalf("CanonicalTrackKey degraded 5s bucket: %q == %q", k1, k3)
	}
}

func TestSmartPlaylistCamelCaseAndSorting(t *testing.T) {
	now := time.Now()
	artists1 := make([]string, 1, 4)
	artists1[0] = "Zed"
	tNew := SmartTrackFact{
		Item:      core.Item{ID: core.NewID(), Name: "Newer", Artists: artists1, AlbumArtists: []string{"AlbumArt"}, DateAdded: now.Add(-24 * time.Hour), Runtime: 180 * time.Second},
		PlayCount: 12,
	}
	tOld := SmartTrackFact{
		Item:      core.Item{ID: core.NewID(), Name: "Older", Artists: []string{"Alpha"}, DateAdded: now.Add(-240 * time.Hour), Runtime: 300 * time.Second},
		PlayCount: 5,
	}

	// Web builder emits camelCase "playCount"; EvaluateSmartRules must normalize it.
	group := core.SmartRuleGroup{
		Match:  "all",
		Rules:  []core.SmartRule{{Field: "playCount", Operator: "gte", Value: "5"}},
		SortBy: "date_added_days",
		Order:  "asc",
	}
	got := EvaluateSmartRules(group, []SmartTrackFact{tOld, tNew}, now)
	if len(got) != 2 || got[0] != tNew.Item.ID || got[1] != tOld.Item.ID {
		t.Fatalf("date_added_days asc = %v, want [tNew (1d), tOld (10d)]", got)
	}
	if len(artists1) != 1 || artists1[0] != "Zed" {
		t.Fatalf("EvaluateSmartRules mutated caller's Artists slice backing array")
	}

	// Artist sort ascending puts Alpha before Zed.
	group.SortBy = "artist"
	got = EvaluateSmartRules(group, []SmartTrackFact{tNew, tOld}, now)
	if len(got) != 2 || got[0] != tOld.Item.ID || got[1] != tNew.Item.ID {
		t.Fatalf("artist asc = %v, want [Alpha, Zed]", got)
	}
}

func TestSonicCrossModelEmbeddingGuard(t *testing.T) {
	seed := core.AudioAnalysis{
		ItemID:         core.NewID(),
		BPM:            120,
		Energy:         0.8,
		EmbeddingModel: "musicnn-onnx",
		Embedding:      []float32{1, 0, 0, 0},
	}
	sameModel := core.AudioAnalysis{
		ItemID:         core.NewID(),
		BPM:            120,
		Energy:         0.8,
		EmbeddingModel: "musicnn-onnx",
		Embedding:      []float32{1, 0, 0, 0},
	}
	diffModel := core.AudioAnalysis{
		ItemID:         core.NewID(),
		BPM:            120,
		Energy:         0.8,
		EmbeddingModel: "logmel-spectral-fallback",
		Embedding:      []float32{1, 0, 0, 0},
	}
	sim := FindSimilarByEar(seed, []core.AudioAnalysis{sameModel, diffModel}, 5)
	if len(sim) != 2 {
		t.Fatalf("got %d results, want 2", len(sim))
	}
	for _, r := range sim {
		if r.ItemID == sameModel.ItemID && r.Reason[:6] != "Neural" {
			t.Fatalf("sameModel reason = %q, want Neural prefix", r.Reason)
		}
		if r.ItemID == diffModel.ItemID && r.Reason[:6] == "Neural" {
			t.Fatalf("diffModel reason = %q, must NOT mix mismatched embedding models", r.Reason)
		}
	}
	mid := interpolateAnalysis(seed, diffModel, 0.5)
	if len(mid.Embedding) != 0 || mid.EmbeddingModel != "" {
		t.Fatalf("interpolateAnalysis mixed mismatched models: model=%q dim=%d", mid.EmbeddingModel, len(mid.Embedding))
	}
	midSame := interpolateAnalysis(seed, sameModel, 0.5)
	if midSame.EmbeddingModel != "musicnn-onnx" || len(midSame.Embedding) != 4 {
		t.Fatalf("interpolateAnalysis lost matching model: model=%q dim=%d", midSame.EmbeddingModel, len(midSame.Embedding))
	}
}

func TestScoreCandidateRejectsUnrelatedHiResTitleMismatch(t *testing.T) {
	prof := DefaultProfiles()[0]
	want := TrackIdentity{Artist: "Taylor Swift", Title: "Folklore"}
	got := ScoreCandidate(want, MusicCandidate{
		Title:       "Master of Puppets",
		Artist:      "Metallica",
		ReleaseName: "Metallica - Master of Puppets [FLAC 24-96]",
		Seeders:     10,
	}, prof)
	if !got.ReviewHold && !got.Rejected {
		t.Fatalf("unrelated Hi-Res release bypassed title guard: %+v", got)
	}

	// KindTrack belonging to an album matches an album-level FLAC release by the same artist.
	wantTrack := TrackIdentity{Artist: "Jay Chou", Title: "Simple Love", Album: "Fantasy"}
	albumHit := ScoreCandidate(wantTrack, MusicCandidate{
		Title:       "Fantasy",
		Album:       "Fantasy",
		Artist:      "Jay Chou",
		ReleaseName: "Jay Chou - Fantasy (2001) [FLAC 16-44.1]",
	}, prof)
	if albumHit.Rejected || albumHit.ReviewHold || albumHit.Score < 30 {
		t.Fatalf("expected same-artist album-level release to pass for KindTrack, got %+v", albumHit)
	}
	// Same album name by a DIFFERENT artist must still be held for review.
	wrongArtist := ScoreCandidate(wantTrack, MusicCandidate{
		Title:       "Fantasy",
		Album:       "Fantasy",
		Artist:      "Other Artist",
		ReleaseName: "Other Artist - Fantasy [FLAC 16-44.1]",
	}, prof)
	if !wrongArtist.ReviewHold && !wrongArtist.Rejected {
		t.Fatalf("different artist homonymous album bypassed guard: %+v", wrongArtist)
	}
}
