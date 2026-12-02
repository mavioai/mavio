import Foundation
import MavioKit
import Observation

/// The automatic search of a movie, episode or JAV work the library has no file
/// for, as the details of the web UI queue it (useWantedSearch): searching
/// while the request is sent and then until the movie's or series' last
/// search time passes the one before, read again every few seconds, or for
/// two minutes at most; the error when the search could not be queued.
@MainActor
@Observable
public final class ItemSearch {
    /// How often the last search time is read again while searching.
    public static let poll: Duration = .seconds(3)
    /// How long a search shows searching at most.
    public static let wait: Duration = .seconds(120)

    /// A search not started.
    public init() {}

    /// Whether a search is queued and has not ended.
    public private(set) var searching = false
    /// Why the last search could not be queued.
    public private(set) var failure: String?

    @ObservationIgnored private var task: Task<Void, Never>?

    /// Queues a search for an item of a server; wanted is the movie or
    /// the episode's series, whose last search time tells when it ran.
    public func search(_ model: AppModel, serverId: String, itemId: String, wanted: String) {
        guard !searching else { return }
        searching = true
        failure = nil
        task = Task { [weak self] in
            let from = await Self.lastSearch(model, serverId: serverId, itemId: wanted)
            var request = Mavio_Acquisition_V1_SearchWantedRequest()
            request.itemIds = [itemId]
            do {
                _ = try await model.client.call(
                    serverId, Procedure.wanted("SearchWanted"), request,
                    as: Mavio_Acquisition_V1_SearchWantedResponse.self)
            } catch {
                guard !Task.isCancelled else { return }
                self?.failure = error.reason
                self?.searching = false
                return
            }
            let clock = ContinuousClock()
            let end = clock.now + Self.wait
            while clock.now < end {
                try? await Task.sleep(for: Self.poll)
                if Task.isCancelled { return }
                if let last = await Self.lastSearch(model, serverId: serverId, itemId: wanted),
                    last > from ?? .distantPast
                {
                    break
                }
            }
            self?.searching = false
        }
    }

    /// Stops following the search, as its screen closes.
    public func cancel() {
        task?.cancel()
        task = nil
        searching = false
    }

    /// The last search time of a movie or series; nil when never, or when
    /// it cannot be read.
    private static func lastSearch(_ model: AppModel, serverId: String, itemId: String) async -> Date? {
        var request = Mavio_Acquisition_V1_GetWantedRequest()
        request.itemID = itemId
        guard
            let response = try? await model.client.call(
                serverId, Procedure.wanted("GetWanted"), request, as: Mavio_Acquisition_V1_GetWantedResponse.self),
            response.wanted.hasLastSearchTime
        else { return nil }
        return response.wanted.lastSearchTime.date
    }
}
