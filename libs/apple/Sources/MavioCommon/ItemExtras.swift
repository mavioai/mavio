import Foundation
import MavioKit

/// What the players take from the server's item that the core's details
/// leave out, as the web UI's: where the credits start, from the item's
/// outro segment, and its sources' chapters' images and external subtitle
/// files (docs/tv.md §7).
public struct ItemExtras: Sendable {
    /// Where the credits start, in seconds; nil when the server knows no outro.
    public let credits: TimeInterval?
    /// The absolute URL of each chapter's image by source, nil for a
    /// chapter without one.
    let chapterImages: [String: [String?]]
    /// The index of the stream read from each external subtitle file, by
    /// source.
    let subtitleFiles: [String: [String: Int32]]

    /// Nothing known: no credits, no chapter images.
    public static let none = ItemExtras(credits: nil, chapterImages: [:], subtitleFiles: [:])

    /// The URL of the image of the chapter at index of the source sourceId,
    /// at most width points wide, as the web UI's; nil without one.
    public func chapterImage(source sourceId: String?, index: Int, width: Int) -> String? {
        guard let sourceId, let images = chapterImages[sourceId], images.indices.contains(index),
            let url = images[index]
        else { return nil }
        return "\(url)\(url.contains("?") ? "&" : "?")maxWidth=\(width)"
    }

    /// The index of the stream of the source sourceId read from the
    /// subtitle file at path.
    public func subtitleStream(source sourceId: String?, path: String) -> Int32? {
        sourceId.flatMap { subtitleFiles[$0]?[path] }
    }
}

extension AppModel {
    /// The extras of an item of a server; none when the server cannot say.
    public func itemExtras(serverId: String, itemId: String) async -> ItemExtras {
        var request = Mavio_Library_V1_GetItemRequest()
        request.id = itemId
        guard
            let r = try? await client.call(
                serverId, Procedure.items("GetItem"), request, as: Mavio_Library_V1_GetItemResponse.self)
        else { return .none }
        let base = server(serverId).map { $0.address.hasSuffix("/") ? String($0.address.dropLast()) : $0.address }
        func absolute(_ path: String) -> String? {
            if path.isEmpty { return nil }
            if path.contains("://") { return path }
            guard let base else { return nil }
            return base + "/" + path.drop { $0 == "/" }
        }
        let outro = r.segments.first { $0.kind == .outro && $0.hasStart }
        var images: [String: [String?]] = [:]
        var files: [String: [String: Int32]] = [:]
        for s in r.mediaSources {
            images[s.id] = s.chapters.map { $0.hasImage_p ? absolute($0.imageURL) : nil }
            var paths: [String: Int32] = [:]
            for stream in s.streams where stream.kind == .subtitle && !stream.externalPath.isEmpty {
                paths[stream.externalPath] = stream.index
            }
            files[s.id] = paths
        }
        return ItemExtras(
            credits: outro.map { TimeInterval($0.start.seconds) + TimeInterval($0.start.nanos) / 1e9 },
            chapterImages: images, subtitleFiles: files)
    }
}
