#if os(macOS)
    import AppKit

    /// Cinema-calibrated OSD palette for the macOS player (desktop and television modes).
    ///
    /// Pure `#FFFFFF` over dark-room video causes glare and local-dimming blooming,
    /// and during HDR playback XDR/HDR displays boost SDR graphics white. Following
    /// ITU-R BT.2408 graphics-white guidance, ``sdr`` caps foreground white around
    /// ~82% sRGB (~63% linear light) and ``hdr`` attenuates further to ~68% sRGB
    /// (~43% linear light).
    struct MacPlayerPalette: Equatable {
        let inkPrimary: NSColor
        let inkSecondary: NSColor
        let inkMuted: NSColor
        let focusSurface: NSColor
        let onFocus: NSColor
        let rowFocusSurface: NSColor
        let rowFocusBorder: NSColor
        let selectedSurface: NSColor
        let selectedBorder: NSColor
        let tileSurface: NSColor
        let cardPlaceholder: NSColor
        let glass: NSColor
        let glassBorder: NSColor
        let trackBg: NSColor
        let trackPlayed: NSColor
        let scrubberThumb: NSColor
        let seekAccent: NSColor
        let accentBorder: NSColor
        let accentBadge: NSColor
        let ratingGold: NSColor
        let focusBorder: NSColor
        let badgeFill: NSColor
        let badgeBorder: NSColor

        static let sdr = MacPlayerPalette(
            inkPrimary: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 1),
            inkSecondary: NSColor(srgbRed: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0, alpha: 0.72),
            inkMuted: NSColor(srgbRed: 0xB4 / 255.0, green: 0xB4 / 255.0, blue: 0xBC / 255.0, alpha: 0.53),
            focusSurface: NSColor(srgbRed: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0, alpha: 1),
            onFocus: NSColor(srgbRed: 0x10 / 255.0, green: 0x10 / 255.0, blue: 0x12 / 255.0, alpha: 1),
            rowFocusSurface: NSColor(srgbRed: 0x28 / 255.0, green: 0x28 / 255.0, blue: 0x2E / 255.0, alpha: 1),
            rowFocusBorder: NSColor(srgbRed: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0, alpha: 1),
            selectedSurface: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.14),
            selectedBorder: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.16),
            tileSurface: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.06),
            cardPlaceholder: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.05),
            glass: NSColor(srgbRed: 0x11 / 255.0, green: 0x11 / 255.0, blue: 0x14 / 255.0, alpha: 0.85),
            glassBorder: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.08),
            trackBg: NSColor(srgbRed: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0, alpha: 0.16),
            trackPlayed: NSColor(srgbRed: 0xBE / 255.0, green: 0xBE / 255.0, blue: 0xC6 / 255.0, alpha: 1),
            scrubberThumb: NSColor(srgbRed: 0xD2 / 255.0, green: 0xD2 / 255.0, blue: 0xD8 / 255.0, alpha: 1),
            seekAccent: NSColor(srgbRed: 0xE0 / 255.0, green: 0x8B / 255.0, blue: 0x14 / 255.0, alpha: 0.72),
            accentBorder: NSColor(srgbRed: 0xD4 / 255.0, green: 0x84 / 255.0, blue: 0x14 / 255.0, alpha: 1),
            accentBadge: NSColor(srgbRed: 0xD4 / 255.0, green: 0x84 / 255.0, blue: 0x14 / 255.0, alpha: 1),
            ratingGold: NSColor(srgbRed: 0xD4 / 255.0, green: 0xAD / 255.0, blue: 0x2B / 255.0, alpha: 1),
            focusBorder: NSColor(srgbRed: 0xC6 / 255.0, green: 0xC6 / 255.0, blue: 0xCE / 255.0, alpha: 1),
            badgeFill: NSColor(srgbRed: 0xD0 / 255.0, green: 0xD0 / 255.0, blue: 0xD6 / 255.0, alpha: 0.08),
            badgeBorder: NSColor(srgbRed: 0xC4 / 255.0, green: 0xC4 / 255.0, blue: 0xCC / 255.0, alpha: 0.21)
        )

        static let hdr = MacPlayerPalette(
            inkPrimary: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 1),
            inkSecondary: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 0.69),
            inkMuted: NSColor(srgbRed: 0x94 / 255.0, green: 0x94 / 255.0, blue: 0x9C / 255.0, alpha: 0.51),
            focusSurface: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 1),
            onFocus: NSColor(srgbRed: 0x0D / 255.0, green: 0x0D / 255.0, blue: 0x10 / 255.0, alpha: 1),
            rowFocusSurface: NSColor(srgbRed: 0x22 / 255.0, green: 0x22 / 255.0, blue: 0x27 / 255.0, alpha: 1),
            rowFocusBorder: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 1),
            selectedSurface: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.13),
            selectedBorder: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.14),
            tileSurface: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.055),
            cardPlaceholder: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.04),
            glass: NSColor(srgbRed: 0x0E / 255.0, green: 0x0E / 255.0, blue: 0x11 / 255.0, alpha: 0.89),
            glassBorder: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.08),
            trackBg: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 0.14),
            trackPlayed: NSColor(srgbRed: 0x9C / 255.0, green: 0x9C / 255.0, blue: 0xA4 / 255.0, alpha: 1),
            scrubberThumb: NSColor(srgbRed: 0xB0 / 255.0, green: 0xB0 / 255.0, blue: 0xB8 / 255.0, alpha: 1),
            seekAccent: NSColor(srgbRed: 0xBA / 255.0, green: 0x74 / 255.0, blue: 0x12 / 255.0, alpha: 0.60),
            accentBorder: NSColor(srgbRed: 0xB0 / 255.0, green: 0x6E / 255.0, blue: 0x12 / 255.0, alpha: 1),
            accentBadge: NSColor(srgbRed: 0xB0 / 255.0, green: 0x6E / 255.0, blue: 0x12 / 255.0, alpha: 1),
            ratingGold: NSColor(srgbRed: 0xB4 / 255.0, green: 0x92 / 255.0, blue: 0x26 / 255.0, alpha: 1),
            focusBorder: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 1),
            badgeFill: NSColor(srgbRed: 0xAE / 255.0, green: 0xAE / 255.0, blue: 0xB6 / 255.0, alpha: 0.07),
            badgeBorder: NSColor(srgbRed: 0xA2 / 255.0, green: 0xA2 / 255.0, blue: 0xAA / 255.0, alpha: 0.19)
        )

        static func of(hdr: Bool) -> MacPlayerPalette { hdr ? .hdr : .sdr }
    }
#endif
