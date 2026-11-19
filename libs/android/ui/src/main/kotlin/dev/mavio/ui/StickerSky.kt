package dev.mavio.ui

import android.provider.Settings
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import dev.mavio.design.MavioSky
import kotlin.math.abs
import kotlin.math.floor
import kotlin.math.min
import kotlin.math.sin

/**
 * The screen behind sign-in, Popcorn parade, as every client draws it
 * (libs/design/stickers/sky.json): stickers in thick ink bobbing and
 * swaying in a sky, light or dark with the theme, with clouds drifting
 * across it and, in the dark, stars twinkling. With animations turned off
 * it stands still.
 */
@Composable
fun StickerSky(modifier: Modifier = Modifier) {
    val dark = theme.colors.background.luminance() < 0.5f
    val context = LocalContext.current
    val still = remember {
        Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f
    }
    val time = remember { mutableFloatStateOf(MavioSky.STILL) }
    if (!still) {
        LaunchedEffect(Unit) {
            val start = withFrameNanos { it }
            while (true) {
                withFrameNanos { time.floatValue = (it - start) / 1e9f }
            }
        }
    }
    val painters = mapOf(
        "pop" to painterResource(R.drawable.sticker_pop),
        "ticket" to painterResource(R.drawable.sticker_ticket),
        "reel" to painterResource(R.drawable.sticker_reel),
        "play" to painterResource(R.drawable.sticker_play),
        "note" to painterResource(R.drawable.sticker_note),
        "star" to painterResource(R.drawable.sticker_star),
    )
    val sky = Brush.verticalGradient(if (dark) MavioSky.skyDark else MavioSky.skyLight)
    val cloudColor = if (dark) MavioSky.cloudDark else MavioSky.cloudLight
    val cloud = remember { Path() }
    Canvas(modifier.fillMaxSize().clipToBounds()) {
        // Read in the draw phase alone, so that time redraws without recomposing.
        val t = time.floatValue
        val w = size.width
        val h = size.height
        val u = min(w, h)
        drawRect(sky)
        for (c in MavioSky.clouds) {
            val x = c.x + t * c.speed
            val cx = (x - floor(x)) * 1.4f * w - 0.2f * w
            val cy = c.y * h
            val s = c.size * u
            cloud.reset()
            for (p in MavioSky.puffs) {
                val r = p.r * s
                cloud.addOval(Rect(Offset(cx + p.dx * s, cy + p.dy * s), r))
            }
            drawPath(cloud, cloudColor)
        }
        if (dark) {
            val side = MavioSky.STAR_SIZE * u
            for (star in MavioSky.stars) {
                drawRect(
                    MavioSky.star.copy(alpha = 0.3f + 0.5f * abs(sin(t + star.phase))),
                    topLeft = Offset(star.x * w, star.y * h),
                    size = Size(side, side),
                )
            }
        }
        for (sticker in MavioSky.stickers) {
            val painter: Painter = painters[sticker.kind] ?: continue
            val s = sticker.size * u
            val x = sticker.x * w
            val y = sticker.y * h + MavioSky.BOB * u * sin(t * sticker.speed + sticker.phase)
            val turn = sticker.rotation + MavioSky.SWAY * sin(0.8f * t * sticker.speed + sticker.phase)
            withTransform({
                translate(x, y)
                rotate(Math.toDegrees(turn.toDouble()).toFloat(), pivot = Offset.Zero)
            }) {
                translate(-s / 2, -s / 2) {
                    with(painter) { draw(Size(s, s)) }
                }
            }
        }
    }
}
