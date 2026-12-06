import Foundation
import MavioDesign
import MavioKit

/// The rows a television's search shows a server's results in, in their
/// order, before the server's people (docs/tv.md §6.4).
public enum SearchKind: CaseIterable, Sendable {
    /// Movies, JAV's among them.
    case movies
    case series
    case episodes
    /// Every other kind: videos, music, books, photo albums, collections,
    /// playlists.
    case more

    /// The row a card of kind goes in.
    public init(_ kind: CardKind) {
        switch kind {
        case .movie, .jav: self = .movies
        case .series: self = .series
        case .episode: self = .episodes
        default: self = .more
        }
    }

    /// The row's title.
    public var title: String {
        switch self {
        case .movies: MavioStrings.searchMovies
        case .series: MavioStrings.searchSeries
        case .episodes: MavioStrings.searchEpisodes
        case .more: MavioStrings.searchMore
        }
    }

    /// The row's title for a server's results, naming the server when
    /// there are several.
    public func title(server: String, several: Bool) -> String {
        several ? MavioStrings.searchKindOn(kind: title, server: server) : title
    }

    /// Whether the row's cards are wide thumbnails, as episodes', rather
    /// than posters: every card of a row has one shape.
    public var wide: Bool { self == .episodes }

    /// The cards in rows by kind, in order, keeping their order within
    /// each; a kind with none has no row.
    public static func rows(_ cards: [Card]) -> [(kind: SearchKind, cards: [Card])] {
        let grouped = Dictionary(grouping: cards) { SearchKind($0.kind) }
        return allCases.compactMap { kind in grouped[kind].map { (kind, $0) } }
    }
}

extension DiscoveredTitle {
    /// Whether a television's search offers the title to discover: it has
    /// a poster, and at least 5 votes or a popularity of at least 3
    /// (docs/tv.md §6.4).
    public var offeredOnTelevision: Bool {
        !posterURL.isEmpty && (voteCount >= 5 || popularity >= 3)
    }
}
