package dev.mavio.ui

import android.view.accessibility.CaptioningManager
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.mavio.core.AppModel
import dev.mavio.core.AssOverride
import dev.mavio.core.DeviceKind
import dev.mavio.core.SubtitleAppearance
import dev.mavio.core.SubtitleEdge
import dev.mavio.core.SubtitleFont
import dev.mavio.core.SubtitlePreset
import dev.mavio.core.subtitleAppearancePreset
import dev.mavio.core.subtitleAppearanceWithPreset
import dev.mavio.design.MavioSpacing
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

// The subtitle style's settings (docs/clients.md §6.3.36), as the web UI's.

/** The names of the kinds of device. */
private val KIND_NAMES = mapOf(
    DeviceKind.PHONE to R.string.subtitle_style_kind_phone,
    DeviceKind.TABLET to R.string.subtitle_style_kind_tablet,
    DeviceKind.COMPUTER to R.string.subtitle_style_kind_computer,
    DeviceKind.TV to R.string.subtitle_style_kind_tv,
)

/** The kinds of device whose look is set, as choices. */
private val SCOPE_NAMES = listOf(
    DeviceKind.PHONE to R.string.subtitle_style_scope_phone,
    DeviceKind.TABLET to R.string.subtitle_style_scope_tablet,
    DeviceKind.COMPUTER to R.string.subtitle_style_scope_computer,
    DeviceKind.TV to R.string.subtitle_style_scope_tv,
)

/** The presets in the order offered. */
private val PRESETS = listOf(
    SubtitlePreset.STANDARD to R.string.subtitle_style_preset_standard,
    SubtitlePreset.LARGE to R.string.subtitle_style_preset_large,
    SubtitlePreset.HIGH_CONTRAST to R.string.subtitle_style_preset_high_contrast,
    SubtitlePreset.BOXED to R.string.subtitle_style_preset_boxed,
)

private val FONTS = listOf(
    SubtitleFont.SYSTEM to R.string.subtitle_style_font_system,
    SubtitleFont.SANS to R.string.subtitle_style_font_sans,
    SubtitleFont.SERIF to R.string.subtitle_style_font_serif,
    SubtitleFont.ROUNDED to R.string.subtitle_style_font_rounded,
    SubtitleFont.MONOSPACE to R.string.subtitle_style_font_monospace,
)

private val EDGES = listOf(
    SubtitleEdge.SHADOW to R.string.subtitle_style_edge_shadow,
    SubtitleEdge.NONE to R.string.subtitle_style_edge_none,
    SubtitleEdge.OUTLINE to R.string.subtitle_style_edge_outline,
    SubtitleEdge.DROP_SHADOW to R.string.subtitle_style_edge_drop_shadow,
    SubtitleEdge.RAISED to R.string.subtitle_style_edge_raised,
    SubtitleEdge.DEPRESSED to R.string.subtitle_style_edge_depressed,
)

/** An ASS track's overrides in the order offered. */
val ASS_OVERRIDES = listOf(
    AssOverride.KEEP to R.string.subtitle_style_ass_keep,
    AssOverride.SCALE to R.string.subtitle_style_ass_scale,
    AssOverride.FORCE to R.string.subtitle_style_ass_force,
)

/** The colors offered, 0xRRGGBB. */
private val COLORS = listOf(
    0xFFFFFFu to R.string.subtitle_style_color_white,
    0xFFE600u to R.string.subtitle_style_color_yellow,
    0x00FFFFu to R.string.subtitle_style_color_cyan,
    0x00FF00u to R.string.subtitle_style_color_green,
    0xFF00FFu to R.string.subtitle_style_color_magenta,
    0xFF0000u to R.string.subtitle_style_color_red,
    0x0000FFu to R.string.subtitle_style_color_blue,
    0x808080u to R.string.subtitle_style_color_gray,
    0x000000u to R.string.subtitle_style_color_black,
)

/** Shares as percentages, [step] apart, within [from] and [to], [value] among them. */
private fun percents(from: Float, to: Float, step: Float, value: Float): List<Pair<Float, String>> {
    val n = Math.round((to - from) / step)
    val values = (0..n).map { Math.round((from + it * step) / step) * step }.toMutableList()
    if (values.none { kotlin.math.abs(it - value) < 0.001f }) values += value
    return values.sorted().map { it to "${Math.round(it * 100)}%" }
}

/** A Compose color of a 0xRRGGBBAA color. */
private fun color(rgba: UInt): Color = Color(((rgba and 0xFFu) shl 24 or (rgba shr 8)).toInt())

/** The share of the picture's height a line of size 1 takes. */
private const val SIZE_FRACTION = 1f / 18f

/**
 * The subtitle style's settings, as items of a [SettingsList]: a preview
 * of a subtitle over a secondary one, which devices the style applies
 * to, the system's caption style or a preset's, each part of the style,
 * the secondary subtitle's size and color and ASS tracks' override, each
 * change saved at once.
 */
@Composable
fun subtitleStyleItems(model: AppModel): LazyListScope.() -> Unit {
    val looks = LocalPrefs.current.subtitles
    LaunchedEffect(Unit) { looks.load(model) }
    val look = looks.shown
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    fun update(change: suspend () -> Unit) {
        error = null
        scope.launch {
            try {
                change()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message ?: e.toString()
            }
        }
    }
    fun save(next: SubtitleAppearance) = update { looks.saveShown(model, next) }
    val kindName = stringResource(KIND_NAMES.getValue(looks.kind))
    val custom = !look.followSystem
    // Whether the font, colors, edge and background show.
    var more by remember { mutableStateOf(false) }
    val scopes = SCOPE_NAMES.map { (k, name) -> SubtitleScope.Kind(k) to stringResource(name) } +
        (SubtitleScope.Device to stringResource(R.string.subtitle_style_scope_device_short))
    return {
        item {
            Group(
                title = stringResource(R.string.subtitle_style_title),
                footer = stringResource(R.string.subtitle_style_scope_hint, kindName),
                action = { TitleLink(stringResource(R.string.subtitle_style_reset), looks.resettable) { update { looks.reset(model) } } },
            ) {
                Column(
                    Modifier.fillMaxWidth().padding(MavioSpacing.s16),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
                ) {
                    Segmented(scopes.map { it.second }, scopes.indexOfFirst { it.first == looks.scope }, small = true) { i ->
                        update { looks.change(model, scopes[i].first) }
                    }
                    SubtitlePreview(look, (looks.scope as? SubtitleScope.Kind)?.kind ?: looks.kind, Modifier.widthIn(max = 448.dp))
                }
            }
        }
        error?.let { item { Text(it, Modifier.padding(horizontal = 4.dp), style = theme.type.callout.text, color = theme.colors.danger) } }
        item {
            Group(footer = if (look.followSystem) stringResource(R.string.subtitle_style_follow_system_footer) else null) {
                SwitchRow(stringResource(R.string.subtitle_style_follow_system), look.followSystem) { on ->
                    save(if (on) look.copy(followSystem = true) else subtitleAppearanceWithPreset(look, SubtitlePreset.STANDARD))
                }
                if (custom) {
                    RowDivider()
                    val chosen = subtitleAppearancePreset(look)
                    val presets = PRESETS.map { (p, label) -> p as SubtitlePreset? to stringResource(label) } +
                        listOfNotNull(if (chosen == null) null as SubtitlePreset? to stringResource(R.string.subtitle_style_preset_custom) else null)
                    ChoiceRow(stringResource(R.string.subtitle_style_preset), presets, chosen) { p ->
                        if (p != null) save(subtitleAppearanceWithPreset(look, p))
                    }
                }
                RowDivider()
                ChoiceRow(stringResource(R.string.subtitle_style_size), percents(0.5f, 2f, 0.05f, look.size), look.size) {
                    save(look.copy(size = it))
                }
                RowDivider()
                ChoiceRow(
                    stringResource(R.string.subtitle_style_position),
                    percents(0f, 0.3f, 0.01f, look.bottomMargin),
                    look.bottomMargin,
                ) { save(look.copy(bottomMargin = it)) }
            }
        }
        if (custom) {
            item {
                Group {
                    DisclosureRow(stringResource(R.string.subtitle_style_text_background), more) { more = !more }
                    if (more) {
                        RowDivider()
                        ChoiceRow(stringResource(R.string.subtitle_style_font), FONTS.map { (f, l) -> f to stringResource(l) }, look.font) {
                            save(look.copy(font = it))
                        }
                        RowDivider()
                        SwitchRow(stringResource(R.string.subtitle_style_bold), look.bold) { save(look.copy(bold = it)) }
                        RowDivider()
                        ColorRows(stringResource(R.string.subtitle_style_color), look.textColor) { save(look.copy(textColor = it)) }
                        RowDivider()
                        ChoiceRow(stringResource(R.string.subtitle_style_edge), EDGES.map { (e, l) -> e to stringResource(l) }, look.edge) {
                            save(look.copy(edge = it))
                        }
                        if (look.edge != SubtitleEdge.NONE) {
                            RowDivider()
                            ColorRows(stringResource(R.string.subtitle_style_edge_color), look.edgeColor, opacity = false) {
                                save(look.copy(edgeColor = it))
                            }
                        }
                        RowDivider()
                        ColorRows(stringResource(R.string.subtitle_style_background), look.backgroundColor) {
                            save(look.copy(backgroundColor = it))
                        }
                    }
                }
            }
        }
        item {
            Group(footer = stringResource(R.string.subtitle_style_secondary_footer)) {
                ChoiceRow(
                    stringResource(R.string.subtitle_style_secondary_size),
                    percents(0.5f, 1f, 0.05f, look.originalSize),
                    look.originalSize,
                ) { save(look.copy(originalSize = it)) }
                RowDivider()
                ColorRows(stringResource(R.string.subtitle_style_secondary_color), look.originalColor) {
                    save(look.copy(originalColor = it))
                }
            }
        }
        item {
            Group(footer = stringResource(R.string.subtitle_style_ass_footer)) {
                ChoiceRow(
                    stringResource(R.string.subtitle_style_ass),
                    ASS_OVERRIDES.map { (o, l) -> o to stringResource(l) },
                    look.assOverride,
                ) { save(look.copy(assOverride = it)) }
            }
        }
    }
}

/** The rows of a 0xRRGGBBAA color: its color among those offered, and its opacity. */
@Composable
private fun ColorRows(label: String, rgba: UInt, opacity: Boolean = true, onChange: (UInt) -> Unit) {
    val rgb = rgba shr 8
    val colors = COLORS.map { (c, l) -> c to stringResource(l) }.let { list ->
        if (list.any { it.first == rgb }) list else list + (rgb to "#%06X".format(rgb.toInt()))
    }
    ChoiceRow(label, colors, rgb) { onChange(it shl 8 or (rgba and 0xFFu)) }
    if (opacity) {
        RowDivider()
        val alpha = (rgba and 0xFFu).toFloat() / 255f
        ChoiceRow(stringResource(R.string.subtitle_style_opacity), percents(0f, 1f, 0.05f, alpha), alpha) {
            onChange(rgba and 0xFFFFFF00u or Math.round(it * 255).toUInt())
        }
    }
}

/** The screen of a kind of device as the preview draws it: its shape, and its bezel's width and corners. */
private class PreviewScreen(val ratio: Float, val bezel: Dp, val radius: Dp)

private fun previewScreen(kind: DeviceKind) = when (kind) {
    DeviceKind.PHONE -> PreviewScreen(19.5f / 9f, 8.dp, 30.dp)
    DeviceKind.TABLET -> PreviewScreen(4f / 3f, 14.dp, 22.dp)
    DeviceKind.TV -> PreviewScreen(16f / 9f, 5.dp, 5.dp)
    else -> PreviewScreen(16f / 10f, 8.dp, 12.dp)
}

/** A subtitle over a secondary one over a picture on the screen of a [kind] of device, the picture fit to the screen and the line drawn in [look] much as the players draw it. */
@Composable
fun SubtitlePreview(look: SubtitleAppearance, kind: DeviceKind, modifier: Modifier = Modifier) {
    val screen = previewScreen(kind)
    Box(
        modifier.fillMaxWidth().aspectRatio(screen.ratio).clip(RoundedCornerShape(screen.radius)).background(Color(0xFF171717))
            .padding(screen.bezel).clip(RoundedCornerShape((screen.radius - screen.bezel).coerceAtLeast(2.dp))).background(Color.Black),
        contentAlignment = Alignment.Center,
    ) {
        val fit = if (screen.ratio > 16f / 9f) Modifier.fillMaxHeight() else Modifier.fillMaxWidth()
        PreviewPicture(look, fit.aspectRatio(16f / 9f, matchHeightConstraintsFirst = screen.ratio > 16f / 9f))
    }
}

/** A subtitle over a secondary one over a 16:9 picture, drawn in [look] much as the players draw it. */
@Composable
private fun PreviewPicture(look: SubtitleAppearance, modifier: Modifier) {
    val captions = LocalContext.current.getSystemService(CaptioningManager::class.java)
    val scale = if (look.followSystem && captions?.isEnabled == true) captions.fontScale else 1f
    val primary = stringResource(R.string.subtitle_style_preview_primary)
    val secondary = stringResource(R.string.subtitle_style_preview_secondary)
    BoxWithConstraints(
        modifier.background(
            Brush.linearGradient(listOf(Color(0xFF3A4C63), Color(0xFF7A7061), Color(0xFFC9A37A), Color(0xFF2B2833))),
        ),
    ) {
        val density = LocalDensity.current
        val size = with(density) { (maxHeight * SIZE_FRACTION * look.size * scale).toSp() }
        val custom = !look.followSystem
        val edge = if (custom) look.edgeColor else 0x000000FFu
        val shadow = when (if (custom) look.edge else SubtitleEdge.SHADOW) {
            SubtitleEdge.NONE -> null
            SubtitleEdge.SHADOW -> Shadow(color(edge), Offset(0f, 2f), 6f)
            SubtitleEdge.OUTLINE -> Shadow(color(edge), Offset.Zero, 4f)
            SubtitleEdge.DROP_SHADOW -> Shadow(color(edge), Offset(3f, 3f), 1f)
            SubtitleEdge.RAISED -> Shadow(color(edge), Offset(1f, 1f), 0f)
            SubtitleEdge.DEPRESSED -> Shadow(color(edge), Offset(-1f, -1f), 0f)
        }
        val family = when (if (custom) look.font else SubtitleFont.SYSTEM) {
            SubtitleFont.SYSTEM, SubtitleFont.SANS -> FontFamily.SansSerif
            SubtitleFont.SERIF -> FontFamily.Serif
            SubtitleFont.ROUNDED -> FontFamily.Cursive
            SubtitleFont.MONOSPACE -> FontFamily.Monospace
        }
        val text = buildAnnotatedString {
            append(primary)
            append("\n")
            withStyle(SpanStyle(fontSize = size * look.originalSize, color = color(look.originalColor))) { append(secondary) }
        }
        Text(
            text,
            Modifier.align(Alignment.BottomCenter).padding(horizontal = 16.dp).padding(bottom = maxHeight * look.bottomMargin)
                .background(if (custom) color(look.backgroundColor) else Color.Transparent),
            style = TextStyle(
                color = if (custom) color(look.textColor) else Color.White,
                fontSize = size,
                lineHeight = size * 1.2f,
                fontFamily = family,
                fontWeight = if (custom && look.bold) FontWeight.Bold else FontWeight.Medium,
                textAlign = TextAlign.Center,
                shadow = shadow,
            ),
        )
    }
}
