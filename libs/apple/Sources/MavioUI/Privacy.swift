import MavioKit
import SwiftUI

/// Whether a server the user is signed in to shows them a JAV library,
/// which the server lists only to those allowed adult content
/// (docs/jav.md §10).
@MainActor
public func showsAdult(_ model: AppModel) async -> Bool {
    for server in model.signedInServers {
        if let list = try? await model.client.libraries(serverId: server.id).libraries,
            list.contains(where: { $0.kind == .jav })
        {
            return true
        }
    }
    return false
}

extension View {
    /// Blurs the view while `hidden`, as when the app leaves the
    /// foreground with adult libraries shown, so that the app switcher's
    /// preview shows none of it.
    public func privacyCover(_ hidden: Bool) -> some View {
        blur(radius: hidden ? 40 : 0, opaque: true)
            .overlay {
                if hidden { Rectangle().fill(.regularMaterial).ignoresSafeArea() }
            }
    }
}
