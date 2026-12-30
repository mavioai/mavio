package dev.mavio.player

import kotlin.math.abs

/**
 * Unified Android Music + Music Video playback coordinator (`docs/music.md` §9.2):
 * manages Song <-> MV mode transitions with ±5s timestamp handoff, Concert (>15 min)
 * full video player routing, TV Living-Room MV continuity, and Android Auto
 * audio-only safety fallback (`preferAudioOnly = true`).
 */
class MusicPlaybackCoordinator {
    enum class Surface { AUDIO, MV }

    var surface: Surface = Surface.AUDIO
        private set

    /** True while driving via Android Auto (enforces audio-only resolution). */
    var androidAutoActive: Boolean = false

    val shouldForceAudioOnly: Boolean
        get() = androidAutoActive

    fun setSurface(requested: Surface): Surface {
        val effective = if (androidAutoActive) Surface.AUDIO else requested
        surface = effective
        return effective
    }

    companion object {
        const val CUT_SYNC_TOLERANCE_MS: Long = 5_000L
        const val CONCERT_THRESHOLD_MS: Long = 15L * 60L * 1_000L

        /**
         * Returns the synced playback position in milliseconds when switching
         * between studio audio and MV, or `0L` if the two cuts differ by > 5s.
         */
        fun handoffPositionMs(
            fromPositionMs: Long,
            fromDurationMs: Long,
            toDurationMs: Long,
        ): Long {
            if (fromPositionMs <= 500L || fromDurationMs <= 0L || toDurationMs <= 0L) return 0L
            if (abs(toDurationMs - fromDurationMs) > CUT_SYNC_TOLERANCE_MS) return 0L
            if (fromPositionMs >= toDurationMs - 1_000L) return 0L
            return fromPositionMs
        }

        /**
         * Returns true when a Music Video is a full-length concert (>15 min)
         * and should mount Mavio's full Video Player (HDR/chapters/ASS).
         */
        fun shouldUseFullVideoPlayer(durationMs: Long, videoKind: String): Boolean =
            videoKind.equals("concert", ignoreCase = true) || durationMs >= CONCERT_THRESHOLD_MS
    }
}
