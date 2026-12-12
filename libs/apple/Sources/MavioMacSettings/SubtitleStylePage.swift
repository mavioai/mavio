#if os(macOS)
    import AppKit
    import MavioMac
    import MavioPlayer
    import SwiftUI

    /// The subtitle style's settings (docs/clients.md §6.3.36), as the web
    /// UI's, a part of Playback: under its title, with Restore Defaults
    /// beside it, the kind of device whose style is set over a preview of a
    /// subtitle over a secondary one; the system's caption style or a
    /// preset's, the size and position; the text and background on request;
    /// the secondary subtitle's size and color and ASS tracks' override.
    /// Each change is saved
    /// at once, to this device, or to the account on every server for a
    /// kind of device; the Mac in television mode is a television.
    @MainActor
    final class SubtitleStylePart {
        /// The part's heading over its sections.
        let view: FormPart
        private let model: AppModel
        private let theme: Theme
        private var looks: SubtitleLooks?
        private var style: SubtitleStyle?
        private var failure: String?
        private var loading: Task<Void, Never>?
        private var preview: NSHostingView<SubtitleStylePreview>?
        /// Whether the font, colors, edge and background show.
        private var more = false

        /// The part of model's subtitle style, in theme.
        init(model: AppModel, theme: Theme) {
            self.model = model
            self.theme = theme
            view = FormPart(theme: theme)
            load()
        }

        isolated deinit { loading?.cancel() }

        private func load() {
            view.setSections([SettingsParts.loading()])
            loading = Task { [weak self] in
                guard let self else { return }
                let looks = await SubtitleLooks.load(self.model.client, kind: self.theme.isTV ? .tv : .computer)
                (self.looks, self.style) = (looks, looks.style)
                self.render()
            }
        }

        /// Shares as percentages, step apart, from a range.
        private static func percents(_ range: ClosedRange<CGFloat>, step: CGFloat, with value: CGFloat)
            -> [(String, CGFloat)]
        {
            var values = Array(stride(from: range.lowerBound, through: range.upperBound + step / 2, by: step))
                .map { ($0 / step).rounded() * step }
            if !values.contains(where: { abs($0 - value) < 0.001 }) { values = (values + [value]).sorted() }
            return values.map { ("\(Int(($0 * 100).rounded()))%", $0) }
        }

        private func render() {
            guard let style, let looks else { return }
            var sections: [NSView] = [lookSection(style, looks)]
            let custom = !style.followSystem
            var basics: [NSView] = [
                FormRow.toggle(MavioStrings.subtitleStyleFollowSystem, isOn: style.followSystem, theme: theme) {
                    [weak self] on in
                    guard let self, let style = self.style else { return }
                    var next = style.with(.standard)
                    if on {
                        next = style
                        next.followSystem = true
                    }
                    self.save(next, render: true)
                }
            ]
            if custom {
                var presets = SubtitlePreset.all.map { ($0.label, Optional($0)) }
                if style.preset == nil { presets.append((MavioStrings.subtitleStylePresetCustom, nil)) }
                basics.append(
                    FormRow.choice(
                        MavioStrings.subtitleStylePreset, options: presets, selected: style.preset, theme: theme
                    ) {
                        [weak self] preset in
                        guard let self, let preset, let style = self.style else { return }
                        self.save(style.with(preset), render: true)
                    })
            }
            basics.append(
                choice(MavioStrings.subtitleStyleSize, \.size, Self.percents(0.5...2, step: 0.05, with: style.size)))
            basics.append(
                choice(
                    MavioStrings.subtitleStylePosition, \.bottomMargin,
                    Self.percents(0...0.3, step: 0.01, with: style.bottomMargin)))
            sections.append(
                FormSection(
                    footer: style.followSystem ? MavioStrings.subtitleStyleFollowSystemFooter : nil, rows: basics,
                    theme: theme))
            if custom {
                let chevron = IconView(more ? "expand" : "forward", size: 14, color: theme.colors.textTertiary)
                var rows: [NSView] = [
                    FormRow(MavioStrings.subtitleStyleTextBackground, accessory: chevron, theme: theme) {
                        [weak self] in
                        guard let self else { return }
                        self.more.toggle()
                        self.render()
                    }
                ]
                if more {
                    rows.append(
                        choice(MavioStrings.subtitleStyleFont, \.font, SubtitleStyle.Font.all.map { ($0.label, $0) }))
                    rows.append(
                        FormRow.toggle(MavioStrings.subtitleStyleBold, isOn: style.bold, theme: theme) { [weak self] in
                            self?.change(\.bold, $0)
                        })
                    rows += colorRows(MavioStrings.subtitleStyleColor, \.textColor)
                    rows.append(
                        choice(
                            MavioStrings.subtitleStyleEdge, \.edge, SubtitleStyle.Edge.all.map { ($0.label, $0) },
                            render: true))
                    if style.edge != .none {
                        rows += colorRows(MavioStrings.subtitleStyleEdgeColor, \.edgeColor, opacity: false)
                    }
                    rows += colorRows(MavioStrings.subtitleStyleBackground, \.backgroundColor)
                }
                sections.append(FormSection(rows: rows, theme: theme))
            }
            let secondary: [NSView] =
                [
                    choice(
                        MavioStrings.subtitleStyleSecondarySize, \.originalSize,
                        Self.percents(0.5...1, step: 0.05, with: style.originalSize))
                ] + colorRows(MavioStrings.subtitleStyleSecondaryColor, \.originalColor)
            sections.append(
                FormSection(footer: MavioStrings.subtitleStyleSecondaryFooter, rows: secondary, theme: theme))
            sections.append(
                FormSection(
                    footer: MavioStrings.subtitleStyleAssFooter,
                    rows: [
                        choice(
                            MavioStrings.subtitleStyleAss, \.assOverride,
                            SubtitleStyle.ASSOverride.all.map { ($0.label, $0) })
                    ], theme: theme))
            view.setSections(sections)
            FocusEngine.active(for: view)?.schedule()
        }

        /// The look's title with Restore Defaults beside it, over a card of
        /// the kind of device chosen and the preview of its style.
        private func lookSection(_ style: SubtitleStyle, _ looks: SubtitleLooks) -> NSView {
            let title = NSTextField.label(
                MavioStrings.subtitleStyleTitle, theme.fonts.headline, color: theme.colors.textPrimary)
            let reset = MavioButton(MavioStrings.subtitleStyleReset, kind: .link, theme: theme) { [weak self] in
                self?.update { looks, client in try await looks.reset(client) }
            }
            reset.isEnabled = looks.resettable
            let header = NSStackView.horizontal([title, Spacer(), reset], spacing: MavioSpacing.s12)
            let headerBox = NSView()
            headerBox.translatesAutoresizingMaskIntoConstraints = false
            headerBox.addFilling(header, insets: .symmetric(horizontal: MavioSpacing.s4))
            let scopes = SubtitleScope.offered
            let pills = PillTabs(
                scopes.map(\.shortLabel), selected: scopes.firstIndex(of: looks.scope) ?? 0, theme: theme)
            pills.onChange = { [weak self] i in self?.update { looks, _ in looks.change(to: scopes[i]) } }
            let screen = looks.shownKind.previewScreen
            let preview = NSHostingView(rootView: Self.preview(style, screen))
            preview.translatesAutoresizingMaskIntoConstraints = false
            preview.widthAnchor.constraint(equalTo: preview.heightAnchor, multiplier: screen.ratio).isActive = true
            preview.widthAnchor.constraint(lessThanOrEqualToConstant: 448).isActive = true
            self.preview = preview
            let stack = NSStackView.vertical([pills, preview], spacing: MavioSpacing.s16, alignment: .centerX)
            // As wide as the card allows, up to the web UI's 448 points.
            let wide = preview.widthAnchor.constraint(equalTo: stack.widthAnchor)
            wide.priority = .defaultHigh
            wide.isActive = true
            var footer = MavioStrings.subtitleStyleScopeHint(kind: looks.kind.label)
            if let failure { footer = failure }
            let card = FormSection(footer: footer, rows: [SettingsParts.padded(stack, theme: theme)], theme: theme)
            let part = NSStackView.vertical([headerBox, card], spacing: MavioSpacing.s8)
            headerBox.widthAnchor.constraint(equalTo: part.widthAnchor).isActive = true
            card.widthAnchor.constraint(equalTo: part.widthAnchor).isActive = true
            return part
        }

        private static func preview(_ style: SubtitleStyle, _ screen: SubtitleStylePreview.Screen)
            -> SubtitleStylePreview
        {
            SubtitleStylePreview(
                style: style.resolved(), primary: MavioStrings.subtitleStylePreviewPrimary,
                secondary: MavioStrings.subtitleStylePreviewSecondary, screen: screen)
        }

        /// A row choosing a part of the style among options.
        private func choice<V: Equatable>(
            _ title: String, _ key: WritableKeyPath<SubtitleStyle, V>, _ options: [(String, V)], render: Bool = false
        ) -> FormRow {
            FormRow.choice(title, options: options, selected: style?[keyPath: key] ?? options[0].1, theme: theme) {
                [weak self] in self?.change(key, $0, render: render)
            }
        }

        /// The rows of a 0xRRGGBBAA color of the style: its color among
        /// those offered, and its opacity.
        private func colorRows(_ title: String, _ key: WritableKeyPath<SubtitleStyle, UInt32>, opacity: Bool = true)
            -> [NSView]
        {
            let color = style?[keyPath: key] ?? 0xFFFF_FFFF
            var colors = SubtitleColorChoice.all.map { ($0.label, $0.rgb) }
            if !colors.contains(where: { $0.1 == color >> 8 }) {
                colors.append((String(format: "#%06X", color >> 8), color >> 8))
            }
            var rows: [NSView] = [
                FormRow.choice(title, options: colors, selected: color >> 8, theme: theme) { [weak self] rgb in
                    guard let self, let style = self.style else { return }
                    self.change(key, rgb << 8 | style[keyPath: key] & 0xFF)
                }
            ]
            if opacity {
                let alpha = CGFloat(color & 0xFF) / 255
                rows.append(
                    FormRow.choice(
                        MavioStrings.subtitleStyleOpacity, options: Self.percents(0...1, step: 0.05, with: alpha),
                        selected: alpha, theme: theme
                    ) { [weak self] alpha in
                        guard let self, let style = self.style else { return }
                        self.change(key, style[keyPath: key] & 0xFFFF_FF00 | UInt32((alpha * 255).rounded()))
                    })
            }
            return rows
        }

        private func change<V>(_ key: WritableKeyPath<SubtitleStyle, V>, _ value: V, render: Bool = false) {
            guard var next = style else { return }
            next[keyPath: key] = value
            save(next, render: render)
        }

        /// Shows a style and saves it where it is kept: the whole page again
        /// when the rows shown change, else the preview alone.
        private func save(_ next: SubtitleStyle, render: Bool) {
            style = next
            failure = nil
            if render {
                self.render()
            } else if let looks {
                preview?.rootView = Self.preview(next, looks.shownKind.previewScreen)
            }
            update(render: false) { looks, client in try await looks.save(next, client) }
        }

        /// Changes the styles, showing the style they then give.
        private func update(
            render: Bool = true, _ change: @escaping @MainActor (inout SubtitleLooks, Client) async throws -> Void
        ) {
            guard var next = looks else { return }
            failure = nil
            let client = model.client
            loading = Task { [weak self] in
                do {
                    try await change(&next, client)
                } catch is CancellationError {
                    return
                } catch {
                    self?.failure = error.reason
                }
                guard let self else { return }
                self.looks = next
                if render || self.failure != nil {
                    self.style = next.style
                    self.render()
                }
            }
        }
    }
#endif
