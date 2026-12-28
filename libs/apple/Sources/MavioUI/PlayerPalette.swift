import SwiftUI

/// Cinema-calibrated OSD palette for video playback across iPhone, iPad and Apple TV.
///
/// Pure `#FFFFFF` over dark-room video causes glare and local-dimming blooming,
/// and during HDR10/HLG/Dolby Vision playback displays boost SDR graphics white
/// to high nit levels. Following ITU-R BT.2408 graphics-white guidance and
/// dark-room cinema player practice, ``sdr`` caps foreground white around ~82%
/// sRGB (~63% linear light) and ``hdr`` attenuates further to ~68% sRGB (~43%
/// linear light) while preserving >7.5:1 contrast over deeper scrims and glass.
public struct PlayerPalette: Sendable, Equatable {
    /// Primary foreground ink for titles, icons and timestamps.
    public let inkPrimary: Color
    /// Secondary foreground ink for subtitles, metadata and inactive controls.
    public let inkSecondary: Color
    /// Muted foreground ink for section labels and hints.
    public let inkMuted: Color
    /// Filled focus surface for compact buttons, chips and tabs.
    public let focusSurface: Color
    /// Foreground ink drawn over ``focusSurface``.
    public let onFocus: Color
    /// Dark elevated focus surface for wide option rows.
    public let rowFocusSurface: Color
    /// Subtle highlight border for wide focused rows.
    public let rowFocusBorder: Color
    /// Fill for currently selected (unfocused) items.
    public let selectedSurface: Color
    /// Border for currently selected (unfocused) items.
    public let selectedBorder: Color
    /// Subtle fill for unfocused interactive tiles and pills.
    public let tileSurface: Color
    /// Placeholder surface behind unloaded artwork cards.
    public let cardPlaceholder: Color
    /// Frosted dark panel fill for HUDs, sheets and overlays.
    public let glass: Color
    /// Subtle rim border around ``glass`` containers.
    public let glassBorder: Color
    /// Top edge gradient opacity behind the top HUD row.
    public let scrimTop: Color
    /// Mid-stop gradient opacity for the bottom HUD scrim.
    public let scrimMid: Color
    /// Bottom edge gradient opacity behind the bottom HUD controls.
    public let scrimBottom: Color
    /// Unfilled timeline track color.
    public let trackBg: Color
    /// Played timeline fill color.
    public let trackPlayed: Color
    /// Scrubber thumb knob color.
    public let scrubberThumb: Color
    /// Subtle accent glow when the timeline is focused or scrubbing.
    public let seekAccent: Color
    /// Highlight border for active thumbnails and Up Next artwork.
    public let accentBorder: Color
    /// Accent fill for active status badges such as "Playing".
    public let accentBadge: Color
    /// Warm gold color for star ratings.
    public let ratingGold: Color
    /// Loading spinner tint.
    public let spinner: Color
    /// Outer focus ring color for artwork cards and tabs.
    public let focusBorder: Color
    /// Translucent fill for codec/resolution badges.
    public let badgeFill: Color
    /// Hairline border for codec/resolution badges.
    public let badgeBorder: Color
    /// Drop shadow color behind OSD typography and icons.
    public let shadowColor: Color

    /// Cinema-calibrated palette for SDR playback.
    public static let sdr = PlayerPalette(
        inkPrimary: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0),
        inkSecondary: Color(red: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0).opacity(0.72),
        inkMuted: Color(red: 0xB4 / 255.0, green: 0xB4 / 255.0, blue: 0xBC / 255.0).opacity(0.53),
        focusSurface: Color(red: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0),
        onFocus: Color(red: 0x10 / 255.0, green: 0x10 / 255.0, blue: 0x12 / 255.0),
        rowFocusSurface: Color(red: 0x28 / 255.0, green: 0x28 / 255.0, blue: 0x2E / 255.0),
        rowFocusBorder: Color(red: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0),
        selectedSurface: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.14),
        selectedBorder: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.16),
        tileSurface: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.06),
        cardPlaceholder: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.05),
        glass: Color(red: 0x11 / 255.0, green: 0x11 / 255.0, blue: 0x14 / 255.0).opacity(0.85),
        glassBorder: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.08),
        scrimTop: Color(red: 0x08 / 255.0, green: 0x08 / 255.0, blue: 0x0A / 255.0).opacity(0.40),
        scrimMid: Color(red: 0x08 / 255.0, green: 0x08 / 255.0, blue: 0x0A / 255.0).opacity(0.60),
        scrimBottom: Color(red: 0x08 / 255.0, green: 0x08 / 255.0, blue: 0x0A / 255.0).opacity(0.92),
        trackBg: Color(red: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0).opacity(0.16),
        trackPlayed: Color(red: 0xBE / 255.0, green: 0xBE / 255.0, blue: 0xC6 / 255.0),
        scrubberThumb: Color(red: 0xD2 / 255.0, green: 0xD2 / 255.0, blue: 0xD8 / 255.0),
        seekAccent: Color(red: 0xE0 / 255.0, green: 0x8B / 255.0, blue: 0x14 / 255.0).opacity(0.72),
        accentBorder: Color(red: 0xD4 / 255.0, green: 0x84 / 255.0, blue: 0x14 / 255.0),
        accentBadge: Color(red: 0xD4 / 255.0, green: 0x84 / 255.0, blue: 0x14 / 255.0),
        ratingGold: Color(red: 0xD4 / 255.0, green: 0xAD / 255.0, blue: 0x2B / 255.0),
        spinner: Color(red: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0).opacity(0.72),
        focusBorder: Color(red: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0),
        badgeFill: Color(red: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0).opacity(0.08),
        badgeBorder: Color(red: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0).opacity(0.21),
        shadowColor: Color.black.opacity(0.60)
    )

    /// Cinema-calibrated palette for HDR10, HLG and Dolby Vision playback.
    public static let hdr = PlayerPalette(
        inkPrimary: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0),
        inkSecondary: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0).opacity(0.69),
        inkMuted: Color(red: 0x94 / 255.0, green: 0x94 / 255.0, blue: 0x9C / 255.0).opacity(0.51),
        focusSurface: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0),
        onFocus: Color(red: 0x0D / 255.0, green: 0x0D / 255.0, blue: 0x10 / 255.0),
        rowFocusSurface: Color(red: 0x22 / 255.0, green: 0x22 / 255.0, blue: 0x27 / 255.0),
        rowFocusBorder: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0),
        selectedSurface: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.13),
        selectedBorder: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.14),
        tileSurface: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.055),
        cardPlaceholder: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.04),
        glass: Color(red: 0x0E / 255.0, green: 0x0E / 255.0, blue: 0x11 / 255.0).opacity(0.89),
        glassBorder: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.08),
        scrimTop: Color(red: 0x06 / 255.0, green: 0x06 / 255.0, blue: 0x08 / 255.0).opacity(0.44),
        scrimMid: Color(red: 0x06 / 255.0, green: 0x06 / 255.0, blue: 0x08 / 255.0).opacity(0.64),
        scrimBottom: Color(red: 0x06 / 255.0, green: 0x06 / 255.0, blue: 0x08 / 255.0).opacity(0.93),
        trackBg: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0).opacity(0.14),
        trackPlayed: Color(red: 0x9C / 255.0, green: 0x9C / 255.0, blue: 0xA4 / 255.0),
        scrubberThumb: Color(red: 0xB0 / 255.0, green: 0xB0 / 255.0, blue: 0xB8 / 255.0),
        seekAccent: Color(red: 0xBA / 255.0, green: 0x74 / 255.0, blue: 0x12 / 255.0).opacity(0.60),
        accentBorder: Color(red: 0xB0 / 255.0, green: 0x6E / 255.0, blue: 0x12 / 255.0),
        accentBadge: Color(red: 0xB0 / 255.0, green: 0x6E / 255.0, blue: 0x12 / 255.0),
        ratingGold: Color(red: 0xB4 / 255.0, green: 0x92 / 255.0, blue: 0x26 / 255.0),
        spinner: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0).opacity(0.65),
        focusBorder: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0),
        badgeFill: Color(red: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0).opacity(0.07),
        badgeBorder: Color(red: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0).opacity(0.19),
        shadowColor: Color.black.opacity(0.68)
    )

    /// Returns ``hdr`` when `hdr` is true, else ``sdr``.
    public static func of(hdr: Bool) -> PlayerPalette { hdr ? .hdr : .sdr }
}

extension EnvironmentValues {
    /// The cinema-calibrated OSD palette active in the player.
    @Entry public var playerPalette: PlayerPalette = .sdr
}
