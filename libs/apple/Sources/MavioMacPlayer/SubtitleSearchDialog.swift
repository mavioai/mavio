#if os(macOS)
    import AppKit
    import MavioMac

    /// The search of the providers' subtitles of the item playing, from the
    /// subtitles' menu of the player's window, as the web player's: the
    /// language to search in — the profile's missing ones, the device's,
    /// English and the audio's — and what was found, best first, each
    /// downloaded with its button; a subtitle downloaded plays on at once.
    @MainActor
    final class SubtitleSearchDialog {
        private let dialog: Dialog
        private let search: SubtitleSearch
        private let languages: [String]
        private let downloaded: @MainActor (String) -> Void
        private var observer: Observer?
        private var task: Task<Void, Never>?
        private var retained: SubtitleSearchDialog?

        /// The search of the item named title; downloaded is told the path
        /// of each subtitle downloaded.
        init(
            search: SubtitleSearch, title: String, languages: [String], theme: Theme,
            downloaded: @escaping @MainActor (String) -> Void
        ) {
            self.search = search
            self.languages = languages
            self.downloaded = downloaded
            dialog = Dialog(title: MavioStrings.itemsubsSearchTitle(name: title), width: 640, height: 560, theme: theme)
            let close = MavioButton(MavioStrings.actionClose, kind: .secondary, theme: theme) { [weak self] in
                self?.close()
            }
            dialog.setButtons(trailing: [close])
        }

        /// Shows the dialog over presenter, searching at once.
        func present(over presenter: NSViewController) {
            retained = self
            dialog.onClose = { [weak self] in
                self?.observer?.cancel()
                self?.task?.cancel()
                self?.retained = nil
            }
            observer = Observer { [weak self] in self?.render() }
            run()
            dialog.present(over: presenter)
        }

        /// Closes the dialog.
        func close() { dialog.close() }

        /// Loads the languages the item lacks and searches in the one chosen.
        private func run() {
            let search = search
            let fallback = languages.first ?? "en"
            task?.cancel()
            task = Task {
                await search.load(fallback: fallback)
                await search.search()
            }
        }

        private func render() {
            let theme = dialog.theme
            let chosen = search.language
            var options: [(String, String)] = []
            if !search.missing.isEmpty { options.append((MavioStrings.itemsubsWantedLanguages, "")) }
            for l in languages { options.append((languageName(l) ?? l, l)) }
            var views: [NSView] = []
            if let chosen {
                let row = FormRow.choice(
                    MavioStrings.itemsubsLanguage, options: options, selected: chosen, theme: theme
                ) { [weak self] language in
                    guard let self, language != self.search.language else { return }
                    self.search.language = language
                    self.run()
                }
                views.append(FormSection(rows: [row], theme: theme))
            }
            if search.transcribable {
                let subtitle =
                    search.cloud ? MavioStrings.itemsubsTranscribeCloud : MavioStrings.itemsubsTranscribeFooter
                let row = FormRow(MavioStrings.itemsubsTranscribe, subtitle: subtitle, theme: theme)
                if case .failed(let reason) = search.transcription {
                    row.addSubtitleLine(reason, color: theme.colors.danger)
                }
                if search.transcription == .done {
                    row.setAccessory(
                        NSTextField.label(
                            MavioStrings.itemsubsTranslationQueued, theme.fonts.callout,
                            color: theme.colors.textSecondary))
                } else {
                    let button = MavioButton(
                        MavioStrings.itemsubsTranscribe, icon: "microphone", kind: .secondary, theme: theme
                    ) { [weak self] in
                        guard let self else { return }
                        let search = self.search
                        Task { _ = await search.transcribe() }
                    }
                    button.working = search.transcription == .busy
                    button.isEnabled = search.transcription != .busy
                    row.setAccessory(button)
                }
                views.append(FormSection(rows: [row], theme: theme))
            }
            var lines: [(String, NSColor)] = search.failedProviders.map {
                (MavioStrings.itemsubsProviderFailed(provider: $0), theme.colors.danger)
            }
            if let failure = search.failure { lines.append((failure, theme.colors.danger)) }
            if search.busy {
                lines.append((MavioStrings.itemsubsSearching, theme.colors.textSecondary))
            } else if search.results?.isEmpty == true, search.failure == nil {
                lines.append((MavioStrings.itemsubsNoResults, theme.colors.textSecondary))
            }
            for (line, color) in lines {
                views.append(NSTextField.label(line, theme.fonts.callout, color: color, lines: 0))
            }
            let rows = (search.results ?? []).map(row)
            if !rows.isEmpty { views.append(FormSection(rows: rows, theme: theme)) }
            dialog.setContent(views)
        }

        /// A subtitle found: its release name, its details, what it does not
        /// match and whether it is blocklisted, and its download's button or
        /// state.
        private func row(_ r: Mavio_Acquisition_V1_ScoredSubtitle) -> NSView {
            let theme = dialog.theme
            let state = search.download(of: r)
            let row = FormRow(SubtitleSearch.name(r), subtitle: SubtitleSearch.detail(r), theme: theme)
            if !r.releaseNames.dropFirst().isEmpty {
                row.addSubtitleLine(
                    r.releaseNames.dropFirst().joined(separator: ", "), color: theme.colors.textSecondary)
            }
            if !r.notMatched.isEmpty {
                row.addSubtitleLine(
                    MavioStrings.itemsubsNotMatched(fields: r.notMatched.joined(separator: ", ")),
                    color: theme.colors.textSecondary)
            }
            if r.blocklisted { row.addSubtitleLine(MavioStrings.itemsubsBlocklisted, color: theme.colors.danger) }
            if case .failed(let reason) = state { row.addSubtitleLine(reason, color: theme.colors.danger) }
            if state == .done {
                row.setAccessory(
                    NSTextField.label(
                        MavioStrings.itemsubsDownloaded, theme.fonts.callout, color: theme.colors.textSecondary))
            } else {
                let button = MavioButton(
                    MavioStrings.itemsubsDownload, icon: "downloads", kind: .secondary, theme: theme
                ) { [weak self] in
                    guard let self else { return }
                    let search = self.search
                    Task { [weak self] in
                        guard let path = await search.download(r) else { return }
                        self?.downloaded(path)
                    }
                }
                button.working = state == .busy
                button.isEnabled = state != .busy && r.hasLanguage
                row.setAccessory(button)
            }
            return row
        }
    }
#endif
