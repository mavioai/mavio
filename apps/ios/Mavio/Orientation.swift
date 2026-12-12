import UIKit

/// The orientations the app's windows may turn to: on an iPhone the app
/// stands upright and only the player turns, to landscape unless its button
/// turned it upright for that playback (docs/clients.md §6.5); an iPad turns
/// freely.
@MainActor
enum Orientation {
    /// Whether the app runs on an iPhone, whose orientation the app chooses.
    static var phone: Bool { UIDevice.current.userInterfaceIdiom == .phone }

    /// What the windows may turn to now, which the app's delegate answers.
    private(set) static var mask: UIInterfaceOrientationMask = phone ? .portrait : .all

    /// Lets the windows turn only to mask, turning them now if they show
    /// another orientation.
    static func set(_ mask: UIInterfaceOrientationMask) {
        guard phone, mask != self.mask else { return }
        self.mask = mask
        for scene in UIApplication.shared.connectedScenes.compactMap({ $0 as? UIWindowScene }) {
            var controller = scene.keyWindow?.rootViewController
            while let c = controller {
                c.setNeedsUpdateOfSupportedInterfaceOrientations()
                controller = c.presentedViewController
            }
            scene.requestGeometryUpdate(.iOS(interfaceOrientations: mask)) { _ in }
        }
    }

    /// Whether the windows show upright.
    static var portrait: Bool {
        UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.interfaceOrientation }.first?
            .isPortrait ?? true
    }
}
