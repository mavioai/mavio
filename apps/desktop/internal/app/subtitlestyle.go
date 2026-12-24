package app

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"

	"github.com/mavioai/mavio/apps/desktop/internal/style"
)

// subtitleSizeFraction is the height of subtitles' text at a size of 1,
// as a share of the picture's (docs/clients.md §6.3.36).
const subtitleSizeFraction = 1.0 / 18

// subtitleLook is how subtitles look (docs/clients.md §6.3.36): a
// SubtitleAppearance with its defaults filled in, colors RRGGBBAA. The
// desktop has no caption style of the system's, so following it draws the
// default look.
type subtitleLook struct {
	followSystem               bool
	size                       float32
	font                       userv1.SubtitleFont
	bold                       bool
	text, edgeColor, backColor uint32
	edge                       userv1.SubtitleEdge
	margin, originalSize       float32
	originalColor              uint32
	ass                        userv1.AssOverride
}

// baseSubtitleLook is the look the kinds' defaults start from.
func baseSubtitleLook() subtitleLook {
	return subtitleLook{
		followSystem: true, size: 1, text: 0xFFFFFFFF, edgeColor: 0x000000FF, margin: 0.06,
		originalSize: 0.75, originalColor: 0xFFFFFFB8,
	}
}

// defaultSubtitleLook is the look of a kind of device the user chose none
// for, as the server's: smaller on a computer's screen, and on a
// television's higher, inside the title-safe area, and outlined.
func defaultSubtitleLook(kind userv1.DeviceKind) subtitleLook {
	l := baseSubtitleLook()
	switch kind {
	case userv1.DeviceKind_DEVICE_KIND_PHONE:
		l.size, l.margin, l.originalSize = 1.15, 0.05, 0.8
	case userv1.DeviceKind_DEVICE_KIND_TABLET:
		l.size = 1.05
	case userv1.DeviceKind_DEVICE_KIND_TV:
		l.margin, l.edge, l.originalColor = 0.08, userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE, 0xFFFFFFCC
	default:
		l.size, l.margin, l.originalSize = 0.9, 0.07, 0.7
	}
	return l
}

// lookOf fills in an appearance's fields from a kind's default; nil is
// the default look.
func lookOf(p *userv1.SubtitleAppearance, kind userv1.DeviceKind) subtitleLook {
	l := defaultSubtitleLook(kind)
	if p == nil {
		return l
	}
	color := func(has bool, s string, d uint32) uint32 {
		if c, ok := parseRGBA(s); has && ok {
			return c
		}
		return d
	}
	if p.HasFollowSystem() {
		l.followSystem = p.GetFollowSystem()
	}
	if p.HasSize() {
		l.size = p.GetSize()
	}
	if p.HasBottomMargin() {
		l.margin = p.GetBottomMargin()
	}
	if p.HasOriginalSize() {
		l.originalSize = p.GetOriginalSize()
	}
	l.font, l.bold, l.edge, l.ass = p.GetFont(), p.GetBold(), p.GetEdge(), p.GetAssOverride()
	l.text = color(p.HasTextColor(), p.GetTextColor(), l.text)
	l.edgeColor = color(p.HasEdgeColor(), p.GetEdgeColor(), l.edgeColor)
	l.backColor = color(p.HasBackgroundColor(), p.GetBackgroundColor(), l.backColor)
	l.originalColor = color(p.HasOriginalColor(), p.GetOriginalColor(), l.originalColor)
	return l
}

// appearance is the look as the server keeps it.
func (l subtitleLook) appearance() *userv1.SubtitleAppearance {
	return userv1.SubtitleAppearance_builder{
		FollowSystem: new(l.followSystem), Size: new(l.size), Font: new(l.font), Bold: new(l.bold),
		TextColor: new(formatRGBA(l.text)), Edge: new(l.edge), EdgeColor: new(formatRGBA(l.edgeColor)),
		BackgroundColor: new(formatRGBA(l.backColor)), BottomMargin: new(l.margin),
		OriginalSize: new(l.originalSize), OriginalColor: new(formatRGBA(l.originalColor)),
		AssOverride: new(l.ass),
	}.Build()
}

func parseRGBA(s string) (uint32, bool) {
	h := strings.TrimPrefix(s, "#")
	if len(h) != 8 {
		return 0, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	return uint32(v), err == nil
}

func formatRGBA(c uint32) string { return fmt.Sprintf("#%08X", c) }

// subtitlePresets are the presets of a look, by their strings' keys.
var subtitlePresets = []string{
	"subtitleStyle.presetStandard", "subtitleStyle.presetLarge", "subtitleStyle.presetHighContrast", "subtitleStyle.presetBoxed",
}

// withPreset is the preset of subtitlePresets at i, keeping the look's
// margin and ASS override.
func (l subtitleLook) withPreset(i int) subtitleLook {
	p := baseSubtitleLook()
	p.followSystem = false
	switch i {
	case 1:
		p.size, p.edge = 1.35, userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE
	case 2:
		p.text, p.bold, p.edge, p.originalColor = 0xFFE600FF, true, userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE, 0xFFF599E6
	case 3:
		p.edge, p.backColor = userv1.SubtitleEdge_SUBTITLE_EDGE_NONE, 0x000000B3
	}
	p.margin, p.ass = l.margin, l.ass
	return p
}

// preset is the index of the look's preset in subtitlePresets, -1 for
// none.
func (l subtitleLook) preset() int {
	for i := range subtitlePresets {
		if !l.followSystem && l.withPreset(i) == l {
			return i
		}
	}
	return -1
}

// stepped is the look a tenth larger or smaller, rounded to 5%.
func (l subtitleLook) stepped(by float32) subtitleLook {
	l.size = float32(math.Round(float64(l.size+by)*20) / 20)
	l.size = min(2, max(0.5, l.size))
	return l
}

// drawn is the look subtitles are drawn in: the default one when it
// follows the system.
func (l subtitleLook) drawn() subtitleLook {
	if !l.followSystem {
		return l
	}
	d := baseSubtitleLook()
	d.size, d.margin, d.ass = l.size, l.margin, l.ass
	d.originalSize, d.originalColor = l.originalSize, l.originalColor
	return d
}

// subtitleFonts names the face of each font on this system, as mpv finds
// it; none for the system's.
func subtitleFonts(goos string) map[userv1.SubtitleFont]string {
	switch goos {
	case "darwin":
		return map[userv1.SubtitleFont]string{
			userv1.SubtitleFont_SUBTITLE_FONT_SANS: "Helvetica Neue", userv1.SubtitleFont_SUBTITLE_FONT_SERIF: "Songti SC",
			userv1.SubtitleFont_SUBTITLE_FONT_ROUNDED: "SF Pro Rounded", userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE: "Menlo",
		}
	case "windows":
		return map[userv1.SubtitleFont]string{
			userv1.SubtitleFont_SUBTITLE_FONT_SANS: "Microsoft YaHei", userv1.SubtitleFont_SUBTITLE_FONT_SERIF: "SimSun",
			userv1.SubtitleFont_SUBTITLE_FONT_ROUNDED: "Microsoft YaHei", userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE: "Consolas",
		}
	}
	return map[userv1.SubtitleFont]string{
		userv1.SubtitleFont_SUBTITLE_FONT_SANS: "sans-serif", userv1.SubtitleFont_SUBTITLE_FONT_SERIF: "serif",
		userv1.SubtitleFont_SUBTITLE_FONT_ROUNDED: "sans-serif", userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE: "monospace",
	}
}

// mpvOptions are the options of mpv that draw subtitles in the look, as
// the core's SubtitleAppearance::mpv_options: mpv sizes in pixels of a
// picture 720 high.
func (l subtitleLook) mpvOptions(goos string) [][2]string {
	l = l.drawn()
	px := func(share float32) string { return strconv.FormatFloat(float64(share)*720, 'f', 1, 64) }
	mpvColor := func(c uint32) string { return fmt.Sprintf("#%02X%06X", c&0xFF, c>>8) }
	size, scale := l.size, float32(1)
	ass := "yes"
	switch l.ass {
	case userv1.AssOverride_ASS_OVERRIDE_SCALE:
		// sub-scale scales text subtitles too, whose size is then the base.
		ass, size, scale = "scale", 1, l.size
	case userv1.AssOverride_ASS_OVERRIDE_FORCE:
		ass = "force"
	}
	border, shadow := edgeSizes(l.edge)
	borderStyle := "outline-and-shadow"
	if l.backColor&0xFF != 0 {
		borderStyle = "background-box"
	}
	o := [][2]string{
		{"sub-font-size", px(subtitleSizeFraction * size)},
		{"sub-margin-y", px(l.margin)},
		{"sub-bold", yesNo(l.bold)},
		{"sub-color", mpvColor(l.text)},
		{"sub-back-color", mpvColor(l.backColor)},
		{"sub-border-style", borderStyle},
		{"sub-outline-size", strconv.FormatFloat(border, 'f', 1, 64)},
		{"sub-outline-color", mpvColor(l.edgeColor)},
		{"sub-shadow-offset", strconv.FormatFloat(shadow, 'f', 1, 64)},
		{"sub-shadow-color", mpvColor(l.edgeColor)},
		{"sub-ass-override", ass},
		{"sub-scale", strconv.FormatFloat(float64(scale), 'f', 2, 64)},
	}
	if f := subtitleFonts(goos)[l.font]; f != "" {
		o = append(o, [2]string{"sub-font", f})
	}
	return o
}

// edgeSizes are the outline and shadow of an edge, in mpv's pixels.
func edgeSizes(e userv1.SubtitleEdge) (border, shadow float64) {
	switch e {
	case userv1.SubtitleEdge_SUBTITLE_EDGE_NONE:
		return 0, 0
	case userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE:
		return 2.5, 0
	case userv1.SubtitleEdge_SUBTITLE_EDGE_DROP_SHADOW:
		return 0, 3
	case userv1.SubtitleEdge_SUBTITLE_EDGE_RAISED, userv1.SubtitleEdge_SUBTITLE_EDGE_DEPRESSED:
		return 1, 1.5
	}
	return 0, 2
}

// deviceKinds are the kinds of device, smallest screen first.
var deviceKinds = []userv1.DeviceKind{
	userv1.DeviceKind_DEVICE_KIND_PHONE, userv1.DeviceKind_DEVICE_KIND_TABLET,
	userv1.DeviceKind_DEVICE_KIND_COMPUTER, userv1.DeviceKind_DEVICE_KIND_TV,
}

// scopeNames are the names of the kinds of device as choices of whose
// look is set.
var scopeNames = map[userv1.DeviceKind]string{
	userv1.DeviceKind_DEVICE_KIND_PHONE:    "subtitleStyle.scopePhone",
	userv1.DeviceKind_DEVICE_KIND_TABLET:   "subtitleStyle.scopeTablet",
	userv1.DeviceKind_DEVICE_KIND_COMPUTER: "subtitleStyle.scopeComputer",
	userv1.DeviceKind_DEVICE_KIND_TV:       "subtitleStyle.scopeTv",
}

// deviceKindNames are the keys of the kinds' names.
var deviceKindNames = map[userv1.DeviceKind]string{
	userv1.DeviceKind_DEVICE_KIND_PHONE:    "subtitleStyle.kindPhone",
	userv1.DeviceKind_DEVICE_KIND_TABLET:   "subtitleStyle.kindTablet",
	userv1.DeviceKind_DEVICE_KIND_COMPUTER: "subtitleStyle.kindComputer",
	userv1.DeviceKind_DEVICE_KIND_TV:       "subtitleStyle.kindTv",
}

// subtitleScope is the devices a look applies to: every device of a kind,
// as the kind's userv1.DeviceKind, or this device alone.
type subtitleScope int32

// scopeDevice is this device alone.
const scopeDevice subtitleScope = -1

// kinds is the kinds of device the look of scope is saved for.
func (s subtitleScope) kinds() []userv1.DeviceKind {
	if s == scopeDevice {
		return nil
	}
	return []userv1.DeviceKind{userv1.DeviceKind(s)}
}

// deviceKind is the kind of this device: a television in TV mode, a
// computer otherwise.
func (a *App) deviceKind() userv1.DeviceKind {
	if a.prefs.TV {
		return userv1.DeviceKind_DEVICE_KIND_TV
	}
	return userv1.DeviceKind_DEVICE_KIND_COMPUTER
}

// ownKindLook is the look this device draws without one of its own: its
// kind's in the account on the first server.
func (a *App) ownKindLook() subtitleLook {
	server := ""
	if len(a.servers) > 0 {
		server = a.servers[0].GetId()
	}
	l, _ := a.kindLook(server, a.deviceKind())
	return l
}

// kindLook is a kind's look in the account on a server, and whether the
// user chose it; its default until the server's is read.
func (a *App) kindLook(server string, kind userv1.DeviceKind) (subtitleLook, bool) {
	for _, d := range a.subtitleLooks[server].GetSubtitleAppearances() {
		if d.GetDeviceKind() == kind {
			return lookOf(d.GetAppearance(), kind), d.GetChosen()
		}
	}
	return defaultSubtitleLook(kind), false
}

// deviceLook is the look this device keeps as its own, if any.
func (a *App) deviceLook() (subtitleLook, bool) {
	if len(a.prefs.SubtitleStyle) == 0 {
		return subtitleLook{}, false
	}
	p := &userv1.SubtitleAppearance{}
	if err := protojson.Unmarshal(a.prefs.SubtitleStyle, p); err != nil {
		return subtitleLook{}, false
	}
	return lookOf(p, a.deviceKind()), true
}

// subtitleLookOf is the look subtitles of a server's videos take: this
// device's own, else its kind's in the account on the server.
func (a *App) subtitleLookOf(server string) subtitleLook {
	if l, ok := a.deviceLook(); ok {
		return l
	}
	l, _ := a.kindLook(server, a.deviceKind())
	return l
}

// subtitleScopeOf is the devices the look shown applies to: this device's
// kind, unless the user picked another.
func (a *App) subtitleScopeOf() subtitleScope {
	if _, ok := a.deviceLook(); ok {
		return scopeDevice
	}
	if a.settingsState.subtitleScope != nil {
		return *a.settingsState.subtitleScope
	}
	return subtitleScope(a.deviceKind())
}

// shownSubtitleLook is the look the settings show for scope: this device's
// own, else that of the kind picked, else this device's kind's.
func (a *App) shownSubtitleLook(server string, scope subtitleScope) subtitleLook {
	if l, ok := a.deviceLook(); ok {
		return l
	}
	if scope == scopeDevice {
		scope = subtitleScope(a.deviceKind())
	}
	l, _ := a.kindLook(server, userv1.DeviceKind(scope))
	return l
}

// loadSubtitleLook reads the looks of the account on a server, and draws
// its players' subtitles in them.
func (a *App) loadSubtitleLook(server string) {
	go func() {
		res, err := a.userService(server).GetCurrentUser(a.ctx, &userv1.GetCurrentUserRequest{})
		if err != nil {
			slog.WarnContext(a.ctx, "read the subtitle appearance", "server", server, "error", err)
			return
		}
		a.opts.Update(func() {
			a.keepSubtitleLooks(server, res.GetUser().GetPlaybackPreferences())
		})
	}()
}

// keepSubtitleLooks keeps the preferences of the account on a server, and
// draws its players' subtitles in their looks.
func (a *App) keepSubtitleLooks(server string, prefs *userv1.PlaybackPreferences) {
	if a.subtitleLooks == nil {
		a.subtitleLooks = map[string]*userv1.PlaybackPreferences{}
	}
	a.subtitleLooks[server] = prefs
	a.restyleSubtitles()
}

// setSubtitleLook keeps l for the devices of scope: this device's own, or
// for a kind in the account on each server; nil
// takes them back to their defaults. It draws subtitles in it.
func (a *App) setSubtitleLook(l *subtitleLook, scope subtitleScope) {
	if scope == scopeDevice {
		if l == nil {
			d := a.ownKindLook()
			l = &d
		}
		b, err := protojson.Marshal(l.appearance())
		if err != nil {
			slog.WarnContext(a.ctx, "keep the subtitle appearance", "error", err)
			return
		}
		a.prefs.SubtitleStyle = json.RawMessage(b)
		a.savePreferences()
		a.restyleSubtitles()
		return
	}
	kinds := scope.kinds()
	var appearance *userv1.SubtitleAppearance
	if l != nil {
		appearance = l.appearance()
	}
	if len(a.prefs.SubtitleStyle) > 0 {
		a.prefs.SubtitleStyle = nil
		a.savePreferences()
	}
	for _, s := range a.servers {
		server := s.GetId()
		// Drawn at once, as the server will answer.
		prefs := proto.CloneOf(a.subtitleLooks[server])
		if prefs == nil {
			prefs = &userv1.PlaybackPreferences{}
		}
		looks := make([]*userv1.DeviceSubtitleAppearance, 0, len(deviceKinds))
		for _, k := range deviceKinds {
			kl, chosen := a.kindLook(server, k)
			if slices.Contains(kinds, k) {
				kl, chosen = defaultSubtitleLook(k), false
				if l != nil {
					kl, chosen = *l, true
				}
			}
			looks = append(looks, userv1.DeviceSubtitleAppearance_builder{DeviceKind: new(k), Appearance: kl.appearance(), Chosen: new(chosen)}.Build())
		}
		prefs.SetSubtitleAppearances(looks)
		a.keepSubtitleLooks(server, prefs)
		go a.saveSubtitleLook(server, kinds, proto.CloneOf(appearance))
	}
}

// saveSubtitleLook gives kinds of device an appearance in the account on a
// server, or nil to take them back to their defaults.
func (a *App) saveSubtitleLook(server string, kinds []userv1.DeviceKind, appearance *userv1.SubtitleAppearance) {
	res, err := a.userService(server).UpdateSubtitleAppearance(a.ctx, userv1.UpdateSubtitleAppearanceRequest_builder{
		DeviceKinds: kinds, Appearance: appearance,
	}.Build())
	if err != nil {
		slog.WarnContext(a.ctx, "save the subtitle appearance", "server", server, "error", err)
		return
	}
	a.opts.Update(func() { a.keepSubtitleLooks(server, res.GetPlaybackPreferences()) })
}

// changeSubtitleLook keeps l where the look subtitles are drawn in is
// kept: this device's own, or its kind's in the account.
func (a *App) changeSubtitleLook(l subtitleLook) {
	scope := subtitleScope(a.deviceKind())
	if _, ok := a.deviceLook(); ok {
		scope = scopeDevice
	}
	a.setSubtitleLook(&l, scope)
}

// restyleSubtitles draws the subtitles of every player in its server's
// look, the secondary subtitle's script written again in it.
func (a *App) restyleSubtitles() {
	for _, p := range a.players {
		if p.secondary.path != "" {
			a.drawSecondary(p)
		} else {
			a.styleSubtitles(p)
		}
	}
}

// styleSubtitles draws a player's subtitles in its server's look, the
// primary raised over the secondary while one shows.
func (a *App) styleSubtitles(p *player) {
	if p.video == nil {
		return
	}
	l := a.subtitleLookOf(p.server)
	for _, o := range l.mpvOptions(goruntime.GOOS) {
		a.setVideo(p, o[0], o[1])
	}
	if p.secondary.path != "" {
		a.setVideo(p, "sub-margin-y", strconv.FormatFloat(l.secondaryMargin(p.secondary.cues), 'f', 1, 64))
	}
}

// subtitleStyleItems builds the subtitle menu's items of the look: its
// size, and an SSA one's styles giving way.
func (a *App) subtitleStyleItems(p *player, track *capiv1.SubtitleTrack) {
	l := a.subtitleLookOf(p.server)
	menuSeparator()
	menuHeading(style.T("subtitleStyle.size") + ": " + percentOf(float64(l.size)))
	if menuChoice(key("look", "smaller"), style.T("subtitleStyle.smaller"), "", false, l.size <= 0.5) {
		a.changeSubtitleLook(l.stepped(-0.1))
	}
	if menuChoice(key("look", "larger"), style.T("subtitleStyle.larger"), "", false, l.size >= 2) {
		a.changeSubtitleLook(l.stepped(0.1))
	}
	if f := strings.ToLower(track.GetFormat()); f == "ass" || f == "ssa" {
		menuSeparator()
		menuHeading(style.T("subtitleStyle.assOverride"))
		for _, o := range assOverrides {
			if menuChoice(key("look", "ass", int32(o.value)), style.T(o.key), "", l.ass == o.value, false) && l.ass != o.value {
				l.ass = o.value
				a.changeSubtitleLook(l)
			}
		}
	}
}

// choice is a value of an enumeration and the key of its label.
type choice[E comparable] struct {
	value E
	key   string
}

var (
	subtitleFontChoices = []choice[userv1.SubtitleFont]{
		{userv1.SubtitleFont_SUBTITLE_FONT_UNSPECIFIED, "subtitleStyle.fontSystem"},
		{userv1.SubtitleFont_SUBTITLE_FONT_SANS, "subtitleStyle.fontSans"},
		{userv1.SubtitleFont_SUBTITLE_FONT_SERIF, "subtitleStyle.fontSerif"},
		{userv1.SubtitleFont_SUBTITLE_FONT_ROUNDED, "subtitleStyle.fontRounded"},
		{userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE, "subtitleStyle.fontMonospace"},
	}
	subtitleEdges = []choice[userv1.SubtitleEdge]{
		{userv1.SubtitleEdge_SUBTITLE_EDGE_UNSPECIFIED, "subtitleStyle.edgeShadow"},
		{userv1.SubtitleEdge_SUBTITLE_EDGE_NONE, "subtitleStyle.edgeNone"},
		{userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE, "subtitleStyle.edgeOutline"},
		{userv1.SubtitleEdge_SUBTITLE_EDGE_DROP_SHADOW, "subtitleStyle.edgeDropShadow"},
		{userv1.SubtitleEdge_SUBTITLE_EDGE_RAISED, "subtitleStyle.edgeRaised"},
		{userv1.SubtitleEdge_SUBTITLE_EDGE_DEPRESSED, "subtitleStyle.edgeDepressed"},
	}
	assOverrides = []choice[userv1.AssOverride]{
		{userv1.AssOverride_ASS_OVERRIDE_UNSPECIFIED, "subtitleStyle.assKeep"},
		{userv1.AssOverride_ASS_OVERRIDE_SCALE, "subtitleStyle.assScale"},
		{userv1.AssOverride_ASS_OVERRIDE_FORCE, "subtitleStyle.assForce"},
	}
	// subtitleColors are the colors offered, RRGGBB.
	subtitleColors = []choice[uint32]{
		{0xFFFFFF, "subtitleStyle.colorWhite"},
		{0xFFE600, "subtitleStyle.colorYellow"},
		{0x00E5FF, "subtitleStyle.colorCyan"},
		{0x30D158, "subtitleStyle.colorGreen"},
		{0xFF4FD8, "subtitleStyle.colorMagenta"},
		{0xFF453A, "subtitleStyle.colorRed"},
		{0x0A84FF, "subtitleStyle.colorBlue"},
		{0x8E8E93, "subtitleStyle.colorGray"},
		{0x000000, "subtitleStyle.colorBlack"},
	}
)

// chooseOf builds a choice among an enumeration's values.
func chooseOf[E comparable](label string, value *E, list []choice[E], onChange ...func(E)) {
	labels := make([]string, len(list))
	for i, e := range list {
		labels[i] = style.T(e.key)
	}
	i := max(0, slices.IndexFunc(list, func(e choice[E]) bool { return e.value == *value }))
	choose(label, &i, labels, func(i int) {
		*value = list[i].value
		if len(onChange) > 0 && onChange[0] != nil {
			onChange[0](*value)
		}
	})
}

// choosePercent builds a choice of a share among steps from lo to hi.
func choosePercent(label string, value *float32, lo, hi, step float32, onChange ...func(float32)) {
	var values []float32
	var labels []string
	for v := lo; v <= hi+step/2; v += step {
		v = float32(math.Round(float64(v)*100) / 100)
		values, labels = append(values, v), append(labels, percentOf(float64(v)))
	}
	i := slices.IndexFunc(values, func(v float32) bool { return math.Abs(float64(v-*value)) < float64(step)/2 })
	if i < 0 {
		values, labels = append(values, *value), append(labels, percentOf(float64(*value)))
		i = len(values) - 1
	}
	choose(label, &i, labels, func(i int) {
		*value = values[i]
		if len(onChange) > 0 && onChange[0] != nil {
			onChange[0](*value)
		}
	})
}

// chooseColor builds the choices of a color and its opacity, RRGGBBAA.
func chooseColor(g *settingsGroup, label string, color *uint32, onChange ...func(uint32)) {
	var cb func(uint32)
	if len(onChange) > 0 {
		cb = onChange[0]
	}
	g.row(label, "", nil, func() {
		rgb := *color >> 8
		list := subtitleColors
		if !slices.ContainsFunc(list, func(e choice[uint32]) bool { return e.value == rgb }) {
			list = append(slices.Clone(list), choice[uint32]{rgb, ""})
		}
		chooseOf(label, &rgb, list, func(rgb uint32) {
			*color = rgb<<8 | *color&0xFF
			if cb != nil {
				cb(*color)
			}
		})
	})
	g.row(style.T("subtitleStyle.opacity"), "", nil, func() {
		alpha := float32(*color&0xFF) / 255
		choosePercent(style.T("subtitleStyle.opacity"), &alpha, 0, 1, 0.1, func(alpha float32) {
			*color = *color&^0xFF | uint32(math.Round(float64(alpha)*255))
			if cb != nil {
				cb(*color)
			}
		})
	})
}

// subtitleStyleSection builds how subtitles look: the kind of device
// whose look is set over its preview, with Restore Defaults beside the
// title; the system's style, a preset, size and position; the text and
// background on request; the secondary subtitle and SSA subtitles.
func (a *App) subtitleStyleSection() {
	server := ""
	if len(a.servers) > 0 {
		server = a.servers[0].GetId()
		if _, ok := a.subtitleLooks[server]; !ok && !a.settingsState.subtitleLookLoading {
			a.settingsState.subtitleLookLoading = true
			a.loadSubtitleLook(server)
		}
	}
	kind := a.deviceKind()
	kindName := style.T(deviceKindNames[kind])
	scope := a.subtitleScopeOf()
	l := a.shownSubtitleLook(server, scope)
	apply := func(fn func(*subtitleLook)) {
		next := l
		fn(&next)
		a.setSubtitleLook(&next, scope)
	}
	previewKind := kind
	if scope != scopeDevice {
		previewKind = userv1.DeviceKind(scope)
	}
	reset0 := func() {
		titleLink(style.T("subtitleStyle.reset"), !a.subtitleResettable(server, scope), func() {
			a.setSubtitleLook(nil, scope)
		})
	}
	groupWith("look", style.T("subtitleStyle.title"), reset0, style.T("subtitleStyle.scopeHint", "kind", kindName), func(g *settingsGroup) {
		ui.Column().Key("preview").Style(mygostyle.Padding(16), mygostyle.Gap(16), mygostyle.Align(mygostyle.Center)).Children(func() {
			// In the order offered: each kind, this device.
			order := make([]subtitleScope, 0, len(deviceKinds)+1)
			labels := make([]string, 0, len(deviceKinds)+1)
			for _, k := range deviceKinds {
				order = append(order, subtitleScope(k))
				labels = append(labels, style.T(scopeNames[k]))
			}
			order = append(order, scopeDevice)
			labels = append(labels, style.T("subtitleStyle.scopeDeviceShort"))
			i := slices.Index(order, scope)
			chosen := i
			segmented(&chosen, labels...)
			if chosen != i && chosen >= 0 {
				a.changeSubtitleScope(order[chosen])
			}
			subtitlePreview(l, previewKind)
		})
	})
	group("basics", "", "", func(g *settingsGroup) {
		follow := l.followSystem
		g.switchRow(style.T("subtitleStyle.followSystem"), "", &follow, func(on bool) {
			apply(func(x *subtitleLook) {
				x.followSystem = on
				if !on {
					*x = x.withPreset(0)
				}
			})
		})
		if !l.followSystem {
			g.row(style.T("subtitleStyle.preset"), "", nil, func() {
				labels := make([]string, len(subtitlePresets), len(subtitlePresets)+1)
				for i, k := range subtitlePresets {
					labels[i] = style.T(k)
				}
				i := l.preset()
				if i < 0 {
					labels, i = append(labels, style.T("subtitleStyle.presetCustom")), len(labels)
				}
				choose(style.T("subtitleStyle.preset"), &i, labels, func(i int) {
					if i < len(subtitlePresets) {
						apply(func(x *subtitleLook) { *x = x.withPreset(i) })
					}
				})
			})
		}
		g.row(style.T("subtitleStyle.size"), "", nil, func() {
			v := l.size
			choosePercent(style.T("subtitleStyle.size"), &v, 0.5, 2, 0.1, func(v float32) {
				apply(func(x *subtitleLook) { x.size = v })
			})
		})
		g.row(style.T("subtitleStyle.position"), "", nil, func() {
			v := l.margin
			choosePercent(style.T("subtitleStyle.position"), &v, 0, 0.3, 0.02, func(v float32) {
				apply(func(x *subtitleLook) { x.margin = v })
			})
		})
	})
	if !l.followSystem {
		group("more", "", "", func(g *settingsGroup) {
			more := &a.settingsState.subtitleLookMore
			g.disclosure(style.T("subtitleStyle.textBackground"), more)
			if !*more {
				return
			}
			g.row(style.T("subtitleStyle.font"), "", nil, func() {
				v := l.font
				chooseOf(style.T("subtitleStyle.font"), &v, subtitleFontChoices, func(v userv1.SubtitleFont) {
					apply(func(x *subtitleLook) { x.font = v })
				})
			})
			bold := l.bold
			g.switchRow(style.T("subtitleStyle.bold"), "", &bold, func(on bool) {
				apply(func(x *subtitleLook) { x.bold = on })
			})
			textColor := l.text
			chooseColor(g, style.T("subtitleStyle.color"), &textColor, func(v uint32) {
				apply(func(x *subtitleLook) { x.text = v })
			})
			g.row(style.T("subtitleStyle.edge"), "", nil, func() {
				v := l.edge
				chooseOf(style.T("subtitleStyle.edge"), &v, subtitleEdges, func(v userv1.SubtitleEdge) {
					apply(func(x *subtitleLook) { x.edge = v })
				})
			})
			if l.edge != userv1.SubtitleEdge_SUBTITLE_EDGE_NONE {
				edgeColor := l.edgeColor
				chooseColor(g, style.T("subtitleStyle.edgeColor"), &edgeColor, func(v uint32) {
					apply(func(x *subtitleLook) { x.edgeColor = v })
				})
			}
			backColor := l.backColor
			chooseColor(g, style.T("subtitleStyle.background"), &backColor, func(v uint32) {
				apply(func(x *subtitleLook) { x.backColor = v })
			})
		})
	}
	group("secondary", "", style.T("subtitleStyle.secondaryFooter"), func(g *settingsGroup) {
		g.row(style.T("subtitleStyle.secondarySize"), "", nil, func() {
			v := l.originalSize
			choosePercent(style.T("subtitleStyle.secondarySize"), &v, 0.5, 1, 0.05, func(v float32) {
				apply(func(x *subtitleLook) { x.originalSize = v })
			})
		})
		origColor := l.originalColor
		chooseColor(g, style.T("subtitleStyle.secondaryColor"), &origColor, func(v uint32) {
			apply(func(x *subtitleLook) { x.originalColor = v })
		})
	})
	group("ass", "", style.T("subtitleStyle.assFooter"), func(g *settingsGroup) {
		g.row(style.T("subtitleStyle.ass"), "", nil, func() {
			v := l.ass
			chooseOf(style.T("subtitleStyle.ass"), &v, assOverrides, func(v userv1.AssOverride) {
				apply(func(x *subtitleLook) { x.ass = v })
			})
		})
	})
}

// changeSubtitleScope shows the look of other devices: a kind's its own;
// this device alone starts from the look it draws, its kind's.
func (a *App) changeSubtitleScope(next subtitleScope) {
	a.settingsState.subtitleScope = nil
	if next != scopeDevice {
		a.settingsState.subtitleScope = &next
	}
	switch next {
	case scopeDevice:
		l := a.ownKindLook()
		a.setSubtitleLook(&l, scopeDevice)
	default:
		a.prefs.SubtitleStyle = nil
		a.savePreferences()
		a.restyleSubtitles()
	}
}

// subtitleResettable tells whether restoring the defaults of scope
// changes the looks.
func (a *App) subtitleResettable(server string, scope subtitleScope) bool {
	switch scope {
	case scopeDevice:
		l, _ := a.deviceLook()
		return l != a.ownKindLook()
	}
	for _, k := range scope.kinds() {
		if _, chosen := a.kindLook(server, k); chosen {
			return true
		}
	}
	return false
}

// subtitlePreview builds a picture with a primary and a secondary cue drawn in the
// look, as the player draws it.
func subtitlePreview(l subtitleLook, kind userv1.DeviceKind) {
	l = l.drawn()
	rgba := func(c uint32) mygostyle.Color {
		return mygostyle.RGBA(uint8(c>>24), uint8(c>>16), uint8(c>>8), float32(c&0xFF)/255)
	}
	// The kind's screen, its picture fit to it.
	sc := previewScreens[kind]
	if sc.ratio == 0 {
		sc = previewScreens[userv1.DeviceKind_DEVICE_KIND_COMPUTER]
	}
	const screenHeight = 240
	innerW, innerH := screenHeight*sc.ratio-2*sc.bezel, float32(screenHeight)-2*sc.bezel
	width, height := innerW, innerW*9/16
	if sc.ratio > 16.0/9 {
		width, height = innerH*16/9, innerH
	}
	size := float32(height) * subtitleSizeFraction * l.size
	font := subtitleFonts(goruntime.GOOS)[l.font]
	line := func(text string, size float32, color uint32) {
		attrs := []mygostyle.Attr{mygostyle.FontSize(size), mygostyle.TextColor(rgba(color)), mygostyle.TextAlign(mygostyle.Center)}
		if font != "" {
			attrs = append(attrs, mygostyle.Font(font))
		}
		if l.bold {
			attrs = append(attrs, mygostyle.FontWeight(mygostyle.Bold))
		}
		if l.backColor&0xFF != 0 {
			attrs = append(attrs, mygostyle.TextBackground(rgba(l.backColor)))
		}
		edge := rgba(l.edgeColor)
		switch l.edge {
		case userv1.SubtitleEdge_SUBTITLE_EDGE_UNSPECIFIED:
			attrs = append(attrs, ui.TextShadow(0, 1, 4, edge))
		case userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE:
			attrs = append(attrs, ui.TextStroke(size/12, edge))
		case userv1.SubtitleEdge_SUBTITLE_EDGE_DROP_SHADOW:
			attrs = append(attrs, ui.TextShadow(size/14, size/14, 0, edge))
		case userv1.SubtitleEdge_SUBTITLE_EDGE_RAISED:
			attrs = append(attrs, ui.TextShadow(-1, -1, 0, mygostyle.RGBA(255, 255, 255, 0.6)), ui.TextShadow(1, 1, 0, edge))
		case userv1.SubtitleEdge_SUBTITLE_EDGE_DEPRESSED:
			attrs = append(attrs, ui.TextShadow(1, 1, 0, mygostyle.RGBA(255, 255, 255, 0.6)), ui.TextShadow(-1, -1, 0, edge))
		}
		ui.Text(text).Style(attrs...)
	}
	ui.Column().Key("preview-device").Style(mygostyle.Width(screenHeight*sc.ratio), mygostyle.Height(screenHeight), mygostyle.Radius(sc.radius), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(mygostyle.RGB(0x17, 0x17, 0x17)), mygostyle.Padding(sc.bezel)).Children(func() {
		ui.Column().Key("preview-screen").Style(mygostyle.Width(innerW), mygostyle.Height(innerH), mygostyle.Radius(max(sc.radius-sc.bezel, 2)), mygostyle.Overflow(mygostyle.Clip), mygostyle.Background(mygostyle.RGB(0, 0, 0)), mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center)).Children(func() {
			ui.Column().Key("preview").Style(mygostyle.Width(width), mygostyle.Height(height), ui.GradientFill(ui.LinearGradient{From: mygostyle.RGB(0x2C, 0x3E, 0x50), To: mygostyle.RGB(0x4C, 0xA1, 0xAF), Angle: 135}), mygostyle.Justify(mygostyle.End), mygostyle.Align(mygostyle.Center), mygostyle.Padding(0, 12, height*l.margin, 12)).Children(func() {
				line(style.T("subtitleStyle.previewPrimary"), size, l.text)
				line(style.T("subtitleStyle.previewSecondary"), size*l.originalSize, l.originalColor)
			})
		})
	})
}

// previewScreen is the screen of a kind of device as the subtitle preview
// draws it: its width over its height, and its bezel's width and corners.
type previewScreen struct{ ratio, bezel, radius float32 }

// previewScreens is each kind's screen: a phone and a tablet held sideways,
// a computer's display and a television.
var previewScreens = map[userv1.DeviceKind]previewScreen{
	userv1.DeviceKind_DEVICE_KIND_PHONE:    {19.5 / 9, 8, 30},
	userv1.DeviceKind_DEVICE_KIND_TABLET:   {4.0 / 3, 14, 22},
	userv1.DeviceKind_DEVICE_KIND_COMPUTER: {16.0 / 10, 8, 12},
	userv1.DeviceKind_DEVICE_KIND_TV:       {16.0 / 9, 5, 5},
}
