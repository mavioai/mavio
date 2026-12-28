package dev.mavio.app

import android.content.Context
import android.media.AudioManager
import android.provider.Settings
import android.view.Window
import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import dev.mavio.ui.text
import dev.mavio.ui.theme
import androidx.media3.common.Player
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.R
import dev.mavio.ui.playerPalette
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// The player's touch gestures beside taps (docs/clients.md §6.5):
// vertical swipes setting the brightness on the left half and the volume
// on the right, with the level shown at the top, and horizontal swipes
// seeking, the screen's width three minutes, with the time shown there.

/** What a vertical swipe over the player sets, and its icon. */
internal enum class SwipeLevel(@DrawableRes val icon: Int) {
    BRIGHTNESS(R.drawable.ic_light_mode_fill),
    VOLUME(R.drawable.ic_volume_fill),
}

/** The level a swipe set, from 0 to 1, which the player shows. */
internal data class LevelShown(val kind: SwipeLevel, val value: Float) {
    val icon get() = kind.icon
}

/** How far a swipe across the whole width seeks. */
private const val SWIPE_SEEK_MS = 180_000L

/** Where a horizontal swipe seeks to, which the player shows. */
internal data class SeekShown(val forward: Boolean, val targetMs: Long, val durationMs: Long)

/**
 * The player's vertical swipes: the window's brightness, which goes back
 * to the system's as the player closes, and the media volume.
 */
@Composable
internal fun rememberSwipeLevels(): SwipeLevels {
    val window = LocalActivity.current?.window
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val levels = remember(window) { SwipeLevels(context, window, scope) }
    DisposableEffect(window) {
        onDispose {
            window?.let { it.attributes = it.attributes.apply { screenBrightness = WindowManager.LayoutParams.BRIGHTNESS_OVERRIDE_NONE } }
        }
    }
    return levels
}

@Stable
internal class SwipeLevels(private val context: Context, private val window: Window?, private val scope: CoroutineScope) {
    private val audio = context.getSystemService(AudioManager::class.java)

    /** The level a swipe sets, while it does and briefly after. */
    var shown by mutableStateOf<LevelShown?>(null)
        private set
    private var hiding: Job? = null

    /** Where a horizontal swipe seeks to, while it does. */
    var seeking by mutableStateOf<SeekShown?>(null)
        private set

    /**
     * Follows swipes while [enabled]: vertical ones set the brightness or
     * the volume, horizontal ones seek [player] where they let go. One
     * starting at the top or the bottom, where the system's own gestures
     * are, does nothing.
     */
    suspend fun detect(input: PointerInputScope, player: Player, enabled: () -> Boolean) = with(input) {
        var started = false
        var kind: SwipeLevel? = null
        var seek = false
        var from = 0f
        var fromMs = 0L
        var movedX = 0f
        var movedY = 0f
        val end = {
            if (kind != null) {
                kind = null
                hiding = scope.launch {
                    delay(700)
                    shown = null
                }
            }
            if (seek) {
                seek = false
                seeking?.let { player.seekTo(it.targetMs) }
                seeking = null
            }
            started = false
        }
        detectDragGestures(
            onDragStart = { at ->
                val edge = 60.dp.toPx()
                started = enabled() && at.y >= edge && at.y <= size.height - edge
                kind = null
                seek = false
                movedX = 0f
                movedY = 0f
                if (started) {
                    // Which way it goes decides on its first move.
                    from = at.x
                }
                hiding?.cancel()
            },
            onDragEnd = end,
            onDragCancel = end,
        ) { change, drag ->
            if (!started) return@detectDragGestures
            change.consume()
            movedX += drag.x
            movedY += drag.y
            if (kind == null && !seek) {
                if (abs(drag.x) > abs(drag.y)) {
                    val duration = player.duration
                    if (duration <= 0) {
                        started = false
                        return@detectDragGestures
                    }
                    seek = true
                    fromMs = player.currentPosition
                } else {
                    val k = if (from < size.width / 2) SwipeLevel.BRIGHTNESS else SwipeLevel.VOLUME
                    kind = k
                    from = level(k)
                }
            }
            if (seek) {
                val duration = player.duration.coerceAtLeast(0)
                val by = (movedX / size.width * SWIPE_SEEK_MS).toLong()
                seeking = SeekShown(movedX >= 0, (fromMs + by).coerceIn(0, duration), duration)
                return@detectDragGestures
            }
            val k = kind ?: return@detectDragGestures
            val value = (from - movedY / (size.height * 0.6f)).coerceIn(0f, 1f)
            set(k, value)
            shown = LevelShown(k, value)
        }
    }

    private fun level(kind: SwipeLevel): Float = when (kind) {
        SwipeLevel.BRIGHTNESS -> window?.attributes?.screenBrightness?.takeIf { it >= 0f }
            ?: (Settings.System.getInt(context.contentResolver, Settings.System.SCREEN_BRIGHTNESS, 128) / 255f).coerceIn(0f, 1f)
        SwipeLevel.VOLUME -> audio.getStreamVolume(AudioManager.STREAM_MUSIC).toFloat() / audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
    }

    private fun set(kind: SwipeLevel, value: Float) {
        when (kind) {
            SwipeLevel.BRIGHTNESS -> window?.let { it.attributes = it.attributes.apply { screenBrightness = value.coerceAtLeast(0.01f) } }
            SwipeLevel.VOLUME -> {
                val max = audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
                audio.setStreamVolume(AudioManager.STREAM_MUSIC, (value * max).roundToInt(), 0)
            }
        }
    }
}

/** What a gesture sets, shown at the top of the player: its icon beside [content], in dark glass. */
@Composable
internal fun Indicator(@DrawableRes icon: Int, modifier: Modifier, content: @Composable RowScope.() -> Unit) {
    val palette = playerPalette
    Glass(modifier) {
        MavioIcon(icon, size = 18.dp, tint = palette.inkPrimary)
        content()
    }
}

/** What a gesture sets, shown at the top of the player in dark glass. */
@Composable
private fun Glass(modifier: Modifier, content: @Composable RowScope.() -> Unit) {
    val palette = playerPalette
    Row(
        modifier
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .padding(top = 56.dp)
            .height(40.dp)
            .clip(CircleShape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, CircleShape)
            .padding(horizontal = 16.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** A time as "01:04:05", always with its hours. */
internal fun hms(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return "%02d:%02d:%02d".format(s / 3600, s % 3600 / 60, s % 60)
}

/**
 * A press held playing faster, at the top of the player: three triangles
 * one after another, lit in turn, beside the speed.
 */
@Composable
internal fun FastForwarding(modifier: Modifier, speed: Int = 3) {
    val palette = playerPalette
    var lit by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(250)
            lit = (lit + 1) % 3
        }
    }
    Glass(modifier) {
        Canvas(Modifier.size(30.dp, 14.dp)) {
            val w = size.height * 0.9f
            val step = (size.width - w) / 2
            for (i in 0 until 3) {
                val x = i * step
                val path = Path().apply {
                    moveTo(x, 0f)
                    lineTo(x + w, size.height / 2)
                    lineTo(x, size.height)
                    close()
                }
                drawPath(path, if (i == lit) palette.inkPrimary else palette.inkMuted)
            }
        }
        Text(stringResource(R.string.player_fast_forwarding, speed.toString()), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = palette.inkPrimary)
    }
}
