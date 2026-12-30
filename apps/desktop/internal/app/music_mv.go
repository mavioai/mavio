package app

import (
	"math"
	"strings"
	"time"
)

// MusicPlaybackSurface selects whether the Desktop Music space plays studio
// audio (headless libmpv) or inline Music Video (ui.NativeVideo punch-through).
type MusicPlaybackSurface string

const (
	// MusicSurfaceAudio plays audio only without attaching a video punch-through surface.
	MusicSurfaceAudio MusicPlaybackSurface = "audio"
	// MusicSurfaceMV mounts the exclusive ui.NativeVideo surface inside the Music view.
	MusicSurfaceMV MusicPlaybackSurface = "mv"
)

const (
	// musicMVCutSyncTolerance is the maximum duration difference between studio
	// audio and MV for preserving the playback timestamp across Song <-> MV switches.
	musicMVCutSyncTolerance = 5 * time.Second
	// musicConcertThreshold routes videos >= 15 min to the full Video Player
	// (chapters, HDR, ASS subtitles) while keeping the Music navigation stack.
	musicConcertThreshold = 15 * time.Minute
)

// MusicVideoCoordinator keeps Desktop audio-only libmpv and inline
// ui.NativeVideo mutually exclusive so audio and MV never double-play.
type MusicVideoCoordinator struct {
	Surface MusicPlaybackSurface
}

// NewMusicVideoCoordinator creates a coordinator initialized in audio mode.
func NewMusicVideoCoordinator() *MusicVideoCoordinator {
	return &MusicVideoCoordinator{Surface: MusicSurfaceAudio}
}

// HandoffPosition computes the target seek timestamp when toggling between
// studio audio and MV: preserves position when durations match within ±5s,
// otherwise restarts cleanly at 0.
func (c *MusicVideoCoordinator) HandoffPosition(pos, fromDur, toDur time.Duration) time.Duration {
	if pos <= 500*time.Millisecond || fromDur <= 0 || toDur <= 0 {
		return 0
	}
	diff := time.Duration(math.Abs(float64(toDur - fromDur)))
	if diff > musicMVCutSyncTolerance {
		return 0
	}
	if pos >= toDur-time.Second {
		return 0
	}
	return pos
}

// ShouldUseFullVideoPlayer reports whether a video should launch the full
// Desktop video player instead of the inline Music MV surface.
func (c *MusicVideoCoordinator) ShouldUseFullVideoPlayer(dur time.Duration, videoKind string) bool {
	return strings.EqualFold(strings.TrimSpace(videoKind), "concert") || dur >= musicConcertThreshold
}
