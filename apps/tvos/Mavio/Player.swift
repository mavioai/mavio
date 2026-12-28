import MavioCommon
import MavioKit
import MavioPlayer
import MavioUI
import SwiftUI

/// The player (docs/tv.md §7). Playing, nothing covers the picture but the
/// Watch Together group's chip; any key brings up the controller along the
/// bottom: the title and the source's badges, the time and when the item
/// ends, a timeline with where chapters start, and a row of tabs — info,
/// episodes, chapters, subtitles, audio, quality, speed and more — whose
/// panel of tiles opens above them as a tab takes focus. Down from the
/// picture shows the controller and moves focus into the tabs, up from a
/// tab enters its panel, and down leaves the panel for its tab and the tabs
/// for the picture. Left and right on the picture seek through the
/// trickplay thumbnails, further as they repeat, landing a second after the
/// last press or at once with select. Back leaves the panel, then the tabs,
/// then hides the controller, then closes the player. The assistant shows
/// over it and controls it.
struct PlayerScreen: View {
    @State private var request: PlayRequest
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @Environment(Assistant.self) private var assistant
    @Environment(Router.self) private var router
    @Environment(\.theme) private var theme
    /// The player as the assistant controls it.
    @State private var control = PlayerControl()
    @State private var player = Player()
    @State private var session: PlaybackSession?
    @State private var info: PlaybackInfo?
    @State private var details: Details?
    /// The series' seasons and episodes, for the episodes' tab.
    @State private var seriesDetails: Details?
    /// The season the episodes' tab shows.
    @State private var season: String?
    @State private var source: Source?
    @State private var sources: [Source] = []
    @State private var title: String
    @State private var series: String?
    @State private var next: Episode?
    @State private var artwork: URL?
    @State private var audio: Int32?
    @State private var subtitle: Int32?
    /// The secondary subtitle's stream (docs/clients.md §6.5), -1 for
    /// none; nil until the server picks it by the user's languages.
    @State private var secondary: Int32?
    /// The quality picked for this playback, over the device's setting.
    @State private var qualityPick: PlaybackQuality?
    @State private var failure: String?
    @State private var triedAether = false
    @State private var controls = true
    @State private var pokes = 0
    /// The tab whose panel shows, while focus is in the tabs or the panel.
    @State private var tab: PlayerTab?
    @State private var closing = false
    /// Whether the user administers the server, who sees how it plays.
    @State private var admin = false
    /// A seek through the thumbnails, until it lands.
    @State private var scrub: Scrub?
    @State private var presses = 0
    @State private var lastPress = Date.distantPast
    @State private var commitTask: Task<Void, Never>?
    /// The line at the bottom left telling a change.
    @State private var notice: Notice?
    /// Whether the card of the next episode was dismissed, which the end
    /// then keeps to.
    @State private var upNextDismissed = false
    /// The item's credits, chapters' images and subtitle files, as the web
    /// UI's.
    @State private var extras = ItemExtras.none
    /// The search of the providers' subtitles, for administrators playing a
    /// movie or an episode.
    @State private var search: SubtitleSearch?
    /// Whether the subtitles' tab shows the providers' search.
    @State private var searching = false
    /// Follows the Watch Together group while it plays the item.
    @State private var follower: GroupFollower?
    @State private var together = false
    /// The screen's bottom, and the top of the controls on it while they
    /// show, which the subtitles and the notice keep above.
    @State private var screenBottom: CGFloat = 0
    @State private var controlsTop: CGFloat?
    @FocusState private var focus: Focus?
    @AppStorage(PlaybackQuality.key) private var quality = PlaybackQuality.auto
    @AppStorage(DeviceSetting.autoplayNext) private var autoplayNext = true

    private enum Focus: Hashable {
        case picture, tab(PlayerTab), tile(String)
    }

    /// The speeds the speed's tab offers.
    private static let speeds: [Float] = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2]

    init(request: PlayRequest) {
        _request = State(initialValue: request)
        _title = State(initialValue: request.title)
    }

    /// The cinema-calibrated OSD palette, attenuated further during HDR playback.
    private var palette: PlayerPalette {
        PlayerPalette.of(hdr: info?.kind != .transcode && source?.range != nil)
    }

    var body: some View {
        let palette = palette
        ZStack {
            PlayerSurface(player: player, subtitleLift: subtitleLift)
                .onGeometryChange(for: CGFloat.self) {
                    $0.frame(in: .global).maxY
                } action: {
                    screenBottom = $0
                }
            // The picture takes the remote's keys while nothing of the
            // controller has focus.
            Button(action: select) { Color.clear }
                .buttonStyle(Bare())
                .focused($focus, equals: .picture)
                .disabled(tab != nil)
                .onMoveCommand(perform: move)
            if player.isBuffering, failure == nil {
                ProgressView().tint(palette.spinner)
            }
            if shown {
                LinearGradient(
                    colors: [palette.scrimTop, .clear], startPoint: .top, endPoint: .bottom
                )
                .frame(height: 128)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .allowsHitTesting(false)
                .transition(.opacity)
            }
            if let group = follower?.group {
                chip(groupChip(group))
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                    .padding(.top, 54)
                    .padding(.leading, 96)
            }
            if shown {
                TimelineView(.periodic(from: .now, by: 10)) { context in
                    Text(context.date.formatted(date: .omitted, time: .shortened))
                        .font(.system(size: 28, weight: .medium)).monospacedDigit()
                        .foregroundStyle(palette.inkSecondary).shadow(color: palette.shadowColor, radius: 8, y: 2)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                .padding(.top, 48)
                .padding(.trailing, 96)
                .transition(.opacity)
            }
            if upNext, !controls, tab == nil, let next {
                UpNextCard(episode: next, seconds: upNextTiming.seconds(at: player.currentTime))
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                    .padding(.trailing, 96)
                    .padding(.bottom, 76)
                    .transition(.opacity)
            }
            controller
                .opacity(shown ? 1 : 0)
                .allowsHitTesting(shown)
                .disabled(!shown)
            if let notice {
                NoticeLine(notice: notice)
                    .id(notice.id)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomLeading)
                    .padding(.leading, 96)
                    .padding(.bottom, noticeBottom)
                    .transition(.opacity)
            }
            AssistantOverlay()
        }
        .animation(.easeOut(duration: MavioDuration.fast), value: shown)
        .animation(.easeOut(duration: MavioDuration.fast), value: tab)
        .animation(.easeOut(duration: MavioDuration.fast), value: notice?.id)
        .background(.black)
        .ignoresSafeArea()
        .preferredColorScheme(.dark)
        .environment(\.playerPalette, palette)
        .defaultFocus($focus, .picture)
        .onPlayPauseCommand(perform: playPause)
        .onExitCommand(perform: back)
        .task { await start(at: request.start) }
        .task { player.subtitleStyle = await SubtitleStyle.current(model.client) }
        .task { await checkAdmin() }
        .task(id: request.itemId) {
            extras = .none
            extras = await model.itemExtras(serverId: request.serverId, itemId: request.itemId)
        }
        .task(id: "\(request.itemId) \(admin) \(String(describing: details?.card.kind))") {
            let kind = details?.card.kind
            searching = false
            search =
                admin && (kind == .movie || kind == .episode || kind == .jav)
                ? SubtitleSearch(model: model, serverId: request.serverId, itemId: request.itemId) : nil
        }
        .task(id: "\(searching) \(search?.language ?? "-")") {
            guard searching, let search else { return }
            await search.load(fallback: searchLanguages.first ?? "en")
            await search.search()
        }
        .onAppear {
            bind()
            router.player = control
        }
        .onDisappear {
            commitTask?.cancel()
            if router.player === control { router.player = nil }
        }
        .task(id: session.map(ObjectIdentifier.init)) { await report() }
        .task(id: "\(pokes) \(controls) \(player.isPlaying) \(tab != nil) \(scrub != nil)") {
            guard controls, player.isPlaying, tab == nil, scrub == nil, failure == nil else { return }
            try? await Task.sleep(for: .seconds(MavioDuration.controlsHide))
            guard !Task.isCancelled else { return }
            controls = false
        }
        .task(id: notice?.id) {
            guard notice != nil else { return }
            try? await Task.sleep(for: .seconds(2.5))
            guard !Task.isCancelled else { return }
            notice = nil
        }
        .task(id: tab == .episodes) {
            if tab == .episodes { await loadSeries() }
        }
        .onChange(of: focus) { _, new in focusChanged(new) }
        // The subtitles' search closes with their tab.
        .onChange(of: tab) { _, tab in if tab != .subtitles { searching = false } }
        // Its countdown run out within the credits starts the next.
        .onChange(of: startsNext) { _, starts in if starts { playNext() } }
        .onChange(of: tabs) { _, tabs in
            // The panel's tab gone, as subtitles found to be none, leaves the tabs.
            if let tab, !tabs.contains(tab) { leaveTabs() }
        }
        .onChange(of: player.failure) { _, failure in
            guard let failure else { return }
            // AVPlayer refused a file the server let it play as it is:
            // AetherEngine plays it instead.
            if player.engine == .avPlayer, let info, !isHLS(info), !triedAether {
                triedAether = true
                Task { await load(info, start: player.currentTime, aether: true) }
            } else {
                self.failure = failure
            }
        }
        .onChange(of: player.ended) { _, ended in
            // The group moves on at the end.
            guard ended, follower?.group == nil else { return }
            if let next, autoplayNext, !upNextDismissed { play(next) } else { close() }
        }
        .fullScreenCover(isPresented: $together) {
            if let server = model.server(request.serverId) {
                SyncPlayView(server: server, watching: true) { router.play($0) }
            }
        }
    }

    // MARK: Keys

    /// Whether the controller shows: while poked, while focus is in its
    /// tabs, while seeking, and while there is an error.
    private var shown: Bool { controls || tab != nil || scrub != nil || failure != nil }

    private func poke() {
        controls = true
        pokes += 1
    }

    /// Select on the picture: lands a seek, starts the next episode its
    /// card offers, else pauses, showing the controller for as long as it
    /// is paused, and plays on, hiding it.
    private func select() {
        if scrub != nil {
            commit()
        } else if upNext, !controls {
            playNext()
        } else {
            playPause()
        }
    }

    private func playPause() {
        if scrub != nil { commit() }
        player.toggle()
        if player.isPlaying {
            controls = false
        } else {
            poke()
        }
    }

    /// The arrows on the picture: left and right seek, down shows the
    /// controller and then enters its tabs, up hides it.
    private func move(_ direction: MoveCommandDirection) {
        switch direction {
        case .left, .right:
            nudge(direction == .left ? -1 : 1)
        case .down:
            if scrub != nil {
                commit()
            } else if controls, let first = tabs.first {
                tab = first
                focus = .tab(first)
            }
            poke()
        case .up:
            if scrub != nil {
                commit()
                poke()
            } else if controls, player.isPlaying {
                controls = false
            } else {
                poke()
            }
        @unknown default:
            poke()
        }
    }

    /// Back: the assistant, a seek returning to where it began, the panel
    /// for its tab, the tabs, the card of the next episode, the
    /// controller, and then the player.
    private func back() {
        if assistant.open {
            assistant.close()
        } else if scrub != nil {
            cancelScrub()
        } else if case .tile = focus, let tab {
            focus = .tab(tab)
        } else if tab != nil {
            leaveTabs()
        } else if upNext, !controls {
            upNextDismissed = true
        } else if controls, failure == nil {
            controls = false
        } else {
            close()
        }
    }

    /// Focus moving: a tab taking it opens its panel, a season's pill
    /// chooses it, and focus lost while the tabs show returns to the tab.
    private func focusChanged(_ new: Focus?) {
        switch new {
        case .tab(let t)?:
            tab = t
            poke()
        case .tile(let id)?:
            if id.hasPrefix("season-") { season = String(id.dropFirst("season-".count)) }
            poke()
        case .picture?:
            break
        case nil:
            if let tab { focus = .tab(tab) }
        }
    }

    /// Leaves the tabs for the picture, the panel closing.
    private func leaveTabs() {
        tab = nil
        poke()
        // The picture takes focus once it is enabled again.
        Task { @MainActor in
            await Task.yield()
            focus = .picture
        }
    }

    // MARK: Seeking

    private struct Scrub: Equatable {
        var target: TimeInterval
        var origin: TimeInterval
        var step: TimeInterval
    }

    /// Seeks by 10 seconds, by 30 after three presses close together and by
    /// 60 after eight, landing a second after the last.
    private func nudge(_ direction: Double) {
        let duration = player.duration
        guard duration > 0, failure == nil else { return poke() }
        let now = Date()
        presses = now.timeIntervalSince(lastPress) < 0.7 ? presses + 1 : 1
        lastPress = now
        let step: TimeInterval = presses <= 3 ? 10 : presses <= 8 ? 30 : 60
        let from = scrub?.target ?? player.currentTime
        let target = min(max(from + direction * step, 0), max(duration - 1, 0))
        scrub = Scrub(target: target, origin: scrub?.origin ?? player.currentTime, step: step)
        commitTask?.cancel()
        commitTask = Task { @MainActor in
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            commit()
        }
        poke()
    }

    private func commit() {
        commitTask?.cancel()
        if let target = scrub?.target { Task { await player.seek(to: target) } }
        scrub = nil
        presses = 0
    }

    /// Back while seeking: it stays where it began.
    private func cancelScrub() {
        commitTask?.cancel()
        scrub = nil
        presses = 0
        poke()
    }

    // MARK: The next episode

    /// When the card of the next episode shows and starts the next: from
    /// the credits, else 25 seconds before the end, as the web UI's.
    private var upNextTiming: UpNext { UpNext(duration: player.duration, credits: extras.credits) }

    /// Whether the card of the next episode shows, unless dismissed.
    private var upNext: Bool {
        guard next != nil, autoplayNext, !upNextDismissed, scrub == nil, !grouped, failure == nil else {
            return false
        }
        return upNextTiming.shows(at: player.currentTime)
    }

    /// Whether the card's countdown ran out within the credits.
    private var startsNext: Bool { upNext && upNextTiming.starts(at: player.currentTime) }

    private func checkAdmin() async {
        guard let server = model.server(request.serverId) else { return }
        admin = await model.administers(server) ?? false
    }

    /// Loads the series' seasons and episodes for the episodes' tab.
    private func loadSeries() async {
        guard seriesDetails == nil, let id = details?.series?.itemId,
            let loaded = try? await model.client.details(serverId: request.serverId, itemId: id)
        else { return }
        seriesDetails = loaded
    }

    // MARK: Controller

    private var hasSubtitles: Bool { !(info?.subtitles.isEmpty ?? true) }
    /// Whether the player follows a group.
    private var grouped: Bool { follower?.group != nil }
    /// Whether there is something to play next: the group's next entry, or
    /// the next episode.
    private var hasNext: Bool { next != nil || grouped && follower?.hasNext == true }
    private var currentQuality: PlaybackQuality { qualityPick ?? quality }

    /// The tabs that apply, in their order.
    private var tabs: [PlayerTab] {
        var tabs: [PlayerTab] = [.info]
        if details?.series != nil { tabs.append(.episodes) }
        if (source?.chapters.count ?? 0) > 1 { tabs.append(.chapters) }
        if hasSubtitles || search != nil { tabs.append(.subtitles) }
        if !(source?.audio.isEmpty ?? true) { tabs.append(.audio) }
        tabs.append(.quality)
        if !grouped { tabs.append(.speed) }
        if !groups(.more).isEmpty { tabs.append(.more) }
        return tabs
    }

    /// Plays the next episode, or in a group the group's next entry or the
    /// next episode in the group.
    private func playNext() {
        if let follower, follower.group != nil {
            follower.next(next.map { [$0.card.itemId] } ?? [])
        } else if let next {
            play(next)
        }
    }

    /// Follows the group as the player loads an item.
    private func follow() {
        follower?.stop()
        let follower = GroupFollower(
            model: model, player: player, serverId: request.serverId, itemId: request.itemId,
            onStop: { close() })
        follower.start()
        self.follower = follower
    }

    private func tell(_ icon: String, _ text: String) {
        notice = Notice(icon: icon, text: text)
    }

    private var controller: some View {
        let palette = palette
        return ZStack(alignment: .bottom) {
            LinearGradient(
                stops: [
                    .init(color: .clear, location: tab == nil ? 0.5 : 0.2),
                    .init(color: palette.scrimMid, location: tab == nil ? 0.8 : 0.6),
                    .init(color: palette.scrimBottom, location: 1),
                ],
                startPoint: .top, endPoint: .bottom)
            if let failure {
                StatusView(
                    icon: "error", title: MavioStrings.stateError, message: failure,
                    action: (MavioStrings.actionRetry, { Task { await start(at: player.currentTime) } })
                )
                .frame(maxHeight: .infinity)
            }
            VStack(alignment: .leading, spacing: 0) {
                if let tab {
                    panel(tab)
                        .padding(.bottom, MavioSpacing.s20)
                        .transition(.opacity)
                } else {
                    bar
                }
                tabRow
                    .padding(.top, MavioSpacing.s16)
                    .padding(.leading, -MavioSpacing.s20)
            }
            .onGeometryChange(for: CGFloat.self) {
                $0.frame(in: .global).minY
            } action: {
                controlsTop = $0
            }
            .padding(.horizontal, 96)
            .padding(.bottom, 38)
        }
    }

    /// The title and badges, the time, and the timeline.
    private var bar: some View {
        let palette = palette
        return VStack(alignment: .leading, spacing: 0) {
            if let scrub, player.trickplay != nil {
                Filmstrip(player: player, target: scrub.target, step: scrub.step, duration: player.duration)
                    .padding(.bottom, MavioSpacing.s24)
            }
            HStack(alignment: .bottom, spacing: MavioSpacing.s32) {
                VStack(alignment: .leading, spacing: MavioSpacing.s4) {
                    Text(heading.title).font(.system(size: 40, weight: .bold)).foregroundStyle(palette.inkPrimary)
                        .shadow(color: palette.shadowColor, radius: 8, y: 2)
                        .lineLimit(1)
                    HStack(spacing: MavioSpacing.s12) {
                        if let subtitle = heading.subtitle {
                            Text(subtitle).type(MavioTypography.tv.headline).foregroundStyle(palette.inkSecondary)
                                .shadow(color: palette.shadowColor, radius: 8, y: 2)
                                .lineLimit(1)
                        }
                        ForEach(badges, id: \.self) { badge in
                            Text(badge).type(MavioTypography.tv.caption).fontWeight(.semibold)
                                .foregroundStyle(palette.inkSecondary)
                                .padding(.horizontal, MavioSpacing.s8)
                                .padding(.vertical, 2)
                                .background(palette.badgeFill, in: RoundedRectangle(cornerRadius: 6))
                                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(palette.badgeBorder))
                        }
                    }
                }
                Spacer(minLength: 0)
                VStack(alignment: .trailing, spacing: MavioSpacing.s4) {
                    let at = scrub?.target ?? player.currentTime
                    (Text(clock(at)).fontWeight(.semibold).foregroundStyle(palette.inkPrimary)
                        + Text(" / " + clock(player.duration)).foregroundStyle(palette.inkMuted))
                        .font(.system(size: 28)).monospacedDigit()
                        .shadow(color: palette.shadowColor, radius: 8, y: 2)
                    if let endsAt {
                        Text(MavioStrings.itemEndsAt(time: endsAt)).type(MavioTypography.tv.callout).monospacedDigit()
                            .foregroundStyle(palette.inkMuted)
                            .shadow(color: palette.shadowColor, radius: 8, y: 2)
                    }
                }
            }
            Timeline(
                position: player.currentTime, duration: player.duration, target: scrub?.target,
                chapters: source?.chapters.map(\.start) ?? [],
                label: scrub != nil && player.trickplay == nil ? scrub.map { clock($0.target) } : nil)
        }
    }

    /// The row of tabs: left and right move among them, up enters the
    /// panel, down leaves them; while focus is in the panel only its tab
    /// takes focus, so that down returns to it.
    private var tabRow: some View {
        let inPanel = if case .tile = focus { true } else { false }
        return HStack(spacing: MavioSpacing.s8) {
            ForEach(tabs, id: \.self) { t in
                Button {
                    enterPanel(t)
                } label: {
                    Text(t.label)
                }
                .buttonStyle(PlayerTabStyle(selected: t == tab))
                .focused($focus, equals: .tab(t))
                .disabled(inPanel && t != tab)
                .onMoveCommand { direction in
                    if direction == .down { leaveTabs() } else if direction == .up { poke() }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .focusSection()
    }

    /// Moves focus into a tab's panel, on its current choice, else its first.
    private func enterPanel(_ t: PlayerTab) {
        tab = t
        if let id = defaultTile(t) { focus = .tile(id) }
    }

    private func defaultTile(_ t: PlayerTab) -> String? {
        let items = groups(t).flatMap(\.rows).flatMap(\.items)
        return (items.first { $0.current } ?? items.first { $0.focusable })?.id
    }

    private var heading: (title: String, subtitle: String?) {
        guard let details, details.card.kind == .episode else { return (title, nil) }
        let number = details.episodeNumber.map {
            MavioStrings.itemEpisodeNumber(season: String(details.seasonNumber ?? 0), episode: String($0))
        }
        let name = details.series == nil ? nil : details.title
        let subtitle = [number, name].compactMap(\.self).joined(separator: " · ")
        return (details.series?.name ?? title, subtitle.isEmpty ? nil : subtitle)
    }

    private var badges: [String] {
        [source?.resolution, source?.range, source?.surround].compactMap(\.self)
    }

    private var endsAt: String? {
        let duration = player.duration
        guard duration > 0 else { return nil }
        let left = max(duration - (scrub?.target ?? player.currentTime), 0) / Double(max(player.rate, 0.1))
        return Date.now.addingTimeInterval(left).formatted(date: .omitted, time: .shortened)
    }

    /// How far above the screen's bottom the subtitles keep, over the
    /// controls while they show.
    private var subtitleLift: CGFloat {
        guard shown, let controlsTop else { return 0 }
        return max(screenBottom - controlsTop + MavioSpacing.s16, 0)
    }

    /// Where the notice sits: over the controls while they show.
    private var noticeBottom: CGFloat {
        guard shown, let controlsTop else { return 54 }
        return max(screenBottom - controlsTop + MavioSpacing.s20, 54)
    }

    private func chip(_ text: String) -> some View {
        let palette = palette
        return Label {
            Text(text).lineLimit(1)
        } icon: {
            Icon("users", fill: true, size: 24).foregroundStyle(palette.inkSecondary)
        }
        .type(MavioTypography.tv.callout).fontWeight(.medium)
        .foregroundStyle(palette.inkPrimary)
        .padding(.horizontal, MavioSpacing.s20)
        .frame(height: 52)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
    }

    // MARK: Panels

    /// A tab's panel: its groups of rows of tiles, in glass above the tabs.
    private func panel(_ t: PlayerTab) -> some View {
        let groups = groups(t)
        let rows = groups.flatMap(\.rows)
        let focused: String? = if case .tile(let id) = focus { id } else { nil }
        return PanelView(
            groups: groups, focused: focused, firstRow: rows.first?.id, lastRow: rows.last?.id
        ) { item in
            tileView(item)
        }
        .focusSection()
        .defaultFocus($focus, defaultTile(t).map(Focus.tile) ?? .tab(t))
    }

    @ViewBuilder private func tileView(_ item: PanelItem) -> some View {
        switch item.kind {
        case .text(let text):
            Text(text).type(MavioTypography.tv.title3).monospacedDigit().foregroundStyle(palette.inkPrimary)
                .frame(minWidth: 112, minHeight: 64)
        case .tile(let tile) where tile.wide:
            Button {
                tile.action()
                poke()
            } label: {
                HStack(spacing: MavioSpacing.s16) {
                    if let icon = tile.icon { Icon(icon, size: 24) }
                    VStack(alignment: .leading, spacing: 2) {
                        Text(tile.name).type(MavioTypography.tv.headline).fontWeight(.medium).lineLimit(2)
                        if let detail = tile.detail, !detail.isEmpty {
                            Text(detail).type(MavioTypography.tv.footnote).opacity(0.6).lineLimit(1)
                        }
                        if let note = tile.note {
                            Text(note).type(MavioTypography.tv.footnote).opacity(0.6).lineLimit(2)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if let trailing = tile.trailing {
                        Text(trailing).type(MavioTypography.tv.callout).fontWeight(.semibold)
                    }
                }
            }
            .buttonStyle(TileStyle(checked: false, compact: false, wide: true))
            .containerRelativeFrame(.horizontal) { width, _ in width - 2 * MavioSpacing.s16 }
            .focused($focus, equals: .tile(item.id))
            .accessibilityLabel(
                [tile.name, tile.detail, tile.note, tile.trailing].compactMap(\.self).joined(separator: ", "))
        case .tile(let tile):
            Button {
                tile.action()
                poke()
            } label: {
                HStack(spacing: MavioSpacing.s12) {
                    if tile.checked == true { Icon("check", size: 24) }
                    if let icon = tile.icon { Icon(icon, size: 24) }
                    if !tile.name.isEmpty {
                        VStack(alignment: .leading, spacing: 0) {
                            Text(tile.name).type(MavioTypography.tv.headline)
                                .fontWeight(tile.checked == true ? .bold : .medium)
                            if let detail = tile.detail, !detail.isEmpty {
                                Text(detail).type(MavioTypography.tv.footnote).opacity(0.6)
                            }
                        }
                        .lineLimit(1)
                    }
                }
            }
            .buttonStyle(TileStyle(checked: tile.checked == true, compact: tile.compact))
            .focused($focus, equals: .tile(item.id))
            .accessibilityLabel(tile.accessibility ?? tile.name)
        case .card(let card):
            Button {
                card.action()
                poke()
            } label: {
                PanelCard(card: card, player: player)
            }
            .buttonStyle(CardButtonStyle(wide: true))
            .focused($focus, equals: .tile(item.id))
        }
    }

    /// The groups of a tab's panel.
    private func groups(_ t: PlayerTab) -> [PanelGroup] {
        switch t {
        case .info: infoGroups
        case .episodes: episodeGroups
        case .chapters: chapterGroups
        case .subtitles: subtitleGroups
        case .audio: audioGroups
        case .quality:
            [
                PanelGroup(
                    id: "quality",
                    rows: [
                        PanelRow(
                            id: "quality",
                            items: PlaybackQuality.allCases.map { q in
                                .tile(
                                    "q-\(q.rawValue)", q.label, checked: q == currentQuality,
                                    compact: false
                                ) {
                                    guard q != currentQuality else { return }
                                    qualityPick = q
                                    restart()
                                    tell("quality", "\(MavioStrings.playerQuality) · \(q.label)")
                                }
                            })
                    ])
            ]
        case .speed:
            [
                PanelGroup(
                    id: "speed",
                    rows: [
                        PanelRow(
                            id: "speed",
                            items: Self.speeds.map { r in
                                .tile(
                                    "speed-\(r)", rateLabel(r), detail: r == 1 ? MavioStrings.playerSpeedNormal : nil,
                                    checked: abs(player.rate - r) < 0.01
                                ) {
                                    player.setRate(r)
                                    tell("speed", "\(MavioStrings.playerSpeed) \(rateLabel(r))")
                                }
                            })
                    ])
            ]
        case .more: moreGroups
        }
    }

    private var infoGroups: [PanelGroup] {
        guard let details else { return [] }
        var tiles: [PanelItem] = [
            .tile("details", MavioStrings.itemDetails, icon: "info") { openDetails() }
        ]
        if let group = follower?.group {
            tiles.append(.tile("group", groupChip(group), icon: "users") { together = true })
        }
        return [
            PanelGroup(
                id: "info",
                header: AnyView(InfoHeader(details: details, facts: admin ? facts : [])),
                rows: [PanelRow(id: "info", items: tiles)])
        ]
    }

    /// How the item plays and its source, for administrators.
    private var facts: [(String, String)] {
        guard let info else { return [] }
        var facts = [(MavioStrings.playerMethod, method(info.kind))]
        if let source {
            facts.append(
                (
                    MavioStrings.playerSource,
                    [source.name, source.container?.uppercased()].compactMap(\.self).filter { !$0.isEmpty }
                        .joined(separator: " · ")
                ))
        }
        return facts
    }

    private func method(_ kind: PlayKind) -> String {
        switch kind {
        case .directPlay: MavioStrings.playerDirectPlay
        case .directStream: MavioStrings.playerDirectStream
        case .transcode: MavioStrings.playerTranscode
        }
    }

    private var episodeGroups: [PanelGroup] {
        guard let details else { return [] }
        let seasons = seriesDetails?.children ?? []
        let current = season ?? details.episodes.first { $0.card.itemId == request.itemId }?.seasonId
        let episodes =
            seriesDetails.map { s in s.episodes.filter { $0.seasonId == current } } ?? details.episodes
        var rows: [PanelRow] = []
        if seasons.count > 1 {
            rows.append(
                PanelRow(
                    id: "seasons",
                    items: seasons.map { s in
                        .tile("season-\(s.itemId)", s.title, checked: s.itemId == current) {
                            season = s.itemId
                        }
                    }))
        }
        rows.append(
            PanelRow(
                id: "episodes",
                items: episodes.map { e in
                    let playing = e.card.itemId == request.itemId
                    return PanelItem(
                        id: "ep-\(e.card.itemId)",
                        kind: .card(
                            PanelCardModel(
                                title: [e.number.map { "\($0). " }, e.card.title].compactMap(\.self).joined(),
                                detail: e.card.runtime.map(runtimeText),
                                art: .url(e.card.thumb?.url ?? e.card.backdrop?.url),
                                progress: playing ? nil : e.card.played ? 1 : e.card.progress.map(Double.init),
                                badge: playing ? MavioStrings.playerPlaying : nil, current: playing
                            ) {
                                if !playing { play(e) }
                            }))
                }))
        return [PanelGroup(id: "episodes", rows: rows)]
    }

    private var chapterGroups: [PanelGroup] {
        let chapters = source?.chapters ?? []
        let now = player.currentTime + 0.5
        let current = chapters.lastIndex { $0.start <= now }
        return [
            PanelGroup(
                id: "chapters",
                rows: [
                    PanelRow(
                        id: "chapters",
                        items: chapters.enumerated().map { i, c in
                            let name = c.name.flatMap { $0.isEmpty ? nil : $0 } ?? clock(c.start)
                            // The chapter's image, else the trickplay thumbnail.
                            let image = extras.chapterImage(
                                source: info?.mediaSourceId ?? source?.mediaSourceId, index: i,
                                width: Int(PanelCard.width) * 2)
                            return PanelItem(
                                id: "ch-\(i)",
                                kind: .card(
                                    PanelCardModel(
                                        title: name, detail: clock(c.start),
                                        art: image.map { PanelCardModel.Art.url($0) } ?? .thumbnail(c.start),
                                        progress: nil, badge: nil, current: i == current
                                    ) {
                                        Task { await player.seek(to: c.start) }
                                        tell("seekForward", name)
                                    }))
                        })
                ])
        ]
    }

    private var subtitleGroups: [PanelGroup] {
        if searching, let search { return searchGroups(search) }
        let chosen = info?.subtitleStreamIndex ?? -1
        var tracks: [PanelItem] = [
            .tile("sub--1", MavioStrings.playerSubtitlesOff, checked: chosen < 0, compact: false) {
                guard chosen >= 0 else { return }
                subtitle = -1
                restart()
                tell("subtitles", "\(MavioStrings.playerSubtitles) · \(MavioStrings.playerSubtitlesOff)")
            }
        ]
        for track in info?.subtitles ?? [] {
            let name = trackName(language: track.language, title: track.title, index: track.streamIndex)
            tracks.append(
                .tile(
                    "sub-\(track.streamIndex)", name,
                    detail: track.detail,
                    checked: track.streamIndex == chosen, compact: false
                ) {
                    guard track.streamIndex != chosen else { return }
                    subtitle = track.streamIndex
                    restart()
                    tell("subtitles", "\(MavioStrings.playerSubtitles) · \(name)")
                })
        }
        if search != nil {
            tracks.append(
                .tile("sub-find", MavioStrings.playerFindSubtitles, icon: "search") {
                    searching = true
                    moveFocus(to: "search-back")
                })
        }
        var groups = [PanelGroup(id: "subtitles", rows: [PanelRow(id: "subtitles", items: tracks)])]
        if let info { groups += secondaryGroups(info, primary: chosen) }
        if chosen >= 0, player.canOffset {
            let offset = player.subtitleOffset
            var row: [PanelItem] = [
                .tile("offset-earlier", MavioStrings.playerOffsetEarlier) { offsetSubtitles(by: -0.1) },
                PanelItem(id: "offset-value", kind: .text(offsetLabel(offset))),
                .tile("offset-later", MavioStrings.playerOffsetLater) { offsetSubtitles(by: 0.1) },
            ]
            if offset != 0 {
                row.append(.tile("offset-reset", MavioStrings.playerOffsetReset) { offsetSubtitles(by: -offset) })
            }
            groups.append(
                PanelGroup(
                    id: "offset", title: MavioStrings.playerSubtitleOffset, rows: [PanelRow(id: "offset", items: row)])
            )
        }
        groups += styleGroups(chosen: info?.subtitles.first { $0.streamIndex == chosen })
        return groups
    }

    /// The secondary subtitle's choices (docs/clients.md §6.5): none or a
    /// text subtitle other than the one at primary, picked without starting
    /// again; a note while that one is bilingual itself.
    private func secondaryGroups(_ info: PlaybackInfo, primary: Int32) -> [PanelGroup] {
        let tracks = SecondarySubtitles.tracks(info, primary: primary)
        guard !tracks.isEmpty else { return [] }
        let shown = secondary ?? -1
        var items: [PanelItem] = []
        if SecondarySubtitles.bilingual(info, primary: primary) {
            items.append(PanelItem(id: "secondary-note", kind: .text(MavioStrings.playerSecondaryBilingual)))
        }
        items.append(
            .tile("secondary-none", MavioStrings.playerSecondaryNone, checked: shown < 0) { pickSecondary(-1) })
        for track in tracks {
            let name = trackName(language: track.language, title: track.title, index: track.streamIndex)
            items.append(
                .tile(
                    "secondary-\(track.streamIndex)", name, detail: track.detail,
                    checked: track.streamIndex == shown, compact: false
                ) {
                    pickSecondary(track.streamIndex)
                    tell("subtitles", "\(MavioStrings.playerSecondarySubtitle) · \(name)")
                })
        }
        return [
            PanelGroup(
                id: "secondary", title: MavioStrings.playerSecondarySubtitle,
                rows: [PanelRow(id: "secondary", items: items)])
        ]
    }

    /// Shows the secondary subtitle at index, -1 for none, as the server hears.
    private func pickSecondary(_ index: Int32) {
        guard let info, index != secondary else { return }
        secondary = index
        let session = session
        Task {
            try? await session?.selectSecondarySubtitle(streamIndex: index)
            let lines = await SecondarySubtitles.lines(info, index: index)
            if secondary == index { player.secondary = lines }
        }
    }

    /// The subtitle style's quick choices (docs/clients.md §6.3.36): its
    /// size a step smaller or larger and an ASS track's override, each
    /// saved where the style is kept.
    private func styleGroups(chosen: SubtitleTrack?) -> [PanelGroup] {
        let style = player.subtitleStyle
        var groups = [
            PanelGroup(
                id: "style-size", title: MavioStrings.subtitleStyleSize,
                rows: [
                    PanelRow(
                        id: "style-size",
                        items: [
                            .tile("style-smaller", MavioStrings.subtitleStyleSmaller) {
                                restyle(\.size, style.stepped(-1))
                            },
                            PanelItem(id: "style-size-value", kind: .text("\(Int((style.size * 100).rounded()))%")),
                            .tile("style-larger", MavioStrings.subtitleStyleLarger) {
                                restyle(\.size, style.stepped(1))
                            },
                        ])
                ])
        ]
        if let format = chosen?.format.lowercased(), format == "ass" || format == "ssa" {
            groups.append(
                PanelGroup(
                    id: "style-ass", title: MavioStrings.subtitleStyleAssOverride,
                    rows: [
                        PanelRow(
                            id: "style-ass",
                            items: SubtitleStyle.ASSOverride.all.map { override in
                                .tile(
                                    "style-ass-\(override.rawValue)", override.label,
                                    checked: style.assOverride == override
                                ) {
                                    restyle(\.assOverride, override)
                                }
                            })
                    ]))
        }
        return groups
    }

    /// Changes a part of the subtitle style, drawn at once and saved where it is kept.
    private func restyle<V>(_ key: WritableKeyPath<SubtitleStyle, V>, _ value: V) {
        player.subtitleStyle[keyPath: key] = value
        let style = player.subtitleStyle
        Task { try? await style.save(model.client) }
    }

    /// The languages the search offers besides the profile's: the
    /// device's, English and the audio's.
    private var searchLanguages: [String] {
        SubtitleSearch.languages((source?.audio ?? []).map(\.language))
    }

    /// The providers' subtitles of the item, as the web player's: back to
    /// the tracks, the languages to search in, and what was found, best
    /// first, each downloaded when selected, then played.
    private func searchGroups(_ search: SubtitleSearch) -> [PanelGroup] {
        var languages: [PanelItem] = [
            .tile("search-back", MavioStrings.playerSubtitles, icon: "back") {
                searching = false
                moveFocus(to: defaultTile(.subtitles))
            }
        ]
        if !search.missing.isEmpty {
            languages.append(
                .tile("search-wanted", MavioStrings.itemsubsWantedLanguages, checked: search.language == "") {
                    search.language = ""
                })
        }
        for l in searchLanguages {
            languages.append(
                .tile("search-\(l)", languageName(l) ?? l, checked: search.language == l, compact: false) {
                    search.language = l
                })
        }
        var lines: [(String, Bool)] = search.failedProviders.map {
            (MavioStrings.itemsubsProviderFailed(provider: $0), true)
        }
        if let failure = search.failure { lines.append((failure, true)) }
        if search.busy {
            lines.append((MavioStrings.itemsubsSearching, false))
        } else if search.results?.isEmpty == true, search.failure == nil {
            lines.append((MavioStrings.itemsubsNoResults, false))
        }
        var rows = [PanelRow(id: "search-languages", items: languages)]
        for r in search.results ?? [] {
            let state = search.download(of: r)
            var notes: [String] = []
            if !r.notMatched.isEmpty {
                notes.append(MavioStrings.itemsubsNotMatched(fields: r.notMatched.joined(separator: ", ")))
            }
            if r.blocklisted { notes.append(MavioStrings.itemsubsBlocklisted) }
            if case .failed(let reason) = state { notes.append(reason) }
            let trailing =
                switch state {
                case .busy: "…"
                case .done: MavioStrings.itemsubsDownloaded
                default: MavioStrings.itemsubsDownload
                }
            let key = SubtitleSearch.key(r)
            rows.append(
                PanelRow(
                    id: "res-\(key)",
                    items: [
                        PanelItem(
                            id: "res-\(key)",
                            kind: .tile(
                                TileModel(
                                    name: SubtitleSearch.name(r), detail: SubtitleSearch.detail(r),
                                    icon: state == .done ? "check" : "downloads", checked: nil, compact: false,
                                    accessibility: nil, wide: true,
                                    note: notes.isEmpty ? nil : notes.joined(separator: " · "), trailing: trailing
                                ) {
                                    Task {
                                        if let path = await search.download(r) { downloaded(path) }
                                    }
                                }))
                    ]))
        }
        return [
            PanelGroup(
                id: "search",
                header: lines.isEmpty
                    ? nil
                    : AnyView(
                        VStack(alignment: .leading, spacing: MavioSpacing.s8) {
                            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                                Text(line.0).type(MavioTypography.tv.callout)
                                    .foregroundStyle(line.1 ? theme.colors.danger : palette.inkMuted)
                            }
                        }),
                rows: rows)
        ]
    }

    /// A subtitle downloaded from the search plays once the item's streams
    /// have it: playback starts again with it where it is.
    private func downloaded(_ path: String) {
        Task {
            let fresh = await model.itemExtras(serverId: request.serverId, itemId: request.itemId)
            extras = fresh
            searching = false
            guard let index = fresh.subtitleStream(source: info?.mediaSourceId, path: path) else { return }
            subtitle = index
            restart()
            tell("subtitles", MavioStrings.itemsubsDownloaded)
        }
    }

    /// Moves focus onto a tile of the panel once it shows.
    private func moveFocus(to id: String?) {
        Task { @MainActor in
            await Task.yield()
            if let id { focus = .tile(id) } else if let tab { focus = .tab(tab) }
        }
    }

    private func offsetSubtitles(by seconds: TimeInterval) {
        player.subtitleOffset = ((player.subtitleOffset + seconds) * 10).rounded() / 10
        tell("subtitles", "\(MavioStrings.playerSubtitleOffset) \(offsetLabel(player.subtitleOffset))")
    }

    private var audioGroups: [PanelGroup] {
        let chosen = info?.audioStreamIndex
        let tracks: [PanelItem] = (source?.audio ?? []).map { stream in
            let name = trackName(language: stream.language, title: stream.title, index: stream.index)
            return .tile(
                "audio-\(stream.index)", name, detail: stream.codec.uppercased(), checked: stream.index == chosen,
                compact: false
            ) {
                guard stream.index != chosen else { return }
                audio = stream.index
                restart()
                tell("audio", "\(MavioStrings.playerAudio) · \(name)")
            }
        }
        return [PanelGroup(id: "audio", rows: [PanelRow(id: "audio", items: tracks)])]
    }

    private var moreGroups: [PanelGroup] {
        var groups: [PanelGroup] = []
        var playback: [PanelItem] = []
        if hasNext {
            playback.append(.tile("next", MavioStrings.playerNextEpisode, icon: "next") { playNext() })
        }
        if details?.card.kind == .episode {
            playback.append(
                .tile(
                    "autoplay", MavioStrings.settingsAutoplayNext,
                    detail: autoplayNext ? MavioStrings.playerOn : MavioStrings.playerOff, checked: autoplayNext
                ) {
                    autoplayNext.toggle()
                })
        }
        if !playback.isEmpty {
            groups.append(
                PanelGroup(
                    id: "playback", title: MavioStrings.playerPlayback,
                    rows: [PanelRow(id: "playback", items: playback)]))
        }
        var display: [PanelItem] = []
        if player.canPictureInPicture {
            display.append(
                .tile("pip", MavioStrings.playerPictureInPicture, icon: "pictureInPicture") {
                    player.togglePictureInPicture()
                })
        }
        if assistant.server != nil {
            display.append(
                .tile("assistant", MavioStrings.assistantTitle, icon: "microphone") {
                    leaveTabs()
                    if assistant.listening || VoiceSession.microphoneAvailable {
                        assistant.tap()
                    } else {
                        router.dictating = true
                    }
                })
        }
        if !display.isEmpty {
            groups.append(
                PanelGroup(
                    id: "display", title: MavioStrings.playerDisplay, rows: [PanelRow(id: "display", items: display)]))
        }
        if let group = follower?.group {
            groups.append(
                PanelGroup(
                    id: "group", title: MavioStrings.syncplayTitle,
                    rows: [
                        PanelRow(
                            id: "group",
                            items: [.tile("group-more", groupChip(group), icon: "users") { together = true }])
                    ]))
        }
        return groups
    }

    /// Opens the item's details in the player's place.
    private func openDetails() {
        let route = Route.item(serverId: request.serverId, itemId: request.itemId)
        close()
        if router.paths[router.tab]?.last != route { router.paths[router.tab, default: []].append(route) }
    }

    // MARK: Playback

    private func isHLS(_ info: PlaybackInfo) -> Bool {
        info.url.range(of: #"\.m3u8(\?|$)"#, options: .regularExpression) != nil
    }

    /// Starts the playback on the server, at position, with the selected
    /// streams; a playback already going stops first.
    private func start(at position: TimeInterval?) async {
        failure = nil
        follow()
        if let old = session {
            session = nil
            try? await old.stop(position: player.currentTime)
        }
        if source == nil,
            let details = try? await model.client.details(serverId: request.serverId, itemId: request.itemId)
        {
            self.details = details
            title = details.title
            if details.card.kind == .episode {
                next = details.next
                let number = details.episodeNumber.map {
                    MavioStrings.itemEpisodeShort(season: String(details.seasonNumber ?? 0), episode: String($0))
                }
                series = [details.series?.name, number].compactMap(\.self).joined(separator: " · ")
            }
            sources = details.sources.filter { $0.serverId == request.serverId && $0.itemId == request.itemId }
            source = sources.first { $0.mediaSourceId == request.mediaSourceId } ?? sources.first
            artwork = (details.card.thumb ?? details.card.poster).flatMap { URL(string: $0.url) }
            player.trickplay = TrickplaySheets.choose(
                details.trickplay.map {
                    TrickplaySheets(
                        width: Int($0.width), height: Int($0.height), columns: Int($0.columns),
                        rows: Int($0.rows), count: Int($0.count), interval: $0.interval, url: $0.url)
                }, wide: Filmstrip.wide)
            player.nowPlaying.next = next.map { _ in { playNext() } }
        }
        let local = model.server(request.serverId).map { isLocalAddress(address: $0.address) } ?? false
        let startPosition = position ?? details?.position.flatMap { $0 > 0 ? $0 : nil }
        do {
            let session = try await model.client.play(
                serverId: request.serverId, itemId: request.itemId,
                capabilities: DeviceProfile.capabilities(airPlay: false),
                options: PlaybackOptions(
                    mediaSourceId: source?.mediaSourceId, audioStreamIndex: audio, subtitleStreamIndex: subtitle,
                    maxBitrate: currentQuality.bitrate(local: local), startPosition: startPosition, download: false,
                    secondarySubtitleStreamIndex: secondary))
            let info = session.info()
            self.session = session
            self.info = info
            let shown = info.secondarySubtitleStreamIndex ?? -1
            secondary = shown
            if let match = sources.first(where: { $0.mediaSourceId == info.mediaSourceId }) { source = match }
            player.secondary = nil
            await load(info, start: info.startPosition ?? startPosition ?? 0, aether: false)
            let lines = await SecondarySubtitles.lines(info, index: shown)
            if secondary == shown, self.session === session { player.secondary = lines }
            player.nowPlaying.show(NowPlaying.Item(title: title, subtitle: series, artwork: artwork))
        } catch is CancellationError {
        } catch {
            failure = error.shownReason
        }
    }

    /// Plays what the server returned on the engine that suits it.
    private func load(_ info: PlaybackInfo, start: TimeInterval, aether: Bool) async {
        guard let url = URL(string: info.url) else { return }
        let hls = isHLS(info)
        let audioStreams = source?.audio ?? []
        let defaultAudio = (audioStreams.first(where: \.default) ?? audioStreams.first)?.index
        let selectedAudio = info.audioStreamIndex
        let sub = info.subtitleStreamIndex ?? -1
        let track = info.subtitles.first { $0.streamIndex == sub }
        let engine =
            aether
            ? PlayerEngine.aether
            : PlayerEngine.choose(
                hls: hls, subtitleFile: track?.url != nil, container: source?.container,
                audioCodec: audioStreams.first { $0.index == selectedAudio ?? defaultAudio ?? -1 }?.codec,
                selectsTracks: sub >= 0 || (selectedAudio != nil && selectedAudio != defaultAudio),
                avPlayerContainers: DeviceProfile.avPlayerContainers,
                avPlayerAudioCodecs: DeviceProfile.avPlayerAudioCodecs)
        let onAether = engine == .aether
        await player.load(
            Media(
                url: url,
                engine: engine,
                start: start,
                audioStream: onAether ? selectedAudio.map(Int.init) : nil,
                subtitleStream: onAether && sub >= 0 && track?.url == nil ? Int(sub) : nil,
                subtitleFile: onAether
                    ? track?.url.flatMap(URL.init(string:)).map {
                        ExternalSubtitle(url: $0, language: track?.language, title: track?.title)
                    } : nil,
                subtitleRendition: hls && sub >= 0 && track?.url == nil ? (track?.language ?? "und") : nil
            ))
    }

    /// Reports the position while the playback lasts; the core sends it
    /// every ten seconds and on pause and seek.
    private func report() async {
        guard let session else { return }
        while !Task.isCancelled {
            try? await session.update(position: player.currentTime, paused: !player.isPlaying)
            try? await Task.sleep(for: .seconds(1))
        }
    }

    /// Lets the assistant control the player (docs/assistant.md §5.2).
    private func bind() {
        control.playing = {
            Assistant.playing(
                itemId: request.itemId, position: player.currentTime, paused: !player.isPlaying,
                speed: Double(player.rate), audio: info?.audioStreamIndex, subtitle: info?.subtitleStreamIndex)
        }
        control.control = { command, value in
            switch command {
            case .pause: player.pause()
            case .resume: player.play()
            case .stop: close()
            case .seek: Task { await player.seek(to: value) }
            case .seekBy: Task { await player.skip(by: value) }
            case .speed:
                guard value > 0, !grouped else { return false }
                player.setRate(Float(value))
            case .next:
                guard hasNext else { return false }
                playNext()
            // The player fills the screen already.
            case .fullscreen: break
            default: return false
            }
            poke()
            return true
        }
        control.streams = { audio, subtitle in
            guard info != nil else { return false }
            if let audio { self.audio = audio }
            if let subtitle { self.subtitle = subtitle }
            restart()
            return true
        }
        control.close = { close() }
        control.assistantServerId = request.serverId
    }

    private func restart() {
        let position = player.currentTime
        let playing = player.isPlaying
        triedAether = false
        Task {
            await start(at: position)
            // A paused video stays paused across a change of track.
            if !playing { player.pause() }
        }
    }

    /// Plays the episode after this one in the player's place.
    private func play(_ episode: Episode) {
        let position = player.ended ? nil : player.currentTime
        if let old = session {
            session = nil
            let serverId = request.serverId
            Task {
                try? await old.stop(position: position)
                model.bump(serverId)
            }
        }
        request = PlayRequest(serverId: request.serverId, itemId: episode.card.itemId, title: episode.card.title)
        title = episode.card.title
        (info, details, source, sources, audio, subtitle, next, series) = (nil, nil, nil, [], nil, nil, nil, nil)
        secondary = nil
        player.secondary = nil
        (failure, triedAether, tab, scrub, upNextDismissed, season) = (nil, false, nil, nil, false, nil)
        (extras, searching) = (.none, false)
        player.trickplay = nil
        commitTask?.cancel()
        focus = .picture
        Task { await start(at: episode.position) }
    }

    private func close() {
        guard !closing else { return }
        closing = true
        commitTask?.cancel()
        follower?.stop()
        let position = player.ended ? nil : player.currentTime
        player.stop()
        let session = session
        let serverId = request.serverId
        Task {
            try? await session?.stop(position: position)
            model.bump(serverId)
        }
        dismiss()
    }
}

// MARK: Tabs and panels

/// A tab of the player's controller (docs/tv.md §7), in their order.
enum PlayerTab: Hashable, CaseIterable {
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

/// A group of a panel: its title, what it tells above its rows, and its
/// rows of tiles.
private struct PanelGroup: Identifiable {
    let id: String
    var title: String?
    var header: AnyView?
    var rows: [PanelRow]
}

/// A row of a panel, scrolling sideways.
private struct PanelRow: Identifiable {
    let id: String
    var items: [PanelItem]
}

/// A tile of a panel: a choice, a card with a picture, or a value between
/// tiles that takes no focus.
private struct PanelItem: Identifiable {
    let id: String
    var kind: Kind

    enum Kind {
        case tile(TileModel)
        case card(PanelCardModel)
        case text(String)
    }

    var focusable: Bool {
        if case .text = kind { false } else { true }
    }

    /// Whether it is the current choice, where focus enters the panel.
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
        compact: Bool = true, accessibility: String? = nil, action: @escaping () -> Void
    ) -> PanelItem {
        PanelItem(
            id: id,
            kind: .tile(
                TileModel(
                    name: name, detail: detail, icon: icon, checked: checked, compact: compact,
                    accessibility: accessibility, action: action)))
    }
}

private struct TileModel {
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
    var action: () -> Void
}

private struct PanelCardModel {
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
    var action: () -> Void
}

/// A panel's glass of groups, which scrolls up and down within at most
/// 58% of the screen; each row scrolls sideways. At a row's first or last
/// tile the row scrolls to its very edge, its padding showing, and in the
/// panel's first or last row the panel does.
private struct PanelView<Tile: View>: View {
    let groups: [PanelGroup]
    let focused: String?
    let firstRow: String?
    let lastRow: String?
    @ViewBuilder let tile: (PanelItem) -> Tile
    @State private var height: CGFloat = 0
    @Environment(\.playerPalette) private var palette

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.vertical) {
                VStack(alignment: .leading, spacing: MavioSpacing.s24) {
                    Color.clear.frame(height: 0).id("panel-top")
                    ForEach(groups) { group in
                        VStack(alignment: .leading, spacing: MavioSpacing.s12) {
                            if let title = group.title {
                                Text(title).type(MavioTypography.tv.callout).fontWeight(.semibold)
                                    .foregroundStyle(palette.inkMuted)
                            }
                            group.header
                            ForEach(group.rows) { row in
                                PanelRowView(row: row, focused: focused, tile: tile)
                            }
                        }
                    }
                    Color.clear.frame(height: 0).id("panel-bottom")
                }
                .padding(28)
                .onGeometryChange(for: CGFloat.self) {
                    $0.size.height
                } action: {
                    height = $0
                }
            }
            .scrollIndicators(.hidden)
            .frame(height: min(height, 620))
            .onChange(of: focused) { _, id in
                guard let id else { return }
                let row = groups.flatMap(\.rows).first { $0.items.contains { $0.id == id } }?.id
                withAnimation(.easeOut(duration: MavioDuration.fast)) {
                    if row == firstRow {
                        proxy.scrollTo("panel-top", anchor: .top)
                    } else if row == lastRow {
                        proxy.scrollTo("panel-bottom", anchor: .bottom)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(palette.glass, in: RoundedRectangle(cornerRadius: 28, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 28, style: .continuous).strokeBorder(palette.glassBorder))
    }
}

/// A row of tiles that scrolls sideways, with room for a tile to grow.
private struct PanelRowView<Tile: View>: View {
    let row: PanelRow
    let focused: String?
    @ViewBuilder let tile: (PanelItem) -> Tile
    /// Room around the tiles, within the row's scrolling, for focus to grow.
    private let room: CGFloat = 16

    var body: some View {
        let focusable = row.items.filter(\.focusable)
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: MavioSpacing.s16) {
                    Color.clear.frame(width: 0, height: 1).id("\(row.id)-start")
                    ForEach(row.items) { item in tile(item) }
                    Color.clear.frame(width: 0, height: 1).id("\(row.id)-end")
                }
                .padding(.vertical, room)
            }
            .scrollIndicators(.hidden)
            .padding(.horizontal, -room)
            .padding(.vertical, -room)
            .onChange(of: focused) { _, id in
                guard let id else { return }
                withAnimation(.easeOut(duration: MavioDuration.fast)) {
                    if id == focusable.first?.id {
                        proxy.scrollTo("\(row.id)-start", anchor: .leading)
                    } else if id == focusable.last?.id {
                        proxy.scrollTo("\(row.id)-end", anchor: .trailing)
                    }
                }
            }
        }
    }
}

/// A choice of a panel: white with black content and grown with focus,
/// the one chosen checked and bright, the others quieter. Every compact
/// tile is 64 pt high and every other 88 pt, so that a panel's are alike.
private struct TileStyle: ButtonStyle {
    let checked: Bool
    let compact: Bool
    var wide = false

    func makeBody(configuration: Configuration) -> some View {
        TileFocus(
            label: configuration.label, checked: checked, compact: compact, wide: wide,
            pressed: configuration.isPressed)
    }
}

private struct TileFocus<Label: View>: View {
    let label: Label
    let checked: Bool
    let compact: Bool
    let wide: Bool
    let pressed: Bool
    @Environment(\.isFocused) private var focused
    @Environment(\.theme) private var theme
    @Environment(\.playerPalette) private var palette

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 18, style: .continuous)
        let fg: Color =
            if focused {
                wide ? palette.inkPrimary : palette.onFocus
            } else if checked {
                palette.inkPrimary
            } else {
                palette.inkSecondary
            }
        let bg: Color =
            if focused {
                wide ? palette.rowFocusSurface : palette.focusSurface
            } else if checked {
                palette.selectedSurface
            } else {
                palette.tileSurface
            }
        label
            .foregroundStyle(fg)
            .padding(.horizontal, MavioSpacing.s24)
            .padding(.vertical, wide ? MavioSpacing.s12 : 0)
            .frame(
                minWidth: compact ? nil : 220, maxWidth: wide ? .infinity : compact ? nil : 420, alignment: .leading
            )
            .frame(minHeight: wide ? 88 : nil)
            .frame(height: wide ? nil : compact ? 64 : 88)
            .background(
                shape
                    .fill(bg)
                    .shadow(color: focused ? theme.colors.tvFocusShadow : .clear, radius: 16, y: 12)
            )
            .overlay {
                if focused, wide {
                    shape.strokeBorder(palette.rowFocusBorder, lineWidth: 2)
                } else if checked, !focused {
                    shape.strokeBorder(palette.selectedBorder, lineWidth: 1)
                }
            }
            .scaleEffect(focused && !pressed ? (wide ? 1.02 : 1.06) : 1)
            .animation(focusAnimation, value: focused)
    }
}

/// A tab of the controller: softly highlighted with focus, filled while
/// its panel shows, quieter otherwise.
private struct PlayerTabStyle: ButtonStyle {
    let selected: Bool

    func makeBody(configuration: Configuration) -> some View {
        PlayerTabFocus(label: configuration.label, selected: selected)
    }
}

private struct PlayerTabFocus<Label: View>: View {
    let label: Label
    let selected: Bool
    @Environment(\.isFocused) private var focused
    @Environment(\.playerPalette) private var palette

    var body: some View {
        label
            .type(MavioTypography.tv.headline)
            .foregroundStyle(focused ? palette.onFocus : selected ? palette.inkPrimary : palette.inkMuted)
            .padding(.horizontal, MavioSpacing.s20)
            .frame(height: 56)
            .background {
                if focused {
                    Capsule().fill(palette.focusSurface)
                } else if selected {
                    Capsule().fill(palette.selectedSurface)
                }
            }
            .animation(focusAnimation, value: focused)
    }
}

/// A card of a panel: an episode or a chapter, its picture ringed with
/// focus, the one playing marked.
private struct PanelCard: View {
    let card: PanelCardModel
    let player: Player
    static let width: CGFloat = 320
    @Environment(\.playerPalette) private var palette

    var body: some View {
        VStack(alignment: .leading, spacing: MavioSpacing.s8) {
            ZStack(alignment: .topLeading) {
                switch card.art {
                case .url(let url): ArtworkView(url, icon: "shows")
                case .thumbnail(let time): Thumbnail(player: player, time: time)
                }
                if let badge = card.badge {
                    Label {
                        Text(badge)
                    } icon: {
                        Icon("play", fill: true, size: 14)
                    }
                    .type(MavioTypography.tv.caption).fontWeight(.semibold).foregroundStyle(palette.onFocus)
                    .padding(.horizontal, MavioSpacing.s12).padding(.vertical, MavioSpacing.s4)
                    .background(Capsule().fill(palette.accentBadge))
                    .padding(MavioSpacing.s12)
                }
                if let progress = card.progress {
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            Capsule().fill(palette.trackBg)
                            Capsule().fill(palette.trackPlayed).frame(width: geo.size.width * min(progress, 1))
                        }
                    }
                    .frame(height: 5)
                    .padding(.horizontal, MavioSpacing.s12).padding(.bottom, MavioSpacing.s12)
                    .frame(maxHeight: .infinity, alignment: .bottom)
                }
            }
            .frame(width: Self.width, height: Self.width * 9 / 16)
            .focusRing()
            Text(card.title).type(MavioTypography.tv.callout).fontWeight(.semibold)
                .foregroundStyle(card.current ? palette.inkPrimary : palette.inkSecondary).lineLimit(1)
            if let detail = card.detail {
                Text(detail).type(MavioTypography.tv.footnote).foregroundStyle(palette.inkMuted).lineLimit(1)
            }
        }
        .frame(width: Self.width, alignment: .leading)
    }
}

/// The title, its facts and overview atop the info's panel, and for
/// administrators how it plays beside them.
private struct InfoHeader: View {
    let details: Details
    let facts: [(String, String)]
    @Environment(\.playerPalette) private var palette

    var body: some View {
        let card = details.card
        let line =
            [
                card.year.map(String.init),
                card.runtime.map(runtimeText),
                details.officialRating,
            ].compactMap(\.self) + details.genres.prefix(3)
        HStack(alignment: .top, spacing: MavioSpacing.s40) {
            VStack(alignment: .leading, spacing: MavioSpacing.s8) {
                Text(details.title).type(MavioTypography.tv.title2).fontWeight(.bold).foregroundStyle(
                    palette.inkPrimary
                )
                .lineLimit(1)
                HStack(spacing: MavioSpacing.s16) {
                    if let rating = details.communityRating, rating > 0 {
                        HStack(spacing: MavioSpacing.s4) {
                            Icon("rating", fill: true, size: 18).foregroundStyle(palette.ratingGold)
                            Text(rating.formatted(.number.precision(.fractionLength(1)))).fontWeight(.semibold)
                                .foregroundStyle(palette.inkPrimary)
                        }
                    }
                    ForEach(line, id: \.self) { Text($0) }
                }
                .type(MavioTypography.tv.callout).foregroundStyle(palette.inkMuted)
                if let overview = details.overview {
                    Text(overview).type(MavioTypography.tv.body).foregroundStyle(palette.inkSecondary)
                        .lineLimit(3).frame(maxWidth: 1100, alignment: .leading)
                        .padding(.top, MavioSpacing.s8)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if !facts.isEmpty {
                VStack(alignment: .leading, spacing: MavioSpacing.s16) {
                    ForEach(facts, id: \.0) { label, value in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(label).type(MavioTypography.tv.footnote).fontWeight(.semibold)
                                .foregroundStyle(palette.inkMuted)
                            Text(value).type(MavioTypography.tv.callout).foregroundStyle(palette.inkPrimary)
                        }
                    }
                }
                .frame(width: 520, alignment: .leading)
                .padding(.leading, MavioSpacing.s32)
                .overlay(alignment: .leading) { Rectangle().fill(palette.glassBorder).frame(width: 1) }
            }
        }
        .padding(.bottom, MavioSpacing.s12)
    }
}

/// The trickplay thumbnail of a time, as it loads.
private struct Thumbnail: View {
    let player: Player
    let time: TimeInterval
    @State private var image: CGImage?
    @Environment(\.playerPalette) private var palette

    var body: some View {
        palette.cardPlaceholder.overlay {
            if let image {
                Image(decorative: image, scale: 1).resizable().scaledToFill()
            }
        }
        .clipped()
        .task(id: time) { image = await player.thumbnail(at: time) }
    }
}

/// The thumbnails around where a seek goes, the one it goes to outlined,
/// its time above it.
private struct Filmstrip: View {
    let player: Player
    let target: TimeInterval
    let step: TimeInterval
    let duration: TimeInterval
    /// The width of the thumbnail sought to, and of those beside it.
    static let wide = 384
    private static let narrow: CGFloat = 240
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(alignment: .bottom, spacing: MavioSpacing.s16) {
            ForEach(-2...2, id: \.self) { k in
                let at = target + Double(k) * step
                let width = k == 0 ? CGFloat(Self.wide) : Self.narrow
                VStack(spacing: MavioSpacing.s8) {
                    if k == 0 {
                        Text(clock(target)).type(MavioTypography.tv.title3).monospacedDigit()
                            .foregroundStyle(palette.inkPrimary)
                            .padding(.horizontal, MavioSpacing.s12).padding(.vertical, MavioSpacing.s4)
                            .background(palette.glass, in: Capsule())
                            .overlay(Capsule().strokeBorder(palette.glassBorder))
                    }
                    Group {
                        if at >= 0, at <= duration {
                            Thumbnail(player: player, time: at)
                        } else {
                            palette.cardPlaceholder
                        }
                    }
                    .frame(width: width, height: width * 9 / 16)
                    .clipShape(.rect(cornerRadius: 12))
                    .overlay {
                        if k == 0 {
                            RoundedRectangle(cornerRadius: 14).strokeBorder(palette.focusBorder, lineWidth: 2.5)
                                .padding(-5)
                        }
                    }
                    .opacity(k == 0 ? 1 : 0.55)
                }
            }
        }
        .frame(maxWidth: .infinity)
    }
}

/// The timeline: what has played, gaps where chapters start, and while
/// seeking where the seek goes, with its time over it without thumbnails.
private struct Timeline: View {
    let position: TimeInterval
    let duration: TimeInterval
    let target: TimeInterval?
    let chapters: [TimeInterval]
    let label: String?
    @Environment(\.playerPalette) private var palette

    var body: some View {
        GeometryReader { geo in
            let width = geo.size.width
            let x = { (t: TimeInterval) in duration > 0 ? width * CGFloat(min(max(t / duration, 0), 1)) : 0 }
            let head = x(target ?? position)
            ZStack(alignment: .leading) {
                Capsule().fill(palette.trackBg).frame(height: 5)
                Capsule().fill(palette.trackPlayed).frame(width: x(position), height: 5)
                if let target {
                    Rectangle().fill(palette.seekAccent)
                        .frame(width: abs(x(target) - x(position)), height: 5)
                        .offset(x: min(x(target), x(position)))
                }
                ForEach(chapters.filter { $0 > 0 && $0 < duration }, id: \.self) { c in
                    Rectangle().fill(.black.opacity(0.7)).frame(width: 3, height: 5).offset(x: x(c) - 1.5)
                }
                Circle().fill(palette.scrubberThumb).frame(width: 15, height: 15)
                    .scaleEffect(target != nil ? 1.25 : 1)
                    .shadow(color: .black.opacity(0.5), radius: 3)
                    .offset(x: head - 7.5)
                if let label {
                    Text(label).type(MavioTypography.tv.headline).monospacedDigit()
                        .foregroundStyle(palette.inkPrimary)
                        .padding(.horizontal, MavioSpacing.s12).padding(.vertical, MavioSpacing.s4)
                        .background(palette.glass, in: Capsule())
                        .overlay(Capsule().strokeBorder(palette.glassBorder))
                        .fixedSize()
                        .alignmentGuide(.leading) { $0.width / 2 - head }
                        .offset(y: -44)
                }
            }
            .frame(height: geo.size.height)
        }
        .frame(height: 24)
        .padding(.top, label == nil ? MavioSpacing.s20 : 64)
        .accessibilityElement()
        .accessibilityLabel(MavioStrings.playerPosition)
        .accessibilityValue(clock(target ?? position))
    }
}

/// The card offering the next episode as the end nears, with its countdown.
private struct UpNextCard: View {
    let episode: Episode
    let seconds: Int
    @Environment(\.playerPalette) private var palette

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ArtworkView(episode.card.thumb?.url ?? episode.card.backdrop?.url, icon: "shows")
                .frame(width: 440, height: 440 * 9 / 16)
                .overlay(alignment: .bottomLeading) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text(MavioStrings.playerUpNext.uppercased()).type(MavioTypography.tv.footnote)
                            .fontWeight(.semibold).foregroundStyle(palette.inkMuted)
                        Text(
                            [
                                episode.number.map {
                                    MavioStrings.itemEpisodeShort(
                                        season: String(episode.season ?? 0), episode: String($0))
                                }, episode.card.title,
                            ].compactMap(\.self).joined(separator: " · ")
                        )
                        .type(MavioTypography.tv.headline).foregroundStyle(palette.inkPrimary).lineLimit(1)
                    }
                    .padding(.horizontal, MavioSpacing.s20).padding(.bottom, MavioSpacing.s12).padding(.top, 40)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(
                        LinearGradient(colors: [.clear, palette.scrimBottom], startPoint: .top, endPoint: .bottom))
                }
            HStack(spacing: MavioSpacing.s16) {
                Label {
                    Text(MavioStrings.playerPlayNow)
                } icon: {
                    Icon("play", fill: true, size: 18)
                }
                .type(MavioTypography.tv.callout).fontWeight(.semibold).foregroundStyle(palette.onFocus)
                .padding(.horizontal, MavioSpacing.s20).frame(height: 48)
                .background(Capsule().fill(palette.focusSurface))
                Text(MavioStrings.playerUpNextIn(count: seconds)).type(MavioTypography.tv.callout).monospacedDigit()
                    .foregroundStyle(palette.inkSecondary)
            }
            .padding(MavioSpacing.s20)
        }
        .frame(width: 440)
        .clipShape(.rect(cornerRadius: 24, style: .continuous))
        .background(palette.glass, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 24, style: .continuous).strokeBorder(palette.glassBorder))
    }
}

/// A change the player tells, in a line at the bottom left.
private struct Notice: Equatable {
    let id = UUID()
    let icon: String
    let text: String
}

private struct NoticeLine: View {
    let notice: Notice
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(spacing: MavioSpacing.s12) {
            Icon(notice.icon, fill: true, size: 24).foregroundStyle(palette.inkSecondary)
            Text(notice.text).type(MavioTypography.tv.headline).monospacedDigit().lineLimit(1)
        }
        .foregroundStyle(palette.inkPrimary)
        .padding(.leading, MavioSpacing.s20).padding(.trailing, MavioSpacing.s24)
        .frame(height: 56)
        .background(palette.glass, in: Capsule())
        .overlay(Capsule().strokeBorder(palette.glassBorder))
    }
}

private func clock(_ t: TimeInterval) -> String {
    let s = Int(t.isFinite ? max(t, 0) : 0)
    return s >= 3600
        ? String(format: "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
}

private func runtimeText(_ seconds: TimeInterval) -> String {
    Duration.seconds(seconds).formatted(.units(allowed: [.hours, .minutes], width: .narrow))
}

private func rateLabel(_ rate: Float) -> String {
    "\(rate.formatted(.number.precision(.fractionLength(0...2))))×"
}

private func offsetLabel(_ seconds: TimeInterval) -> String {
    seconds == 0 ? "0 s" : String(format: "%+.1f s", seconds)
}

/// A button that shows nothing of its own, as the picture is.
private struct Bare: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
    }
}
