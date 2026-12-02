package dev.mavio.admin

import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.mavio.core.AppModel
import dev.mavio.core.call
import dev.mavio.design.MavioSpacing
import dev.mavio.ui.Group
import dev.mavio.ui.LocalTelevision
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.Pressable
import dev.mavio.ui.R
import dev.mavio.ui.RowDivider
import dev.mavio.ui.RowLabel
import dev.mavio.ui.SettingsList
import dev.mavio.ui.StatusView
import dev.mavio.ui.SwitchRow
import dev.mavio.ui.rowPadding
import dev.mavio.ui.theme
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import mavio.jav.v1.Jav.AdultPlacement
import mavio.jav.v1.Jav.GetStateResponse
import mavio.jav.v1.Jav.SetAdultPlacementResponse
import mavio.jav.v1.Jav.SetDeviceHiddenResponse
import mavio.jav.v1.getStateRequest
import mavio.jav.v1.setAdultPlacementRequest
import mavio.jav.v1.setDeviceHiddenRequest
import mavio.user.v1.UserOuterClass.GetCurrentUserResponse
import mavio.user.v1.getCurrentUserRequest

/** JAV's state on a server for its user and this device (docs/jav.md §10.3). */
suspend fun javState(model: AppModel, serverId: String): GetStateResponse =
    model.client.call(serverId, Procedure.jav("GetState"), getStateRequest {}, GetStateResponse::parseFrom)

/** Whether a server's Adult Content section shows: it has JAV and allows its user adult content. */
suspend fun adultSettingsShown(model: AppModel, serverId: String): Boolean = javState(model, serverId).let { it.available && it.allowed }

/**
 * Hides or shows adult content on a device: this one without [sessionId].
 * The device's own user or an administrator hides it; only an
 * administrator shows it again.
 */
suspend fun setDeviceHidesAdult(model: AppModel, serverId: String, hidden: Boolean, sessionId: String? = null) {
    val request = setDeviceHiddenRequest {
        this.hidden = hidden
        if (sessionId != null) this.sessionId = sessionId
    }
    model.client.call(serverId, Procedure.jav("SetDeviceHidden"), request, SetDeviceHiddenResponse::parseFrom)
}

/** The placements of adult content in the order offered, with their labels and what they mean. */
private val PLACEMENTS: List<Triple<AdultPlacement, Int, Int?>> = listOf(
    Triple(AdultPlacement.ADULT_PLACEMENT_HIDDEN, R.string.settings_adult_hidden, null),
    Triple(AdultPlacement.ADULT_PLACEMENT_UNSPECIFIED, R.string.settings_adult_separate, R.string.settings_adult_separate_detail),
    Triple(AdultPlacement.ADULT_PLACEMENT_MIXED, R.string.settings_adult_mixed, R.string.settings_adult_mixed_detail),
)

/**
 * Adult Content (docs/clients.md §6.3.35): where adult content appears for
 * the user on the server, saved as chosen, and Hide on This Device, which a
 * user who does not administer the server only turns on. While the device
 * hides adult content the placement shows but is not chosen. Either change
 * reloads what the app shows of the server.
 */
@Composable
internal fun AdultPage(model: AppModel, serverId: String) {
    var state by remember { mutableStateOf<GetStateResponse?>(null) }
    var admin by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    suspend fun load() = coroutineScope {
        launch {
            runCatching {
                model.client.call(serverId, Procedure.users("GetCurrentUser"), getCurrentUserRequest {}, GetCurrentUserResponse::parseFrom)
            }.onSuccess { admin = it.user.admin }
        }
        try {
            state = javState(model, serverId)
            failure = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = e.reason
        }
    }
    LaunchedEffect(serverId) { load() }
    // Saves a change, then shows the state again and reloads what the app
    // shows of the server, as the server's LibraryChanged does.
    fun change(save: suspend () -> Unit) {
        busy = true
        scope.launch {
            try {
                save()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failure = e.reason
            }
            load()
            model.bump(serverId)
            busy = false
        }
    }
    SettingsList(stringResource(R.string.settings_adult), refresh = { load() }) {
        val s = state
        when {
            s == null && failure == null -> item { StatusView(stringResource(R.string.state_loading)) }
            s == null -> item { StatusView(failure.orEmpty(), icon = R.drawable.ic_error) }
            else -> {
                val hidden = s.deviceHidden
                item {
                    Group(
                        stringResource(R.string.settings_adult_placement),
                        stringResource(if (hidden) R.string.settings_adult_hidden_on_device else R.string.settings_adult_message),
                    ) {
                        PLACEMENTS.forEachIndexed { i, (placement, label, detail) ->
                            if (i > 0) RowDivider()
                            PlacementRow(label, detail, s.placement == placement, enabled = !hidden && !busy) {
                                if (s.placement != placement) {
                                    change {
                                        model.client.call(
                                            serverId,
                                            Procedure.jav("SetAdultPlacement"),
                                            setAdultPlacementRequest { this.placement = placement },
                                            SetAdultPlacementResponse::parseFrom,
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
                item {
                    Group(footer = failure) {
                        SwitchRow(
                            stringResource(R.string.settings_hide_adult_on_device),
                            hidden,
                            stringResource(if (admin) R.string.settings_hide_adult_on_device_admin_detail else R.string.settings_hide_adult_on_device_detail),
                            // Only an administrator turns it off.
                            enabled = !busy && (admin || !hidden),
                        ) { on -> change { setDeviceHidesAdult(model, serverId, on) } }
                    }
                }
            }
        }
    }
}

/** A placement to choose, checked while chosen; dimmed and not chosen while not [enabled]. */
@Composable
private fun PlacementRow(@StringRes label: Int, @StringRes detail: Int?, chosen: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val tv = LocalTelevision.current
    @Composable
    fun Content() {
        Row(
            Modifier.fillMaxWidth().heightIn(min = if (tv) 72.dp else 52.dp).padding(horizontal = rowPadding, vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RowLabel(stringResource(label), detail?.let { stringResource(it) }, Modifier.weight(1f), dimmed = !enabled)
            if (chosen) MavioIcon(R.drawable.ic_check, size = 18.dp, tint = if (enabled) theme.colors.accentText else theme.colors.textTertiary)
        }
    }
    if (enabled) Pressable(onClick, Modifier.fillMaxWidth()) { Content() } else Box(Modifier.fillMaxWidth()) { Content() }
}
