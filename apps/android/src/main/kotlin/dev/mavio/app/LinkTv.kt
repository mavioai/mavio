package dev.mavio.app

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import android.util.Size
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.DrawableRes
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.lifecycle.awaitInstance
import androidx.camera.view.PreviewView
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.content.ContextCompat
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import dev.mavio.core.AppModel
import dev.mavio.core.CoreException
import dev.mavio.core.LinkRequest
import dev.mavio.design.MavioRadius
import dev.mavio.design.MavioSpacing
import dev.mavio.ui.ButtonKind
import dev.mavio.ui.CircleButton
import dev.mavio.ui.MavioButton
import dev.mavio.ui.MavioIcon
import dev.mavio.ui.R
import dev.mavio.ui.text
import dev.mavio.ui.theme
import java.util.concurrent.Executors
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

/**
 * What opened signing a TV in: the settings, to scan its QR code, or the
 * [url] of a TV's sign-in link, as its QR code shows it. Each is its own,
 * so that a link opened again starts over.
 */
class LinkStart(val url: String? = null)

/** Where signing a TV in is. */
private sealed interface LinkStep {
    /** Reading the QR code, or typing the code. */
    data object Scanning : LinkStep

    /** Looking the code up at mavio.dev. */
    data object Checking : LinkStep

    /** Asking to approve what the code signs in. */
    data class Confirming(val request: LinkRequest) : LinkStep

    /** The code was approved or denied. */
    data class Answered(val approved: Boolean) : LinkStep

    /** The device has no Mavio account to sign the TV in as. */
    data object NeedsAccount : LinkStep
}

/** Whether the camera may read codes. */
private enum class CameraAccess {
    /** Not asked yet, or being asked. */
    Unknown,
    Granted,
    Denied,

    /** The device has no camera, or it would not open. */
    Missing,
}

/** The length of a TV's code, without its dash. */
private const val CODE_LENGTH = 8

/**
 * Signs a TV in with the Mavio account signed in here (RFC 8628): the TV's
 * QR code read by the camera, or its code typed, is looked up at mavio.dev,
 * which the user then approves or denies. Shown full screen while [start]
 * holds what opened it.
 *
 * As on the iPhone, the camera fills the screen with a viewfinder over it;
 * typing shows the code's eight characters in boxes; approving shows what
 * the code signs in, as which account, before the answer.
 */
@Composable
fun LinkTv(model: AppModel, start: MutableStateFlow<LinkStart?>) {
    val opened by start.collectAsStateWithLifecycle()
    val current = opened ?: return
    val close = { start.value = null }
    Dialog(
        onDismissRequest = close,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        // A new start begins again.
        key(current) { LinkTvScreen(model, current, close) }
    }
}

@Composable
private fun LinkTvScreen(model: AppModel, start: LinkStart, onClose: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current
    var step by remember { mutableStateOf<LinkStep>(LinkStep.Scanning) }
    var camera by remember {
        mutableStateOf(
            when {
                !context.packageManager.hasSystemFeature(PackageManager.FEATURE_CAMERA_ANY) -> CameraAccess.Missing
                ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED -> CameraAccess.Granted
                else -> CameraAccess.Unknown
            },
        )
    }
    var typing by remember { mutableStateOf(false) }
    var typed by remember { mutableStateOf("") }
    // What the camera read that is not a code, shown for a moment while the
    // camera keeps reading.
    var rejected by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<String?>(null) }
    // The code mavio.dev did not know, which the camera, still seeing it,
    // does not look up again.
    var unknown by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val unknownText = stringResource(R.string.link_unknown)
    val notACodeText = stringResource(R.string.link_not_a_code)

    fun message(e: Exception) = e.message ?: e.toString()

    // Looks the code up, asking to approve it once mavio.dev knows it.
    fun check(code: String) {
        failure = null
        step = LinkStep.Checking
        scope.launch {
            step = try {
                LinkStep.Confirming(model.client.checkLink(code))
            } catch (e: CancellationException) {
                throw e
            } catch (e: CoreException.NotFound) {
                unknown = code
                failure = unknownText
                LinkStep.Scanning
            } catch (e: CoreException.Unauthenticated) {
                LinkStep.NeedsAccount
            } catch (e: Exception) {
                failure = message(e)
                LinkStep.Scanning
            }
        }
    }

    fun answer(request: LinkRequest, approve: Boolean) {
        busy = true
        failure = null
        scope.launch {
            try {
                model.client.answerLink(request.userCode, approve)
                step = LinkStep.Answered(approve)
            } catch (e: CancellationException) {
                throw e
            } catch (e: CoreException.Unauthenticated) {
                step = LinkStep.NeedsAccount
            } catch (e: Exception) {
                failure = message(e)
            } finally {
                busy = false
            }
        }
    }

    // Text the camera read: a TV's code is looked up, anything else is said
    // not to be one while the camera keeps reading.
    fun read(text: String) {
        if (step != LinkStep.Scanning || typing || rejected != null) return
        val code = model.client.linkCodeIn(text)
        if (code == null) {
            rejected = notACodeText
        } else if (code != unknown) {
            haptics.performHapticFeedback(HapticFeedbackType.Confirm)
            check(code)
        }
    }

    fun submit() {
        if (step != LinkStep.Scanning || typed.length < CODE_LENGTH) return
        val code = model.client.linkCodeIn(typed)
        if (code != null) check(code) else failure = unknownText
    }

    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed ->
        camera = if (allowed) CameraAccess.Granted else CameraAccess.Denied
    }
    LaunchedEffect(Unit) {
        if (model.account == null) {
            step = LinkStep.NeedsAccount
            return@LaunchedEffect
        }
        start.url?.let { url ->
            val code = model.client.linkCodeIn(url)
            if (code != null) check(code) else failure = notACodeText
        }
        if (camera == CameraAccess.Unknown) permission.launch(Manifest.permission.CAMERA)
    }
    // Allowed in the system's settings, the camera reads again on return.
    LifecycleResumeEffect(Unit) {
        if (camera == CameraAccess.Denied &&
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED
        ) {
            camera = CameraAccess.Granted
            typing = false
        }
        onPauseOrDispose {}
    }
    LaunchedEffect(rejected) {
        if (rejected != null) {
            delay(2000)
            rejected = null
        }
    }

    val scanning = step == LinkStep.Scanning || step == LinkStep.Checking
    // The camera's page shows while reading, or looking up what it read;
    // while the camera is asked for, its page shows without the picture.
    val showsCamera = scanning && !typing && (camera == CameraAccess.Granted || camera == CameraAccess.Unknown)
    AnimatedContent(
        targetState = if (showsCamera) -1 else step.page,
        transitionSpec = { fadeIn(tween(300)) togetherWith fadeOut(tween(300)) },
        label = "link page",
    ) { page ->
        if (page == -1) {
            CameraPage(
                checking = step == LinkStep.Checking,
                live = camera == CameraAccess.Granted,
                message = rejected ?: failure,
                onRead = ::read,
                onMissing = { camera = CameraAccess.Missing },
                onClose = onClose,
                onType = {
                    failure = null
                    typing = true
                },
            )
        } else {
            Page(
                step = step,
                back = if (scanning && typing && camera == CameraAccess.Granted) {
                    {
                        failure = null
                        typing = false
                    }
                } else {
                    null
                },
                closes = step == LinkStep.Scanning || step == LinkStep.Checking || step == LinkStep.NeedsAccount,
                onClose = onClose,
                actions = {
                    when (val s = step) {
                        LinkStep.Scanning, LinkStep.Checking -> {
                            ProgressButton(
                                stringResource(R.string.action_continue),
                                busy = step == LinkStep.Checking,
                                enabled = typed.length == CODE_LENGTH,
                                onClick = ::submit,
                            )
                            if (camera == CameraAccess.Denied) {
                                MavioButton(
                                    stringResource(R.string.link_open_settings),
                                    {
                                        context.startActivity(
                                            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", context.packageName, null))
                                                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                                        )
                                    },
                                    Modifier.fillMaxWidth(),
                                    kind = ButtonKind.Secondary,
                                    large = true,
                                )
                            }
                        }
                        is LinkStep.Confirming -> {
                            ProgressButton(stringResource(R.string.auth_sign_in), busy = busy, enabled = !busy) { answer(s.request, true) }
                            MavioButton(
                                stringResource(R.string.action_cancel),
                                { answer(s.request, false) },
                                Modifier.fillMaxWidth(),
                                kind = ButtonKind.Secondary,
                                large = true,
                                enabled = !busy,
                            )
                        }
                        is LinkStep.Answered, LinkStep.NeedsAccount ->
                            MavioButton(stringResource(R.string.action_done), onClose, Modifier.fillMaxWidth(), large = true)
                    }
                },
            ) {
                val colors = theme.colors
                when (val s = step) {
                    LinkStep.Scanning, LinkStep.Checking -> {
                        Emblem(R.drawable.ic_television, colors.accent)
                        Titled(stringResource(R.string.link_type_title), stringResource(R.string.link_type_detail))
                        CodeField(typed, enabled = step == LinkStep.Scanning, onChange = { new ->
                            val code = new.uppercase().filter { it in 'A'..'Z' || it in '0'..'9' }.take(CODE_LENGTH)
                            val grew = code.length > typed.length
                            typed = code
                            failure = null
                            if (grew && code.length == CODE_LENGTH) submit()
                        }, onDone = ::submit)
                        when {
                            failure != null -> Notice(failure!!, R.drawable.ic_error, colors.danger)
                            camera == CameraAccess.Denied -> Notice(stringResource(R.string.link_no_camera), R.drawable.ic_info, colors.textSecondary)
                            camera == CameraAccess.Missing -> Notice(stringResource(R.string.link_no_camera_device), R.drawable.ic_info, colors.textSecondary)
                        }
                    }
                    is LinkStep.Confirming -> {
                        Emblem(R.drawable.ic_television, colors.accent)
                        Titled(stringResource(R.string.link_confirm_title))
                        Details(s.request, model.account?.name.orEmpty())
                        if (failure != null) {
                            Notice(failure!!, R.drawable.ic_error, colors.danger)
                        } else {
                            Notice(stringResource(R.string.link_warning), R.drawable.ic_lock, colors.textSecondary)
                        }
                    }
                    is LinkStep.Answered -> {
                        Emblem(
                            if (s.approved) R.drawable.ic_check else R.drawable.ic_close,
                            if (s.approved) colors.success else colors.textSecondary,
                            solid = s.approved,
                        )
                        Titled(
                            stringResource(if (s.approved) R.string.link_approved else R.string.link_denied),
                            if (s.approved) stringResource(R.string.link_approved_detail) else null,
                        )
                    }
                    LinkStep.NeedsAccount -> {
                        Emblem(R.drawable.ic_profile, colors.textSecondary)
                        Titled(stringResource(R.string.link_needs_account))
                    }
                }
            }
        }
    }
}

/** The page a step shows, for the transitions between them. */
private val LinkStep.page: Int
    get() = when (this) {
        LinkStep.Scanning, LinkStep.Checking -> 0
        is LinkStep.Confirming -> 1
        is LinkStep.Answered -> 2
        LinkStep.NeedsAccount -> 3
    }

// The camera

/**
 * The camera full screen, dimmed but in a rounded viewfinder whose corners
 * are marked, a line sweeping it while it reads; what to do, or what went
 * wrong, under it. [live] is whether the camera may show its picture yet.
 */
@Composable
private fun CameraPage(
    checking: Boolean,
    live: Boolean,
    message: String?,
    onRead: (String) -> Unit,
    onMissing: () -> Unit,
    onClose: () -> Unit,
    onType: () -> Unit,
) {
    val colors = theme.colors
    BoxWithConstraints(Modifier.fillMaxSize().background(Color.Black)) {
        val side = minOf(maxWidth * 0.7f, 300.dp)
        val centerY = maxHeight * 0.42f
        val top = centerY - side / 2
        if (live) QrScanner(onRead, onMissing, Modifier.fillMaxSize())
        val bracketScale by animateFloatAsState(
            if (checking) 0.94f else 1f,
            spring(dampingRatio = 0.55f, stiffness = Spring.StiffnessMediumLow),
            label = "brackets",
        )
        val bracketColor = if (checking) colors.success else Color.White
        Canvas(Modifier.fillMaxSize()) {
            val s = side.toPx()
            val hole = Rect(Offset((size.width - s) / 2, top.toPx()), androidx.compose.ui.geometry.Size(s, s))
            val dim = Path().apply {
                fillType = PathFillType.EvenOdd
                addRect(Rect(Offset.Zero, size))
                addRoundRect(RoundRect(hole, CornerRadius(28.dp.toPx())))
            }
            drawPath(dim, Color.Black.copy(alpha = 0.6f))
            scale(bracketScale, pivot = hole.center) {
                drawPath(
                    brackets(hole.inflate(5.dp.toPx()), radius = 32.dp.toPx(), length = 46.dp.toPx()),
                    bracketColor,
                    style = Stroke(width = 5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
            }
        }
        Box(
            Modifier.align(Alignment.TopCenter).offset(y = top).size(side),
            contentAlignment = Alignment.Center,
        ) {
            if (checking) {
                CircularProgressIndicator(Modifier.size(40.dp), color = Color.White, strokeWidth = 3.dp)
            } else if (live) {
                ScanLine(width = side - 40.dp, travel = side - 56.dp)
            }
        }
        Box(
            Modifier
                .align(Alignment.TopCenter)
                .offset(y = top + side + 24.dp)
                .widthIn(max = maxWidth - MavioSpacing.s32 * 2),
            contentAlignment = Alignment.Center,
        ) {
            AnimatedContent(message, transitionSpec = { (fadeIn() + scaleIn(initialScale = 0.9f)) togetherWith fadeOut() }, label = "hint") { m ->
                if (m != null) {
                    Text(
                        m,
                        Modifier
                            .clip(RoundedCornerShape(MavioRadius.full))
                            .background(colors.danger.copy(alpha = 0.85f))
                            .padding(horizontal = MavioSpacing.s16, vertical = MavioSpacing.s8),
                        style = theme.type.callout.text,
                        fontWeight = FontWeight.Medium,
                        color = Color.White,
                        textAlign = TextAlign.Center,
                    )
                } else {
                    Text(
                        stringResource(if (checking) R.string.link_checking else R.string.link_scan),
                        style = theme.type.callout.text,
                        color = Color.White.copy(alpha = 0.85f),
                        textAlign = TextAlign.Center,
                    )
                }
            }
        }
        Box(
            Modifier
                .fillMaxSize()
                .windowInsetsPadding(WindowInsets.safeDrawing)
                .padding(MavioSpacing.s16),
        ) {
            Box(Modifier.fillMaxWidth().heightIn(min = 44.dp), contentAlignment = Alignment.Center) {
                Text(
                    stringResource(R.string.link_scan_title),
                    Modifier.padding(horizontal = 56.dp),
                    style = theme.type.headline.text,
                    color = Color.White,
                    textAlign = TextAlign.Center,
                )
                CircleButton(
                    R.drawable.ic_close,
                    stringResource(R.string.action_close),
                    onClose,
                    Modifier.align(Alignment.CenterStart),
                    tint = Color.White,
                    background = Color.White.copy(alpha = 0.2f),
                )
            }
            MavioButton(
                stringResource(R.string.link_enter_code),
                onType,
                Modifier.align(Alignment.BottomCenter).padding(bottom = MavioSpacing.s16),
                kind = ButtonKind.Glass,
                large = true,
                enabled = !checking,
            )
        }
    }
}

/** The four corners of [rect], each an arc of [radius] with arms [length] long. */
private fun brackets(rect: Rect, radius: Float, length: Float) = Path().apply {
    val (l, t, r, b) = listOf(rect.left, rect.top, rect.right, rect.bottom)
    val d = radius * 2
    moveTo(l, t + length)
    lineTo(l, t + radius)
    arcTo(Rect(l, t, l + d, t + d), 180f, 90f, false)
    lineTo(l + length, t)
    moveTo(r - length, t)
    lineTo(r - radius, t)
    arcTo(Rect(r - d, t, r, t + d), 270f, 90f, false)
    lineTo(r, t + length)
    moveTo(r, b - length)
    lineTo(r, b - radius)
    arcTo(Rect(r - d, b - d, r, b), 0f, 90f, false)
    lineTo(r - length, b)
    moveTo(l + length, b)
    lineTo(l + radius, b)
    arcTo(Rect(l, b - d, l + d, b), 90f, 90f, false)
    lineTo(l, b - length)
}

/** A line in the accent colour sweeping the viewfinder up and down. */
@Composable
private fun ScanLine(width: androidx.compose.ui.unit.Dp, travel: androidx.compose.ui.unit.Dp) {
    val accent = theme.colors.accent
    val sweep by rememberInfiniteTransition(label = "scan").animateFloat(
        -0.5f,
        0.5f,
        infiniteRepeatable(tween(1600), RepeatMode.Reverse),
        label = "sweep",
    )
    Box(
        Modifier
            .offset(y = travel * sweep)
            .width(width)
            .height(3.dp)
            .clip(CircleShape)
            .background(Brush.horizontalGradient(listOf(accent.copy(alpha = 0f), accent, accent.copy(alpha = 0f)))),
    )
}

// The other pages

/**
 * A page other than the camera: its bar, closing it or going [back] to
 * the camera, the [content] scrolling, and the [actions] at the bottom.
 */
@Composable
private fun Page(
    step: LinkStep,
    back: (() -> Unit)?,
    closes: Boolean,
    onClose: () -> Unit,
    actions: @Composable () -> Unit,
    content: @Composable () -> Unit,
) {
    val colors = theme.colors
    Column(
        Modifier
            .fillMaxSize()
            .background(colors.background)
            .windowInsetsPadding(WindowInsets.safeDrawing),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(
            Modifier.fillMaxWidth().padding(horizontal = MavioSpacing.s16).padding(top = MavioSpacing.s16).heightIn(min = 44.dp),
            contentAlignment = Alignment.Center,
        ) {
            Text(stringResource(R.string.link_sign_in_tv), style = theme.type.headline.text, color = colors.textPrimary)
            when {
                back != null -> CircleButton(R.drawable.ic_back, stringResource(R.string.link_scan_code), back, Modifier.align(Alignment.CenterStart))
                closes -> CircleButton(R.drawable.ic_close, stringResource(R.string.action_close), onClose, Modifier.align(Alignment.CenterStart))
            }
        }
        Column(
            Modifier
                .weight(1f)
                .fillMaxWidth()
                .verticalScroll(rememberScrollState()),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Column(
                Modifier.widthIn(max = 480.dp).fillMaxWidth().padding(horizontal = MavioSpacing.s24, vertical = MavioSpacing.s24),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(MavioSpacing.s24),
            ) {
                content()
            }
        }
        Column(
            Modifier.widthIn(max = 480.dp).fillMaxWidth().padding(horizontal = MavioSpacing.s24).padding(bottom = MavioSpacing.s16),
            verticalArrangement = Arrangement.spacedBy(MavioSpacing.s12),
        ) {
            actions()
        }
    }
}

/** An icon in a tinted circle at the top of a page; [solid] fills it. */
@Composable
private fun Emblem(@DrawableRes icon: Int, tint: Color, solid: Boolean = false) {
    Box(
        Modifier.size(84.dp).clip(CircleShape).background(if (solid) tint else tint.copy(alpha = 0.15f)),
        contentAlignment = Alignment.Center,
    ) {
        MavioIcon(icon, size = 40.dp, tint = if (solid) Color.White else tint)
    }
}

/** A page's title, and what it means under it. */
@Composable
private fun Titled(title: String, detail: String? = null) {
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(MavioSpacing.s8)) {
        Text(title, style = theme.type.title2.text, fontWeight = FontWeight.Bold, color = theme.colors.textPrimary, textAlign = TextAlign.Center)
        detail?.let { Text(it, style = theme.type.callout.text, color = theme.colors.textSecondary, textAlign = TextAlign.Center) }
    }
}

/** A line of explanation, or of what went wrong, on a tint of its colour. */
@Composable
private fun Notice(text: String, @DrawableRes icon: Int, tint: Color) {
    Row(
        Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(MavioRadius.lg))
            .background(tint.copy(alpha = 0.1f))
            .padding(MavioSpacing.s12),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s8),
    ) {
        MavioIcon(icon, Modifier.padding(top = 2.dp), size = 16.dp, tint = tint)
        Text(text, style = theme.type.callout.text, color = tint)
    }
}

/** A large primary button that shows a spinner instead of its label while [busy]. */
@Composable
private fun ProgressButton(label: String, busy: Boolean, enabled: Boolean, onClick: () -> Unit) {
    Box(contentAlignment = Alignment.Center) {
        MavioButton(if (busy) "" else label, onClick, Modifier.fillMaxWidth(), large = true, enabled = enabled && !busy)
        if (busy) CircularProgressIndicator(Modifier.size(20.dp), color = theme.colors.onButton, strokeWidth = 2.dp)
    }
}

/**
 * The code in eight boxes, four and four about a dash, the box typed next
 * outlined in the accent colour; a field the boxes show, which the keyboard
 * types in, lies over them.
 */
@Composable
private fun CodeField(code: String, enabled: Boolean, onChange: (String) -> Unit, onDone: () -> Unit) {
    val colors = theme.colors
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    var focused by remember { mutableStateOf(false) }
    val label = stringResource(R.string.link_code)
    LaunchedEffect(Unit) {
        runCatching { focus.requestFocus() }
        keyboard?.show()
    }
    Box(Modifier.widthIn(max = 400.dp).fillMaxWidth()) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            for (i in 0 until CODE_LENGTH) {
                if (i == CODE_LENGTH / 2) {
                    Text("–", style = theme.type.title2.text, color = colors.textTertiary)
                }
                val active = focused && enabled && i == code.length.coerceAtMost(CODE_LENGTH - 1)
                Box(
                    Modifier
                        .weight(1f)
                        .aspectRatio(0.78f)
                        .clip(RoundedCornerShape(10.dp))
                        .background(colors.surfaceRaised)
                        .border(if (active) 2.dp else 1.dp, if (active) colors.accent else colors.border, RoundedCornerShape(10.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        code.getOrNull(i)?.toString().orEmpty(),
                        style = TextStyle(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold, fontSize = 22.sp),
                        color = colors.textPrimary,
                    )
                }
            }
        }
        BasicTextField(
            code,
            onChange,
            Modifier
                .matchParentSize()
                .alpha(0.01f)
                .focusRequester(focus)
                .onFocusChanged { focused = it.isFocused }
                .semantics { contentDescription = label },
            enabled = enabled,
            singleLine = true,
            textStyle = TextStyle(color = Color.Transparent),
            cursorBrush = SolidColor(Color.Transparent),
            keyboardOptions = KeyboardOptions(
                capitalization = KeyboardCapitalization.Characters,
                autoCorrectEnabled = false,
                keyboardType = KeyboardType.Ascii,
                imeAction = ImeAction.Go,
            ),
            keyboardActions = KeyboardActions(onGo = { onDone() }),
        )
    }
}

/** What the code signs in, as which account. */
@Composable
private fun Details(request: LinkRequest, account: String) {
    val colors = theme.colors
    val shape = RoundedCornerShape(MavioRadius.xl)
    Column(
        Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(colors.surfaceRaised)
            .border(1.dp, colors.border, shape)
            .padding(horizontal = MavioSpacing.s16),
    ) {
        DetailRow(stringResource(R.string.link_code)) {
            Text(
                request.userCode,
                style = TextStyle(fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold, fontSize = 20.sp),
                color = colors.textPrimary,
            )
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(colors.border))
        DetailRow(stringResource(R.string.link_account)) {
            Text(account, style = theme.type.body.text, color = colors.textPrimary, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(colors.border))
        DetailRow(stringResource(R.string.link_access)) {
            Text(
                if (request.serverName.isEmpty()) {
                    stringResource(R.string.link_access_all)
                } else {
                    stringResource(R.string.link_access_server, request.serverName)
                },
                style = theme.type.body.text,
                color = colors.textPrimary,
                textAlign = TextAlign.End,
            )
        }
    }
}

@Composable
private fun DetailRow(label: String, value: @Composable () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(vertical = MavioSpacing.s8),
        horizontalArrangement = Arrangement.spacedBy(MavioSpacing.s16),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, style = theme.type.callout.text, color = theme.colors.textSecondary)
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { value() }
    }
}

// Reading QR codes

/**
 * The back camera's picture, its frames searched for a QR code by ZXing;
 * [onText] gets the text of each one read, on the main thread, and
 * [onUnavailable] is called when there is no camera to open.
 */
@Composable
private fun QrScanner(onText: (String) -> Unit, onUnavailable: () -> Unit, modifier: Modifier) {
    val context = LocalContext.current
    val owner = LocalLifecycleOwner.current
    val found by rememberUpdatedState(onText)
    val unavailable by rememberUpdatedState(onUnavailable)
    val view = remember {
        PreviewView(context).apply { scaleType = PreviewView.ScaleType.FILL_CENTER }
    }
    AndroidView({ view }, modifier)
    LaunchedEffect(owner) {
        val provider = try {
            ProcessCameraProvider.awaitInstance(context)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            unavailable()
            return@LaunchedEffect
        }
        val selector = listOf(CameraSelector.DEFAULT_BACK_CAMERA, CameraSelector.DEFAULT_FRONT_CAMERA)
            .firstOrNull { runCatching { provider.hasCamera(it) }.getOrDefault(false) }
        if (selector == null) {
            unavailable()
            return@LaunchedEffect
        }
        val preview = Preview.Builder().build().also { it.surfaceProvider = view.surfaceProvider }
        val analysis = ImageAnalysis.Builder()
            .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
            .setResolutionSelector(
                ResolutionSelector.Builder()
                    .setResolutionStrategy(ResolutionStrategy(Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER))
                    .build(),
            )
            .build()
        val executor = Executors.newSingleThreadExecutor()
        val main = ContextCompat.getMainExecutor(context)
        analysis.setAnalyzer(executor, QrAnalyzer { text -> main.execute { found(text) } })
        try {
            provider.bindToLifecycle(owner, selector, preview, analysis)
        } catch (_: Exception) {
            executor.shutdown()
            unavailable()
            return@LaunchedEffect
        }
        try {
            awaitCancellation()
        } finally {
            provider.unbind(preview, analysis)
            analysis.clearAnalyzer()
            executor.shutdown()
        }
    }
}

/** Reads QR codes in the camera's frames from their luminance, the Y plane. */
private class QrAnalyzer(private val onText: (String) -> Unit) : ImageAnalysis.Analyzer {
    private val reader = QRCodeReader()
    private val hints = mapOf(
        DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
        DecodeHintType.TRY_HARDER to true,
    )
    private var buffer = ByteArray(0)

    override fun analyze(image: ImageProxy) {
        image.use {
            val plane = it.planes[0]
            val stride = plane.rowStride
            val size = stride * it.height
            if (buffer.size != size) buffer = ByteArray(size)
            val bytes = plane.buffer
            bytes.rewind()
            bytes.get(buffer, 0, minOf(bytes.remaining(), size))
            val source = PlanarYUVLuminanceSource(buffer, stride, it.height, 0, 0, it.width, it.height, false)
            val text = try {
                reader.decode(BinaryBitmap(HybridBinarizer(source)), hints).text
            } catch (_: ReaderException) {
                null
            } finally {
                reader.reset()
            }
            if (!text.isNullOrEmpty()) onText(text)
        }
    }
}
