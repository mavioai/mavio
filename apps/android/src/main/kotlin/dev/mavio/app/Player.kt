package dev.mavio.app

import android.app.PictureInPictureParams
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.view.View
import android.content.Intent
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.util.Rational
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.annotation.DrawableRes
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.media3.common.PlaybackParameters
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.layout.positionInParent
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.app.PictureInPictureModeChangedInfo
import androidx.core.util.Consumer
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Tracks
import androidx.media3.common.VideoSize
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.session.MediaSession
import androidx.media3.ui.SubtitleView
import androidx.media3.ui.compose.ContentFrame
import androidx.media3.ui.compose.PlayerSurface
import androidx.media3.ui.compose.state.rememberPlayPauseButtonState
import androidx.media3.ui.compose.state.rememberProgressStateWithTickInterval
import dev.mavio.app.R as AppR
import dev.mavio.core.AppModel
import dev.mavio.core.AudioStream
import dev.mavio.core.CardKind
import dev.mavio.core.CoreException
import dev.mavio.core.Details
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
import dev.mavio.core.itemRights
import dev.mavio.core.SubtitleAppearance
import dev.mavio.core.SubtitleTrack
import dev.mavio.player.mpvSubtitleOptions
import dev.mavio.player.show
import dev.mavio.ui.ASS_OVERRIDES
import dev.mavio.ui.stepped
import dev.mavio.player.GroupControls
import dev.mavio.player.MpvPlayer
import dev.mavio.player.Seek
import dev.mavio.player.rememberBuffering
import dev.mavio.player.rememberSeek
import dev.mavio.player.SubtitleSearch
import dev.mavio.player.SubtitleShift
import dev.mavio.player.itemExtras
import dev.mavio.player.PlaybackRetry
import dev.mavio.player.PlayerEngine
import dev.mavio.player.chooseTracks
import dev.mavio.player.createPlayer
import dev.mavio.player.engineFor
import dev.mavio.player.isHdrVideo
import dev.mavio.player.playing
import dev.mavio.player.rememberGroupPlayer
import dev.mavio.ui.LocalPlayerPalette
import dev.mavio.ui.LocalPrefs
import dev.mavio.ui.ChapterTrack
import dev.mavio.ui.PlayerPalette
import dev.mavio.ui.SeekPreview
import dev.mavio.ui.chapterAt
import dev.mavio.ui.chooseSheets
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.MavioTheme
import dev.mavio.ui.Quality
import dev.mavio.ui.R
import dev.mavio.ui.languageName
import dev.mavio.ui.playerPalette
import dev.mavio.ui.range
import dev.mavio.ui.trackName
import dev.mavio.ui.text
import dev.mavio.ui.theme
import java.time.Duration
import java.util.UUID
import kotlin.math.abs
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import dev.mavio.ui.Assistant
import dev.mavio.ui.AssistantButton
import dev.mavio.ui.AssistantPlayer
import dev.mavio.ui.AssistantPlayerEffect
import dev.mavio.ui.LocalAssistant
import mavio.acquisition.v1.Subtitle.ScoredSubtitle
import mavio.assistant.v1.Assistant.ControlCommand

/** A playback the server started, with the engine that plays it. */
private class Playback(
    val session: PlaybackSession,
    val info: PlaybackInfo,
    /** The item's details, for its streams and its heading. */
    val details: Details?,
    /** The series and episode above the title, for an episode. */
    val heading: String?,
    val engine: PlayerEngine,
) {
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
 * The audio and subtitle streams the user picked, by the server's indexes
 * (-1 turns the subtitles off), and the quality.
 */
private data class Selection(val audio: Int? = null, val subtitle: Int? = null, val quality: Quality = Quality.AUTO)

/**
 * The player, as the web UI's (apps/web player): the video across the
 * screen in landscape, and over it, shown by a tap, Back and the title at
 * the top, and the timeline, play and pause, the seeks, the subtitles and
 * the options at the bottom, which open a panel of the audio, its speed
 * and the subtitles. Media3 plays what it can and every stream the server
 * processes; libmpv plays the other sources directly (docs/clients.md
 * §4.3), and takes over from Media3 at its position when Media3 cannot
 * play a source after all. Picking other streams starts again where it
 * was, as the web UI's. The server hears the progress as it plays and
 * where it stopped.
 */
@OptIn(UnstableApi::class)
@Composable
fun PlayerScreen(model: AppModel, route: Route.Player) {
    val context = LocalContext.current
    val navigator = LocalNavigator.current
    val unreachable = stringResource(R.string.auth_unreachable)
    var playback by remember(route) { mutableStateOf<Playback?>(null) }
    var failure by remember(route) { mutableStateOf<String?>(null) }
    val prefs = LocalPrefs.current
    var selection by remember(route) { mutableStateOf(Selection(quality = prefs.quality)) }
    // Where the next start begins: the resume position, then where the streams changed.
    var resume by remember(route) { mutableStateOf(route.start) }
    var sourceId by remember(route) { mutableStateOf(route.mediaSourceId) }
    var details by remember(route) { mutableStateOf<Details?>(null) }
    // An administrator searches the providers' subtitles of a movie or episode, as the web player's.
    var admin by remember(route.serverId) { mutableStateOf(false) }
    LaunchedEffect(route.serverId) { admin = runCatching { model.itemRights(route.serverId).admin }.getOrDefault(false) }
    val kind = details?.card?.kind
    val search = remember(route, admin, kind) {
        SubtitleSearch(model, route.serverId, route.itemId).takeIf { admin && (kind == CardKind.MOVIE || kind == CardKind.EPISODE || kind == CardKind.JAV) }
    }
    var speed by remember(route) { mutableFloatStateOf(1f) }
    val scope = rememberCoroutineScope()
    // A phone's player starts in landscape; its button turns it for this playback.
    val phone = LocalConfiguration.current.smallestScreenWidthDp < 600
    var landscape by remember(route) { mutableStateOf(true) }
    Immersive(landscape)
    // Leaving turns the window back first, so the screen under the player never shows in landscape.
    var leaving by remember(route) { mutableStateOf(false) }
    val leave = { leaving = true }
    BackHandler(!leaving) { leave() }
    // Where the first playback resumed, which the player says with a way back to the start.
    var resumed by remember(route) { mutableStateOf<Long?>(null) }
    // Where it resumed, said once the video has loaded and plays.
    var resuming by remember(route) { mutableStateOf<Long?>(null) }
    var offered by remember(route) { mutableStateOf(false) }
    LaunchedEffect(route, selection) {
        // The secondary subtitle stays as streams change, as the web UI's.
        val secondary = playback?.secondary
        playback = null
        var session: PlaybackSession? = null
        try {
            val item = details ?: runCatching { model.client.details(route.serverId, route.itemId) }.getOrNull()
            details = item
            if (resume == null && item != null) {
                item.position?.takeIf { !it.isZero && !it.isNegative }?.let { resume = it }
            }
            session = model.play(
                route.serverId,
                route.itemId,
                PlaybackOptions(sourceId, selection.audio, selection.subtitle, selection.quality.bitrate(model.local(route.serverId)), resume, false, secondary),
            )
            val info = session.info()
            sourceId = info.mediaSourceId
            val source = item?.sources?.firstOrNull { it.serverId == route.serverId && it.mediaSourceId == info.mediaSourceId }
            val engine = engineFor(info, source)
            playback = Playback(session, info, item, item?.let { heading(context, it) }, engine)
        } catch (e: CancellationException) {
            session?.let { model.finish(route.serverId, it, resume) }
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
    // The episode after this one, which its end plays when the device says so.
    val next = p?.details?.next
    var engine by remember(p) { mutableStateOf(p?.engine) }
    var startMs by remember(p) { mutableLongStateOf(p?.info?.startPosition?.toMillis() ?: 0) }
    val position = remember(p) { Position().also { it.ms = startMs } }
    // The subtitle offset, kept as streams change, as the web UI's.
    val shift = remember(route) { SubtitleShift() }
    val player = remember(p, engine) {
        // A group's member waits for the group to play.
        val follows = model.syncPlay.joined.value.playing(route.serverId, route.itemId) != null
        p?.let {
            createPlayer(context, engine ?: it.engine, it.info, it.source, startMs, autoplay = !follows, subtitles = shift).also { pl ->
                if (!follows && speed != 1f) pl.setPlaybackSpeed(speed)
            }
        }
    }
    // The SyncPlay group playing the item, which the controls ask instead of the player.
    val group = rememberGroupPlayer(model, route.serverId, route.itemId, player) { leave() }
    val currentGroup by rememberUpdatedState(group)
    val controls = remember(player) { player?.let { GroupControls(it) { currentGroup } } }
    val playNext = when {
        group != null && (group.hasNext || next != null) -> { { group.next(listOfNotNull(next?.card?.itemId)) } }
        else -> next?.let { e -> { navigator.replace(Route.Player(route.serverId, e.card.itemId, e.card.title, null, e.position)) } }
    }
    var hdrTracks by remember(player) { mutableStateOf(player?.let { isHdrVideo(it.currentTracks) }) }
    DisposableEffect(p) {
        onDispose {
            if (p != null && !position.ended) model.finish(route.serverId, p.session, Duration.ofMillis(position.ms))
        }
    }
    DisposableEffect(player) {
        val retry = player?.let { PlaybackRetry(it) }
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                if (state == Player.STATE_ENDED && p != null && !position.ended) {
                    position.ended = true
                    model.finish(route.serverId, p.session, null)
                    val g = currentGroup
                    when {
                        g != null -> g.ended()
                        playNext != null && prefs.autoplayNext -> playNext()
                        else -> leave()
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
    // Leaving the app, or closing picture in picture, pauses.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { player?.pause() }
    // The system's media controls, headsets' keys and picture in picture's
    // buttons drive the player through its session; the next episode's
    // starts while this one's player goes, so each has an ID of its own.
    DisposableEffect(controls) {
        val session = controls?.let { MediaSession.Builder(context, it).setId(UUID.randomUUID().toString()).build() }
        onDispose { session?.release() }
    }
    val pip = PictureInPicture(player)
    LaunchedEffect(p, group) {
        if (p == null || offered) return@LaunchedEffect
        offered = true
        val at = p.info.startPosition?.toMillis() ?: 0
        // A group's position is the group's, not where the user left off.
        if (at >= 1000 && group == null) resuming = at
    }
    LaunchedEffect(resumed) {
        if (resumed != null) {
            delay(RESUMED_MS)
            resumed = null
        }
    }
    val seek = rememberSeek(player)
    val loading = rememberBuffering(player)
    LaunchedEffect(loading, resuming) {
        if (!loading && resuming != null && player?.playbackState == Player.STATE_READY) {
            resumed = resuming
            resuming = null
        }
    }
    // How far up the subtitles go, a fraction of the height, above the controls while they show.
    var lift by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(player, lift) { (player as? MpvPlayer)?.subtitleLift = lift }
    // Subtitles keep their landscape size in portrait, where the height would make them larger.
    val window = LocalWindowInfo.current.containerSize
    val subtitleScale = (window.width.toFloat() / window.height.coerceAtLeast(1)).coerceAtMost(1f)
    LaunchedEffect(player, subtitleScale) { (player as? MpvPlayer)?.subtitleScale = subtitleScale }
    // The user's subtitle style (docs/clients.md §6.3.36), saved where it is kept as the panel changes it.
    val looks = LocalPrefs.current.subtitles
    LaunchedEffect(Unit) { looks.load(model) }
    val look = looks.look
    LaunchedEffect(player, look) {
        (player as? MpvPlayer)?.subtitleOptions = mpvSubtitleOptions(look, context)
    }
    val secondaryShown = p?.shownSecondary
    LaunchedEffect(player, look, secondaryShown) {
        (player as? MpvPlayer)?.let { showMpvSecondary(it, secondaryShown, look, context) }
    }
    val restyle: (SubtitleAppearance) -> Unit = { next -> scope.launch { runCatching { looks.save(model, next) } } }
    // The assistant controls the player as the user does.
    val currentNext by rememberUpdatedState(playNext)
    val currentSelection by rememberUpdatedState(selection)
    val assistantPlayer = remember(p, player, controls) {
        val pl = controls ?: player
        if (p == null || pl == null) return@remember null
        object : AssistantPlayer {
            override val playing
                get() = Assistant.playing(
                    route.itemId,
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
                    ControlCommand.CONTROL_COMMAND_STOP -> leave()
                    ControlCommand.CONTROL_COMMAND_SEEK -> pl.seekTo((value * 1000).toLong().coerceAtLeast(0))
                    ControlCommand.CONTROL_COMMAND_SEEK_BY -> pl.seekTo((pl.currentPosition + (value * 1000).toLong()).coerceAtLeast(0))
                    ControlCommand.CONTROL_COMMAND_SPEED -> {
                        if (value <= 0) return false
                        speed = value.toFloat()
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
    val activity = LocalActivity.current
    val configuration by rememberUpdatedState(LocalConfiguration.current)
    LaunchedEffect(leaving) {
        if (!leaving) return@LaunchedEffect
        player?.pause()
        val count = activity?.window?.decorView?.getTag(AppR.id.immersive) as? ImmersiveCount
        // The next episode's player, opening in this one's place, keeps the window as it is.
        if (activity != null && count != null && count.players == 1) {
            activity.requestedOrientation = count.orientation
            val upright = count.orientation == ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
            if (upright) {
                withTimeoutOrNull(1500) { snapshotFlow { configuration.orientation }.first { it == Configuration.ORIENTATION_PORTRAIT } }
            }
        }
        navigator.back()
    }

    val isHdr = hdrTracks ?: (p?.let { it.info.kind != PlayKind.TRANSCODE && it.source?.range != null } == true)
    val palette = PlayerPalette.of(isHdr)

    // The player is dark in either theme, as the web UI's.
    MavioTheme(dark = true, layout = theme.layout, type = theme.type) {
        CompositionLocalProvider(LocalPlayerPalette provides palette) {
            Box(Modifier.fillMaxSize().background(Color.Black)) {
                when {
                    // Leaving, the player is black while the window turns.
                    leaving -> Unit
                    player != null && engine == PlayerEngine.MPV -> PlayerSurface(player, Modifier.fillMaxSize())
                    player != null -> {
                        ContentFrame(player, Modifier.fillMaxSize())
                        Subtitles(player, hidden = seek != null, lift, subtitleScale, look, secondaryShown)
                    }
                }
                // A seek that has not landed hides the frame from before it.
                if (seek?.hidden == true) Box(Modifier.fillMaxSize().background(Color.Black))
                val error = failure
                if (leaving) {
                    // Nothing over the black while the window turns.
                } else if (error != null) {
                    Failure(error, leave)
                } else if (player != null && p != null) {
                    // Picture in picture shows the video and its subtitles alone, and the activity indicator while it waits.
                    if (pip.active) {
                        if (loading || seek?.hidden == true) CircularProgressIndicator(Modifier.align(Alignment.Center).size(32.dp), color = palette.spinner, strokeWidth = 3.dp)
                    } else {
                        val chip: (@Composable (onOpen: (Boolean) -> Unit) -> Unit)? = group?.let { g -> { onOpen -> GroupChip(model, route.serverId, g.group, onOpen) } }
                        // A subtitle downloaded from the search plays once the item's
                        // streams have it: playback starts again with it where it is.
                        val downloaded = { path: String ->
                            val at = player.currentPosition
                            scope.launch {
                                val index = model.itemExtras(route.serverId, route.itemId).subtitleStream(p.info.mediaSourceId, path) ?: return@launch
                                details = null
                                resume = Duration.ofMillis(at)
                                selection = Selection(p.info.audioStreamIndex, index, selection.quality)
                            }
                            Unit
                        }
                        val rotate = if (phone) ({ landscape = !landscape }) else null
                        Controls(
                            controls ?: player,
                            route.title,
                            p,
                            selection.quality,
                            shift,
                            seek,
                            loading,
                            playNext,
                            pip.enter,
                            chip,
                            search,
                            downloaded,
                            phone,
                            rotate,
                            resumed,
                            { resumed = null },
                            leave,
                            { lift = it },
                            look,
                            restyle,
                            onSpeed = { speed = it },
                        ) { picked ->
                            resume = Duration.ofMillis(player.currentPosition)
                            // The quality stays this device's, as the web UI's.
                            prefs.quality = picked.quality
                            selection = picked
                        }
                    }
                } else {
                    CircularProgressIndicator(Modifier.align(Alignment.Center), color = palette.spinner, strokeWidth = 3.dp)
                }
            }
        }
    }
}

/**
 * The subtitles Media3 decodes, drawn by its own view over the video:
 * the Compose frame draws only the picture. libmpv draws its own. They
 * hide while [hidden], stand [lift] of the height up from the foot
 * when that is above where they stand, and are [scale] of the user's size
 * against the height. The [secondary] subtitle shows in a view of its own
 * under them, which they stand above.
 */
@OptIn(UnstableApi::class)
@Composable
private fun Subtitles(player: Player, hidden: Boolean, lift: Float, scale: Float, look: SubtitleAppearance, secondary: SecondarySubtitle?) {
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
            it.show(look, scale, lift)
            if (lines > 0) it.setBottomPaddingFraction(maxOf(look.bottomMargin, lift) + secondaryRaise(look, scale, lines))
            it.visibility = if (hidden) View.INVISIBLE else View.VISIBLE
        },
    )
    if (secondary != null) {
        AndroidView(
            { context -> SubtitleView(context) },
            Modifier.fillMaxSize(),
            update = {
                it.showSecondary(line, look, scale, lift)
                it.visibility = if (hidden) View.INVISIBLE else View.VISIBLE
            },
        )
    }
}

/** An episode's series and numbers, as "Atlas Station · S1 E2". */
private fun heading(context: Context, details: Details): String? {
    val series = details.series?.name ?: return null
    val season = details.seasonNumber
    val episode = details.episodeNumber
    val numbers = if (season != null && episode != null) {
        context.getString(R.string.item_episode_short, season.toString(), episode.toString())
    } else {
        null
    }
    return listOfNotNull(series, numbers).joinToString(" · ")
}

/** The players open in a window, and its orientation before the first. */
private class ImmersiveCount(val orientation: Int) {
    var players = 0
}

/**
 * Across the whole screen without the system's bars, in landscape or, on a
 * phone that turned it, portrait, the screen kept on. The next episode's
 * player opens before this one's goes, so the window comes back only once
 * the last player has gone.
 */
@Composable
private fun Immersive(landscape: Boolean) {
    val activity = LocalActivity.current ?: return
    DisposableEffect(activity) {
        val window = activity.window
        val decor = window.decorView
        val controller = WindowCompat.getInsetsController(window, decor)
        val count = decor.getTag(AppR.id.immersive) as? ImmersiveCount
            ?: ImmersiveCount(activity.requestedOrientation).also { decor.setTag(AppR.id.immersive, it) }
        count.players++
        controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        controller.hide(WindowInsetsCompat.Type.systemBars())
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose {
            if (--count.players == 0) {
                decor.setTag(AppR.id.immersive, null)
                window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                controller.show(WindowInsetsCompat.Type.systemBars())
                activity.requestedOrientation = count.orientation
            }
        }
    }
    LaunchedEffect(activity, landscape) {
        activity.requestedOrientation = if (landscape) ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE else ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
    }
}

/** How long the controls stay after the last touch, or the video loading, while playing. */
private const val CONTROLS_TIMEOUT_MS = 5000L

/** How long the player says where it resumed. */
private const val RESUMED_MS = 8000L

/** The speed a press held plays at. */
private const val HELD_SPEED = 3f

/** How long a notice of the player shows. */
private const val NOTICE_MS = 2000L

/**
 * The controls over the video, shown by a tap and hidden by another or
 * after a while of playing, staying while the video loads. On a phone,
 * the lock at the leading side keeps touches from the video and its
 * controls until it opens again, and the screenshot at the trailing side
 * saves the picture; [onRotate] turns the player between landscape and
 * portrait. [resumed] is where playback resumed, said with a way back to
 * the start.
 */
@OptIn(UnstableApi::class)
@kotlin.OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Controls(
    player: Player,
    title: String,
    playback: Playback,
    quality: Quality,
    shift: SubtitleShift,
    seek: Seek?,
    loading: Boolean,
    playNext: (() -> Unit)?,
    pictureInPicture: (() -> Unit)?,
    chip: (@Composable (onOpen: (Boolean) -> Unit) -> Unit)?,
    search: SubtitleSearch?,
    onDownloaded: (String) -> Unit,
    phone: Boolean,
    onRotate: (() -> Unit)?,
    resumed: Long?,
    onResumedDone: () -> Unit,
    onBack: () -> Unit,
    onLift: (Float) -> Unit,
    look: SubtitleAppearance,
    restyle: (SubtitleAppearance) -> Unit,
    onSpeed: (Float) -> Unit,
    onPick: (Selection) -> Unit,
) {
    val context = LocalContext.current
    val view = LocalView.current
    val scope = rememberCoroutineScope()
    val portrait = LocalConfiguration.current.orientation == Configuration.ORIENTATION_PORTRAIT
    // Locked, touches only show the lock, and Back stays.
    var locked by remember { mutableStateOf(false) }
    // What the player says for a while, as a screenshot saved.
    var notice by remember { mutableStateOf<Pair<Int, Int>?>(null) }
    LaunchedEffect(notice) {
        if (notice != null) {
            delay(NOTICE_MS)
            notice = null
        }
    }
    val heading = playback.heading
    var panel by remember { mutableStateOf<Panel?>(null) }
    val playPause = rememberPlayPauseButtonState(player)
    val progress = rememberProgressStateWithTickInterval(player, 500, rememberCoroutineScope())
    var shown by remember { mutableStateOf(true) }
    var touched by remember { mutableLongStateOf(0L) }
    var seeking by remember { mutableStateOf<Float?>(null) }
    // The group's sheet, opened from the chip, keeps the controls that host it.
    var grouping by remember { mutableStateOf(false) }
    val touch = { touched = System.currentTimeMillis() }
    // The activity indicator shows with the frame a seek hides.
    val buffering = loading || seek?.hidden == true
    // The controls show while the video loads, a seek's included, and stay a while after it plays.
    LaunchedEffect(buffering) { if (buffering && !locked) shown = true }
    LaunchedEffect(shown, touched, playPause.showPlay, seeking, panel, grouping, buffering, locked) {
        if (shown && !buffering && (locked || (!playPause.showPlay && seeking == null && panel == null && !grouping))) {
            delay(CONTROLS_TIMEOUT_MS)
            shown = false
        }
    }
    BackHandler(locked) {
        shown = true
        touch()
    }
    // The subtitles stand above the bottom bar while it shows, as the web UI's.
    val density = LocalDensity.current
    var height by remember { mutableFloatStateOf(0f) }
    var barTop by remember { mutableFloatStateOf(0f) }
    val lift = if (shown && height > 0f && barTop > 0f) (height - barTop + with(density) { SUBTITLE_GAP.toPx() }) / height else 0f
    LaunchedEffect(lift) { onLift(lift) }
    DisposableEffect(Unit) { onDispose { onLift(0f) } }
    // A press held plays at triple speed, then at the speed it played at.
    var heldSpeed by remember { mutableStateOf<Float?>(null) }
    // The speed the speed button shows, a press held's aside.
    var speed by remember(player) { mutableFloatStateOf(player.playbackParameters.speed) }
    DisposableEffect(player) {
        val listener = object : Player.Listener {
            override fun onPlaybackParametersChanged(playbackParameters: PlaybackParameters) {
                speed = playbackParameters.speed
            }
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }
    val swipe = rememberSwipeLevels()
    Box(
        Modifier
            .fillMaxSize()
            .onSizeChanged { height = it.height.toFloat() }
            .pointerInput(player) {
                detectTapGestures(
                    onTap = {
                        if (panel != null) panel = null else shown = !shown
                        touch()
                    },
                    // A double tap seeks back on the left half and forward on the right.
                    onDoubleTap = { at ->
                        if (locked) {
                            shown = !shown
                            touch()
                            return@detectTapGestures
                        }
                        val end = player.duration.takeIf { it > 0 } ?: Long.MAX_VALUE
                        val by = if (at.x < size.width / 2) -SEEK_MS else SEEK_MS
                        player.seekTo((player.currentPosition + by).coerceIn(0, end))
                        touch()
                    },
                    onLongPress = {
                        // A group's speed stays the group's.
                        if (!locked && panel == null && player.isCommandAvailable(Player.COMMAND_SET_SPEED_AND_PITCH)) {
                            heldSpeed = player.playbackParameters.speed
                            player.setPlaybackSpeed(HELD_SPEED)
                        }
                    },
                    onPress = {
                        tryAwaitRelease()
                        heldSpeed?.let { player.setPlaybackSpeed(it) }
                        heldSpeed = null
                    },
                )
            }
            .pointerInput(swipe, player) { swipe.detect(this, player) { !locked && panel == null && heldSpeed == null } },
    ) {
        val palette = playerPalette
        if (buffering) CircularProgressIndicator(Modifier.align(Alignment.Center), color = palette.spinner, strokeWidth = 3.dp)
        val level = swipe.shown
        val swiping = swipe.seeking
        val said = notice
        when {
            said != null -> Indicator(said.first, Modifier.align(Alignment.TopCenter)) {
                Text(stringResource(said.second), style = theme.type.callout.text, fontWeight = FontWeight.SemiBold, color = palette.inkPrimary)
            }
            swiping != null -> Indicator(if (swiping.forward) R.drawable.ic_fast_forward_fill else R.drawable.ic_rewind_fill, Modifier.align(Alignment.TopCenter)) {
                Text(
                    "${hms(swiping.targetMs)} / ${hms(swiping.durationMs)}",
                    style = theme.type.callout.text.copy(fontFeatureSettings = "tnum"),
                    fontWeight = FontWeight.SemiBold,
                    color = palette.inkPrimary,
                )
            }
            heldSpeed != null -> FastForwarding(Modifier.align(Alignment.TopCenter))
            level != null -> Indicator(level.icon, Modifier.align(Alignment.TopCenter)) {
                Box(Modifier.size(120.dp, 4.dp).clip(CircleShape).background(palette.trackBg)) {
                    Box(Modifier.fillMaxWidth(level.value).fillMaxHeight().background(palette.trackPlayed))
                }
            }
        }
        if (phone) {
            AnimatedVisibility(shown, Modifier.align(Alignment.CenterStart), enter = fadeIn(), exit = fadeOut()) {
                SideButton(
                    if (locked) R.drawable.ic_lock_fill else R.drawable.ic_unlock,
                    stringResource(if (locked) R.string.player_unlock else R.string.player_lock),
                ) {
                    locked = !locked
                    if (locked) panel = null
                    touch()
                }
            }
        }
        resumed?.let { at ->
            Resumed(
                at,
                Modifier
                    .align(Alignment.BottomCenter)
                    .windowInsetsPadding(WindowInsets.safeDrawing)
                    .padding(bottom = if (shown && !locked) 132.dp else 24.dp),
                onStart = {
                    player.seekTo(0)
                    onResumedDone()
                    touch()
                },
            )
        }
        AnimatedVisibility(shown && !locked, Modifier.fillMaxSize(), enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.fillMaxSize()) {
                if (phone) {
                    SideButton(R.drawable.ic_screenshot, stringResource(R.string.player_screenshot), Modifier.align(Alignment.CenterEnd)) {
                        touch()
                        scope.launch {
                            val saved = screenshot(context, view.rootView)
                            notice = R.drawable.ic_screenshot to if (saved) R.string.player_screenshot_saved else R.string.player_screenshot_failed
                        }
                    }
                }
                Row(
                    Modifier
                        .align(Alignment.TopCenter)
                        .fillMaxWidth()
                        .background(Brush.verticalGradient(listOf(palette.scrimBottom.copy(alpha = 0.8f), Color.Transparent)))
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 48.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    PlayerButton(R.drawable.ic_back, stringResource(R.string.player_back), onClick = onBack)
                    Column(Modifier.weight(1f)) {
                        heading?.let {
                            Text(it, style = theme.type.footnote.text.copy(shadow = palette.textShadow), color = palette.inkSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        Text(
                            title,
                            style = theme.type.title3.text.copy(shadow = palette.textShadow),
                            fontWeight = FontWeight.SemiBold,
                            color = palette.inkPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    chip?.invoke { grouping = it }
                }
                Column(
                    Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .background(
                            Brush.verticalGradient(
                                0f to Color.Transparent,
                                0.5f to palette.scrimMid,
                                1f to palette.scrimBottom,
                            ),
                        )
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(start = 20.dp, end = 20.dp, top = 64.dp, bottom = 16.dp),
                ) {
                    val duration = progress.durationMs.coerceAtLeast(0)
                    // A seek's time shows at once.
                    val now = seeking?.toLong() ?: swiping?.targetMs ?: seek?.targetMs ?: progress.currentPositionMs
                    // A phone held upright has no room for the time beside the buttons: it stands over the seek bar.
                    val time = "${clock(now)} / ${clock(duration)}"
                    if (portrait) {
                        Text(time, Modifier.padding(horizontal = 4.dp), style = theme.type.footnote.text.copy(fontFeatureSettings = "tnum", shadow = palette.textShadow), color = palette.inkSecondary)
                    }
                    SeekBar(
                        now,
                        duration,
                        playback,
                        Modifier.onGloballyPositioned { barTop = it.positionInRoot().y },
                        onScrub = {
                            seeking = it?.toFloat()
                            touch()
                        },
                        onSeek = { player.seekTo(it) },
                    )
                    // A phone held upright fits its buttons smaller and closer together.
                    Row(horizontalArrangement = Arrangement.spacedBy(if (portrait) 0.dp else 4.dp), verticalAlignment = Alignment.CenterVertically) {
                        PlayerButton(
                            if (playPause.showPlay) R.drawable.ic_play_fill else R.drawable.ic_pause_fill,
                            stringResource(if (playPause.showPlay) R.string.player_play else R.string.player_pause),
                            large = true,
                            enabled = playPause.isEnabled,
                        ) {
                            playPause.onClick()
                            touch()
                        }
                        if (!portrait) {
                            Text(
                                time,
                                Modifier.padding(start = 8.dp).weight(1f),
                                style = theme.type.footnote.text.copy(fontFeatureSettings = "tnum", shadow = palette.textShadow),
                                color = palette.inkSecondary,
                            )
                        } else {
                            Spacer(Modifier.weight(1f))
                        }
                        playNext?.let { onClick ->
                            if (portrait) {
                                PlayerButton(R.drawable.ic_next_fill, stringResource(R.string.player_next_episode), onClick = onClick)
                                return@let
                            }
                            Row(
                                Modifier
                                    .padding(end = 4.dp)
                                    .height(36.dp)
                                    .clip(CircleShape)
                                    .background(palette.selectedSurface)
                                    .clickable(onClick = onClick)
                                    .padding(horizontal = 14.dp),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                MavioIcon(R.drawable.ic_next_fill, size = 16.dp, tint = palette.inkPrimary)
                                Text(
                                    stringResource(R.string.player_next_episode),
                                    style = theme.type.footnote.text,
                                    fontWeight = FontWeight.SemiBold,
                                    color = palette.inkPrimary,
                                )
                            }
                        }
                        LocalAssistant.current?.let { AssistantButton(it, tint = palette.inkPrimary, size = 20.dp) }
                        SpeedButton(heldSpeed ?: speed, stringResource(R.string.player_speed), active = panel == Panel.SPEED) {
                            panel = if (panel == Panel.SPEED) null else Panel.SPEED
                            touch()
                        }
                        if (playback.info.subtitles.isNotEmpty() || search != null) {
                            val on = (playback.info.subtitleStreamIndex ?: -1) >= 0
                            PlayerButton(
                                if (on) R.drawable.ic_subtitles_fill else R.drawable.ic_subtitles,
                                stringResource(R.string.player_subtitles),
                                active = panel == Panel.SUBTITLES,
                            ) {
                                panel = if (panel == Panel.SUBTITLES) null else Panel.SUBTITLES
                                touch()
                            }
                        }
                        PlayerButton(
                            R.drawable.ic_settings,
                            stringResource(R.string.player_options),
                            active = panel in SETTINGS,
                        ) {
                            panel = if (panel in SETTINGS) null else Panel.AUDIO
                            touch()
                        }
                        pictureInPicture?.let { enter ->
                            PlayerButton(R.drawable.ic_picture_in_picture, stringResource(R.string.player_picture_in_picture)) {
                                panel = null
                                enter()
                            }
                        }
                        onRotate?.let { rotate ->
                            PlayerButton(R.drawable.ic_rotate, stringResource(R.string.player_rotate)) {
                                rotate()
                                touch()
                            }
                        }
                    }
                }
            }
        }
        panel?.let { open ->
            OptionsPanel(
                open,
                player,
                playback,
                quality,
                shift,
                search,
                Modifier
                    .align(Alignment.BottomEnd)
                    .windowInsetsPadding(WindowInsets.safeDrawing)
                    .padding(end = 16.dp, bottom = 88.dp),
                onTab = { panel = it },
                onDownloaded = { path ->
                    panel = null
                    onDownloaded(path)
                },
                look = look,
                restyle = restyle,
                onSpeed = onSpeed,
            ) { picked ->
                panel = null
                onPick(picked)
            }
        }
    }
}

/** What the player's panel shows: the speed, the subtitles, or a tab of the settings. */
private enum class Panel(val label: Int) {
    SPEED(R.string.player_speed),
    SUBTITLES(R.string.player_subtitles),
    AUDIO(R.string.player_audio),
    QUALITY(R.string.player_quality),
    INFO(R.string.player_info),
}

/** The tabs of the settings' panel. */
private val SETTINGS = listOf(Panel.AUDIO, Panel.QUALITY, Panel.INFO)

/** The speeds the player offers. */
private val SPEEDS = listOf(0.5f, 0.75f, 1f, 1.25f, 1.5f, 2f, 3f, 4f, 5f)

/**
 * The panel of the player's options: dark glass over the video's corner,
 * with the speed, the subtitles, or the settings' tabs of the audio
 * streams, the quality and how the item plays.
 */
@Composable
private fun OptionsPanel(
    panel: Panel,
    player: Player,
    playback: Playback,
    quality: Quality,
    shift: SubtitleShift,
    search: SubtitleSearch?,
    modifier: Modifier,
    onTab: (Panel) -> Unit,
    onDownloaded: (String) -> Unit,
    look: SubtitleAppearance,
    restyle: (SubtitleAppearance) -> Unit,
    onSpeed: (Float) -> Unit,
    onPick: (Selection) -> Unit,
) {
    val palette = playerPalette
    val info = playback.info
    val source = playback.source
    val current = Selection(info.audioStreamIndex, info.subtitleStreamIndex ?: -1, quality)
    val context = LocalContext.current
    // The subtitles show the providers' search in their place; it closes with their tab.
    var searching by remember { mutableStateOf(false) }
    LaunchedEffect(panel) { if (panel != Panel.SUBTITLES) searching = false }
    Column(
        modifier
            .width(360.dp)
            .heightIn(max = 320.dp)
            .clip(RoundedCornerShape(18.dp))
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, RoundedCornerShape(18.dp))
            // Taps inside stay inside.
            .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null) {},
    ) {
        if (panel !in SETTINGS) {
            Text(
                stringResource(panel.label),
                Modifier.padding(start = 18.dp, top = 14.dp, bottom = 8.dp),
                style = theme.type.callout.text,
                fontWeight = FontWeight.SemiBold,
                color = palette.inkPrimary,
            )
        } else Row(
            Modifier
                .padding(12.dp)
                .fillMaxWidth()
                .clip(RoundedCornerShape(9.dp))
                .background(palette.tileSurface)
                .padding(2.dp),
        ) {
            SETTINGS.forEach { tab ->
                val active = tab == panel
                Text(
                    stringResource(tab.label),
                    Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(7.dp))
                        .background(if (active) palette.selectedSurface else Color.Transparent)
                        .clickable { onTab(tab) }
                        .padding(vertical = 4.dp),
                    style = theme.type.callout.text,
                    fontWeight = FontWeight.SemiBold,
                    color = if (active) palette.inkPrimary else palette.inkMuted,
                    textAlign = TextAlign.Center,
                )
            }
        }
        // Each panel opens where its chosen entry is, as near the middle as the list lets it.
        val scroll = remember(panel, searching) { ScrollState(0) }
        var chosenAt by remember(panel, searching) { mutableStateOf<Pair<Float, Int>?>(null) }
        LaunchedEffect(scroll, chosenAt) {
            val (y, height) = chosenAt ?: return@LaunchedEffect
            scroll.scrollTo((y - (scroll.viewportSize - height) / 2f).toInt().coerceAtLeast(0))
        }
        val mark = Modifier.onGloballyPositioned { if (chosenAt == null) chosenAt = it.positionInParent().y to it.size.height }
        CompositionLocalProvider(LocalChosen provides mark) { Column(
            Modifier
                .verticalScroll(scroll)
                .padding(start = 8.dp, end = 8.dp, bottom = 12.dp),
        ) {
            when (panel) {
                Panel.AUDIO -> source?.audio.orEmpty().forEach { a ->
                    Choice(a.index == info.audioStreamIndex, audioLabel(a)) { onPick(current.copy(audio = a.index)) }
                }
                Panel.SPEED -> {
                    var speed by remember { mutableFloatStateOf(player.playbackParameters.speed) }
                    FlowRow(
                        Modifier.padding(horizontal = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        // A group's speed stays the group's.
                        val free = player.isCommandAvailable(Player.COMMAND_SET_SPEED_AND_PITCH)
                        SPEEDS.forEach { r ->
                            val on = r == speed
                            Text(
                                speedText(r),
                                Modifier
                                    .alpha(if (free) 1f else 0.4f)
                                    .clip(CircleShape)
                                    .background(if (on) palette.selectedSurface else palette.tileSurface)
                                    .clickable(enabled = free) {
                                        onSpeed(r)
                                        player.setPlaybackSpeed(r)
                                        speed = r
                                    }
                                    .padding(horizontal = 12.dp, vertical = 6.dp),
                                style = theme.type.footnote.text,
                                fontWeight = FontWeight.SemiBold,
                                color = if (on) palette.inkPrimary else palette.inkSecondary,
                            )
                        }
                    }
                }
                Panel.SUBTITLES -> if (search != null && searching) {
                    SubtitleSearchList(playback, search, onBack = { searching = false }, onDownloaded)
                } else {
                    val chosen = info.subtitleStreamIndex ?: -1
                    Choice(chosen < 0, stringResource(R.string.player_subtitles_off) to "") { onPick(current.copy(subtitle = -1)) }
                    info.subtitles.forEach { t ->
                        val stream = source?.subtitles?.firstOrNull { it.index == t.streamIndex }
                        val label = translatedBy(
                            context, t,
                            stream?.let { subtitleLabel(context, it) } ?: (trackName(t.language, t.title, "#${t.streamIndex}") to t.format.uppercase()),
                        )
                        Choice(t.streamIndex == chosen, label) { onPick(current.copy(subtitle = t.streamIndex)) }
                    }
                    if (search != null) {
                        Box(Modifier.padding(horizontal = 10.dp)) {
                            PanelAction(R.drawable.ic_search, stringResource(R.string.player_find_subtitles)) { searching = true }
                        }
                    }
                    SecondaryChoices(playback, chosen)
                    if (chosen >= 0) SubtitleOffset(shift)
                    SubtitleLookChoices(info.subtitles.firstOrNull { it.streamIndex == chosen }, look, restyle)
                }
                Panel.QUALITY -> Quality.entries.forEach { q ->
                    Choice(q == quality, (q.label?.let { stringResource(it) } ?: q.key) to "") {
                        if (q != quality) onPick(current.copy(quality = q))
                    }
                }
                Panel.INFO -> Column(
                    Modifier.padding(horizontal = 10.dp).padding(top = 4.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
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
                    Column {
                        PanelAction(R.drawable.ic_external, stringResource(R.string.player_open_external)) {
                            val intent = Intent(Intent.ACTION_VIEW).setDataAndType(Uri.parse(info.url), "video/*")
                            runCatching { context.startActivity(Intent.createChooser(intent, null)) }
                        }
                        PanelAction(R.drawable.ic_copy, stringResource(R.string.player_copy_link)) {
                            context.getSystemService(ClipboardManager::class.java)
                                ?.setPrimaryClip(ClipData.newPlainText(null, info.url))
                        }
                    }
                }
            }
        } }
    }
}

/** What marks the chosen entry of the player's panel, which it opens at. */
private val LocalChosen = staticCompositionLocalOf<Modifier> { Modifier }

/**
 * The providers' subtitles of the item, as the web player's: back to the
 * tracks, the language to search in — the profile's missing ones, the
 * device's, English or the audio's — and what was found, best first, each
 * with its download, which then plays it.
 */
@Composable
private fun SubtitleSearchList(playback: Playback, search: SubtitleSearch, onBack: () -> Unit, onDownloaded: (String) -> Unit) {
    val palette = playerPalette
    val audio = playback.source?.audio.orEmpty()
    val languages = remember(audio) { SubtitleSearch.languages(audio.map { it.language }) }
    LaunchedEffect(search) { search.load(languages.first()) }
    LaunchedEffect(search, search.language) { search.search() }
    val quiet = palette.inkMuted
    Box(Modifier.padding(horizontal = 10.dp)) { PanelAction(R.drawable.ic_back, stringResource(R.string.player_subtitles), onBack) }
    FlowRow(
        Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        val chosen = search.language
        val options = (if (search.missing.isNotEmpty()) listOf("" to stringResource(R.string.itemsubs_wanted_languages)) else emptyList()) +
            languages.map { it to (languageName(it) ?: it) }
        options.forEach { (code, name) ->
            val active = code == chosen
            Text(
                name,
                Modifier
                    .clip(CircleShape)
                    .background(if (active) palette.selectedSurface else palette.tileSurface)
                    .clickable { search.language = code }
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                style = theme.type.footnote.text,
                fontWeight = FontWeight.SemiBold,
                color = if (active) palette.inkPrimary else palette.inkSecondary,
            )
        }
    }
    Column(Modifier.padding(horizontal = 10.dp)) {
        val scope = rememberCoroutineScope()
        if (search.transcribable) {
            val trState = search.transcription
            Row(
                Modifier.fillMaxWidth().padding(vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(Modifier.weight(1f)) {
                    Text(stringResource(R.string.itemsubs_transcribe), style = theme.type.callout.text, fontWeight = FontWeight.Medium, color = palette.inkPrimary)
                    if (trState is SubtitleSearch.Download.Failed) {
                        Text(trState.reason, style = theme.type.caption.text, color = theme.colors.danger, maxLines = 2)
                    } else if (search.cloud) {
                        Text(stringResource(R.string.itemsubs_transcribe_cloud), style = theme.type.caption.text, color = quiet, maxLines = 2)
                    }
                }
                val canTap = trState == null || trState is SubtitleSearch.Download.Failed
                Text(
                    stringResource(if (trState == SubtitleSearch.Download.Done) R.string.itemsubs_translation_queued else R.string.itemsubs_transcribe)
                        .let { if (trState == SubtitleSearch.Download.Busy) "…" else it },
                    Modifier
                        .clip(CircleShape)
                        .background(if (trState == SubtitleSearch.Download.Done) palette.tileSurface else palette.selectedSurface)
                        .clickable(enabled = canTap) { scope.launch { search.transcribe() } }
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    style = theme.type.footnote.text,
                    fontWeight = FontWeight.SemiBold,
                    color = palette.inkPrimary,
                )
            }
        }
        search.failedProviders.forEach {
            Text(stringResource(R.string.itemsubs_provider_failed, it), style = theme.type.caption.text, color = theme.colors.danger)
        }
        search.error?.let { Text(it, style = theme.type.footnote.text, color = theme.colors.danger) }
        val results = search.results
        when {
            results == null && search.error == null -> Text(stringResource(R.string.itemsubs_searching), Modifier.padding(vertical = 12.dp), style = theme.type.footnote.text, color = quiet)
            results != null && results.isEmpty() && search.error == null ->
                Text(stringResource(R.string.itemsubs_no_results), Modifier.padding(vertical = 12.dp), style = theme.type.footnote.text, color = quiet)
        }
        results.orEmpty().forEach { r ->
            SubtitleResult(r, search.downloads[SubtitleSearch.key(r)]) {
                scope.launch { search.download(r)?.let(onDownloaded) }
            }
        }
    }
}

/**
 * A subtitle found: its release names, its language, match, provider,
 * uploader and format, what it does not match and whether it is
 * blocklisted, and its download.
 */
@Composable
private fun SubtitleResult(r: ScoredSubtitle, state: SubtitleSearch.Download?, onDownload: () -> Unit) {
    val palette = playerPalette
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
    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(r.releaseNamesList.firstOrNull() ?: r.subtitleId, style = theme.type.footnote.text, color = palette.inkPrimary, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Text(detail, style = theme.type.caption.text, color = quiet, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (r.notMatchedCount > 0) {
                Text(stringResource(R.string.itemsubs_not_matched, r.notMatchedList.joinToString(", ")), style = theme.type.caption.text, color = quiet, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (r.blocklisted) Text(stringResource(R.string.itemsubs_blocklisted), style = theme.type.caption.text, color = theme.colors.danger)
            if (state is SubtitleSearch.Download.Failed) Text(state.reason, style = theme.type.caption.text, color = theme.colors.danger, maxLines = 2)
        }
        val enabled = state == null || state is SubtitleSearch.Download.Failed
        val active = !r.blocklisted && enabled
        Text(
            stringResource(if (state == SubtitleSearch.Download.Done) R.string.itemsubs_downloaded else R.string.itemsubs_download).let { if (state == SubtitleSearch.Download.Busy) "…" else it },
            Modifier
                .clip(CircleShape)
                .background(if (active) palette.accentBadge else palette.tileSurface)
                .clickable(enabled = enabled && r.hasLanguage(), onClick = onDownload)
                .padding(horizontal = 12.dp, vertical = 6.dp),
            style = theme.type.footnote.text,
            fontWeight = FontWeight.SemiBold,
            color = if (active) palette.onFocus else palette.inkSecondary,
        )
    }
}

/** A fact of the playback in the panel: its label over its value. */
@Composable
private fun Fact(label: String, value: String) {
    val palette = playerPalette
    Column {
        Text(label, style = theme.type.footnote.text, fontWeight = FontWeight.SemiBold, color = palette.inkMuted)
        Text(value, Modifier.padding(top = 2.dp), style = theme.type.callout.text, color = palette.inkPrimary)
    }
}

/** An action in the panel's information: its icon and its name. */
@Composable
private fun PanelAction(icon: Int, label: String, onClick: () -> Unit) {
    val palette = playerPalette
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        MavioIcon(icon, size = 18.dp, tint = palette.inkSecondary)
        Text(label, style = theme.type.callout.text, color = palette.inkPrimary)
    }
}

/** Picture in picture: whether the player is in it, and how to go in, where the device has it. */
private class Pip(val active: Boolean, val enter: (() -> Unit)?)

/**
 * Picture in picture for the player, as the web UI's: its button, and on
 * Android 12 and later, going in by itself when the user leaves the app
 * while a video plays.
 */
@Composable
private fun PictureInPicture(player: Player?): Pip {
    val activity = LocalActivity.current as? ComponentActivity
    var active by remember { mutableStateOf(activity?.isInPictureInPictureMode == true) }
    val supported = activity?.packageManager?.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) == true
    if (activity == null || !supported || player == null) return Pip(active, null)
    // Back from picture in picture to the player plays on, as the web UI's;
    // closing it stops the activity, which pauses.
    var restoring by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        if (restoring) player.play()
        restoring = false
    }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { restoring = false }
    DisposableEffect(activity) {
        val listener = Consumer<PictureInPictureModeChangedInfo> {
            if (active && !it.isInPictureInPictureMode) restoring = true
            active = it.isInPictureInPictureMode
        }
        activity.addOnPictureInPictureModeChangedListener(listener)
        onDispose { activity.removeOnPictureInPictureModeChangedListener(listener) }
    }
    var size by remember(player) { mutableStateOf(player.videoSize) }
    var playing by remember(player) { mutableStateOf(player.isPlaying) }
    DisposableEffect(player) {
        val listener = object : Player.Listener {
            override fun onVideoSizeChanged(videoSize: VideoSize) {
                size = videoSize
            }

            override fun onIsPlayingChanged(isPlaying: Boolean) {
                playing = isPlaying
            }
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }
    val params = remember(size, playing) { pipParams(size, playing) }
    DisposableEffect(params) {
        activity.setPictureInPictureParams(params)
        onDispose { activity.setPictureInPictureParams(pipParams(VideoSize.UNKNOWN, false)) }
    }
    return Pip(active) { activity.enterPictureInPictureMode(params) }
}

/** The window of picture in picture: the video's shape, within what Android takes, and going in by itself while it plays. */
private fun pipParams(size: VideoSize, playing: Boolean): PictureInPictureParams {
    val builder = PictureInPictureParams.Builder()
    if (size.width > 0 && size.height > 0) {
        val ratio = (size.width * size.pixelWidthHeightRatio / size.height).coerceIn(1f / 2.39f, 2.39f)
        builder.setAspectRatio(Rational((ratio * 1000).toInt(), 1000))
    }
    if (Build.VERSION.SDK_INT >= 31) builder.setAutoEnterEnabled(playing)
    return builder.build()
}

/** A stream to pick in the panel: its name, its details below, and a check when it plays. */
@Composable
private fun Choice(checked: Boolean, label: Pair<String, String>, onClick: () -> Unit) {
    val palette = playerPalette
    Row(
        Modifier
            .then(if (checked) LocalChosen.current else Modifier)
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(16.dp)) {
            if (checked) MavioIcon(R.drawable.ic_check, size = 16.dp, tint = palette.accentBorder)
        }
        Column(Modifier.weight(1f)) {
            Text(label.first, style = theme.type.callout.text, color = if (checked) palette.inkPrimary else palette.inkSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (label.second.isNotEmpty()) {
                Text(
                    label.second,
                    style = theme.type.caption.text,
                    color = palette.inkMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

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

/** How wide the seek bar's thumbnails are. */
private val PREVIEW_WIDTH = 160.dp

/**
 * The seek bar, as the web UI's: the track with gaps where chapters start,
 * inset by half its thumb so that the thumb stays inside the bar at either
 * end, and the thumb, which a touch moves; while it does, the trickplay
 * thumbnail there with the chapter's name and the time above it, kept
 * inside the bar's ends. [onScrub] hears where it is, and null once it
 * lets go; [onSeek] where it let go.
 */
@Composable
private fun SeekBar(positionMs: Long, durationMs: Long, playback: Playback, modifier: Modifier, onScrub: (Long?) -> Unit, onSeek: (Long) -> Unit) {
    val density = LocalDensity.current
    val chapters = playback.source?.chapters.orEmpty()
    val marks = remember(chapters, durationMs) {
        if (durationMs > 0) chapters.map { it.start.toMillis().toFloat() / durationMs } else emptyList()
    }
    val sheets = remember(playback.details) {
        chooseSheets(playback.details?.trickplay.orEmpty(), with(density) { PREVIEW_WIDTH.roundToPx() })
    }
    var scrub by remember { mutableStateOf<Long?>(null) }
    val fraction = if (durationMs > 0) (positionMs.toFloat() / durationMs).coerceIn(0f, 1f) else 0f
    val currentDuration by rememberUpdatedState(durationMs)
    Box(
        modifier
            .fillMaxWidth()
            .height(32.dp)
            .pointerInput(Unit) {
                val inset = THUMB_SIZE.toPx() / 2
                fun at(x: Float) = ((x - inset) / (size.width - 2 * inset).coerceAtLeast(1f)).coerceIn(0f, 1f).let { (it * currentDuration).toLong() }
                awaitEachGesture {
                    val down = awaitFirstDown()
                    if (currentDuration <= 0) return@awaitEachGesture
                    down.consume()
                    var ms = at(down.position.x)
                    scrub = ms
                    onScrub(ms)
                    while (true) {
                        val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                        if (!change.pressed) break
                        change.consume()
                        ms = at(change.position.x)
                        scrub = ms
                        onScrub(ms)
                    }
                    scrub = null
                    onSeek(ms)
                    onScrub(null)
                }
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(Modifier.fillMaxWidth().padding(horizontal = THUMB_SIZE / 2), contentAlignment = Alignment.CenterStart) {
            ChapterTrack(fraction, marks, if (scrub != null) 6.dp else 4.dp, Modifier.fillMaxWidth())
            // The thumb at the position, and the preview above it while dragged.
            Box(
                Modifier
                    .layout { measurable, constraints ->
                        val thumb = measurable.measure(constraints.copy(minWidth = 0, minHeight = 0))
                        layout(constraints.maxWidth, thumb.height) {
                            thumb.place((fraction * constraints.maxWidth - thumb.width / 2f).toInt(), 0)
                        }
                    }
                    .size(THUMB_SIZE)
                    .background(playerPalette.scrubberThumb, CircleShape),
            )
            scrub?.let { ms ->
                Box(
                    Modifier.layout { measurable, constraints ->
                        val preview = measurable.measure(constraints.copy(minWidth = 0, minHeight = 0))
                        val x = (fraction * constraints.maxWidth - preview.width / 2f).toInt()
                            .coerceIn(0, (constraints.maxWidth - preview.width).coerceAtLeast(0))
                        layout(constraints.maxWidth, 0) { preview.place(x, -preview.height - 20.dp.roundToPx()) }
                    },
                ) {
                    SeekPreview(sheets, ms, chapterAt(chapters, ms), clock(ms), PREVIEW_WIDTH, theme.type.footnote.text)
                }
            }
        }
    }
}

/** How wide the seek bar's thumb is. */
private val THUMB_SIZE = 14.dp

/** How far above the bottom bar the subtitles stand while it shows. */
private val SUBTITLE_GAP = 8.dp

/**
 * The subtitle offset, as the web UI's: a tenth of a second earlier or
 * later at a time, and back to none.
 */
@Composable
private fun SubtitleOffset(shift: SubtitleShift) {
    val palette = playerPalette
    var ms by remember { mutableLongStateOf(shift.ms) }
    val set = { to: Long ->
        ms = to
        shift.ms = to
    }
    Text(
        stringResource(R.string.player_subtitle_offset),
        Modifier.padding(start = 10.dp, top = 12.dp, bottom = 6.dp),
        style = theme.type.footnote.text,
        fontWeight = FontWeight.SemiBold,
        color = palette.inkMuted,
    )
    Row(Modifier.padding(horizontal = 10.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        OffsetButton(stringResource(R.string.player_offset_earlier)) { set(ms - 100) }
        Text(
            offsetText(ms),
            Modifier.widthIn(min = 64.dp),
            style = theme.type.callout.text.copy(fontFeatureSettings = "tnum"),
            color = palette.inkPrimary,
            textAlign = TextAlign.Center,
        )
        OffsetButton(stringResource(R.string.player_offset_later)) { set(ms + 100) }
        OffsetButton(stringResource(R.string.player_offset_reset), enabled = ms != 0L) { set(0) }
    }
}

/**
 * The subtitle style's quick choices (docs/clients.md §6.3.36): its size a
 * step smaller or larger and an ASS track's override.
 */
@Composable
private fun SubtitleLookChoices(track: SubtitleTrack?, look: SubtitleAppearance, restyle: (SubtitleAppearance) -> Unit) {
    val palette = playerPalette
    PanelHeading(stringResource(R.string.subtitle_style_title))
    Row(Modifier.padding(horizontal = 10.dp), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        OffsetButton(stringResource(R.string.subtitle_style_smaller), enabled = look.stepped(-1) != look.size) {
            restyle(look.copy(size = look.stepped(-1)))
        }
        Text(
            "${Math.round(look.size * 100)}%",
            Modifier.widthIn(min = 64.dp),
            style = theme.type.callout.text.copy(fontFeatureSettings = "tnum"),
            color = palette.inkPrimary,
            textAlign = TextAlign.Center,
        )
        OffsetButton(stringResource(R.string.subtitle_style_larger), enabled = look.stepped(1) != look.size) {
            restyle(look.copy(size = look.stepped(1)))
        }
    }
    if (track?.format?.lowercase() in setOf("ass", "ssa")) {
        PanelHeading(stringResource(R.string.subtitle_style_ass_override))
        ASS_OVERRIDES.forEach { (override, label) ->
            Choice(look.assOverride == override, stringResource(label) to "") { restyle(look.copy(assOverride = override)) }
        }
    }
}

/**
 * The secondary subtitle's choices (docs/clients.md §6.5): none or a text
 * subtitle other than the one at [primary], picked at once without
 * starting again; a note when that one is bilingual itself.
 */
@Composable
private fun SecondaryChoices(playback: Playback, primary: Int) {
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
    PanelHeading(stringResource(R.string.player_secondary_subtitle))
    if (primaryBilingual(playback.info, primary)) {
        Text(
            stringResource(R.string.player_secondary_bilingual),
            Modifier.padding(start = 10.dp, end = 10.dp, bottom = 6.dp),
            style = theme.type.footnote.text,
            color = playerPalette.inkMuted,
        )
    }
    Choice(playback.secondary < 0, stringResource(R.string.player_secondary_none) to "") { pick(-1) }
    tracks.forEach { t ->
        val stream = playback.source?.subtitles?.firstOrNull { it.index == t.streamIndex }
        val label = translatedBy(
            context, t,
            stream?.let { subtitleLabel(context, it) } ?: (trackName(t.language, t.title, "#${t.streamIndex}") to t.format.uppercase()),
        )
        Choice(t.streamIndex == playback.secondary, label) { pick(t.streamIndex) }
    }
}

/** A heading of the panel's choices, as the subtitle offset's. */
@Composable
private fun PanelHeading(text: String) {
    Text(
        text,
        Modifier.padding(start = 10.dp, top = 12.dp, bottom = 6.dp),
        style = theme.type.footnote.text,
        fontWeight = FontWeight.SemiBold,
        color = playerPalette.inkMuted,
    )
}

/** A button of the subtitle offset, as the speeds'. */
@Composable
private fun OffsetButton(label: String, enabled: Boolean = true, onClick: () -> Unit) {
    val palette = playerPalette
    Text(
        label,
        Modifier
            .alpha(if (enabled) 1f else 0.4f)
            .clip(CircleShape)
            .background(palette.tileSurface)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
        style = theme.type.footnote.text,
        fontWeight = FontWeight.SemiBold,
        color = palette.inkPrimary,
    )
}

/** An offset in milliseconds as "+0.3 s", as the web UI's. */
private fun offsetText(ms: Long): String =
    if (ms == 0L) "0 s" else "${if (ms > 0) "+" else "−"}${"%.1f".format(abs(ms) / 1000.0)} s"

/** How far a double tap seeks. */
private const val SEEK_MS = 10_000L

/** The speed as "1.5×", the speed's chips' and button's label. */
private fun speedText(speed: Float): String = "${if (speed % 1f == 0f) speed.toInt().toString() else "%.2f".format(speed).trimEnd('0').trimEnd('.')}×"

/** The speed button: the speed playing, as "1.5×", in a round button of the player. */
@Composable
private fun SpeedButton(speed: Float, label: String, active: Boolean, onClick: () -> Unit) {
    val palette = playerPalette
    val portrait = LocalConfiguration.current.orientation == Configuration.ORIENTATION_PORTRAIT
    Box(
        Modifier
            .height(if (portrait) 38.dp else 44.dp)
            .widthIn(min = if (portrait) 38.dp else 44.dp)
            .clip(CircleShape)
            .background(if (active) palette.selectedSurface else Color.Transparent)
            .clickable(onClickLabel = label, onClick = onClick)
            .semantics { contentDescription = label }
            .padding(horizontal = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(speedText(speed), style = theme.type.callout.text.copy(fontFeatureSettings = "tnum"), fontWeight = FontWeight.SemiBold, color = palette.inkPrimary, maxLines = 1)
    }
}

/** A round button of the player. */
@Composable
private fun PlayerButton(
    @DrawableRes icon: Int,
    label: String,
    large: Boolean = false,
    enabled: Boolean = true,
    active: Boolean = false,
    onClick: () -> Unit,
) {
    val palette = playerPalette
    val portrait = LocalConfiguration.current.orientation == Configuration.ORIENTATION_PORTRAIT
    Box(
        Modifier
            .size(if (large) 48.dp else if (portrait) 38.dp else 44.dp)
            .clip(CircleShape)
            .background(if (active) palette.selectedSurface else Color.Transparent)
            .clickable(enabled = enabled, onClickLabel = label, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        MavioIcon(icon, size = if (large) 30.dp else if (portrait) 22.dp else 24.dp, tint = palette.inkPrimary, contentDescription = label)
    }
}

/** A button at the side of a phone's player, in dark glass: the lock and the screenshot. */
@Composable
private fun SideButton(@DrawableRes icon: Int, label: String, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val palette = playerPalette
    Box(
        modifier
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .padding(horizontal = 24.dp)
            .size(44.dp)
            .clip(CircleShape)
            .background(palette.glass.copy(alpha = 0.72f))
            .border(1.dp, palette.glassBorder, CircleShape)
            .clickable(onClickLabel = label, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        MavioIcon(icon, size = 22.dp, tint = palette.inkPrimary, contentDescription = label)
    }
}

/** Where playback resumed, as "Resumed from 00:47:12", and Play from Beginning. */
@Composable
private fun Resumed(atMs: Long, modifier: Modifier, onStart: () -> Unit) {
    val palette = playerPalette
    Row(
        modifier
            .height(40.dp)
            .clip(CircleShape)
            .background(palette.glass)
            .border(1.dp, palette.glassBorder, CircleShape)
            .padding(start = 16.dp, end = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(stringResource(R.string.player_resumed_from, hms(atMs)), style = theme.type.footnote.text.copy(fontFeatureSettings = "tnum"), color = palette.inkSecondary)
        Text(
            stringResource(R.string.item_from_start),
            Modifier
                .clip(CircleShape)
                .clickable(onClick = onStart)
                .padding(horizontal = 12.dp, vertical = 8.dp),
            style = theme.type.footnote.text,
            fontWeight = FontWeight.SemiBold,
            color = palette.accentBorder,
        )
    }
}

/** Why the item could not play, and Back. */
@Composable
private fun Failure(message: String, onBack: () -> Unit) {
    val palette = playerPalette
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.7f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.widthIn(max = 448.dp).padding(24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            MavioIcon(R.drawable.ic_error, size = 48.dp, tint = palette.inkSecondary)
            Text(message, style = theme.type.body.text, color = palette.inkPrimary)
            Text(
                stringResource(R.string.player_back),
                Modifier
                    .clip(RoundedCornerShape(10.dp))
                    .background(palette.selectedSurface)
                    .clickable(onClick = onBack)
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                style = theme.type.headline.text,
                color = palette.inkPrimary,
            )
        }
    }
}

/** A time as "1:04:05", or "4:05" under an hour. */
private fun clock(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    val h = s / 3600
    val m = s % 3600 / 60
    val sec = s % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, sec) else "%d:%02d".format(m, sec)
}
