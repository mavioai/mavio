package playback

import (
	"testing"

	"github.com/mavioai/mavio/libs/core"
)

func subStream(index int, lang string, mods ...func(*core.MediaStream)) core.MediaStream {
	st := core.MediaStream{Index: index, Kind: core.StreamSubtitle, Language: lang, Codec: "subrip", ExternalPath: "/m/f." + lang + ".srt"}
	for _, m := range mods {
		m(&st)
	}
	return st
}

func index(p *int) int {
	if p == nil {
		return -2
	}
	return *p
}

func TestSourceForSubtitles(t *testing.T) {
	ms := &core.MediaSource{Streams: []core.MediaStream{
		{Index: 0, Kind: core.StreamVideo},
		{Index: 1, Kind: core.StreamAudio, Language: "jpn"},
		subStream(2, "eng"),
		subStream(3, "chi"),
	}}
	tests := []struct {
		name     string
		prefs    core.PlaybackPreferences
		language string
		want     int
	}{
		{"preferred", core.PlaybackPreferences{SubtitleLanguages: []string{"chi"}, SubtitleMode: core.SubtitlesAlways}, "eng", 3},
		{"client's language", core.PlaybackPreferences{SubtitleMode: core.SubtitlesAlways}, "chi", 3},
		{"fallback", core.PlaybackPreferences{SubtitleLanguages: []string{"fre"}, SubtitleMode: core.SubtitlesAlways}, "", 2},
		{"smart fallback", core.PlaybackPreferences{SubtitleLanguages: []string{"fre"}, SubtitleMode: core.SubtitlesSmart}, "", 2},
		{"smart, audio preferred", core.PlaybackPreferences{SubtitleLanguages: []string{"jpn"}, SubtitleMode: core.SubtitlesSmart}, "", -2},
		{"off", core.PlaybackPreferences{SubtitleLanguages: []string{"fre"}, SubtitleMode: core.SubtitlesNone}, "", -2},
	}
	for _, tt := range tests {
		s := sourceFor(ms, &tt.prefs, &core.UserData{}, tt.language)
		if got := index(s.DefaultSubtitleIndex); got != tt.want {
			t.Errorf("%s: got = %d, want = %d", tt.name, got, tt.want)
		}
	}
}

func TestPlaybackSecondary(t *testing.T) {
	streams := []core.MediaStream{
		subStream(2, "chi"),
		subStream(3, "eng"),
		subStream(4, "jpn"),
		subStream(5, "chi", func(st *core.MediaStream) { st.Title = "简英双语" }),
		subStream(6, "kor", func(st *core.MediaStream) { st.ExternalPath, st.Codec = "", "hdmv_pgs_subtitle" }),
	}
	p := &Playback{}
	for i := range streams {
		p.Subtitles = append(p.Subtitles, Subtitle{Stream: &streams[i], Text: streams[i].IsTextSubtitle()})
	}
	tests := []struct {
		name                  string
		primary               int
		requested, remembered *int
		languages             []string
		want                  int
	}{
		{"preferred", 2, nil, nil, []string{"eng"}, 3},
		{"requested", 2, new(4), new(3), []string{"eng"}, 4},
		{"requested none", 2, new(-1), nil, []string{"eng"}, -1},
		{"requested primary", 2, new(2), nil, []string{"eng"}, -1},
		{"remembered", 2, nil, new(4), []string{"eng"}, 4},
		{"remembered gone", 2, nil, new(9), []string{"eng"}, 3},
		{"remembered none", 2, nil, new(-1), []string{"eng"}, -1},
		{"bilingual primary", 5, nil, nil, []string{"eng"}, -1},
		{"no primary", -1, nil, nil, []string{"eng"}, -1},
		{"image subtitle", 2, nil, nil, []string{"kor"}, -1},
	}
	for _, tt := range tests {
		p.SubtitleStream = tt.primary
		if got := p.secondary(tt.requested, tt.remembered, tt.languages); got != tt.want {
			t.Errorf("%s: got = %d, want = %d", tt.name, got, tt.want)
		}
	}
}
