package dev.mavio.player

import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.view.accessibility.CaptioningManager
import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.CaptionStyleCompat
import androidx.media3.ui.SubtitleView
import dev.mavio.core.AssOverride
import dev.mavio.core.DeviceKind
import dev.mavio.core.SecondarySubtitle
import dev.mavio.core.SubtitleAppearance
import dev.mavio.core.SubtitleEdge
import dev.mavio.core.SubtitleFont
import dev.mavio.core.defaultSubtitleAppearance
import dev.mavio.core.subtitleMpvOptions

// The subtitle style (docs/clients.md §6.3.36) as Media3's subtitle view
// and libmpv draw it.

/** The share of the picture's height a line of size 1 takes. */
const val SUBTITLE_SIZE_FRACTION = 1f / 18f

/** An Android color of a 0xRRGGBBAA color. */
fun argb(rgba: UInt): Int = ((rgba and 0xFFu) shl 24 or (rgba shr 8)).toInt()

/** The typeface of a style's font, bold or not. */
fun typeface(font: SubtitleFont, bold: Boolean): Typeface {
    val family = when (font) {
        SubtitleFont.SYSTEM, SubtitleFont.SANS -> Typeface.SANS_SERIF
        SubtitleFont.SERIF -> Typeface.SERIF
        SubtitleFont.ROUNDED -> Typeface.create("casual", Typeface.NORMAL)
        SubtitleFont.MONOSPACE -> Typeface.MONOSPACE
    }
    return if (bold) Typeface.create(family, Typeface.BOLD) else family
}

/** The system's caption text size, as a share of the usual; 1 while captions are off. */
fun systemCaptionScale(context: Context): Float {
    val captions = context.getSystemService(CaptioningManager::class.java)
    return if (captions?.isEnabled == true) captions.fontScale else 1f
}

/**
 * Draws [view]'s subtitles in [look]: the system's caption style while it
 * is followed, else its own; its size times [scale], at least [lift] of
 * the height up from the foot. A forced style leaves out a track's own.
 */
@OptIn(UnstableApi::class)
fun SubtitleView.show(look: SubtitleAppearance, scale: Float = 1f, lift: Float = 0f) {
    if (look.followSystem) {
        setUserDefaultStyle()
        setFractionalTextSize(SUBTITLE_SIZE_FRACTION * look.size * systemCaptionScale(context) * scale)
    } else {
        val edge = when (look.edge) {
            SubtitleEdge.NONE -> CaptionStyleCompat.EDGE_TYPE_NONE
            SubtitleEdge.OUTLINE -> CaptionStyleCompat.EDGE_TYPE_OUTLINE
            SubtitleEdge.SHADOW, SubtitleEdge.DROP_SHADOW -> CaptionStyleCompat.EDGE_TYPE_DROP_SHADOW
            SubtitleEdge.RAISED -> CaptionStyleCompat.EDGE_TYPE_RAISED
            SubtitleEdge.DEPRESSED -> CaptionStyleCompat.EDGE_TYPE_DEPRESSED
        }
        setStyle(
            CaptionStyleCompat(
                argb(look.textColor), argb(look.backgroundColor), Color.TRANSPARENT, edge, argb(look.edgeColor),
                typeface(look.font, look.bold),
            ),
        )
        setFractionalTextSize(SUBTITLE_SIZE_FRACTION * look.size * scale)
    }
    val forced = look.assOverride == AssOverride.FORCE
    setApplyEmbeddedStyles(!forced)
    setApplyEmbeddedFontSizes(look.assOverride == AssOverride.KEEP)
    setBottomPaddingFraction(maxOf(look.bottomMargin, lift))
}

/** The face libmpv draws a font in, from the system's fonts; its default for none. */
private fun mpvFont(font: SubtitleFont): String? = when (font) {
    SubtitleFont.SYSTEM, SubtitleFont.SANS, SubtitleFont.ROUNDED -> null
    SubtitleFont.SERIF -> "Noto Serif"
    SubtitleFont.MONOSPACE -> "Droid Sans Mono"
}

/**
 * The options of libmpv that draw subtitles in [look]; while the system's
 * caption style is followed, only its size, times the system's.
 */
fun mpvSubtitleOptions(look: SubtitleAppearance, context: Context): Map<String, String> {
    val drawn = mpvLook(look, context)
    return subtitleMpvOptions(drawn, mpvFont(drawn.font))
}

/**
 * The style libmpv draws subtitles in: [look], or while the system's
 * caption style is followed, the default style in its size times the
 * system's, with the secondary subtitle's size and color of [look].
 */
private fun mpvLook(look: SubtitleAppearance, context: Context): SubtitleAppearance = if (look.followSystem) {
    defaultSubtitleAppearance(DeviceKind.TABLET).copy(
        size = look.size * systemCaptionScale(context),
        bottomMargin = look.bottomMargin,
        assOverride = look.assOverride,
        originalSize = look.originalSize,
        originalColor = look.originalColor,
    )
} else {
    look
}

/**
 * Shows [secondary] in [look] under the subtitle [player] shows, as an
 * ASS script libmpv draws with its secondary-sid; none when null.
 */
@OptIn(UnstableApi::class)
fun showMpvSecondary(player: MpvPlayer, secondary: SecondarySubtitle?, look: SubtitleAppearance, context: Context) {
    val drawn = mpvLook(look, context)
    player.showSecondary(
        secondary?.mpvAss(drawn, mpvFont(drawn.font)),
        secondary?.mpvPrimaryMargin(drawn) ?: 0f,
    )
}
