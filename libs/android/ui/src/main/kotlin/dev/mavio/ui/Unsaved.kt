package dev.mavio.ui

import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalOnBackPressedDispatcherOwner
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.SheetState
import androidx.compose.material3.SheetValue
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.res.stringResource

/**
 * A form or an editing dialog whose changes may not be saved, as the web
 * UI's (docs/clients.md §4.1): leaving it while [changed] asks first, Cancel
 * staying and Discard leaving. A save leaves without asking, as it leaves
 * by the app's navigation directly rather than through [ask].
 */
@Stable
class UnsavedGuard internal constructor() {
    /** Whether the form has changes not saved. */
    var changed by mutableStateOf(false)
        internal set

    /** What leaves once the user discards the changes, while asking. */
    internal var asking by mutableStateOf<(() -> Unit)?>(null)

    /** Runs [leave] at once while nothing is changed, else after asking. */
    fun ask(leave: () -> Unit) {
        if (changed) asking = leave else leave()
    }

    /** Whether leaving with [leave] may go on now; else it asks, leaving with [leave] on Discard. */
    fun allows(leave: () -> Unit): Boolean {
        if (!changed) return true
        asking = leave
        return false
    }
}

/**
 * The forms of the pages shown, which the app's own ways of leaving a page
 * (its Back button, its tabs, its sidebar) go through, asking while one of
 * them has changes not saved.
 */
@Stable
class UnsavedForms {
    private val guards = mutableStateListOf<UnsavedGuard>()

    internal fun add(guard: UnsavedGuard) {
        guards += guard
    }

    internal fun remove(guard: UnsavedGuard) {
        guards -= guard
    }

    /** Runs [leave] at once while no form shown has changes, else after asking. */
    fun leave(leave: () -> Unit) {
        guards.lastOrNull { it.changed }?.ask(leave) ?: leave()
    }
}

/** The forms of the pages shown, where the app provides them. */
val LocalUnsavedForms = staticCompositionLocalOf<UnsavedForms?> { null }

/**
 * Guards a form while [changed]. A page's guard ([page]) asks before Back
 * leaves it and before the app's own ways of leaving it ([UnsavedForms]);
 * a dialog's or a sheet's leaves those to its dismissing, through [UnsavedGuard.ask]
 * or [rememberUnsavedSheetState].
 */
@Composable
fun rememberUnsavedGuard(changed: Boolean, page: Boolean = true): UnsavedGuard {
    val guard = remember { UnsavedGuard() }
    SideEffect { guard.changed = changed }
    if (page) {
        val forms = LocalUnsavedForms.current
        DisposableEffect(forms, guard) {
            forms?.add(guard)
            onDispose { forms?.remove(guard) }
        }
        // Discarding lets Back through to what it would have done.
        var passing by remember { mutableStateOf(false) }
        BackHandler(changed && !passing) { guard.asking = { passing = true } }
        if (passing) {
            val dispatcher = LocalOnBackPressedDispatcherOwner.current?.onBackPressedDispatcher
            LaunchedEffect(Unit) {
                dispatcher?.onBackPressed()
                passing = false
            }
        }
    }
    guard.asking?.let { leave ->
        ConfirmDialog(
            stringResource(R.string.unsaved_title),
            stringResource(R.string.unsaved_message),
            stringResource(R.string.unsaved_discard),
            onConfirm = leave,
            onDismiss = { guard.asking = null },
        )
    }
    return guard
}

/**
 * The state of a sheet of a form guarded by [guard]: dragging it away,
 * tapping outside it or Back asks while it has changes, and Discard
 * leaves with [onDismiss].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun rememberUnsavedSheetState(guard: UnsavedGuard, onDismiss: () -> Unit, skipPartiallyExpanded: Boolean = true): SheetState {
    val dismiss by rememberUpdatedState(onDismiss)
    // Kept, as the state is remembered by it.
    val confirm = remember(guard) { { value: SheetValue -> value != SheetValue.Hidden || guard.allows { dismiss() } } }
    return rememberModalBottomSheetState(skipPartiallyExpanded = skipPartiallyExpanded, confirmValueChange = confirm)
}
