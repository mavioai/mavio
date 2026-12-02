import Foundation
import MavioDesign
import MavioKit

extension AppModel {
    /// Whether JAV is available on server, whether its user is allowed adult
    /// content, where it appears for them and whether this device hides it
    /// (docs/jav.md §10.3).
    public func adultState(_ server: ServerRecord) async throws -> Mavio_Jav_V1_GetStateResponse {
        try await client.call(
            server.id, Procedure.jav("GetState"), Mavio_Jav_V1_GetStateRequest(),
            as: Mavio_Jav_V1_GetStateResponse.self)
    }

    /// Whether the settings show Adult Content for server: while it has JAV
    /// and allows its user adult content; false when it does not say.
    public func showsAdultSettings(_ server: ServerRecord) async -> Bool {
        guard let state = try? await adultState(server) else { return false }
        return state.available && state.allowed
    }

    /// Sets where adult content appears for the user of server, then
    /// reloads what the app shows of it.
    public func setAdultPlacement(_ server: ServerRecord, _ placement: Mavio_Jav_V1_AdultPlacement) async throws {
        var request = Mavio_Jav_V1_SetAdultPlacementRequest()
        request.placement = placement
        _ = try await client.call(
            server.id, Procedure.jav("SetAdultPlacement"), request, as: Mavio_Jav_V1_SetAdultPlacementResponse.self)
        bump(server.id)
    }

    /// Hides or shows adult content on the device of a session of server,
    /// this device when sessionId is nil, then reloads what the app shows
    /// of it: only an administrator shows it again.
    public func setAdultHidden(_ server: ServerRecord, sessionId: String? = nil, hidden: Bool) async throws {
        var request = Mavio_Jav_V1_SetDeviceHiddenRequest()
        if let sessionId { request.sessionID = sessionId }
        request.hidden = hidden
        _ = try await client.call(
            server.id, Procedure.jav("SetDeviceHidden"), request, as: Mavio_Jav_V1_SetDeviceHiddenResponse.self)
        bump(server.id)
    }
}

/// Where adult content appears for the user, as the settings offer it, in
/// their order: Hidden, Separately (the default) and With Everything Else.
public enum AdultPlacementChoice: CaseIterable, Hashable, Sendable {
    case hidden, separate, mixed

    /// The choice of a placement the server tells.
    public init(_ placement: Mavio_Jav_V1_AdultPlacement) {
        switch placement {
        case .hidden: self = .hidden
        case .mixed: self = .mixed
        default: self = .separate
        }
    }

    /// The placement the server takes.
    public var placement: Mavio_Jav_V1_AdultPlacement {
        switch self {
        case .hidden: .hidden
        case .separate: .unspecified
        case .mixed: .mixed
        }
    }

    /// The choice's name.
    public var title: String {
        switch self {
        case .hidden: MavioStrings.settingsAdultHidden
        case .separate: MavioStrings.settingsAdultSeparate
        case .mixed: MavioStrings.settingsAdultMixed
        }
    }

    /// What the choice means, nil for Hidden.
    public var detail: String? {
        switch self {
        case .hidden: nil
        case .separate: MavioStrings.settingsAdultSeparateDetail
        case .mixed: MavioStrings.settingsAdultMixedDetail
        }
    }
}
