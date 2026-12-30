package app

import (
	"testing"
	"time"
)

func TestMusicVideoCoordinatorHandoffAndConcertRouting(t *testing.T) {
	c := NewMusicVideoCoordinator()
	if c.Surface != MusicSurfaceAudio {
		t.Fatalf("initial Surface = %q, want %q", c.Surface, MusicSurfaceAudio)
	}
	// Matching cut within ±5s preserves position.
	if got := c.HandoffPosition(90*time.Second, 240*time.Second, 243*time.Second); got != 90*time.Second {
		t.Errorf("HandoffPosition(matching cut) = %v, want 90s", got)
	}
	// Cut differing by >5s restarts cleanly at 0.
	if got := c.HandoffPosition(90*time.Second, 240*time.Second, 265*time.Second); got != 0 {
		t.Errorf("HandoffPosition(different cut) = %v, want 0", got)
	}
	// Concert routing threshold (>= 15m or kind=="concert").
	if !c.ShouldUseFullVideoPlayer(20*time.Minute, "mv") {
		t.Errorf("20m video should route to full video player")
	}
	if !c.ShouldUseFullVideoPlayer(4*time.Minute, "concert") {
		t.Errorf("kind=concert should route to full video player")
	}
	if c.ShouldUseFullVideoPlayer(4*time.Minute, "mv") {
		t.Errorf("4m MV should stay inline in Music view")
	}
}
