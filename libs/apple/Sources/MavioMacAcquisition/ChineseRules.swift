#if os(macOS)
    import AppKit
    import MavioMac

    /// The IDs of a list with the one at i moved by places.
    private func moved(_ ids: [String], _ i: Int, _ by: Int) -> [String] {
        var out = ids
        let id = out.remove(at: i)
        out.insert(id, at: i + by)
        return out
    }

    /// The items of a list separated by commas, either width's, or spaces.
    private func splitCodes(_ s: String) -> [String] {
        s.split(whereSeparator: { $0 == "," || $0 == "，" || $0.isWhitespace }).map(String.init)
    }

    // MARK: Title rules

    /// Acquisition's page of the title rules (docs/chinese.md), as the web
    /// UI's: every title's rules, MoviePilot's 识别词, which block or rewrite
    /// releases' titles before they are parsed, in order, each edited in a
    /// dialog; and a test of a release's title against them.
    final class TitleRulesPage: FormController {
        private var rules: [Mavio_Acquisition_V1_TitleRule]?
        private var failure: String?
        private var reordering = false
        private var reorderFailure: String?
        /// The form of the rule edited, over the page.
        private var editor: EditDialog?
        private var draft = Draft()
        /// Why the line of the form does not parse.
        private var invalid: [String] = []
        private var testTitle = ""
        private var testDescription = ""
        private var testing = false
        private var testResult: Mavio_Acquisition_V1_TestTitleRulesResponse?
        private var testFailure: String?
        private weak var runButton: MavioButton?

        /// What the form holds.
        private struct Draft: Equatable {
            var rule = Mavio_Acquisition_V1_TitleRule()
            var line = ""
            var enabled = true
            var comment = ""

            var valid: Bool { !line.trimmingCharacters(in: .whitespaces).isEmpty }
        }

        override func viewDidLoad() {
            title = MavioStrings.titlerulesTitle
            message = MavioStrings.titlerulesMessage
            super.viewDidLoad()
            run { [weak self] in await self?.load() }
        }

        override func sections() -> [NSView] {
            [rulesSection(), testSection()]
        }

        private func rulesSection() -> NSView {
            var rows: [NSView] = []
            let list = rules ?? []
            for (i, r) in list.enumerated() {
                let row = FormRow(
                    r.line,
                    subtitle: dotted([
                        r.enabled ? nil : MavioStrings.acquisitionOff, kindName(r.kind), r.comment,
                    ]), theme: theme)
                row.onPress = { [weak self] in self?.open(r) }
                let moves = moveButtons(at: i, of: reordering ? 1 : list.count) { [weak self] i, by in
                    self?.move(i, by)
                }
                rows.append(entry(row, trailing: moves))
            }
            if rules?.isEmpty == true { rows.append(note(MavioStrings.titlerulesNone)) }
            if rules == nil && failure == nil { rows.append(spinnerRow()) }
            if let failure { rows.append(note(failure, failed: true)) }
            if let reorderFailure { rows.append(note(reorderFailure, failed: true)) }
            if rules != nil { rows.append(addRow(MavioStrings.titlerulesAdd) { [weak self] in self?.open(nil) }) }
            return card(MavioStrings.titlerulesInOrder, footer: MavioStrings.titlerulesFooter, rows)
        }

        private func kindName(_ kind: Mavio_Acquisition_V1_TitleRuleKind) -> String? {
            switch kind {
            case .block: MavioStrings.titlerulesBlock
            case .replace: MavioStrings.titlerulesReplace
            case .offset: MavioStrings.titlerulesOffset
            case .replaceOffset: MavioStrings.titlerulesReplaceOffset
            default: nil
            }
        }

        // MARK: The form

        /// Opens the form of a rule; nil for one to add.
        private func open(_ r: Mavio_Acquisition_V1_TitleRule?) {
            draft = Draft()
            if let r {
                draft = Draft(rule: r, line: r.line, enabled: r.enabled, comment: r.comment)
            }
            invalid = []
            var remove: (@MainActor () -> Void)?
            if let r { remove = { [weak self] in self?.remove(r.id) } }
            let editor = EditDialog(
                title: r == nil ? MavioStrings.titlerulesNewTitle : MavioStrings.titlerulesEditTitle, theme: theme,
                save: { [weak self] in self?.write() }, remove: remove)
            editor.onCancel = { [weak self] in self?.editor = nil }
            let start = draft
            editor.unsaved = { [weak self] in self.map { $0.draft != start } ?? false }
            self.editor = editor
            renderForm()
            editor.present(over: self)
        }

        private func renderForm() {
            let line = TextInput(
                draft.line, placeholder: MavioStrings.titlerulesLine, monospaced: true, width: 300
            ) { [weak self] text in
                self?.draft.line = text
                self?.editor?.validate(self?.draft.valid ?? false)
            }
            line.field.setAccessibilityLabel(MavioStrings.titlerulesLine)
            let rows: [NSView] = [
                FormRow(
                    MavioStrings.titlerulesLine, subtitle: MavioStrings.titlerulesLineDetail, accessory: line,
                    theme: theme),
                toggleRow(MavioStrings.rulesEnabled, isOn: draft.enabled) { [weak self] on in
                    self?.draft.enabled = on
                },
                fieldRow(MavioStrings.titlerulesComment, text: draft.comment, width: 220) { [weak self] text in
                    self?.draft.comment = text
                },
            ]
            editor?.setFields(
                rows, below: invalid.map { label($0, theme.colors.danger, style: theme.fonts.footnote) })
            editor?.validate(draft.valid)
        }

        /// Saves the form once its line parses: a line that does not is
        /// shown, not saved.
        private func write() {
            let d = draft
            let line = d.line.trimmingCharacters(in: .whitespaces)
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    var check = Mavio_Acquisition_V1_TestTitleRulesRequest()
                    check.title = "-"
                    check.lines = [line]
                    let checked = try await model.call(
                        server, Procedure.titleRules("TestTitleRules"), check,
                        as: Mavio_Acquisition_V1_TestTitleRulesResponse.self)
                    guard checked.invalid.isEmpty else {
                        self?.invalid = checked.invalid.map(\.message)
                        self?.renderForm()
                        self?.editor?.update(busy: false, failure: nil)
                        return
                    }
                    var r = d.rule
                    r.line = line
                    r.enabled = d.enabled
                    r.comment = d.comment.trimmingCharacters(in: .whitespaces)
                    if r.id.isEmpty {
                        var request = Mavio_Acquisition_V1_CreateTitleRuleRequest()
                        request.rule = r
                        _ = try await model.call(
                            server, Procedure.titleRules("CreateTitleRule"), request,
                            as: Mavio_Acquisition_V1_CreateTitleRuleResponse.self)
                    } else {
                        var request = Mavio_Acquisition_V1_UpdateTitleRuleRequest()
                        request.rule = r
                        _ = try await model.call(
                            server, Procedure.titleRules("UpdateTitleRule"), request,
                            as: Mavio_Acquisition_V1_UpdateTitleRuleResponse.self)
                    }
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func remove(_ id: String) {
            var request = Mavio_Acquisition_V1_DeleteTitleRuleRequest()
            request.id = id
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    _ = try await model.call(
                        server, Procedure.titleRules("DeleteTitleRule"), request,
                        as: Mavio_Acquisition_V1_DeleteTitleRuleResponse.self)
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        /// Closes the form once its rule is written, reading them again.
        private func written() async {
            editor?.close()
            editor = nil
            await load()
        }

        private func move(_ i: Int, _ by: Int) {
            var request = Mavio_Acquisition_V1_ReorderTitleRulesRequest()
            request.ids = moved((rules ?? []).map(\.id), i, by)
            reordering = true
            render()
            run { [weak self, model, server] in
                do {
                    self?.rules = try await model.call(
                        server, Procedure.titleRules("ReorderTitleRules"), request,
                        as: Mavio_Acquisition_V1_ReorderTitleRulesResponse.self
                    ).rules
                    self?.reorderFailure = nil
                } catch {
                    self?.reorderFailure = error.reason
                }
                self?.reordering = false
                self?.render()
            }
        }

        private func load() async {
            do {
                rules = try await model.call(
                    server, Procedure.titleRules("ListTitleRules"), Mavio_Acquisition_V1_ListTitleRulesRequest(),
                    as: Mavio_Acquisition_V1_ListTitleRulesResponse.self
                ).rules
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            render()
        }

        // MARK: The test

        private func testSection() -> NSView {
            let title = TextInput(testTitle, placeholder: MavioStrings.titlerulesTestTitle, monospaced: true) {
                [weak self] text in
                self?.testTitle = text
                self?.runButton?.isEnabled =
                    !(self?.testing ?? true) && !text.trimmingCharacters(in: .whitespaces).isEmpty
            }
            title.field.setAccessibilityLabel(MavioStrings.titlerulesTestTitle)
            title.onSubmit = { [weak self] in self?.runTest() }
            let description = TextInput(testDescription, placeholder: MavioStrings.titlerulesTestDescription) {
                [weak self] text in self?.testDescription = text
            }
            description.field.setAccessibilityLabel(MavioStrings.titlerulesTestDescription)
            description.onSubmit = { [weak self] in self?.runTest() }
            let button = MavioButton(testing ? "…" : MavioStrings.titlerulesRun, kind: .primary, theme: theme) {
                [weak self] in self?.runTest()
            }
            button.isEnabled = !testing && !testTitle.trimmingCharacters(in: .whitespaces).isEmpty
            runButton = button
            var line: [NSView] = [button]
            if let testFailure { line.append(label(testFailure, theme.colors.danger)) }
            line.append(Spacer())
            let fields = NSStackView.vertical(
                [title, description, NSStackView.horizontal(line, spacing: MavioSpacing.s12)], spacing: MavioSpacing.s8)
            for v in fields.arrangedSubviews { v.widthAnchor.constraint(equalTo: fields.widthAnchor).isActive = true }
            var rows: [NSView] = [row(fields)]
            if let testResult { rows += resultRows(testResult) }
            return card(MavioStrings.titlerulesTest, footer: MavioStrings.titlerulesTestFooter, rows)
        }

        private func runTest() {
            let title = testTitle.trimmingCharacters(in: .whitespaces)
            guard !title.isEmpty, !testing else { return }
            var request = Mavio_Acquisition_V1_TestTitleRulesRequest()
            request.title = title
            request.description_p = testDescription.trimmingCharacters(in: .whitespaces)
            testing = true
            testFailure = nil
            render()
            run { [weak self, model, server] in
                do {
                    self?.testResult = try await model.call(
                        server, Procedure.titleRules("TestTitleRules"), request,
                        as: Mavio_Acquisition_V1_TestTitleRulesResponse.self)
                } catch {
                    self?.testFailure = error.reason
                    self?.testResult = nil
                }
                self?.testing = false
                self?.render()
            }
        }

        /// What the rules made of the title, and what was parsed from it.
        private func resultRows(_ r: Mavio_Acquisition_V1_TestTitleRulesResponse) -> [NSView] {
            var pairs: [(String, String)] = [
                (MavioStrings.titlerulesResult, r.title),
                (MavioStrings.titlerulesTestDescription, r.description_p),
                (
                    MavioStrings.titlerulesApplied,
                    r.applied.isEmpty ? MavioStrings.titlerulesNoneApplied : r.applied.joined(separator: "\n")
                ),
            ]
            if r.hasParsed {
                let p = r.parsed
                let episodes = (p.episodes.isEmpty ? p.absoluteEpisodes : p.episodes).map(String.init)
                pairs += [
                    (MavioStrings.titlerulesParsedTitles, p.titles.joined(separator: " / ")),
                    (MavioStrings.titlerulesYear, p.year != 0 ? String(p.year) : ""),
                    (MavioStrings.titlerulesSeason, p.season != 0 || p.fullSeason ? String(p.season) : ""),
                    (MavioStrings.titlerulesEpisodes, episodes.joined(separator: ", ")),
                    (MavioStrings.titlerulesQuality, p.quality.name),
                    (MavioStrings.titlerulesGroup, p.releaseGroup),
                ]
            }
            pairs.append(
                (
                    MavioStrings.titlerulesIds,
                    r.explicitIds.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value)" }.joined(separator: ", ")
                ))
            return pairs.filter { !$0.1.isEmpty }.map { name, value in
                let title = label(name, theme.colors.textSecondary)
                title.widthAnchor.constraint(equalToConstant: 120).isActive = true
                let text = label(value)
                text.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
                let line = NSStackView.horizontal([title, text], spacing: MavioSpacing.s12)
                line.alignment = .firstBaseline
                return row(line)
            }
        }
    }

    // MARK: Library rules

    /// Acquisition's page of the library rules (docs/chinese.md), as the
    /// web UI's: MoviePilot's categories, which choose the library and the
    /// quality profile of a movie or series added by a request or by hand,
    /// of movies and of series, in order, each edited in a sheet, a new one
    /// from scratch or from a preset.
    final class LibraryRulesPage: FormController {
        private var rules: [Mavio_Acquisition_V1_LibraryRule]?
        private var presets: [Mavio_Acquisition_V1_LibraryRulePreset] = []
        private var libraries: [Mavio_Library_V1_Library] = []
        private var profiles: [Mavio_Acquisition_V1_QualityProfile] = []
        private var failure: String?
        private var reordering = false
        private var reorderFailure: String?
        /// The form of the rule edited, over the page.
        private var editor: EditDialog?
        private var draft = Draft()

        /// The kinds of title with rules of their own.
        private struct Kind {
            let item: Mavio_Library_V1_ItemKind
            let library: Mavio_Library_V1_LibraryKind
            let profile: Mavio_Acquisition_V1_MediaKind
            let title: String
        }

        private var kinds: [Kind] {
            [
                Kind(item: .movie, library: .movies, profile: .movie, title: MavioStrings.acquisitionMovies),
                Kind(item: .series, library: .shows, profile: .series, title: MavioStrings.acquisitionSeries),
            ]
        }

        /// What the form holds.
        private struct Draft: Equatable {
            var rule = Mavio_Acquisition_V1_LibraryRule()
            var name = ""
            var enabled = true
            var languages = ""
            var countries = ""
            var genres = ""
            var yearFrom: Int32 = 0
            var yearTo: Int32 = 0
            var libraryID = ""
            var profileID = ""

            init() {}

            init(_ r: Mavio_Acquisition_V1_LibraryRule) {
                rule = r
                name = r.name
                enabled = r.enabled
                languages = r.languages.joined(separator: ", ")
                countries = r.countries.joined(separator: ", ")
                genres = r.genres.joined(separator: ", ")
                yearFrom = r.yearFrom
                yearTo = r.yearTo
                libraryID = r.libraryID
                profileID = r.qualityProfileID
            }

            var valid: Bool {
                !name.trimmingCharacters(in: .whitespaces).isEmpty && !libraryID.isEmpty
                    && (yearFrom == 0 || yearTo == 0 || yearFrom <= yearTo)
            }

            var result: Mavio_Acquisition_V1_LibraryRule {
                var r = rule
                r.name = name.trimmingCharacters(in: .whitespaces)
                r.enabled = enabled
                r.languages = splitCodes(languages)
                r.countries = splitCodes(countries).map { $0.uppercased() }
                r.genres = splitCodes(genres)
                r.yearFrom = yearFrom
                r.yearTo = yearTo
                r.libraryID = libraryID
                r.qualityProfileID = profileID
                return r
            }
        }

        override func viewDidLoad() {
            title = MavioStrings.libraryrulesTitle
            message = MavioStrings.libraryrulesMessage
            super.viewDidLoad()
            run { [weak self] in await self?.load() }
        }

        override func sections() -> [NSView] {
            var views = kinds.map(section)
            if let failure { views.append(plain(label(failure, theme.colors.danger))) }
            if let reorderFailure { views.append(plain(label(reorderFailure, theme.colors.danger))) }
            return views
        }

        private func section(_ kind: Kind) -> NSView {
            let ofKind = (rules ?? []).filter { $0.kind == kind.item }
            var rows: [NSView] = []
            for (i, r) in ofKind.enumerated() {
                let row = FormRow(
                    r.name,
                    subtitle: dotted([
                        r.enabled ? nil : MavioStrings.acquisitionOff, libraryName(r.libraryID), conditions(r),
                    ]), theme: theme)
                row.onPress = { [weak self] in self?.open(r, kind: kind) }
                let moves = moveButtons(at: i, of: reordering ? 1 : ofKind.count) { [weak self] i, by in
                    self?.move(kind, ofKind.map(\.id), i, by)
                }
                rows.append(entry(row, trailing: moves))
            }
            if rules != nil, ofKind.isEmpty { rows.append(note(MavioStrings.libraryrulesNone)) }
            if rules == nil && failure == nil { rows.append(spinnerRow()) }
            if rules != nil {
                rows.append(addRow(MavioStrings.libraryrulesAdd) { [weak self] in self?.open(nil, kind: kind) })
            }
            let header = MavioStrings.libraryrulesOf(kind: kind.title)
            let kindPresets = presets.filter { $0.kind == kind.item }
            guard !kindPresets.isEmpty else { return card(header, footer: MavioStrings.libraryrulesFooter, rows) }
            // A new rule from a preset, chosen from a menu at the heading's
            // end.
            let button = MavioButton(MavioStrings.libraryrulesFromPreset, kind: .link, theme: theme)
            button.onPress = { [weak self, weak button] in
                guard let self, let button else { return }
                let menu = NSMenu()
                for p in kindPresets {
                    menu.addItem(MenuAction(p.name) { [weak self] in self?.open(nil, kind: kind, preset: p) })
                }
                let y = button.isFlipped ? button.bounds.height + 4 : -4
                menu.popUp(positioning: nil, at: NSPoint(x: 0, y: y), in: button)
            }
            let top = NSStackView.horizontal(
                [NSTextField.label(header, theme.fonts.headline, color: theme.colors.textPrimary), Spacer(), button],
                spacing: MavioSpacing.s12)
            let body = FormSection(footer: MavioStrings.libraryrulesFooter, rows: rows, theme: theme)
            let stack = NSStackView.vertical([plain(top), body], spacing: MavioSpacing.s8)
            for view in stack.arrangedSubviews {
                view.widthAnchor.constraint(equalTo: stack.widthAnchor).isActive = true
            }
            return stack
        }

        private func libraryName(_ id: String) -> String {
            libraries.first { $0.id == id }?.name ?? id
        }

        /// A rule's conditions, short.
        private func conditions(_ r: Mavio_Acquisition_V1_LibraryRule) -> String {
            let years =
                r.yearFrom != 0 || r.yearTo != 0
                ? "\(r.yearFrom != 0 ? String(r.yearFrom) : "…")–\(r.yearTo != 0 ? String(r.yearTo) : "…")" : ""
            let text = [
                r.languages.joined(separator: ","), r.countries.joined(separator: ","), r.genres.joined(separator: ","),
                years,
            ]
            .filter { !$0.isEmpty }.joined(separator: " · ")
            return text.isEmpty ? MavioStrings.libraryrulesAlways : text
        }

        // MARK: The form

        /// Opens the form of a rule of kind; nil for one to add, from preset
        /// when given.
        private func open(
            _ r: Mavio_Acquisition_V1_LibraryRule?, kind: Kind, preset: Mavio_Acquisition_V1_LibraryRulePreset? = nil
        ) {
            if let r {
                draft = Draft(r)
            } else {
                var rule = Mavio_Acquisition_V1_LibraryRule()
                rule.kind = kind.item
                rule.enabled = true
                if let preset {
                    rule.name = preset.name
                    rule.languages = preset.languages
                    rule.countries = preset.countries
                    rule.genres = preset.genres
                }
                draft = Draft(rule)
            }
            var remove: (@MainActor () -> Void)?
            if let r { remove = { [weak self] in self?.remove(r.id) } }
            let editor = EditDialog(
                title: r == nil ? MavioStrings.libraryrulesNewTitle : MavioStrings.libraryrulesEditTitle, sheet: true,
                theme: theme, save: { [weak self] in self?.write() }, remove: remove)
            editor.onCancel = { [weak self] in self?.editor = nil }
            let start = draft
            editor.unsaved = { [weak self] in self.map { $0.draft != start } ?? false }
            self.editor = editor
            editor.setFields(form(kind))
            editor.validate(draft.valid)
            editor.present(over: self)
        }

        private func form(_ kind: Kind) -> [NSView] {
            let d = draft
            // A choice no longer offered, such as a deleted library, stays
            // shown until it is changed.
            func withCurrent(_ options: [(String, String)], _ value: String) -> [(String, String)] {
                !value.isEmpty && !options.contains { $0.1 == value } ? options + [(value, value)] : options
            }
            let libraryOptions = withCurrent(
                libraries.filter { $0.kind == kind.library }.map { ($0.name, $0.id) }, d.libraryID)
            let profileOptions = withCurrent(
                profiles.filter { $0.kind == kind.profile }.map { ($0.name, $0.id) }, d.profileID)
            let validate: @MainActor () -> Void = { [weak self] in
                guard let self else { return }
                editor?.validate(draft.valid)
            }
            return [
                fieldRow(MavioStrings.rulesName, text: d.name) { [weak self] text in
                    self?.draft.name = text
                    validate()
                },
                toggleRow(MavioStrings.rulesEnabled, isOn: d.enabled) { [weak self] on in self?.draft.enabled = on },
                fieldRow(
                    MavioStrings.libraryrulesLanguages, subtitle: MavioStrings.libraryrulesLanguagesDetail,
                    text: d.languages
                ) { [weak self] text in self?.draft.languages = text },
                fieldRow(
                    MavioStrings.libraryrulesCountries, subtitle: MavioStrings.libraryrulesCountriesDetail,
                    text: d.countries
                ) { [weak self] text in self?.draft.countries = text },
                fieldRow(
                    MavioStrings.libraryrulesGenres, subtitle: MavioStrings.libraryrulesGenresDetail, text: d.genres
                ) { [weak self] text in self?.draft.genres = text },
                numberRow(
                    MavioStrings.libraryrulesYearFrom, subtitle: MavioStrings.libraryrulesYearsDetail,
                    value: Double(d.yearFrom), range: 0...9999
                ) { [weak self] v in
                    self?.draft.yearFrom = Int32(v)
                    validate()
                },
                numberRow(MavioStrings.libraryrulesYearTo, value: Double(d.yearTo), range: 0...9999) { [weak self] v in
                    self?.draft.yearTo = Int32(v)
                    validate()
                },
                choiceRow(
                    MavioStrings.requestsettingsLibrary,
                    options: [(MavioStrings.requestsettingsNone, "")] + libraryOptions, selected: d.libraryID
                ) { [weak self] id in
                    self?.draft.libraryID = id
                    validate()
                },
                choiceRow(
                    MavioStrings.requestsettingsProfile, subtitle: MavioStrings.libraryrulesProfileDetail,
                    options: [(MavioStrings.libraryrulesSettingsProfile, "")] + profileOptions, selected: d.profileID
                ) { [weak self] id in self?.draft.profileID = id },
            ]
        }

        private func write() {
            endEditing()
            let r = draft.result
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    if r.id.isEmpty {
                        var request = Mavio_Acquisition_V1_CreateLibraryRuleRequest()
                        request.rule = r
                        _ = try await model.call(
                            server, Procedure.libraryRules("CreateLibraryRule"), request,
                            as: Mavio_Acquisition_V1_CreateLibraryRuleResponse.self)
                    } else {
                        var request = Mavio_Acquisition_V1_UpdateLibraryRuleRequest()
                        request.rule = r
                        _ = try await model.call(
                            server, Procedure.libraryRules("UpdateLibraryRule"), request,
                            as: Mavio_Acquisition_V1_UpdateLibraryRuleResponse.self)
                    }
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        private func remove(_ id: String) {
            var request = Mavio_Acquisition_V1_DeleteLibraryRuleRequest()
            request.id = id
            editor?.update(busy: true, failure: nil)
            run { [weak self, model, server] in
                do {
                    _ = try await model.call(
                        server, Procedure.libraryRules("DeleteLibraryRule"), request,
                        as: Mavio_Acquisition_V1_DeleteLibraryRuleResponse.self)
                    await self?.written()
                } catch {
                    self?.editor?.update(busy: false, failure: error.reason)
                }
            }
        }

        /// Closes the form once its rule is written, reading them again.
        private func written() async {
            editor?.close()
            editor = nil
            await load()
        }

        private func move(_ kind: Kind, _ ids: [String], _ i: Int, _ by: Int) {
            var request = Mavio_Acquisition_V1_ReorderLibraryRulesRequest()
            request.kind = kind.item
            request.ids = moved(ids, i, by)
            reordering = true
            render()
            run { [weak self, model, server] in
                do {
                    let ordered = try await model.call(
                        server, Procedure.libraryRules("ReorderLibraryRules"), request,
                        as: Mavio_Acquisition_V1_ReorderLibraryRulesResponse.self
                    ).rules
                    // The response holds the kind's rules; the others stay.
                    if let self {
                        self.rules =
                            (self.rules ?? []).filter { $0.kind != kind.item } + ordered.filter { $0.kind == kind.item }
                        self.reorderFailure = nil
                    }
                } catch {
                    self?.reorderFailure = error.reason
                }
                self?.reordering = false
                self?.render()
            }
        }

        private func load() async {
            let model = model
            let server = server
            async let libs = try? model.call(
                server, Procedure.libraries("ListLibraries"), Mavio_Library_V1_ListLibrariesRequest(),
                as: Mavio_Library_V1_ListLibrariesResponse.self)
            async let profs = try? model.call(
                server, Procedure.profiles("ListQualityProfiles"), Mavio_Acquisition_V1_ListQualityProfilesRequest(),
                as: Mavio_Acquisition_V1_ListQualityProfilesResponse.self)
            do {
                let r = try await model.call(
                    server, Procedure.libraryRules("ListLibraryRules"), Mavio_Acquisition_V1_ListLibraryRulesRequest(),
                    as: Mavio_Acquisition_V1_ListLibraryRulesResponse.self)
                rules = r.rules
                presets = r.presets
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            libraries = await libs?.libraries ?? []
            profiles = await profs?.profiles ?? []
            render()
        }
    }
#endif
