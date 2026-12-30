import MavioKit
import MavioUI
import SwiftUI

/// A title Home's hero shows, and the line above it: the row it is from.
public struct HeroEntry: Identifiable {
    /// The item.
    public let card: Card
    let eyebrow: String
    /// The server and item.
    public var id: String { "\(card.serverId)/\(card.itemId)" }

    private static func kinds(supportsMusicSpace: Bool) -> Set<CardKind> {
        supportsMusicSpace ? [.movie, .series, .video] : [.movie, .series, .video, .musicVideo]
    }

    /// Up to five titles with backdrops from Home's rows, Continue Watching
    /// aside, as the web UI's. Music Videos stay eligible until `supportsMusicSpace` is true.
    public static func from(_ rows: [Row], supportsMusicSpace: Bool = false) -> [HeroEntry] {
        let allowed = kinds(supportsMusicSpace: supportsMusicSpace)
        var out: [HeroEntry] = []
        var seen: Set<String> = []
        for row in rows where row.kind != .continueWatching {
            guard case let .items(cards) = row.content else { continue }
            for card in cards where allowed.contains(card.kind) && card.backdrop != nil {
                let entry = HeroEntry(card: card, eyebrow: rowTitle(row))
                guard seen.insert(entry.id).inserted else { continue }
                out.append(entry)
                if out.count == 5 { return out }
            }
        }
        return out
    }
}

/// The hero at the top of Home (docs/clients.md §6.3): the latest films and
/// shows over their backdrops, one after another, each with its facts and
/// the buttons to play it and open its details; swiped through, or with the
/// dots.
struct HeroView: View {
    let entries: [HeroEntry]
    /// The title shown, kept by Home so that Back finds the title it left for.
    @Binding var shown: String?
    @Environment(\.theme) private var theme
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var dragging = false
    @Environment(\.heroInset) private var heroInset

    /// How long each title shows before the next.
    private static let interval = Duration.seconds(9)

    private var phone: Bool { sizeClass != .regular }
    private var index: Int { entries.firstIndex { $0.id == shown } ?? 0 }

    var body: some View {
        ScrollView(.horizontal) {
            HStack(spacing: 0) {
                ForEach(entries) { entry in
                    HeroPage(entry: entry, phone: phone)
                        .containerRelativeFrame(.horizontal)
                }
            }
            .scrollTargetLayout()
        }
        .scrollTargetBehavior(.paging)
        .scrollIndicators(.hidden)
        .scrollPosition(id: $shown)
        // A phone's pages draw their colors above the hero, behind the bar.
        .scrollClipDisabled(phone)
        .modifier(SwipeWatch(dragging: $dragging))
        .modifier(HeroSize(phone: phone))
        .overlay(alignment: phone ? .topTrailing : .bottomTrailing) {
            if entries.count > 1 { dots }
        }
        .background(theme.colors.surface)
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .contain)
        .task(id: "\(shown ?? "")\(dragging)") {
            // The next title after a while, unless the user is swiping.
            guard entries.count > 1, !dragging else { return }
            try? await Task.sleep(for: Self.interval)
            guard !Task.isCancelled else { return }
            withAnimation(.easeInOut(duration: MavioDuration.slow)) {
                shown = entries[(index + 1) % entries.count].id
            }
        }
    }

    private var dots: some View {
        HStack(spacing: 6) {
            ForEach(entries.indices, id: \.self) { i in
                Button {
                    withAnimation { shown = entries[i].id }
                } label: {
                    Capsule()
                        .fill(i == index ? .white : .white.opacity(0.45))
                        .frame(width: i == index ? 20 : 6, height: 6)
                        .padding(.vertical, 8)
                        .contentShape(.rect)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(entries[i].card.title)
                .accessibilityAddTraits(i == index ? .isSelected : [])
            }
        }
        .animation(.easeOut(duration: MavioDuration.fast), value: index)
        .padding(.horizontal, phone ? theme.layout.margin : MavioSpacing.s32)
        // On a phone the dots sit at the top.
        .padding(.top, phone ? heroInset + MavioSpacing.s16 : 0)
        .padding(.bottom, phone ? 0 : MavioSpacing.s24)
    }
}

/// The hero's size: on a phone 4:5, by the screen's width, else 470 pt
/// high.
private struct HeroSize: ViewModifier {
    let phone: Bool
    @Environment(\.heroInset) private var inset

    func body(content: Content) -> some View {
        if phone {
            // 4:5 below the bars, the bars' height above.
            Color.clear.frame(maxWidth: .infinity).aspectRatio(4 / 5, contentMode: .fit)
                .padding(.top, inset)
                .overlay { content }
        } else {
            content.frame(height: 470)
        }
    }
}

/// One title of the hero.
private struct HeroPage: View {
    let entry: HeroEntry
    let phone: Bool
    @Environment(Router.self) private var router
    @Environment(\.theme) private var theme

    private var card: Card { entry.card }

    var body: some View {
        Color.clear
            .background {
                // Filled, it overflows the page, which clips its drawing
                // alone: it would take the taps on the page beside it.
                ArtworkView(card.backdrop?.url, icon: card.kind.icon).allowsHitTesting(false)
            }
            .overlay {
                if phone {
                    LinearGradient(
                        stops: [
                            .init(color: .black.opacity(0.9), location: 0),
                            .init(color: .black.opacity(0.4), location: 0.5),
                            .init(color: .clear, location: 1),
                        ],
                        startPoint: .bottom, endPoint: .top)
                } else {
                    LinearGradient(
                        stops: [
                            .init(color: .black.opacity(0.78), location: 0),
                            .init(color: .black.opacity(0.35), location: 0.45),
                            .init(color: .clear, location: 0.75),
                        ],
                        startPoint: .leading, endPoint: .trailing)
                    LinearGradient(
                        stops: [.init(color: .black.opacity(0.55), location: 0), .init(color: .clear, location: 0.45)],
                        startPoint: .bottom, endPoint: .top)
                }
            }
            .overlay(alignment: .bottomLeading) {
                text
                    .frame(maxWidth: phone ? .infinity : 560, alignment: .leading)
                    .padding(.horizontal, phone ? theme.layout.margin : MavioSpacing.s40)
                    .padding(.bottom, phone ? MavioSpacing.s20 : MavioSpacing.s40)
            }
            .clipped()
            .heroBleed(phone: phone, aspect: 4 / 5) { ArtworkView(card.backdrop?.url, icon: card.kind.icon) }
    }

    private var text: some View {
        VStack(alignment: .leading, spacing: MavioSpacing.s12) {
            Text(entry.eyebrow.uppercased())
                .type(theme.type.footnote).fontWeight(.semibold).tracking(0.6)
                .foregroundStyle(.white.opacity(0.75))
            if let logo = card.logo {
                FittedImage(logo.url, alignment: .leading) { title }
                    .frame(maxWidth: phone ? 220 : 280, maxHeight: phone ? 64 : 96, alignment: .leading)
                    .accessibilityLabel(card.title)
            } else {
                title
            }
            HStack(spacing: MavioSpacing.s8) {
                if !facts.isEmpty {
                    Text(facts.joined(separator: " · ")).lineLimit(1)
                }
                if let rating = card.officialRating {
                    Text(rating)
                        .type(theme.type.caption)
                        .foregroundStyle(.white.opacity(0.9))
                        .padding(.horizontal, 6)
                        .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(.white.opacity(0.5)))
                }
            }
            .type(theme.type.callout)
            .foregroundStyle(.white.opacity(0.8))
            if !phone, let overview = card.overview {
                Text(overview).type(theme.type.body).lineLimit(3).foregroundStyle(.white.opacity(0.85))
            }
            HStack(spacing: MavioSpacing.s12) {
                if card.kind != .series {
                    Button {
                        let start = both(card.progress, card.runtime).map { TimeInterval($0) * $1 }
                        router.play(
                            PlayRequest(serverId: card.serverId, itemId: card.itemId, title: card.title, start: start))
                    } label: {
                        Label {
                            Text(MavioStrings.playerPlay)
                        } icon: {
                            Icon("play", fill: true, size: 20)
                        }
                        .frame(maxWidth: phone ? .infinity : nil)
                    }
                    .buttonStyle(MavioButtonStyle(.artworkPrimary))
                }
                RouteLink(value: Route.item(serverId: card.serverId, itemId: card.itemId)) {
                    Label {
                        Text(MavioStrings.itemDetails)
                    } icon: {
                        Icon("info", size: 20)
                    }
                    .frame(maxWidth: phone ? .infinity : nil)
                }
                .buttonStyle(MavioButtonStyle(.artworkSecondary))
            }
            .padding(.top, MavioSpacing.s8)
        }
        .foregroundStyle(.white)
    }

    private var title: some View {
        Text(card.title)
            .font(.system(size: phone ? 28 : 52, weight: .bold))
            .lineLimit(2)
            .foregroundStyle(.white)
    }

    /// The year, the runtime and two genres.
    private var facts: [String] {
        [card.year.map(String.init), card.runtime.map(minutesText)].compactMap(\.self) + card.genres.prefix(2)
    }
}

/// Both values, when there are both.
private func both<A, B>(_ a: A?, _ b: B?) -> (A, B)? {
    guard let a, let b else { return nil }
    return (a, b)
}

/// How far a phone's hero's colors reach up behind the navigation bar and
/// the status bar, more than they take on any phone.
private let bleedHeight: CGFloat = 400

/// How much of the artwork's top the bleed stretches up.
private let bleedBand: CGFloat = 6

extension View {
    /// On a phone, what lies behind the navigation bar above the hero, as
    /// the web UI's and the Android app's: the hero's artwork (art), cropped
    /// as the hero crops it (aspect, its width to its height), its top band
    /// softened and stretched up, so that each column's color goes straight
    /// on under the bar's glass, meeting the hero at a sharp edge.
    @ViewBuilder func heroBleed<Art: View>(phone: Bool, aspect: CGFloat, @ViewBuilder art: () -> Art) -> some View {
        if #available(iOS 26, *) {
            // The hero itself reaches the top under the bar's clear glass.
            self
        } else if phone {
            let art = art()
            background(alignment: .top) {
                GeometryReader { geo in
                    let width = geo.size.width
                    art
                        .frame(width: width, height: width / aspect)
                        .frame(width: width, height: bleedBand, alignment: .top)
                        .clipped()
                        // Softened before it is stretched, so that it doesn't streak.
                        .blur(radius: 12, opaque: true)
                        .scaleEffect(x: 1, y: bleedHeight / bleedBand, anchor: .top)
                }
                .frame(height: bleedHeight)
                .clipped()
                .offset(y: -bleedHeight)
                .allowsHitTesting(false)
                .accessibilityHidden(true)
            }
        } else {
            self
        }
    }
}

/// A screen led by a hero. On a phone the hero sits below the navigation
/// bar, which is clear over the hero's colors, meeting them at a sharp
/// edge; on an iPad the hero
/// reaches the top under a clear bar. The bar's title rises into its middle
/// from below as the hero's end is scrolled under it, as a large title does.
struct HeroChrome: ViewModifier {
    /// The bar's title, none for a page the tab bar names.
    let title: String?
    let phone: Bool
    @Environment(\.theme) private var theme
    @State private var past = false
    /// How far the title has risen into the bar, from 0 to 1.
    @State private var rise: CGFloat = 0
    @State private var inset: CGFloat = 0

    func body(content: Content) -> some View {
        #if os(iOS)
            ios(content)
        #else
            // On the Mac the hero sits below the window's toolbar.
            content
        #endif
    }

    #if os(iOS)
        private func ios(_ content: Content) -> some View {
            content
                .environment(\.heroInset, phone ? inset : 0)
                .ignoresSafeArea(edges: reachesTop ? .top : [])
                .onGeometryChange(for: CGFloat.self) {
                    $0.safeAreaInsets.top
                } action: {
                    inset = $0
                }
                .modifier(HeroScroll(past: $past, rise: $rise))
                // The refresh control of a page reaching the top is under the
                // status bar, the hero covering it below; it is moved down
                // below the bar, over the hero, where a page without a hero
                // shows it.
                .background {
                    if reachesTop { RefreshBelowBar(inset: inset) }
                }
                .inlineTitle()
                .toolbar {
                    ToolbarItem(placement: .principal) {
                        Text(title ?? "").type(theme.type.headline).lineLimit(1)
                            .opacity(rise)
                            .offset(y: (1 - rise) * Self.riseDistance / 2)
                    }
                }
                .modifier(HeroBarGlass(phone: phone, past: past))
                .toolbarColorScheme(past ? nil : .dark, for: .navigationBar)
        }
    #endif

    /// How far the hero scrolls while the title rises into the bar.
    fileprivate static let riseDistance: CGFloat = 24

    /// Whether the hero reaches the top, under the bars: on an iPad, and
    /// from iOS 26, whose bars are of clear glass, on a phone too.
    private var reachesTop: Bool {
        if #available(iOS 26, *) { return true }
        return !phone
    }
}

extension EnvironmentValues {
    /// How far a phone's hero reaches up under the status bar and the
    /// navigation bar, which its height takes in.
    @Entry var heroInset: CGFloat = 0
}

/// Tells whether the user is swiping the pages, which iOS can from 18;
/// before it, the pages turn on their own while swiped too.
private struct SwipeWatch: ViewModifier {
    @Binding var dragging: Bool

    func body(content: Content) -> some View {
        if #available(iOS 18, *) {
            content.onScrollPhaseChange { _, phase in dragging = phase == .interacting }
        } else {
            content
        }
    }
}

#if os(iOS)
    /// Follows the scroll of a hero's screen: past once half the screen's
    /// height is scrolled, and the title's rise over its last stretch before
    /// the hero's end. From iOS 18 by the scroll view's geometry, before it
    /// by watching the UIKit scroll view.
    private struct HeroScroll: ViewModifier {
        @Binding var past: Bool
        @Binding var rise: CGFloat

        func body(content: Content) -> some View {
            if #available(iOS 18, *) {
                content
                    .onScrollGeometryChange(for: Bool.self) { geo in
                        Self.past(geo.contentOffset.y + geo.contentInsets.top, geo.containerSize.height)
                    } action: { _, now in
                        withAnimation(.easeOut(duration: MavioDuration.fast)) { past = now }
                    }
                    .onScrollGeometryChange(for: CGFloat.self) { geo in
                        Self.rise(geo.contentOffset.y + geo.contentInsets.top, geo.containerSize.height)
                    } action: { _, now in
                        rise = now
                    }
            } else {
                content.background {
                    ScrollWatch { scrolled, height in
                        let now = Self.past(scrolled, height)
                        if now != past {
                            withAnimation(.easeOut(duration: MavioDuration.fast)) { past = now }
                        }
                        let risen = Self.rise(scrolled, height)
                        if risen != rise { rise = risen }
                    }
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
                }
            }
        }

        private static func past(_ scrolled: CGFloat, _ height: CGFloat) -> Bool { scrolled > height * 0.5 }

        private static func rise(_ scrolled: CGFloat, _ height: CGFloat) -> CGFloat {
            min(max((scrolled - height * 0.5) / HeroChrome.riseDistance + 1, 0), 1)
        }
    }

    /// Reports how far the nearest vertical scroll view beside it is
    /// scrolled, and its height, as it scrolls.
    private struct ScrollWatch: UIViewRepresentable {
        let changed: (CGFloat, CGFloat) -> Void

        func makeUIView(context: Context) -> Probe { Probe() }

        func updateUIView(_ probe: Probe, context: Context) { probe.changed = changed }

        final class Probe: UIView {
            var changed: ((CGFloat, CGFloat) -> Void)?
            private var observation: NSKeyValueObservation?

            override func didMoveToWindow() {
                super.didMoveToWindow()
                observation = nil
                guard window != nil else { return }
                // The scroll view is laid out after the probe.
                DispatchQueue.main.async { [weak self] in self?.watch() }
            }

            private func watch() {
                guard observation == nil, let scroll = find() else { return }
                observation = scroll.observe(\.contentOffset, options: [.initial, .new]) { [weak self] scroll, _ in
                    let inset = scroll.adjustedContentInset
                    let scrolled = scroll.contentOffset.y + inset.top
                    let height = scroll.bounds.height - inset.top - inset.bottom
                    MainActor.assumeIsolated { self?.changed?(scrolled, height) }
                }
            }

            /// The nearest vertical scroll view among the probe's
            /// ancestors' descendants, nearer ones first.
            private func find() -> UIScrollView? {
                var view = superview
                while let ancestor = view {
                    var level: [UIView] = [ancestor]
                    while !level.isEmpty {
                        for v in level {
                            if let scroll = v as? UIScrollView, scroll.contentSize.width <= scroll.bounds.width + 1 {
                                return scroll
                            }
                        }
                        level = level.flatMap(\.subviews)
                    }
                    view = ancestor.superview
                }
                return nil
            }
        }
    }

    /// The navigation bar's glass: on iOS 26 none over the hero, the bar's
    /// buttons of Liquid Glass on the hero's colors, and the bar's own once the
    /// hero is scrolled past; before it, on a phone always a thin material
    /// through which the hero's colors show.
    private struct HeroBarGlass: ViewModifier {
        let phone: Bool
        let past: Bool

        func body(content: Content) -> some View {
            if #available(iOS 26, *) {
                content
                    .toolbarBackground(past ? .visible : .hidden, for: .navigationBar)
                    .scrollEdgeEffectHidden(!past, for: .top)
            } else {
                content.toolbarBackground(phone || past ? .visible : .hidden, for: .navigationBar)
            }
        }
    }

    /// Moves the refresh control of the scroll view beside it down by inset,
    /// below the bars, drawn over the scroll view's content.
    private struct RefreshBelowBar: UIViewRepresentable {
        let inset: CGFloat

        func makeUIView(context: Context) -> Probe { Probe() }

        func updateUIView(_ probe: Probe, context: Context) {
            probe.inset = inset
            probe.apply()
        }

        final class Probe: UIView {
            var inset: CGFloat = 0
            private weak var control: UIRefreshControl?

            override func didMoveToWindow() {
                super.didMoveToWindow()
                apply()
            }

            override func layoutSubviews() {
                super.layoutSubviews()
                apply()
            }

            func apply() {
                if control == nil { control = find() }
                guard let control else { return }
                control.layer.zPosition = 1
                control.clipsToBounds = false
                control.layer.sublayerTransform = CATransform3DMakeTranslation(0, inset, 0)
            }

            /// The refresh control of the nearest scroll view among the
            /// probe's ancestors' descendants.
            private func find() -> UIRefreshControl? {
                var view = superview
                while let ancestor = view {
                    if let control = Self.control(in: ancestor) { return control }
                    view = ancestor.superview
                }
                return nil
            }

            private static func control(in view: UIView) -> UIRefreshControl? {
                if let scroll = view as? UIScrollView, let control = scroll.refreshControl { return control }
                for subview in view.subviews {
                    if let control = control(in: subview) { return control }
                }
                return nil
            }
        }
    }
#endif
