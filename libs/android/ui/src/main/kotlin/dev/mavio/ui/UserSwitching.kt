package dev.mavio.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.mavio.core.Account
import dev.mavio.core.AppModel
import dev.mavio.core.HomeSwitchException
import dev.mavio.core.ServerRecord
import dev.mavio.core.SwitchableUser
import dev.mavio.design.MavioSpacing
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * Switching the user signed in, as the web UI's user menu and settings do
 * (docs/accounts.md §3.6, §4.4): to another user of the standalone server
 * signed in to, or to another member of the Mavio account's Home. It holds
 * whom to switch to, loaded by [load], the one asking for its PIN, or its
 * password once mavio.dev asks for it, and what went wrong.
 */
@Stable
class UserSwitching(private val model: AppModel, private val scope: CoroutineScope) {
    /** The standalone server signed in to, whose users switch; null with a Mavio account. */
    var server by mutableStateOf<ServerRecord?>(null)

    /** The Mavio account signed in, whose Home's members switch. */
    var account by mutableStateOf<Account?>(null)

    /** Whom to switch to, the current one among them; shown when there are two or more. */
    var users by mutableStateOf<List<SwitchableUser>>(emptyList())
        private set

    /** The user whose PIN, or password, is asked for. */
    var asking by mutableStateOf<SwitchableUser?>(null)
        private set

    /** Whether the password of [asking] is asked for, as mavio.dev asked after too many wrong PINs. */
    var password by mutableStateOf(false)
        private set

    /** Whether a switch is under way. */
    var busy by mutableStateOf(false)
        private set

    /** Why the last switch failed. */
    var error by mutableStateOf<Throwable?>(null)
        private set

    /** Loads whom to switch to. */
    suspend fun load() {
        val account = account
        val server = server
        users = runCatching {
            when {
                account != null -> model.client.homeMembers()
                server != null -> model.client.switchableUsers(server.id)
                else -> emptyList()
            }
        }.getOrNull().orEmpty()
    }

    /** Switches to [user], asking for its PIN first when it has one; [done] runs once switched. */
    fun choose(user: SwitchableUser, done: () -> Unit) {
        if (user.current || busy) return
        if (user.hasPin) {
            asking = user
            password = false
            error = null
        } else {
            switchTo(user, null, null, done)
        }
    }

    /** Stops asking for a PIN or password. */
    fun cancel() {
        asking = null
        password = false
        error = null
    }

    /** Switches to [user] with its [pin] or [secret]; [done] runs once switched. */
    fun switchTo(user: SwitchableUser, pin: String?, secret: String?, done: () -> Unit) {
        val account = account
        val server = server
        if (account == null && server == null) return
        busy = true
        error = null
        scope.launch {
            try {
                if (account != null) {
                    model.switchHomeMember(user.id, pin, secret)
                } else if (server != null) {
                    model.switchUser(server.id, user.id, pin)
                }
                asking = null
                password = false
                done()
            } catch (e: CancellationException) {
                throw e
            } catch (e: HomeSwitchException.PasswordRequired) {
                // After too many wrong PINs, mavio.dev asks for the password.
                asking = user
                password = true
            } catch (e: Exception) {
                error = e
            }
            busy = false
        }
    }
}

/** [UserSwitching] for the standalone server signed in to, or the Mavio account's Home, followed. */
@Composable
fun rememberUserSwitching(model: AppModel): UserSwitching {
    val scope = rememberCoroutineScope()
    val switching = remember(model) { UserSwitching(model, scope) }
    val account = signedInAccount(model)
    switching.account = account
    switching.server = signedInServers(model).firstOrNull()?.takeIf { account == null }
    return switching
}

/** What went wrong switching, as the web UI tells it: a wrong PIN, a wait, or the failure. */
@Composable
fun UserSwitching.failure(): String? = when (val e = error) {
    null -> null
    is HomeSwitchException.WrongPin -> stringResource(R.string.auth_wrong_pin)
    is HomeSwitchException.Wait -> stringResource(R.string.auth_too_many_pins)
    is HomeSwitchException.Unreachable -> stringResource(R.string.auth_unreachable)
    is HomeSwitchException.Failed -> e.reason
    else -> e.message ?: e.toString()
}

/**
 * Asks for the password of the member of the Home being switched to, once
 * mavio.dev asks for it after too many wrong PINs, as the web UI's: the
 * member's avatar, why, the field, and Cancel and Switch User.
 */
@Composable
fun SwitchPassword(switching: UserSwitching, done: () -> Unit, modifier: Modifier = Modifier) {
    val user = switching.asking ?: return
    var secret by remember(user.id) { mutableStateOf("") }
    val tv = LocalTelevision.current
    Column(
        modifier,
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
    ) {
        Avatar(user.name, size = if (tv) 80.dp else 56.dp)
        Text(stringResource(R.string.auth_enter_password, user.name), style = theme.type.title3.text, textAlign = TextAlign.Center)
        Text(
            stringResource(R.string.auth_too_many_pins_password),
            style = theme.type.footnote.text,
            color = theme.colors.textSecondary,
            textAlign = TextAlign.Center,
        )
        SettingsField(secret, { secret = it }, null, Modifier.fillMaxWidth(), keyboard = KeyboardType.Password, secret = true)
        switching.failure()?.let { Text(it, style = theme.type.footnote.text, color = theme.colors.danger, textAlign = TextAlign.Center) }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s12)) {
            SettingsButton(
                stringResource(R.string.action_cancel),
                {
                    switching.cancel()
                    done()
                },
                Modifier.weight(1f),
                kind = ButtonKind.Secondary,
            )
            SettingsButton(
                stringResource(R.string.auth_switch_user),
                { switching.switchTo(user, null, secret, done) },
                Modifier.weight(1f),
                enabled = !switching.busy && secret.isNotEmpty(),
            )
        }
    }
}
