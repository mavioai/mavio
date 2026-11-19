#if os(macOS)
    import AppKit
    import MavioDesign
    import QuartzCore

    /// The sky behind sign-in in a wide window, Popcorn parade, as the web
    /// UI's: libs/design's stickers bobbing and swaying over a sky with
    /// drifting clouds, and stars twinkling in the dark
    /// (libs/design/stickers/sky.json). It is drawn each frame of the
    /// display while in a window, and still with reduced motion.
    public final class StickerSkyView: FlippedView {
        private var link: CADisplayLink?
        private var reduceMotion = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
        private var observer: NSObjectProtocol?
        /// The stickers' images, by asset name.
        private let images: [String: NSImage]
        /// The stickers' images drawn at their size in pixels, by sticker.
        private var rendered: [Int: (side: Int, image: CGImage)] = [:]

        /// A sky filling the view.
        public init() {
            var images: [String: NSImage] = [:]
            for sticker in MavioSky.stickers where images[sticker.asset] == nil {
                images[sticker.asset] = MavioStrings.bundle.image(forResource: sticker.asset)
            }
            self.images = images
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            wantsLayer = true
            layerContentsRedrawPolicy = .onSetNeedsDisplay
            setAccessibilityElement(false)
            observer = NSWorkspace.shared.notificationCenter.addObserver(
                forName: NSWorkspace.accessibilityDisplayOptionsDidChangeNotification, object: nil, queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.reduceMotion = NSWorkspace.shared.accessibilityDisplayShouldReduceMotion
                    self.animate()
                    self.needsDisplay = true
                }
            }
        }

        /// Unavailable: the view is made in code.
        @available(*, unavailable)
        public required init?(coder: NSCoder) { fatalError() }

        isolated deinit {
            link?.invalidate()
            if let observer { NSWorkspace.shared.notificationCenter.removeObserver(observer) }
        }

        override public var isOpaque: Bool { true }

        override public func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            animate()
        }

        override public func viewDidChangeEffectiveAppearance() {
            super.viewDidChangeEffectiveAppearance()
            needsDisplay = true
        }

        override public func viewDidChangeBackingProperties() {
            super.viewDidChangeBackingProperties()
            rendered = [:]
            needsDisplay = true
        }

        /// Redraws the sky each frame while in a window and moving, and
        /// stops otherwise.
        private func animate() {
            link?.invalidate()
            link = nil
            guard window != nil, !reduceMotion else { return }
            let link = displayLink(target: self, selector: #selector(frame(_:)))
            link.add(to: .main, forMode: .common)
            self.link = link
        }

        @objc private func frame(_ link: CADisplayLink) { needsDisplay = true }

        override public func draw(_ dirtyRect: NSRect) {
            guard let context = NSGraphicsContext.current?.cgContext else { return }
            var dark = false
            effectiveAppearance.performAsCurrentDrawingAppearance {
                dark = NSAppearance.currentDrawing().bestMatch(from: [.aqua, .darkAqua]) == .darkAqua
            }
            let t = reduceMotion ? MavioSky.still : Date.timeIntervalSinceReferenceDate
            draw(in: context, t: t, dark: dark)
        }

        /// Draws the sky at time t, as libs/design/stickers/sky.json says:
        /// the gradient, the clouds, the stars in the dark, then the stickers.
        private func draw(in context: CGContext, t: Double, dark: Bool) {
            let w = bounds.width, h = bounds.height, u = min(w, h)
            guard w > 0, h > 0 else { return }
            let sky = (dark ? MavioSky.skyDark : MavioSky.skyLight).map(cgColor) as CFArray
            if let gradient = CGGradient(
                colorsSpace: CGColorSpace(name: CGColorSpace.sRGB), colors: sky, locations: nil)
            {
                // The view is flipped: y grows down, the gradient's first color at the top.
                context.drawLinearGradient(
                    gradient, start: .zero, end: CGPoint(x: 0, y: h), options: [.drawsAfterEndLocation])
            }

            context.setFillColor(cgColor(dark ? MavioSky.cloudDark : MavioSky.cloudLight))
            let clouds = CGMutablePath()
            for cloud in MavioSky.clouds {
                let cx = (fract(cloud.x + t * cloud.speed) * 1.4 - 0.2) * w, cy = cloud.y * h
                let s = cloud.size * u
                for puff in MavioSky.puffs {
                    let r = puff.r * s
                    clouds.addEllipse(
                        in: CGRect(x: cx + puff.dx * s - r, y: cy + puff.dy * s - r, width: r * 2, height: r * 2))
                }
            }
            context.addPath(clouds)
            context.fillPath()

            if dark {
                let side = MavioSky.starSize * u
                for star in MavioSky.stars {
                    context.setFillColor(
                        cgColor(MavioSky.star).copy(alpha: 0.3 + 0.5 * abs(sin(t + star.phase))) ?? .white)
                    context.fill(CGRect(x: star.x * w, y: star.y * h, width: side, height: side))
                }
            }

            let scale = window?.backingScaleFactor ?? 2
            for (i, sticker) in MavioSky.stickers.enumerated() {
                let s = sticker.size * u
                guard let image = image(of: i, sticker, side: Int((s * scale).rounded(.up))) else { continue }
                context.saveGState()
                context.translateBy(
                    x: sticker.x * w, y: sticker.y * h + MavioSky.bob * u * sin(t * sticker.speed + sticker.phase))
                context.rotate(by: sticker.rotation + MavioSky.sway * sin(0.8 * t * sticker.speed + sticker.phase))
                // Core Graphics draws images bottom up; the view is flipped.
                context.scaleBy(x: 1, y: -1)
                context.draw(image, in: CGRect(x: -s / 2, y: -s / 2, width: s, height: s))
                context.restoreGState()
            }
        }

        /// The sticker's image drawn side pixels square, kept until its
        /// size changes.
        private func image(of index: Int, _ sticker: MavioSky.Sticker, side: Int) -> CGImage? {
            if let kept = rendered[index], kept.side == side { return kept.image }
            guard side > 0, let source = images[sticker.asset] else { return nil }
            guard
                let bitmap = CGContext(
                    data: nil, width: side, height: side, bitsPerComponent: 8, bytesPerRow: 0,
                    space: CGColorSpace(name: CGColorSpace.sRGB) ?? CGColorSpaceCreateDeviceRGB(),
                    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
            else { return nil }
            NSGraphicsContext.saveGraphicsState()
            NSGraphicsContext.current = NSGraphicsContext(cgContext: bitmap, flipped: false)
            source.draw(in: CGRect(x: 0, y: 0, width: side, height: side))
            NSGraphicsContext.restoreGraphicsState()
            guard let image = bitmap.makeImage() else { return nil }
            rendered[index] = (side, image)
            return image
        }

        override public func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    /// The fractional part of v.
    private func fract(_ v: Double) -> Double { v - v.rounded(.down) }

    /// A Core Graphics color of a sky's color.
    private func cgColor(_ c: MavioSky.Color) -> CGColor {
        CGColor(srgbRed: c.red / 255, green: c.green / 255, blue: c.blue / 255, alpha: c.alpha)
    }
#endif
