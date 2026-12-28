package app

import (
	mygostyle "github.com/egoist/mygo/style"

	capiv1 "github.com/mavioai/mavio/libs/client-rust/capi/gen/mavio/capi/v1"
)

// playerPalette holds the cinema-calibrated OSD colors for video playback.
// Pure #FFFFFF over dark-room video causes glare and local-dimming blooming,
// and during HDR playback SDR graphics white is boosted to high nit levels.
// sdrPlayerPalette caps foreground white around ~82% sRGB (~63% linear light),
// and hdrPlayerPalette attenuates further to ~68% sRGB (~43% linear light).
type playerPalette struct {
	inkPrimary      mygostyle.Color
	inkSecondary    mygostyle.Color
	inkMuted        mygostyle.Color
	focusSurface    mygostyle.Color
	onFocus         mygostyle.Color
	selectedSurface mygostyle.Color
	selectedBorder  mygostyle.Color
	tileSurface     mygostyle.Color
	tileHover       mygostyle.Color
	cardPlaceholder mygostyle.Color
	glass           mygostyle.Color
	glassBorder     mygostyle.Color
	scrimTop        mygostyle.Color
	scrimMid        mygostyle.Color
	scrimBottom     mygostyle.Color
	trackBg         mygostyle.Color
	trackPlayed     mygostyle.Color
	scrubberThumb   mygostyle.Color
	seekAccent      mygostyle.Color
	accentBadge     mygostyle.Color
	ratingGold      mygostyle.Color
	spinner         mygostyle.Color
	focusBorder     mygostyle.Color
	badgeFill       mygostyle.Color
	badgeBorder     mygostyle.Color
	shadowColor     mygostyle.Color
}

var sdrPlayerPalette = playerPalette{
	inkPrimary:      mygostyle.RGB(0xd0, 0xd0, 0xd6),
	inkSecondary:    mygostyle.RGBA(0xc4, 0xc4, 0xcc, 0.72),
	inkMuted:        mygostyle.RGBA(0xb4, 0xb4, 0xbc, 0.53),
	focusSurface:    mygostyle.RGB(0xc6, 0xc6, 0xce),
	onFocus:         mygostyle.RGB(0x10, 0x10, 0x12),
	selectedSurface: mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.14),
	selectedBorder:  mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.16),
	tileSurface:     mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.06),
	tileHover:       mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.12),
	cardPlaceholder: mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.05),
	glass:           mygostyle.RGBA(0x11, 0x11, 0x14, 0.85),
	glassBorder:     mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.08),
	scrimTop:        mygostyle.RGBA(0x08, 0x08, 0x0a, 0.40),
	scrimMid:        mygostyle.RGBA(0x08, 0x08, 0x0a, 0.60),
	scrimBottom:     mygostyle.RGBA(0x08, 0x08, 0x0a, 0.92),
	trackBg:         mygostyle.RGBA(0xc4, 0xc4, 0xcc, 0.16),
	trackPlayed:     mygostyle.RGB(0xbe, 0xbe, 0xc6),
	scrubberThumb:   mygostyle.RGB(0xd2, 0xd2, 0xd8),
	seekAccent:      mygostyle.RGBA(0xe0, 0x8b, 0x14, 0.72),
	accentBadge:     mygostyle.RGB(0xd4, 0x84, 0x14),
	ratingGold:      mygostyle.RGB(0xd4, 0xad, 0x2b),
	spinner:         mygostyle.RGBA(0xc4, 0xc4, 0xcc, 0.72),
	focusBorder:     mygostyle.RGB(0xc6, 0xc6, 0xce),
	badgeFill:       mygostyle.RGBA(0xd0, 0xd0, 0xd6, 0.08),
	badgeBorder:     mygostyle.RGBA(0xc4, 0xc4, 0xcc, 0.21),
	shadowColor:     mygostyle.RGBA(0x00, 0x00, 0x00, 0.60),
}

var hdrPlayerPalette = playerPalette{
	inkPrimary:      mygostyle.RGB(0xae, 0xae, 0xb6),
	inkSecondary:    mygostyle.RGBA(0xa2, 0xa2, 0xaa, 0.69),
	inkMuted:        mygostyle.RGBA(0x94, 0x94, 0x9c, 0.51),
	focusSurface:    mygostyle.RGB(0xa2, 0xa2, 0xaa),
	onFocus:         mygostyle.RGB(0x0d, 0x0d, 0x10),
	selectedSurface: mygostyle.RGBA(0xae, 0xae, 0xb6, 0.13),
	selectedBorder:  mygostyle.RGBA(0xae, 0xae, 0xb6, 0.14),
	tileSurface:     mygostyle.RGBA(0xae, 0xae, 0xb6, 0.055),
	tileHover:       mygostyle.RGBA(0xae, 0xae, 0xb6, 0.10),
	cardPlaceholder: mygostyle.RGBA(0xae, 0xae, 0xb6, 0.04),
	glass:           mygostyle.RGBA(0x0e, 0x0e, 0x11, 0.89),
	glassBorder:     mygostyle.RGBA(0xae, 0xae, 0xb6, 0.08),
	scrimTop:        mygostyle.RGBA(0x06, 0x06, 0x08, 0.44),
	scrimMid:        mygostyle.RGBA(0x06, 0x06, 0x08, 0.64),
	scrimBottom:     mygostyle.RGBA(0x06, 0x06, 0x08, 0.93),
	trackBg:         mygostyle.RGBA(0xa2, 0xa2, 0xaa, 0.14),
	trackPlayed:     mygostyle.RGB(0x9c, 0x9c, 0xa4),
	scrubberThumb:   mygostyle.RGB(0xb0, 0xb0, 0xb8),
	seekAccent:      mygostyle.RGBA(0xba, 0x74, 0x12, 0.60),
	accentBadge:     mygostyle.RGB(0xb0, 0x6e, 0x12),
	ratingGold:      mygostyle.RGB(0xb4, 0x92, 0x26),
	spinner:         mygostyle.RGBA(0xa2, 0xa2, 0xaa, 0.65),
	focusBorder:     mygostyle.RGB(0xa2, 0xa2, 0xaa),
	badgeFill:       mygostyle.RGBA(0xae, 0xae, 0xb6, 0.07),
	badgeBorder:     mygostyle.RGBA(0xa2, 0xa2, 0xaa, 0.19),
	shadowColor:     mygostyle.RGBA(0x00, 0x00, 0x00, 0.68),
}

// playerPaletteOf returns the cinema OSD palette for p, switching to HDR
// attenuation when playing an HDR source without transcoding.
func (a *App) playerPaletteOf(p *player) playerPalette {
	if p != nil && p.playback.GetKind() != capiv1.PlayKind_PLAY_KIND_TRANSCODE {
		if v := videoOf(a.playedSource(p)); v != nil && rangeNames[v.GetRange()] != "" {
			return hdrPlayerPalette
		}
	}
	return sdrPlayerPalette
}
