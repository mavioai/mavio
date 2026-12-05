#if os(macOS)
    import AppKit
    import MavioMac

    /// A dialog of the folders of the server's file system and of its rclone
    /// remotes, to walk and choose one from, as the libraries' picker: the
    /// folder shown, its parent and its folders, and the button choosing it.
    @MainActor
    final class FolderPickerDialog {
        private let model: AppModel
        private let server: ServerRecord
        private let chosen: [String]
        private let choose: @MainActor (String) -> Void
        private let theme: Theme
        private let dialog: Dialog
        private var path = ""
        private var here = ""
        private var above = ""
        private var folders: [(path: String, name: String)]?
        private var failure: String?
        private var loading: Task<Void, Never>?
        private let chooseButton: MavioButton

        /// A picker of the folders of server, those already chosen not to
        /// be chosen again, its button labelled label and calling choose
        /// with the folder shown.
        init(
            model: AppModel, server: ServerRecord, chosen: [String], label: String, theme: Theme,
            choose: @escaping @MainActor (String) -> Void
        ) {
            self.model = model
            self.server = server
            self.chosen = chosen
            self.choose = choose
            self.theme = theme
            dialog = Dialog(title: MavioStrings.librariesBrowse, width: 560, height: 520, theme: theme)
            chooseButton = MavioButton(label, kind: .primary, theme: theme)
            chooseButton.onPress = { [weak self] in
                guard let self else { return }
                self.choose(self.here)
                self.dialog.close()
            }
            dialog.onClose = { [weak self] in self?.loading?.cancel() }
            dialog.setButtons(
                trailing: [
                    MavioButton(MavioStrings.actionCancel, kind: .secondary, theme: theme) { [weak self] in
                        self?.dialog.close()
                    },
                    chooseButton,
                ])
        }

        /// Shows the picker over page, at the roots.
        func present(over page: NSViewController) {
            dialog.present(over: page)
            go(to: "")
        }

        private var remote: Bool { path.hasPrefix("remote:") }

        private func go(to path: String) {
            self.path = path
            loading?.cancel()
            loading = Task { [weak self] in await self?.load() }
        }

        private func render() {
            chooseButton.isEnabled = !here.isEmpty && !chosen.contains(here)
            let hereLabel = NSTextField.label(
                here.isEmpty ? MavioStrings.librariesRoots : here, theme.fonts.callout,
                color: theme.colors.textSecondary, lines: 0, selectable: true)
            var rows: [NSView] = []
            if !here.isEmpty {
                let back = NSStackView.horizontal(
                    [
                        IconView("back", size: 18, color: theme.colors.accentText),
                        NSTextField.label(
                            MavioStrings.librariesParentFolder, theme.isTV ? theme.fonts.headline : theme.fonts.body,
                            color: theme.colors.accentText),
                    ], spacing: MavioSpacing.s12)
                let above = above
                rows.append(ContentRow(back, chevron: false, theme: theme) { [weak self] in self?.go(to: above) })
            }
            for f in folders ?? [] {
                let label = NSStackView.horizontal(
                    [
                        IconView("folder", size: 18, color: theme.colors.textSecondary),
                        NSTextField.label(
                            f.name, theme.isTV ? theme.fonts.headline : theme.fonts.body,
                            color: theme.colors.textPrimary),
                    ], spacing: MavioSpacing.s12)
                rows.append(ContentRow(label, theme: theme) { [weak self] in self?.go(to: f.path) })
            }
            var views: [NSView] = [hereLabel, FormSection(rows: rows, theme: theme)]
            if let failure {
                views.append(
                    NSTextField.label(
                        failure, theme.fonts.callout, color: theme.colors.danger, lines: 0, selectable: true))
            } else if folders?.isEmpty == true {
                views.append(
                    NSTextField.label(
                        MavioStrings.librariesNoFolders, theme.fonts.callout, color: theme.colors.textSecondary))
            } else if folders == nil {
                let spinner = LoadingView()
                spinner.heightAnchor.constraint(equalToConstant: 44).isActive = true
                views.append(spinner)
            }
            dialog.setContent(views)
        }

        private func load() async {
            folders = nil
            failure = nil
            render()
            do {
                if remote {
                    var request = Mavio_Storage_V1_ListFoldersRequest()
                    request.path = path
                    let r = try await model.call(
                        server, Procedure.storage("ListFolders"), request,
                        as: Mavio_Storage_V1_ListFoldersResponse.self)
                    here = path
                    above = Self.remoteParent(path)
                    folders = r.folders.map { f in
                        let cut = f.lastIndex(of: "/") ?? f.lastIndex(of: ":") ?? f.startIndex
                        return (f, cut == f.startIndex ? f : String(f[f.index(after: cut)...]))
                    }
                } else {
                    var request = Mavio_System_V1_ListDirectoryRequest()
                    request.path = path
                    let r = try await model.call(
                        server, Procedure.system("ListDirectory"), request,
                        as: Mavio_System_V1_ListDirectoryResponse.self)
                    here = r.path
                    above = r.parent
                    var list = r.entries.filter(\.isDir).map { (path: $0.path, name: $0.name) }
                    if path.isEmpty { list += await remotes() }
                    folders = list
                }
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            render()
        }

        /// The roots of the rclone remotes, when the server reaches rclone.
        private func remotes() async -> [(path: String, name: String)] {
            guard
                let status = try? await model.call(
                    server, Procedure.storage("GetStatus"), Mavio_Storage_V1_GetStatusRequest(),
                    as: Mavio_Storage_V1_GetStatusResponse.self), status.available,
                let r = try? await model.call(
                    server, Procedure.storage("ListRemotes"), Mavio_Storage_V1_ListRemotesRequest(),
                    as: Mavio_Storage_V1_ListRemotesResponse.self)
            else { return [] }
            return r.remotes.map { ("remote:\($0.name):", "remote:\($0.name):") }
        }

        /// The folder above a remote's: the remote's root, or the roots
        /// above it.
        private static func remoteParent(_ path: String) -> String {
            let rest = path.dropFirst("remote:".count)
            guard let colon = rest.firstIndex(of: ":") else { return "" }
            let inside = rest[rest.index(after: colon)...]
            if inside.isEmpty { return "" }
            if let slash = path.lastIndex(of: "/") { return String(path[..<slash]) }
            return String(path[...colon])
        }
    }
#endif
