package dev.mavio.player

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.view.SurfaceHolder
import android.view.SurfaceView
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.PlaybackParameters
import androidx.media3.common.Player
import androidx.media3.common.SimpleBasePlayer
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import `is`.xyz.mpv.MPVLib
import `is`.xyz.mpv.MPVLib.MpvEvent
import `is`.xyz.mpv.MPVLib.MpvFormat
import java.io.File

/**
 * libmpv as a Media3 [Player], so that the media session and the controls
 * treat it as they treat ExoPlayer. It renders with OpenGL ES into the
 * [SurfaceView] or [SurfaceHolder] given as its video output, and plays
 * audio alone without one. It decodes with MediaCodec where it can, or as
 * [hwdec] says. libmpv has one instance per process, so one player lives
 * at a time.
 */
@UnstableApi
class MpvPlayer(
    context: Context,
    looper: Looper = Looper.getMainLooper(),
    hwdec: String = "mediacodec,mediacodec-copy",
) :
    SimpleBasePlayer(looper),
    MPVLib.EventObserver,
    SurfaceHolder.Callback {
    private val handler = Handler(looper)
    private var items: List<MediaItem> = emptyList()
    private var index = 0
    private var startMs = 0L
    private var prepared = false
    private var loaded = false
    private var playWhenReady = false
    private var paused = true
    private var buffering = false
    private var ended = false
    private var positionMs = 0L
    private var durationMs = C.TIME_UNSET
    private var videoSize = VideoSize.UNKNOWN
    private var speed = 1f
    private var error: PlaybackException? = null
    private var holder: SurfaceHolder? = null
    private var surfaceReady = false
    private var released = false
    private var aid = "auto"
    private var sid = "auto"
    // Whether the frame at a new time has shown since the last state.
    private var newFrame = false

    init {
        MPVLib.create(context.applicationContext)
        MPVLib.setOptionString("vo", "gpu")
        MPVLib.setOptionString("gpu-context", "android")
        MPVLib.setOptionString("opengl-es", "yes")
        MPVLib.setOptionString("hwdec", hwdec)
        MPVLib.setOptionString("hwdec-codecs", "h264,hevc,mpeg4,mpeg2video,vp8,vp9,av1")
        MPVLib.setOptionString("ao", "audiotrack,opensles")
        MPVLib.setOptionString("audio-set-media-role", "yes")
        // At the end the file stays loaded, paused on its last frame.
        MPVLib.setOptionString("keep-open", "yes")
        MPVLib.setOptionString("idle", "yes")
        MPVLib.setOptionString("input-default-bindings", "no")
        // libass finds no fontconfig configuration on Android; the
        // system's fonts draw the subtitles that embed none.
        MPVLib.setOptionString("sub-fonts-dir", "/system/fonts")
        MPVLib.init()
        MPVLib.setOptionString("force-window", "no")
        MPVLib.addObserver(this)
        for ((name, format) in OBSERVED) MPVLib.observeProperty(name, format)
    }

    /**
     * The audio and subtitle tracks the next file plays, as libmpv numbers
     * each type's tracks from 1: null leaves libmpv to choose, and a
     * subtitle of 0 turns them off. A subtitle file among the media item's
     * subtitle configurations, flagged default, is added and shown instead.
     */
    fun selectTracks(audio: Int?, subtitle: Int?) {
        aid = audio?.toString() ?: "auto"
        sid = when (subtitle) {
            null -> "auto"
            0 -> "no"
            else -> subtitle.toString()
        }
    }

    /** How much later the subtitles show, in milliseconds; earlier when negative. */
    var subtitleDelayMs: Long = 0
        set(value) {
            field = value
            if (!released) MPVLib.setPropertyDouble("sub-delay", value / 1000.0)
        }

    /** Whether the subtitles are hidden, as while a seek is under way. */
    var subtitlesHidden: Boolean = false
        set(value) {
            field = value
            if (!released) MPVLib.setPropertyBoolean("sub-visibility", !value)
        }

    /**
     * How far up the subtitles are lifted, as a fraction of the height,
     * above the controls while they show.
     */
    var subtitleLift: Float = 0f
        set(value) {
            field = value
            if (!released) MPVLib.setPropertyDouble("sub-pos", (100.0 - value * 100.0).coerceIn(0.0, 100.0))
        }

    /**
     * How large the subtitles are against their size in the window's
     * height: smaller in a window taller than wide, so that they keep the
     * size they have across it.
     */
    var subtitleScale: Float = 1f
        set(value) {
            field = value
            if (!released) MPVLib.setPropertyDouble("sub-scale", styleScale * value)
        }

    /**
     * The options that draw subtitles in the user's style (docs/clients.md
     * §6.3.36), from mpvSubtitleOptions; their sub-scale times [subtitleScale].
     */
    var subtitleOptions: Map<String, String> = emptyMap()
        set(value) {
            field = value
            if (released) return
            for ((name, v) in value) if (name != "sub-scale") MPVLib.setPropertyString(name, v)
            MPVLib.setPropertyDouble("sub-scale", styleScale * subtitleScale)
            applyMargin()
        }

    /**
     * The secondary subtitle (docs/clients.md §6.5) as an ASS script, from
     * SecondarySubtitle.mpvAss, which libmpv draws with its secondary-sid
     * under the subtitle chosen, raised [secondaryMargin] of 720 from the
     * foot meanwhile; none when null.
     */
    fun showSecondary(ass: String?, margin: Float) {
        if (ass == secondaryAss && margin == secondaryMargin) return
        secondaryAss = ass
        secondaryMargin = margin
        if (released) return
        applyMargin()
        if (loaded) addSecondary()
    }

    private var secondaryAss: String? = null
    private var secondaryMargin = 0f

    /** The secondary subtitle's file, written in the cache. */
    private val secondaryFile = File(context.cacheDir, "mavio-secondary.ass")

    /** libmpv's track of the secondary subtitle added, 0 for none. */
    private var secondaryId = 0L

    /** Adds the secondary subtitle again, as it now is, in place of the one added. */
    private fun addSecondary() {
        if (secondaryId > 0) {
            MPVLib.setPropertyString("secondary-sid", "no")
            MPVLib.command(arrayOf("sub-remove", secondaryId.toString()))
            secondaryId = 0
        }
        val ass = secondaryAss ?: return
        runCatching { secondaryFile.writeText(ass) }.getOrElse { return }
        val path = secondaryFile.absolutePath
        MPVLib.command(arrayOf("sub-add", path, "auto"))
        val count = MPVLib.getPropertyInt("track-list/count") ?: 0
        secondaryId = (count - 1 downTo 0).firstNotNullOfOrNull { i ->
            val id = MPVLib.getPropertyInt("track-list/$i/id")
            id?.takeIf {
                MPVLib.getPropertyString("track-list/$i/type") == "sub" &&
                    MPVLib.getPropertyString("track-list/$i/external-filename") == path
            }
        }?.toLong() ?: 0
        if (secondaryId == 0L) return
        MPVLib.setPropertyString("secondary-sub-ass-override", "no")
        MPVLib.setPropertyBoolean("secondary-sub-visibility", true)
        MPVLib.setPropertyString("secondary-sid", secondaryId.toString())
    }

    /** The primary subtitle's margin from the foot: the style's, raised over the secondary one. */
    private fun applyMargin() {
        val own = subtitleOptions["sub-margin-y"]?.toDoubleOrNull() ?: return
        val margin = if (secondaryAss != null) maxOf(own, secondaryMargin.toDouble()) else own
        MPVLib.setPropertyDouble("sub-margin-y", margin)
    }

    /** The sub-scale of the user's style. */
    private val styleScale: Double get() = subtitleOptions["sub-scale"]?.toDoubleOrNull() ?: 1.0

    /** Adds a subtitle file beside the media, shown when [shown]. */
    private fun addSubtitle(config: MediaItem.SubtitleConfiguration, shown: Boolean) {
        MPVLib.command(
            arrayOf("sub-add", config.uri.toString(), if (shown) "select" else "auto", config.label?.toString().orEmpty(), config.language.orEmpty()),
        )
    }

    override fun getState(): State {
        val playlist = items.mapIndexed { i, item ->
            MediaItemData.Builder(i)
                .setMediaItem(item)
                .setDurationUs(if (i == index && durationMs != C.TIME_UNSET) durationMs * 1000 else C.TIME_UNSET)
                .setIsSeekable(i == index && loaded)
                .build()
        }
        val state = when {
            !prepared || items.isEmpty() || error != null -> STATE_IDLE
            ended -> STATE_ENDED
            !loaded || buffering -> STATE_BUFFERING
            else -> STATE_READY
        }
        return State.Builder()
            .setAvailableCommands(COMMANDS)
            .setPlayWhenReady(playWhenReady, PLAY_WHEN_READY_CHANGE_REASON_USER_REQUEST)
            .setPlaybackState(state)
            .setPlayerError(error)
            .setPlaylist(playlist)
            .setCurrentMediaItemIndex(index)
            .setContentPositionMs { positionMs }
            .setVideoSize(videoSize)
            .setPlaybackParameters(PlaybackParameters(speed))
            .setNewlyRenderedFirstFrame(newFrame.also { newFrame = false })
            .build()
    }

    override fun handleSetMediaItems(
        mediaItems: List<MediaItem>,
        startIndex: Int,
        startPositionMs: Long,
    ): ListenableFuture<*> {
        items = mediaItems
        index = if (startIndex == C.INDEX_UNSET) 0 else startIndex
        startMs = if (startPositionMs == C.TIME_UNSET) 0 else startPositionMs
        if (prepared) load()
        return Futures.immediateVoidFuture()
    }

    override fun handlePrepare(): ListenableFuture<*> {
        prepared = true
        error = null
        load()
        return Futures.immediateVoidFuture()
    }

    override fun handleSetPlayWhenReady(playWhenReady: Boolean): ListenableFuture<*> {
        this.playWhenReady = playWhenReady
        MPVLib.setPropertyBoolean("pause", !playWhenReady)
        return Futures.immediateVoidFuture()
    }

    override fun handleSeek(mediaItemIndex: Int, positionMs: Long, seekCommand: Int): ListenableFuture<*> {
        val target = if (positionMs == C.TIME_UNSET) 0 else positionMs
        if (mediaItemIndex != index) {
            index = mediaItemIndex
            startMs = target
            load()
        } else {
            this.positionMs = target
            ended = false
            MPVLib.command(arrayOf("seek", (target / 1000.0).toString(), "absolute"))
        }
        return Futures.immediateVoidFuture()
    }

    override fun handleSetPlaybackParameters(playbackParameters: PlaybackParameters): ListenableFuture<*> {
        speed = playbackParameters.speed
        MPVLib.setPropertyDouble("speed", speed.toDouble())
        return Futures.immediateVoidFuture()
    }

    override fun handleSetVideoOutput(videoOutput: Any): ListenableFuture<*> {
        val next = when (videoOutput) {
            is SurfaceView -> videoOutput.holder
            is SurfaceHolder -> videoOutput
            else -> throw IllegalArgumentException("mpv renders into a SurfaceView or SurfaceHolder")
        }
        if (next !== holder) {
            detach()
            holder = next
            next.addCallback(this)
            val surface = next.surface
            if (surface != null && surface.isValid) {
                surfaceCreated(next)
                val frame = next.surfaceFrame
                resize(frame.width(), frame.height())
            }
        }
        return Futures.immediateVoidFuture()
    }

    override fun handleClearVideoOutput(videoOutput: Any?): ListenableFuture<*> {
        detach()
        return Futures.immediateVoidFuture()
    }

    override fun handleStop(): ListenableFuture<*> {
        prepared = false
        loaded = false
        ended = false
        MPVLib.command(arrayOf("stop"))
        return Futures.immediateVoidFuture()
    }

    override fun handleRelease(): ListenableFuture<*> {
        detach()
        MPVLib.removeObserver(this)
        // libmpv ends the process when called after it is destroyed, so the
        // events still queued are dropped.
        released = true
        handler.removeCallbacksAndMessages(null)
        MPVLib.destroy()
        secondaryFile.delete()
        return Futures.immediateVoidFuture()
    }

    private fun load() {
        val item = items.getOrNull(index) ?: return
        val uri = item.localConfiguration?.uri ?: return
        loaded = false
        ended = false
        positionMs = startMs
        durationMs = C.TIME_UNSET
        // Without a surface the video is not drawn; the audio still plays.
        if (!surfaceReady) MPVLib.setPropertyString("vo", "null")
        MPVLib.setPropertyString("start", if (startMs > 0) (startMs / 1000.0).toString() else "none")
        MPVLib.setPropertyBoolean("pause", !playWhenReady)
        MPVLib.setPropertyString("aid", aid)
        MPVLib.setPropertyString("sid", sid)
        MPVLib.command(arrayOf("loadfile", uri.toString(), "replace"))
    }

    private fun detach() {
        val current = holder ?: return
        current.removeCallback(this)
        if (surfaceReady) surfaceDestroyed(current)
        holder = null
    }

    override fun surfaceCreated(holder: SurfaceHolder) {
        MPVLib.attachSurface(holder.surface)
        MPVLib.setOptionString("force-window", "yes")
        MPVLib.setPropertyString("vo", "gpu")
        surfaceReady = true
    }

    override fun surfaceChanged(holder: SurfaceHolder, format: Int, width: Int, height: Int) {
        resize(width, height)
    }

    private fun resize(width: Int, height: Int) {
        MPVLib.setPropertyString("android-surface-size", "${width}x$height")
    }

    override fun surfaceDestroyed(holder: SurfaceHolder) {
        surfaceReady = false
        MPVLib.setPropertyString("vo", "null")
        MPVLib.setPropertyString("force-window", "no")
        MPVLib.detachSurface()
    }

    // libmpv's events arrive on its own thread; the state changes on the
    // player's.
    private fun update(change: () -> Unit) {
        handler.post {
            if (released) return@post
            change()
            invalidateState()
        }
    }

    override fun eventProperty(property: String) {}

    override fun eventProperty(property: String, value: Long) {
        update {
            when (property) {
                "dwidth" -> videoSize = VideoSize(value.toInt(), videoSize.height.coerceAtLeast(0))
                "dheight" -> videoSize = VideoSize(videoSize.width.coerceAtLeast(0), value.toInt())
            }
        }
    }

    override fun eventProperty(property: String, value: Boolean) {
        update {
            when (property) {
                "pause" -> paused = value
                "paused-for-cache" -> buffering = value
                "eof-reached" -> ended = value
            }
        }
    }

    override fun eventProperty(property: String, value: String) {}

    override fun eventProperty(property: String, value: Double) {
        update {
            when (property) {
                "time-pos" -> positionMs = (value * 1000).toLong()
                "duration" -> durationMs = (value * 1000).toLong()
            }
        }
    }

    override fun event(eventId: Int) {
        update {
            when (eventId) {
                MpvEvent.MPV_EVENT_FILE_LOADED -> {
                    loaded = true
                    MPVLib.setPropertyString("start", "none")
                    // The subtitle files beside the media, the default one shown.
                    val subtitles = items.getOrNull(index)?.localConfiguration?.subtitleConfigurations.orEmpty()
                    for (config in subtitles) addSubtitle(config, config.selectionFlags and C.SELECTION_FLAG_DEFAULT != 0)
                    secondaryId = 0
                    addSecondary()
                }
                // Playing again after a load or a seek, its frame shown.
                MpvEvent.MPV_EVENT_PLAYBACK_RESTART -> newFrame = true
                MpvEvent.MPV_EVENT_END_FILE -> if (!loaded && prepared) {
                    // keep-open keeps a played file loaded, so it ends
                    // only when it failed to open.
                    error = PlaybackException(
                        "libmpv could not play the source",
                        null,
                        PlaybackException.ERROR_CODE_IO_UNSPECIFIED,
                    )
                }
            }
        }
    }

    private companion object {
        val OBSERVED = listOf(
            "time-pos" to MpvFormat.MPV_FORMAT_DOUBLE,
            "duration" to MpvFormat.MPV_FORMAT_DOUBLE,
            "pause" to MpvFormat.MPV_FORMAT_FLAG,
            "paused-for-cache" to MpvFormat.MPV_FORMAT_FLAG,
            "eof-reached" to MpvFormat.MPV_FORMAT_FLAG,
            "dwidth" to MpvFormat.MPV_FORMAT_INT64,
            "dheight" to MpvFormat.MPV_FORMAT_INT64,
        )

        val COMMANDS: Player.Commands = Player.Commands.Builder()
            .addAll(
                COMMAND_PLAY_PAUSE,
                COMMAND_PREPARE,
                COMMAND_STOP,
                COMMAND_SEEK_TO_DEFAULT_POSITION,
                COMMAND_SEEK_IN_CURRENT_MEDIA_ITEM,
                COMMAND_SEEK_BACK,
                COMMAND_SEEK_FORWARD,
                COMMAND_SEEK_TO_MEDIA_ITEM,
                COMMAND_SET_SPEED_AND_PITCH,
                COMMAND_GET_CURRENT_MEDIA_ITEM,
                COMMAND_GET_TIMELINE,
                COMMAND_SET_MEDIA_ITEM,
                COMMAND_CHANGE_MEDIA_ITEMS,
                COMMAND_SET_VIDEO_SURFACE,
                COMMAND_RELEASE,
            )
            .build()
    }
}
