package dev.mavio.ui

import android.os.Build
import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.mavio.core.AppModel
import dev.mavio.core.LibraryType

/**
 * Whether a server the user is signed in to shows them a JAV library,
 * which the server lists only to those allowed adult content (docs/jav.md §10).
 */
suspend fun showsAdult(model: AppModel): Boolean = model.signedInServers.any { server ->
    runCatching { model.libraries(server.id) }.getOrNull()?.libraries?.any { it.kind == LibraryType.JAV } == true
}

/**
 * Keeps the app's preview out of the recent apps while a server shows adult
 * libraries: from Android 13 the preview alone, before it the window is secure.
 */
@Composable
fun PrivateRecents(model: AppModel) {
    val activity = LocalActivity.current ?: return
    val signedIn by model.signedIn.collectAsStateWithLifecycle()
    LaunchedEffect(signedIn) {
        val adult = showsAdult(model)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            activity.setRecentsScreenshotEnabled(!adult)
        } else if (adult) {
            activity.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        } else {
            activity.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
        }
    }
}
