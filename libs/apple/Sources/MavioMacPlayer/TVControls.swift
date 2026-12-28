#if os(macOS)
    import AppKit
    import MavioMac
    import MavioPlayer

    // The views of television mode's controller (docs/tv.md §7): the tabs
    // under the timeline, the glass panel each opens above them, its rows of
    // tiles and cards, the timeline, the thumbnails of a seek, and the card
    // of the next episode.

    /// A tab of television mode's controller.
    enum TVTab: CaseIterable {
        case info, episodes, chapters, subtitles, audio, quality, speed, more

        var label: String {
            switch self {
            case .info: MavioStrings.playerInfo
            case .episodes: MavioStrings.playerEpisodes
            case .chapters: MavioStrings.playerChapters
            case .subtitles: MavioStrings.playerSubtitles
            case .audio: MavioStrings.playerAudio
            case .quality: MavioStrings.playerQuality
            case .speed: MavioStrings.playerSpeed
            case .more: MavioStrings.playerMore
            }
        }
    }

    /// An item of a panel's row: a choice, a card with a picture, or a
    /// value between choices that takes no focus.
    struct TVItem {
        enum Kind {
            case tile(TVTileModel)
            case card(TVCardModel)
            case text(String)
        }

        let id: String
        var kind: Kind

        /// Whether focus lands on it.
        var focusable: Bool {
            if case .text = kind { false } else { true }
        }

        /// Whether it is the one chosen, where focus enters its panel.
        var current: Bool {
            switch kind {
            case .tile(let tile): tile.checked == true
            case .card(let card): card.current
            case .text: false
            }
        }

        /// A choice: compact, as an action or a value, else a track's tile
        /// with its details beside its name.
        static func tile(
            _ id: String, _ name: String, detail: String? = nil, icon: String? = nil, checked: Bool? = nil,
            compact: Bool = true, accessibility: String? = nil, action: @escaping @MainActor () -> Void
        ) -> TVItem {
            TVItem(
                id: id,
                kind: .tile(
                    TVTileModel(
                        name: name, detail: detail, icon: icon, checked: checked, compact: compact,
                        accessibility: accessibility, action: action)))
        }
    }

    struct TVTileModel {
        var name: String
        var detail: String?
        var icon: String?
        /// Whether it is chosen, for a choice; nil for an action.
        var checked: Bool?
        var compact: Bool
        var accessibility: String?
        /// Whether it spans its row, as a subtitle found, with a note under
        /// its detail and what selecting it does at its end.
        var wide = false
        var note: String?
        var trailing: String?
        var action: @MainActor () -> Void
    }

    struct TVCardModel {
        enum Art {
            case url(String?)
            case thumbnail(TimeInterval)
        }

        var title: String
        var detail: String?
        var art: Art
        var progress: Double?
        var badge: String?
        var current: Bool
        var action: @MainActor () -> Void
    }

    /// A row of a panel, scrolling sideways.
    struct TVRowModel {
        let id: String
        var items: [TVItem]
    }

    /// A group of a panel: its title, what it tells above its rows, and its
    /// rows.
    struct TVGroupModel {
        let id: String
        var title: String?
        var header: NSView?
        var rows: [TVRowModel]
    }

    /// Scales a layer-backed view about its center.
    @MainActor
    private func scale(_ view: NSView, by factor: CGFloat) {
        guard let layer = view.layer else { return }
        let b = layer.bounds
        var t = CATransform3DMakeTranslation(b.midX, b.midY, 0)
        t = CATransform3DScale(t, factor, factor, 1)
        t = CATransform3DTranslate(t, -b.midX, -b.midY, 0)
        CATransaction.begin()
        CATransaction.setAnimationDuration(MavioDuration.fast)
        CATransaction.setAnimationTimingFunction(MavioEasings.standard.timingFunction)
        layer.transform = t
        CATransaction.commit()
    }

    /// Glass of television mode: the material behind a rounded shape.
    @MainActor
    final class TVGlass: NSVisualEffectView {
        /// Glass with corners of radius; 999 rounds its ends.
        init(radius: CGFloat) {
            super.init(frame: .zero)
            material = .hudWindow
            blendingMode = .withinWindow
            state = .active
            wantsLayer = true
            layer?.cornerRadius = radius
            layer?.cornerCurve = .continuous
            layer?.masksToBounds = true
            translatesAutoresizingMaskIntoConstraints = false
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        override func layout() {
            super.layout()
            if let layer, layer.cornerRadius > bounds.height / 2 { layer.cornerRadius = bounds.height / 2 }
        }

        override func hitTest(_ point: NSPoint) -> NSView? {
            let hit = super.hitTest(point)
            return hit === self ? nil : hit
        }
    }

    /// A choice of a panel: white with black content and grown with focus,
    /// the one chosen checked and bright, the others quieter. Every compact
    /// tile is 64 pt high and every other 88 pt, so that a panel's are alike.
    @MainActor
    final class TVTile: Box, Focusable {
        private let model: TVTileModel
        private let theme: Theme
        private let labels: [NSTextField]
        private let icons: [IconView]
        private let wide: Bool

        init(_ model: TVTileModel, theme: Theme) {
            self.model = model
            self.theme = theme
            var views: [NSView] = []
            var icons: [IconView] = []
            var labels: [NSTextField] = []
            if model.checked == true { icons.append(IconView("check", size: 24)) }
            if let icon = model.icon { icons.append(IconView(icon, size: 24)) }
            views += icons as [NSView]
            if !model.name.isEmpty {
                let name = NSTextField.label(model.name, theme.fonts.headline)
                name.font = .systemFont(
                    ofSize: theme.fonts.headline.size, weight: model.checked == true ? .bold : .medium)
                labels.append(name)
                var column: [NSView] = [name]
                for line in [model.detail, model.note] {
                    guard let line, !line.isEmpty else { continue }
                    let label = NSTextField.label(line, theme.fonts.footnote)
                    label.alphaValue = 0.6
                    labels.append(label)
                    column.append(label)
                }
                let text = NSStackView.vertical(column, spacing: model.wide ? 2 : 0)
                if model.wide {
                    text.setContentHuggingPriority(.init(1), for: .horizontal)
                    text.setContentCompressionResistancePriority(.init(249), for: .horizontal)
                }
                views.append(text)
            }
            if model.wide, let trailing = model.trailing {
                let label = NSTextField.label(trailing, theme.fonts.callout)
                label.font = .systemFont(ofSize: theme.fonts.callout.size, weight: .semibold)
                label.setContentHuggingPriority(.required, for: .horizontal)
                label.setContentCompressionResistancePriority(.required, for: .horizontal)
                labels.append(label)
                views.append(label)
            }
            self.icons = icons
            self.labels = labels
            self.wide = model.wide
            super.init(radius: 18)
            let stack = NSStackView.horizontal(views, spacing: model.wide ? MavioSpacing.s16 : MavioSpacing.s12)
            addSubview(stack)
            if model.wide {
                NSLayoutConstraint.activate([
                    stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: MavioSpacing.s24),
                    stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -MavioSpacing.s24),
                    stack.topAnchor.constraint(equalTo: topAnchor, constant: MavioSpacing.s12),
                    stack.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -MavioSpacing.s12),
                    heightAnchor.constraint(greaterThanOrEqualToConstant: 88),
                ])
            } else {
                let snug = trailingAnchor.constraint(equalTo: stack.trailingAnchor, constant: MavioSpacing.s24)
                snug.priority = .init(740)
                NSLayoutConstraint.activate([
                    stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: MavioSpacing.s24),
                    stack.trailingAnchor.constraint(lessThanOrEqualTo: trailingAnchor, constant: -MavioSpacing.s24),
                    stack.centerYAnchor.constraint(equalTo: centerYAnchor),
                    heightAnchor.constraint(equalToConstant: model.compact ? 64 : 88),
                    snug,
                ])
            }
            if model.wide {
                setContentHuggingPriority(.init(1), for: .horizontal)
            } else if !model.compact {
                widthAnchor.constraint(greaterThanOrEqualToConstant: 220).isActive = true
                widthAnchor.constraint(lessThanOrEqualToConstant: 420).isActive = true
            }
            if !model.wide { setContentHuggingPriority(.defaultHigh, for: .horizontal) }
            setAccessibilityElement(true)
            setAccessibilityRole(.button)
            setAccessibilityLabel(
                model.accessibility
                    ?? (model.wide
                        ? [model.name, model.detail, model.note, model.trailing].compactMap(\.self).joined(
                            separator: ", ")
                        : model.name))
            if let checked = model.checked { setAccessibilitySelected(checked) }
            restyle()
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        var isFocused = false {
            didSet {
                guard isFocused != oldValue else { return }
                restyle()
            }
        }

        private func restyle() {
            let pal = MacPlayerPalette.sdr
            let checked = model.checked == true
            if isFocused {
                fill = wide ? pal.rowFocusSurface : pal.focusSurface
                border = wide ? pal.rowFocusBorder : nil
                borderWidth = wide ? 2 : 0
            } else if checked {
                fill = pal.selectedSurface
                border = pal.selectedBorder
                borderWidth = 1
            } else {
                fill = pal.tileSurface
                border = nil
                borderWidth = 0
            }
            elevation =
                isFocused ? MavioNSShadow(color: theme.colors.tvFocusShadow, x: 0, y: 12, blur: 32, spread: 0) : nil
            let color: NSColor =
                isFocused ? (wide ? pal.inkPrimary : pal.onFocus) : checked ? pal.inkPrimary : pal.inkSecondary
            for label in labels { label.textColor = color }
            for icon in icons { icon.contentTintColor = color }
            scale(self, by: isFocused ? (wide ? 1.02 : 1.06) : 1)
        }

        func activate() { model.action() }

        override func mouseUp(with event: NSEvent) {
            if bounds.contains(convert(event.locationInWindow, from: nil)) { activate() }
        }
    }

    /// A value between a row's tiles, as an offset's, which focus passes.
    @MainActor
    final class TVValue: NSView {
        init(_ text: String, theme: Theme) {
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            let label = NSTextField.label(text, theme.fonts.title3, color: MacPlayerPalette.sdr.inkPrimary)
            label.font = .monospacedDigitSystemFont(ofSize: theme.fonts.title3.size, weight: .semibold)
            label.alignment = .center
            addSubview(label)
            label.center(in: self)
            NSLayoutConstraint.activate([
                widthAnchor.constraint(greaterThanOrEqualToConstant: 112),
                widthAnchor.constraint(greaterThanOrEqualTo: label.widthAnchor),
                heightAnchor.constraint(equalToConstant: 64),
            ])
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }
    }

    /// A picture of the trickplay thumbnail of a time, as it loads.
    @MainActor
    final class TVThumbnail: Box {
        private var task: Task<Void, Never>?
        private var time: TimeInterval?

        init() {
            super.init(fill: MacPlayerPalette.sdr.cardPlaceholder, radius: 12)
            layer?.masksToBounds = true
            layer?.contentsGravity = .resizeAspectFill
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Shows the thumbnail of time, loaded by thumbnail; nil shows none.
        func show(_ time: TimeInterval?, thumbnail: @escaping @MainActor (TimeInterval) async -> CGImage?) {
            guard time != self.time else { return }
            self.time = time
            task?.cancel()
            layer?.contents = nil
            guard let time else { return }
            task = Task { [weak self] in
                let image = await thumbnail(time)
                guard !Task.isCancelled, let self else { return }
                self.layer?.contents = image
            }
        }

    }

    /// A card of a panel: an episode or a chapter, its picture ringed with
    /// focus, the one playing marked.
    @MainActor
    final class TVCard: FlippedView, Focusable {
        static let width: CGFloat = 320
        private let model: TVCardModel
        private let theme: Theme
        private let picture = Box(radius: 12)
        private let ring = Box(radius: 16)
        private let titleLabel: NSTextField

        init(_ model: TVCardModel, theme: Theme, thumbnail: @escaping @MainActor (TimeInterval) async -> CGImage?) {
            let pal = MacPlayerPalette.sdr
            self.model = model
            self.theme = theme
            titleLabel = .label(
                model.title, theme.fonts.callout, color: model.current ? pal.inkPrimary : pal.inkSecondary)
            titleLabel.font = .systemFont(ofSize: theme.fonts.callout.size, weight: .semibold)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            wantsLayer = true
            let art: NSView
            switch model.art {
            case .url(let url):
                art = ArtworkView(url, title: model.title, icon: "shows", theme: theme)
            case .thumbnail(let time):
                let image = TVThumbnail()
                image.show(time, thumbnail: thumbnail)
                art = image
            }
            picture.layer?.masksToBounds = true
            picture.addFilling(art)
            ring.border = pal.accentBorder
            ring.borderWidth = 3
            ring.isHidden = true
            addSubview(ring)
            addSubview(picture)
            if let badge = model.badge {
                let pill = Box(fill: pal.accentBadge, radius: 999)
                let label = NSTextField.label(badge, theme.fonts.caption, color: pal.onFocus)
                label.font = .systemFont(ofSize: theme.fonts.caption.size, weight: .semibold)
                let row = NSStackView.horizontal(
                    [IconView("play", fill: true, size: 14, color: pal.onFocus), label], spacing: MavioSpacing.s4)
                pill.addFilling(
                    row,
                    insets: NSEdgeInsets(
                        top: MavioSpacing.s4, left: MavioSpacing.s12, bottom: MavioSpacing.s4, right: MavioSpacing.s12))
                picture.addSubview(pill)
                NSLayoutConstraint.activate([
                    pill.topAnchor.constraint(equalTo: picture.topAnchor, constant: MavioSpacing.s12),
                    pill.leadingAnchor.constraint(equalTo: picture.leadingAnchor, constant: MavioSpacing.s12),
                ])
            }
            if let progress = model.progress {
                let track = Box(fill: pal.trackBg, radius: 999)
                let filled = Box(fill: pal.trackPlayed, radius: 999)
                track.addSubview(filled)
                picture.addSubview(track)
                NSLayoutConstraint.activate([
                    track.leadingAnchor.constraint(equalTo: picture.leadingAnchor, constant: MavioSpacing.s12),
                    track.trailingAnchor.constraint(equalTo: picture.trailingAnchor, constant: -MavioSpacing.s12),
                    track.bottomAnchor.constraint(equalTo: picture.bottomAnchor, constant: -MavioSpacing.s12),
                    track.heightAnchor.constraint(equalToConstant: 5),
                    filled.leadingAnchor.constraint(equalTo: track.leadingAnchor),
                    filled.topAnchor.constraint(equalTo: track.topAnchor),
                    filled.bottomAnchor.constraint(equalTo: track.bottomAnchor),
                    filled.widthAnchor.constraint(
                        equalTo: track.widthAnchor, multiplier: max(CGFloat(min(progress, 1)), 0.0001)),
                ])
            }
            var column: [NSView] = [titleLabel]
            if let detail = model.detail {
                let label = NSTextField.label(detail, theme.fonts.footnote, color: pal.inkMuted)
                column.append(label)
            }
            let text = NSStackView.vertical(column, spacing: 2)
            addSubview(text)
            NSLayoutConstraint.activate([
                widthAnchor.constraint(equalToConstant: Self.width),
                picture.topAnchor.constraint(equalTo: topAnchor),
                picture.leadingAnchor.constraint(equalTo: leadingAnchor),
                picture.trailingAnchor.constraint(equalTo: trailingAnchor),
                picture.heightAnchor.constraint(equalToConstant: Self.width * 9 / 16),
                ring.topAnchor.constraint(equalTo: picture.topAnchor, constant: -6),
                ring.leadingAnchor.constraint(equalTo: picture.leadingAnchor, constant: -6),
                ring.trailingAnchor.constraint(equalTo: picture.trailingAnchor, constant: 6),
                ring.bottomAnchor.constraint(equalTo: picture.bottomAnchor, constant: 6),
                text.topAnchor.constraint(equalTo: picture.bottomAnchor, constant: MavioSpacing.s8),
                text.leadingAnchor.constraint(equalTo: leadingAnchor),
                text.trailingAnchor.constraint(lessThanOrEqualTo: trailingAnchor),
                text.bottomAnchor.constraint(equalTo: bottomAnchor),
                titleLabel.widthAnchor.constraint(lessThanOrEqualToConstant: Self.width),
            ])
            setAccessibilityElement(true)
            setAccessibilityRole(.button)
            setAccessibilityLabel([model.title, model.detail, model.badge].compactMap(\.self).joined(separator: ", "))
            setAccessibilitySelected(model.current)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        var isFocused = false {
            didSet {
                guard isFocused != oldValue else { return }
                ring.isHidden = !isFocused
                picture.elevation =
                    isFocused ? MavioNSShadow(color: theme.colors.tvFocusShadow, x: 0, y: 12, blur: 32, spread: 0) : nil
                scale(self, by: isFocused ? 1.06 : 1)
            }
        }

        func activate() { model.action() }

        override func mouseUp(with event: NSEvent) {
            if bounds.contains(convert(event.locationInWindow, from: nil)) { activate() }
        }
    }

    /// A row of a panel that scrolls sideways, with room around its items
    /// for focus to grow; at its first or last item it scrolls to its very
    /// edge, so that the item shows whole with its room.
    @MainActor
    final class TVRow: NSView {
        /// Room around the items, within the scrolling, for focus to grow.
        static let room = NSSize(width: 16, height: 10)
        private let scroll = HorizontalScrollView()
        private let document = FlippedView()
        /// The items focus lands on, with their IDs.
        let items: [(id: String, view: Focusable)]

        init(_ row: TVRowModel, theme: Theme, thumbnail: @escaping @MainActor (TimeInterval) async -> CGImage?) {
            var views: [NSView] = []
            var items: [(id: String, view: Focusable)] = []
            var wide = false
            for item in row.items {
                switch item.kind {
                case .tile(let tile):
                    let view = TVTile(tile, theme: theme)
                    items.append((item.id, view))
                    views.append(view)
                    if tile.wide { wide = true }
                case .card(let card):
                    let view = TVCard(card, theme: theme, thumbnail: thumbnail)
                    items.append((item.id, view))
                    views.append(view)
                case .text(let text):
                    views.append(TVValue(text, theme: theme))
                }
            }
            self.items = items
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            let stack = NSStackView.horizontal(views, spacing: MavioSpacing.s16, alignment: .top)
            document.translatesAutoresizingMaskIntoConstraints = false
            document.addSubview(stack)
            stack.pin(
                to: document,
                insets: NSEdgeInsets(
                    top: Self.room.height, left: Self.room.width, bottom: Self.room.height, right: Self.room.width))
            scroll.documentView = document
            scroll.drawsBackground = false
            scroll.hasVerticalScroller = false
            scroll.verticalScrollElasticity = .none
            scroll.automaticallyAdjustsContentInsets = false
            scroll.translatesAutoresizingMaskIntoConstraints = false
            addFilling(scroll)
            NSLayoutConstraint.activate([
                document.leadingAnchor.constraint(equalTo: scroll.contentView.leadingAnchor),
                document.topAnchor.constraint(equalTo: scroll.contentView.topAnchor),
                heightAnchor.constraint(equalTo: document.heightAnchor),
            ])
            // A row of a wide tile is as wide as the panel.
            if wide { document.widthAnchor.constraint(equalTo: scroll.contentView.widthAnchor).isActive = true }
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Scrolls the item at index into view: the row's very edge for its
        /// first and last, else room beside it.
        func reveal(_ index: Int, animated: Bool = true) {
            guard items.indices.contains(index) else { return }
            layoutSubtreeIfNeeded()
            let clip = scroll.contentView
            let visible = clip.bounds.width
            let most = max(document.frame.width - visible, 0)
            var x = clip.bounds.origin.x
            if index == 0 {
                x = 0
            } else if index == items.count - 1 {
                x = most
            } else {
                let frame = items[index].view.convert(items[index].view.bounds, to: document)
                let margin: CGFloat = 48
                if frame.minX - margin < x { x = frame.minX - margin }
                if frame.maxX + margin > x + visible { x = frame.maxX + margin - visible }
                x = min(max(x, 0), most)
            }
            let origin = NSPoint(x: x, y: clip.bounds.origin.y)
            guard origin != clip.bounds.origin else { return }
            if animated {
                NSAnimationContext.runAnimationGroup { context in
                    context.duration = MavioDuration.fast
                    clip.animator().setBoundsOrigin(origin)
                }
            } else {
                clip.setBoundsOrigin(origin)
            }
            scroll.reflectScrolledClipView(clip)
        }
    }

    /// A tab's panel: its groups of rows, in glass above the tabs, which
    /// scrolls up and down within the height it is given. Focus moves
    /// within it by the arrows: left and right along a row, up and down to
    /// the nearest item of the row above or below; down from its last row
    /// leaves it.
    @MainActor
    final class TVPanel: NSView {
        private let theme: Theme
        private let page = ScrollPage([], spacing: 0, insets: NSEdgeInsets(top: 18, left: 12, bottom: 18, right: 12))
        private var rows: [TVRow] = []
        /// Where focus is: a row and an item of it.
        private(set) var focus: (row: Int, item: Int)?

        init(theme: Theme) {
            self.theme = theme
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            let glass = TVGlass(radius: 28)
            addFilling(glass)
            page.scroll.hasVerticalScroller = false
            addFilling(page)
            let fit = heightAnchor.constraint(equalTo: page.stack.heightAnchor, constant: 36)
            fit.priority = .init(740)
            fit.isActive = true
            setAccessibilityElement(false)
            setAccessibilityLabel(MavioStrings.playerOptions)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// The ID of the item focus is on.
        var focusedId: String? {
            guard let focus else { return nil }
            return rows[focus.row].items[focus.item].id
        }

        /// Shows groups; focus, if it was in the panel, stays on the item of
        /// its ID, else lands on the panel's default.
        func show(_ groups: [TVGroupModel], thumbnail: @escaping @MainActor (TimeInterval) async -> CGImage?) {
            let kept = focusedId
            let hadFocus = focus != nil
            focus = nil
            rows = []
            var views: [NSView] = []
            var spacing: [CGFloat] = []
            for (g, group) in groups.enumerated() {
                if g > 0, !spacing.isEmpty { spacing[spacing.count - 1] = 4 }
                if let title = group.title {
                    let label = NSTextField.label(title, theme.fonts.callout, color: MacPlayerPalette.sdr.inkMuted)
                    label.font = .systemFont(ofSize: theme.fonts.callout.size, weight: .semibold)
                    views.append(padded(label))
                    spacing.append(0)
                }
                if let header = group.header {
                    views.append(padded(header))
                    spacing.append(0)
                }
                for row in group.rows {
                    let view = TVRow(row, theme: theme, thumbnail: thumbnail)
                    // A row without an item focus lands on would trap it.
                    if !view.items.isEmpty { rows.append(view) }
                    views.append(view)
                    spacing.append(0)
                }
            }
            page.setViews(views)
            for (view, space) in zip(views, spacing) { page.stack.setCustomSpacing(space, after: view) }
            layoutSubtreeIfNeeded()
            if hadFocus {
                if let kept, let place = place(of: kept) { setFocus(place, animated: false) } else { focusDefault() }
            }
        }

        /// A title or header, with the room the rows have around them.
        private func padded(_ view: NSView) -> NSView {
            let holder = FlippedView()
            holder.translatesAutoresizingMaskIntoConstraints = false
            holder.addFilling(
                view,
                insets: NSEdgeInsets(
                    top: TVRow.room.height, left: TVRow.room.width, bottom: TVRow.room.height,
                    right: TVRow.room.width))
            return holder
        }

        private func place(of id: String) -> (row: Int, item: Int)? {
            for (r, row) in rows.enumerated() {
                if let i = row.items.firstIndex(where: { $0.id == id }) { return (r, i) }
            }
            return nil
        }

        /// Whether focus has somewhere to land in the panel.
        var isEmpty: Bool { rows.isEmpty }

        /// Puts focus on the item chosen, else the first.
        func focusDefault() {
            for (r, row) in rows.enumerated() {
                for (i, item) in row.items.enumerated() where item.view.isAccessibilitySelected() {
                    setFocus((r, i))
                    return
                }
            }
            if !rows.isEmpty { setFocus((0, 0)) }
        }

        /// Puts focus on the item of an ID, when the panel has it.
        func focus(on id: String) {
            if let place = place(of: id) { setFocus(place) }
        }

        /// Takes focus out of the panel.
        func clearFocus() {
            if let focus { rows[focus.row].items[focus.item].view.isFocused = false }
            focus = nil
        }

        private func setFocus(_ place: (row: Int, item: Int), animated: Bool = true) {
            clearFocus()
            focus = place
            let row = rows[place.row]
            row.items[place.item].view.isFocused = true
            row.reveal(place.item, animated: animated)
            reveal(row: place.row, animated: animated)
        }

        /// Scrolls the panel to the row: its very top for the first row,
        /// its bottom for the last.
        private func reveal(row index: Int, animated: Bool) {
            guard let document = page.scroll.documentView else { return }
            let clip = page.scroll.contentView
            let visible = clip.bounds.height
            let most = max(document.frame.height - visible, 0)
            var y = clip.bounds.origin.y
            if index == 0 {
                y = 0
            } else if index == rows.count - 1 {
                y = most
            } else {
                let frame = rows[index].convert(rows[index].bounds, to: document)
                if frame.minY - 24 < y { y = frame.minY - 24 }
                if frame.maxY + 24 > y + visible { y = frame.maxY + 24 - visible }
                y = min(max(y, 0), most)
            }
            let origin = NSPoint(x: 0, y: y)
            guard origin != clip.bounds.origin else { return }
            if animated {
                NSAnimationContext.runAnimationGroup { context in
                    context.duration = MavioDuration.fast
                    clip.animator().setBoundsOrigin(origin)
                }
            } else {
                clip.setBoundsOrigin(origin)
            }
            page.scroll.reflectScrolledClipView(clip)
        }

        /// Moves focus; false when down leaves the panel's last row.
        func move(_ direction: FocusDirection) -> Bool {
            guard let focus else {
                focusDefault()
                return true
            }
            let row = rows[focus.row]
            switch direction {
            case .left:
                if focus.item > 0 { setFocus((focus.row, focus.item - 1)) }
            case .right:
                if focus.item < row.items.count - 1 { setFocus((focus.row, focus.item + 1)) }
            case .up, .down:
                let target = focus.row + (direction == .up ? -1 : 1)
                guard rows.indices.contains(target) else { return direction == .up }
                let from = row.items[focus.item].view
                let x = from.convert(NSPoint(x: from.bounds.midX, y: 0), to: self).x
                let items = rows[target].items
                let nearest =
                    items.indices.min {
                        abs(items[$0].view.convert(NSPoint(x: items[$0].view.bounds.midX, y: 0), to: self).x - x)
                            < abs(items[$1].view.convert(NSPoint(x: items[$1].view.bounds.midX, y: 0), to: self).x - x)
                    } ?? 0
                setFocus((target, nearest))
            }
            return true
        }

        /// Does what the focused item does.
        func activate() {
            guard let focus else { return }
            rows[focus.row].items[focus.item].view.activate()
        }
    }

    /// A tab of the controller: white with black content with focus,
    /// filled while its panel shows, quieter otherwise.
    @MainActor
    final class TVTabPill: Box {
        let tab: TVTab
        private let label: NSTextField
        /// Whether its panel shows.
        var selected = false { didSet { restyle() } }
        /// Whether focus is on it.
        var isFocused = false { didSet { restyle() } }
        /// What a click does.
        var onPress: (@MainActor () -> Void)?

        init(_ tab: TVTab, theme: Theme) {
            self.tab = tab
            label = .label(tab.label, theme.fonts.headline)
            super.init(radius: 999)
            addSubview(label)
            NSLayoutConstraint.activate([
                label.leadingAnchor.constraint(equalTo: leadingAnchor, constant: MavioSpacing.s20),
                label.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -MavioSpacing.s20),
                label.centerYAnchor.constraint(equalTo: centerYAnchor),
                heightAnchor.constraint(equalToConstant: 56),
            ])
            label.setContentCompressionResistancePriority(.required, for: .horizontal)
            setAccessibilityElement(true)
            setAccessibilityRole(.radioButton)
            setAccessibilityLabel(tab.label)
            restyle()
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        private func restyle() {
            let pal = MacPlayerPalette.sdr
            fill = isFocused ? pal.focusSurface : selected ? pal.selectedSurface : nil
            label.textColor = isFocused ? pal.onFocus : selected ? pal.inkPrimary : pal.inkMuted
            setAccessibilitySelected(selected)
        }

        override func mouseUp(with event: NSEvent) {
            if bounds.contains(convert(event.locationInWindow, from: nil)) { onPress?() }
        }
    }

    /// The timeline: what has played, gaps where chapters start, and while
    /// seeking where the seek goes, with its time over it when there are no
    /// thumbnails.
    @MainActor
    final class TVTimeline: FlippedView {
        private let accent: NSColor
        private let labelBox = TVGlass(radius: 999)
        private let label: NSTextField
        private var height: NSLayoutConstraint?
        private var position: TimeInterval = 0
        private var duration: TimeInterval = 0
        private var target: TimeInterval?
        private var chapters: [TimeInterval] = []

        init(theme: Theme) {
            let pal = MacPlayerPalette.sdr
            accent = pal.seekAccent
            label = .label("", theme.fonts.headline, color: pal.inkPrimary)
            label.font = .monospacedDigitSystemFont(ofSize: theme.fonts.headline.size, weight: .semibold)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            labelBox.translatesAutoresizingMaskIntoConstraints = true
            labelBox.addFilling(
                label,
                insets: NSEdgeInsets(
                    top: MavioSpacing.s4, left: MavioSpacing.s12, bottom: MavioSpacing.s4, right: MavioSpacing.s12))
            labelBox.isHidden = true
            addSubview(labelBox)
            height = heightAnchor.constraint(equalToConstant: 44)
            height?.isActive = true
            setAccessibilityElement(true)
            setAccessibilityRole(.progressIndicator)
            setAccessibilityLabel(MavioStrings.playerPosition)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Shows position of duration, where a seek goes, the chapters'
        /// starts, and the seek's time over it when labelled.
        func set(
            position: TimeInterval, duration: TimeInterval, target: TimeInterval?, chapters: [TimeInterval],
            labelled: Bool
        ) {
            self.position = position
            self.duration = duration
            self.target = target
            self.chapters = chapters
            let shown = labelled && target != nil
            labelBox.isHidden = !shown
            height?.constant = shown ? 88 : 44
            if let target, shown { label.stringValue = clock(target) }
            setAccessibilityValue(clock(target ?? position))
            needsLayout = true
            needsDisplay = true
        }

        private func x(_ t: TimeInterval) -> CGFloat {
            duration > 0 ? bounds.width * CGFloat(min(max(t / duration, 0), 1)) : 0
        }

        /// The middle of the bar, from the top.
        private var barY: CGFloat { bounds.height - 12 }

        override func layout() {
            super.layout()
            guard !labelBox.isHidden else { return }
            let size = labelBox.fittingSize
            let center = x(target ?? position)
            let left = min(max(center - size.width / 2, 0), max(bounds.width - size.width, 0))
            labelBox.frame = NSRect(x: left, y: barY - 24 - size.height, width: size.width, height: size.height)
        }

        override func draw(_ dirtyRect: NSRect) {
            let pal = MacPlayerPalette.sdr
            let y = barY - 2.5
            pal.trackBg.setFill()
            NSBezierPath(roundedRect: NSRect(x: 0, y: y, width: bounds.width, height: 5), xRadius: 2.5, yRadius: 2.5)
                .fill()
            pal.trackPlayed.setFill()
            NSBezierPath(roundedRect: NSRect(x: 0, y: y, width: x(position), height: 5), xRadius: 2.5, yRadius: 2.5)
                .fill()
            if let target {
                accent.setFill()
                let a = x(target)
                let b = x(position)
                NSRect(x: min(a, b), y: y, width: abs(a - b), height: 5).fill()
            }
            NSColor.black.withAlphaComponent(0.7).setFill()
            for c in chapters where c > 0 && c < duration {
                NSRect(x: x(c) - 1.5, y: y, width: 3, height: 5).fill(using: .copy)
            }
            let side: CGFloat = target != nil ? 19 : 15
            let head = x(target ?? position)
            NSGraphicsContext.saveGraphicsState()
            let shadow = NSShadow()
            shadow.shadowColor = .black.withAlphaComponent(0.45)
            shadow.shadowBlurRadius = 4
            shadow.set()
            pal.scrubberThumb.setFill()
            NSBezierPath(ovalIn: NSRect(x: head - side / 2, y: barY - side / 2, width: side, height: side)).fill()
            NSGraphicsContext.restoreGraphicsState()
        }
    }

    /// The thumbnails around where a seek goes, the one it goes to
    /// outlined, its time above it.
    @MainActor
    final class TVFilmstrip: NSView {
        /// The width of the thumbnail sought to, and of those beside it.
        static let wide: CGFloat = 384
        private static let narrow: CGFloat = 240
        private let thumbs = (0..<5).map { _ in TVThumbnail() }
        private let label: NSTextField

        init(theme: Theme) {
            let pal = MacPlayerPalette.sdr
            label = .label("", theme.fonts.title3, color: pal.inkPrimary)
            label.font = .monospacedDigitSystemFont(ofSize: theme.fonts.title3.size, weight: .semibold)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            let labelBox = TVGlass(radius: 999)
            labelBox.addFilling(
                label,
                insets: NSEdgeInsets(
                    top: MavioSpacing.s4, left: MavioSpacing.s12, bottom: MavioSpacing.s4, right: MavioSpacing.s12))
            var columns: [NSView] = []
            for (k, thumb) in thumbs.enumerated() {
                let width = k == 2 ? Self.wide : Self.narrow
                thumb.size(width: width, height: width * 9 / 16)
                if k == 2 {
                    let ring = Box(radius: 14)
                    ring.border = pal.focusBorder
                    ring.borderWidth = 2.5
                    let holder = FlippedView()
                    holder.translatesAutoresizingMaskIntoConstraints = false
                    holder.addFilling(thumb, insets: .all(5))
                    holder.addFilling(ring)
                    columns.append(
                        NSStackView.vertical([labelBox, holder], spacing: MavioSpacing.s8 - 5, alignment: .centerX))
                } else {
                    thumb.alphaValue = 0.55
                    columns.append(thumb)
                }
            }
            let row = NSStackView.horizontal(columns, spacing: MavioSpacing.s16 - 5, alignment: .bottom)
            addSubview(row)
            NSLayoutConstraint.activate([
                row.topAnchor.constraint(equalTo: topAnchor),
                row.bottomAnchor.constraint(equalTo: bottomAnchor),
                row.centerXAnchor.constraint(equalTo: centerXAnchor),
                row.leadingAnchor.constraint(greaterThanOrEqualTo: leadingAnchor),
            ])
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Shows the thumbnails about target, step apart, within duration.
        func set(
            target: TimeInterval, step: TimeInterval, duration: TimeInterval,
            thumbnail: @escaping @MainActor (TimeInterval) async -> CGImage?
        ) {
            label.stringValue = clock(target)
            for (k, thumb) in thumbs.enumerated() {
                let at = target + Double(k - 2) * step
                thumb.show(at >= 0 && at <= duration ? at : nil, thumbnail: thumbnail)
            }
        }
    }

    /// The card offering the next episode as the end nears, with its
    /// countdown.
    @MainActor
    final class TVUpNextCard: NSView {
        private let art: ArtworkView
        private let title: NSTextField
        private let countdown: NSTextField
        private var shownId: String?

        init(theme: Theme) {
            let pal = MacPlayerPalette.sdr
            art = ArtworkView(nil, icon: "shows", theme: theme)
            title = .label("", theme.fonts.headline, color: pal.inkPrimary)
            countdown = .label("", theme.fonts.callout, color: pal.inkSecondary)
            countdown.font = .monospacedDigitSystemFont(ofSize: theme.fonts.callout.size, weight: .regular)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            wantsLayer = true
            layer?.cornerRadius = 24
            layer?.cornerCurve = .continuous
            layer?.masksToBounds = true
            addFilling(TVGlass(radius: 24))
            let heading = NSTextField.label(
                MavioStrings.playerUpNext.uppercased(), theme.fonts.footnote, color: pal.inkMuted)
            heading.font = .systemFont(ofSize: theme.fonts.footnote.size, weight: .semibold)
            let shade = ShadeView([(0, 0), (1, 0.88)])
            let caption = NSStackView.vertical([heading, title], spacing: 2)
            art.addSubview(shade)
            art.addSubview(caption)
            let play = Box(fill: pal.focusSurface, radius: 999)
            let playLabel = NSTextField.label(MavioStrings.playerPlayNow, theme.fonts.callout, color: pal.onFocus)
            playLabel.font = .systemFont(ofSize: theme.fonts.callout.size, weight: .semibold)
            play.addFilling(
                NSStackView.horizontal(
                    [IconView("play", fill: true, size: 18, color: pal.onFocus), playLabel], spacing: MavioSpacing.s8),
                insets: NSEdgeInsets(top: 0, left: MavioSpacing.s20, bottom: 0, right: MavioSpacing.s20))
            play.heightAnchor.constraint(equalToConstant: 48).isActive = true
            let actions = NSStackView.horizontal([play, countdown], spacing: MavioSpacing.s16)
            addSubview(art)
            addSubview(actions)
            NSLayoutConstraint.activate([
                widthAnchor.constraint(equalToConstant: 440),
                art.topAnchor.constraint(equalTo: topAnchor),
                art.leadingAnchor.constraint(equalTo: leadingAnchor),
                art.trailingAnchor.constraint(equalTo: trailingAnchor),
                art.heightAnchor.constraint(equalToConstant: 440 * 9 / 16),
                shade.leadingAnchor.constraint(equalTo: art.leadingAnchor),
                shade.trailingAnchor.constraint(equalTo: art.trailingAnchor),
                shade.bottomAnchor.constraint(equalTo: art.bottomAnchor),
                shade.topAnchor.constraint(equalTo: caption.topAnchor, constant: -40),
                caption.leadingAnchor.constraint(equalTo: art.leadingAnchor, constant: MavioSpacing.s20),
                caption.trailingAnchor.constraint(lessThanOrEqualTo: art.trailingAnchor, constant: -MavioSpacing.s20),
                caption.bottomAnchor.constraint(equalTo: art.bottomAnchor, constant: -MavioSpacing.s12),
                actions.topAnchor.constraint(equalTo: art.bottomAnchor, constant: MavioSpacing.s20),
                actions.leadingAnchor.constraint(equalTo: leadingAnchor, constant: MavioSpacing.s20),
                actions.bottomAnchor.constraint(equalTo: bottomAnchor, constant: -MavioSpacing.s20),
            ])
            setAccessibilityElement(true)
            setAccessibilityRole(.group)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        /// Shows episode, starting in seconds.
        func show(_ episode: Episode, in seconds: Int) {
            if shownId != episode.card.itemId {
                shownId = episode.card.itemId
                art.set(episode.card.thumb?.url ?? episode.card.backdrop?.url, title: episode.card.title)
                title.stringValue = [
                    episode.number.map {
                        MavioStrings.itemEpisodeShort(season: String(episode.season ?? 0), episode: String($0))
                    }, episode.card.title,
                ].compactMap(\.self).joined(separator: " · ")
            }
            countdown.stringValue = MavioStrings.playerUpNextIn(count: seconds)
            setAccessibilityLabel("\(MavioStrings.playerUpNext): \(title.stringValue), \(countdown.stringValue)")
        }
    }

    /// A chip in glass at the top of the picture: the Watch Together
    /// group's, or the time of day.
    @MainActor
    final class TVChip: NSView {
        private let icon: IconView?
        private let label: NSTextField

        init(icon: String?, theme: Theme) {
            let pal = MacPlayerPalette.sdr
            self.icon = icon.map { IconView($0, fill: true, size: 24, color: pal.inkSecondary) }
            label = .label("", theme.fonts.callout, color: pal.inkPrimary)
            label.font = .monospacedDigitSystemFont(ofSize: theme.fonts.callout.size, weight: .medium)
            super.init(frame: .zero)
            translatesAutoresizingMaskIntoConstraints = false
            addFilling(TVGlass(radius: 999))
            let row = NSStackView.horizontal([self.icon, label].compactMap(\.self), spacing: MavioSpacing.s8)
            addFilling(row, insets: NSEdgeInsets(top: 0, left: MavioSpacing.s20, bottom: 0, right: MavioSpacing.s20))
            heightAnchor.constraint(equalToConstant: 52).isActive = true
            setAccessibilityElement(true)
            setAccessibilityRole(.staticText)
        }

        @available(*, unavailable)
        required init?(coder: NSCoder) { fatalError() }

        var text: String {
            get { label.stringValue }
            set {
                label.stringValue = newValue
                setAccessibilityLabel(newValue)
            }
        }

        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    /// The title, its facts and overview atop the info's panel, and for
    /// administrators how it plays beside them.
    @MainActor
    func tvInfoHeader(_ details: Details, facts: [(String, String)], theme: Theme) -> NSView {
        let pal = MacPlayerPalette.sdr
        let card = details.card
        let title = NSTextField.label(details.title, theme.fonts.title2, color: pal.inkPrimary)
        title.font = .systemFont(ofSize: theme.fonts.title2.size, weight: .bold)
        var line: [NSView] = []
        if let rating = details.communityRating, rating > 0 {
            let value = NSTextField.label(
                rating.formatted(.number.precision(.fractionLength(1))), theme.fonts.callout, color: pal.inkPrimary)
            value.font = .systemFont(ofSize: theme.fonts.callout.size, weight: .semibold)
            line.append(
                NSStackView.horizontal(
                    [IconView("rating", fill: true, size: 18, color: pal.ratingGold), value],
                    spacing: MavioSpacing.s4))
        }
        let words =
            [card.year.map(String.init), card.runtime.map(tvRuntime), details.officialRating].compactMap(\.self)
            + details.genres.prefix(3)
        for word in words {
            line.append(NSTextField.label(word, theme.fonts.callout, color: pal.inkMuted))
        }
        var column: [NSView] = [title, NSStackView.horizontal(line, spacing: MavioSpacing.s16)]
        if let overview = details.overview, !overview.isEmpty {
            let text = NSTextField.label(overview, theme.fonts.body, color: pal.inkSecondary, lines: 3)
            text.preferredMaxLayoutWidth = 1100
            text.widthAnchor.constraint(lessThanOrEqualToConstant: 1100).isActive = true
            column.append(text)
        }
        let main = NSStackView.vertical(column, spacing: MavioSpacing.s8)
        main.setCustomSpacing(MavioSpacing.s16, after: column[1])
        var parts: [NSView] = [main]
        if !facts.isEmpty {
            let rule = Box(fill: pal.glassBorder)
            rule.size(width: 1)
            let items = facts.map { label, value in
                let name = NSTextField.label(label, theme.fonts.footnote, color: pal.inkMuted)
                name.font = .systemFont(ofSize: theme.fonts.footnote.size, weight: .semibold)
                return NSStackView.vertical(
                    [name, NSTextField.label(value, theme.fonts.callout, color: pal.inkPrimary)], spacing: 2) as NSView
            }
            let list = NSStackView.vertical(items, spacing: MavioSpacing.s16)
            list.widthAnchor.constraint(equalToConstant: 520).isActive = true
            let side = NSStackView.horizontal([rule, list], spacing: MavioSpacing.s32, alignment: .top)
            rule.heightAnchor.constraint(equalTo: side.heightAnchor).isActive = true
            parts += [Spacer(), side]
        }
        let row = NSStackView.horizontal(parts, spacing: MavioSpacing.s40, alignment: .top)
        let holder = FlippedView()
        holder.translatesAutoresizingMaskIntoConstraints = false
        holder.addFilling(row, insets: NSEdgeInsets(top: 0, left: 0, bottom: MavioSpacing.s12, right: 0))
        return holder
    }

    /// A runtime as the panels tell it: hours and minutes.
    func tvRuntime(_ seconds: TimeInterval) -> String {
        Duration.seconds(seconds).formatted(.units(allowed: [.hours, .minutes], width: .narrow))
    }
#endif
