import Foundation

/// When the card of the next episode shows and when it starts the next,
/// as the web UI's (docs/tv.md §7): from the credits, the item's outro
/// segment, counting down 15 seconds, else 25 seconds before the end,
/// starting the next at the end.
public struct UpNext: Equatable, Sendable {
    /// How far before the end the card shows, the server knowing no credits.
    public static let fallback: TimeInterval = 25
    /// How long the card counts down from the credits before it starts the next.
    public static let countdown: TimeInterval = 15

    /// The item's length.
    public let duration: TimeInterval
    /// Where the card shows; infinity when it never does, as for a short item.
    public let showsAt: TimeInterval
    /// Where the next starts; the end without known credits.
    public let startsAt: TimeInterval

    /// The timing of an item duration long whose credits start at credits,
    /// nil when the server knows none.
    public init(duration: TimeInterval, credits: TimeInterval?) {
        self.duration = duration
        if let credits, credits < duration {
            showsAt = credits
        } else if duration > Self.fallback * 4 {
            showsAt = duration - Self.fallback
        } else {
            showsAt = .infinity
        }
        startsAt = credits.map { min($0 + Self.countdown, duration) } ?? duration
    }

    /// Whether the card shows at position.
    public func shows(at position: TimeInterval) -> Bool {
        duration > 0 && position >= showsAt && position < duration
    }

    /// Whether the next starts at position before the item ends, as the
    /// countdown runs out within the credits.
    public func starts(at position: TimeInterval) -> Bool {
        startsAt < duration && position >= startsAt
    }

    /// The countdown's seconds at position.
    public func seconds(at position: TimeInterval) -> Int {
        max(Int((startsAt - position).rounded(.up)), 0)
    }
}
