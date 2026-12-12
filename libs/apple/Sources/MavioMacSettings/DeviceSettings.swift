#if os(macOS)
    import AppKit
    import MavioMac

    /// Appearance, as the web UI's: the theme as three pictures, television
    /// mode, and the language, which the Mac sets for each app in Language
    /// & Region.
    final class AppearancePage: Page {
        private var form: FormPage?

        override func viewDidLoad() {
            super.viewDidLoad()
            title = MavioStrings.settingsAppearance
            let form = FormPage(title: MavioStrings.settingsAppearance, theme: theme)
            self.form = form
            show(form)
            render()
        }

        private func render() {
            let current =
                Appearance(rawValue: UserDefaults.standard.string(forKey: DeviceSetting.appearance) ?? "") ?? .system
            let options = ThemeChoice(selected: current, theme: theme) { [weak self] option in
                UserDefaults.standard.set(option.rawValue, forKey: DeviceSetting.appearance)
                self?.render()
            }
            let themes = FormSection(footer: MavioStrings.settingsAppearanceMessage, rows: [options], theme: theme)
            let tv = FormRow.toggle(
                MavioStrings.settingsTvMode, subtitle: MavioStrings.settingsTvModeMessage,
                isOn: UserDefaults.standard.bool(forKey: DeviceSetting.tvMode), theme: theme
            ) { on in
                // The app observes the setting, and switches its layout.
                UserDefaults.standard.set(on, forKey: DeviceSetting.tvMode)
            }
            let tvSection = FormSection(
                footer: theme.isTV ? MavioStrings.settingsTvModeNote : nil, rows: [tv], theme: theme)
            let language = FormRow(
                MavioStrings.settingsLanguage,
                accessory: NSStackView.horizontal(
                    [
                        NSTextField.label(Self.language, theme.fonts.body, color: theme.colors.textSecondary),
                        IconView("external", size: 16, color: theme.colors.textTertiary),
                    ], spacing: MavioSpacing.s4),
                theme: theme
            ) {
                if let url = URL(string: "x-apple.systempreferences:com.apple.Localization-Settings.extension") {
                    NSWorkspace.shared.open(url)
                }
            }
            form?.setSections([themes, tvSection, FormSection(rows: [language], theme: theme)])
            FocusEngine.active(for: view)?.schedule()
        }

        /// The language the app shows, in itself.
        private static var language: String {
            let code = Bundle.main.preferredLocalizations.first ?? "en"
            return Locale(identifier: code).localizedString(forIdentifier: code)?.capitalized(
                with: Locale(identifier: code))
                ?? code
        }
    }

    /// The three themes as pictures side by side, the current one ringed;
    /// in television mode focus enters at it.
    private final class ThemeChoice: NSView, FocusChoice {
        private var options: [ThemeOption] = []
        private let selected: Appearance

        init(selected: Appearance, theme: Theme, choose: @escaping @MainActor (Appearance) -> Void) {
            self.selected = selected
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            options = Appearance.allCases.map { option in
                ThemeOption(option, on: option == selected, theme: theme) { choose(option) }
            }
            let row = NSStackView.horizontal(options, spacing: MavioSpacing.s16, alignment: .top)
            row.distribution = .fillEqually
            addFilling(row, insets: .symmetric(horizontal: MavioSpacing.s16, vertical: MavioSpacing.s16))
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        var currentChoice: NSView? { options.first { $0.option == selected } }
    }

    /// A theme: a small window drawn in it over its name.
    private final class ThemeOption: NSView, Focusable {
        let option: Appearance
        private let theme: Theme
        private let on: Bool
        private let action: @MainActor () -> Void
        private let preview: ThemePreview
        private let label: NSTextField

        init(_ appearance: Appearance, on: Bool, theme: Theme, action: @escaping @MainActor () -> Void) {
            self.option = appearance
            self.theme = theme
            self.on = on
            self.action = action
            preview = ThemePreview(appearance, theme: theme)
            label = .label(appearance.label, theme.fonts.callout, color: theme.colors.textSecondary)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            let stack = NSStackView.vertical([preview, label], spacing: MavioSpacing.s8, alignment: .centerX)
            addFilling(stack)
            preview.widthAnchor.constraint(equalTo: stack.widthAnchor).isActive = true
            preview.aspect(16 / 10)
            setAccessibilityElement(true)
            setAccessibilityRole(.radioButton)
            setAccessibilityLabel(appearance.label)
            setAccessibilityValue(on)
            restyle()
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        var isFocused = false { didSet { restyle() } }

        func activate() { action() }

        private func restyle() {
            let focused = isFocused && theme.isTV
            preview.ring = focused ? .white : on ? theme.colors.accent : theme.colors.border
            preview.ringWidth = focused ? 4 : on ? 2 : 1
            let base = theme.fonts.callout
            label.font = .systemFont(ofSize: base.size, weight: on ? .semibold : .regular)
            label.textColor = on || focused ? theme.colors.textPrimary : theme.colors.textSecondary
            wantsLayer = true
            if theme.isTV {
                NSAnimationContext.runAnimationGroup { context in
                    context.duration = MavioDuration.fast
                    context.allowsImplicitAnimation = true
                    layer?.transform = focused ? CATransform3DMakeScale(1.05, 1.05, 1) : CATransform3DIdentity
                }
            }
        }

        override func mouseDown(with event: NSEvent) {}

        override func mouseUp(with event: NSEvent) {
            if bounds.contains(convert(event.locationInWindow, from: nil)) { action() }
        }

        override func viewWillMove(toWindow newWindow: NSWindow?) {
            super.viewWillMove(toWindow: newWindow)
            focusWillMove(to: newWindow)
        }

        override func accessibilityPerformPress() -> Bool {
            action()
            return true
        }
    }

    /// A small window in a theme, as the web UI draws it; System shows both
    /// halves.
    private final class ThemePreview: NSView {
        private let option: Appearance
        var ring: NSColor = .clear { didSet { needsDisplay = true } }
        var ringWidth: CGFloat = 1 { didSet { needsDisplay = true } }

        init(_ appearance: Appearance, theme: Theme) {
            self.option = appearance
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        override var isFlipped: Bool { true }

        override func draw(_ dirtyRect: NSRect) {
            let outline = NSBezierPath(roundedRect: bounds, xRadius: 12, yRadius: 12)
            NSGraphicsContext.saveGraphicsState()
            outline.addClip()
            switch option {
            case .system:
                let half = bounds.width / 2
                pane(NSRect(x: 0, y: 0, width: half, height: bounds.height), dark: false)
                pane(NSRect(x: half, y: 0, width: bounds.width - half, height: bounds.height), dark: true)
            case .light: pane(bounds, dark: false)
            case .dark: pane(bounds, dark: true)
            }
            NSGraphicsContext.restoreGraphicsState()
            let inset = bounds.insetBy(dx: ringWidth / 2, dy: ringWidth / 2)
            let border = NSBezierPath(roundedRect: inset, xRadius: 12 - ringWidth / 2, yRadius: 12 - ringWidth / 2)
            border.lineWidth = ringWidth
            ring.setStroke()
            border.stroke()
        }

        private func pane(_ rect: NSRect, dark: Bool) {
            NSColor(hex: dark ? 0x1C1C1E : 0xF2F2F7).setFill()
            rect.fill()
            let inner = rect.insetBy(dx: 8, dy: 8)
            let sidebar = NSRect(x: inner.minX, y: inner.minY, width: (rect.width - 16) / 4, height: inner.height)
            NSColor(hex: dark ? 0x2C2C2E : 0xFFFFFF).setFill()
            NSBezierPath(roundedRect: sidebar, xRadius: 4, yRadius: 4).fill()
            let x = sidebar.maxX + 6
            let hero = NSRect(x: x, y: inner.minY, width: inner.maxX - x, height: (rect.height - 16) / 2)
            let gradient = NSGradient(colors: [
                NSColor(hex: 0xFFD34E), NSColor(hex: 0xFF9A2E), NSColor(hex: 0xF0412F),
            ])
            gradient?.draw(in: NSBezierPath(roundedRect: hero, xRadius: 4, yRadius: 4), angle: -45)
            let line = NSRect(x: x, y: hero.maxY + 6, width: (rect.width - 16) * 0.5, height: 6)
            NSColor(hex: dark ? 0x3A3A3C : 0xD1D1D6).setFill()
            NSBezierPath(roundedRect: line, xRadius: 3, yRadius: 3).fill()
        }
    }

    /// Playback, as the web UI's: the highest quality streamed to this
    /// device, which the player's panel also sets, whether the next episode
    /// plays when one ends, and whether each video has a window of its own;
    /// then, signed in to a server, the user's subtitles and audio; then
    /// the subtitle style.
    final class PlaybackPage: Page {
        private var languages: SubtitlesAudioPart?
        private var style: SubtitleStylePart?

        override func viewDidLoad() {
            super.viewDidLoad()
            title = MavioStrings.settingsPlayback
            let defaults = UserDefaults.standard
            let quality = PlaybackQuality(rawValue: defaults.string(forKey: PlaybackQuality.key) ?? "") ?? .auto
            let rows: [NSView] = [
                FormRow.choice(
                    MavioStrings.settingsMaxQuality, options: PlaybackQuality.allCases.map { ($0.label, $0) },
                    selected: quality, theme: theme
                ) { defaults.set($0.rawValue, forKey: PlaybackQuality.key) },
                FormRow.toggle(
                    MavioStrings.settingsAutoplayNext,
                    isOn: defaults.object(forKey: DeviceSetting.autoplayNext) as? Bool ?? true, theme: theme
                ) { defaults.set($0, forKey: DeviceSetting.autoplayNext) },
                FormRow.toggle(
                    MavioStrings.settingsPlayerWindows, subtitle: MavioStrings.settingsPlayerWindowsMessage,
                    isOn: defaults.bool(forKey: DeviceSetting.playerWindows), theme: theme
                ) { defaults.set($0, forKey: DeviceSetting.playerWindows) },
            ]
            let form = FormPage(
                title: MavioStrings.settingsPlayback, message: MavioStrings.settingsPlaybackMessage, theme: theme)
            form.add(FormSection(rows: rows, theme: theme))
            if !model.signedInServers.isEmpty {
                let languages = SubtitlesAudioPart(model: model, theme: theme)
                self.languages = languages
                form.add(languages.view)
            }
            let style = SubtitleStylePart(model: model, theme: theme)
            self.style = style
            form.add(style.view)
            show(form)
        }
    }

    /// Languages and Subtitles, as the web UI's, a part of Playback: the
    /// user's audio, subtitle and secondary subtitle languages, each a menu
    /// of languages chosen in order, and when subtitles show, read from the
    /// first server signed in to and saved to each of them once changed.
    @MainActor
    final class SubtitlesAudioPart {
        /// The part's heading over its sections.
        let view: FormPart
        private let model: AppModel
        private let theme: Theme
        private var saved: PlaybackPreferences?
        /// The languages to choose from, by their codes and names.
        private var options: [(code: String, name: String)] = []
        private var audio: [String] = []
        private var subtitles: [String] = []
        private var secondary: [String] = []
        private var mode = SubtitleMode.default
        private var failure: String?
        private var saving = false
        private var loading: Task<Void, Never>?
        private var section: FormSection?

        /// The part of model's subtitles and audio, in theme.
        init(model: AppModel, theme: Theme) {
            self.model = model
            self.theme = theme
            view = FormPart(theme: theme)
            load()
        }

        /// The modes in the web UI's order.
        private static let modes: [(String, SubtitleMode)] = [
            (MavioStrings.settingsSubtitleModeDefault, .default),
            (MavioStrings.settingsSubtitleModeAlways, .always),
            (MavioStrings.settingsSubtitleModeForeign, .foreign),
            (MavioStrings.settingsSubtitleModeSmart, .smart),
            (MavioStrings.settingsSubtitleModeForced, .forced),
            (MavioStrings.settingsSubtitleModeNone, .never),
        ]

        isolated deinit { loading?.cancel() }

        private func load() {
            view.setSections([SettingsParts.loading()])
            let model = model
            loading = Task { [weak self] in
                do {
                    let prefs = try await model.client.playbackPreferences()
                    if let server = model.signedInServers.first {
                        self?.options = await model.streamLanguages(server.id)
                    }
                    self?.loaded(prefs)
                } catch is CancellationError {
                } catch {
                    self?.showError(error.reason)
                }
            }
        }

        /// The error of loading, with a retry.
        private func showError(_ message: String) {
            let retry = MavioButton(MavioStrings.actionRetry, kind: .secondary, theme: theme) { [weak self] in
                self?.load()
            }
            let label = NSTextField.label(message, theme.fonts.callout, color: theme.colors.danger, lines: 0)
            view.setSections([NSStackView.horizontal([label, retry], spacing: MavioSpacing.s12)])
        }

        /// Whether the draft changed from what is saved.
        private var changed: Bool {
            guard let saved else { return false }
            return audio != saved.audioLanguages || subtitles != saved.subtitleLanguages
                || secondary != saved.secondarySubtitleLanguages || mode != saved.subtitleMode
        }

        private func loaded(_ prefs: PlaybackPreferences) {
            saved = prefs
            audio = prefs.audioLanguages
            subtitles = prefs.subtitleLanguages
            secondary = prefs.secondarySubtitleLanguages
            mode = prefs.subtitleMode
            render()
        }

        private func render() {
            let modeRow = FormRow.choice(
                MavioStrings.settingsSubtitleMode, options: Self.modes, selected: mode, theme: theme
            ) { [weak self] in
                self?.mode = $0
                self?.commit()
            }
            let section = FormSection(
                MavioStrings.settingsLanguagesSubtitles, footer: failure ?? MavioStrings.settingsLanguagesOrderHint,
                rows: [
                    languagesRow(
                        MavioStrings.settingsAudioLanguages, none: MavioStrings.settingsAudioLanguagesDefault, \.audio),
                    languagesRow(
                        MavioStrings.settingsSubtitleLanguages, none: MavioStrings.settingsSubtitleLanguagesApp,
                        \.subtitles),
                    languagesRow(
                        MavioStrings.settingsSecondarySubtitleLanguages, none: MavioStrings.settingsSecondaryNone,
                        \.secondary),
                    modeRow,
                ], theme: theme)
            self.section = section
            view.setSections([section])
            FocusEngine.active(for: view)?.schedule()
        }

        /// A row of languages in order, its menu under it: none, then every
        /// language, those chosen numbered by their place.
        private func languagesRow(
            _ title: String, none: String, _ key: ReferenceWritableKeyPath<SubtitlesAudioPart, [String]>
        ) -> FormRow {
            let codes = self[keyPath: key]
            let names = codes.map { code in options.first { $0.code == code }?.name ?? code }
            let value =
                names.isEmpty
                ? none : names.count > 3 ? names.prefix(3).joined(separator: ", ") + "…" : names.joined(separator: ", ")
            weak var shown: FormRow?
            let row = FormRow.link(title, value: value, theme: theme) { [weak self] in
                guard let self, let shown else { return }
                self.menu(of: key, none: none).popUp(
                    positioning: nil, at: NSPoint(x: shown.bounds.maxX - 240, y: shown.bounds.maxY), in: shown)
            }
            shown = row
            return row
        }

        private func menu(of key: ReferenceWritableKeyPath<SubtitlesAudioPart, [String]>, none: String) -> NSMenu {
            let codes = self[keyPath: key]
            let menu = NSMenu()
            let cleared = MenuAction(none) { [weak self] in self?.choose(key, []) }
            cleared.state = codes.isEmpty ? .on : .off
            menu.addItem(cleared)
            menu.addItem(.separator())
            let known = Set(options.map(\.code))
            for option in codes.filter({ !known.contains($0) }).map({ (code: $0, name: $0) }) + options {
                let place = codes.firstIndex(of: option.code)
                let item = MenuAction(place.map { "\(option.name)  \($0 + 1)" } ?? option.name) { [weak self] in
                    var next = codes
                    if let place { next.remove(at: place) } else { next.append(option.code) }
                    self?.choose(key, next)
                }
                item.state = place == nil ? .off : .on
                menu.addItem(item)
            }
            return menu
        }

        private func choose(_ key: ReferenceWritableKeyPath<SubtitlesAudioPart, [String]>, _ codes: [String]) {
            self[keyPath: key] = codes
            render()
            commit()
        }

        /// Saves what changed; what changes while it saves is saved next.
        private func commit() {
            guard changed, !saving, var prefs = saved else { return }
            prefs.audioLanguages = audio
            prefs.subtitleLanguages = subtitles
            prefs.secondarySubtitleLanguages = secondary
            prefs.subtitleMode = mode
            saving = true
            failure = nil
            section?.footer = MavioStrings.settingsLanguagesOrderHint
            let client = model.client
            loading = Task { [weak self] in
                do {
                    try await client.setPlaybackPreferences(preferences: prefs)
                    self?.saving = false
                    self?.saved = prefs
                    self?.commit()
                } catch {
                    self?.saving = false
                    self?.failure = error.reason
                    self?.section?.footer = error.reason
                }
            }
        }
    }
#endif
