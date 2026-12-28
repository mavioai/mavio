package dev.mavio.app.tv

import android.app.PictureInPictureParams
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioManager
import android.os.SystemClock
import android.util.Rational
import android.view.View
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.zIndex
import androidx.core.app.PictureInPictureModeChangedInfo
import androidx.core.net.toUri
import androidx.core.util.Consumer
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.media3.common.C
import androidx.media3.common.ColorInfo
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaSession
import androidx.media3.ui.SubtitleView
import androidx.media3.ui.compose.ContentFrame
import androidx.media3.ui.compose.PlayerSurface
import androidx.media3.ui.compose.state.rememberPlayPauseButtonState
import androidx.media3.ui.compose.state.rememberProgressStateWithTickInterval
import dev.mavio.core.AppModel
import dev.mavio.core.AudioStream
import dev.mavio.core.CardKind
import dev.mavio.core.CoreException
import dev.mavio.core.Details
import dev.mavio.core.Episode
import dev.mavio.core.PlayKind
import dev.mavio.core.PlaybackInfo
import dev.mavio.core.PlaybackOptions
import dev.mavio.core.PlaybackSession
import dev.mavio.core.SecondarySubtitle
import dev.mavio.player.loadSecondary
import dev.mavio.player.primaryBilingual
import dev.mavio.player.secondaryRaise
import dev.mavio.player.secondaryTracks
import dev.mavio.player.showMpvSecondary
import dev.mavio.player.showSecondary
import dev.mavio.core.Source
import dev.mavio.core.SubtitleStream
import dev.mavio.core.SubtitleTrack
import dev.mavio.core.Trickplay
import dev.mavio.core.itemRights
import dev.mavio.design.MavioSpacing
import dev.mavio.core.SubtitleAppearance
import dev.mavio.player.mpvSubtitleOptions
import dev.mavio.player.show
import dev.mavio.ui.ASS_OVERRIDES
import dev.mavio.ui.stepped
import dev.mavio.player.GroupControls
import dev.mavio.player.GroupPlayer
import dev.mavio.player.ItemExtras
import dev.mavio.player.MpvPlayer
import dev.mavio.player.PlaybackRetry
import dev.mavio.player.PlayerEngine
import dev.mavio.player.Seek
import dev.mavio.player.SubtitleSearch
import dev.mavio.player.SubtitleShift
import dev.mavio.player.UpNext
import dev.mavio.player.chooseTracks
import dev.mavio.player.createPlayer
import dev.mavio.player.engineFor
import dev.mavio.player.itemExtras
import dev.mavio.player.playing
import dev.mavio.player.rememberBuffering
import dev.mavio.player.rememberGroupPlayer
import dev.mavio.player.rememberSeek
import dev.mavio.ui.Artwork
import dev.mavio.ui.Assistant
import dev.mavio.ui.AssistantPlayer
import dev.mavio.ui.AssistantPlayerEffect
import dev.mavio.ui.Focusable
import dev.mavio.ui.LocalAssistant
import dev.mavio.ui.LocalFocusShake
import dev.mavio.ui.LocalPrefs
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.Quality
import dev.mavio.ui.R
import dev.mavio.ui.TrickplayThumbnail
import dev.mavio.ui.TvScrolling
import dev.mavio.ui.chooseSheets
import dev.mavio.ui.focusArtwork
import dev.mavio.ui.focusCard
import dev.mavio.ui.focused
import dev.mavio.ui.languageName
import dev.mavio.ui.groupChip
import dev.mavio.ui.groupWaitingFor
import dev.mavio.ui.minutesText
import dev.mavio.ui.range
import dev.mavio.ui.resolution
import dev.mavio.ui.selectable
import dev.mavio.ui.shakes
import dev.mavio.ui.surround
import dev.mavio.ui.text
import dev.mavio.ui.theme
import dev.mavio.ui.trackName
import java.time.Duration
import java.util.Date
import java.util.UUID
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import mavio.acquisition.v1.Subtitle.ScoredSubtitle
import mavio.assistant.v1.Assistant.ControlCommand
import mavio.session.v1.Syncplay.SyncPlayState

/** How long the controller stays after the last press while playing. */
private const val CONTROLLER_TIMEOUT_MS = 3000L

/** How long a seek waits after the last press before it lands. */
private const val SEEK_DELAY_MS = 1000L

/** Presses closer than this, in milliseconds, make one seek that speeds up. */
private const val STREAK_GAP_MS = 700L

/** The seek's step by how many presses it has had: 10 seconds, 30 after three, 60 after eight. */
private fun stepOf(presses: Int): Long = when {
    presses <= 3 -> 10_000L
    presses <= 8 -> 30_000L
    else -> 60_000L
}

/** How long a change's line stays at the bottom left. */
private const val NOTICE_MS = 2500L

/** The margins of the controller: 5 % of the screen across, 3.5 % below. */
private val SIDE = 96.dp
private val FOOT = 38.dp
private val TOP = 54.dp

/** How far the controller's gradient reaches above its text. */
private val CONTROLLER_FADE = 160.dp

/** How far above the controller the subtitles stand while it shows. */
private val SUBTITLE_GAP = 16.dp

/** The height of every tile of a panel, so that the tiles of a panel are alike. */
private val TILE_HEIGHT = 80.dp

/** The width of the thumbnail sought to, and of those beside it. */
private val FRAME_WIDE = 384.dp
private val FRAME_NARROW = 240.dp

/** The width of a card of a panel: an episode, a chapter. */
private val CARD_WIDTH = 300.dp

/** Room kept beside an element focus moves to in a panel, beyond the scale focus gives it. */
private val REVEAL_ROOM = 48.dp

/**
 * Cinema-calibrated OSD palette for television playback.
 *
 * Pure `#FFFFFF` on a large dark-room television causes glare and local-dimming
 * blooming, and during HDR10/HLG/Dolby Vision playback Android TV maps SDR
 * white to high nit levels. Following ITU-R BT.2408 graphics-white guidance and
 * dark-room cinema player practice, [Sdr] caps foreground white around ~82%
 * sRGB (~63% linear light) and [Hdr] attenuates further to ~68% sRGB (~43%
 * linear light) while preserving >7.5:1 contrast over deeper scrims and glass.
 */
@Immutable
private data class PlayerPalette(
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
    }
}

/** The active cinema OSD palette of the player. */
private val LocalPlayerPalette = staticCompositionLocalOf { PlayerPalette.Sdr }

/** Shortcut to read the active player OSD palette. */
private val playerPalette: PlayerPalette
    @Composable get() = LocalPlayerPalette.current

/** Whether [tracks] has a selected HDR video track; null when no video track is reported yet. */
@OptIn(UnstableApi::class)
private fun isHdrVideo(tracks: Tracks): Boolean? {
    var sawVideo = false
    for (group in tracks.groups) {
        if (group.type != C.TRACK_TYPE_VIDEO || !group.isSelected) continue
        for (i in 0 until group.length) {
            if (!group.isTrackSelected(i)) continue
            sawVideo = true
            if (ColorInfo.isTransferHdr(group.getTrackFormat(i).colorInfo)) return true
        }
    }
    return if (sawVideo) false else null
}

/** A playback the server started, with the engine that plays it. */
private class Playback(val session: PlaybackSession, val info: PlaybackInfo, val details: Details?, val engine: PlayerEngine) {
    /** The source played, with its streams. */
    val source: Source? = details?.sources?.firstOrNull { it.mediaSourceId == info.mediaSourceId }

    /** The secondary subtitle's stream (docs/clients.md §6.5), -1 for none. */
    var secondary by mutableIntStateOf(info.secondarySubtitleStreamIndex ?: -1)

    /** The secondary subtitle's text, once read. */
    var secondaryText by mutableStateOf<SecondarySubtitle?>(null)

    /** The secondary subtitle shown: none while the subtitle chosen is bilingual itself. */
    val shownSecondary: SecondarySubtitle?
        get() = secondaryText.takeUnless { primaryBilingual(info, info.subtitleStreamIndex ?: -1) }
}

/** Where the player was, kept as it goes so the server hears it when the player closes. */
private class Position {
    var ms = 0L
    var ended = false
}

/**
 * The audio and subtitle streams picked, by the server's indexes (-1 turns
 * the subtitles off), and the quality.
 */
private data class Selection(val audio: Int? = null, val subtitle: Int? = null, val quality: Quality = Quality.AUTO)

/** The tabs of the controller, in their order (docs/tv.md §7). */
private enum class PlayerTab(val label: Int) {
    INFO(R.string.player_info),
    EPISODES(R.string.player_episodes),
    CHAPTERS(R.string.player_chapters),
    SUBTITLES(R.string.player_subtitles),
    AUDIO(R.string.player_audio),
    QUALITY(R.string.player_quality),
    SPEED(R.string.player_speed),
    MORE(R.string.player_more),
}

/** A change told in a line at the bottom left. */
private class Notice(val icon: Int, val text: String, val key: Long)

/**
 * What the controller keeps while the streams change, which starts its
 * playback again: the tab open and whether focus is in its panel, the line
 * told, whether the card of the next episode was dismissed, the series'
 * episodes, and whether the subtitles' search shows.
 */
private class Options {
    var tab by mutableStateOf<PlayerTab?>(null)
    var inPanel by mutableStateOf(false)
    var notice by mutableStateOf<Notice?>(null)
    var upNextDismissed by mutableStateOf(false)
    var series by mutableStateOf<Details?>(null)

    /** Whether the subtitles tab shows the providers' search. */
    var searching by mutableStateOf(false)

    /** The playback speed chosen by the user, preserved across stream and engine reloads. */
    var speed by mutableFloatStateOf(1f)

    fun tell(icon: Int, text: String) {
        notice = Notice(icon, text, SystemClock.uptimeMillis())
    }
}

/** A seek through the thumbnails: where it goes, where it began, its step. */
private data class Scrub(val target: Long, val origin: Long, val step: Long)

/** The speeds the player offers. */
private val SPEEDS = listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f)

/**
 * The player on a television (docs/tv.md §7): the video over the whole
 * screen, and over it the controller. Media3 plays what it can and every
 * stream the server processes; libmpv plays the other sources directly,
 * and takes over from Media3 at its position when Media3 cannot play a
 * source after all. Picking other streams starts again where it was. The
 * server hears the progress as it plays and where it stopped; at the end
 * the next episode plays, else back returns.
 */
@OptIn(UnstableApi::class)
@Composable
fun PlayerPage(model: AppModel, page: Page.Player) {
    val context = LocalContext.current
    val pages = LocalPages.current
    val unreachable = stringResource(R.string.auth_unreachable)
    val prefs = LocalPrefs.current
    var playback by remember(page) { mutableStateOf<Playback?>(null) }
    var failure by remember(page) { mutableStateOf<String?>(null) }
    var selection by remember(page) { mutableStateOf(Selection(quality = prefs.quality)) }
    // Where the next start begins: the resume position, then where the streams changed.
    var resume by remember(page) { mutableStateOf(page.start) }
    var sourceId by remember(page) { mutableStateOf(page.mediaSourceId) }
    var details by remember(page) { mutableStateOf<Details?>(null) }
    val options = remember(page) { Options() }
    // The item's credits and chapters' images, and the files of its subtitles, as the web UI's.
    var extras by remember(page) { mutableStateOf(ItemExtras.NONE) }
    LaunchedEffect(page) { extras = model.itemExtras(page.serverId, page.itemId) }
    // An administrator searches the providers' subtitles of a movie or episode.
    var admin by remember(page.serverId) { mutableStateOf(false) }
    LaunchedEffect(page.serverId) { admin = runCatching { model.itemRights(page.serverId).admin }.getOrDefault(false) }
    val kind = details?.card?.kind
    val search = remember(page, admin, kind) {
        SubtitleSearch(model, page.serverId, page.itemId).takeIf { admin && (kind == CardKind.MOVIE || kind == CardKind.EPISODE || kind == CardKind.JAV) }
    }
    val scope = rememberCoroutineScope()
    KeepScreenOn()
    LaunchedEffect(page, selection) {
        // The secondary subtitle stays as streams change, as the web UI's.
        val secondary = playback?.secondary
        playback = null
        var session: PlaybackSession? = null
        try {
            val item = details ?: runCatching { model.client.details(page.serverId, page.itemId) }.getOrNull()
            details = item
            if (resume == null && item != null) {
                item.position?.takeIf { !it.isZero && !it.isNegative }?.let { resume = it }
            }
            session = model.play(page.serverId, page.itemId, PlaybackOptions(sourceId, selection.audio, selection.subtitle, selection.quality.bitrate(model.local(page.serverId)), resume, false, secondary))
            val info = session.info()
            sourceId = info.mediaSourceId
            val source = item?.sources?.firstOrNull { it.serverId == page.serverId && it.mediaSourceId == info.mediaSourceId }
            playback = Playback(session, info, item, engineFor(info, source))
        } catch (e: CancellationException) {
            session?.let { model.finish(page.serverId, it, resume) }
            throw e
        } catch (e: Exception) {
            // A server that can't be reached is said so, rather than the core's reason.
            failure = if (e is CoreException.Unreachable) unreachable else e.message ?: e.toString()
        }
    }
    val p = playback
    // The secondary subtitle's text, read whole as it changes.
    LaunchedEffect(p, p?.secondary) {
        val pb = p ?: return@LaunchedEffect
        pb.secondaryText = null
        val url = pb.info.subtitles.firstOrNull { it.streamIndex == pb.secondary }?.textUrl ?: return@LaunchedEffect
        pb.secondaryText = loadSecondary(url)
    }
    val next = p?.details?.next
    var engine by remember(p) { mutableStateOf(p?.engine) }
    var startMs by remember(p) { mutableLongStateOf(p?.info?.startPosition?.toMillis() ?: 0) }
    val position = remember(p) { Position().also { it.ms = startMs } }
    // The subtitle offset, kept as streams change, as the web UI's.
    val shift = remember(page) { SubtitleShift() }
    val player = remember(p, engine) {
        // A group's member waits for the group to play.
        val follows = model.syncPlay.joined.value.playing(page.serverId, page.itemId) != null
        p?.let {
            createPlayer(context, engine ?: it.engine, it.info, it.source, startMs, autoplay = !follows, subtitles = shift).also { pl ->
                if (!follows && options.speed != 1f) pl.setPlaybackSpeed(options.speed)
            }
        }
    }
    // The SyncPlay group playing the item, which the controller asks instead of the player.
    val group = rememberGroupPlayer(model, page.serverId, page.itemId, player) { pages.back() }
    val currentGroup by rememberUpdatedState(group)
    val controls = remember(player) { player?.let { GroupControls(it) { currentGroup } } }
    val playNext = when {
        group != null && (group.hasNext || next != null) -> { { group.next(listOfNotNull(next?.card?.itemId)) } }
        else -> next?.let { e -> { pages.replace(Page.Player(page.serverId, e.card.itemId, e.card.title, null, e.position)) } }
    }
    val currentNext by rememberUpdatedState(playNext)
    var hdrTracks by remember(player) { mutableStateOf(player?.let { isHdrVideo(it.currentTracks) }) }
    DisposableEffect(p) {
        onDispose {
            if (p != null && !position.ended) model.finish(page.serverId, p.session, Duration.ofMillis(position.ms))
        }
    }
    DisposableEffect(player) {
        val retry = player?.let { PlaybackRetry(it) }
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                if (state == Player.STATE_ENDED && p != null && !position.ended) {
                    position.ended = true
                    model.finish(page.serverId, p.session, null)
                    val g = currentGroup
                    when {
                        g != null -> g.ended()
                        // The next episode plays only while the settings say so, and
                        // not once its card was dismissed.
                        else -> currentNext?.takeIf { prefs.autoplayNext && !options.upNextDismissed }?.invoke() ?: pages.back()
                    }
                }
            }

            override fun onTracksChanged(tracks: Tracks) {
                hdrTracks = isHdrVideo(tracks)
                if (p != null && player is ExoPlayer) chooseTracks(player, tracks, p.info, p.source)
            }

            override fun onPlayerError(error: PlaybackException) {
                if (retry?.retries(error) == true) return
                if (p != null && engine == PlayerEngine.MEDIA3 && p.info.kind == PlayKind.DIRECT_PLAY) {
                    startMs = player?.currentPosition ?: startMs
                    engine = PlayerEngine.MPV
                } else {
                    failure = error.message ?: error.errorCodeName
                }
            }
        }
        player?.addListener(listener)
        retry?.let { player?.addListener(it) }
        onDispose {
            retry?.cancel()
            player?.removeListener(listener)
            player?.release()
        }
    }
    // The server hears the position every tick; it reports every ten
    // seconds and on pause and seek.
    LaunchedEffect(player) {
        val pl = player ?: return@LaunchedEffect
        val session = p?.session ?: return@LaunchedEffect
        while (true) {
            delay(1000)
            if (pl.playbackState == Player.STATE_READY || pl.playbackState == Player.STATE_BUFFERING) {
                position.ms = pl.currentPosition
                runCatching { session.update(Duration.ofMillis(position.ms), !pl.isPlaying) }
            }
        }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { player?.pause() }
    // The system's media controls, the remote's media keys and the
    // assistant drive the player through its session; the next episode's
    // starts while this one's player goes, so each has an ID of its own.
    DisposableEffect(controls) {
        val session = controls?.let { MediaSession.Builder(context, it).setId(UUID.randomUUID().toString()).build() }
        onDispose { session?.release() }
    }
    // The assistant controls the player as the remote does.
    val currentSelection by rememberUpdatedState(selection)
    val assistantPlayer = remember(p, player, controls) {
        val pl = controls ?: player
        if (p == null || pl == null) return@remember null
        object : AssistantPlayer {
            override val playing
                get() = Assistant.playing(
                    page.itemId,
                    pl.currentPosition,
                    paused = !pl.playWhenReady,
                    speed = pl.playbackParameters.speed.toDouble(),
                    audio = p.info.audioStreamIndex,
                    subtitle = p.info.subtitleStreamIndex,
                )

            override fun control(command: ControlCommand, value: Double): Boolean {
                when (command) {
                    ControlCommand.CONTROL_COMMAND_PAUSE -> pl.pause()
                    ControlCommand.CONTROL_COMMAND_RESUME -> pl.play()
                    ControlCommand.CONTROL_COMMAND_STOP -> pages.back()
                    ControlCommand.CONTROL_COMMAND_SEEK -> pl.seekTo((value * 1000).toLong().coerceAtLeast(0))
                    ControlCommand.CONTROL_COMMAND_SEEK_BY -> pl.seekTo((pl.currentPosition + (value * 1000).toLong()).coerceAtLeast(0))
                    ControlCommand.CONTROL_COMMAND_SPEED -> {
                        if (value <= 0) return false
                        options.speed = value.toFloat()
                        pl.setPlaybackSpeed(value.toFloat())
                    }
                    ControlCommand.CONTROL_COMMAND_NEXT -> (currentNext ?: return false)()
                    // The player fills the screen already.
                    ControlCommand.CONTROL_COMMAND_FULLSCREEN -> Unit
                    else -> return false
                }
                return true
            }

            override fun streams(audio: Int?, subtitle: Int?): Boolean {
                val current = Selection(p.info.audioStreamIndex, p.info.subtitleStreamIndex ?: -1, currentSelection.quality)
                resume = Duration.ofMillis(pl.currentPosition)
                selection = current.copy(audio = audio ?: current.audio, subtitle = subtitle ?: current.subtitle)
                return true
            }
        }
    }
    AssistantPlayerEffect(assistantPlayer)
    val seek = rememberSeek(player)
    val pip = rememberPictureInPicture(player)
    // How far up the subtitles go, a fraction of the height, above the controller while it shows.
    var lift by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(player, lift) { (player as? MpvPlayer)?.subtitleLift = lift }
    // The user's subtitle style (docs/clients.md §6.3.36).
    val looks = prefs.subtitles
    LaunchedEffect(Unit) { looks.load(model) }
    val look = looks.look
    LaunchedEffect(player, look) {
        (player as? MpvPlayer)?.subtitleOptions = mpvSubtitleOptions(look, context)
    }
    val secondaryShown = p?.shownSecondary
    LaunchedEffect(player, look, secondaryShown) {
        (player as? MpvPlayer)?.let { showMpvSecondary(it, secondaryShown, look, context) }
    }

    val isHdr = hdrTracks ?: (p?.let { it.info.kind != PlayKind.TRANSCODE && it.source?.range != null } == true)
    val palette = if (isHdr) PlayerPalette.Hdr else PlayerPalette.Sdr

    CompositionLocalProvider(LocalPlayerPalette provides palette) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            when {
                player != null && engine == PlayerEngine.MPV -> PlayerSurface(player, Modifier.fillMaxSize())
                player != null -> {
                    ContentFrame(player, Modifier.fillMaxSize())
                    Subtitles(player, hidden = seek != null, lift, look, secondaryShown)
                }
            }
            // A seek that has not landed hides the frame from before it.
            if (seek?.hidden == true) Box(Modifier.fillMaxSize().background(Color.Black))
            val error = failure
            if (error != null) {
                Failure(error)
            } else if (player != null && p != null) {
                Controller(
                    model,
                    page,
                    controls ?: player,
                    p,
                    selection.quality,
                    shift,
                    seek,
                    options,
                    playNext,
                    // The card of the next episode, unless a group plays.
                    next.takeIf { group == null },
                    group,
                    pip,
                    extras,
                    search,
                    admin,
                    { lift = it },
                    // A subtitle downloaded from the search plays once the item's
                    // streams have it: playback starts again with it where it is.
                    onDownloaded = { path ->
                        val at = player.currentPosition
                        scope.launch {
                            val fresh = model.itemExtras(page.serverId, page.itemId)
                            extras = fresh
                            options.searching = false
                            val index = fresh.subtitleStream(p.info.mediaSourceId, path) ?: return@launch
                            details = null
                            resume = Duration.ofMillis(at)
                            selection = Selection(p.info.audioStreamIndex, index, selection.quality)
                        }
                    },
                ) { picked ->
                    resume = Duration.ofMillis(player.currentPosition)
                    // The quality stays this device's, as the web UI's.
                    prefs.quality = picked.quality
                    selection = picked
                }
            } else {
                CircularProgressIndicator(Modifier.align(Alignment.Center), color = palette.spinner, strokeWidth = 4.dp)
            }
        }
    }
}

/** Keeps the screen on while the player is open. */
@Composable
private fun KeepScreenOn() {
    val activity = LocalActivity.current ?: return
    DisposableEffect(activity) {
        activity.window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose { activity.window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) }
    }
}

/** Picture in picture: whether the player is in it, and going in where the television can. */
private class Pip(val active: Boolean, val enter: (() -> Unit)?)

/** Picture in picture for the player, as the phone's, where the television offers it. */
@Composable
private fun rememberPictureInPicture(player: Player?): Pip {
    val activity = LocalActivity.current as? ComponentActivity
    var active by remember { mutableStateOf(activity?.isInPictureInPictureMode == true) }
    DisposableEffect(activity) {
        if (activity == null) return@DisposableEffect onDispose {}
        val listener = Consumer<PictureInPictureModeChangedInfo> { active = it.isInPictureInPictureMode }
        activity.addOnPictureInPictureModeChangedListener(listener)
        onDispose { activity.removeOnPictureInPictureModeChangedListener(listener) }
    }
    val supported = activity?.packageManager?.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) == true
    if (activity == null || player == null || !supported) return Pip(active, null)
    return Pip(active) {
        val size = player.videoSize
        val builder = PictureInPictureParams.Builder()
        if (size.width > 0 && size.height > 0) {
            val ratio = (size.width * size.pixelWidthHeightRatio / size.height).coerceIn(1f / 2.39f, 2.39f)
            builder.setAspectRatio(Rational((ratio * 1000).toInt(), 1000))
        }
        runCatching { activity.enterPictureInPictureMode(builder.build()) }
    }
}

/**
 * The subtitles Media3 decodes, drawn by its own view over the video;
 * libmpv draws its own. They hide while [hidden], and stand [lift] of the
 * height up from the foot when that is above where they stand. The
 * [secondary] subtitle shows in a view of its own under them, which they
 * stand above.
 */
@OptIn(UnstableApi::class)
@Composable
private fun Subtitles(player: Player, hidden: Boolean, lift: Float, look: SubtitleAppearance, secondary: SecondarySubtitle?) {
    var view by remember { mutableStateOf<SubtitleView?>(null) }
    DisposableEffect(player, view) {
        val v = view ?: return@DisposableEffect onDispose {}
        val listener = object : Player.Listener {
            override fun onCues(cueGroup: CueGroup) = v.setCues(cueGroup.cues)
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }
    // The secondary subtitle's line at the player's position, kept as it plays.
    var line by remember(secondary) { mutableStateOf<String?>(null) }
    LaunchedEffect(player, secondary) {
        secondary ?: return@LaunchedEffect
        while (true) {
            line = secondary.textAt(Duration.ofMillis(player.currentPosition))?.text
            delay(100)
        }
    }
    val lines = line?.lines()?.size ?: 0
    AndroidView(
        { context -> SubtitleView(context).also { view = it } },
        Modifier.fillMaxSize(),
        update = {
            it.show(look, lift = lift)
            if (lines > 0) it.setBottomPaddingFraction(maxOf(look.bottomMargin, lift) + secondaryRaise(look, 1f, lines))
            it.visibility = if (hidden) View.INVISIBLE else View.VISIBLE
        },
    )
    if (secondary != null) {
        AndroidView(
            { context -> SubtitleView(context) },
            Modifier.fillMaxSize(),
            update = {
                it.showSecondary(line, look, 1f, lift)
                it.visibility = if (hidden) View.INVISIBLE else View.VISIBLE
            },
        )
    }
}

/** How focus leaves a panel: only as the controller moves it, noting a move down out of it. */
private class PanelExit {
    /** Set while the controller moves focus out of the panel. */
    var leaving = false

    /** Set when the D-pad tried to move focus down out of the panel. */
    var down = false
}

/** The streak of seeks of the arrows: its presses, the last one's time, and the seek's landing. */
private class Streak {
    var presses = 0
    var last = 0L
    var landing: Job? = null
}

/**
 * The controller over the video (docs/tv.md §7). Playing, nothing shows
 * but the SyncPlay group's chip; any key brings up the bar along the
 * bottom: the title and the source's badges, the time and when the item
 * ends, a timeline with what is buffered and where chapters start, and a
 * row of tabs. Down moves focus into the tabs, each opening its panel of
 * choices above them as it takes focus, left and right moving among them;
 * up or select enters the panel, down leaves it for its tab and the tabs
 * for the bar. Left and right seek through the trickplay thumbnails, by
 * longer steps as they repeat, landing a second after the last press or at
 * once with select; back returns to where the seek began. Select pauses,
 * showing the bar, and plays on, hiding it. At an episode's end the next
 * one is offered in a card, and changes are told in a line at the bottom
 * left. Back closes the panel, then the tabs, then the bar, then the
 * player.
 */
@OptIn(UnstableApi::class)
@kotlin.OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Controller(
    model: AppModel,
    page: Page.Player,
    player: Player,
    playback: Playback,
    quality: Quality,
    shift: SubtitleShift,
    seek: Seek?,
    options: Options,
    playNext: (() -> Unit)?,
    upNext: Episode?,
    group: GroupPlayer?,
    pip: Pip,
    extras: ItemExtras,
    search: SubtitleSearch?,
    admin: Boolean,
    onLift: (Float) -> Unit,
    onDownloaded: (String) -> Unit,
    onPick: (Selection) -> Unit,
) {
    val pages = LocalPages.current
    val context = LocalContext.current
    val prefs = LocalPrefs.current
    val density = LocalDensity.current
    val focusManager = LocalFocusManager.current
    val shaker = LocalFocusShake.current
    val scope = rememberCoroutineScope()
    val looks = prefs.subtitles
    val restyle: (SubtitleAppearance) -> Unit = { next -> scope.launch { runCatching { looks.save(model, next) } } }
    val playPause = rememberPlayPauseButtonState(player)
    val progress = rememberProgressStateWithTickInterval(player, 500, scope)
    var shown by remember { mutableStateOf(options.tab != null) }
    // The group's dialog, opened from the More tab, keeps the controller that hosts it.
    var held by remember { mutableStateOf(false) }
    var scrub by remember { mutableStateOf<Scrub?>(null) }
    val streak = remember { Streak() }
    var pressed by remember { mutableLongStateOf(0L) }
    val idle = remember { FocusRequester() }
    val tabFocus = remember { PlayerTab.entries.associateWith { FocusRequester() } }
    val entry = remember { FocusRequester() }
    val panelFocus = remember { FocusRequester() }
    val exit = remember { PanelExit() }
    val shake = { shaker?.let { s -> scope.launch { s.shake() } } }

    val info = playback.info
    val details = playback.details
    val source = playback.source
    val episode = details?.series != null
    val chapters = source?.chapters.orEmpty()
    val speedFree = player.isCommandAvailable(Player.COMMAND_SET_SPEED_AND_PITCH)
    val assistant = LocalAssistant.current?.takeIf { it.server != null }
    val more = playNext != null || episode || pip.enter != null || assistant != null || group != null
    val volume = rememberVolume()
    val tabs = buildList {
        add(PlayerTab.INFO)
        if (episode) add(PlayerTab.EPISODES)
        if (chapters.size > 1) add(PlayerTab.CHAPTERS)
        if (info.subtitles.isNotEmpty() || search != null) add(PlayerTab.SUBTITLES)
        if (source?.audio.orEmpty().isNotEmpty() || volume != null) add(PlayerTab.AUDIO)
        add(PlayerTab.QUALITY)
        if (speedFree) add(PlayerTab.SPEED)
        if (more) add(PlayerTab.MORE)
    }
    // The subtitles' search closes with their tab.
    LaunchedEffect(options.tab) { if (options.tab != PlayerTab.SUBTITLES) options.searching = false }
    // The panel's tab gone, as the speed once a group plays, closes it.
    LaunchedEffect(tabs) {
        if (options.tab != null && options.tab !in tabs) {
            options.tab = null
            options.inPanel = false
            runCatching { idle.requestFocus() }
        }
    }

    fun request(r: FocusRequester): Boolean = runCatching { r.requestFocus() }.getOrDefault(false)

    // Focus on a tab opens its panel above the tabs.
    val focusTab = { t: PlayerTab ->
        options.tab = t
        options.inPanel = false
        exit.leaving = true
        val done = request(tabFocus.getValue(t))
        exit.leaving = false
        if (!done) {
            scope.launch {
                withFrameNanos {}
                request(tabFocus.getValue(t))
            }
        }
    }
    // Focus enters the panel on its current choice, else its first.
    val enterPanel = {
        if (request(entry) || request(panelFocus)) options.inPanel = true else shake()
    }
    // Opens a tab and moves focus straight into its panel's current choice.
    val openTabInPanel = { t: PlayerTab ->
        shown = true
        options.tab = t
        options.inPanel = true
        scope.launch {
            repeat(5) {
                withFrameNanos {}
                if (request(entry) || request(panelFocus)) return@launch
            }
            focusTab(t)
        }
        Unit
    }
    val leaveTabs = {
        options.tab = null
        options.inPanel = false
        shown = true
        request(idle)
    }
    val hideController = {
        options.tab = null
        options.inPanel = false
        options.searching = false
        shown = false
        request(idle)
    }
    // The tab open, and focus in it or its panel, as the streams changed, come back.
    LaunchedEffect(Unit) {
        val t = options.tab ?: return@LaunchedEffect
        repeat(5) {
            withFrameNanos {}
            val done = if (options.inPanel) request(entry) || request(panelFocus) else request(tabFocus.getValue(t))
            if (done) return@LaunchedEffect
        }
    }

    val land = {
        streak.landing?.cancel()
        scrub?.let { player.seekTo(it.target) }
        scrub = null
        streak.presses = 0
    }
    val nudge = { forward: Boolean, repeat: Boolean ->
        val ready = player.playbackState == Player.STATE_READY || player.playbackState == Player.STATE_BUFFERING
        // The media keys seek from the tabs as well, which then close.
        if (options.tab != null) leaveTabs()
        if (scrub == null && !ready) {
            shown = true
        } else {
            val now = SystemClock.uptimeMillis()
            streak.presses = if (repeat || now - streak.last < STREAK_GAP_MS) streak.presses + 1 else 1
            streak.last = now
            val step = stepOf(streak.presses)
            val was = scrub
            val total = player.duration.takeIf { it > 0 }
            val from = was?.target ?: player.currentPosition
            val target = (from + if (forward) step else -step).coerceIn(0, total?.let { (it - 1000).coerceAtLeast(0) } ?: Long.MAX_VALUE)
            scrub = Scrub(target, was?.origin ?: player.currentPosition, step)
            streak.landing?.cancel()
            streak.landing = scope.launch {
                delay(SEEK_DELAY_MS)
                land()
            }
            shown = true
        }
    }
    val toggle = {
        val paused = !playPause.showPlay
        playPause.onClick()
        // Paused, the controller stays; playing on, it goes.
        shown = paused
    }

    val duration = progress.durationMs.coerceAtLeast(0)
    val positionMs = progress.currentPositionMs.coerceAtLeast(0)
    // The card of the next episode: from the credits, else shortly before
    // the end, until it starts the next or is dismissed, as the web UI's.
    val timing = remember(duration, extras.creditsMs) { UpNext(duration, extras.creditsMs) }
    val upNextDue = upNext != null && prefs.autoplayNext && !options.upNextDismissed && scrub == null && timing.shows(positionMs)
    val upNextShown = upNextDue && !shown && options.tab == null && !pip.active
    // Its countdown run out within the credits starts the next.
    val startsNext = upNextDue && timing.starts(positionMs)
    LaunchedEffect(startsNext) { if (startsNext) playNext?.invoke() }

    LaunchedEffect(shown, pressed, playPause.showPlay, options.tab, held, scrub) {
        if (shown && !playPause.showPlay && options.tab == null && !held && scrub == null) {
            delay(CONTROLLER_TIMEOUT_MS)
            shown = false
        }
    }
    val visible = (shown || options.tab != null || scrub != null || held) && !pip.active
    // Outside the tabs and the panel, focus stays on the page, which shows none.
    LaunchedEffect(visible) {
        if (visible) return@LaunchedEffect
        options.tab = null
        options.inPanel = false
        withFrameNanos {}
        runCatching { idle.requestFocus() }
    }
    BackHandler(!pip.active) {
        when {
            scrub != null -> {
                streak.landing?.cancel()
                scrub = null
                streak.presses = 0
                shown = true
            }
            options.tab != null || shown -> hideController()
            upNextShown -> options.upNextDismissed = true
            else -> pages.back()
        }
    }
    // The activity indicator shows with the frame a seek hides.
    val buffering = rememberBuffering(player) || seek?.hidden == true
    // The subtitles stand above the controller while it shows, as the web UI's.
    var bottom by remember { mutableFloatStateOf(0f) }
    var controllerTop by remember { mutableFloatStateOf(0f) }
    var barHeight by remember { mutableFloatStateOf(0f) }
    val lift = if (visible && bottom > 0f && controllerTop > 0f) (bottom - controllerTop + with(density) { SUBTITLE_GAP.toPx() }) / bottom else 0f
    LaunchedEffect(lift) { onLift(lift) }
    DisposableEffect(Unit) { onDispose { onLift(0f) } }

    Box(
        Modifier
            .fillMaxSize()
            .onGloballyPositioned { bottom = it.boundsInRoot().bottom }
            .onPreviewKeyEvent { e ->
                val down = e.type == KeyEventType.KeyDown
                if (down) pressed = System.nanoTime()
                val repeat = e.nativeKeyEvent.repeatCount > 0
                val key = e.key
                val select = key == Key.DirectionCenter || key == Key.Enter || key == Key.NumPadEnter
                val direction = when (key) {
                    Key.DirectionUp -> FocusDirection.Up
                    Key.DirectionDown -> FocusDirection.Down
                    Key.DirectionLeft -> FocusDirection.Left
                    Key.DirectionRight -> FocusDirection.Right
                    else -> null
                }
                val tab = options.tab
                when {
                    key == Key.MediaPlayPause || key == Key.MediaPlay || key == Key.MediaPause -> {
                        if (down && !repeat) toggle()
                        true
                    }
                    key == Key.MediaRewind || key == Key.MediaFastForward -> {
                        if (down) nudge(key == Key.MediaFastForward, repeat)
                        true
                    }
                    pip.active -> false
                    // A seek takes the arrows, and the rest of the D-pad lands it.
                    scrub != null && (direction != null || select) -> {
                        if (down) {
                            if (key == Key.DirectionLeft || key == Key.DirectionRight) nudge(key == Key.DirectionRight, repeat) else land()
                        }
                        true
                    }
                    // In the panel, above the tabs, the arrows move among its
                    // choices, down out of it to its tab; select presses them.
                    tab != null && options.inPanel -> {
                        if (direction == null) return@onPreviewKeyEvent false
                        if (down) {
                            pressed = System.nanoTime()
                            if (direction == FocusDirection.Down) {
                                exit.down = false
                                val moved = focusManager.moveFocus(FocusDirection.Down)
                                if (!moved || exit.down) focusTab(tab)
                            } else if (!focusManager.moveFocus(direction)) {
                                shake()
                            }
                        }
                        true
                    }
                    // In the tabs, left and right open each tab's panel, up or
                    // select enters it, down leaves for the bar.
                    tab != null -> {
                        if (direction == null && !select) return@onPreviewKeyEvent false
                        if (down) {
                            val at = tabs.indexOf(tab)
                            when {
                                key == Key.DirectionLeft || key == Key.DirectionRight -> {
                                    val to = tabs.getOrNull(at + if (key == Key.DirectionLeft) -1 else 1)
                                    if (to != null) focusTab(to) else shake()
                                }
                                key == Key.DirectionUp || select -> enterPanel()
                                else -> leaveTabs()
                            }
                        }
                        true
                    }
                    // The card of the next episode: select starts it, back dismisses it.
                    upNextShown && select -> {
                        if (down) playNext?.invoke()
                        true
                    }
                    key == Key.DirectionLeft || key == Key.DirectionRight -> {
                        if (down) nudge(key == Key.DirectionRight, repeat)
                        true
                    }
                    key == Key.DirectionDown -> {
                        if (down) {
                            val target = if (PlayerTab.SUBTITLES in tabs) PlayerTab.SUBTITLES else tabs.first()
                            openTabInPanel(target)
                        }
                        true
                    }
                    key == Key.DirectionUp -> {
                        if (down) {
                            if (shown && !playPause.showPlay) shown = false else shown = true
                        }
                        true
                    }
                    select -> {
                        if (down && !repeat) toggle()
                        true
                    }
                    else -> false
                }
            }
            .focusRequester(idle)
            .focusable(),
    ) {
        val palette = playerPalette
        if (buffering) CircularProgressIndicator(Modifier.align(Alignment.Center).size(64.dp), color = palette.spinner, strokeWidth = 4.dp)
        if (!pip.active) {
            AnimatedVisibility(visible, Modifier.align(Alignment.TopCenter).fillMaxWidth(), enter = fadeIn(), exit = fadeOut()) {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(128.dp)
                        .background(Brush.verticalGradient(0f to palette.scrimTop, 1f to Color.Transparent)),
                )
            }
            group?.let { GroupBadge(it, Modifier.align(Alignment.TopStart).padding(start = SIDE, top = TOP)) }
            AnimatedVisibility(visible, Modifier.align(Alignment.TopEnd), enter = fadeIn(), exit = fadeOut()) {
                TimeOfDay(Modifier.padding(end = SIDE, top = 48.dp))
            }
            options.notice?.let { n ->
                LaunchedEffect(n.key) {
                    delay(NOTICE_MS)
                    if (options.notice?.key == n.key) options.notice = null
                }
                val lifted by animateDpAsState(if (visible) with(density) { barHeight.toDp() } + 20.dp else TOP, tween(300), label = "notice")
                NoticeLine(n, Modifier.align(Alignment.BottomStart).padding(start = SIDE, bottom = lifted))
            }
            if (upNextShown && upNext != null) {
                UpNextCard(upNext, timing.seconds(positionMs), Modifier.align(Alignment.BottomEnd).padding(end = SIDE, bottom = 76.dp))
            }
        }
        AnimatedVisibility(visible, Modifier.fillMaxSize(), enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.fillMaxSize()) {
                Column(
                    Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .background(Brush.verticalGradient(0f to Color.Transparent, 0.45f to palette.scrimMid, 1f to palette.scrimBottom))
                        .onGloballyPositioned {
                            val fade = with(density) { CONTROLLER_FADE.toPx() }
                            controllerTop = it.boundsInRoot().top + fade
                            barHeight = it.size.height - fade
                        }
                        .padding(start = SIDE, end = SIDE, top = CONTROLLER_FADE, bottom = FOOT),
                ) {
                    val tab = options.tab
                    val sheets = remember(details) { chooseSheets(details?.trickplay.orEmpty(), with(density) { FRAME_WIDE.roundToPx() }) }
                    if (tab != null) {
                        val scrolling = remember(density) { with(density) { TvScrolling(REVEAL_ROOM.toPx(), REVEAL_ROOM.toPx()) } }
                        CompositionLocalProvider(LocalBringIntoViewSpec provides scrolling) {
                            PanelBox(with(density) { (bottom * 0.58f).toDp() }, panelFocus, exit) {
                                when (tab) {
                                    PlayerTab.INFO -> InfoPanel(page, playback, admin, entry, options)
                                    PlayerTab.EPISODES -> if (details != null) EpisodesPanel(model, page, details, options, entry)
                                    PlayerTab.CHAPTERS -> ChaptersPanel(playback, extras, positionMs, sheets, entry) { at, name ->
                                        player.seekTo(at)
                                        options.tell(R.drawable.ic_seek_forward, name)
                                    }
                                    PlayerTab.SUBTITLES -> SubtitlesPanel(playback, quality, shift, search, entry, options, onDownloaded, looks.look, restyle, onPick)
                                    PlayerTab.AUDIO -> {
                                        val current = Selection(info.audioStreamIndex, info.subtitleStreamIndex ?: -1, quality)
                                        val label = stringResource(R.string.player_audio)
                                        val tracks = source?.audio.orEmpty()
                                        if (tracks.isNotEmpty()) {
                                            TileRow {
                                                tracks.forEach { a ->
                                                    val checked = a.index == info.audioStreamIndex
                                                    val (name, detail) = audioLabel(a)
                                                    Tile(name, detail, checked, entry = entry.takeIf { checked }, minWidth = 220.dp) {
                                                        options.tell(R.drawable.ic_audio, "$label · $name")
                                                        if (!checked) onPick(current.copy(audio = a.index))
                                                    }
                                                }
                                            }
                                        }
                                        volume?.let { VolumeGroup(it, entry.takeIf { tracks.isEmpty() }) }
                                    }
                                    PlayerTab.QUALITY -> {
                                        val current = Selection(info.audioStreamIndex, info.subtitleStreamIndex ?: -1, quality)
                                        val label = stringResource(R.string.player_quality)
                                        TileRow {
                                            Quality.entries.forEach { q ->
                                                val name = q.label?.let { stringResource(it) } ?: q.key
                                                Tile(name, checked = q == quality, entry = entry.takeIf { q == quality }, minWidth = 220.dp) {
                                                    options.tell(R.drawable.ic_quality, "$label · $name")
                                                    if (q != quality) onPick(current.copy(quality = q))
                                                }
                                            }
                                        }
                                    }
                                    PlayerTab.SPEED -> SpeedPanel(player, entry, options)
                                    PlayerTab.MORE -> MorePanel(model, page, playNext, episode, pip, assistant, group, entry) { held = it }
                                }
                            }
                        }
                    } else {
                        val target = scrub?.target
                        if (target != null && sheets != null) Filmstrip(sheets, target, scrub?.step ?: 0, duration)
                        TitleRow(page, playback, target ?: seek?.targetMs ?: positionMs, duration, player.playbackParameters.speed)
                        Timeline(
                            positionMs,
                            progress.bufferedPositionMs.coerceAtLeast(0),
                            duration,
                            target,
                            if (duration > 0) chapters.map { it.start.toMillis().toFloat() / duration } else emptyList(),
                            if (target != null && sheets == null) clock(target) else null,
                        )
                    }
                    TabRow(tabs, tab, tabFocus) { t -> if (t != options.tab) focusTab(t) }
                }
            }
        }
    }
}

/** The SyncPlay group's chip at the top left while the player follows one: who it waits for, else its name and size. */
@Composable
private fun GroupBadge(group: GroupPlayer, modifier: Modifier) {
    val palette = playerPalette
    val g = group.group
    Row(
        modifier
            .clip(CircleShape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, CircleShape)
            .padding(horizontal = 20.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        MavioIcon(R.drawable.ic_users_fill, size = 24.dp, tint = palette.inkSecondary)
        Text(
            if (g.state == SyncPlayState.SYNC_PLAY_STATE_WAITING) groupWaitingFor(g) else groupChip(g),
            Modifier.widthIn(max = 480.dp),
            style = theme.type.callout.text,
            fontWeight = FontWeight.Medium,
            color = palette.inkPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** The time of day, to the minute, at the top right. */
@Composable
private fun TimeOfDay(modifier: Modifier) {
    val palette = playerPalette
    val context = LocalContext.current
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(10_000)
            now = System.currentTimeMillis()
        }
    }
    Text(
        android.text.format.DateFormat.getTimeFormat(context).format(Date(now)),
        modifier,
        style = theme.type.title3.text.copy(fontFeatureSettings = "tnum", shadow = palette.textShadow),
        fontWeight = FontWeight.Medium,
        color = palette.inkSecondary,
    )
}

/** A change told at the bottom left, in the clients' glass. */
@Composable
private fun NoticeLine(notice: Notice, modifier: Modifier) {
    val palette = playerPalette
    Row(
        modifier
            .widthIn(max = 1100.dp)
            .shadow(16.dp, CircleShape)
            .clip(CircleShape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, CircleShape)
            .padding(start = 20.dp, end = 24.dp, top = 10.dp, bottom = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        MavioIcon(notice.icon, size = 22.dp, tint = palette.inkSecondary)
        Text(notice.text, style = theme.type.headline.text, color = palette.inkPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** The card offering the next episode as the end nears, with its countdown. */
@Composable
private fun UpNextCard(next: Episode, seconds: Int, modifier: Modifier) {
    val palette = playerPalette
    val shape = RoundedCornerShape(24.dp)
    Column(
        modifier
            .width(420.dp)
            .shadow(24.dp, shape)
            .clip(shape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, shape),
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f)) {
            val card = next.card
            Artwork((card.thumb ?: card.backdrop)?.url, Modifier.fillMaxSize(), icon = R.drawable.ic_shows)
            Column(
                Modifier
                    .align(Alignment.BottomStart)
                    .fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color.Transparent, palette.scrimBottom)))
                    .padding(start = 20.dp, end = 20.dp, top = 40.dp, bottom = 12.dp),
            ) {
                Text(
                    stringResource(R.string.player_up_next).uppercase(),
                    style = theme.type.footnote.text,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.inkMuted,
                )
                Text(
                    listOfNotNull(episodeNumbers(next.season, next.number), card.title).joinToString(" · "),
                    style = theme.type.headline.text,
                    color = palette.inkPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Row(Modifier.padding(horizontal = 20.dp, vertical = 16.dp), horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s16), verticalAlignment = Alignment.CenterVertically) {
            Row(
                Modifier.height(44.dp).clip(CircleShape).background(palette.focusSurface).padding(horizontal = 20.dp),
                horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s8),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MavioIcon(R.drawable.ic_play_fill, size = 18.dp, tint = palette.onFocus)
                Text(stringResource(R.string.player_play_now), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = palette.onFocus)
            }
            Text(pluralStringResource(R.plurals.player_up_next_in, seconds, seconds), style = theme.type.callout.text, color = palette.inkSecondary)
        }
    }
}

/** An episode's numbers as "S1 E2", when it has both. */
@Composable
private fun episodeNumbers(season: Int?, episode: Int?): String? =
    if (season != null && episode != null) stringResource(R.string.item_episode_short, season.toString(), episode.toString()) else null

/**
 * The bar's title: on the left the series' name, else the item's, with the
 * episode's numbers and name and the source's badges below; on the right
 * the time played over the runtime and the time of day the item ends.
 */
@Composable
private fun TitleRow(page: Page.Player, playback: Playback, atMs: Long, durationMs: Long, speed: Float) {
    val palette = playerPalette
    val context = LocalContext.current
    val details = playback.details
    val series = details?.series
    val title = series?.name ?: details?.title?.takeIf { it.isNotEmpty() } ?: page.title
    val subtitle = if (series != null) listOfNotNull(episodeNumbers(details.seasonNumber, details.episodeNumber), details.title).joinToString(" · ") else ""
    val badges = playback.source?.let { listOfNotNull(it.resolution, it.range, it.surround) }.orEmpty()
    val remaining = (durationMs - atMs).coerceAtLeast(0)
    val endsAt = if (durationMs > 0) {
        android.text.format.DateFormat.getTimeFormat(context).format(Date(System.currentTimeMillis() + (remaining / speed.coerceAtLeast(0.1f)).toLong()))
    } else {
        null
    }
    Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(32.dp)) {
        Column(Modifier.weight(1f)) {
            Text(
                title,
                style = theme.type.title1.text.copy(fontSize = 40.sp, lineHeight = 48.sp, shadow = palette.textShadow),
                fontWeight = FontWeight.Bold,
                color = palette.inkPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle.isNotEmpty() || badges.isNotEmpty()) {
                Row(Modifier.padding(top = 4.dp), horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12), verticalAlignment = Alignment.CenterVertically) {
                    if (subtitle.isNotEmpty()) {
                        Text(
                            subtitle,
                            Modifier.weight(1f, fill = false),
                            style = theme.type.headline.text.copy(shadow = palette.textShadow),
                            color = palette.inkSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    badges.forEach { b ->
                        Text(
                            b,
                            Modifier
                                .clip(RoundedCornerShape(6.dp))
                                .background(palette.badgeFill)
                                .border(1.dp, palette.badgeBorder, RoundedCornerShape(6.dp))
                                .padding(horizontal = 8.dp, vertical = 2.dp),
                            style = theme.type.caption.text,
                            fontWeight = FontWeight.SemiBold,
                            color = palette.inkSecondary,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
        Column(horizontalAlignment = Alignment.End) {
            Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = palette.inkPrimary)) { append(clock(atMs)) }
                    withStyle(SpanStyle(color = palette.inkMuted)) { append(" / ${clock(durationMs)}") }
                },
                style = theme.type.title3.text.copy(fontSize = 28.sp, lineHeight = 34.sp, fontWeight = FontWeight.Normal, fontFeatureSettings = "tnum", shadow = palette.textShadow),
            )
            endsAt?.let {
                Text(
                    stringResource(R.string.item_ends_at, it),
                    Modifier.padding(top = 4.dp),
                    style = theme.type.callout.text.copy(fontFeatureSettings = "tnum", shadow = palette.textShadow),
                    color = palette.inkMuted,
                )
            }
        }
    }
}

/**
 * The timeline: what has played, what is buffered beyond it, gaps where
 * chapters start, at [chapters], fractions of the whole; while seeking,
 * from where it plays to where the seek goes, with [label] over it when
 * there are no thumbnails to show.
 */
@Composable
private fun Timeline(positionMs: Long, bufferedMs: Long, durationMs: Long, target: Long?, chapters: List<Float>, label: String?) {
    val palette = playerPalette
    fun fraction(ms: Long) = if (durationMs > 0) (ms.toFloat() / durationMs).coerceIn(0f, 1f) else 0f
    val head = fraction(target ?: positionMs)
    Box(Modifier.padding(top = if (label != null) 64.dp else 20.dp).fillMaxWidth().height(24.dp)) {
        Canvas(Modifier.fillMaxSize().graphicsLayer(compositingStrategy = CompositingStrategy.Offscreen)) {
            val h = 4.dp.toPx()
            val top = (size.height - h) / 2
            val w = size.width
            val radius = CornerRadius(h / 2)
            drawRoundRect(palette.trackBg, Offset(0f, top), Size(w, h), radius)
            drawRoundRect(palette.trackBuffered, Offset(0f, top), Size(fraction(maxOf(bufferedMs, positionMs)) * w, h), radius)
            drawRoundRect(palette.trackPlayed, Offset(0f, top), Size(fraction(positionMs) * w, h), radius)
            if (target != null) {
                val a = minOf(fraction(target), fraction(positionMs))
                val b = maxOf(fraction(target), fraction(positionMs))
                drawRect(palette.seekAccent, Offset(a * w, top), Size((b - a) * w, h))
            }
            val gap = 3.dp.toPx()
            chapters.filter { it > 0f && it < 1f }.forEach { at ->
                drawRect(Color.Black, Offset(at * w - gap / 2, top), Size(gap, h), blendMode = BlendMode.Clear)
            }
            val thumbCenter = Offset(head * w, size.height / 2)
            val thumbRadius = (if (target != null) 8.5.dp else 6.5.dp).toPx()
            drawCircle(Color.Black.copy(alpha = 0.45f), thumbRadius + 2.dp.toPx(), thumbCenter)
            drawCircle(palette.scrubberThumb, thumbRadius, thumbCenter)
        }
        label?.let {
            Box(
                Modifier.layout { measurable, constraints ->
                    val placeable = measurable.measure(constraints.copy(minWidth = 0, minHeight = 0))
                    val x = (head * constraints.maxWidth - placeable.width / 2f).toInt().coerceIn(0, (constraints.maxWidth - placeable.width).coerceAtLeast(0))
                    layout(constraints.maxWidth, constraints.maxHeight) { placeable.place(x, -placeable.height - 4.dp.roundToPx()) }
                },
            ) {
                Text(
                    it,
                    Modifier
                        .clip(CircleShape)
                        .background(palette.glass)
                        .border(1.dp, palette.glassBorder, CircleShape)
                        .padding(horizontal = 12.dp, vertical = 4.dp),
                    style = theme.type.headline.text.copy(fontFeatureSettings = "tnum"),
                    color = palette.inkPrimary,
                )
            }
        }
    }
}

/** The thumbnails around where a seek goes, the one it goes to outlined with its time above. */
@Composable
private fun Filmstrip(sheets: Trickplay, target: Long, step: Long, durationMs: Long) {
    val palette = playerPalette
    Row(
        Modifier.fillMaxWidth().padding(bottom = 24.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.Bottom,
    ) {
        for (k in -2..2) {
            val at = target + k * step
            val width = if (k == 0) FRAME_WIDE else FRAME_NARROW
            val height = width * sheets.height / sheets.width.coerceAtLeast(1)
            Column(Modifier.width(width), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (k == 0) {
                    Text(
                        clock(target),
                        Modifier
                            .clip(CircleShape)
                            .background(palette.glass)
                            .border(1.dp, palette.glassBorder, CircleShape)
                            .padding(horizontal = 12.dp, vertical = 4.dp),
                        style = theme.type.title3.text.copy(fontFeatureSettings = "tnum"),
                        color = palette.inkPrimary,
                    )
                }
                Box(
                    Modifier
                        .size(width, height)
                        .then(if (k == 0) Modifier.shadow(24.dp, RoundedCornerShape(12.dp)).border(2.5.dp, palette.focusBorder, RoundedCornerShape(12.dp)) else Modifier.alpha(0.55f))
                        .clip(RoundedCornerShape(12.dp))
                        .background(palette.cardPlaceholder),
                ) {
                    if (at in 0..durationMs) TrickplayThumbnail(sheets, at, width)
                }
            }
        }
    }
}

/**
 * The row of tabs under the bar: the open one filled, the one with focus
 * bright; focus on one opens its panel ([onFocus]).
 */
@Composable
private fun TabRow(tabs: List<PlayerTab>, open: PlayerTab?, focus: Map<PlayerTab, FocusRequester>, onFocus: (PlayerTab) -> Unit) {
    val palette = playerPalette
    // Its pills' text lines up with the title's.
    Row(Modifier.padding(top = 16.dp).offset(x = (-20).dp).focusGroup(), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        tabs.forEach { t ->
            val state = remember { Focusable() }
            val focused = state.focused()
            Text(
                stringResource(t.label),
                Modifier
                    .shakes()
                    .focusRequester(focus.getValue(t))
                    .onFocusChanged { if (it.isFocused) onFocus(t) }
                    .clip(CircleShape)
                    .background(
                        when {
                            focused -> palette.focusSurface
                            t == open -> palette.selectedSurface
                            else -> Color.Transparent
                        },
                    )
                    .selectable(state) { onFocus(t) }
                    .padding(horizontal = 20.dp, vertical = 8.dp),
                style = theme.type.headline.text.copy(shadow = if (focused) null else palette.textShadow),
                fontWeight = FontWeight.SemiBold,
                color = when {
                    focused -> palette.onFocus
                    t == open -> palette.inkPrimary
                    else -> palette.inkMuted
                },
                maxLines = 1,
            )
        }
    }
}

/**
 * A panel above the tabs, in the clients' glass, at most [maxHeight] tall
 * and scrolling within; focus leaves it only as the controller moves it,
 * a move down out of it noted in [exit].
 */
@Composable
private fun PanelBox(maxHeight: Dp, focus: FocusRequester, exit: PanelExit, content: @Composable ColumnScope.() -> Unit) {
    val palette = playerPalette
    val shape = RoundedCornerShape(28.dp)
    Column(
        Modifier
            .padding(bottom = 4.dp)
            .fillMaxWidth()
            .heightIn(max = maxHeight)
            .shadow(24.dp, shape)
            .clip(shape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, shape)
            .focusRequester(focus)
            .focusProperties {
                onExit = {
                    if (!exit.leaving) {
                        if (requestedFocusDirection == FocusDirection.Down) exit.down = true
                        cancelFocusChange()
                    }
                }
            }
            .focusGroup()
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        content = content,
    )
}

/** A row of a panel, scrolling sideways, with room for focus to grow and its edges' padding. */
@Composable
private fun TileRow(content: @Composable RowScope.() -> Unit) {
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(12.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** A group of a panel under its title. */
@Composable
private fun PanelGroup(title: String, content: @Composable ColumnScope.() -> Unit) {
    val palette = playerPalette
    Column {
        Text(
            title,
            Modifier.padding(start = 12.dp, top = 8.dp),
            style = theme.type.callout.text,
            fontWeight = FontWeight.SemiBold,
            color = palette.inkMuted,
        )
        content()
    }
}

/**
 * A choice of a panel, as tall as every other: softly highlighted and grown
 * with focus, the one chosen ([checked]) checked and crisp, the others
 * quieter. Focus on it runs [onFocus], as a season's does.
 */
@Composable
private fun Tile(
    label: String,
    detail: String = "",
    checked: Boolean = false,
    icon: Int? = null,
    entry: FocusRequester? = null,
    minWidth: Dp = 0.dp,
    onFocus: (() -> Unit)? = null,
    onClick: () -> Unit,
) {
    val palette = playerPalette
    val state = remember { Focusable() }
    val focused = state.focused()
    val scale by animateFloatAsState(if (focused) theme.layout.focusScale else 1f, tween(160), label = "scale")
    val shape = RoundedCornerShape(18.dp)
    val color = when {
        focused -> palette.onFocus
        checked -> palette.inkPrimary
        else -> palette.inkSecondary
    }
    Row(
        Modifier
            .shakes()
            .then(entry?.let { Modifier.focusRequester(it) } ?: Modifier)
            .then(onFocus?.let { f -> Modifier.onFocusChanged { if (it.isFocused) f() } } ?: Modifier)
            .zIndex(if (focused) 1f else 0f)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .height(TILE_HEIGHT)
            .widthIn(min = minWidth, max = 420.dp)
            .then(if (focused) Modifier.shadow(12.dp, shape, ambientColor = theme.colors.tvFocusShadow, spotColor = theme.colors.tvFocusShadow) else Modifier)
            .clip(shape)
            .background(
                when {
                    focused -> palette.focusSurface
                    checked -> palette.selectedSurface
                    else -> palette.tileSurface
                },
            )
            .then(if (checked && !focused) Modifier.border(1.dp, palette.selectedBorder, shape) else Modifier)
            .selectable(state, onClick)
            .padding(horizontal = 24.dp),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (checked) MavioIcon(R.drawable.ic_check, size = 22.dp, tint = color)
        icon?.let { MavioIcon(it, size = 22.dp, tint = color) }
        Column {
            Text(label, style = theme.type.headline.text, fontWeight = if (checked) FontWeight.Bold else FontWeight.Medium, color = color, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (detail.isNotEmpty()) {
                Text(detail, style = theme.type.footnote.text, color = color.copy(alpha = color.alpha * 0.65f), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

/** A value between a row's tiles, as the subtitle offset. */
@Composable
private fun TileValue(text: String) {
    val palette = playerPalette
    Box(Modifier.widthIn(min = 112.dp).height(TILE_HEIGHT), Alignment.Center) {
        Text(text, style = theme.type.title3.text.copy(fontFeatureSettings = "tnum"), color = palette.inkPrimary, textAlign = TextAlign.Center)
    }
}

/**
 * A card of a panel with its picture: an episode, a chapter. The one
 * [current] is marked with [badge] and crisp.
 */
@Composable
private fun PanelCard(
    title: String,
    detail: String?,
    current: Boolean,
    entry: FocusRequester?,
    progress: Float?,
    badge: String?,
    onClick: () -> Unit,
    art: @Composable () -> Unit,
) {
    val palette = playerPalette
    val state = remember { Focusable() }
    val focused = state.focused()
    val shape = RoundedCornerShape(14.dp)
    Column(
        Modifier
            .shakes()
            .then(entry?.let { Modifier.focusRequester(it) } ?: Modifier)
            .width(CARD_WIDTH)
            .focusCard(focused)
            .selectable(state, onClick),
    ) {
        Box(Modifier.focusArtwork(focused, 14.dp, borderColor = palette.accentBorder)) {
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(shape).background(palette.cardPlaceholder)) {
                art()
                badge?.let {
                    Row(
                        Modifier.align(Alignment.TopStart).padding(10.dp).clip(CircleShape).background(palette.accentBadge).padding(horizontal = 12.dp, vertical = 4.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        MavioIcon(R.drawable.ic_play_fill, size = 12.dp, tint = palette.onFocus)
                        Text(it, style = theme.type.caption.text, fontWeight = FontWeight.SemiBold, color = palette.onFocus)
                    }
                }
                progress?.let {
                    Box(Modifier.align(Alignment.BottomCenter).padding(start = 12.dp, end = 12.dp, bottom = 10.dp).fillMaxWidth().height(4.dp).clip(CircleShape).background(palette.trackBg)) {
                        Box(Modifier.fillMaxWidth(it.coerceIn(0f, 1f)).fillMaxHeight().background(palette.trackPlayed))
                    }
                }
            }
        }
        Text(
            title,
            Modifier.padding(top = 10.dp),
            style = theme.type.callout.text,
            fontWeight = FontWeight.SemiBold,
            color = if (current || focused) palette.inkPrimary else palette.inkSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        detail?.let { Text(it, style = theme.type.footnote.text, color = palette.inkMuted, maxLines = 1, overflow = TextOverflow.Ellipsis) }
    }
}

/**
 * The info tab: the title, its rating, year, runtime and genres, its
 * overview, the item's details, opening the stream in another player and
 * copying its link; beside them, for the server's administrators, how it
 * plays and its source.
 */
@Composable
private fun InfoPanel(page: Page.Player, playback: Playback, admin: Boolean, entry: FocusRequester, options: Options) {
    val palette = playerPalette
    val context = LocalContext.current
    val pages = LocalPages.current
    val details = playback.details
    val info = playback.info
    val source = playback.source
    Row(Modifier.padding(12.dp), horizontalArrangement = Arrangement.spacedBy(40.dp)) {
        Column(Modifier.weight(1f)) {
            Text(details?.title ?: page.title, style = theme.type.title2.text, fontWeight = FontWeight.Bold, color = palette.inkPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (details != null) {
                val facts = listOfNotNull(
                    details.card.year?.toString(),
                    details.card.runtime?.toMinutes()?.takeIf { it > 0 }?.let { minutesText(it) },
                    details.officialRating,
                ) + details.genres.take(3)
                Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s16), verticalAlignment = Alignment.CenterVertically) {
                    details.communityRating?.takeIf { it > 0f }?.let { r ->
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                            MavioIcon(R.drawable.ic_rating_fill, size = 18.dp, tint = palette.ratingGold)
                            Text("%.1f".format(r), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = palette.inkPrimary)
                        }
                    }
                    facts.forEach { Text(it, style = theme.type.callout.text, color = palette.inkMuted, maxLines = 1) }
                }
                details.overview?.takeIf { it.isNotEmpty() }?.let {
                    Text(it, Modifier.padding(top = 16.dp).widthIn(max = 1100.dp), style = theme.type.body.text, color = palette.inkSecondary, maxLines = 3, overflow = TextOverflow.Ellipsis)
                }
            }
            Box(Modifier.padding(top = 12.dp)) {
                TileRow {
                    Tile(stringResource(R.string.item_details), icon = R.drawable.ic_info, entry = entry) {
                        // The details the player was opened from, else the item's.
                        val below = pages.all.getOrNull(pages.all.size - 2)
                        if (below is Page.Details && below.serverId == page.serverId && below.itemId == page.itemId) {
                            pages.back()
                        } else {
                            pages.replace(Page.Details(page.serverId, page.itemId))
                        }
                    }
                    Tile(stringResource(R.string.player_open_external), icon = R.drawable.ic_external) {
                        val intent = Intent(Intent.ACTION_VIEW).setDataAndType(info.url.toUri(), "video/*")
                        runCatching { context.startActivity(Intent.createChooser(intent, null)) }
                    }
                    val copied = stringResource(R.string.users_copied)
                    Tile(stringResource(R.string.player_copy_link), icon = R.drawable.ic_copy) {
                        context.getSystemService(ClipboardManager::class.java)?.setPrimaryClip(ClipData.newPlainText(null, info.url))
                        options.tell(R.drawable.ic_copy, copied)
                    }
                }
            }
        }
        if (admin) {
            Column(
                Modifier.width(520.dp),
                verticalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
            ) {
                Fact(
                    stringResource(R.string.player_method),
                    stringResource(
                        when (info.kind) {
                            PlayKind.DIRECT_PLAY -> R.string.player_direct_play
                            PlayKind.DIRECT_STREAM -> R.string.player_direct_stream
                            PlayKind.TRANSCODE -> R.string.player_transcode
                        },
                    ),
                )
                source?.let { s ->
                    Fact(
                        stringResource(R.string.player_source),
                        listOfNotNull(s.name, s.container?.split(',')?.first()?.uppercase()).joinToString(" · "),
                    )
                }
            }
        }
    }
}

/** A fact of the playback in the info tab: its label over its value. */
@Composable
private fun Fact(label: String, value: String) {
    val palette = playerPalette
    Column {
        Text(label, style = theme.type.footnote.text, fontWeight = FontWeight.SemiBold, color = palette.inkMuted)
        Text(value, Modifier.padding(top = 2.dp), style = theme.type.callout.text, color = palette.inkPrimary)
    }
}

/**
 * The episodes tab: the series' seasons, focus on one choosing it, and the
 * chosen season's episodes as cards with their progress, the one playing
 * marked; selecting another plays it in place of this one.
 */
@Composable
private fun EpisodesPanel(model: AppModel, page: Page.Player, details: Details, options: Options, entry: FocusRequester) {
    val resources = LocalResources.current
    val pages = LocalPages.current
    val seriesId = details.series?.itemId
    LaunchedEffect(seriesId) {
        if (options.series == null && seriesId != null) {
            options.series = runCatching { model.client.details(page.serverId, seriesId) }.getOrNull()
        }
    }
    val series = options.series
    val all = series?.episodes?.takeIf { it.isNotEmpty() } ?: details.episodes
    val playingSeason = all.firstOrNull { it.card.itemId == page.itemId }?.seasonId
    val seasons = all.map { it.seasonId }.distinct().map { id ->
        val number = all.first { it.seasonId == id }.season
        id to (series?.children?.firstOrNull { it.itemId == id }?.title ?: number?.let { resources.getString(R.string.player_season, it.toString()) } ?: "")
    }
    var season by remember(playingSeason) { mutableStateOf(playingSeason) }
    val shown = all.filter { it.seasonId == season }
    val playingShown = shown.any { it.card.itemId == page.itemId }
    if (seasons.size > 1) {
        TileRow {
            seasons.forEach { (id, name) ->
                Tile(name, checked = id == season, entry = entry.takeIf { !playingShown && id == season }, onFocus = { season = id }) { season = id }
            }
        }
    }
    val playingLabel = stringResource(R.string.player_playing)
    TileRow {
        shown.forEach { e ->
            val card = e.card
            val playing = card.itemId == page.itemId
            PanelCard(
                listOfNotNull(e.number?.let { "$it." }, card.title).joinToString(" "),
                card.runtime?.toMinutes()?.takeIf { it > 0 }?.let { minutesText(it) },
                playing,
                entry.takeIf { playing },
                if (playing) null else card.progress?.takeIf { it > 0f } ?: if (card.played) 1f else null,
                playingLabel.takeIf { playing },
                onClick = {
                    if (!playing) {
                        val start = e.position?.takeIf { !card.played && !it.isZero }
                        pages.replace(Page.Player(page.serverId, card.itemId, card.title, null, start))
                    }
                },
            ) {
                Artwork((card.thumb ?: card.backdrop ?: card.poster)?.url, Modifier.fillMaxSize(), icon = R.drawable.ic_shows)
            }
        }
    }
}

/**
 * The chapters tab: a card of each chapter, from the chapter's image, else
 * the trickplay thumbnails, the one playing current.
 */
@Composable
private fun ChaptersPanel(playback: Playback, extras: ItemExtras, positionMs: Long, sheets: Trickplay?, entry: FocusRequester, onSeek: (Long, String) -> Unit) {
    val chapters = playback.source?.chapters.orEmpty()
    val current = chapters.lastOrNull { it.start.toMillis() <= positionMs + 500 }
    val width = with(LocalDensity.current) { CARD_WIDTH.roundToPx() }
    TileRow {
        chapters.forEachIndexed { i, c ->
            val start = c.start.toMillis()
            val name = c.name?.takeIf { it.isNotEmpty() } ?: clock(start)
            val image = extras.chapterImage(playback.info.mediaSourceId, i, width)
            PanelCard(name, clock(start), c == current, entry.takeIf { c == current }, null, null, onClick = { onSeek(start, name) }) {
                when {
                    image != null -> Artwork(image, Modifier.fillMaxSize())
                    sheets != null -> TrickplayThumbnail(sheets, start, CARD_WIDTH)
                }
            }
        }
    }
}

/**
 * The subtitles tab: off and the tracks by language, their codec quieter,
 * for administrators the providers' search, and while they show, the
 * offset.
 */
@Composable
private fun SubtitlesPanel(
    playback: Playback,
    quality: Quality,
    shift: SubtitleShift,
    search: SubtitleSearch?,
    entry: FocusRequester,
    options: Options,
    onDownloaded: (String) -> Unit,
    look: SubtitleAppearance,
    restyle: (SubtitleAppearance) -> Unit,
    onPick: (Selection) -> Unit,
) {
    // Focus moves to the first choice of what the panel now shows.
    LaunchedEffect(options.searching) {
        if (!options.inPanel) return@LaunchedEffect
        withFrameNanos {}
        runCatching { entry.requestFocus() }
    }
    if (search != null && options.searching) {
        SubtitleSearchPanel(playback, search, entry, onBack = { options.searching = false }, onDownloaded)
        return
    }
    val context = LocalContext.current
    val info = playback.info
    val source = playback.source
    val current = Selection(info.audioStreamIndex, info.subtitleStreamIndex ?: -1, quality)
    val picked = info.subtitleStreamIndex ?: -1
    val label = stringResource(R.string.player_subtitles)
    val off = stringResource(R.string.player_subtitles_off)
    TileRow {
        Tile(off, checked = picked < 0, entry = entry.takeIf { picked < 0 }, minWidth = 160.dp) {
            options.tell(R.drawable.ic_subtitles, "$label · $off")
            if (picked >= 0) onPick(current.copy(subtitle = -1))
        }
        info.subtitles.forEach { t ->
            val stream = source?.subtitles?.firstOrNull { it.index == t.streamIndex }
            val (name, detail) = translatedBy(
                context, t,
                stream?.let { subtitleLabel(context, it) } ?: (trackName(t.language, t.title, "#${t.streamIndex}") to t.format.uppercase()),
            )
            val checked = t.streamIndex == picked
            Tile(name, detail, checked, entry = entry.takeIf { checked }, minWidth = 220.dp) {
                options.tell(R.drawable.ic_subtitles_fill, "$label · $name")
                if (!checked) onPick(current.copy(subtitle = t.streamIndex))
            }
        }
        if (search != null) Tile(stringResource(R.string.player_find_subtitles), icon = R.drawable.ic_search) { options.searching = true }
    }
    SecondaryGroup(playback, picked)
    if (picked >= 0) {
        PanelGroup(stringResource(R.string.player_subtitle_offset)) {
            var ms by remember { mutableLongStateOf(shift.ms) }
            val set = { to: Long ->
                ms = to
                shift.ms = to
            }
            TileRow {
                Tile(stringResource(R.string.player_offset_earlier)) { set(ms - 100) }
                TileValue(offsetText(ms))
                Tile(stringResource(R.string.player_offset_later)) { set(ms + 100) }
                if (ms != 0L) Tile(stringResource(R.string.player_offset_reset)) { set(0) }
            }
        }
    }
    // The subtitle style's quick choices (docs/clients.md §6.3.36).
    PanelGroup(stringResource(R.string.subtitle_style_size)) {
        TileRow {
            Tile(stringResource(R.string.subtitle_style_smaller)) { restyle(look.copy(size = look.stepped(-1))) }
            TileValue("${Math.round(look.size * 100)}%")
            Tile(stringResource(R.string.subtitle_style_larger)) { restyle(look.copy(size = look.stepped(1))) }
        }
    }
    val track = info.subtitles.firstOrNull { it.streamIndex == picked }
    if (track?.format?.lowercase() in setOf("ass", "ssa")) {
        PanelGroup(stringResource(R.string.subtitle_style_ass_override)) {
            TileRow {
                ASS_OVERRIDES.forEach { (override, label) ->
                    Tile(stringResource(label), checked = look.assOverride == override) { restyle(look.copy(assOverride = override)) }
                }
            }
        }
    }
}

/**
 * The secondary subtitle's choices (docs/clients.md §6.5): none or a text
 * subtitle other than the one at [primary], picked at once without
 * starting again; a note when that one is bilingual itself.
 */
@Composable
private fun SecondaryGroup(playback: Playback, primary: Int) {
    val tracks = secondaryTracks(playback.info, primary)
    if (tracks.isEmpty()) return
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val pick = { index: Int ->
        if (index != playback.secondary) {
            playback.secondary = index
            scope.launch { runCatching { playback.session.selectSecondarySubtitle(index) } }
        }
    }
    PanelGroup(stringResource(R.string.player_secondary_subtitle)) {
        if (primaryBilingual(playback.info, primary)) {
            Text(
                stringResource(R.string.player_secondary_bilingual),
                Modifier.padding(start = 12.dp, top = 4.dp),
                style = theme.type.callout.text,
                color = playerPalette.inkMuted,
            )
        }
        TileRow {
            Tile(stringResource(R.string.player_secondary_none), checked = playback.secondary < 0, minWidth = 160.dp) { pick(-1) }
            tracks.forEach { t ->
                val stream = playback.source?.subtitles?.firstOrNull { it.index == t.streamIndex }
                val (name, detail) = translatedBy(
                    context, t,
                    stream?.let { subtitleLabel(context, it) } ?: (trackName(t.language, t.title, "#${t.streamIndex}") to t.format.uppercase()),
                )
                Tile(name, detail, t.streamIndex == playback.secondary, minWidth = 220.dp) { pick(t.streamIndex) }
            }
        }
    }
}

/**
 * The providers' subtitles of the item, as the web player's: back to the
 * tracks, the languages to search in — the profile's missing ones, the
 * device's, English and the audio's — and what was found, best first, each
 * downloaded when selected, then played.
 */
@Composable
private fun SubtitleSearchPanel(playback: Playback, search: SubtitleSearch, entry: FocusRequester, onBack: () -> Unit, onDownloaded: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    val audio = playback.source?.audio.orEmpty()
    val languages = remember(audio) { SubtitleSearch.languages(audio.map { it.language }) }
    LaunchedEffect(search) { search.load(languages.first()) }
    LaunchedEffect(search, search.language) { search.search() }
    TileRow {
        Tile(stringResource(R.string.player_subtitles), icon = R.drawable.ic_back, entry = entry, onClick = onBack)
        val chosen = search.language
        if (search.missing.isNotEmpty()) {
            Tile(stringResource(R.string.itemsubs_wanted_languages), checked = chosen == "") { search.language = "" }
        }
        languages.forEach { l ->
            Tile(languageName(l) ?: l, checked = chosen == l, minWidth = 160.dp) { search.language = l }
        }
    }
    val quiet = playerPalette.inkMuted
    Column(Modifier.padding(horizontal = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        search.failedProviders.forEach {
            Text(stringResource(R.string.itemsubs_provider_failed, it), style = theme.type.footnote.text, color = theme.colors.danger)
        }
        search.error?.let { Text(it, style = theme.type.callout.text, color = theme.colors.danger) }
        val results = search.results
        when {
            search.language == null && search.error == null -> Text(stringResource(R.string.itemsubs_searching), style = theme.type.callout.text, color = quiet)
            results == null -> Text(stringResource(R.string.itemsubs_searching), style = theme.type.callout.text, color = quiet)
            results.isEmpty() && search.error == null -> Text(stringResource(R.string.itemsubs_no_results), style = theme.type.callout.text, color = quiet)
        }
        results.orEmpty().forEach { r ->
            val state = search.downloads[SubtitleSearch.key(r)]
            SubtitleResult(r, state) {
                scope.launch { search.download(r)?.let(onDownloaded) }
            }
        }
    }
}

/**
 * A subtitle found: its release names, its language, match, provider,
 * uploader and format, what it does not match and whether it is
 * blocklisted, and its download's state; selecting it downloads it.
 */
@Composable
private fun SubtitleResult(r: ScoredSubtitle, state: SubtitleSearch.Download?, onClick: () -> Unit) {
    val palette = playerPalette
    val focusable = remember { Focusable() }
    val focused = focusable.focused()
    val scale by animateFloatAsState(if (focused) 1.02f else 1f, tween(160), label = "scale")
    val shape = RoundedCornerShape(18.dp)
    val color = if (focused) palette.inkPrimary else palette.inkSecondary
    val quiet = palette.inkMuted
    val language = r.language.takeIf { r.hasLanguage() }?.let { l ->
        val name = languageName(l.language) ?: stringResource(R.string.itemsubs_unknown)
        when {
            l.forced -> stringResource(R.string.itemsubs_forced_language, name)
            l.hearingImpaired -> stringResource(R.string.itemsubs_hi_language, name)
            else -> name
        }
    }
    val detail = listOfNotNull(
        language,
        stringResource(R.string.itemsubs_score, r.percent.toString()),
        r.provider,
        r.uploader.ifEmpty { null },
        r.format.uppercase().ifEmpty { null },
    ).joinToString(" · ")
    Row(
        Modifier
            .shakes()
            .zIndex(if (focused) 1f else 0f)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .fillMaxWidth()
            .clip(shape)
            .background(if (focused) palette.rowFocusSurface else palette.tileSurface)
            .then(if (focused) Modifier.border(2.dp, palette.rowFocusBorder, shape) else Modifier)
            .selectable(focusable, onClick)
            .padding(horizontal = 24.dp, vertical = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(r.releaseNamesList.firstOrNull() ?: r.subtitleId, style = theme.type.headline.text, fontWeight = FontWeight.Medium, color = color, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (r.releaseNamesCount > 1) {
                Text(r.releaseNamesList.drop(1).joinToString(", "), style = theme.type.footnote.text, color = quiet, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Text(detail, style = theme.type.footnote.text, color = quiet, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (r.notMatchedCount > 0) {
                Text(stringResource(R.string.itemsubs_not_matched, r.notMatchedList.joinToString(", ")), style = theme.type.footnote.text, color = quiet, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (r.blocklisted) Text(stringResource(R.string.itemsubs_blocklisted), style = theme.type.footnote.text, color = theme.colors.danger)
            if (state is SubtitleSearch.Download.Failed) Text(state.reason, style = theme.type.footnote.text, color = theme.colors.danger, maxLines = 2)
        }
        when (state) {
            SubtitleSearch.Download.Busy -> CircularProgressIndicator(Modifier.size(24.dp), color = color, strokeWidth = 3.dp)
            SubtitleSearch.Download.Done -> Text(stringResource(R.string.itemsubs_downloaded), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = color)
            else -> Text(stringResource(R.string.itemsubs_download), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = color)
        }
    }
}

/**
 * The device's volume, as the remote's keys change it, while the device
 * sets it rather than the television or receiver it plays to; null when
 * its volume is fixed.
 */
private class Volume(private val audio: AudioManager) {
    private val max = audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
    var level by mutableIntStateOf(0)
        private set
    var muted by mutableStateOf(false)
        private set

    /** Reads the volume again, as the remote's keys change it. */
    fun read() {
        level = audio.getStreamVolume(AudioManager.STREAM_MUSIC)
        muted = audio.isStreamMute(AudioManager.STREAM_MUSIC) || level == 0
    }

    /** The volume as a fraction, none while muted. */
    val fraction: Float get() = if (muted) 0f else level.toFloat() / max

    /** Mutes it, or restores it, to half when it was down to nothing, as the web UI's. */
    fun toggle() {
        if (muted) {
            audio.adjustStreamVolume(AudioManager.STREAM_MUSIC, AudioManager.ADJUST_UNMUTE, 0)
            if (audio.getStreamVolume(AudioManager.STREAM_MUSIC) == 0) audio.setStreamVolume(AudioManager.STREAM_MUSIC, max / 2, 0)
        } else {
            audio.adjustStreamVolume(AudioManager.STREAM_MUSIC, AudioManager.ADJUST_MUTE, 0)
        }
        read()
    }

    /** Changes it by [by], a fraction of the whole, unmuting it, as the web UI's. */
    fun change(by: Float) {
        val from = if (muted) 0 else level
        val step = (max * abs(by)).toInt().coerceAtLeast(1)
        val to = (from + if (by > 0) step else -step).coerceIn(0, max)
        if (audio.isStreamMute(AudioManager.STREAM_MUSIC)) audio.adjustStreamVolume(AudioManager.STREAM_MUSIC, AudioManager.ADJUST_UNMUTE, 0)
        audio.setStreamVolume(AudioManager.STREAM_MUSIC, to, 0)
        read()
    }
}

/** The device's [Volume], read again while shown; null where the device's volume is fixed. */
@Composable
private fun rememberVolume(): Volume? {
    val context = LocalContext.current
    val volume = remember(context) {
        context.getSystemService(AudioManager::class.java)?.takeIf { !it.isVolumeFixed }?.let { Volume(it) }
    }
    LaunchedEffect(volume) {
        while (volume != null) {
            volume.read()
            delay(500)
        }
    }
    return volume
}

/** The audio tab's volume, as the web UI's: muting, lower, the value and higher. */
@Composable
private fun VolumeGroup(volume: Volume, entry: FocusRequester?) {
    PanelGroup(stringResource(R.string.player_volume)) {
        TileRow {
            Tile(
                stringResource(R.string.player_mute),
                checked = volume.muted,
                icon = R.drawable.ic_mute.takeIf { !volume.muted },
                entry = entry,
            ) { volume.toggle() }
            Tile("−") { volume.change(-0.1f) }
            TileValue("${(volume.fraction * 100).roundToInt()}%")
            Tile("+") { volume.change(0.1f) }
        }
    }
}

/** The speed tab: the speeds, the normal one so marked. */
@Composable
private fun SpeedPanel(player: Player, entry: FocusRequester, options: Options) {
    val speed = options.speed
    val label = stringResource(R.string.player_speed)
    val normal = stringResource(R.string.player_speed_normal)
    TileRow {
        SPEEDS.forEach { r ->
            val name = "${if (r % 1f == 0f) r.toInt().toString() else r.toString()}×"
            Tile(name, if (r == 1f) normal else "", r == speed, entry = entry.takeIf { r == speed }, minWidth = 140.dp) {
                options.speed = r
                player.setPlaybackSpeed(r)
                options.tell(R.drawable.ic_speed, "$label $name")
            }
        }
    }
}

/**
 * The more tab: the queue's next, playing the next episode automatically,
 * picture in picture and the assistant, and the SyncPlay group.
 */
@Composable
private fun MorePanel(
    model: AppModel,
    page: Page.Player,
    playNext: (() -> Unit)?,
    episode: Boolean,
    pip: Pip,
    assistant: Assistant?,
    group: GroupPlayer?,
    entry: FocusRequester,
    onGroupOpen: (Boolean) -> Unit,
) {
    val prefs = LocalPrefs.current
    var first = true
    // The first tile is where focus enters the panel.
    val takeEntry = { if (first) entry.also { first = false } else null }
    if (playNext != null || episode) {
        PanelGroup(stringResource(R.string.player_playback)) {
            TileRow {
                playNext?.let { Tile(stringResource(R.string.player_next_episode), icon = R.drawable.ic_next_fill, entry = takeEntry(), onClick = it) }
                if (episode) {
                    val on = prefs.autoplayNext
                    Tile(
                        stringResource(R.string.settings_autoplay_next),
                        stringResource(if (on) R.string.player_on else R.string.player_off),
                        checked = on,
                        entry = takeEntry(),
                    ) { prefs.autoplayNext = !on }
                }
            }
        }
    }
    if (pip.enter != null || assistant != null) {
        PanelGroup(stringResource(R.string.player_display)) {
            TileRow {
                pip.enter?.let { Tile(stringResource(R.string.player_picture_in_picture), icon = R.drawable.ic_picture_in_picture, entry = takeEntry(), onClick = it) }
                assistant?.let { a -> Tile(stringResource(R.string.assistant_title), icon = R.drawable.ic_microphone, entry = takeEntry()) { a.tap() } }
            }
        }
    }
    group?.let { g ->
        val palette = playerPalette
        PanelGroup("SyncPlay") {
            TileRow {
                Box(Modifier.then(takeEntry()?.let { Modifier.focusRequester(it) } ?: Modifier)) {
                    GroupChip(
                        model,
                        page.serverId,
                        g.group,
                        onGroupOpen,
                        fill = palette.tileSurface,
                        content = palette.inkSecondary,
                        focusFill = palette.focusSurface,
                        focusContent = palette.onFocus,
                    )
                }
            }
        }
    }
}

/** An offset in milliseconds as "+0.3 s", as the web UI's. */
private fun offsetText(ms: Long): String =
    if (ms == 0L) "0 s" else "${if (ms > 0) "+" else "−"}${"%.1f".format(abs(ms) / 1000.0)} s"

/** An audio stream's name and details, as the web UI's: "English · Commentary" and "AAC · 5.1". */
private fun audioLabel(a: AudioStream): Pair<String, String> {
    val channels = when (a.channels) {
        0 -> null
        6 -> "5.1"
        8 -> "7.1"
        else -> "${a.channels} ch"
    }
    return trackName(a.language, a.title, "#${a.index}") to
        listOfNotNull(a.codec.uppercase(), channels).joinToString(" · ")
}

/**
 * A subtitle stream's name and details, as the web UI's: "English" and
 * "SUBRIP · Forced", its flags in the UI's language.
 */
/** A subtitle track's label with the translator of a translation after its details, as the web UI's. */
private fun translatedBy(context: Context, t: SubtitleTrack, label: Pair<String, String>): Pair<String, String> =
    label.first to listOfNotNull(
        label.second.takeIf { it.isNotEmpty() },
        t.translator?.let { context.getString(R.string.player_translated_by, it) },
    ).joinToString(" · ")

private fun subtitleLabel(context: Context, s: SubtitleStream): Pair<String, String> =
    trackName(s.language, s.title, "#${s.index}") to
        listOfNotNull(
            s.codec.uppercase(),
            context.getString(R.string.subtitles_forced).takeIf { s.forced },
            context.getString(R.string.subtitles_hearing_impaired).takeIf { s.hearingImpaired },
        ).joinToString(" · ")

/** That the item can't be played, and why. */
@Composable
private fun Failure(message: String) {
    val palette = playerPalette
    Column(Modifier.fillMaxSize().padding(theme.layout.margin), Arrangement.Center, Alignment.CenterHorizontally) {
        MavioIcon(R.drawable.ic_error, size = 64.dp, tint = palette.inkPrimary)
        Spacer(Modifier.height(MavioSpacing.s16))
        Text(stringResource(R.string.state_error), style = theme.type.title2.text, color = palette.inkPrimary)
        Text(message, style = theme.type.body.text, color = palette.inkSecondary)
    }
}

/** A position as "1:02:03" or "2:03". */
private fun clock(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    val h = s / 3600
    val m = s % 3600 / 60
    val sec = s % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, sec) else "%d:%02d".format(m, sec)
}
