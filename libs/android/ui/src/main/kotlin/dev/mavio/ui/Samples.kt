package dev.mavio.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import coil3.compose.AsyncImage
import dev.mavio.core.Artwork
import kotlinx.coroutines.launch

/**
 * A JAV work's sample images full screen on black, paged from the one at
 * [start] by swiping or with the remote's left and right; Back closes them
 * (docs/jav.md §13).
 */
@Composable
fun SampleViewer(samples: List<Artwork>, start: Int, onDismiss: () -> Unit) {
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        if (LocalTelevision.current) SoftwareWindow()
        val pager = rememberPagerState(initialPage = start) { samples.size }
        val scope = rememberCoroutineScope()
        val focus = remember { FocusRequester() }
        LaunchedEffect(Unit) { focus.requestFocus() }
        HorizontalPager(
            pager,
            Modifier
                .fillMaxSize()
                .background(Color.Black)
                .focusRequester(focus)
                .onKeyEvent { e ->
                    val step = when (e.key) {
                        Key.DirectionLeft -> -1
                        Key.DirectionRight -> 1
                        else -> return@onKeyEvent false
                    }
                    if (e.type == KeyEventType.KeyDown) scope.launch { pager.animateScrollToPage(pager.currentPage + step) }
                    true
                }
                .focusable(),
        ) { page ->
            Box(Modifier.fillMaxSize()) {
                AsyncImage(
                    model = rememberImageRequest(samples[page].url),
                    contentDescription = stringResource(R.string.item_samples),
                    modifier = Modifier.fillMaxSize(),
                    contentScale = ContentScale.Fit,
                )
            }
        }
    }
}
