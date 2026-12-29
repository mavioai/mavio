package music

import "testing"

func TestCanonicalMatchingRules(t *testing.T) {
	if got, want := NormalizeKey("周杰倫"), NormalizeKey("周杰伦"); got != want {
		t.Fatalf("Traditional/Simplified fold mismatch: got %q, want %q", got, want)
	}
	if got, want := NormalizeKey("喜歡你 (Remastered)"), NormalizeKey("喜欢你"); got != want {
		t.Fatalf("title normalize mismatch: got %q, want %q", got, want)
	}
	if got, want := VersionTag("晴天 (Live)"), "live"; got != want {
		t.Fatalf("VersionTag(Live) = %q, want %q", got, want)
	}
	if got, want := VersionTag("晴天 (伴奏)"), "instrumental"; got != want {
		t.Fatalf("VersionTag(伴奏) = %q, want %q", got, want)
	}
	if got := VersionTag("晴天"); got != "" {
		t.Fatalf("VersionTag(studio) = %q, want empty", got)
	}

	studio := ScoreTrackMatch("晴天", "周杰伦", 269000, false, "晴天", "周杰倫", 269000)
	live := ScoreTrackMatch("晴天 (Live)", "周杰伦", 285000, false, "晴天", "周杰倫", 269000)
	inst := ScoreTrackMatch("晴天 (伴奏)", "周杰伦", 269000, false, "晴天", "周杰倫", 269000)
	if studio <= live || studio <= inst {
		t.Fatalf("expected studio (%d) to beat live (%d) and instrumental (%d)", studio, live, inst)
	}

	// Duet/collaboration matches non-primary artist with full artist score.
	duet := ScoreTrackMatch("四人游", "方大同 / 薛凯琪", 240000, false, "四人游", "薛凯琪", 240000)
	if duet < 100 {
		t.Fatalf("duet secondary artist score = %d, want >= 100", duet)
	}

	// Wrong artist with substring title match must be penalized below rescue threshold (40).
	wrongArtist := ScoreTrackMatch("Love Yourself", "Justin Bieber", 0, false, "Love", "Taylor Swift", 0)
	if wrongArtist >= 40 {
		t.Fatalf("wrong-artist substring score = %d, want < 40", wrongArtist)
	}
}
