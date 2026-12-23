package dev.mavio.app.tv

import android.app.Application
import android.content.pm.ApplicationInfo
import android.system.Os
import dev.mavio.core.AppModel
import dev.mavio.ui.Assistant
import dev.mavio.ui.Prefs
import dev.mavio.ui.installImages
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/** The app, which owns the core for as long as its process lives. */
class MavioApplication : Application() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val modelDeferred = CompletableDeferred<AppModel>()

    /** The app's state over the core once initialized on a background thread. */
    @Volatile
    var modelOrNull: AppModel? = null
        private set

    /** The assistant over the app once [modelOrNull] is ready. */
    @Volatile
    var assistantOrNull: Assistant? = null
        private set

    /** This device's settings. */
    val prefs by lazy { Prefs(this) }

    /** Suspends until the Rust core and [AppModel] have finished initializing. */
    suspend fun awaitModel(): AppModel = modelDeferred.await()

    override fun onCreate() {
        super.onCreate()
        installImages(this)
        // A debug build trusts the certificate authority of a development
        // mavio.dev, put in the app's files.
        val ca = filesDir.resolve("dev-ca.pem")
        if (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0 && ca.exists()) {
            Os.setenv("MAVIO_EXTRA_CA_CERTS", ca.path, true)
        }
        // Load libmavio.so and initialize AppModel off the main thread so
        // MainActivity can draw its LaunchCurtain on the very first frame.
        scope.launch {
            val m = AppModel(this@MavioApplication, "Mavio for Android TV")
            val a = Assistant(m, this@MavioApplication)
            assistantOrNull = a
            modelOrNull = m
            modelDeferred.complete(m)
        }
    }
}
