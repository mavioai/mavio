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
        return job == .other ? role ?? job.label : job.label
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
