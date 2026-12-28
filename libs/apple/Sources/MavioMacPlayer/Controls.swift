#if os(macOS)
    import AppKit
    import MavioMac

    /// A view whose own area lets clicks through to what lies under it; its
    /// subviews still take them.
    @MainActor
    class PassThroughView: FlippedView {
        override func hitTest(_ point: NSPoint) -> NSView? {
            let hit = super.hitTest(point)
            return hit === self ? nil : hit
        }
    }

    /// A gradient of black from top to bottom, at stops given from the top.
    @MainActor
    final class ShadeView: PassThroughView {
        private let gradient: NSGradient?

        /// A gradient through stops of a location from the top and an
        /// opacity of black.
        init(_ stops: [(location: CGFloat, opacity: CGFloat)]) {
            var locations = stops.map(\.location)
            gradient = NSGradient(
                colors: stops.map { NSColor.black.withAlphaComponent($0.opacity) }, atLocations: &locations,
                colorSpace: .sRGB)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        override func draw(_ dirtyRect: NSRect) {
            // The view is flipped: its top is at y 0.
            gradient?.draw(from: .zero, to: NSPoint(x: 0, y: bounds.height), options: [])
        }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    /// An icon button of the player's controller: white, 36 pt square,
    /// lit by a round fill under the pointer, with a label its page shows
    /// as a tip above it.
    @MainActor
    final class IconButton: NSButton {
        /// What a click does.
        var onPress: @MainActor () -> Void
        /// Tells the page the pointer came over the button, or left it.
        var onHover: (@MainActor (IconButton, Bool) -> Void)?
        /// What the button does, for its tip.
        private(set) var label = ""
        private let iconSize: CGFloat
        private var tracking: NSTrackingArea?
        private var hovering = false

        /// A button of icon, filled when fill, size points large, labelled
        /// label, running run.
        init(
            _ icon: String, _ label: String, size: CGFloat = 22, fill: Bool = true, run: @escaping @MainActor () -> Void
        ) {
            onPress = run
            iconSize = size
            super.init(frame: .zero)
            isBordered = false
            bezelStyle = .regularSquare
            imagePosition = .imageOnly
            imageScaling = .scaleProportionallyDown
            contentTintColor = MacPlayerPalette.sdr.inkPrimary
            refusesFirstResponder = true
            target = self
            action = #selector(pressed)
            wantsLayer = true
            layer?.cornerRadius = 18
            self.size(width: 36, height: 36)
            set(icon, label, fill: fill)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Shows another icon and label.
        func set(_ icon: String, _ label: String, fill: Bool = true) {
            let image = NSImage.icon(icon, fill: fill).copy() as? NSImage ?? NSImage()
            image.isTemplate = true
            image.size = NSSize(width: iconSize, height: iconSize)
            self.image = image
            self.label = label
            setAccessibilityLabel(label)
        }

        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            if let tracking { removeTrackingArea(tracking) }
            let area = NSTrackingArea(
                rect: bounds, options: [.mouseEnteredAndExited, .activeInActiveApp, .inVisibleRect], owner: self)
            addTrackingArea(area)
            tracking = area
        }

        override func mouseEntered(with event: NSEvent) { hover(true) }

        override func mouseExited(with event: NSEvent) { hover(false) }

        override var isHidden: Bool {
            didSet { if isHidden { hover(false) } }
        }

        private func hover(_ on: Bool) {
            guard on != hovering else { return }
            hovering = on
            layer?.backgroundColor = on ? MacPlayerPalette.sdr.selectedSurface.cgColor : nil
            onHover?(self, on)
        }

        @objc private func pressed() { onPress() }
    }

    /// The tip of a controller's button, above it: its label, light on the
    /// dark picture, after the pointer rests a moment on the button.
    @MainActor
    final class PlayerTip: Box {
        private let label: NSTextField
        private var anchor: [NSLayoutConstraint] = []
        private var showTask: Task<Void, Never>?

        /// A tip in theme.
        init(theme: Theme) {
            let pal = MacPlayerPalette.sdr
            label = .label("", theme.fonts.footnote, color: pal.onFocus)
            super.init(fill: pal.focusSurface, radius: 6)
            addFilling(label, insets: NSEdgeInsets(top: 4, left: 8, bottom: 4, right: 8))
            isHidden = true
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        /// Shows text above view after a moment, kept inside the superview.
        func show(_ text: String, above view: NSView) {
            hide()
            guard let container = superview else { return }
            label.stringValue = text
            let center = centerXAnchor.constraint(equalTo: view.centerXAnchor)
            center.priority = .defaultHigh
            anchor = [
                center,
                leadingAnchor.constraint(greaterThanOrEqualTo: container.leadingAnchor, constant: MavioSpacing.s8),
                trailingAnchor.constraint(lessThanOrEqualTo: container.trailingAnchor, constant: -MavioSpacing.s8),
                bottomAnchor.constraint(equalTo: view.topAnchor, constant: -6),
            ]
            NSLayoutConstraint.activate(anchor)
            showTask = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .milliseconds(600))
                guard !Task.isCancelled, let self else { return }
                self.isHidden = false
            }
        }

        /// Hides the tip, and one about to show.
        func hide() {
            showTask?.cancel()
            showTask = nil
            isHidden = true
            NSLayoutConstraint.deactivate(anchor)
            anchor = []
        }
    }

    /// A brief notice at the player's top leading corner of what a key, the
    /// wheel or a control changed — the volume, the speed, a seek — with a
    /// bar of the level where there is one: shown at once, faded out a
    /// second after the last change.
    @MainActor
    final class PlayerNotice: Box {
        private let icon = IconView("volume", fill: true, size: 18, color: MacPlayerPalette.sdr.inkSecondary)
        private let label: NSTextField
        private let track = Box(fill: MacPlayerPalette.sdr.trackBg, radius: 999)
        private let filled = Box(fill: MacPlayerPalette.sdr.trackPlayed, radius: 999)
        private var level: NSLayoutConstraint?
        private var hideTask: Task<Void, Never>?

        /// A notice in theme.
        init(theme: Theme) {
            let pal = MacPlayerPalette.sdr
            label = .label("", theme.fonts.headline, color: pal.inkPrimary)
            label.font = NSFont.monospacedDigitSystemFont(ofSize: theme.fonts.headline.size, weight: .semibold)
            super.init(fill: pal.glass, radius: 10)
            border = pal.glassBorder
            borderWidth = 1
            track.addSubview(filled)
            let row = NSStackView.horizontal([icon, label, track], spacing: MavioSpacing.s12)
            addFilling(row, insets: NSEdgeInsets(top: 8, left: 14, bottom: 8, right: 16))
            NSLayoutConstraint.activate([
                track.widthAnchor.constraint(equalToConstant: 100),
                track.heightAnchor.constraint(equalToConstant: 6),
                filled.leadingAnchor.constraint(equalTo: track.leadingAnchor),
                filled.topAnchor.constraint(equalTo: track.topAnchor),
                filled.bottomAnchor.constraint(equalTo: track.bottomAnchor),
            ])
            alphaValue = 0
            setAccessibilityElement(true)
            setAccessibilityRole(.staticText)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }

        /// Shows icon and text, with a bar at level, from 0 to 1, when given.
        func show(_ icon: String, _ text: String, level: Double? = nil) {
            self.icon.name = icon
            label.stringValue = text
            setAccessibilityLabel(text)
            track.isHidden = level == nil
            self.level?.isActive = false
            self.level = filled.widthAnchor.constraint(
                equalTo: track.widthAnchor, multiplier: max(CGFloat(min(level ?? 0, 1)), 0.0001))
            self.level?.isActive = true
            hideTask?.cancel()
            NSAnimationContext.runAnimationGroup(
                { context in
                    context.duration = 0
                    animator().alphaValue = 1
                }, completionHandler: nil)
            hideTask = Task { @MainActor [weak self] in
                try? await Task.sleep(for: .seconds(1))
                guard !Task.isCancelled, let self else { return }
                NSAnimationContext.runAnimationGroup(
                    { context in
                        context.duration = 0.5
                        self.animator().alphaValue = 0
                    }, completionHandler: nil)
            }
        }
    }

    /// A time as the player shows it: minutes and seconds, with hours
    /// before them from an hour on.
    func clock(_ t: TimeInterval) -> String {
        let s = Int(t.isFinite ? max(t, 0) : 0)
        return s >= 3600
            ? String(format: "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
    }
#endif
