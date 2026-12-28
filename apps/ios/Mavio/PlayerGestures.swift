import AVFoundation
import MediaPlayer
import MavioUI
import SwiftUI

/// What a vertical swipe over the player changes: the screen's brightness
/// on the left half, the volume on the right (docs/clients.md §6.5).
enum SwipeLevel: Equatable {
    case brightness
    case volume

    var icon: String { self == .brightness ? "lightMode" : "volume" }
}

/// The level a swipe sets and what it set it to, which the player shows.
struct LevelShown: Equatable {
    let kind: SwipeLevel
    var value: Double
}

/// The swipe in progress: what it changes and the level it started from.
struct SwipeStart {
    let kind: SwipeLevel
    let value: Double
}

/// The system's volume, which only `MPVolumeView`'s slider sets; the view
/// sits in the player hidden, which also keeps the system's volume HUD away.
@MainActor
final class SystemVolume {
    fileprivate weak var slider: UISlider?

    /// The volume, 0 to 1.
    var value: Double {
        get { Double(slider?.value ?? AVAudioSession.sharedInstance().outputVolume) }
        set { slider?.setValue(Float(min(max(newValue, 0), 1)), animated: false) }
    }
}

/// The hidden `MPVolumeView` whose slider `SystemVolume` moves.
struct VolumeView: UIViewRepresentable {
    let volume: SystemVolume

    func makeUIView(context: Context) -> MPVolumeView {
        let view = MPVolumeView(frame: CGRect(x: -100, y: -100, width: 1, height: 1))
        view.alpha = 0.01
        volume.slider = view.subviews.compactMap { $0 as? UISlider }.first
        return view
    }

    func updateUIView(_ view: MPVolumeView, context: Context) {
        if volume.slider == nil { volume.slider = view.subviews.compactMap { $0 as? UISlider }.first }
    }
}

/// The screen's brightness, 0 to 1, of the scene the app shows in.
@MainActor
enum Brightness {
    private static var screen: UIScreen? {
        UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.screen }.first
    }

    static var value: Double {
        get { Double(screen?.brightness ?? 0.5) }
        set { screen?.brightness = CGFloat(min(max(newValue, 0), 1)) }
    }
}

/// The level a swipe sets, shown at the top of the player: its icon over a
/// bar, in glass.
struct LevelIndicator: View {
    let level: LevelShown
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(spacing: MavioSpacing.s12) {
            Icon(level.kind.icon, fill: true, size: 18)
            GeometryReader { geo in
                Capsule().fill(palette.trackBg)
                    .overlay(alignment: .leading) {
                        Capsule().fill(palette.trackPlayed).frame(width: geo.size.width * level.value)
                    }
            }
            .frame(width: 120, height: 4)
        }
        .foregroundStyle(palette.inkPrimary)
        .padding(.horizontal, MavioSpacing.s16)
        .frame(height: 40)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
        .environment(\.colorScheme, .dark)
        .accessibilityElement()
        .accessibilityValue(Text(level.value, format: .percent.precision(.fractionLength(0))))
    }
}

/// The sideways swipe that seeks: where it started and where it goes.
struct SeekSwipe: Equatable {
    let from: TimeInterval
    var target: TimeInterval

    var forward: Bool { target >= from }
}

/// What the player says for a while, as a screenshot saved.
struct Notice: Equatable {
    let icon: String
    let text: String
}

/// What the player shows at its top for a while: an icon beside its
/// content, in glass.
struct PlayerIndicator<Content: View>: View {
    let icon: String
    @ViewBuilder let content: Content
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(spacing: MavioSpacing.s12) {
            Icon(icon, fill: true, size: 18)
            content
        }
        .foregroundStyle(palette.inkPrimary)
        .padding(.horizontal, MavioSpacing.s16)
        .frame(height: 40)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .combine)
    }
}

/// The speed a held press plays at, shown at the top of the player while
/// it is held: three triangles lit one after another, and what it does.
struct FastForwardIndicator: View {
    let speed: Float
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(spacing: MavioSpacing.s12) {
            TimelineView(.periodic(from: .now, by: 0.25)) { context in
                let lit = Int(context.date.timeIntervalSinceReferenceDate / 0.25) % 3
                HStack(spacing: -3) {
                    ForEach(0..<3, id: \.self) { i in
                        Triangle().fill(i == lit ? palette.inkPrimary : palette.inkMuted).frame(width: 10, height: 12)
                    }
                }
            }
            Text(MavioStrings.playerFastForwarding(speed: speed.formatted()))
                .type(MavioTypography.standard.callout).fontWeight(.semibold).monospacedDigit()
        }
        .foregroundStyle(palette.inkPrimary)
        .padding(.horizontal, MavioSpacing.s16)
        .frame(height: 40)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
        .environment(\.colorScheme, .dark)
    }
}

/// A triangle pointing right.
private struct Triangle: Shape {
    func path(in rect: CGRect) -> Path {
        Path { p in
            p.move(to: CGPoint(x: rect.minX, y: rect.minY))
            p.addLine(to: CGPoint(x: rect.maxX, y: rect.midY))
            p.addLine(to: CGPoint(x: rect.minX, y: rect.maxY))
            p.closeSubpath()
        }
    }
}

/// A button at the side of an iPhone's player, in dark glass: the lock and
/// the screenshot.
struct SideButton: View {
    let icon: String
    var fill = false
    let label: String
    let action: () -> Void
    @Environment(\.playerPalette) private var palette

    var body: some View {
        Button(action: action) {
            Icon(icon, fill: fill, size: 22)
                .foregroundStyle(palette.inkPrimary)
                .frame(width: 44, height: 44)
                .background(palette.glass.opacity(0.85), in: Circle())
                .overlay(Circle().strokeBorder(palette.glassBorder))
                .environment(\.colorScheme, .dark)
                .contentShape(.circle)
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

/// Where playback resumed, as "Resumed from 00:47:12", and Play from
/// Beginning.
struct ResumedNotice: View {
    let time: String
    let fromStart: () -> Void
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(spacing: MavioSpacing.s12) {
            Text(MavioStrings.playerResumedFrom(time: time)).monospacedDigit().foregroundStyle(palette.inkSecondary)
            Rectangle().fill(palette.glassBorder).frame(width: 1, height: 16)
            Button(action: fromStart) {
                Text(MavioStrings.itemFromStart).fontWeight(.semibold).foregroundStyle(palette.accentBorder)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
        }
        .type(MavioTypography.standard.footnote)
        .padding(.horizontal, MavioSpacing.s16)
        .frame(height: 40)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
        .environment(\.colorScheme, .dark)
    }
}
