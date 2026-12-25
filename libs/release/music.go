package release

import (
	"regexp"
	"strconv"
	"strings"
)

// AudioFormat is the normalized audio encoding of a music release.
type AudioFormat string

// Supported audio formats.
const (
	AudioFormatUnknown AudioFormat = ""
	AudioFormatFLAC    AudioFormat = "flac"
	AudioFormatALAC    AudioFormat = "alac"
	AudioFormatWAV     AudioFormat = "wav"
	AudioFormatDSD     AudioFormat = "dsd"
	AudioFormatAPE     AudioFormat = "ape"
	AudioFormatWavPack AudioFormat = "wv"
	AudioFormatMP3     AudioFormat = "mp3"
	AudioFormatAAC     AudioFormat = "aac"
	AudioFormatOpus    AudioFormat = "opus"
	AudioFormatOGG     AudioFormat = "ogg"
)

// AudioQualityTier ranks a music release along Mavio's audio quality ladder.
type AudioQualityTier int

// Ordered audio quality tiers from lowest to highest.
const (
	AudioTierUnknown AudioQualityTier = iota
	AudioTierLossy128
	AudioTierLossy192
	AudioTierLossy256
	AudioTierLossy320
	AudioTierLossless16
	AudioTierHiRes24
)

// String returns a human-readable quality tier name.
func (t AudioQualityTier) String() string {
	switch t {
	case AudioTierLossy128:
		return "Lossy 128"
	case AudioTierLossy192:
		return "Lossy 192"
	case AudioTierLossy256:
		return "Lossy 256"
	case AudioTierLossy320:
		return "Lossy 320"
	case AudioTierLossless16:
		return "Lossless 16-bit"
	case AudioTierHiRes24:
		return "Hi-Res 24-bit"
	default:
		return "Unknown"
	}
}

// MusicRelease holds the structured attributes parsed from a music release
// title (from Prowlarr, Soulseek, Usenet or folder names).
type MusicRelease struct {
	Raw           string
	Artist        string
	Album         string
	Year          int
	Format        AudioFormat
	BitDepth      int
	SampleRate    int
	Bitrate       int
	Lossless      bool
	HiRes         bool
	Source        string
	ReleaseType   string
	Edition       string
	CatalogNumber string
	ReleaseGroup  string
	DiscCount     int
	Tier          AudioQualityTier
}

var (
	musicFormatPatterns = []struct {
		re       *regexp.Regexp
		format   AudioFormat
		lossless bool
	}{
		{regexp.MustCompile(`(?i)\bflac\b`), AudioFormatFLAC, true},
		{regexp.MustCompile(`(?i)\balac\b`), AudioFormatALAC, true},
		{regexp.MustCompile(`(?i)\b(?:dsd\d*|dsf|dff)\b`), AudioFormatDSD, true},
		{regexp.MustCompile(`(?i)\b(?:wavpack|wv)\b`), AudioFormatWavPack, true},
		{regexp.MustCompile(`(?i)\b(?:ape|monkey'?s\s*audio)\b`), AudioFormatAPE, true},
		{regexp.MustCompile(`(?i)\b(?:wav|pcm|aiff?)\b`), AudioFormatWAV, true},
		{regexp.MustCompile(`(?i)\bopus\b`), AudioFormatOpus, false},
		{regexp.MustCompile(`(?i)\b(?:aac|m4a)\b`), AudioFormatAAC, false},
		{regexp.MustCompile(`(?i)\b(?:ogg|vorbis)\b`), AudioFormatOGG, false},
		{regexp.MustCompile(`(?i)\b(?:mp3|lame|v0|v2|cbr\s*320|320\s*kbps)\b`), AudioFormatMP3, false},
	}

	musicBitSampleRe  = regexp.MustCompile(`(?i)\b(16|24|32)\s*(?:bit|b)?\s*[-/_ ]\s*(44\.?1|48|88\.?2|96|176\.?4|192|352\.?8|384)\s*(?:khz)?\b`)
	musicBitDepthRe   = regexp.MustCompile(`(?i)\b(16|24|32)\s*[- ]?bit\b`)
	musicSampleRateRe = regexp.MustCompile(`(?i)\b(44\.?1|48|88\.?2|96|176\.?4|192)\s*khz\b`)
	musicBitrateRe    = regexp.MustCompile(`(?i)\b(128|160|192|224|256|320)\s*(?:k|kbps)\b`)
	musicVBRV0Re      = regexp.MustCompile(`(?i)\b(?:v0|vbr\s*v0)\b`)
	musicVBRV2Re      = regexp.MustCompile(`(?i)\b(?:v2|vbr\s*v2)\b`)
	musicSourceRe     = regexp.MustCompile(`(?i)\b(WEB(?:-?DL|-?FLAC)?|Qobuz|Tidal|Deezer|Bandcamp|CD(?:-?Rip)?|SACD|Vinyl|LP|Blu-?ray|BD|DVD-?A|Cassette)\b`)
	musicYearRe       = regexp.MustCompile(`(?:^|[\s(\[\-._])((?:19|20)\d{2})(?:[\s)\]\-._]|$)`)
	musicDiscCountRe  = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:CD|Disc|LP)\b`)
	musicCatalogRe    = regexp.MustCompile(`\[([A-Z]{2,6}[- ]?\d{3,6}[A-Z]?)\]`)
	musicGroupRe      = regexp.MustCompile(`-([A-Za-z0-9]{2,16})$`)

	musicReleaseTypePatterns = []struct {
		re   *regexp.Regexp
		kind string
	}{
		{regexp.MustCompile(`(?i)\b(?:ost|soundtrack|original\s+(?:motion\s+picture\s+)?score)\b`), "soundtrack"},
		{regexp.MustCompile(`(?i)\b(?:compilation|greatest\s+hits|best\s+of|anthology|collection)\b`), "compilation"},
		{regexp.MustCompile(`(?i)\b(?:live(?:\s+at|\s+in|\s+album)?|unplugged|concert)\b`), "live"},
		{regexp.MustCompile(`(?i)\b(?:remix(?:es|ed)?|club\s+mix)\b`), "remix"},
		{regexp.MustCompile(`(?i)\bep\b`), "ep"},
		{regexp.MustCompile(`(?i)\b(?:single|cds|cdm|maxi-?single)\b`), "single"},
	}

	musicEditionRe = regexp.MustCompile(`(?i)\b(Super\s+Deluxe|Deluxe(?:\s+Edition)?|Expanded(?:\s+Edition)?|Special\s+Edition|Collector'?s\s+Edition|Anniversary\s+Edition|Remaster(?:ed)?|Acoustic|Instrumental|Japanese\s+Edition|Bonus\s+Track(?:s)?)\b`)
	musicCleanTail = regexp.MustCompile(`(?i)(?:[\(\[]\s*(?:WEB|CD|Vinyl|SACD|FLAC|ALAC|MP3|AAC|Opus|24\s*bit|16\s*bit|Hi-?Res|\d{4}|320k?|V0|V2)[^\)\]]*[\)\]]|\b(?:FLAC|ALAC|MP3|AAC|Opus|WEB|CD|Vinyl|SACD|24bit|16bit|320kbps|V0|V2)\b).*`)
)

// ParseMusic parses a music release title into structured audio metadata,
// release type, edition and quality tier.
func ParseMusic(raw string) MusicRelease {
	out := MusicRelease{
		Raw:         raw,
		ReleaseType: "album",
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out
	}

	for _, fp := range musicFormatPatterns {
		if fp.re.MatchString(trimmed) {
			out.Format = fp.format
			out.Lossless = fp.lossless
			break
		}
	}

	if m := musicBitSampleRe.FindStringSubmatch(trimmed); m != nil {
		out.BitDepth, _ = strconv.Atoi(m[1])
		out.SampleRate = parseSampleRateKHz(m[2])
	} else {
		if m := musicBitDepthRe.FindStringSubmatch(trimmed); m != nil {
			out.BitDepth, _ = strconv.Atoi(m[1])
		}
		if m := musicSampleRateRe.FindStringSubmatch(trimmed); m != nil {
			out.SampleRate = parseSampleRateKHz(m[1])
		}
	}

	if m := musicBitrateRe.FindStringSubmatch(trimmed); m != nil {
		out.Bitrate, _ = strconv.Atoi(m[1])
	} else if musicVBRV0Re.MatchString(trimmed) {
		out.Bitrate = 256
	} else if musicVBRV2Re.MatchString(trimmed) {
		out.Bitrate = 192
	}

	if out.Format == AudioFormatDSD || (out.Lossless && (out.BitDepth >= 24 || out.SampleRate > 48000)) {
		out.HiRes = true
	}

	if m := musicSourceRe.FindStringSubmatch(trimmed); m != nil {
		src := strings.ToUpper(m[1])
		switch {
		case strings.HasPrefix(src, "WEB"), src == "QOBUZ", src == "TIDAL", src == "DEEZER", src == "BANDCAMP":
			out.Source = "WEB"
		case strings.HasPrefix(src, "CD"):
			out.Source = "CD"
		case src == "LP", src == "VINYL":
			out.Source = "Vinyl"
		case src == "SACD":
			out.Source = "SACD"
		default:
			out.Source = src
		}
	}

	if m := musicYearRe.FindStringSubmatch(trimmed); m != nil {
		out.Year, _ = strconv.Atoi(m[1])
	}
	if m := musicDiscCountRe.FindStringSubmatch(trimmed); m != nil {
		out.DiscCount, _ = strconv.Atoi(m[1])
	}
	if m := musicCatalogRe.FindStringSubmatch(trimmed); m != nil {
		out.CatalogNumber = m[1]
	}

	for _, rt := range musicReleaseTypePatterns {
		if rt.re.MatchString(trimmed) {
			out.ReleaseType = rt.kind
			break
		}
	}
	if m := musicEditionRe.FindStringSubmatch(trimmed); m != nil {
		out.Edition = m[1]
	}

	// Extract release group suffix like "-DGN" or "-PERFECT" when not bracketed.
	if !strings.HasSuffix(trimmed, "]") && !strings.HasSuffix(trimmed, ")") {
		if m := musicGroupRe.FindStringSubmatch(trimmed); m != nil {
			cand := m[1]
			if !strings.EqualFold(cand, "FLAC") && !strings.EqualFold(cand, "WEB") && !strings.EqualFold(cand, "MP3") {
				out.ReleaseGroup = cand
			}
		}
	}

	// Parse "Artist - Album" from the cleaned leading portion.
	head := musicCleanTail.ReplaceAllString(trimmed, "")
	head = strings.ReplaceAll(head, "_", " ")
	head = strings.TrimSpace(strings.TrimRight(head, "-."))
	if artist, album, ok := strings.Cut(head, " - "); ok {
		out.Artist = strings.TrimSpace(artist)
		out.Album = strings.TrimSpace(album)
	} else {
		out.Album = head
	}

	out.Tier = classifyAudioTier(out)
	return out
}

func parseSampleRateKHz(s string) int {
	switch strings.ReplaceAll(s, ".", "") {
	case "441":
		return 44100
	case "48":
		return 48000
	case "882":
		return 88200
	case "96":
		return 96000
	case "1764":
		return 176400
	case "192":
		return 192000
	case "3528":
		return 352800
	case "384":
		return 384000
	default:
		return 0
	}
}

func classifyAudioTier(r MusicRelease) AudioQualityTier {
	if r.HiRes {
		return AudioTierHiRes24
	}
	if r.Lossless {
		return AudioTierLossless16
	}
	if r.Bitrate >= 300 {
		return AudioTierLossy320
	}
	if r.Bitrate >= 224 {
		return AudioTierLossy256
	}
	if r.Bitrate >= 160 {
		return AudioTierLossy192
	}
	if r.Bitrate > 0 || r.Format != AudioFormatUnknown {
		return AudioTierLossy128
	}
	return AudioTierUnknown
}
