package playback

import (
	"slices"

	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/media/decision"
)

// subtitleModes maps the user's subtitle mode to the selector's; "foreign"
// behaves as "smart", without forced subtitles in the preferred language.
var subtitleModes = map[core.SubtitleMode]decision.SubtitleMode{
	core.SubtitlesDefault:    decision.SubtitlesDefault,
	core.SubtitlesAlways:     decision.SubtitlesAlways,
	core.SubtitlesForeign:    decision.SubtitlesSmart,
	core.SubtitlesForcedOnly: decision.SubtitlesOnlyForced,
	core.SubtitlesNone:       decision.SubtitlesNone,
	core.SubtitlesSmart:      decision.SubtitlesSmart,
}

// sourceFor offers a media source with the streams the user plays by
// default: the ones they last chose, else those their preferences pick,
// as Jellyfin does, the client's language standing in for subtitle
// languages the user has none of. Subtitles that should show and find
// none in those languages fall back to the best in any.
func sourceFor(ms *core.MediaSource, prefs *core.PlaybackPreferences, data *core.UserData, clientLanguage string) *decision.Source {
	s := &decision.Source{MediaSource: ms}
	if i := data.AudioStream; i != nil && hasStream(ms, core.StreamAudio, *i) {
		s.DefaultAudioIndex, s.AudioIndexSource = new(*i), decision.AudioIndexUser
	} else {
		s.DefaultAudioIndex = decision.DefaultAudioIndex(ms.Streams, prefs.AudioLanguages, prefs.PlayDefaultAudioTrack)
		if prefs.PlayDefaultAudioTrack {
			s.AudioIndexSource |= decision.AudioIndexDefault
		}
		if len(prefs.AudioLanguages) > 0 {
			s.AudioIndexSource |= decision.AudioIndexLanguage
		}
	}

	mode := subtitleModes[prefs.SubtitleMode]
	if i := data.SubtitleStream; i != nil && mode != decision.SubtitlesNone {
		// "Only forced" rules out remembered full subtitles.
		st := stream(ms, core.StreamSubtitle, *i)
		if *i == -1 || (st != nil && (mode != decision.SubtitlesOnlyForced || st.Forced)) {
			s.DefaultSubtitleIndex = new(*i)
			return s
		}
	}
	var audioLanguage string
	if s.DefaultAudioIndex != nil {
		if st := stream(ms, core.StreamAudio, *s.DefaultAudioIndex); st != nil {
			audioLanguage = st.Language
		}
	}
	languages := prefs.SubtitleLanguages
	if len(languages) == 0 && clientLanguage != "" {
		languages = []string{clientLanguage}
	}
	s.DefaultSubtitleIndex = decision.DefaultSubtitleIndex(ms.Streams, languages, mode, audioLanguage)
	s.SubtitleScores = decision.SubtitleScores(ms.Streams, languages, mode, audioLanguage)
	if s.DefaultSubtitleIndex == nil {
		if i := decision.FallbackSubtitleIndex(ms.Streams, languages, mode, audioLanguage); i != nil {
			s.DefaultSubtitleIndex = i
			s.SubtitleScores = map[int]int{*i: decision.StreamScore(stream(ms, core.StreamSubtitle, *i), nil)}
		}
	}
	return s
}

// secondary picks the secondary subtitle, a subtitle read as text other
// than the primary, -1 for none: the one requested, else the one the user
// last chose for the item, else the best in their secondary languages.
// Without a primary there is none.
func (p *Playback) secondary(requested, remembered *int, languages []string) int {
	var primary *core.MediaStream
	var text []*core.MediaStream
	for i := range p.Subtitles {
		s := &p.Subtitles[i]
		if s.Stream.Index == p.SubtitleStream {
			primary = s.Stream
		}
		if s.Text {
			text = append(text, s.Stream)
		}
	}
	if primary == nil {
		return -1
	}
	for _, i := range []*int{requested, remembered} {
		switch {
		case i == nil:
		case *i != primary.Index && slices.ContainsFunc(text, func(st *core.MediaStream) bool { return st.Index == *i }):
			return *i
		case *i == -1 || i == requested:
			return -1
		}
		// A remembered subtitle that is gone leaves the choice to the
		// preferences.
	}
	if i := decision.SecondarySubtitleIndex(text, primary, languages); i != nil {
		return *i
	}
	return -1
}

func stream(ms *core.MediaSource, kind core.StreamKind, index int) *core.MediaStream {
	i := slices.IndexFunc(ms.Streams, func(st core.MediaStream) bool { return st.Kind == kind && st.Index == index })
	if i < 0 {
		return nil
	}
	return &ms.Streams[i]
}

func hasStream(ms *core.MediaSource, kind core.StreamKind, index int) bool {
	return stream(ms, kind, index) != nil
}
