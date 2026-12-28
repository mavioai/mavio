package dev.mavio.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow

/**
 * Cinema-calibrated OSD palette for video playback across phone, tablet and television.
 *
 * Pure `#FFFFFF` over dark-room video causes glare and local-dimming blooming,
 * and during HDR10/HLG/Dolby Vision playback Android maps SDR white to high nit
 * levels. Following ITU-R BT.2408 graphics-white guidance and dark-room cinema
 * player practice, [Sdr] caps foreground white around ~82% sRGB (~63% linear
 * light) and [Hdr] attenuates further to ~68% sRGB (~43% linear light) while
 * preserving >7.5:1 contrast over deeper scrims and glass.
 */
@Immutable
data class PlayerPalette(
    val inkPrimary: Color,
    val inkSecondary: Color,
    val inkMuted: Color,
    val focusSurface: Color,
    val onFocus: Color,
    val rowFocusSurface: Color,
    val rowFocusBorder: Color,
    val selectedSurface: Color,
    val selectedBorder: Color,
    val tileSurface: Color,
    val cardPlaceholder: Color,
    val glass: Color,
    val glassBorder: Color,
    val scrimTop: Color,
    val scrimMid: Color,
    val scrimBottom: Color,
    val trackBg: Color,
    val trackBuffered: Color,
    val trackPlayed: Color,
    val scrubberThumb: Color,
    val seekAccent: Color,
    val accentBorder: Color,
    val accentBadge: Color,
    val ratingGold: Color,
    val spinner: Color,
    val focusBorder: Color,
    val badgeFill: Color,
    val badgeBorder: Color,
    val textShadow: Shadow,
) {
    companion object {
        val Sdr = PlayerPalette(
            inkPrimary = Color(0xFFD0D0D6),
            inkSecondary = Color(0xB8C4C4CC),
            inkMuted = Color(0x88B4B4BC),
            focusSurface = Color(0xFFC6C6CE),
            onFocus = Color(0xFF101012),
            rowFocusSurface = Color(0xFF28282E),
            rowFocusBorder = Color(0xFFC6C6CE),
            selectedSurface = Color(0x22D0D0D6),
            selectedBorder = Color(0x28D0D0D6),
            tileSurface = Color(0x10D0D0D6),
            cardPlaceholder = Color(0x0CD0D0D6),
            glass = Color(0xD9111114),
            glassBorder = Color(0x14D0D0D6),
            scrimTop = Color(0x6608080A),
            scrimMid = Color(0x9908080A),
            scrimBottom = Color(0xEA08080A),
            trackBg = Color(0x28C4C4CC),
            trackBuffered = Color(0x42C4C4CC),
            trackPlayed = Color(0xFFBEBEC6),
            scrubberThumb = Color(0xFFD2D2D8),
            seekAccent = Color(0xB8E08B14),
            accentBorder = Color(0xFFD48414),
            accentBadge = Color(0xFFD48414),
            ratingGold = Color(0xFFD4AD2B),
            spinner = Color(0xB8C4C4CC),
            focusBorder = Color(0xFFC6C6CE),
            badgeFill = Color(0x14D0D0D6),
            badgeBorder = Color(0x36C4C4CC),
            textShadow = Shadow(color = Color(0x99000000), offset = Offset(0f, 2f), blurRadius = 8f),
        )

        val Hdr = PlayerPalette(
            inkPrimary = Color(0xFFAEAEB6),
            inkSecondary = Color(0xB0A2A2AA),
            inkMuted = Color(0x8294949C),
            focusSurface = Color(0xFFA2A2AA),
            onFocus = Color(0xFF0D0D10),
            rowFocusSurface = Color(0xFF222227),
            rowFocusBorder = Color(0xFFA2A2AA),
            selectedSurface = Color(0x20AEAEB6),
            selectedBorder = Color(0x24AEAEB6),
            tileSurface = Color(0x0EAEAEB6),
            cardPlaceholder = Color(0x0AAEAEB6),
            glass = Color(0xE20E0E11),
            glassBorder = Color(0x14AEAEB6),
            scrimTop = Color(0x70060608),
            scrimMid = Color(0xA3060608),
            scrimBottom = Color(0xEE060608),
            trackBg = Color(0x24A2A2AA),
            trackBuffered = Color(0x3CA2A2AA),
            trackPlayed = Color(0xFF9C9CA4),
            scrubberThumb = Color(0xFFB0B0B8),
            seekAccent = Color(0x99BA7412),
            accentBorder = Color(0xFFB06E12),
            accentBadge = Color(0xFFB06E12),
            ratingGold = Color(0xFFB49226),
            spinner = Color(0xA6A2A2AA),
            focusBorder = Color(0xFFA2A2AA),
            badgeFill = Color(0x12AEAEB6),
            badgeBorder = Color(0x30A2A2AA),
            textShadow = Shadow(color = Color(0xAD000000), offset = Offset(0f, 2f), blurRadius = 10f),
        )

        /** Returns [Hdr] when [hdr] is true, else [Sdr]. */
        fun of(hdr: Boolean): PlayerPalette = if (hdr) Hdr else Sdr
    }
}

/** The active cinema OSD palette of the player. */
val LocalPlayerPalette = staticCompositionLocalOf { PlayerPalette.Sdr }

/** Shortcut to read the active player OSD palette. */
val playerPalette: PlayerPalette
    @Composable get() = LocalPlayerPalette.current
