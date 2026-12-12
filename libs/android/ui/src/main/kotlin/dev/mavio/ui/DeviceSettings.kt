package dev.mavio.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.mavio.core.Account
import dev.mavio.core.AppModel
import dev.mavio.core.PlaybackPreferences
import dev.mavio.core.streamLanguages
import dev.mavio.core.ServerRecord
import dev.mavio.core.SignInState
import dev.mavio.core.SubtitleMode
import dev.mavio.design.MavioSpacing
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

// The settings of the account and of this device that a phone, a tablet
// and a television show alike.

/** The user's card: the Mavio account, or the user of the server signed in to. */
@Composable
fun AccountCard(model: AppModel, modifier: Modifier, chevron: Boolean = true) {
    val account = signedInAccount(model)
    val server = signedInServers(model).firstOrNull()
    val name = account?.name ?: server?.userName.orEmpty()
    Row(
        modifier.fillMaxWidth().padding(horizontal = rowPadding, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Avatar(name, size = 44.dp)
        Column(Modifier.weight(1f)) {
            Text(name, style = theme.type.headline.text, maxLines = 1)
            Text(
                if (account != null) stringResource(R.string.auth_mavio_account) else server?.name.orEmpty(),
                style = theme.type.footnote.text,
                color = theme.colors.textSecondary,
                maxLines = 1,
            )
        }
        if (chevron) Chevron()
    }
}

/** The Mavio account signed in, followed. */
@Composable
fun signedInAccount(model: AppModel): Account? {
    val state by model.signInState.collectAsStateWithLifecycle()
    return (state as? SignInState.Account)?.v1
}

/** The servers signed in to, in the user's order, followed. */
@Composable
fun signedInServers(model: AppModel): List<ServerRecord> {
    val servers by model.servers.collectAsStateWithLifecycle()
    val signedIn by model.signedIn.collectAsStateWithLifecycle()
    return servers.filter { it.id in signedIn }
}

/**
 * Playback, as the web UI's: the highest quality streamed to this device,
 * which the player's panel also sets, and whether the next episode plays
 * when one ends; then the account's languages and when subtitles show;
 * then how subtitles look.
 */
@Composable
fun PlaybackSettings(model: AppModel) {
    val prefs = LocalPrefs.current
    val context = LocalContext.current
    // The account's parts, once signed in to a server.
    val signedIn = signedInServers(model).isNotEmpty()
    val languages = languagesItems(model)
    val style = subtitleStyleItems(model)
    SettingsList(stringResource(R.string.settings_playback), stringResource(R.string.settings_playback_message)) {
        item {
            Group {
                ChoiceRow(
                    stringResource(R.string.settings_max_quality),
                    Quality.entries.map { it to (it.label?.let(context::getString) ?: it.key) },
                    prefs.quality,
                ) { prefs.quality = it }
                RowDivider()
                SwitchRow(stringResource(R.string.settings_autoplay_next), prefs.autoplayNext) { prefs.autoplayNext = it }
            }
        }
        if (signedIn) {
            languages()
            style()
        }
    }
}

/** When subtitles show, in the web UI's order. */
private val SUBTITLE_MODES = listOf(
    SubtitleMode.DEFAULT to R.string.settings_subtitle_mode_default,
    SubtitleMode.ALWAYS to R.string.settings_subtitle_mode_always,
    SubtitleMode.FOREIGN to R.string.settings_subtitle_mode_foreign,
    SubtitleMode.SMART to R.string.settings_subtitle_mode_smart,
    SubtitleMode.FORCED to R.string.settings_subtitle_mode_forced,
    SubtitleMode.NEVER to R.string.settings_subtitle_mode_none,
)

/**
 * The user's languages and when subtitles show, as items of a
 * [SettingsList], read from the first server signed in to and saved to
 * each of them.
 */
@Composable
fun languagesItems(model: AppModel): LazyListScope.() -> Unit {
    // The preferences as saved; null while they load.
    var saved by remember { mutableStateOf<Result<PlaybackPreferences>?>(null) }
    LaunchedEffect(Unit) { saved = runCatching { model.client.playbackPreferences() } }
    // The languages to choose from, by their three-letter code, from the first server.
    val server = signedInServers(model).firstOrNull()?.id
    var options by remember { mutableStateOf<List<Pair<String, String>>>(emptyList()) }
    LaunchedEffect(server) { options = server?.let { model.streamLanguages(it) }.orEmpty() }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    // Saves each change at once.
    fun save(next: PlaybackPreferences) {
        val prefs = saved?.getOrNull() ?: return
        if (next == prefs) return
        saved = Result.success(next)
        error = null
        scope.launch {
            try {
                model.client.setPlaybackPreferences(next)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                saved = Result.success(prefs)
                error = e.message ?: e.toString()
            }
        }
    }
    return {
        val prefs = saved?.getOrNull()
        when {
            saved == null -> item { StatusView(stringResource(R.string.state_loading)) }
            prefs == null -> item { StatusView(stringResource(R.string.state_error), icon = R.drawable.ic_error) }
            else -> item {
                Group(
                    title = stringResource(R.string.settings_languages_subtitles),
                    footer = error ?: stringResource(R.string.settings_languages_order_hint),
                ) {
                    MultiChoiceRow(
                        stringResource(R.string.settings_audio_languages),
                        stringResource(R.string.settings_audio_languages_default),
                        options,
                        prefs.audioLanguages,
                    ) { save(prefs.copy(audioLanguages = it)) }
                    RowDivider()
                    MultiChoiceRow(
                        stringResource(R.string.settings_subtitle_languages),
                        stringResource(R.string.settings_subtitle_languages_app),
                        options,
                        prefs.subtitleLanguages,
                    ) { save(prefs.copy(subtitleLanguages = it)) }
                    RowDivider()
                    MultiChoiceRow(
                        stringResource(R.string.settings_secondary_subtitle_languages),
                        stringResource(R.string.settings_secondary_none),
                        options,
                        prefs.secondarySubtitleLanguages,
                    ) { save(prefs.copy(secondarySubtitleLanguages = it)) }
                    RowDivider()
                    ChoiceRow(
                        stringResource(R.string.settings_subtitle_mode),
                        SUBTITLE_MODES.map { (m, label) -> m to stringResource(label) },
                        prefs.subtitleMode,
                    ) { save(prefs.copy(subtitleMode = it)) }
                }
            }
        }
    }
}
