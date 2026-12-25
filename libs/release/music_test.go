package release

import "testing"

func TestParseMusic(t *testing.T) {
	tests := []struct {
		raw      string
		artist   string
		album    string
		year     int
		format   AudioFormat
		bitDepth int
		rate     int
		source   string
		kind     string
		edition  string
		tier     AudioQualityTier
	}{
		{
			raw:      "Daft Punk - Random Access Memories (2013) [WEB FLAC 24bit-88.2kHz]",
			artist:   "Daft Punk",
			album:    "Random Access Memories",
			year:     2013,
			format:   AudioFormatFLAC,
			bitDepth: 24,
			rate:     88200,
			source:   "WEB",
			kind:     "album",
			tier:     AudioTierHiRes24,
		},
		{
			raw:      "周杰伦 - 叶惠美 (2003) [CD FLAC 16-44.1]",
			artist:   "周杰伦",
			album:    "叶惠美",
			year:     2003,
			format:   AudioFormatFLAC,
			bitDepth: 16,
			rate:     44100,
			source:   "CD",
			kind:     "album",
			tier:     AudioTierLossless16,
		},
		{
			raw:     "Radiohead - OK Computer (Remastered) (1997) [MP3 320kbps]",
			artist:  "Radiohead",
			album:   "OK Computer (Remastered)",
			year:    1997,
			format:  AudioFormatMP3,
			kind:    "album",
			edition: "Remastered",
			tier:    AudioTierLossy320,
		},
		{
			raw:      "Hans Zimmer - Interstellar Original Motion Picture Soundtrack (Deluxe Edition) (2014) [WEB 24-96 FLAC]",
			artist:   "Hans Zimmer",
			album:    "Interstellar Original Motion Picture Soundtrack (Deluxe Edition)",
			year:     2014,
			format:   AudioFormatFLAC,
			bitDepth: 24,
			rate:     96000,
			source:   "WEB",
			kind:     "soundtrack",
			edition:  "Deluxe Edition",
			tier:     AudioTierHiRes24,
		},
		{
			raw:    "Nirvana - MTV Unplugged in New York (1994) [Vinyl FLAC]",
			artist: "Nirvana",
			album:  "MTV Unplugged in New York",
			year:   1994,
			format: AudioFormatFLAC,
			source: "Vinyl",
			kind:   "live",
			tier:   AudioTierLossless16,
		},
		{
			raw:    "Artist - Summer EP (2024) [MP3 V0]",
			artist: "Artist",
			album:  "Summer EP",
			year:   2024,
			format: AudioFormatMP3,
			kind:   "ep",
			tier:   AudioTierLossy256,
		},
	}

	for _, tt := range tests {
		got := ParseMusic(tt.raw)
		if got.Artist != tt.artist || got.Album != tt.album || got.Year != tt.year ||
			got.Format != tt.format || got.BitDepth != tt.bitDepth || got.SampleRate != tt.rate ||
			got.Source != tt.source || got.ReleaseType != tt.kind || got.Edition != tt.edition || got.Tier != tt.tier {
			t.Errorf("ParseMusic(%q):\n got  = %+v\n want = artist=%q album=%q year=%d fmt=%s bit=%d rate=%d src=%s kind=%s ed=%q tier=%s",
				tt.raw, got, tt.artist, tt.album, tt.year, tt.format, tt.bitDepth, tt.rate, tt.source, tt.kind, tt.edition, tt.tier)
		}
	}
}
