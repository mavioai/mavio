#if os(macOS)
    import AppKit

    /// The form of an entry of a list, opened over its page as the web UI's
    /// (libs/design/components.md): a dialog for a few fields, a wider and
    /// taller sheet for many. Its fields in a group, what failed under
    /// them, and at its foot Remove, once saved, apart from Cancel and Save;
    /// Remove asks in an alert before it removes. The page keeps what the form
    /// holds and lays its fields out again with setFields.
    @MainActor
    public final class EditDialog {
        private let dialog: Dialog
        private let theme: Theme
        private let saveButton: MavioButton
        private let saveTitle: String
        private let removeButton: MavioButton?
        private let failureLabel: NSTextField
        private var valid = true
        private var busy = false
        private var closing = false
        /// What closing it without saving does, as Cancel and Escape.
        public var onCancel: (@MainActor () -> Void)?
        /// Whether the form holds changes not saved, which Cancel and Escape
        /// ask to discard first.
        public var unsaved: (@MainActor () -> Bool)? {
            get { dialog.unsaved }
            set { dialog.unsaved = newValue }
        }

        /// The form titled title, a sheet when sheet; save labelled
        /// saveTitle, and remove when the entry is saved, asking first with
        /// removeTitle and removeMessage; extra buttons before Cancel.
        public init(
            title: String, sheet: Bool = false, saveTitle: String = MavioStrings.actionSave, theme: Theme,
            extra: [MavioButton] = [], save: @escaping @MainActor () -> Void,
            remove: (@MainActor () -> Void)? = nil, removeTitle: String = MavioStrings.rulesRemoveTitle,
            removeMessage: String? = nil
        ) {
            self.theme = theme
            self.saveTitle = saveTitle
            dialog = Dialog(title: title, width: sheet ? 640 : 520, theme: theme)
            saveButton = MavioButton(saveTitle, kind: .primary, theme: theme, action: save)
            failureLabel = .label("", theme.fonts.callout, color: theme.colors.danger, lines: 0, selectable: true)
            failureLabel.isHidden = true
            let cancel = MavioButton(MavioStrings.actionCancel, kind: .secondary, theme: theme)
            if let remove {
                let button = MavioButton(MavioStrings.rulesRemove, kind: .destructive, theme: theme)
                button.onPress = { [weak button] in
                    let alert = NSAlert()
                    alert.messageText = removeTitle
                    alert.informativeText = removeMessage ?? ""
                    alert.alertStyle = .warning
                    alert.addButton(withTitle: MavioStrings.rulesRemove).hasDestructiveAction = true
                    alert.addButton(withTitle: MavioStrings.actionCancel)
                    guard let window = button?.window else {
                        if alert.runModal() == .alertFirstButtonReturn { remove() }
                        return
                    }
                    alert.beginSheetModal(for: window) { response in
                        if response == .alertFirstButtonReturn { MainActor.assumeIsolated { remove() } }
                    }
                }
                removeButton = button
            } else {
                removeButton = nil
            }
            dialog.setButtons(leading: removeButton.map { [$0] } ?? [], trailing: extra + [cancel, saveButton])
            cancel.onPress = { [weak self] in self?.dismiss() }
            dialog.onClose = { [weak self] in
                guard let self, !self.closing else { return }
                self.onCancel?()
            }
        }

        /// Lays out the fields as rows of a group, with views below it.
        public func setFields(_ rows: [NSView], below: [NSView] = []) {
            dialog.setContent([FormSection(rows: rows, theme: theme)] + below + [failureLabel])
        }

        /// Shows whether the form may be saved, without laying it out
        /// again while it is typed in.
        public func validate(_ valid: Bool) {
            self.valid = valid
            restyle()
        }

        /// Shows whether the form is being written, and why writing it
        /// failed.
        public func update(busy: Bool, failure: String?) {
            self.busy = busy
            failureLabel.stringValue = failure ?? ""
            failureLabel.isHidden = failure == nil
            restyle()
        }

        private func restyle() {
            saveButton.title = busy ? "…" : saveTitle
            saveButton.isEnabled = valid && !busy
            removeButton?.isEnabled = !busy
        }

        /// Shows the form over page.
        public func present(over page: NSViewController) {
            dialog.present(over: page)
        }

        /// Closes the form once its entry is written or removed.
        public func close() {
            closing = true
            dialog.close()
        }

        /// Closes the form without saving, asking first while it holds
        /// changes not saved.
        private func dismiss() {
            dialog.cancel()
        }
    }
#endif
