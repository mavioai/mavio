package dev.mavio.player

import dev.mavio.core.AppModel
import dev.mavio.core.call
import kotlin.math.ceil
import mavio.library.v1.ItemOuterClass.GetItemResponse
import mavio.library.v1.ItemOuterClass.SegmentKind
import mavio.library.v1.Media.StreamKind
import mavio.library.v1.getItemRequest

/**
 * What the players take from the server's item that the core's details
 * leave out, as the web UI's: where the credits start, from the item's
 * outro segment, and its sources' chapters' images and external subtitle
 * files (docs/tv.md §7).
 */
class ItemExtras internal constructor(
    /** Where the credits start, in milliseconds; null when the server knows no outro. */
    val creditsMs: Long?,
    private val chapterImages: Map<String, List<String?>>,
    private val subtitleFiles: Map<String, Map<String, Int>>,
) {
    /**
     * The absolute URL of the image of the chapter at [index] of the
     * source [sourceId], at most [widthPx] wide, as the web UI's; null
     * without one.
     */
    fun chapterImage(sourceId: String?, index: Int, widthPx: Int): String? =
        chapterImages[sourceId]?.getOrNull(index)?.let { "$it?maxWidth=$widthPx" }

    /** The index of the stream of the source [sourceId] read from the subtitle file at [path]. */
    fun subtitleStream(sourceId: String?, path: String): Int? = subtitleFiles[sourceId]?.get(path)

    companion object {
        /** Nothing known: no credits, no chapter images. */
        val NONE = ItemExtras(null, emptyMap(), emptyMap())
    }
}

/** The extras of [itemId] on [serverId]; [ItemExtras.NONE] when the server can't say. */
suspend fun AppModel.itemExtras(serverId: String, itemId: String): ItemExtras {
    val r = runCatching {
        client.call(serverId, "/mavio.library.v1.ItemService/GetItem", getItemRequest { id = itemId }, GetItemResponse::parseFrom)
    }.getOrElse { return ItemExtras.NONE }
    val base = server(serverId)?.address?.trimEnd('/')
    fun absolute(path: String): String? = when {
        path.isEmpty() -> null
        "://" in path -> path
        base == null -> null
        else -> "$base/${path.trimStart('/')}"
    }
    val credits = r.segmentsList.firstOrNull { it.kind == SegmentKind.SEGMENT_KIND_OUTRO && it.hasStart() }?.start
    return ItemExtras(
        credits?.let { it.seconds * 1000 + it.nanos / 1_000_000 },
        r.mediaSourcesList.associate { s -> s.id to s.chaptersList.map { c -> if (c.hasImage) absolute(c.imageUrl) else null } },
        r.mediaSourcesList.associate { s ->
            s.id to s.streamsList
                .filter { it.kind == StreamKind.STREAM_KIND_SUBTITLE && it.externalPath.isNotEmpty() }
                .associate { it.externalPath to it.index }
        },
    )
}

/** How far before the end the card of the next episode shows, the server knowing no credits. */
const val UP_NEXT_FALLBACK_MS = 25_000L

/** How long the card of the next episode counts down from the credits before it starts the next. */
const val UP_NEXT_COUNTDOWN_MS = 15_000L

/**
 * When the card of the next episode shows and when it starts the next, as
 * the web UI's: from the credits ([creditsMs]), counting down 15 seconds,
 * else 25 seconds before the end, starting the next at the end.
 */
class UpNext(durationMs: Long, creditsMs: Long?) {
    private val total = durationMs

    /** Where the card shows; [Long.MAX_VALUE] when it never does, as for a short item. */
    val showsAtMs: Long = when {
        creditsMs != null && creditsMs < durationMs -> creditsMs
        durationMs > UP_NEXT_FALLBACK_MS * 4 -> durationMs - UP_NEXT_FALLBACK_MS
        else -> Long.MAX_VALUE
    }

    /** Where the next starts; the end without known credits. */
    val startsAtMs: Long = if (creditsMs != null) minOf(creditsMs + UP_NEXT_COUNTDOWN_MS, durationMs) else durationMs

    /** Whether the card shows at [positionMs]. */
    fun shows(positionMs: Long): Boolean = total > 0 && positionMs >= showsAtMs && positionMs < total

    /** Whether the next starts at [positionMs] before the item ends, as the countdown runs out within the credits. */
    fun starts(positionMs: Long): Boolean = startsAtMs < total && positionMs >= startsAtMs

    /** The countdown's seconds at [positionMs]. */
    fun seconds(positionMs: Long): Int = ceil((startsAtMs - positionMs) / 1000.0).toInt().coerceAtLeast(0)
}
