package dev.mavio.ui

import android.content.Context
import android.content.pm.PackageManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.edit
import dev.mavio.core.AppModel
import dev.mavio.core.AssOverride
import dev.mavio.core.DeviceKind
import dev.mavio.core.DeviceSubtitleAppearance
import dev.mavio.core.PlaybackPreferences
import dev.mavio.core.SubtitleAppearance
import dev.mavio.core.SubtitleEdge
import dev.mavio.core.SubtitleFont
import dev.mavio.core.defaultSubtitleAppearance
import dev.mavio.core.playbackSubtitleAppearance
import org.json.JSONObject

/** The devices a subtitle style applies to. */
sealed interface SubtitleScope {
    /** Every device of a kind. */
    data class Kind(val kind: DeviceKind) : SubtitleScope

    /** This device alone. */
    data object Device : SubtitleScope
}

/**
 * The subtitle style (docs/clients.md §6.3.36) where it is kept: the
 * user's account on every server, for each kind of device, through the
 * shared core, or this device alone; the screens showing it follow its
 * changes.
 */
class SubtitleLooks(context: Context) {
    private val prefs = context.getSharedPreferences("player", Context.MODE_PRIVATE)
    private var device0 by mutableStateOf(prefs.getString(DEVICE, null)?.let { runCatching { decode(it) }.getOrNull() })
    private var account by mutableStateOf<PlaybackPreferences?>(null)
    private var picked by mutableStateOf<SubtitleScope?>(null)

    /** The kind of this device: a television with the leanback feature, a tablet by its smallest width, else a phone. */
    val kind: DeviceKind = when {
        context.packageManager.hasSystemFeature(PackageManager.FEATURE_LEANBACK) -> DeviceKind.TV
        context.resources.configuration.smallestScreenWidthDp >= 600 -> DeviceKind.TABLET
        else -> DeviceKind.PHONE
    }

    /** The style this device keeps for itself in place of its kind's in the account; null for the account's. */
    var device: SubtitleAppearance?
        get() = device0
        set(value) {
            device0 = value
            prefs.edit { if (value != null) putString(DEVICE, encode(value)) else remove(DEVICE) }
        }

    /** A kind's style in the account, and whether the user chose it; its default while the account's is read. */
    fun kindLook(kind: DeviceKind): DeviceSubtitleAppearance =
        account?.let { playbackSubtitleAppearance(it, kind) } ?: DeviceSubtitleAppearance(kind, defaultSubtitleAppearance(kind), false)

    /** The style drawn: this device's, else its kind's in the account. */
    val look: SubtitleAppearance get() = device0 ?: kindLook(kind).appearance

    /** The style the settings show: this device's, else that of the kind picked, else this device's kind's. */
    val shown: SubtitleAppearance
        get() = device0 ?: (scope as? SubtitleScope.Kind)?.let { kindLook(it.kind).appearance } ?: kindLook(kind).appearance

    /** The devices the style shown applies to: this device's kind, unless the user picked another. */
    val scope: SubtitleScope
        get() {
            if (device0 != null) return SubtitleScope.Device
            picked?.let { return it }
            return SubtitleScope.Kind(kind)
        }

    /** Whether the style differs from what restoring the defaults gives. */
    val resettable: Boolean
        get() = if (scope == SubtitleScope.Device) device0 != kindLook(kind).appearance else scopeKinds.any { kindLook(it).chosen }

    private val scopeKinds: List<DeviceKind>
        get() = when (val s = scope) {
            is SubtitleScope.Kind -> listOf(s.kind)
            SubtitleScope.Device -> emptyList()
        }

    /** Reads the account's styles from the first server signed in to. */
    suspend fun load(model: AppModel) {
        runCatching { model.client.playbackPreferences() }.getOrNull()?.let { account = it }
    }

    /** Shows a style at once and saves it where it is kept: on this device while it keeps its own, else to the account for this device's kind on every server. */
    suspend fun save(model: AppModel, next: SubtitleAppearance) = save(model, next, listOf(kind))

    /** Shows a style at once and saves it for the devices of the scope the settings show. */
    suspend fun saveShown(model: AppModel, next: SubtitleAppearance) = save(model, next, scopeKinds)

    private suspend fun save(model: AppModel, next: SubtitleAppearance, kinds: List<DeviceKind>) {
        if (device0 != null) {
            device = next
            return
        }
        account = account?.let { p ->
            p.copy(subtitleAppearances = ALL_KINDS.map { k -> if (k in kinds) DeviceSubtitleAppearance(k, next, true) else kindLook(k) })
        }
        account = model.client.setSubtitleAppearance(kinds, next)
    }

    /** Shows the style of other devices: a kind's its own; this device alone starts from the style it draws, its kind's. */
    suspend fun change(model: AppModel, next: SubtitleScope) {
        device = if (next == SubtitleScope.Device) kindLook(kind).appearance else null
        picked = if (next == SubtitleScope.Device) null else next
    }

    /** Takes the devices of the scope back to their defaults, or this device's own style back to its kind's. */
    suspend fun reset(model: AppModel) {
        if (device0 != null) {
            device = kindLook(kind).appearance
            return
        }
        account = model.client.setSubtitleAppearance(scopeKinds, null)
    }

    private companion object {
        const val DEVICE = "subtitleStyle"
        val ALL_KINDS = listOf(DeviceKind.PHONE, DeviceKind.TABLET, DeviceKind.COMPUTER, DeviceKind.TV)

        fun encode(a: SubtitleAppearance): String = JSONObject()
            .put("followSystem", a.followSystem)
            .put("size", a.size.toDouble())
            .put("font", a.font.name)
            .put("bold", a.bold)
            .put("textColor", a.textColor.toLong())
            .put("edge", a.edge.name)
            .put("edgeColor", a.edgeColor.toLong())
            .put("backgroundColor", a.backgroundColor.toLong())
            .put("bottomMargin", a.bottomMargin.toDouble())
            .put("originalSize", a.originalSize.toDouble())
            .put("originalColor", a.originalColor.toLong())
            .put("assOverride", a.assOverride.name)
            .toString()

        fun decode(s: String): SubtitleAppearance {
            val j = JSONObject(s)
            val d = defaultSubtitleAppearance(DeviceKind.TABLET)
            return SubtitleAppearance(
                followSystem = j.optBoolean("followSystem", d.followSystem),
                size = j.optDouble("size", d.size.toDouble()).toFloat(),
                font = runCatching { SubtitleFont.valueOf(j.getString("font")) }.getOrDefault(d.font),
                bold = j.optBoolean("bold", d.bold),
                textColor = j.optLong("textColor", d.textColor.toLong()).toUInt(),
                edge = runCatching { SubtitleEdge.valueOf(j.getString("edge")) }.getOrDefault(d.edge),
                edgeColor = j.optLong("edgeColor", d.edgeColor.toLong()).toUInt(),
                backgroundColor = j.optLong("backgroundColor", d.backgroundColor.toLong()).toUInt(),
                bottomMargin = j.optDouble("bottomMargin", d.bottomMargin.toDouble()).toFloat(),
                originalSize = j.optDouble("originalSize", d.originalSize.toDouble()).toFloat(),
                originalColor = j.optLong("originalColor", d.originalColor.toLong()).toUInt(),
                assOverride = runCatching { AssOverride.valueOf(j.getString("assOverride")) }.getOrDefault(d.assOverride),
            )
        }
    }
}

/** The size a step smaller or larger, within 50% and 200%. */
fun SubtitleAppearance.stepped(by: Int): Float = (Math.round((size + by * 0.1f) * 20) / 20f).coerceIn(0.5f, 2f)
