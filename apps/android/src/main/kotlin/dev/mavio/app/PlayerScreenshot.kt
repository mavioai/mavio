package dev.mavio.app

import android.content.ContentValues
import android.content.Context
import android.graphics.Bitmap
import android.os.Build
import android.os.Environment
import android.os.Handler
import android.os.Looper
import android.provider.MediaStore
import android.view.PixelCopy
import android.view.SurfaceView
import android.view.View
import android.view.ViewGroup
import androidx.core.graphics.createBitmap
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

// The player's screenshot (docs/clients.md §6.5): the picture of the
// video's surface, saved in the Pictures folder.

/**
 * Saves the picture the player shows, from the video's surface under
 * [root], in Pictures/Mavio, and says whether it did.
 */
internal suspend fun screenshot(context: Context, root: View): Boolean {
    // The gallery takes the app's pictures without a permission from Android 10.
    if (Build.VERSION.SDK_INT < 29) return false
    val surface = findSurface(root) ?: return false
    if (surface.width <= 0 || surface.height <= 0 || !surface.holder.surface.isValid) return false
    val bitmap = createBitmap(surface.width, surface.height)
    val copied = suspendCancellableCoroutine { done ->
        runCatching {
            PixelCopy.request(surface, bitmap, { done.resume(it == PixelCopy.SUCCESS) }, Handler(Looper.getMainLooper()))
        }.onFailure { done.resume(false) }
    }
    if (!copied) return false
    return withContext(Dispatchers.IO) {
        runCatching {
            val values = ContentValues().apply {
                put(MediaStore.Images.Media.DISPLAY_NAME, "Mavio_${System.currentTimeMillis()}.jpg")
                put(MediaStore.Images.Media.MIME_TYPE, "image/jpeg")
                put(MediaStore.Images.Media.RELATIVE_PATH, "${Environment.DIRECTORY_PICTURES}/Mavio")
                put(MediaStore.Images.Media.IS_PENDING, 1)
            }
            val resolver = context.contentResolver
            val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values) ?: return@runCatching false
            val written = resolver.openOutputStream(uri)?.use { bitmap.compress(Bitmap.CompressFormat.JPEG, 95, it) } == true
            if (written) {
                resolver.update(uri, ContentValues().apply { put(MediaStore.Images.Media.IS_PENDING, 0) }, null, null)
            } else {
                resolver.delete(uri, null, null)
            }
            written
        }.getOrDefault(false).also { bitmap.recycle() }
    }
}

/** The first surface view under [view], the video's. */
private fun findSurface(view: View): SurfaceView? {
    if (view is SurfaceView && view.isShown) return view
    if (view is ViewGroup) {
        for (i in 0 until view.childCount) findSurface(view.getChildAt(i))?.let { return it }
    }
    return null
}
