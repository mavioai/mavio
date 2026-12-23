package dev.mavio.app.tv

import android.Manifest
import android.app.SearchManager
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.lifecycle.Lifecycle
import dev.mavio.core.AppModel
import dev.mavio.design.TvLayout
import dev.mavio.design.TvTypography
import dev.mavio.ui.LaunchCurtain
import dev.mavio.ui.LocalAssistant
import dev.mavio.ui.LocalPrefs
import dev.mavio.ui.MavioTheme
import dev.mavio.ui.PrivateRecents
import dev.mavio.ui.TvCanvas
import dev.mavio.ui.installLaunchCurtain
import kotlinx.coroutines.CompletableDeferred

/** The app's only activity. */
class MainActivity : ComponentActivity() {
    private val app get() = application as MavioApplication
    private val loadedModel = mutableStateOf<AppModel?>(null)

    // The microphone, asked for as the assistant first listens.
    private var microphoneAnswer: CompletableDeferred<Boolean>? = null
    private val microphone = registerForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        microphoneAnswer?.complete(granted)
        microphoneAnswer = null
    }

    // What the system's voice search asked the assistant, until the app shows.
    private var pendingAsk: String? = null

    // A Xiaomi remote's microphone key starts a conversation only once the
    // TV's own assistant, which the system calls on the same key, has had
    // the time to show; it does not if the app lost focus meanwhile.
    private val main = Handler(Looper.getMainLooper())
    private val microphoneTap = Runnable {
        val assistant = app.assistantOrNull ?: return@Runnable
        if (hasWindowFocus() && assistant.server != null && !assistant.listening) assistant.tap()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        // The television's system shows no launch screen with animations
        // off, so the app draws its own (docs/clients.md §4.3) immediately
        // on Frame 1 while AppModel initializes off the main thread.
        val ready = installLaunchCurtain(
            loadModel = { app.awaitModel() },
            onModelReady = { m ->
                app.assistantOrNull?.askPermission = {
                    microphoneAnswer?.cancel()
                    CompletableDeferred<Boolean>().also {
                        microphoneAnswer = it
                        microphone.launch(Manifest.permission.RECORD_AUDIO)
                    }.await()
                }
                loadedModel.value = m
                if (lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) {
                    m.start()
                    m.refreshHome()
                }
                if (lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) {
                    deliverPendingAsk()
                }
            },
        )
        super.onCreate(savedInstanceState)
        if (savedInstanceState == null) searched(intent)
        setContent {
            // A television starts dark, as it is watched in dim rooms (docs/tv.md §1).
            MavioTheme(dark = true, layout = TvLayout, type = TvTypography) {
                Box {
                    val m = loadedModel.value
                    val assistant = app.assistantOrNull
                    if (m != null && assistant != null) {
                        TvCanvas {
                            CompositionLocalProvider(LocalPrefs provides app.prefs, LocalAssistant provides assistant) {
                                PrivateRecents(m)
                                Root(m)
                            }
                        }
                    }
                    LaunchCurtain(ready.value, dev.mavio.ui.theme.colors.tvBackground)
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        searched(intent)
    }

    /** Hands the assistant what the system's voice search heard. */
    private fun searched(intent: Intent) {
        if (intent.action != MEDIA_PLAY_FROM_SEARCH && intent.action != SEARCH_ACTION) return
        intent.getStringExtra(SearchManager.QUERY)?.takeIf { it.isNotBlank() }?.let { pendingAsk = it }
    }

    private fun deliverPendingAsk() {
        val assistant = app.assistantOrNull ?: return
        val q = pendingAsk ?: return
        pendingAsk = null
        assistant.request(q)
    }

    override fun onStart() {
        super.onStart()
        app.modelOrNull?.let { m ->
            m.start()
            m.refreshHome()
        }
    }

    override fun onResume() {
        super.onResume()
        deliverPendingAsk()
    }

    override fun onStop() {
        super.onStop()
        app.modelOrNull?.stop()
        // A conversation ends as the app leaves the screen.
        main.removeCallbacks(microphoneTap)
        app.assistantOrNull?.let { if (it.open) it.close() }
    }

    /**
     * Another window over the app, as the TV's own assistant, takes the
     * microphone: a conversation listening ends rather than hear nothing,
     * unless the window asks for the microphone itself.
     */
    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) return
        main.removeCallbacks(microphoneTap)
        val assistant = app.assistantOrNull ?: return
        if (microphoneAnswer == null && assistant.listening) assistant.close()
    }

    /** The remote's search and assistant keys, which the system lets the app have, press the assistant: held, it talks while held. */
    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        val assistant = app.assistantOrNull
        if (isMicrophoneKey(event) && assistant?.server != null) {
            // Its up comes at once, canceled, while the key is still held:
            // a conversation starts, which hears the remote while it is held.
            if (event.repeatCount == 0 && !assistant.listening) {
                main.removeCallbacks(microphoneTap)
                main.postDelayed(microphoneTap, MICROPHONE_KEY_DELAY_MS)
            }
            return true
        }
        if (keyCode !in TALK_KEYS || assistant?.server == null) return super.onKeyDown(keyCode, event)
        if (event.repeatCount == 0) assistant.press()
        return true
    }

    override fun onKeyUp(keyCode: Int, event: KeyEvent): Boolean {
        val assistant = app.assistantOrNull
        if (isMicrophoneKey(event) && assistant?.server != null) return true
        if (keyCode !in TALK_KEYS || assistant?.server == null) return super.onKeyUp(keyCode, event)
        assistant.release()
        return true
    }
}

/** The remote's keys that talk to the assistant. */
private val TALK_KEYS = setOf(KeyEvent.KEYCODE_SEARCH, KeyEvent.KEYCODE_VOICE_ASSIST, KeyEvent.KEYCODE_ASSIST)

/**
 * Whether the key is a remote's microphone key the system leaves unmapped,
 * as a Xiaomi remote's, whose microphone gives audio only while it is held.
 */
private fun isMicrophoneKey(event: KeyEvent): Boolean =
    event.keyCode == KeyEvent.KEYCODE_UNKNOWN && event.scanCode == XIAOMI_MICROPHONE_SCAN_CODE && event.device?.vendorId == XIAOMI_VENDOR

private const val XIAOMI_VENDOR = 0x2717
private const val XIAOMI_MICROPHONE_SCAN_CODE = 63

/** How long a Xiaomi remote's microphone key waits for the TV's own assistant to show, in milliseconds. */
private const val MICROPHONE_KEY_DELAY_MS = 500L

/** The action of a voice search for something to play. */
private const val MEDIA_PLAY_FROM_SEARCH = "android.media.action.MEDIA_PLAY_FROM_SEARCH"

/** The action of a voice search in the app. */
private const val SEARCH_ACTION = "com.google.android.gms.actions.SEARCH_ACTION"
