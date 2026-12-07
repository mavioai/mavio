#if os(macOS)
    import AppKit
    import MavioMac

    /// The items of a list, trimmed, without the empty ones.
    private func splitList(_ s: String, by separator: Character) -> [String] {
        s.split(separator: separator).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    /// A delay in whole minutes.
    private func minutes(_ d: Google_Protobuf_Duration?) -> Int {
        guard let d else { return 0 }
        return Int(((Double(d.seconds) + Double(d.nanos) / 1e9) / 60).rounded())
    }

    /// Lays a row opening an entry beside the buttons at its end, each
    /// focusable on its own.
    @MainActor func entry(_ row: FormRow, trailing: NSView?) -> NSView {
        guard let trailing else { return row }
        let holder = NSView()
        holder.translatesAutoresizingMaskIntoConstraints = false
        holder.addSubview(row)
        holder.addSubview(trailing)
        row.translatesAutoresizingMaskIntoConstraints = false
        trailing.translatesAutoresizingMaskIntoConstraints = false
        NSLayoutConstraint.activate([
            row.leadingAnchor.constraint(equalTo: holder.leadingAnchor),
            row.topAnchor.constraint(equalTo: holder.topAnchor),
            row.bottomAnchor.constraint(equalTo: holder.bottomAnchor),
            trailing.leadingAnchor.constraint(equalTo: row.trailingAnchor, constant: MavioSpacing.s8),
            trailing.trailingAnchor.constraint(equalTo: holder.trailingAnchor, constant: -MavioSpacing.s16),
            trailing.centerYAnchor.constraint(equalTo: holder.centerYAnchor),
        ])
        return holder
    }

    // MARK: Delay profiles

    /// Acquisition's page of the delay profiles, as the web UI's: which
    /// hold releases back for better ones, in order.
    final class DelayProfilesPage: FormController {
        private var list: [Mavio_Acquisition_V1_DelayProfile]?
        private var failure: String?
        /// The form of the profile edited, over the page.
        private var editor: EditDialog?
        private var draft = Draft()
        private var reordering = false
        private var reorderFailure: String?

        /// What the form holds.
        private struct Draft: Equatable {
            var profile = Mavio_Acquisition_V1_DelayProfile()
            var usenet = true
            var torrent = true
            var ed2k = true
            var preferred = Mavio_Acquisition_V1_DownloadProtocol.usenet
            var usenetDelay: Int32 = 0
            var torrentDelay: Int32 = 0
            var ed2kDelay: Int32 = 0
            var bypassQuality = false
            var bypassScore = false
            var minScore: Int32 = 0
            var tags = ""

            init() {}

            init(_ p: Mavio_Acquisition_V1_DelayProfile) {
                profile = p
                usenet = p.enableUsenet
                torrent = p.enableTorrent
                ed2k = p.enableEd2K
                preferred = p.preferredProtocol == .unspecified ? .usenet : p.preferredProtocol
                usenetDelay = Int32(minutes(p.hasUsenetDelay ? p.usenetDelay : nil))
                torrentDelay = Int32(minutes(p.hasTorrentDelay ? p.torrentDelay : nil))
                ed2kDelay = Int32(minutes(p.hasEd2KDelay ? p.ed2KDelay : nil))
                bypassQuality = p.bypassIfHighestQuality
                bypassScore = p.bypassIfAboveCustomFormatScore
                minScore = p.minimumCustomFormatScore
                tags = p.tags.joined(separator: ", ")
            }

            /// The protocols the form enables.
            var enabled: [Mavio_Acquisition_V1_DownloadProtocol] {
                let all: [(Bool, Mavio_Acquisition_V1_DownloadProtocol)] = [
                    (usenet, .usenet), (torrent, .torrent), (ed2k, .ed2K),
                ]
                return all.filter(\.0).map(\.1)
            }

            /// The preferred protocol among those enabled.
            var preferredProtocol: Mavio_Acquisition_V1_DownloadProtocol {
                enabled.contains(preferred) ? preferred : enabled.first ?? .usenet
            }

            var valid: Bool { !enabled.isEmpty && (profile.default || !splitList(tags, by: ",").isEmpty) }

            var result: Mavio_Acquisition_V1_DelayProfile {
                var p = profile
                p.enableUsenet = usenet
                p.enableTorrent = torrent
                p.enableEd2K = ed2k
                p.preferredProtocol = preferredProtocol
                p.usenetDelay = Google_Protobuf_Duration(seconds: Int64(usenetDelay) * 60)
                p.torrentDelay = Google_Protobuf_Duration(seconds: Int64(torrentDelay) * 60)
                p.ed2KDelay = Google_Protobuf_Duration(seconds: Int64(ed2kDelay) * 60)
                p.bypassIfHighestQuality = bypassQuality
                p.bypassIfAboveCustomFormatScore = bypassScore
                p.minimumCustomFormatScore = minScore
                p.tags = profile.default ? [] : splitList(tags, by: ",")
                return p
            }
        }

        override func viewDidLoad() {
            title = MavioStrings.acquisitionDelays
            message = MavioStrings.rulesDelaysMessage
            super.viewDidLoad()
            run { [weak self] in await self?.load() }
        }

        private var ordered: [Mavio_Acquisition_V1_DelayProfile] { (list ?? []).filter { !$0.default } }

        override func sections() -> [NSView] {
            var rows: [NSView] = []
            let ordered = ordered
            for p in list ?? [] {
                let row = FormRow(
                    p.default ? MavioStrings.rulesDefaultDelay : p.tags.joined(separator: ", "), subtitle: summary(p),
                    theme: theme)
                row.onPress = { [weak self] in self?.open(p) }
                var moves: NSView?
                if !p.default, let i = ordered.firstIndex(where: { $0.id == p.id }) {
                    moves = moveButtons(at: i, of: reordering ? 1 : ordered.count) { [weak self] i, by in
                        self?.move(i, by)
                    }
                }
                rows.append(entry(row, trailing: moves))
            }
            if list == nil && failure == nil { rows.append(spinnerRow()) }
            if let failure { rows.append(note(failure, failed: true)) }
            if let reorderFailure { rows.append(note(reorderFailure, failed: true)) }
            if list != nil { rows.append(addRow(MavioStrings.rulesAddDelay) { [weak self] in self?.open(nil) }) }
            return [card(MavioStrings.rulesDelaysInOrder, footer: MavioStrings.rulesDelaysFooter, rows)]
        }

        private var blank: Mavio_Acquisition_V1_DelayProfile {
            var p = Mavio_Acquisition_V1_DelayProfile()
            p.enableUsenet = true
            p.enableTorrent = true
            p.enableEd2K = true
            p.preferredProtocol = .usenet
            return p
        }

        private func form() -> [NSView] {
            let d = draft
            var rows: [NSView] = []
            if !d.profile.default {
                rows.append(
                    fieldRow(MavioStrings.rulesTags, subtitle: MavioStrings.rulesDelayTagsDetail, text: d.tags) {
                        [weak self] text in
                        self?.draft.tags = text
                        self?.validate()
                    })
            }
            rows.append(
                toggleRow(MavioStrings.acquisitionUsenet, isOn: d.usenet) { [weak self] on in
                    self?.draft.usenet = on
                    self?.renderForm()
                })
            rows.append(
                toggleRow(MavioStrings.acquisitionTorrent, isOn: d.torrent) { [weak self] on in
                    self?.draft.torrent = on
                    self?.renderForm()
                })
            rows.append(
                toggleRow(MavioStrings.acquisitionEdonkey, isOn: d.ed2k) { [weak self] on in
                    self?.draft.ed2k = on
                    self?.renderForm()
                })
            if d.enabled.count > 1 {
                rows.append(
                    choiceRow(
                        MavioStrings.rulesPreferred,
                        options: d.enabled.map { (acquisitionProtocolName($0), $0) }, selected: d.preferredProtocol
                    ) { [weak self] p in self?.draft.preferred = p })
            }
            if d.usenet {
                rows.append(
                    numberRow(
                        MavioStrings.rulesUsenetDelay, subtitle: MavioStrings.rulesMinutes,
                        value: Double(d.usenetDelay),
                        range: 0...525_600
                    ) { [weak self] v in self?.draft.usenetDelay = Int32(v.rounded()) })
            }
            if d.torrent {
                rows.append(
                    numberRow(
                        MavioStrings.rulesTorrentDelay, subtitle: MavioStrings.rulesMinutes,
                        value: Double(d.torrentDelay), range: 0...525_600
                    ) { [weak self] v in self?.draft.torrentDelay = Int32(v.rounded()) })
            }
            if d.ed2k {
                rows.append(
                    numberRow(
                        MavioStrings.rulesEdonkeyDelay, subtitle: MavioStrings.rulesMinutes,
                        value: Double(d.ed2kDelay), range: 0...525_600
                    ) { [weak self] v in self?.draft.ed2kDelay = Int32(v.rounded()) })
            }
            rows.append(
                toggleRow(
                    MavioStrings.rulesBypassQuality, subtitle: MavioStrings.rulesBypassQualityDetail,
                    isOn: d.bypassQuality
                ) { [weak self] on in self?.draft.bypassQuality = on })
            rows.append(
                toggleRow(MavioStrings.rulesBypassScore, isOn: d.bypassScore) { [weak self] on in
                    self?.draft.bypassScore = on
                    self?.renderForm()
                })
            if d.bypassScore {
                rows.append(
                    numberRow(MavioStrings.rulesMinScore, value: Double(d.minScore), range: -100_000...100_000) {
                        [weak self] v in self?.draft.minScore = Int32(v.rounded())
                    })
            }
            return rows
        }

        private func validate() { editor?.validate(draft.valid) }

        /// Lays the form out again.
        private func renderForm() {
            editor?.setFields(form())
            validate()
        }

        private func summary(_ p: Mavio_Acquisition_V1_DelayProfile) -> String {
            let protocols = [
                p.enableUsenet ? MavioStrings.acquisitionUsenet : nil,
                p.enableTorrent ? MavioStrings.acquisitionTorrent : nil,
                p.enableEd2K ? MavioStrings.acquisitionEdonkey : nil,
            ]
            .compactMap { $0 }.joined(separator: " + ")
            return [
                protocols,
                MavioStrings.rulesPrefers(
                    protocol: p.preferredProtocol == .unspecified
                        ? MavioStrings.acquisitionUsenet : acquisitionProtocolName(p.preferredProtocol)),
                p.enableUsenet ? MavioStrings.rulesUsenetDelayOf(minutes: String(minutes(p.usenetDelay))) : "",
                p.enableTorrent ? MavioStrings.rulesTorrentDelayOf(minutes: String(minutes(p.torrentDelay))) : "",
                p.enableEd2K ? MavioStrings.rulesEdonkeyDelayOf(minutes: String(minutes(p.ed2KDelay))) : "",
            ]
            .filter { !$0.isEmpty }.joined(separator: " · ")
        }

        /// Opens the form of a profile; nil for one to add.
        private func open(_ p: Mavio_Acquisition_V1_DelayProfile?) {
            draft = Draft(p ?? blank)
            var remove: (@MainActor () -> Void)?
            if let p, !p.default { remove = { [weak self] in self?.remove(p.id) } }
            let editor = EditDialog(
                title: p == nil ? MavioStrings.rulesNewDelay : MavioStrings.rulesEditDelay, theme: theme,
                save: { [weak self] in self?.write(create: p == nil) }, remove: remove)
            editor.onCancel = { [weak self] in self?.editor = nil }
            let start = draft
            editor.unsaved = { [weak self] in self.map { $0.draft != start } ?? false }
            self.editor = editor
            renderForm()
            editor.present(over: self)
        }

        /// Closes the form once its profile is written, reading them again.
        private func written() async {
            editor?.close()
            editor = nil
            await load()
        }

        private func move(_ i: Int, _ by: Int) {
            var ids = ordered.map(\.id)
            let id = ids.remove(at: i)
            ids.insert(id, at: i + by)
            var request = Mavio_Acquisition_V1_ReorderDelayProfilesRequest()
            request.ids = ids
            reordering = true
            render()
            run { [weak self, model, server] in
                do {
                    let list = try await model.call(
                        server, Procedure.profiles("ReorderDelayProfiles"), request,
                        as: Mavio_Acquisition_V1_ReorderDelayProfilesResponse.self
                    ).profiles
                    self?.list = list
                    self?.reorderFailure = nil
                } catch {
                    self?.reorderFailure = error.reason
                }
                self?.reordering = false
                self?.render()
            }
        }

        private func write(create: Bool) {
            endEditing()
            let p = draft.result
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    if create {
                        var request = Mavio_Acquisition_V1_CreateDelayProfileRequest()
                        request.profile = p
                        _ = try await model.call(
                            server, Procedure.profiles("CreateDelayProfile"), request,
                            as: Mavio_Acquisition_V1_CreateDelayProfileResponse.self)
                    } else {
                        var request = Mavio_Acquisition_V1_UpdateDelayProfileRequest()
                        request.profile = p
                        _ = try await model.call(
                            server, Procedure.profiles("UpdateDelayProfile"), request,
                            as: Mavio_Acquisition_V1_UpdateDelayProfileResponse.self)
                    }
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func remove(_ id: String) {
            var request = Mavio_Acquisition_V1_DeleteDelayProfileRequest()
            request.id = id
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    _ = try await model.call(
                        server, Procedure.profiles("DeleteDelayProfile"), request,
                        as: Mavio_Acquisition_V1_DeleteDelayProfileResponse.self)
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func load() async {
            do {
                list = try await model.call(
                    server, Procedure.profiles("ListDelayProfiles"), Mavio_Acquisition_V1_ListDelayProfilesRequest(),
                    as: Mavio_Acquisition_V1_ListDelayProfilesResponse.self
                ).profiles
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            render()
        }
    }

    // MARK: Release profiles

    /// Acquisition's page of the release profiles, as the web UI's: which
    /// require or ignore terms in releases' titles.
    final class ReleaseProfilesPage: FormController {
        private var list: [Mavio_Acquisition_V1_ReleaseProfile]?
        private var indexers: [Mavio_Acquisition_V1_Indexer] = []
        private var failure: String?
        /// The form of the profile edited, over the page.
        private var editor: EditDialog?
        private var draft = Draft()

        /// What the form holds.
        private struct Draft: Equatable {
            var id = ""
            var name = ""
            var enabled = true
            var required = ""
            var ignored = ""
            /// The indexer as "plugin/indexer"; empty for all of them.
            var indexer = ""
            var tags = ""

            init() {}

            init(_ p: Mavio_Acquisition_V1_ReleaseProfile) {
                id = p.id
                name = p.name
                enabled = p.enabled
                required = p.required.joined(separator: "\n")
                ignored = p.ignored.joined(separator: "\n")
                indexer = p.hasIndexer ? "\(p.indexer.pluginID)/\(p.indexer.indexerID)" : ""
                tags = p.tags.joined(separator: ", ")
            }

            /// The indexer chosen, split into its plugin and its ID.
            var chosen: (plugin: String, id: String) {
                guard let slash = indexer.firstIndex(of: "/") else { return (indexer, "") }
                return (String(indexer[..<slash]), String(indexer[indexer.index(after: slash)...]))
            }

            var valid: Bool { splitList(required, by: "\n").count + splitList(ignored, by: "\n").count > 0 }

            var result: Mavio_Acquisition_V1_ReleaseProfile {
                var p = Mavio_Acquisition_V1_ReleaseProfile()
                p.id = id
                p.name = name.trimmingCharacters(in: .whitespaces)
                p.enabled = enabled
                p.required = splitList(required, by: "\n")
                p.ignored = splitList(ignored, by: "\n")
                if !indexer.isEmpty {
                    var ref = Mavio_Acquisition_V1_IndexerRef()
                    ref.pluginID = chosen.plugin
                    ref.indexerID = chosen.id
                    p.indexer = ref
                }
                p.tags = splitList(tags, by: ",")
                return p
            }
        }

        override func viewDidLoad() {
            title = MavioStrings.acquisitionReleases
            message = MavioStrings.rulesReleasesMessage
            super.viewDidLoad()
            run { [weak self] in await self?.load() }
        }

        override func sections() -> [NSView] {
            var rows: [NSView] = []
            for p in list ?? [] {
                let row = FormRow(
                    p.name.isEmpty ? MavioStrings.rulesUnnamed : p.name, subtitle: summary(p), theme: theme)
                row.onPress = { [weak self] in self?.open(p) }
                rows.append(row)
            }
            if let list, list.isEmpty { rows.append(note(MavioStrings.rulesNoReleases)) }
            if list == nil && failure == nil { rows.append(spinnerRow()) }
            if let failure { rows.append(note(failure, failed: true)) }
            if list != nil { rows.append(addRow(MavioStrings.rulesAddRelease) { [weak self] in self?.open(nil) }) }
            return [card(MavioStrings.acquisitionReleases, footer: MavioStrings.rulesReleasesFooter, rows)]
        }

        private func form() -> [NSView] {
            let d = draft
            var indexerOptions: [(String, String)] = [(MavioStrings.rulesAllIndexers, "")]
            indexerOptions += indexers.map { ($0.name, "\($0.pluginID)/\($0.id)") }
            if !d.indexer.isEmpty, !indexerOptions.contains(where: { $0.1 == d.indexer }) {
                indexerOptions.append((d.chosen.id.isEmpty ? d.indexer : d.chosen.id, d.indexer))
            }
            return [
                fieldRow(MavioStrings.rulesName, text: d.name) { [weak self] text in self?.draft.name = text },
                toggleRow(MavioStrings.rulesEnabled, isOn: d.enabled) { [weak self] on in self?.draft.enabled = on },
                terms(d.required, MavioStrings.rulesRequired, MavioStrings.rulesRequiredDetail) { [weak self] text in
                    self?.draft.required = text
                    self?.validate()
                },
                terms(d.ignored, MavioStrings.rulesIgnored, MavioStrings.rulesIgnoredDetail) { [weak self] text in
                    self?.draft.ignored = text
                    self?.validate()
                },
                choiceRow(MavioStrings.rulesIndexer, options: indexerOptions, selected: d.indexer) {
                    [weak self] value in
                    self?.draft.indexer = value
                },
                fieldRow(MavioStrings.rulesTags, subtitle: MavioStrings.rulesReleaseTagsDetail, text: d.tags) {
                    [weak self] text in self?.draft.tags = text
                },
            ]
        }

        /// A row of a list of terms, one a line.
        private func terms(
            _ text: String, _ title: String, _ detail: String, onChange: @escaping @MainActor (String) -> Void
        ) -> NSView {
            let block = TextBlock(text, label: title, lines: 3, theme: theme, onChange: onChange)
            let stack = NSStackView.vertical(
                [
                    NSTextField.label(title, theme.fonts.body, color: theme.colors.textPrimary),
                    NSTextField.label(detail, theme.fonts.footnote, color: theme.colors.textSecondary, lines: 0),
                    block,
                ], spacing: MavioSpacing.s4)
            block.widthAnchor.constraint(equalTo: stack.widthAnchor).isActive = true
            return row(stack)
        }

        private func validate() { editor?.validate(draft.valid) }

        private func indexerName(_ p: Mavio_Acquisition_V1_ReleaseProfile) -> String? {
            guard p.hasIndexer else { return nil }
            return indexers.first { $0.pluginID == p.indexer.pluginID && $0.id == p.indexer.indexerID }?.name
                ?? p.indexer.indexerID
        }

        private func summary(_ p: Mavio_Acquisition_V1_ReleaseProfile) -> String {
            dotted([
                p.enabled ? nil : MavioStrings.acquisitionOff,
                p.required.isEmpty ? nil : MavioStrings.rulesRequiredCount(count: p.required.count),
                p.ignored.isEmpty ? nil : MavioStrings.rulesIgnoredCount(count: p.ignored.count),
                indexerName(p),
                p.tags.joined(separator: ", "),
            ])
        }

        /// Opens the form of a profile; nil for one to add.
        private func open(_ p: Mavio_Acquisition_V1_ReleaseProfile?) {
            draft = p.map(Draft.init) ?? Draft()
            var remove: (@MainActor () -> Void)?
            if let p { remove = { [weak self] in self?.remove(p.id) } }
            let editor = EditDialog(
                title: p == nil ? MavioStrings.rulesNewRelease : MavioStrings.rulesEditRelease, sheet: true,
                theme: theme, save: { [weak self] in self?.write(create: p == nil) },
                remove: remove)
            editor.onCancel = { [weak self] in self?.editor = nil }
            let start = draft
            editor.unsaved = { [weak self] in self.map { $0.draft != start } ?? false }
            self.editor = editor
            editor.setFields(form())
            validate()
            editor.present(over: self)
        }

        /// Closes the form once its profile is written, reading them again.
        private func written() async {
            editor?.close()
            editor = nil
            await load()
        }

        private func write(create: Bool) {
            endEditing()
            let p = draft.result
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    if create {
                        var request = Mavio_Acquisition_V1_CreateReleaseProfileRequest()
                        request.profile = p
                        _ = try await model.call(
                            server, Procedure.profiles("CreateReleaseProfile"), request,
                            as: Mavio_Acquisition_V1_CreateReleaseProfileResponse.self)
                    } else {
                        var request = Mavio_Acquisition_V1_UpdateReleaseProfileRequest()
                        request.profile = p
                        _ = try await model.call(
                            server, Procedure.profiles("UpdateReleaseProfile"), request,
                            as: Mavio_Acquisition_V1_UpdateReleaseProfileResponse.self)
                    }
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func remove(_ id: String) {
            var request = Mavio_Acquisition_V1_DeleteReleaseProfileRequest()
            request.id = id
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    _ = try await model.call(
                        server, Procedure.profiles("DeleteReleaseProfile"), request,
                        as: Mavio_Acquisition_V1_DeleteReleaseProfileResponse.self)
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func load() async {
            let model = model
            let server = server
            async let i = try? model.call(
                server, Procedure.releases("ListIndexers"), Mavio_Acquisition_V1_ListIndexersRequest(),
                as: Mavio_Acquisition_V1_ListIndexersResponse.self)
            do {
                list = try await model.call(
                    server, Procedure.profiles("ListReleaseProfiles"),
                    Mavio_Acquisition_V1_ListReleaseProfilesRequest(),
                    as: Mavio_Acquisition_V1_ListReleaseProfilesResponse.self
                ).profiles
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            if let found = await i { indexers = found.indexers }
            render()
        }
    }
#endif
