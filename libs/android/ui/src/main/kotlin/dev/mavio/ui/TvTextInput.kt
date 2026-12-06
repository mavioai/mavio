package dev.mavio.ui

import android.view.InputDevice
import android.view.KeyEvent
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.text.BasicSecureTextField
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.input.KeyboardActionHandler
import androidx.compose.foundation.text.input.TextFieldDecorator
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.TextObfuscationMode
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import kotlinx.coroutines.launch

/**
 * A text field of the television that the system's input method types
 * into, as its own keyboards type into [state] too (docs/tv.md §4): focus
 * alone leaves the input method closed, and OK (the D-pad's centre, or a
 * remote's Enter) opens it; the D-pad moves focus out of it as from any
 * element. Back while the input method shows closes it, leaving focus on
 * the field. Its action, [imeAction], closes the input method and runs
 * [onAction]; a field of several lines has none, its Enter starting a line.
 */
@Composable
fun TvTextInput(
    state: TextFieldState,
    textStyle: TextStyle,
    modifier: Modifier = Modifier,
    kind: FieldKind = FieldKind.Text,
    imeAction: ImeAction = ImeAction.Done,
    interactionSource: MutableInteractionSource? = null,
    onAction: () -> Unit = {},
    decorator: TextFieldDecorator? = null,
) {
    val keyboard = LocalSoftwareKeyboardController.current
    val focusManager = LocalFocusManager.current
    val scope = rememberCoroutineScope()
    // Whether OK asked for the input method since the field took focus: the
    // field's input session starts only then, which opens the input method.
    var opened by remember { mutableStateOf(false) }
    val open = {
        if (!opened) opened = true
        // Once the session runs, as after back closed the input method.
        scope.launch {
            withFrameNanos {}
            keyboard?.show()
        }
        Unit
    }
    val keys = modifier
        .onFocusChanged { if (!it.isFocused) opened = false }
        .onPreviewKeyEvent { e ->
            // The input method's own keys, sent to the field, are its to type.
            val native = e.nativeKeyEvent
            if ((native.flags and KeyEvent.FLAG_SOFT_KEYBOARD) != 0) return@onPreviewKeyEvent false
            val device = native.device
            val direction = when (e.key) {
                Key.DirectionUp -> FocusDirection.Up
                Key.DirectionDown -> FocusDirection.Down
                Key.DirectionLeft -> FocusDirection.Left
                Key.DirectionRight -> FocusDirection.Right
                else -> null
            }
            when {
                direction != null -> e.type == KeyEventType.KeyDown && focusManager.moveFocus(direction)
                e.key == Key.DirectionCenter ||
                    // A computer's keyboard's Enter is the field's action, a remote's is OK.
                    ((e.key == Key.Enter || e.key == Key.NumPadEnter) && device?.keyboardType != InputDevice.KEYBOARD_TYPE_ALPHABETIC) -> {
                    if (e.type == KeyEventType.KeyUp) open()
                    true
                }
                else -> false
            }
        }
    val options = KeyboardOptions(
        keyboardType = when (kind) {
            FieldKind.Secret -> KeyboardType.Password
            FieldKind.Integer -> KeyboardType.Number
            FieldKind.Decimal -> KeyboardType.Decimal
            else -> KeyboardType.Text
        },
        imeAction = if (kind == FieldKind.Lines) ImeAction.Default else imeAction,
        autoCorrectEnabled = false,
        showKeyboardOnFocus = opened,
    )
    val action = if (kind == FieldKind.Lines) {
        null
    } else {
        KeyboardActionHandler {
            keyboard?.hide()
            onAction()
        }
    }
    val cursor = SolidColor(theme.colors.accent)
    if (kind == FieldKind.Secret) {
        BasicSecureTextField(
            state,
            keys,
            textStyle = textStyle,
            keyboardOptions = options,
            onKeyboardAction = action,
            interactionSource = interactionSource,
            cursorBrush = cursor,
            decorator = decorator,
            textObfuscationMode = TextObfuscationMode.Hidden,
        )
    } else {
        BasicTextField(
            state,
            keys,
            textStyle = textStyle,
            keyboardOptions = options,
            onKeyboardAction = action,
            lineLimits = if (kind == FieldKind.Lines) TextFieldLineLimits.MultiLine(1, 4) else TextFieldLineLimits.SingleLine,
            interactionSource = interactionSource,
            cursorBrush = cursor,
            decorator = decorator,
        )
    }
}
