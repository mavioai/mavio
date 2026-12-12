package dev.mavio.player

import androidx.annotation.OptIn
import androidx.media3.common.text.Cue
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.SubtitleView
import dev.mavio.core.PlaybackInfo
import dev.mavio.core.SecondarySubtitle
import dev.mavio.core.SubtitleAppearance
import dev.mavio.core.SubtitleTrack
import java.net.HttpURLConnection
import java.net.URL
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// The secondary subtitle (docs/clients.md §6.5) as Media3 draws it: a
// subtitle view of its own at the foot, in the size and color the user's
// style gives it (§6.3.36), under the subtitle chosen, which stands as
// much higher.

/** How much higher than [look]'s the subtitle chosen stands over [lines] of the secondary subtitle, a share of the height. */
fun secondaryRaise(look: SubtitleAppearance, scale: Float, lines: Int): Float =
    if (lines <= 0) 0f else lines.coerceAtMost(2) * SUBTITLE_SIZE_FRACTION * look.size * look.originalSize * scale * 1.25f

/**
 * Draws [text] of the secondary subtitle in [view] in [look]'s size and
 * color for it, times [scale], at least [lift] of the height up from the
 * foot; nothing when null.
 */
@OptIn(UnstableApi::class)
fun SubtitleView.showSecondary(text: String?, look: SubtitleAppearance, scale: Float, lift: Float) {
    show(look.copy(size = look.size * look.originalSize, textColor = look.originalColor), scale, lift)
    setCues(if (text.isNullOrBlank()) emptyList() else listOf(Cue.Builder().setText(text).build()))
}

/** The text subtitles that can show as the secondary subtitle under the one at [primary]. */
fun secondaryTracks(info: PlaybackInfo, primary: Int): List<SubtitleTrack> =
    info.subtitles.filter { it.textUrl != null && it.streamIndex != primary }

/** Whether the subtitle at [primary] holds two languages itself, so no secondary subtitle shows. */
fun primaryBilingual(info: PlaybackInfo, primary: Int): Boolean =
    (info.subtitles.firstOrNull { it.streamIndex == primary }?.languages?.size ?: 0) > 1

/** The most of a secondary subtitle's WebVTT read. */
private const val SECONDARY_LIMIT = 32 shl 20

/** The secondary subtitle at [url], the whole subtitle as WebVTT; null when it can't be read. */
suspend fun loadSecondary(url: String): SecondarySubtitle? = withContext(Dispatchers.IO) {
    runCatching {
        val connection = URL(url).openConnection() as HttpURLConnection
        connection.connectTimeout = 15_000
        connection.readTimeout = 30_000
        try {
            if (connection.responseCode !in 200..299) return@runCatching null
            val bytes = connection.inputStream.use { input ->
                val out = java.io.ByteArrayOutputStream()
                val buffer = ByteArray(64 shl 10)
                while (out.size() < SECONDARY_LIMIT) {
                    val n = input.read(buffer, 0, minOf(buffer.size, SECONDARY_LIMIT - out.size()))
                    if (n < 0) break
                    out.write(buffer, 0, n)
                }
                out.toByteArray()
            }
            SecondarySubtitle(bytes.decodeToString())
        } finally {
            connection.disconnect()
        }
    }.getOrNull()
}
