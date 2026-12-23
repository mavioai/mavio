package dev.mavio.player

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.mavio.core.AppModel
import dev.mavio.core.call
import java.util.Locale
import kotlinx.coroutines.CancellationException
import mavio.acquisition.v1.Subtitle.DownloadItemSubtitleResponse
import mavio.acquisition.v1.Subtitle.GetItemSubtitlesResponse
import mavio.acquisition.v1.Subtitle.ScoredSubtitle
import mavio.acquisition.v1.Subtitle.SearchItemSubtitlesResponse
import mavio.acquisition.v1.Subtitle.SubtitleLanguageSpec
import mavio.acquisition.v1.Subtitle.TranscribeSubtitlesResponse
import mavio.acquisition.v1.downloadItemSubtitleRequest
import mavio.acquisition.v1.getItemSubtitlesRequest
import mavio.acquisition.v1.searchItemSubtitlesRequest
import mavio.acquisition.v1.subtitleLanguageSpec
import mavio.acquisition.v1.transcribeSubtitlesRequest

private fun subtitles(method: String) = "/mavio.acquisition.v1.SubtitleService/$method"

/**
 * The search of the providers' subtitles of the movie or episode playing,
 * as the web player's (§6.3.21): in the languages its profile lacks, else
 * in a chosen one, best first, each found subtitle downloaded in place.
 * For administrators.
 */
@Stable
class SubtitleSearch(private val model: AppModel, private val serverId: String, private val itemId: String) {
    /** The languages the item's profile lacks; empty for none, or until [load]. */
    var missing by mutableStateOf<List<SubtitleLanguageSpec>>(emptyList())
        private set

    /** Whether the item's audio can be transcribed by hand. */
    var transcribable by mutableStateOf(false)
        private set

    /** Whether the item's video lives on cloud storage. */
    var cloud by mutableStateOf(false)
        private set

    /** The non-forced languages the item's profile wants, for default transcription translation. */
    var wantedLanguages by mutableStateOf<List<String>>(emptyList())
        private set

    /** The state of a transcription queued from this search; null before one. */
    var transcription by mutableStateOf<Download?>(null)
        private set

    /** The language searched, a BCP 47 tag; empty for the profile's missing ones; null until [load]. */
    var language by mutableStateOf<String?>(null)

    /** The subtitles found, best first; null while searching or before. */
    var results by mutableStateOf<List<ScoredSubtitle>?>(null)
        private set

    /** The providers that failed the last search. */
    var failedProviders by mutableStateOf<List<String>>(emptyList())
        private set

    /** Why the search or its load failed. */
    var error by mutableStateOf<String?>(null)
        private set

    /** The state of each download, by [key]. */
    val downloads = mutableStateMapOf<String, Download>()

    /** Loads the languages the item lacks, the search then in them, else in [fallback]. */
    suspend fun load(fallback: String) {
        if (language != null) return
        try {
            val r = model.client.call(serverId, subtitles("GetItemSubtitles"), getItemSubtitlesRequest { itemId = this@SubtitleSearch.itemId }, GetItemSubtitlesResponse::parseFrom)
            missing = r.missingList
            transcribable = r.transcribable
            cloud = r.cloud
            wantedLanguages = if (r.hasProfile()) {
                r.profile.itemsList.filter { !it.forced && it.language.isNotEmpty() }.map { it.language }.distinct()
            } else {
                emptyList()
            }
            language = if (missing.isNotEmpty()) "" else fallback
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message ?: e.toString()
        }
    }

    /** The language of the [results] shown. */
    private var searched: String? = null

    /** Searches in [language], unless its results show already. */
    suspend fun search() {
        val lang = language ?: return
        if (lang == searched && results != null) return
        searched = null
        results = null
        failedProviders = emptyList()
        error = null
        val specs = if (lang.isEmpty()) missing else listOf(subtitleLanguageSpec { this.language = lang })
        try {
            val r = model.client.call(
                serverId,
                subtitles("SearchItemSubtitles"),
                searchItemSubtitlesRequest {
                    itemId = this@SubtitleSearch.itemId
                    languages += specs
                },
                SearchItemSubtitlesResponse::parseFrom,
            )
            failedProviders = r.failedProvidersList
            results = r.subtitlesList
            searched = lang
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            results = emptyList()
            error = e.message ?: e.toString()
        }
    }

    /** Downloads [r], answering the path of the file saved, null when it failed. */
    suspend fun download(r: ScoredSubtitle): String? {
        val k = key(r)
        if (!r.hasLanguage() || downloads[k] == Download.Busy) return null
        downloads[k] = Download.Busy
        return try {
            val path = model.client.call(
                serverId,
                subtitles("DownloadItemSubtitle"),
                downloadItemSubtitleRequest {
                    itemId = this@SubtitleSearch.itemId
                    provider = r.provider
                    subtitleId = r.subtitleId
                    language = r.language
                },
                DownloadItemSubtitleResponse::parseFrom,
            ).path
            downloads[k] = Download.Done
            path
        } catch (e: CancellationException) {
            downloads.remove(k)
            throw e
        } catch (e: Exception) {
            downloads[k] = Download.Failed(e.message ?: e.toString())
            null
        }
    }

    /** Queues a manual transcription of the item's audio, returning its job ID or null on failure. */
    suspend fun transcribe(translateTo: List<String> = wantedLanguages, vocalSeparation: Boolean = true): String? {
        if (!transcribable || transcription == Download.Busy || transcription == Download.Done) return null
        transcription = Download.Busy
        return try {
            val jobId = model.client.call(
                serverId,
                subtitles("TranscribeSubtitles"),
                transcribeSubtitlesRequest {
                    itemId = this@SubtitleSearch.itemId
                    this.translateTo += translateTo.map { lang -> subtitleLanguageSpec { this.language = lang } }
                    this.vocalSeparation = vocalSeparation
                },
                TranscribeSubtitlesResponse::parseFrom,
            ).jobId
            transcription = Download.Done
            jobId
        } catch (e: CancellationException) {
            transcription = null
            throw e
        } catch (e: Exception) {
            transcription = Download.Failed(e.message ?: e.toString())
            null
        }
    }

    /** A download's state. */
    sealed interface Download {
        data object Busy : Download

        data object Done : Download

        data class Failed(val reason: String) : Download
    }

    companion object {
        /** A found subtitle's key among the results. */
        fun key(r: ScoredSubtitle): String = "${r.provider}/${r.subtitleId}"

        /**
         * The languages offered besides the profile's: the device's, English
         * and [others], such as the audio's, each once, by their primary tag.
         */
        fun languages(others: List<String?>): List<String> =
            (listOf(Locale.getDefault().language, "en") + others)
                .mapNotNull { it?.let(::primary) }
                .filter { it.isNotEmpty() && it != "und" }
                .distinct()

        /** A tag's primary language, its ISO 639-2 code made the two-letter one where there is one, as "eng" to "en". */
        private fun primary(tag: String): String {
            val code = Locale.forLanguageTag(tag).language
            if (code.length != 3) return code
            return Locale.getAvailableLocales().firstOrNull { runCatching { it.isO3Language == code }.getOrDefault(false) }?.language ?: code
        }
    }
}
