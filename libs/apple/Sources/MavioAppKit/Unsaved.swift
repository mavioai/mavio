#if os(macOS)
    import AppKit
    import MavioDesign

    // Leaving a form or an editing dialog whose changes are not saved asks
    // first, as the web UI's (docs/clients.md §6): back, returning to a
    // place's first page, closing the settings, and a dialog's Cancel,
    // Escape and television mode's back. A save that succeeds leaves
    // without asking, as nothing is changed once it is saved.

    /// A page or dialog holding a form whose changes may not be saved yet.
    @MainActor
    public protocol UnsavedChanges: AnyObject {
        /// Whether the form holds changes not saved.
        var hasUnsavedChanges: Bool { get }
    }

    extension NSViewController {
        /// Whether this controller, or a page it holds, as those below the
        /// top of a stack, has changes not saved.
        public var holdsUnsavedChanges: Bool {
            if (self as? UnsavedChanges)?.hasUnsavedChanges == true { return true }
            if let nav = self as? NavigationController, nav.pages.contains(where: \.holdsUnsavedChanges) {
                return true
            }
            return children.contains { $0.holdsUnsavedChanges }
        }
    }

    /// Runs leave at once when nothing changed; else asks first, in an
    /// alert over window, whether to discard the changes, and runs leave
    /// once they are discarded.
    @MainActor
    public func confirmDiscarding(_ changed: Bool, in window: NSWindow?, leave: @escaping @MainActor () -> Void) {
        guard changed else {
            leave()
            return
        }
        let alert = NSAlert()
        alert.messageText = MavioStrings.unsavedTitle
        alert.informativeText = MavioStrings.unsavedMessage
        alert.alertStyle = .warning
        alert.addButton(withTitle: MavioStrings.unsavedDiscard).hasDestructiveAction = true
        alert.addButton(withTitle: MavioStrings.actionCancel)
        guard let window else {
            if alert.runModal() == .alertFirstButtonReturn { leave() }
            return
        }
        alert.beginSheetModal(for: window) { response in
            if response == .alertFirstButtonReturn { MainActor.assumeIsolated { leave() } }
        }
    }

    extension NavigationController {
        /// Returns to the page below the top one as the user asks, first
        /// asking whether to discard the top page's changes not saved.
        public func back(animated: Bool = true) {
            guard canPop else { return }
            confirmDiscarding(top.holdsUnsavedChanges, in: view.window) { [weak self] in
                self?.pop(animated: animated)
            }
        }

        /// Returns to the root as the user asks, first asking whether to
        /// discard the changes not saved of the pages above it.
        public func backToRoot(animated: Bool = true) {
            guard canPop else { return }
            let changed = pages.dropFirst().contains { $0.holdsUnsavedChanges }
            confirmDiscarding(changed, in: view.window) { [weak self] in
                self?.popToRoot(animated: animated)
            }
        }
    }
#endif
