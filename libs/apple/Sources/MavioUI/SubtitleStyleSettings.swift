import MavioCommon
import MavioDesign
import MavioKit
import MavioPlayer
import SwiftUI

/// The subtitle style's settings (docs/clients.md §6.3.36), as the web
/// UI's, a part of Playback's page: under its title, with Restore Defaults
/// beside it, the kind of device whose style is set over a preview of a
/// subtitle over a secondary one; the system's caption style or a
/// preset's, the size and position; the text and background on request;
/// the secondary subtitle's size and color and ASS tracks' override, as
/// sections of the page's list. Each
/// change is saved at once, to this device, or to the account on every
/// server for a kind of device.
public struct SubtitleStyleSections: View {
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    @State private var looks: SubtitleLooks?
    @State private var style: SubtitleStyle?
    @State private var failure: String?
    /// Whether the font, colors, edge and background show.
    @State private var more = false

    /// The sections of the user's subtitle style.
    public init() {}

    /// The view's content.
    public var body: some View {
        Section {
            if let looks, let style {
                VStack(spacing: MavioSpacing.s16) {
                    Picker(MavioStrings.subtitleStyleAppliesTo, selection: scopeBinding(looks)) {
                        ForEach(SubtitleScope.offered, id: \.self) { Text($0.shortLabel).tag($0) }
                    }
                    .pickerStyle(.segmented)
                    .fieldLabelHidden()
                    SubtitleStylePreview(
                        style: style.resolved(), primary: MavioStrings.subtitleStylePreviewPrimary,
                        secondary: MavioStrings.subtitleStylePreviewSecondary,
                        screen: looks.shownKind.previewScreen
                    )
                    .frame(maxWidth: 448)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, MavioSpacing.s8)
            } else if failure == nil {
                ProgressView().frame(maxWidth: .infinity).listRowBackground(Color.clear)
            }
        } header: {
            HStack {
                Text(MavioStrings.subtitleStyleTitle)
                Spacer()
                Button(MavioStrings.subtitleStyleReset) { update { try await $0.reset(model.client) } }
                    .disabled(looks?.resettable != true)
                    .textCase(nil)
            }
        } footer: {
            if let failure {
                Text(failure).foregroundStyle(theme.colors.danger)
            } else if let looks {
                Text(MavioStrings.subtitleStyleScopeHint(kind: looks.kind.label))
            }
        }
        .task {
            if looks == nil {
                let looks = await SubtitleLooks.load(model.client)
                (self.looks, style) = (looks, looks.style)
            }
        }
        if let style {
            content(style)
        }
    }

    @ViewBuilder
    private func content(_ style: SubtitleStyle) -> some View {
        let custom = !style.followSystem
        Section {
            Toggle(
                MavioStrings.subtitleStyleFollowSystem,
                isOn: Binding(
                    get: { style.followSystem },
                    set: { save($0 ? with(\.followSystem, true) : style.with(.standard)) }))
            if custom {
                Picker(
                    MavioStrings.subtitleStylePreset,
                    selection: Binding(get: { style.preset }, set: { $0.map { save(style.with($0)) } })
                ) {
                    ForEach(SubtitlePreset.all, id: \.self) { Text($0.label).tag(SubtitlePreset?.some($0)) }
                    if style.preset == nil {
                        Text(MavioStrings.subtitleStylePresetCustom).tag(SubtitlePreset?.none)
                    }
                }
                .listPicker()
            }
            NumberRow(MavioStrings.subtitleStyleSize, value: binding(\.size), range: 0.5...2, step: 0.05)
            NumberRow(
                MavioStrings.subtitleStylePosition, value: binding(\.bottomMargin), range: 0...0.3, step: 0.01)
        } footer: {
            if style.followSystem {
                Text(MavioStrings.subtitleStyleFollowSystemFooter)
            }
        }
        if custom {
            Section {
                Button {
                    withAnimation { more.toggle() }
                } label: {
                    HStack {
                        Text(MavioStrings.subtitleStyleTextBackground).foregroundStyle(theme.colors.textPrimary)
                        Spacer()
                        Image(systemName: "chevron.right")
                            .font(.footnote.weight(.semibold))
                            .foregroundStyle(theme.colors.textTertiary)
                            .rotationEffect(.degrees(more ? 90 : 0))
                    }
                    .contentShape(Rectangle())
                }
                if more {
                    Picker(MavioStrings.subtitleStyleFont, selection: binding(\.font)) {
                        ForEach(SubtitleStyle.Font.all, id: \.self) { Text($0.label).tag($0) }
                    }
                    .listPicker()
                    Toggle(MavioStrings.subtitleStyleBold, isOn: binding(\.bold))
                    ColorRows(label: MavioStrings.subtitleStyleColor, color: binding(\.textColor))
                    Picker(MavioStrings.subtitleStyleEdge, selection: binding(\.edge)) {
                        ForEach(SubtitleStyle.Edge.all, id: \.self) { Text($0.label).tag($0) }
                    }
                    .listPicker()
                    if style.edge != .none {
                        ColorRows(
                            label: MavioStrings.subtitleStyleEdgeColor, color: binding(\.edgeColor), opacity: false)
                    }
                    ColorRows(label: MavioStrings.subtitleStyleBackground, color: binding(\.backgroundColor))
                }
            }
        }
        Section {
            NumberRow(
                MavioStrings.subtitleStyleSecondarySize, value: binding(\.originalSize), range: 0.5...1, step: 0.05)
            ColorRows(label: MavioStrings.subtitleStyleSecondaryColor, color: binding(\.originalColor))
        } footer: {
            Text(MavioStrings.subtitleStyleSecondaryFooter)
        }
        Section {
            Picker(MavioStrings.subtitleStyleAss, selection: binding(\.assOverride)) {
                ForEach(SubtitleStyle.ASSOverride.all, id: \.self) { Text($0.label).tag($0) }
            }
            .listPicker()
        } footer: {
            Text(MavioStrings.subtitleStyleAssFooter)
        }
    }

    /// The devices the style applies to: picking another keeps the style
    /// shown for them.
    private func scopeBinding(_ looks: SubtitleLooks) -> Binding<SubtitleScope> {
        Binding(get: { looks.scope }, set: { next in update { $0.change(to: next) } })
    }

    /// Changes the styles, showing the style they then give.
    private func update(_ change: @escaping (inout SubtitleLooks) async throws -> Void) {
        guard var next = looks else { return }
        failure = nil
        Task {
            do {
                try await change(&next)
            } catch {
                failure = (error as? CoreError)?.reason ?? error.localizedDescription
            }
            (looks, style) = (next, next.style)
        }
    }

    private func with<V>(_ key: WritableKeyPath<SubtitleStyle, V>, _ value: V) -> SubtitleStyle {
        var next = style ?? SubtitleStyle()
        next[keyPath: key] = value
        return next
    }

    private func binding<V>(_ key: WritableKeyPath<SubtitleStyle, V>) -> Binding<V> {
        Binding(get: { (style ?? SubtitleStyle())[keyPath: key] }, set: { save(with(key, $0)) })
    }

    private func save(_ next: SubtitleStyle) {
        style = next
        guard var looks else { return }
        failure = nil
        Task {
            do {
                try await looks.save(next, model.client)
                self.looks = looks
            } catch {
                failure = (error as? CoreError)?.reason ?? error.localizedDescription
            }
        }
    }
}

/// A row of a share from a range, as a percentage: a slider, or buttons a
/// step down and up on the Apple TV, which has no slider.
struct NumberRow: View {
    let label: String
    @Binding var value: CGFloat
    let range: ClosedRange<CGFloat>
    let step: CGFloat
    /// The value while a slider moves, saved once it is let go.
    @State private var moving: CGFloat?

    init(_ label: String, value: Binding<CGFloat>, range: ClosedRange<CGFloat>, step: CGFloat) {
        (self.label, _value, self.range, self.step) = (label, value, range, step)
    }

    var body: some View {
        let shown = moving ?? value
        HStack {
            Text(label)
            Spacer()
            #if os(tvOS)
                Button("−") { value = max(range.lowerBound, ((value - step) / step).rounded() * step) }
                    .disabled(value <= range.lowerBound)
                Text(percent(shown)).monospacedDigit().frame(minWidth: 80)
                Button("+") { value = min(range.upperBound, ((value + step) / step).rounded() * step) }
                    .disabled(value >= range.upperBound)
            #else
                Slider(
                    value: Binding(get: { shown }, set: { moving = $0 }), in: range, step: step,
                    onEditingChanged: { editing in
                        if !editing, let moving {
                            value = moving
                            self.moving = nil
                        }
                    }
                )
                .frame(maxWidth: 200)
                .accessibilityLabel(label)
                Text(percent(shown)).monospacedDigit().foregroundStyle(.secondary).frame(
                    minWidth: 48, alignment: .trailing)
            #endif
        }
    }

    private func percent(_ v: CGFloat) -> String { "\(Int((v * 100).rounded()))%" }
}

/// The rows of a 0xRRGGBBAA color: its color among those offered, and its opacity.
struct ColorRows: View {
    let label: String
    @Binding var color: UInt32
    var opacity = true

    var body: some View {
        let rgb = color >> 8
        let choices = SubtitleColorChoice.all
        Picker(
            selection: Binding(get: { rgb }, set: { color = $0 << 8 | color & 0xFF })
        ) {
            ForEach(choices) { Text($0.label).tag($0.rgb) }
            if !choices.contains(where: { $0.rgb == rgb }) {
                Text(String(format: "#%06X", rgb)).tag(rgb)
            }
        } label: {
            HStack {
                Circle().fill(SubtitleStyle.color(color | 0xFF)).frame(width: 18, height: 18)
                    .overlay(Circle().stroke(.secondary.opacity(0.5)))
                Text(label)
            }
        }
        .listPicker()
        if opacity {
            NumberRow(
                MavioStrings.subtitleStyleOpacity,
                value: Binding(
                    get: { CGFloat(color & 0xFF) / 255 },
                    set: { color = color & 0xFFFF_FF00 | UInt32(($0 * 255).rounded()) }),
                range: 0...1, step: 0.05)
        }
    }
}
