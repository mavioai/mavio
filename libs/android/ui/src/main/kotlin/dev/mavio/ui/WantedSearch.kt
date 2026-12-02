package dev.mavio.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import dev.mavio.core.AppModel
import dev.mavio.core.Details
import dev.mavio.core.itemRights
import dev.mavio.core.searchWanted
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/**
 * The search the details of a movie, episode or JAV work the library has no file
 * for offer an administrator when it is monitored, as the web UI's.
 */
class WantedSearch(
    /** Whether the details offer the search. */
    val offered: Boolean,
    /** Whether a search is queued and not yet done, two minutes at most. */
    val searching: Boolean,
    /** Why the last search could not be queued. */
    val error: String?,
    /** Queues a search, unless one is [searching]. */
    val search: () -> Unit,
)

/**
 * The search [details] offer, kept while the details load again; call it
 * outside lazy lists, so that a search goes on while its button scrolls
 * away.
 */
@Composable
fun rememberWantedSearch(model: AppModel, details: Details): WantedSearch {
    val card = details.card
    val wanted = details.missing && details.monitored && !details.offline
    var admin by remember(card.serverId) { mutableStateOf(false) }
    LaunchedEffect(card.serverId, wanted) {
        if (!wanted) return@LaunchedEffect
        try {
            admin = model.itemRights(card.serverId).admin
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // Without the rights the search is not offered.
        }
    }
    var searching by remember(card.serverId, card.itemId) { mutableStateOf(false) }
    var error by remember(card.serverId, card.itemId) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    return WantedSearch(wanted && admin, searching, error) {
        if (!searching) {
            searching = true
            error = null
            scope.launch {
                try {
                    model.searchWanted(card.serverId, card.itemId, details.series?.itemId ?: card.itemId)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = e.message ?: e.toString()
                } finally {
                    searching = false
                }
            }
        }
    }
}
