import Foundation
import MavioDesign
import MavioKit

extension CreditJob {
    /// Whether the person acts.
    public var isCast: Bool { self == .actor || self == .guestStar }

    /// The job's name as the crew lists it, as the web UI's.
    public var label: String {
        switch self {
        case .actor: MavioStrings.creditsCast
        case .guestStar: MavioStrings.creditsGuestStars
        case .creator: MavioStrings.itemCreators
        case .director: MavioStrings.itemDirector
        case .writer: MavioStrings.itemWriters
        case .author: MavioStrings.creditsAuthors
        case .producer: MavioStrings.itemProducers
        case .composer: MavioStrings.itemMusic
        case .conductor: MavioStrings.creditsConductors
        case .lyricist: MavioStrings.creditsLyricists
        case .artist: MavioStrings.creditsArtists
        case .narrator: MavioStrings.creditsNarrators
        case .other: MavioStrings.creditsOther
        }
    }

    /// The crew's jobs in the order the credits list them.
    public static let crewOrder: [CreditJob] = [
        .creator, .director, .writer, .author, .producer, .composer, .conductor, .lyricist, .artist, .narrator, .other,
    ]
}

extension CreditEntry {
    /// What a card says the person did: the character played, else the job.
    public var shownRole: String? {
        if job.isCast { return role }
        return job == .other ? role.map(jobName) ?? job.label : job.label
    }
}

extension ExtraKind {
    /// What the extra is, as its card says.
    public var label: String {
        switch self {
        case .trailer: MavioStrings.extraTrailer
        case .clip: MavioStrings.extraClip
        case .behindTheScenes: MavioStrings.extraBehindTheScenes
        case .deletedScene: MavioStrings.extraDeletedScene
        case .interview: MavioStrings.extraInterview
        case .scene: MavioStrings.extraScene
        case .sample: MavioStrings.extraSample
        case .featurette: MavioStrings.extraFeaturette
        case .short: MavioStrings.extraShort
        case .other: MavioStrings.extraOther
        }
    }
}

extension Source {
    /// The resolution of the video, as "4K" or "1080p".
    public var resolution: String? {
        guard let v = video, v.height > 0 else { return nil }
        if v.width >= 3200 || v.height >= 2000 { return "4K" }
        if v.width >= 1800 || v.height >= 1000 { return "1080p" }
        if v.width >= 1200 || v.height >= 700 { return "720p" }
        return "\(v.height)p"
    }

    /// The dynamic range of the video when it is HDR.
    public var range: String? {
        switch video?.range {
        case .hdr10?: "HDR10"
        case .hdr10Plus?: "HDR10+"
        case .hlg?: "HLG"
        case .dolbyVision?: "Dolby Vision"
        default: nil
        }
    }

    /// The most channels of the audio, as "5.1" or "7.1", when it is surround.
    public var surround: String? {
        let most = audio.map(\.channels).max() ?? 0
        return most >= 8 ? "7.1" : most >= 6 ? "5.1" : nil
    }

    /// The container, by the file's extension, else the first format the
    /// probe named.
    public var format: String? {
        if let ext = fileName.flatMap({ URL(fileURLWithPath: $0).pathExtension }), !ext.isEmpty {
            return ext.uppercased()
        }
        return container?.split(separator: ",").first.map { $0.uppercased() }
    }

    /// The version's name: its own, else its resolution and range, else its
    /// container.
    public var versionName: String {
        if let name { return name }
        let parts = [resolution, range].compactMap(\.self)
        return parts.isEmpty ? format ?? serverName : parts.joined(separator: " ")
    }

    /// The size, as "4.2 GB".
    public var sizeText: String? {
        size.map { ByteCountFormatter.string(fromByteCount: Int64($0), countStyle: .file) }
    }
}

// MARK: Strings the server names by key (docs/clients.md §6.6)

/// A job's or task's kind as a key of the strings, an underscore before a
/// lowercase letter read as camelCase: "library.scan_folder" is
/// "library.scanFolder".
func kindKey(_ kind: String) -> String {
    var out = ""
    var underscore = false
    for c in kind {
        if underscore {
            underscore = false
            if c.isLowercase, c.isASCII {
                out += c.uppercased()
                continue
            }
            out.append("_")
        }
        if c == "_" { underscore = true } else { out.append(c) }
    }
    if underscore { out.append("_") }
    return out
}

extension Mavio_System_V1_Activity {
    /// The activity's title in the user's language, else the server's English.
    public var localizedTitle: String {
        guard let key = attributes["titleKey"], !key.isEmpty else { return title }
        var args: [String: String] = [:]
        var nested: [(String, String)] = []
        for (k, v) in attributes {
            if k.hasPrefix("titleArg.") {
                args[String(k.dropFirst("titleArg.".count))] = v
            } else if k.hasPrefix("titleArgKey.") {
                nested.append((String(k.dropFirst("titleArgKey.".count)), v))
            }
        }
        for (name, k) in nested {
            if let s = MavioStrings.keyed(k, args) { args[name] = s }
        }
        return MavioStrings.keyed(key, args) ?? title
    }
}

extension Mavio_System_V1_Task {
    /// The task's name in the user's language: a plugin's as the server gives
    /// it, the server's own by its kind.
    public var localizedName: String {
        (pluginID.isEmpty ? MavioStrings.keyed("taskName.\(kindKey(kind))", args) : nil) ?? name
    }

    /// The task's description in the user's language, as ``localizedName``.
    public var localizedDescription: String {
        (pluginID.isEmpty ? MavioStrings.keyed("taskDescription.\(kindKey(kind))", args) : nil) ?? description_p
    }
}

extension Mavio_System_V1_Job {
    /// The job's kind in the user's language, else as the server names it.
    public var localizedKind: String { MavioStrings.keyed("jobKind.\(kindKey(kind))", [:]) ?? kind }
}

extension LibraryEntry {
    /// The library's name: the server creates its libraries of collections
    /// and playlists named in English, which are named in the UI's language
    /// while they keep that name, as the web UI's.
    public var shownName: String {
        if kind == .collections && name == "Collections" { return MavioStrings.libraryCollections }
        if kind == .playlists && name == "Playlists" { return MavioStrings.libraryPlaylists }
        return name
    }

    /// Whether the library holds the collections or the playlists users
    /// curate, which have no hubs and show their items alone.
    public var isCurated: Bool { kind == .collections || kind == .playlists }
}

/// The crew's jobs the strings name, by TMDB's English name in lowercase.
private let jobNames: [String: @Sendable () -> String] = [
    "director": { MavioStrings.creditsJobDirector },
    "screenplay": { MavioStrings.creditsJobScreenplay },
    "writer": { MavioStrings.creditsJobWriter },
    "story": { MavioStrings.creditsJobStory },
    "novel": { MavioStrings.creditsJobNovel },
    "teleplay": { MavioStrings.creditsJobTeleplay },
    "characters": { MavioStrings.creditsJobCharacters },
    "producer": { MavioStrings.creditsJobProducer },
    "executive producer": { MavioStrings.creditsJobExecutiveProducer },
    "co-producer": { MavioStrings.creditsJobCoProducer },
    "associate producer": { MavioStrings.creditsJobAssociateProducer },
    "co-executive producer": { MavioStrings.creditsJobCoExecutiveProducer },
    "line producer": { MavioStrings.creditsJobLineProducer },
    "original music composer": { MavioStrings.creditsJobOriginalMusicComposer },
    "composer": { MavioStrings.creditsJobComposer },
    "music": { MavioStrings.creditsJobMusic },
    "editor": { MavioStrings.creditsJobEditor },
    "director of photography": { MavioStrings.creditsJobDirectorOfPhotography },
    "casting": { MavioStrings.creditsJobCasting },
    "production design": { MavioStrings.creditsJobProductionDesign },
    "art direction": { MavioStrings.creditsJobArtDirection },
    "costume design": { MavioStrings.creditsJobCostumeDesign },
    "set decoration": { MavioStrings.creditsJobSetDecoration },
    "makeup artist": { MavioStrings.creditsJobMakeupArtist },
    "visual effects supervisor": { MavioStrings.creditsJobVisualEffectsSupervisor },
    "sound designer": { MavioStrings.creditsJobSoundDesigner },
    "animation": { MavioStrings.creditsJobAnimation },
    "stunt coordinator": { MavioStrings.creditsJobStuntCoordinator },
    "assistant director": { MavioStrings.creditsJobAssistantDirector },
    "script supervisor": { MavioStrings.creditsJobScriptSupervisor },
    "music supervisor": { MavioStrings.creditsJobMusicSupervisor },
    "supervising sound editor": { MavioStrings.creditsJobSupervisingSoundEditor },
]

/// A crew member's job in the UI's language where the strings name it, else
/// as the metadata provider tells it.
public func jobName(_ role: String) -> String {
    jobNames[role.trimmingCharacters(in: .whitespaces).lowercased()]?() ?? role
}

/// A person's crew jobs on a title, joined with commas, each in the UI's
/// language where the strings name it.
public func jobNames(_ roles: String) -> String {
    roles.components(separatedBy: ", ").map(jobName).joined(separator: ", ")
}

/// A language's name in the UI's language, by its code; nil for none or
/// "und".
public func languageName(_ code: String?, locale: Locale = .current) -> String? {
    guard let code, !code.isEmpty, code != "und" else { return nil }
    return locale.localizedString(forLanguageCode: code) ?? code
}

/// A track's name, as the web UI's: its language, then its title, a title
/// that only names the language, as "English", left out; its index without
/// either.
public func trackName(language code: String?, title: String?, index: Int32) -> String {
    let language = languageName(code)
    let trimmed = title?.trimmingCharacters(in: .whitespaces) ?? ""
    let names = [language, languageName(code, locale: Locale(identifier: "en"))].compactMap { $0?.lowercased() }
    let shownTitle = names.contains(trimmed.lowercased()) ? "" : trimmed
    let name = [language ?? "", shownTitle].filter { !$0.isEmpty }.joined(separator: " · ")
    return name.isEmpty ? "#\(index)" : name
}

extension SubtitleTrack {
    /// The track's details in subtitle pickers, as the web UI's: its
    /// format, whether it is forced, and the translator of a translation.
    public var detail: String {
        [
            format.uppercased(), forced ? MavioStrings.subtitlesForced : nil,
            translator.map { MavioStrings.playerTranslatedBy(translator: $0) },
        ]
        .compactMap(\.self).joined(separator: " · ")
    }
}

extension Error {
    /// What to tell the user of a call that failed: that the server cannot
    /// be reached when the call never reached it, rather than the core's
    /// own reason, else what the server or the core told.
    public var shownReason: String {
        if case .Unreachable = self as? CoreError { return MavioStrings.authUnreachable }
        return reason
    }
}
