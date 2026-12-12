import AVFoundation
import AVKit
import AetherEngine
import SwiftUI

/// The picture of a player, with the subtitles AetherEngine hands over.
/// While a seek has not landed the subtitles hide, and after a beat the
/// picture too, behind the activity indicator the app shows.
public struct PlayerSurface: View {
    private let player: Player
    private let subtitleLift: CGFloat

    /// The picture of player, its text subtitles kept subtitleLift above
    /// the bottom, out of the way of the controls while they show.
    public init(player: Player, subtitleLift: CGFloat = 0) {
        self.player = player
        self.subtitleLift = subtitleLift
    }

    /// The engine's surface.
    public var body: some View {
        ZStack {
            Color.black
            if let avPlayer = player.avPlayer {
                AVPlayerSurface(player: avPlayer) { player.pictureInPicture = $0 }
                    .opacity(player.seekHidesPicture ? 0 : 1)
            } else if let engine = player.aether {
                AetherPlayerSurface(engine: engine)
                    .opacity(player.seekHidesPicture ? 0 : 1)
                if let still = player.still, !player.seekHidesPicture {
                    GeometryReader { geo in
                        let picture = SubtitleOverlay.fit(player.videoSize, in: geo.size)
                        Image(decorative: still, scale: 1)
                            .resizable()
                            .frame(width: picture.width, height: picture.height)
                            .position(x: picture.midX, y: picture.midY)
                    }
                    .allowsHitTesting(false)
                }
                if !player.isSeekPending {
                    if let renderer = player.styledSubtitles {
                        StyledSubtitleOverlay(renderer: renderer, engine: engine, videoSize: player.videoSize)
                        // libass draws the subtitle; the secondary one shows on its own.
                        SubtitleOverlay(
                            cues: [], time: player.cueTime, videoSize: player.videoSize,
                            secondary: player.secondaryLine, style: player.drawnSubtitleStyle, lift: subtitleLift)
                    } else {
                        SubtitleOverlay(
                            cues: player.cues, time: player.cueTime, videoSize: player.videoSize,
                            secondary: player.secondaryLine, style: player.drawnSubtitleStyle, lift: subtitleLift)
                    }
                }
            }
            // AVPlayer draws the subtitle; the secondary one shows on its own.
            if player.avPlayer != nil, !player.seekHidesPicture {
                SubtitleOverlay(
                    cues: [], time: player.currentTime, videoSize: player.videoSize,
                    secondary: player.secondaryLine, style: player.drawnSubtitleStyle, lift: subtitleLift)
            }
        }
        .ignoresSafeArea()
    }
}

#if canImport(UIKit)
    /// A view whose layer is an AVPlayerLayer.
    final class PlayerLayerView: UIView {
        override class var layerClass: AnyClass { AVPlayerLayer.self }
        var playerLayer: AVPlayerLayer { layer as! AVPlayerLayer }
    }

    /// AVPlayer's picture, with Picture in Picture.
    struct AVPlayerSurface: UIViewRepresentable {
        let player: AVPlayer
        let onPictureInPicture: (AVPictureInPictureController?) -> Void

        func makeUIView(context: Context) -> PlayerLayerView {
            let view = PlayerLayerView()
            view.backgroundColor = .black
            view.playerLayer.player = player
            view.playerLayer.videoGravity = .resizeAspect
            let pip = AVPictureInPictureController(playerLayer: view.playerLayer)
            #if os(iOS)
                pip?.canStartPictureInPictureAutomaticallyFromInline = true
            #endif
            onPictureInPicture(pip)
            return view
        }

        func updateUIView(_ view: PlayerLayerView, context: Context) {
            if view.playerLayer.player !== player { view.playerLayer.player = player }
        }
    }
#else
    /// A view whose layer is an AVPlayerLayer.
    final class PlayerLayerView: NSView {
        let playerLayer = AVPlayerLayer()

        override init(frame: NSRect) {
            super.init(frame: frame)
            wantsLayer = true
            layer = playerLayer
        }

        required init?(coder: NSCoder) { nil }
    }

    /// AVPlayer's picture, with Picture in Picture.
    struct AVPlayerSurface: NSViewRepresentable {
        let player: AVPlayer
        let onPictureInPicture: (AVPictureInPictureController?) -> Void

        func makeNSView(context: Context) -> PlayerLayerView {
            let view = PlayerLayerView()
            view.playerLayer.player = player
            view.playerLayer.videoGravity = .resizeAspect
            onPictureInPicture(AVPictureInPictureController(playerLayer: view.playerLayer))
            return view
        }

        func updateNSView(_ view: PlayerLayerView, context: Context) {
            if view.playerLayer.player !== player { view.playerLayer.player = player }
        }
    }
#endif

/// Draws the cues showing at a time inside the picture: text along its
/// bottom in the subtitle style, bitmaps where their canvas puts them, and
/// the secondary subtitle's line under the last text in the style's size
/// and color for it, or on its own.
struct SubtitleOverlay: View {
    let cues: [SubtitleCue]
    let time: TimeInterval
    let videoSize: CGSize
    /// The secondary subtitle's line showing; nil for none.
    var secondary: String?
    /// The style drawn, resolved (SubtitleStyle.resolved).
    var style = SubtitleStyle()
    /// How far above the bottom of the view text keeps at least.
    var lift: CGFloat = 0

    var body: some View {
        let showing = cues.filter { $0.startTime <= time && time < $0.endTime }
        let line = secondary.flatMap { $0.isEmpty ? nil : $0 }
        // The secondary line goes under the last text cue.
        let last = showing.lastIndex { cue in
            if case .image = cue.body { return false }
            return cue.text != nil
        }
        GeometryReader { geo in
            let picture = Self.fit(videoSize, in: geo.size)
            let bottom = max(picture.height * style.bottomMargin, lift - (geo.size.height - picture.maxY))
            ZStack {
                ForEach(Array(showing.enumerated()), id: \.element.id) { at, cue in
                    switch cue.body {
                    case let .image(image):
                        bitmap(image, in: picture)
                    default:
                        if let body = cue.text {
                            lines(Self.parts(body, under: at == last ? line : nil), picture: picture, bottom: bottom)
                        }
                    }
                }
                if last == nil, let line {
                    lines([(text: line, secondary: true)], picture: picture, bottom: bottom)
                }
            }
        }
        .allowsHitTesting(false)
    }

    /// A cue's text with the secondary line under it, when given.
    static func parts(_ text: String, under line: String?) -> [(text: String, secondary: Bool)] {
        guard let line else { return [(text, false)] }
        return [(text, false), ("\n" + line, true)]
    }

    private func lines(_ parts: [(text: String, secondary: Bool)], picture: CGRect, bottom: CGFloat) -> some View {
        SubtitleText(parts: parts, pictureHeight: picture.height, style: style)
            .padding(.horizontal, 24)
            .padding(.bottom, bottom)
            .frame(width: picture.width, height: picture.height, alignment: .bottom)
            .position(x: picture.midX, y: picture.midY)
    }

    /// The rectangle a picture of a size takes when fitted into a space;
    /// all of it before the size is known.
    static func fit(_ size: CGSize, in space: CGSize) -> CGRect {
        guard size.width > 0, size.height > 0 else { return CGRect(origin: .zero, size: space) }
        let scale = min(space.width / size.width, space.height / size.height)
        let fitted = CGSize(width: size.width * scale, height: size.height * scale)
        return CGRect(
            x: (space.width - fitted.width) / 2, y: (space.height - fitted.height) / 2,
            width: fitted.width, height: fitted.height)
    }

    private func bitmap(_ image: SubtitleImage, in picture: CGRect) -> some View {
        let canvas =
            image.canvasSize.width > 0
            ? image.canvasSize : CGSize(width: image.position.maxX, height: image.position.maxY)
        let area = Self.fit(canvas, in: picture.size).offsetBy(dx: picture.minX, dy: picture.minY)
        let scale = area.width / max(canvas.width, 1)
        return Image(decorative: image.cgImage, scale: 1)
            .resizable()
            .frame(width: image.position.width * scale, height: image.position.height * scale)
            .position(
                x: area.minX + image.position.midX * scale,
                y: area.minY + image.position.midY * scale
            )
    }
}

/// The lines of a cue in a subtitle style, for a picture of a height:
/// the secondary subtitle's in the style's size and color for it.
public struct SubtitleText: View {
    let parts: [(text: String, secondary: Bool)]
    let pictureHeight: CGFloat
    let style: SubtitleStyle

    /// The lines of parts in style, resolved, for a picture pictureHeight high.
    public init(parts: [(text: String, secondary: Bool)], pictureHeight: CGFloat, style: SubtitleStyle) {
        (self.parts, self.pictureHeight, self.style) = (parts, pictureHeight, style)
    }

    /// The view's content.
    public var body: some View {
        let size = max(12, pictureHeight * SubtitleStyle.sizeFraction * style.size)
        let boxed = style.backgroundColor & 0xFF != 0
        return Self.edged(
            Text(Self.text(parts, size: size, style: style))
                .font(style.swiftUIFont(size: size))
                .multilineTextAlignment(.center)
                .foregroundStyle(SubtitleStyle.color(style.textColor))
                .padding(.horizontal, boxed ? size * 0.25 : 0)
                .background(SubtitleStyle.color(style.backgroundColor)),
            shadows: style.shadows(size: size)
        )
    }

    /// A view with the edges of its text, as shadows.
    private static func edged(
        _ view: some View, shadows: [(color: Color, radius: CGFloat, x: CGFloat, y: CGFloat)]
    ) -> AnyView {
        shadows.reduce(AnyView(view)) { view, s in
            AnyView(view.shadow(color: s.color, radius: s.radius, x: s.x, y: s.y))
        }
    }

    /// The parts of a cue's text, the secondary subtitle's in the style's size and color for it.
    private static func text(
        _ parts: [(text: String, secondary: Bool)], size: CGFloat, style: SubtitleStyle
    ) -> AttributedString {
        parts.reduce(into: AttributedString()) { out, part in
            var run = AttributedString(part.text)
            if part.secondary {
                run.font = style.swiftUIFont(size: size * style.originalSize)
                run.foregroundColor = SubtitleStyle.color(style.originalColor)
            }
            out += run
        }
    }
}

/// A subtitle over a secondary one over a picture, as the player draws
/// them in a style, for the subtitle style's settings.
public struct SubtitleStylePreview: View {
    let style: SubtitleStyle
    let primary: String
    let secondary: String
    let screen: Screen

    /// The screen of a kind of device the preview draws the picture on: its
    /// shape, and its bezel's width and corners in points.
    public struct Screen: Sendable, Equatable {
        /// The screen's width over its height.
        public let ratio: CGFloat
        let bezel: CGFloat
        let radius: CGFloat

        /// A phone held sideways.
        public static let phone = Screen(ratio: 19.5 / 9, bezel: 8, radius: 30)
        /// A tablet held sideways.
        public static let tablet = Screen(ratio: 4 / 3, bezel: 14, radius: 22)
        /// A computer's display.
        public static let computer = Screen(ratio: 16 / 10, bezel: 8, radius: 12)
        /// A television.
        public static let tv = Screen(ratio: 16 / 9, bezel: 5, radius: 5)
    }

    /// primary above secondary in style, resolved, on screen.
    public init(style: SubtitleStyle, primary: String, secondary: String, screen: Screen = .computer) {
        (self.style, self.primary, self.secondary, self.screen) = (style, primary, secondary, screen)
    }

    /// The view's content.
    public var body: some View {
        let parts: [(text: String, secondary: Bool)] = [(primary + "\n", false), (secondary, true)]
        GeometryReader { geo in
            SubtitleText(parts: parts, pictureHeight: geo.size.height, style: style)
                .padding(.horizontal, 16)
                .padding(.bottom, geo.size.height * style.bottomMargin)
                .frame(width: geo.size.width, height: geo.size.height, alignment: .bottom)
        }
        .aspectRatio(16 / 9, contentMode: .fit)
        .background(
            LinearGradient(
                colors: [
                    Color(red: 0.23, green: 0.30, blue: 0.39), Color(red: 0.48, green: 0.44, blue: 0.38),
                    Color(red: 0.79, green: 0.64, blue: 0.48), Color(red: 0.17, green: 0.16, blue: 0.2),
                ],
                startPoint: .topLeading, endPoint: .bottomTrailing)
        )
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(.black)
        .clipShape(RoundedRectangle(cornerRadius: max(screen.radius - screen.bezel, 2)))
        .padding(screen.bezel)
        .aspectRatio(screen.ratio, contentMode: .fit)
        .background(Color(white: 0.09))
        .clipShape(RoundedRectangle(cornerRadius: screen.radius))
        .accessibilityHidden(true)
    }
}

/// Draws an ASS track in its styles with libass, over the picture, at the
/// source time of each frame the display shows.
struct StyledSubtitleOverlay: View {
    let renderer: ASSRenderer
    let engine: AetherEngine
    let videoSize: CGSize
    @Environment(\.displayScale) private var scale

    var body: some View {
        GeometryReader { geo in
            let picture = SubtitleOverlay.fit(videoSize, in: geo.size)
            TimelineView(.animation(minimumInterval: 1.0 / 30)) { _ in
                let size = CGSize(width: (picture.width * scale).rounded(), height: (picture.height * scale).rounded())
                if let image = renderer.render(at: engine.clock.sourceTime, size: size).image {
                    Image(decorative: image, scale: scale)
                        .frame(width: picture.width, height: picture.height)
                        .position(x: picture.midX, y: picture.midY)
                }
            }
        }
        .allowsHitTesting(false)
    }
}
