import CoreGraphics
import MediaAccessibility
import SwiftUI

/// How subtitles look (docs/clients.md §6.3.36): the user's style, or the
/// system's caption style, whose text size scales the size, as the players
/// draw text subtitles, secondary subtitles and ASS tracks in it.
public struct SubtitleStyle: Codable, Equatable, Sendable {
    /// The font family of the text.
    public enum Font: String, Codable, Sendable { case system, sans, serif, rounded, monospace }
    /// What sets the letters off from the picture.
    public enum Edge: String, Codable, Sendable { case shadow, none, outline, dropShadow, raised, depressed }
    /// How much of an ASS track's styling gives way to the style.
    public enum ASSOverride: String, Codable, Sendable { case keep, scale, force }

    /// Whether the system's caption style is followed.
    public var followSystem = true
    /// The size, where 1 is a line 1/18 of the picture's height.
    public var size: CGFloat = 1
    /// The font family.
    public var font = Font.system
    /// Whether the text is bold.
    public var bold = false
    /// 0xRRGGBBAA.
    public var textColor: UInt32 = 0xFFFF_FFFF
    /// The edge around the text.
    public var edge = Edge.shadow
    /// 0xRRGGBBAA.
    public var edgeColor: UInt32 = 0x0000_00FF
    /// The box behind the lines, 0xRRGGBBAA; transparent for none.
    public var backgroundColor: UInt32 = 0
    /// How far above the picture's bottom the last line ends, as a share of its height.
    public var bottomMargin: CGFloat = 0.06
    /// The secondary subtitle's size, as a share of the subtitle's.
    public var originalSize: CGFloat = 0.75
    /// The secondary subtitle's color, 0xRRGGBBAA.
    public var originalColor: UInt32 = 0xFFFF_FFB8
    /// How much of an ASS track's styling gives way.
    public var assOverride = ASSOverride.keep

    /// The share of the picture's height a line of size 1 takes.
    public static let sizeFraction: CGFloat = 1.0 / 18

    /// The style until the user chooses one: the system's.
    public init() {}

    /// The style drawn: this one, or the system's caption style with this
    /// one's size, position and secondary subtitle's settings while it is followed.
    public func resolved() -> SubtitleStyle {
        guard followSystem else { return self }
        var style = self
        let domain = MACaptionAppearanceDomain.user
        var behavior = MACaptionAppearanceBehavior.useValue
        let text = MACaptionAppearanceCopyForegroundColor(domain, &behavior).takeRetainedValue()
        let textOpacity = MACaptionAppearanceGetForegroundOpacity(domain, &behavior)
        let box = MACaptionAppearanceCopyBackgroundColor(domain, &behavior).takeRetainedValue()
        let boxOpacity = MACaptionAppearanceGetBackgroundOpacity(domain, &behavior)
        style.textColor = Self.rgba(text, opacity: textOpacity)
        style.backgroundColor = Self.rgba(box, opacity: boxOpacity)
        style.size = size * MACaptionAppearanceGetRelativeCharacterSize(domain, &behavior)
        style.edgeColor = 0x0000_00FF
        style.edge =
            switch MACaptionAppearanceGetTextEdgeStyle(domain, &behavior) {
            case .none: .none
            case .uniform: .outline
            case .dropShadow: .dropShadow
            case .raised: .raised
            case .depressed: .depressed
            default: .shadow
            }
        let descriptor = MACaptionAppearanceCopyFontDescriptorForStyle(domain, &behavior, .default)
            .takeRetainedValue()
        let name = CTFontDescriptorCopyAttribute(descriptor, kCTFontFamilyNameAttribute) as? String
        style.font = Self.font(named: name)
        return style
    }

    /// A system caption font's family as one of ours.
    private static func font(named name: String?) -> Font {
        guard let name = name?.lowercased() else { return .system }
        if name.contains("mono") || name.contains("courier") || name.contains("menlo") { return .monospace }
        if name.contains("rounded") || name.contains("marker") { return .rounded }
        if name.contains("serif") && !name.contains("sans") || name.contains("times") || name.contains("georgia") {
            return .serif
        }
        return .system
    }

    private static func rgba(_ color: CGColor, opacity: CGFloat) -> UInt32 {
        let srgb = color.converted(to: CGColorSpace(name: CGColorSpace.sRGB)!, intent: .defaultIntent, options: nil)
        let c = srgb?.components ?? [1, 1, 1, 1]
        let (r, g, b) = c.count >= 3 ? (c[0], c[1], c[2]) : (c[0], c[0], c[0])
        let byte = { (v: CGFloat) in UInt32(max(0, min(1, v)) * 255 + 0.5) }
        return byte(r) << 24 | byte(g) << 16 | byte(b) << 8 | byte(opacity)
    }

    /// A 0xRRGGBBAA color in SwiftUI.
    public static func color(_ rgba: UInt32) -> Color {
        Color(
            .sRGB, red: Double(rgba >> 24 & 0xFF) / 255, green: Double(rgba >> 16 & 0xFF) / 255,
            blue: Double(rgba >> 8 & 0xFF) / 255, opacity: Double(rgba & 0xFF) / 255)
    }

    /// A 0xRRGGBBAA color in Core Graphics.
    public static func cgColor(_ rgba: UInt32) -> CGColor {
        CGColor(
            srgbRed: CGFloat(rgba >> 24 & 0xFF) / 255, green: CGFloat(rgba >> 16 & 0xFF) / 255,
            blue: CGFloat(rgba >> 8 & 0xFF) / 255, alpha: CGFloat(rgba & 0xFF) / 255)
    }

    /// The font of text of a size in points.
    public func swiftUIFont(size points: CGFloat) -> SwiftUI.Font {
        let weight: SwiftUI.Font.Weight = bold ? .bold : .medium
        return switch font {
        case .system, .sans: .system(size: points, weight: weight)
        case .serif: .system(size: points, weight: weight, design: .serif)
        case .rounded: .system(size: points, weight: weight, design: .rounded)
        case .monospace: .system(size: points, weight: weight, design: .monospaced)
        }
    }

    /// The edges of text of a size in points, as shadows: their color, blur
    /// radius and offset.
    public func shadows(size points: CGFloat) -> [(color: Color, radius: CGFloat, x: CGFloat, y: CGFloat)] {
        let color = Self.color(edgeColor)
        let light = Color.white.opacity(0.35)
        let d = max(1, points * 0.06)
        switch edge {
        case .none:
            return []
        case .shadow:
            return [(color, 2, 0, 0), (color, 4, 0, 0)]
        case .outline:
            // Four hard shadows around the letters, as a stroke.
            return [(color, 0, d, 0), (color, 0, -d, 0), (color, 0, 0, d), (color, 0, 0, -d), (color, 0.5, 0, 0)]
        case .dropShadow:
            return [(color, 0, points * 0.07, points * 0.07)]
        case .raised:
            return [(color, 0, points * 0.04, points * 0.04), (light, 0, -points * 0.02, -points * 0.02)]
        case .depressed:
            return [(color, 0, -points * 0.04, -points * 0.04), (light, 0, points * 0.02, points * 0.02)]
        }
    }
}
