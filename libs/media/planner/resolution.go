package planner

import (
	"math"
	"strings"
)

// resolutionBitrates bounds the output width by the H.264 bitrate at 30
// frames per second it is encoded at, Jellyfin's ResolutionNormalizer.
var resolutionBitrates = []struct{ width, bitrate int }{
	{416, 365_000},
	{640, 730_000},
	{768, 1_100_000},
	{960, 3_000_000},
	{1280, 6_000_000},
	{1920, 13_500_000},
	{2560, 20_000_000},
	{3840, 50_000_000},
}

// bitrateScale is how much less bitrate a codec needs than H.264 for the
// same quality.
func bitrateScale(codec string) float64 {
	switch strings.ToLower(codec) {
	case "hevc", "h265", "vp9":
		return 0.6
	case "av1":
		return 0.5
	}
	return 1
}

// h264Equivalent returns the H.264 bitrate matching bitrate in codec;
// low bitrates count for more, as small frames encode more efficiently.
func h264Equivalent(bitrate int, codec string) int {
	scale := max(1/bitrateScale(codec), 1)
	switch {
	case bitrate <= 500_000:
		scale = max(scale, 4)
	case bitrate <= 1_000_000:
		scale = max(scale, 3)
	case bitrate <= 2_000_000:
		scale = max(scale, 2.5)
	case bitrate <= 3_000_000:
		scale = max(scale, 2)
	}
	return int(math.Min(scale*float64(bitrate), math.MaxInt32))
}

// normalizeResolution narrows the job's width to what its video bitrate
// encodes well, so that a capped bitrate also lowers the resolution rather
// than spreading few bits over every pixel of the source. Video copied, or
// encoded at the source's bitrate or above, keeps its size.
func normalizeResolution(j *Job) {
	v := j.Video
	if v == nil || j.VideoCodec == Copy || j.VideoBitrate <= 0 || (v.Bitrate > 0 && int64(j.VideoBitrate) >= v.Bitrate) {
		return
	}
	// The table is for 30 frames per second.
	fps := float32(30)
	if fr, ok := referenceFrameRate(v); ok && fr > 0 {
		fps = fr
	}
	if j.MaxFramerate > 0 && fps > j.MaxFramerate {
		fps = j.MaxFramerate
	}
	scale := 30 / float64(fps)
	if fps > 30 {
		scale = 1 / math.Sqrt(float64(fps)/30)
	}
	reference := float64(h264Equivalent(j.VideoBitrate, j.VideoCodec)) * scale
	for _, r := range resolutionBitrates {
		if reference <= float64(r.bitrate) {
			if j.MaxWidth == 0 || r.width < j.MaxWidth {
				j.MaxWidth = r.width
			}
			return
		}
	}
}
