import Foundation
#if canImport(UIKit)
    import UIKit
#endif
import MavioDesign
import MavioKit
import MavioPlayer

/// The subtitle style (docs/clients.md §6.3.36) where it is kept: the
/// user's account on every server, for each kind of device, through the
/// shared core, or this device alone, in its settings.
extension SubtitleStyle {
    /// Where this device keeps a style of its own.
    public static let deviceKey = "subtitles.style"

    /// The style this device keeps for itself, in place of its kind's in
    /// the account; nil for the account's.
    public static var device: SubtitleStyle? {
        get {
            UserDefaults.standard.data(forKey: deviceKey).flatMap { try? JSONDecoder().decode(Self.self, from: $0) }
        }
        set {
            if let newValue, let data = try? JSONEncoder().encode(newValue) {
                UserDefaults.standard.set(data, forKey: deviceKey)
            } else {
                UserDefaults.standard.removeObject(forKey: deviceKey)
            }
        }
    }

    /// The style of a kind of device the user chose none for.
    public static func `default`(_ kind: DeviceKind) -> SubtitleStyle {
        SubtitleStyle(defaultSubtitleAppearance(kind: kind))
    }

    /// The style subtitles are drawn in: this device's, else its kind's in
    /// the account, else the kind's default while it cannot be read.
    @MainActor public static func current(_ client: Client, kind: DeviceKind = .current) async -> SubtitleStyle {
        if let device { return device }
        let prefs = try? await client.playbackPreferences()
        return prefs.map { SubtitleStyle(playbackSubtitleAppearance(preferences: $0, kind: kind).appearance) }
            ?? .default(kind)
    }

    /// Keeps the style where it is kept: on this device while it keeps its
    /// own, else in the account for its kind on every server.
    @MainActor public func save(_ client: Client, kind: DeviceKind = .current) async throws {
        if Self.device != nil {
            Self.device = self
            return
        }
        _ = try await client.setSubtitleAppearance(kinds: [kind], appearance: appearance)
    }

    /// The style of the core's appearance.
    public init(_ a: SubtitleAppearance) {
        self.init()
        followSystem = a.followSystem
        size = CGFloat(a.size)
        font =
            switch a.font {
            case .system: .system
            case .sans: .sans
            case .serif: .serif
            case .rounded: .rounded
            case .monospace: .monospace
            }
        bold = a.bold
        textColor = a.textColor
        edge =
            switch a.edge {
            case .shadow: .shadow
            case .none: .none
            case .outline: .outline
            case .dropShadow: .dropShadow
            case .raised: .raised
            case .depressed: .depressed
            }
        edgeColor = a.edgeColor
        backgroundColor = a.backgroundColor
        bottomMargin = CGFloat(a.bottomMargin)
        originalSize = CGFloat(a.originalSize)
        originalColor = a.originalColor
        assOverride =
            switch a.assOverride {
            case .keep: .keep
            case .scale: .scale
            case .force: .force
            }
    }

    /// The core's appearance of the style.
    public var appearance: SubtitleAppearance {
        let font: SubtitleFont =
            switch font {
            case .system: .system
            case .sans: .sans
            case .serif: .serif
            case .rounded: .rounded
            case .monospace: .monospace
            }
        let edge: SubtitleEdge =
            switch edge {
            case .shadow: .shadow
            case .none: .none
            case .outline: .outline
            case .dropShadow: .dropShadow
            case .raised: .raised
            case .depressed: .depressed
            }
        let assOverride: AssOverride =
            switch assOverride {
            case .keep: .keep
            case .scale: .scale
            case .force: .force
            }
        return SubtitleAppearance(
            followSystem: followSystem, size: Float(size), font: font, bold: bold, textColor: textColor,
            edge: edge, edgeColor: edgeColor, backgroundColor: backgroundColor, bottomMargin: Float(bottomMargin),
            originalSize: Float(originalSize), originalColor: originalColor, assOverride: assOverride)
    }

    /// The style in a preset's look, keeping its position and ASS override.
    public func with(_ preset: SubtitlePreset) -> SubtitleStyle {
        SubtitleStyle(subtitleAppearanceWithPreset(appearance: appearance, preset: preset))
    }

    /// The preset the style's look is, if any.
    public var preset: SubtitlePreset? { subtitleAppearancePreset(appearance: appearance) }

    /// The size a step smaller or larger, within 50% and 200%.
    public func stepped(_ by: Int) -> CGFloat {
        min(max(((size + CGFloat(by) * 0.1) * 20).rounded() / 20, 0.5), 2)
    }
}

extension DeviceKind {
    /// The kinds, smallest screen first.
    public static let all: [DeviceKind] = [.phone, .tablet, .computer, .tv]

    /// The kind of this device; the Mac in television mode is a
    /// television, which its pages say themselves.
    @MainActor public static var current: DeviceKind {
        #if os(tvOS)
            .tv
        #elseif os(macOS)
            .computer
        #else
            UIDevice.current.userInterfaceIdiom == .pad ? .tablet : .phone
        #endif
    }

    /// Its name.
    public var label: String {
        switch self {
        case .phone: MavioStrings.subtitleStyleKindPhone
        case .tablet: MavioStrings.subtitleStyleKindTablet
        case .computer: MavioStrings.subtitleStyleKindComputer
        case .tv: MavioStrings.subtitleStyleKindTv
        }
    }
}

/// The devices a subtitle style applies to.
public enum SubtitleScope: Hashable, Sendable {
    /// Every device of a kind.
    case kind(DeviceKind)
    /// This device alone.
    case device

    /// The scopes offered: each kind, this device.
    public static let offered: [SubtitleScope] = DeviceKind.all.map { .kind($0) } + [.device]

    /// Its name as a choice beside the others.
    public var shortLabel: String {
        switch self {
        case .kind(.phone): MavioStrings.subtitleStyleScopePhone
        case .kind(.tablet): MavioStrings.subtitleStyleScopeTablet
        case .kind(.tv): MavioStrings.subtitleStyleScopeTv
        case .kind: MavioStrings.subtitleStyleScopeComputer
        case .device: MavioStrings.subtitleStyleScopeDeviceShort
        }
    }
}

/// The user's subtitle styles as their settings show them: this device's
/// own, and each kind's in the account, any of which is shown and changed.
public struct SubtitleLooks: Sendable {
    /// The kind of this device.
    public let kind: DeviceKind
    /// Each kind's style in the account, and whether the user chose it.
    public private(set) var kinds: [DeviceKind: (style: SubtitleStyle, chosen: Bool)]
    /// The scope the user picked, until the styles say it themselves.
    private var picked: SubtitleScope?

    /// The styles of preferences, for a device of kind.
    public init(kind: DeviceKind, preferences: PlaybackPreferences?) {
        self.kind = kind
        kinds = [:]
        for k in DeviceKind.all {
            let a = preferences.map { playbackSubtitleAppearance(preferences: $0, kind: k) }
            kinds[k] = (a.map { SubtitleStyle($0.appearance) } ?? .default(k), a?.chosen ?? false)
        }
    }

    /// The styles in the account, read from the first server signed in to.
    @MainActor public static func load(_ client: Client, kind: DeviceKind = .current) async -> SubtitleLooks {
        SubtitleLooks(kind: kind, preferences: try? await client.playbackPreferences())
    }

    /// The devices the style shown applies to: this device's kind, unless
    /// the user picked another.
    public var scope: SubtitleScope {
        if SubtitleStyle.device != nil { return .device }
        return picked ?? .kind(kind)
    }

    /// The kinds the style shown is saved for.
    private var scopeKinds: [DeviceKind] {
        switch scope {
        case .kind(let k): [k]
        case .device: []
        }
    }

    /// The kind whose style is shown: the kind picked, else this device's.
    public var shownKind: DeviceKind {
        if case .kind(let k) = scope { return k }
        return kind
    }

    /// The style shown: this device's own, else that of the kind picked,
    /// else this device's kind's.
    public var style: SubtitleStyle {
        if let device = SubtitleStyle.device { return device }
        if case .kind(let k) = scope { return kinds[k]!.style }
        return kinds[kind]!.style
    }

    /// Whether the style differs from what restoring the defaults gives.
    public var resettable: Bool {
        scope == .device ? SubtitleStyle.device != kinds[kind]!.style : scopeKinds.contains { kinds[$0]!.chosen }
    }

    private mutating func apply(_ prefs: PlaybackPreferences) {
        let picked = picked
        self = SubtitleLooks(kind: kind, preferences: prefs)
        self.picked = picked
    }

    /// Saves a style for the devices of the scope.
    public mutating func save(_ style: SubtitleStyle, _ client: Client) async throws {
        if scope == .device {
            SubtitleStyle.device = style
            return
        }
        let saved = scopeKinds
        for k in saved { kinds[k] = (style, true) }
        apply(try await client.setSubtitleAppearance(kinds: saved, appearance: style.appearance))
    }

    /// Shows the style of other devices: a kind's its own; this device
    /// alone starts from the style it draws, its kind's.
    public mutating func change(to next: SubtitleScope) {
        SubtitleStyle.device = next == .device ? kinds[kind]!.style : nil
        picked = next == .device ? nil : next
    }

    /// Takes the devices of the scope back to their defaults, or this
    /// device's own style back to its kind's.
    public mutating func reset(_ client: Client) async throws {
        if scope == .device {
            SubtitleStyle.device = kinds[kind]!.style
            return
        }
        apply(try await client.setSubtitleAppearance(kinds: scopeKinds, appearance: nil))
    }
}

extension SubtitlePreset {
    /// The presets in the order offered.
    public static let all: [SubtitlePreset] = [.standard, .large, .highContrast, .boxed]

    /// Its name.
    public var label: String {
        switch self {
        case .standard: MavioStrings.subtitleStylePresetStandard
        case .large: MavioStrings.subtitleStylePresetLarge
        case .highContrast: MavioStrings.subtitleStylePresetHighContrast
        case .boxed: MavioStrings.subtitleStylePresetBoxed
        }
    }
}

extension SubtitleStyle.Font {
    /// The fonts in the order offered.
    public static let all: [Self] = [.system, .sans, .serif, .rounded, .monospace]

    /// Its name.
    public var label: String {
        switch self {
        case .system: MavioStrings.subtitleStyleFontSystem
        case .sans: MavioStrings.subtitleStyleFontSans
        case .serif: MavioStrings.subtitleStyleFontSerif
        case .rounded: MavioStrings.subtitleStyleFontRounded
        case .monospace: MavioStrings.subtitleStyleFontMonospace
        }
    }
}

extension SubtitleStyle.Edge {
    /// The edges in the order offered.
    public static let all: [Self] = [.shadow, .none, .outline, .dropShadow, .raised, .depressed]

    /// Its name.
    public var label: String {
        switch self {
        case .shadow: MavioStrings.subtitleStyleEdgeShadow
        case .none: MavioStrings.subtitleStyleEdgeNone
        case .outline: MavioStrings.subtitleStyleEdgeOutline
        case .dropShadow: MavioStrings.subtitleStyleEdgeDropShadow
        case .raised: MavioStrings.subtitleStyleEdgeRaised
        case .depressed: MavioStrings.subtitleStyleEdgeDepressed
        }
    }
}

extension SubtitleStyle.ASSOverride {
    /// The overrides in the order offered.
    public static let all: [Self] = [.keep, .scale, .force]

    /// Its name.
    public var label: String {
        switch self {
        case .keep: MavioStrings.subtitleStyleAssKeep
        case .scale: MavioStrings.subtitleStyleAssScale
        case .force: MavioStrings.subtitleStyleAssForce
        }
    }
}

/// A color offered for subtitles: its 0xRRGGBB and name.
public struct SubtitleColorChoice: Sendable, Identifiable {
    /// The color, 0xRRGGBB.
    public let rgb: UInt32
    /// Its name.
    public let label: String
    /// Its identity, the color.
    public var id: UInt32 { rgb }

    /// The colors offered.
    public static var all: [SubtitleColorChoice] {
        [
            .init(rgb: 0xFFFFFF, label: MavioStrings.subtitleStyleColorWhite),
            .init(rgb: 0xFFE600, label: MavioStrings.subtitleStyleColorYellow),
            .init(rgb: 0x00FFFF, label: MavioStrings.subtitleStyleColorCyan),
            .init(rgb: 0x00FF00, label: MavioStrings.subtitleStyleColorGreen),
            .init(rgb: 0xFF00FF, label: MavioStrings.subtitleStyleColorMagenta),
            .init(rgb: 0xFF0000, label: MavioStrings.subtitleStyleColorRed),
            .init(rgb: 0x0000FF, label: MavioStrings.subtitleStyleColorBlue),
            .init(rgb: 0x808080, label: MavioStrings.subtitleStyleColorGray),
            .init(rgb: 0x000000, label: MavioStrings.subtitleStyleColorBlack),
        ]
    }
}

extension DeviceKind {
    /// The screen the subtitle style's preview draws for the kind.
    public var previewScreen: SubtitleStylePreview.Screen {
        switch self {
        case .phone: .phone
        case .tablet: .tablet
        case .tv: .tv
        case .computer: .computer
        }
    }
}

extension SecondarySubtitle: SecondaryLines {
    /// The text showing at a time of the source, in seconds; nil for none.
    public func text(at time: TimeInterval) -> String? { textAt(at: time)?.text }
}
