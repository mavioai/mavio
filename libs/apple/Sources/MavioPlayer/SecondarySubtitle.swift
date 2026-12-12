import Foundation

/// The secondary subtitle (docs/clients.md §6.5): a text subtitle in
/// another language whose lines the players draw under the subtitle
/// chosen, in the size and color the user's subtitle style gives it.
public protocol SecondaryLines: Sendable {
    /// The text showing at a time of the source, in seconds; nil for none.
    func text(at time: TimeInterval) -> String?
}
