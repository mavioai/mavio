package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
)

// secondarySub is the secondary subtitle a player shows under the primary
// (docs/clients.md §6.1): fetched whole as WebVTT from its track's
// text_url and drawn by mpv as its secondary subtitle (secondary-sid),
// from an ASS script in the secondary subtitle's size and color, the
// primary raised above it.
type secondarySub struct {
	// index is the stream shown or fetched, -1 for none.
	index int32
	// cues are the stream's, once fetched.
	cues []textCue
	// path is the script added to mpv, empty for none.
	path string
	// sid is mpv's track of the script, zero until mpv lists it.
	sid int64
	// fetches counts the fetches, of which the latest wins.
	fetches int
}

// textCue is a cue of a subtitle: when it shows and its lines.
type textCue struct {
	start, end time.Duration
	text       string
}

// secondaryTracks are the subtitles a secondary subtitle can be chosen
// from: the text subtitles the server reads as files, but the primary.
func secondaryTracks(pb *capiv1.Playback) []*capiv1.SubtitleTrack {
	primary := pb.GetSubtitleStreamIndex()
	if !pb.HasSubtitleStreamIndex() {
		primary = -1
	}
	var out []*capiv1.SubtitleTrack
	for _, s := range pb.GetSubtitles() {
		if s.GetTextUrl() != "" && s.GetStreamIndex() != primary {
			out = append(out, s)
		}
	}
	return out
}

// primaryBilingual tells whether the primary subtitle is itself bilingual.
func primaryBilingual(pb *capiv1.Playback) bool {
	for _, s := range pb.GetSubtitles() {
		if pb.HasSubtitleStreamIndex() && s.GetStreamIndex() == pb.GetSubtitleStreamIndex() {
			return len(s.GetLanguages()) > 1
		}
	}
	return false
}

// shownSecondary is the secondary subtitle stream shown, -1 for none.
func shownSecondary(pb *capiv1.Playback) int32 {
	if !pb.HasSecondarySubtitleStreamIndex() {
		return -1
	}
	return pb.GetSecondarySubtitleStreamIndex()
}

// pickSecondary chooses p's secondary subtitle, which the server
// remembers, without restarting the playback.
func (a *App) pickSecondary(p *player, index int32) {
	if p.playback == nil || shownSecondary(p.playback) == index {
		return
	}
	p.playback.SetSecondarySubtitleStreamIndex(index)
	p.options.SetSecondarySubtitleStreamIndex(index)
	req := capiv1.SelectSecondarySubtitle_builder{Session: p.playback.GetSession(), StreamIndex: index}.Build()
	go func() {
		if _, err := a.opts.Core.Call(a.ctx, capiv1.Request_builder{SelectSecondarySubtitle: req}.Build()); err != nil {
			slog.WarnContext(a.ctx, "select the secondary subtitle", "error", err)
		}
	}()
	a.loadSecondary(p)
}

// loadSecondary shows the secondary subtitle of p's playback, fetching its
// cues.
func (a *App) loadSecondary(p *player) {
	index := shownSecondary(p.playback)
	if index == p.secondary.index && p.secondary.path != "" {
		return
	}
	a.removeSecondary(p)
	p.secondary.index, p.secondary.cues = index, nil
	p.secondary.fetches++
	i := slices.IndexFunc(p.playback.GetSubtitles(), func(s *capiv1.SubtitleTrack) bool {
		return s.GetStreamIndex() == index && s.GetTextUrl() != ""
	})
	if index < 0 || i < 0 {
		a.styleSubtitles(p)
		return
	}
	url, n := p.playback.GetSubtitles()[i].GetTextUrl(), p.secondary.fetches
	go func() {
		cues, err := fetchWebVTT(a.ctx, url)
		a.opts.Update(func() {
			if !a.playing(p) || p.secondary.fetches != n {
				return
			}
			if err != nil {
				slog.WarnContext(a.ctx, "fetch the secondary subtitle", "error", err)
				return
			}
			p.secondary.cues = cues
			a.drawSecondary(p)
		})
	}()
}

// fetchWebVTT fetches a subtitle as WebVTT and reads its cues.
func fetchWebVTT(ctx context.Context, url string) ([]textCue, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("fetch the subtitle: %w", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch the subtitle: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch the subtitle: %s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("fetch the subtitle: %w", err)
	}
	return parseWebVTT(string(body)), nil
}

// drawSecondary adds p's secondary cues to mpv as a script in the look,
// in place of those added before.
func (a *App) drawSecondary(p *player) {
	if p.video == nil || p.secondary.cues == nil {
		return
	}
	a.removeSecondary(p)
	f, err := os.CreateTemp("", "mavio-secondary-*.ass")
	if err != nil {
		slog.WarnContext(a.ctx, "write the secondary subtitle", "error", err)
		return
	}
	_, err = f.WriteString(a.subtitleLookOf(p.server).secondaryASS(p.secondary.cues, subtitleFonts(goruntime.GOOS)))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		slog.WarnContext(a.ctx, "write the secondary subtitle", "error", err)
		return
	}
	if err := p.video.Command("sub-add", f.Name(), "auto"); err != nil {
		_ = os.Remove(f.Name())
		slog.WarnContext(a.ctx, "add the secondary subtitle", "error", err)
		return
	}
	p.secondary.path = f.Name()
	a.styleSubtitles(p)
	a.selectSecondary(p)
}

// selectSecondary makes the script added mpv's secondary subtitle once mpv
// lists its track.
func (a *App) selectSecondary(p *player) {
	if p.secondary.path == "" || p.secondary.sid != 0 {
		return
	}
	t, ok := findTrack(p.state.Tracks, "sub", -1, p.secondary.path)
	if !ok {
		return
	}
	p.secondary.sid = t.ID
	a.setVideo(p, "secondary-sub-ass-override", "no")
	a.setVideo(p, "secondary-sub-visibility", "yes")
	a.setVideo(p, "secondary-sid", strconv.FormatInt(t.ID, 10))
}

// removeSecondary takes the secondary subtitle's script out of mpv.
func (a *App) removeSecondary(p *player) {
	if p.secondary.path == "" {
		return
	}
	if p.video != nil && p.secondary.sid != 0 {
		_ = p.video.Set("secondary-sid", "no")
		_ = p.video.Command("sub-remove", strconv.FormatInt(p.secondary.sid, 10))
	}
	_ = os.Remove(p.secondary.path)
	p.secondary.path, p.secondary.sid = "", 0
}

// parseWebVTT reads the cues of a WebVTT file, as the core's
// SecondaryCues::parse_webvtt: their text without tags, by start.
func parseWebVTT(text string) []textCue {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	cues := []textCue{}
	for block := range strings.SplitSeq(text, "\n\n") {
		lines := strings.Split(strings.Trim(block, "\n"), "\n")
		i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "-->") })
		if i < 0 {
			continue
		}
		from, to, _ := strings.Cut(lines[i], "-->")
		start, ok1 := vttTime(strings.TrimSpace(from))
		end, ok2 := vttTime(firstField(to))
		if !ok1 || !ok2 || end <= start {
			continue
		}
		var body []string
		for _, l := range lines[i+1:] {
			if l = strings.TrimSpace(vttPlain(l)); l != "" {
				body = append(body, l)
			}
		}
		if len(body) > 0 {
			cues = append(cues, textCue{start, end, strings.Join(body, "\n")})
		}
	}
	slices.SortStableFunc(cues, func(a, b textCue) int { return int(a.start - b.start) })
	return cues
}

func firstField(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return ""
}

// vttTime reads a WebVTT timestamp, hh:mm:ss.ttt or mm:ss.ttt.
func vttTime(s string) (time.Duration, bool) {
	clock, frac, ok := strings.Cut(strings.ReplaceAll(s, ",", "."), ".")
	if !ok || len(frac) < 3 {
		return 0, false
	}
	ms, err := strconv.Atoi(frac[:3])
	if err != nil {
		return 0, false
	}
	var secs int
	parts := strings.Split(clock, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		secs = secs*60 + n
	}
	return time.Duration(secs)*time.Second + time.Duration(ms)*time.Millisecond, true
}

// vttPlain is a cue's line without its tags, its character references
// decoded.
func vttPlain(line string) string {
	var b strings.Builder
	in := false
	for _, r := range line {
		switch {
		case r == '<':
			in = true
		case r == '>' && in:
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&nbsp;", " ", "&lrm;", "\u200e", "&rlm;", "\u200f", "&amp;", "&").Replace(b.String())
}

// secondaryASS is an ASS script of cues for mpv's secondary subtitle, as
// the core's SecondaryCues::mpv_ass: at the bottom of the picture in the
// look's secondary size and color, with its font, bold, edge and
// background, in pixels of a picture 720 high.
func (l subtitleLook) secondaryASS(cues []textCue, fonts map[userv1.SubtitleFont]string) string {
	l = l.drawn()
	size := float64(subtitleSizeFraction*l.size*l.originalSize) * 720
	boxed := l.backColor&0xFF != 0
	border, shadow := secondaryEdge(l, size)
	outline := l.edgeColor
	borderStyle := 1
	if boxed {
		outline, borderStyle = l.backColor, 3
	}
	bold := 0
	if l.bold {
		bold = -1
	}
	font := cmpOr(fonts[l.font], "sans-serif")
	var b strings.Builder
	fmt.Fprintf(&b, "[Script Info]\nScriptType: v4.00+\nPlayResX: 1280\nPlayResY: 720\nScaledBorderAndShadow: yes\nWrapStyle: 0\n\n"+
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n"+
		"Style: Default,%s,%.1f,%s,&H000000FF,%s,%s,%d,0,0,0,100,100,0,0,%d,%.1f,%.1f,2,40,40,%.0f,1\n\n"+
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n",
		font, size, assColor(l.originalColor), assColor(outline), assColor(l.edgeColor), bold, borderStyle, border, shadow, float64(l.margin)*720)
	esc := strings.NewReplacer(`\`, "\\\u200b", "{", "(", "}", ")", "\n", `\N`)
	for _, c := range cues {
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", assTime(c.start), assTime(c.end), esc.Replace(c.text))
	}
	return b.String()
}

// secondaryEdge is the outline and shadow of the secondary subtitle's
// text, or the padding of its box.
func secondaryEdge(l subtitleLook, size float64) (border, shadow float64) {
	if l.backColor&0xFF != 0 {
		return size * 0.15, 0
	}
	return edgeSizes(l.edge)
}

// secondaryMargin is the primary subtitle's sub-margin-y over the
// secondary's cues: the look's margin and their lines, two at most.
func (l subtitleLook) secondaryMargin(cues []textCue) float64 {
	l = l.drawn()
	lines := 1
	for _, c := range cues {
		lines = max(lines, min(2, strings.Count(c.text, "\n")+1))
	}
	line := float64(subtitleSizeFraction*l.size*l.originalSize) * 720 * 1.25
	return float64(l.margin)*720 + float64(lines)*line
}

// assColor is an ASS color, &HAABBGGRR with its alpha a transparency, of
// 0xRRGGBBAA.
func assColor(c uint32) string {
	return fmt.Sprintf("&H%02X%02X%02X%02X", 255-c&0xFF, c>>8&0xFF, c>>16&0xFF, c>>24)
}

// assTime is an ASS timestamp, h:mm:ss.cc.
func assTime(d time.Duration) string {
	cs := d.Milliseconds() / 10
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}
