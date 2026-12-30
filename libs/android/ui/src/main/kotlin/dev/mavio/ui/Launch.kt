package dev.mavio.ui

import android.content.Context
import android.view.animation.AccelerateInterpolator
import androidx.activity.ComponentActivity
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.EaseIn
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import androidx.core.splashscreen.SplashScreen.Companion.installSplashScreen
import androidx.lifecycle.lifecycleScope
import coil3.SingletonImageLoader
import dev.mavio.core.AppModel
import dev.mavio.core.CardKind
import dev.mavio.core.Row
import dev.mavio.core.RowContent
import dev.mavio.core.RowKind
import dev.mavio.design.MavioDuration
import kotlin.time.Duration
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/** The kinds of item Home's hero shows, gating Music Videos on [supportsMusicSpace]. */
fun heroKinds(supportsMusicSpace: Boolean = false): Set<CardKind> =
    if (supportsMusicSpace) setOf(CardKind.MOVIE, CardKind.SERIES, CardKind.VIDEO)
    else setOf(CardKind.MOVIE, CardKind.SERIES, CardKind.VIDEO, CardKind.MUSIC_VIDEO)

/** Default hero kinds until Android ships its dedicated Music Space UI. */
val heroKinds = heroKinds(supportsMusicSpace = false)

/**
 * Keeps the system's launch screen, the mark, until Home can be drawn
 * whole — its rows and the first screen's images — or for at most [limit],
 * then grows the mark as it fades into Home, so that no placeholder flashes
 * by (docs/clients.md §4.2). Called before the activity's `super.onCreate`.
 */
fun ComponentActivity.installLaunch(model: AppModel, limit: Duration = 2.seconds) {
    val splash = installSplashScreen()
    var ready = false
    splash.setKeepOnScreenCondition { !ready }
    lifecycleScope.launch {
        awaitHome(this@installLaunch, model, limit)
        ready = true
    }
    splash.setOnExitAnimationListener { screen ->
        val duration = MavioDuration.slow.toLong()
        // The icon's view is missing where the system drew the launch screen
        // without one, as when the app opens from a notification.
        runCatching { screen.iconView }.getOrNull()?.animate()
            ?.scaleX(1.6f)?.scaleY(1.6f)
            ?.setDuration(duration)?.setInterpolator(AccelerateInterpolator())
            ?.start()
        screen.view.animate()
            .alpha(0f)
            .setDuration(duration).setInterpolator(AccelerateInterpolator())
            .withEndAction { screen.remove() }
            .start()
    }
}

/**
 * The launch screen drawn by the app, for a television, whose system skips
 * its own where animations are off, as many do, and would show the home
 * screen until the app's first frame: the activity draws at once, under
 * [LaunchCurtain] while the returned state is false, until Home can be
 * drawn whole or for at most [limit]. Called before the activity's
 * `super.onCreate`.
 */
fun ComponentActivity.installLaunchCurtain(model: AppModel, limit: Duration = 2.seconds): State<Boolean> =
    installLaunchCurtain({ model }, limit)

/**
 * Overload of [installLaunchCurtain] that lets the caller initialize [AppModel]
 * asynchronously off the main thread while [LaunchCurtain] is already visible.
 */
fun ComponentActivity.installLaunchCurtain(
    loadModel: suspend () -> AppModel,
    limit: Duration = 2.seconds,
    onModelReady: (AppModel) -> Unit = {},
): State<Boolean> {
    val ready = mutableStateOf(false)
    // For the theme after the launch screen's, and to drop at once the
    // system's launch screen where it does show one: the curtain draws the
    // same mark in the same place.
    installSplashScreen().setOnExitAnimationListener { it.remove() }
    lifecycleScope.launch {
        val model = loadModel()
        onModelReady(model)
        awaitHome(this@installLaunchCurtain, model, limit)
        ready.value = true
    }
    return ready
}

/**
 * The mark on [background] where the system's launch screen draws it, over
 * the app until [ready], then growing as it fades, as on the iPhone
 * (docs/clients.md §4.2).
 */
@Composable
fun LaunchCurtain(ready: Boolean, background: Color) {
    var gone by remember { mutableStateOf(false) }
    if (gone) return
    val leaving = remember { Animatable(0f) }
    LaunchedEffect(ready) {
        if (!ready) return@LaunchedEffect
        leaving.animateTo(1f, tween(MavioDuration.slow.toInt(), easing = EaseIn))
        gone = true
    }
    Box(
        Modifier.fillMaxSize().graphicsLayer { alpha = 1f - leaving.value }.background(background),
        contentAlignment = Alignment.Center,
    ) {
        Image(
            painterResource(R.drawable.ic_launcher_foreground),
            contentDescription = null,
            // The system's launch screen draws an icon without a background at 288 dp.
            Modifier.size(288.dp).graphicsLayer {
                val scale = 1f + 0.6f * leaving.value
                scaleX = scale
                scaleY = scale
            },
        )
    }
}

/**
 * Waits until Home's rows have their servers' answers and the first
 * screen's images are on hand, or [limit] passes, whichever comes first.
 * Signed out, the sign-in needs nothing.
 */
private suspend fun awaitHome(context: Context, model: AppModel, limit: Duration) {
    if (model.signedIn.value.isEmpty()) return
    withTimeoutOrNull(limit) {
        val rows = model.home.first { rows -> rows.isNotEmpty() && rows.none { it.content is RowContent.Loading } }
        val loader = SingletonImageLoader.get(context)
        coroutineScope {
            for (url in firstImages(rows)) launch { loader.execute(imageRequest(context, url)) }
        }
    }
}

/**
 * The images Home's first screen shows: the hero's backdrop and logo, and
 * the artwork of the first rows' first cards.
 */
private fun firstImages(rows: List<Row>): List<String> {
    val urls = mutableListOf<String>()
    val hero = rows.asSequence()
        .filter { it.kind != RowKind.CONTINUE_WATCHING }
        .flatMap { (it.content as? RowContent.Items)?.v1.orEmpty() }
        .firstOrNull { it.kind in heroKinds && it.backdrop != null }
    if (hero != null) urls += listOfNotNull(hero.backdrop?.url, hero.logo?.url)
    for (row in rows.take(2)) {
        when (val content = row.content) {
            is RowContent.Items -> for (card in content.v1.take(6)) {
                val thumb = row.kind == RowKind.CONTINUE_WATCHING || shapeOf(card.kind) == CardShape.Thumb
                val art = if (thumb) card.thumb ?: card.poster else card.poster ?: card.thumb
                art?.url?.let { urls += it }
            }
            is RowContent.Titles -> urls += content.v1.take(6).mapNotNull { it.posterUrl }
            else -> {}
        }
    }
    return urls
}
