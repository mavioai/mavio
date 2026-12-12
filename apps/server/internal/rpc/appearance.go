package rpc

import (
	"strings"

	"github.com/mavioai/mavio/libs/core"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
)

var subtitleFonts = map[core.SubtitleFont]userv1.SubtitleFont{
	core.SubtitleFontSystem:    userv1.SubtitleFont_SUBTITLE_FONT_UNSPECIFIED,
	core.SubtitleFontSans:      userv1.SubtitleFont_SUBTITLE_FONT_SANS,
	core.SubtitleFontSerif:     userv1.SubtitleFont_SUBTITLE_FONT_SERIF,
	core.SubtitleFontRounded:   userv1.SubtitleFont_SUBTITLE_FONT_ROUNDED,
	core.SubtitleFontMonospace: userv1.SubtitleFont_SUBTITLE_FONT_MONOSPACE,
}

var subtitleEdges = map[core.SubtitleEdge]userv1.SubtitleEdge{
	core.SubtitleEdgeShadow:     userv1.SubtitleEdge_SUBTITLE_EDGE_UNSPECIFIED,
	core.SubtitleEdgeNone:       userv1.SubtitleEdge_SUBTITLE_EDGE_NONE,
	core.SubtitleEdgeOutline:    userv1.SubtitleEdge_SUBTITLE_EDGE_OUTLINE,
	core.SubtitleEdgeDropShadow: userv1.SubtitleEdge_SUBTITLE_EDGE_DROP_SHADOW,
	core.SubtitleEdgeRaised:     userv1.SubtitleEdge_SUBTITLE_EDGE_RAISED,
	core.SubtitleEdgeDepressed:  userv1.SubtitleEdge_SUBTITLE_EDGE_DEPRESSED,
}

var assOverrides = map[core.ASSOverride]userv1.AssOverride{
	core.ASSKeep:  userv1.AssOverride_ASS_OVERRIDE_UNSPECIFIED,
	core.ASSScale: userv1.AssOverride_ASS_OVERRIDE_SCALE,
	core.ASSForce: userv1.AssOverride_ASS_OVERRIDE_FORCE,
}

var deviceKinds = map[core.DeviceKind]userv1.DeviceKind{
	core.DevicePhone:    userv1.DeviceKind_DEVICE_KIND_PHONE,
	core.DeviceTablet:   userv1.DeviceKind_DEVICE_KIND_TABLET,
	core.DeviceComputer: userv1.DeviceKind_DEVICE_KIND_COMPUTER,
	core.DeviceTV:       userv1.DeviceKind_DEVICE_KIND_TV,
}

// appearancesToProto converts the subtitle appearance of every device
// kind, the kinds' defaults where the user chose none.
func appearancesToProto(p core.PlaybackPreferences) []*userv1.DeviceSubtitleAppearance {
	out := make([]*userv1.DeviceSubtitleAppearance, 0, len(core.DeviceKinds))
	for _, kind := range core.DeviceKinds {
		a, chosen := p.SubtitleAppearance(kind)
		out = append(out, userv1.DeviceSubtitleAppearance_builder{
			DeviceKind: new(deviceKinds[kind]), Appearance: appearanceToProto(a), Chosen: &chosen,
		}.Build())
	}
	return out
}

// appearanceToProto converts a subtitle appearance with every field set.
func appearanceToProto(v core.SubtitleAppearance) *userv1.SubtitleAppearance {
	return userv1.SubtitleAppearance_builder{
		FollowSystem:    &v.FollowSystem,
		Size:            new(float32(v.Size)),
		Font:            new(subtitleFonts[v.Font]),
		Bold:            &v.Bold,
		TextColor:       &v.TextColor,
		Edge:            new(subtitleEdges[v.Edge]),
		EdgeColor:       &v.EdgeColor,
		BackgroundColor: &v.BackgroundColor,
		BottomMargin:    new(float32(v.BottomMargin)),
		OriginalSize:    new(float32(v.SecondarySize)),
		OriginalColor:   &v.SecondaryColor,
		AssOverride:     new(assOverrides[v.ASSOverride]),
	}.Build()
}

// appearanceFromProto converts a subtitle appearance, the fields p does
// not set taken from old. Colors are kept upper case.
func appearanceFromProto(p *userv1.SubtitleAppearance, old core.SubtitleAppearance) core.SubtitleAppearance {
	v := old
	if p.HasFollowSystem() {
		v.FollowSystem = p.GetFollowSystem()
	}
	if p.HasSize() {
		v.Size = rounded(p.GetSize())
	}
	if p.HasFont() {
		v.Font = key(subtitleFonts, p.GetFont())
	}
	if p.HasBold() {
		v.Bold = p.GetBold()
	}
	if p.HasTextColor() {
		v.TextColor = strings.ToUpper(p.GetTextColor())
	}
	if p.HasEdge() {
		v.Edge = key(subtitleEdges, p.GetEdge())
	}
	if p.HasEdgeColor() {
		v.EdgeColor = strings.ToUpper(p.GetEdgeColor())
	}
	if p.HasBackgroundColor() {
		v.BackgroundColor = strings.ToUpper(p.GetBackgroundColor())
	}
	if p.HasBottomMargin() {
		v.BottomMargin = rounded(p.GetBottomMargin())
	}
	if p.HasOriginalSize() {
		v.SecondarySize = rounded(p.GetOriginalSize())
	}
	if p.HasOriginalColor() {
		v.SecondaryColor = strings.ToUpper(p.GetOriginalColor())
	}
	if p.HasAssOverride() {
		v.ASSOverride = key(assOverrides, p.GetAssOverride())
	}
	return v
}

// rounded returns a share sent as a float32 to three decimals, so that
// 0.75 is not stored as 0.75000001.
func rounded(f float32) float64 {
	return float64(int64(float64(f)*1000+0.5)) / 1000
}

// key returns the key of m whose value is v, the zero key for none.
func key[K comparable, V comparable](m map[K]V, v V) K {
	for k, w := range m {
		if w == v {
			return k
		}
	}
	var zero K
	return zero
}
