import Foundation
import MavioDesign
import MavioKit
import Observation

/// The search of the providers' subtitles of the movie or episode playing,
/// as the web player's (docs/clients.md §6.3.21): in the languages its
/// profile lacks, else in a chosen one, best first, each found subtitle
/// downloaded in place. For administrators.
@MainActor
@Observable
public final class SubtitleSearch {
    /// A download's state.
    public enum Download: Equatable, Sendable {
        case busy
        case done
        case failed(String)
    }

    /// The server searched.
    public let serverId: String
    /// The item searched.
    public let itemId: String
    @ObservationIgnored private let model: AppModel

    /// The languages the item's profile lacks; empty for none, or until load.
    public private(set) var missing: [Mavio_Acquisition_V1_SubtitleLanguageSpec] = []
    /// Whether the item's audio can be transcribed by hand.
    public private(set) var transcribable = false
    /// Whether the item's video lives on cloud storage.
    public private(set) var cloud = false
    /// The non-forced languages the item's profile wants, for default transcription translation.
    public private(set) var wantedLanguages: [String] = []
    /// The state of a transcription queued from this search; nil before one.
    public private(set) var transcription: Download?
    /// The job ID of the queued transcription, when queued.
    public private(set) var transcriptionJobId: String?
    /// The language searched, a BCP 47 tag; empty for the profile's missing
    /// ones; nil until load.
    public var language: String?
    /// The subtitles found, best first; nil while searching or before.
    public private(set) var results: [Mavio_Acquisition_V1_ScoredSubtitle]?
    /// The providers that failed the last search.
    public private(set) var failedProviders: [String] = []
    /// Why the search or its load failed.
    public private(set) var failure: String?
    /// The state of each download, by key.
    public private(set) var downloads: [String: Download] = [:]
    /// The language of the results shown.
    @ObservationIgnored private var searched: String?

    /// The search of an item of a server.
    public init(model: AppModel, serverId: String, itemId: String) {
        self.model = model
        self.serverId = serverId
        self.itemId = itemId
    }

    /// Whether the search is still loading or searching.
    public var busy: Bool { (language == nil && failure == nil) || (language != nil && results == nil) }

    /// Loads the languages the item lacks, the search then in them, else in
    /// fallback.
    public func load(fallback: String) async {
        guard language == nil else { return }
        var request = Mavio_Acquisition_V1_GetItemSubtitlesRequest()
        request.itemID = itemId
        do {
            let r = try await model.client.call(
                serverId, Procedure.subtitles("GetItemSubtitles"), request,
                as: Mavio_Acquisition_V1_GetItemSubtitlesResponse.self
            )
            missing = r.missing
            transcribable = r.transcribable
            cloud = r.cloud
            var seen: [String] = []
            for item in r.profile.items where !item.forced && !item.language.isEmpty && !seen.contains(item.language) {
                seen.append(item.language)
            }
            wantedLanguages = seen
            language = missing.isEmpty ? fallback : ""
        } catch is CancellationError {
        } catch {
            failure = error.shownReason
        }
    }

    /// Searches in language, unless its results show already.
    public func search() async {
        guard let lang = language else { return }
        if lang == searched, results != nil { return }
        searched = nil
        results = nil
        failedProviders = []
        failure = nil
        var request = Mavio_Acquisition_V1_SearchItemSubtitlesRequest()
        request.itemID = itemId
        if lang.isEmpty {
            request.languages = missing
        } else {
            var spec = Mavio_Acquisition_V1_SubtitleLanguageSpec()
            spec.language = lang
            request.languages = [spec]
        }
        do {
            let r = try await model.client.call(
                serverId, Procedure.subtitles("SearchItemSubtitles"), request,
                as: Mavio_Acquisition_V1_SearchItemSubtitlesResponse.self)
            // A language chosen meanwhile searches again.
            guard language == lang else { return }
            failedProviders = r.failedProviders
            results = r.subtitles
            searched = lang
        } catch is CancellationError {
        } catch {
            guard language == lang else { return }
            results = []
            failure = error.shownReason
        }
    }

    /// Downloads a found subtitle, answering the path of the file saved,
    /// nil when it failed.
    public func download(_ r: Mavio_Acquisition_V1_ScoredSubtitle) async -> String? {
        let k = Self.key(r)
        guard r.hasLanguage, downloads[k] != .busy else { return nil }
        downloads[k] = .busy
        var request = Mavio_Acquisition_V1_DownloadItemSubtitleRequest()
        request.itemID = itemId
        request.provider = r.provider
        request.subtitleID = r.subtitleID
        request.language = r.language
        do {
            let path = try await model.client.call(
                serverId, Procedure.subtitles("DownloadItemSubtitle"), request,
                as: Mavio_Acquisition_V1_DownloadItemSubtitleResponse.self
            ).path
            downloads[k] = .done
            return path
        } catch is CancellationError {
            downloads[k] = nil
            return nil
        } catch {
            downloads[k] = .failed(error.shownReason)
            return nil
        }
    }

    /// The state of a found subtitle's download; nil before one.
    public func download(of r: Mavio_Acquisition_V1_ScoredSubtitle) -> Download? {
        downloads[Self.key(r)]
    }

    /// Queues a manual transcription of the item's audio, translating into
    /// translateTo (defaulting to the profile's wanted languages).
    public func transcribe(translateTo: [String]? = nil, vocalSeparation: Bool = true) async -> String? {
        guard transcribable, transcription != .busy, transcription != .done else { return nil }
        transcription = .busy
        var request = Mavio_Acquisition_V1_TranscribeSubtitlesRequest()
        request.itemID = itemId
        request.vocalSeparation = vocalSeparation
        request.translateTo = (translateTo ?? wantedLanguages).map { lang in
            var spec = Mavio_Acquisition_V1_SubtitleLanguageSpec()
            spec.language = lang
            return spec
        }
        do {
            let jobId = try await model.client.call(
                serverId, Procedure.subtitles("TranscribeSubtitles"), request,
                as: Mavio_Acquisition_V1_TranscribeSubtitlesResponse.self
            ).jobID
            transcriptionJobId = jobId
            transcription = .done
            return jobId
        } catch is CancellationError {
            transcription = nil
            return nil
        } catch {
            transcription = .failed(error.shownReason)
            return nil
        }
    }

    /// A found subtitle's key among the results.
    public static func key(_ r: Mavio_Acquisition_V1_ScoredSubtitle) -> String {
        "\(r.provider)/\(r.subtitleID)"
    }

    /// The languages offered besides the profile's: the device's, English
    /// and others, such as the audio's, each once, by their primary tag.
    public static func languages(_ others: [String?]) -> [String] {
        var seen: [String] = []
        for tag in [Locale.current.language.languageCode?.identifier, "en"] + others {
            guard let tag, let code = primary(tag), !code.isEmpty, code != "und", !seen.contains(code) else {
                continue
            }
            seen.append(code)
        }
        return seen
    }

    /// A tag's primary language, its ISO 639-2 code made the two-letter one
    /// where there is one, as "eng" to "en".
    private static func primary(_ tag: String) -> String? {
        guard let code = Locale.Language(identifier: tag).languageCode else { return nil }
        return code.identifier(.alpha2) ?? code.identifier
    }

    /// A found subtitle's language as the providers' panels show it: its
    /// name, marked forced or for the hearing impaired.
    public static func languageLabel(_ r: Mavio_Acquisition_V1_ScoredSubtitle) -> String? {
        guard r.hasLanguage else { return nil }
        let l = r.language
        let name = languageName(l.language) ?? MavioStrings.itemsubsUnknown
        if l.forced { return MavioStrings.itemsubsForcedLanguage(language: name) }
        if l.hearingImpaired { return MavioStrings.itemsubsHiLanguage(language: name) }
        return name
    }

    /// A found subtitle's details on one line: its language, match,
    /// provider, uploader and format.
    public static func detail(_ r: Mavio_Acquisition_V1_ScoredSubtitle) -> String {
        [
            languageLabel(r), MavioStrings.itemsubsScore(percent: String(r.percent)), r.provider,
            r.uploader.isEmpty ? nil : r.uploader, r.format.isEmpty ? nil : r.format.uppercased(),
        ].compactMap(\.self).joined(separator: " · ")
    }

    /// A found subtitle's name: its first release name, else its ID.
    public static func name(_ r: Mavio_Acquisition_V1_ScoredSubtitle) -> String {
        r.releaseNames.first ?? r.subtitleID
    }
}
