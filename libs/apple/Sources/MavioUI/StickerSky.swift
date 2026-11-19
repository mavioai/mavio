import MavioDesign
import SwiftUI

/// The sky behind sign-in, Popcorn parade, as the web UI's: libs/design's
/// stickers bobbing and swaying over a sky with drifting clouds, and stars
/// twinkling in the dark (libs/design/stickers/sky.json). On a phone it
/// fills the top of the screen and fades into the background below; behind
/// a card it fills the window.
public struct StickerSky: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.theme) private var theme

    /// Whether the sky fills a wide window behind a card, rather than the
    /// top of a phone's screen.
    let card: Bool

    /// Creates the sky: over the top of a phone's screen, or behind a card
    /// filling a wide window.
    public init(card: Bool = false) { self.card = card }

    /// The view's content.
    public var body: some View {
        let dark = scheme == .dark
        TimelineView(.animation(paused: reduceMotion)) { timeline in
            let t = reduceMotion ? MavioSky.still : timeline.date.timeIntervalSinceReferenceDate
            Canvas { context, size in
                Self.draw(in: &context, size: size, t: t, dark: dark)
            }
        }
        .overlay {
            if !card {
                LinearGradient(
                    stops: [
                        .init(color: theme.colors.background.opacity(0), location: 0.25),
                        .init(color: theme.colors.background, location: 0.96),
                    ], startPoint: .top, endPoint: .bottom)
            }
        }
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }

    /// Draws the sky at time t, as libs/design/stickers/sky.json says: the
    /// gradient, the clouds, the stars in the dark, then the stickers.
    private static func draw(in context: inout GraphicsContext, size: CGSize, t: Double, dark: Bool) {
        let w = size.width, h = size.height, u = min(w, h)
        guard w > 0, h > 0 else { return }
        let rect = CGRect(origin: .zero, size: size)
        context.fill(
            Path(rect),
            with: .linearGradient(
                Gradient(colors: (dark ? MavioSky.skyDark : MavioSky.skyLight).map(color)),
                startPoint: .zero, endPoint: CGPoint(x: 0, y: h)))

        var clouds = Path()
        for cloud in MavioSky.clouds {
            let cx = (fract(cloud.x + t * cloud.speed) * 1.4 - 0.2) * w, cy = cloud.y * h
            let s = cloud.size * u
            for puff in MavioSky.puffs {
                let r = puff.r * s
                clouds.addEllipse(
                    in: CGRect(x: cx + puff.dx * s - r, y: cy + puff.dy * s - r, width: r * 2, height: r * 2))
            }
        }
        context.fill(clouds, with: .color(color(dark ? MavioSky.cloudDark : MavioSky.cloudLight)))

        if dark {
            let side = MavioSky.starSize * u
            for star in MavioSky.stars {
                context.fill(
                    Path(CGRect(x: star.x * w, y: star.y * h, width: side, height: side)),
                    with: .color(color(MavioSky.star).opacity(0.3 + 0.5 * abs(sin(t + star.phase)))))
            }
        }

        var images: [String: GraphicsContext.ResolvedImage] = [:]
        for sticker in MavioSky.stickers {
            let image =
                images[sticker.asset]
                ?? {
                    let resolved = context.resolve(Image(sticker.asset, bundle: MavioStrings.bundle))
                    images[sticker.asset] = resolved
                    return resolved
                }()
            let s = sticker.size * u
            var drawn = context
            drawn.translateBy(
                x: sticker.x * w, y: sticker.y * h + MavioSky.bob * u * sin(t * sticker.speed + sticker.phase))
            drawn.rotate(
                by: .radians(sticker.rotation + MavioSky.sway * sin(0.8 * t * sticker.speed + sticker.phase)))
            drawn.draw(image, in: CGRect(x: -s / 2, y: -s / 2, width: s, height: s))
        }
    }
}

/// The fractional part of v.
private func fract(_ v: Double) -> Double { v - v.rounded(.down) }

/// A SwiftUI color of a sky's color.
private func color(_ c: MavioSky.Color) -> Color {
    Color(.sRGB, red: c.red / 255, green: c.green / 255, blue: c.blue / 255, opacity: c.alpha)
}
