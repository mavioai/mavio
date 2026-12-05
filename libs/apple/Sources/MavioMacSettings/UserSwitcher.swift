#if os(macOS)
    import AppKit
    import MavioMac

    /// Switches the user signed in, as the web UI's user menu and settings
    /// do (docs/accounts.md §3.6, §4.4): to another user of the standalone
    /// server signed in to, or to another member of the Mavio account's
    /// Home. A user with a PIN is asked for it on the PIN pad, and a member
    /// of the Home for its password once mavio.dev asks for it, in a dialog
    /// (libs/design/components.md, Editing Surfaces); both are sheets of the
    /// page's window. It keeps itself while either is shown.
    @MainActor
    public final class UserSwitcher {
        /// Whether a switch is under way, which the page shows.
        public private(set) var busy = false { didSet { onBusy?(busy) } }
        /// What a page shows as busy changes.
        public var onBusy: (@MainActor (Bool) -> Void)?
        /// What a page shows when a switch asking nothing failed.
        public var onFailure: (@MainActor (String) -> Void)?
        /// What runs once switched.
        public var onSwitched: (@MainActor () -> Void)?
        private let model: AppModel
        private let theme: Theme
        private weak var page: NSViewController?
        private var pad: PinPadController?
        private var dialog: EditDialog?
        private var field: NSSecureTextField?
        private var watcher: FieldWatcher?
        /// Itself while the pad or the dialog shows.
        private var shown: UserSwitcher?

        /// Switching with model, its sheets over page.
        public init(model: AppModel, theme: Theme, page: NSViewController) {
            self.model = model
            self.theme = theme
            self.page = page
        }

        /// Switches to user, asking for its PIN first when it has one.
        public func choose(_ user: SwitchableUser) {
            guard !user.current, !busy else { return }
            if user.hasPin {
                askPin(user)
            } else {
                switchTo(user, pin: nil, password: nil)
            }
        }

        private func askPin(_ user: SwitchableUser) {
            guard let page else { return }
            let pad = PinPadController(theme: theme, name: user.name) { [weak self] pin in
                self?.switchTo(user, pin: pin, password: nil)
            } cancel: { [weak self] in
                self?.close()
            }
            self.pad = pad
            shown = self
            page.presentAsSheet(pad)
        }

        /// Asks for user's password, as mavio.dev asks after too many wrong
        /// PINs: why, the field, and Cancel and Switch User.
        private func askPassword(_ user: SwitchableUser) {
            guard let page else { return }
            let field = NSSecureTextField()
            field.placeholderString = MavioStrings.authPassword
            field.bezelStyle = .roundedBezel
            field.translatesAutoresizingMaskIntoConstraints = false
            field.setAccessibilityLabel(MavioStrings.authPassword)
            let submit: @MainActor () -> Void = { [weak self, weak field] in
                guard let self, let field, !field.stringValue.isEmpty, !busy else { return }
                switchTo(user, pin: nil, password: field.stringValue)
            }
            let dialog = EditDialog(
                title: MavioStrings.authEnterPassword(name: user.name), saveTitle: MavioStrings.authSwitchUser,
                theme: theme, save: submit)
            dialog.onCancel = { [weak self] in self?.finish() }
            let box = FocusField(field, theme: theme)
            box.widthAnchor.constraint(equalToConstant: 240).isActive = true
            dialog.setFields(
                [
                    SettingsParts.text(
                        MavioStrings.authTooManyPinsPassword, color: theme.colors.textSecondary, theme: theme),
                    FormRow(MavioStrings.authPassword, accessory: box, theme: theme),
                ])
            watcher = FieldWatcher(field, onChange: { [weak dialog] text in dialog?.validate(!text.isEmpty) }) {
                submit()
            }
            dialog.validate(false)
            self.field = field
            self.dialog = dialog
            shown = self
            dialog.present(over: page)
            // Typing starts at once with a pointer; television mode's focus
            // moves to it, and select starts typing.
            if !theme.isTV {
                DispatchQueue.main.async { [weak field] in field?.window?.makeFirstResponder(field) }
            }
        }

        private func switchTo(_ user: SwitchableUser, pin: String?, password: String?) {
            busy = true
            pad?.busy = true
            pad?.error = nil
            dialog?.update(busy: true, failure: nil)
            Task { [weak self, model] in
                do {
                    try await model.switchTo(user, pin: pin, password: password)
                    guard let self else { return }
                    busy = false
                    close()
                    onSwitched?()
                } catch {
                    guard let self else { return }
                    busy = false
                    pad?.busy = false
                    if error.asksPassword {
                        // After too many wrong PINs, mavio.dev asks for the
                        // password.
                        closePad()
                        if dialog == nil { askPassword(user) } else { dialog?.update(busy: false, failure: nil) }
                    } else if let pad {
                        pad.error = error.switchFailure
                    } else if let dialog {
                        dialog.update(busy: false, failure: error.switchFailure)
                    } else {
                        onFailure?(error.switchFailure)
                    }
                }
            }
        }

        private func closePad() {
            if let pad { pad.presentingViewController?.dismiss(pad) }
            pad = nil
        }

        /// Closes the pad or the dialog.
        private func close() {
            closePad()
            dialog?.close()
            finish()
        }

        private func finish() {
            dialog = nil
            field = nil
            watcher = nil
            if pad == nil { shown = nil }
        }
    }
#endif
