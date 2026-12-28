import AVKit
import MavioCommon
import MavioKit
import MavioScreens
import MavioPlayer
import MavioUI
import Photos
import SwiftUI

/// The player of an item: starts the playback on the server, plays it on
/// the engine that suits it, reports progress and draws the on-screen
/// controller (docs/clients.md §6.5); a side panel picks the audio,
/// subtitles and quality and tells how the item plays, and an episode's end
/// starts the next.
struct PlayerScreen: View {
    /// What plays: the item opened, then the episodes after it.
    @State private var request: PlayRequest
    @Environment(AppModel.self) private var model
    @Environment(Assistant.self) private var assistant
    @Environment(Navigation.self) private var navigation
    @Environment(\.dismiss) private var dismiss
    /// The player as the assistant controls it.
    @State private var control = PlayerControl()
    @State private var player = Player()
    @State private var session: PlaybackSession?
    @State private var info: PlaybackInfo?
    @State private var source: Source?
    @State private var title: String
    @State private var audio: Int32?
    @State private var subtitle: Int32?
    /// The secondary subtitle's stream (docs/clients.md §6.5), -1 for
    /// none; nil until the server picks it by the user's languages.
    @State private var secondary: Int32?
    @State private var failure: String?
    @State private var triedAether = false
    @State private var controls = true
    @State private var interactions = 0
    @State private var panel: PlayerPanel?
    /// Whether the user administers the server, who may search the
    /// providers' subtitles.
    @State private var admin = false
    /// What the item is, once its details load.
    @State private var kind: CardKind?
    /// The providers' subtitle search, for administrators playing a movie
    /// or an episode, and whether the subtitles' panel shows it.
    @State private var search: SubtitleSearch?
    @State private var searching = false
    /// The episode after an episode, which its end plays.
    @State private var next: Episode?
    /// An episode's series and number, over its title.
    @State private var series: String?
    @AppStorage(PlaybackQuality.key) private var quality = PlaybackQuality.auto
    @AppStorage(DeviceSetting.autoplayNext) private var autoplayNext = true
    @Environment(\.openURL) private var openURL
    @Environment(\.theme) private var theme
    @State private var scrubbing: TimeInterval?
    /// The picture where the scrubber is, while it is dragged.
    @State private var scrubImage: CGImage?
    /// How wide the scrubber is, and where the bottom bar's top is on the
    /// screen while the controls show, which the subtitles keep above.
    @State private var scrubberWidth: CGFloat = 0
    @State private var bottomBarTop: CGFloat?
    @State private var closing = false
    /// Whether the player has had its moment to turn to landscape, after
    /// which it never hides behind black while upright.
    @State private var opened = false
    /// The press held for triple speed, and the speed it plays at after.
    @GestureState private var holding = false
    @State private var heldRate: Float?
    @State private var heldEnded = Date.distantPast
    /// The vertical swipe for brightness or volume, and the level it shows.
    @State private var swipe: SwipeStart?
    @State private var swipeIgnored = false
    @State private var level: LevelShown?
    @State private var volume = SystemVolume()
    /// The sideways swipe that seeks, and where it goes.
    @State private var seekSwipe: SeekSwipe?
    /// Whether an iPhone's player shows in landscape, its button turning it
    /// upright for this playback.
    @State private var landscape = true
    /// Locked, touches only show the lock.
    @State private var locked = false
    /// What the player says for a while, as a screenshot saved.
    @State private var notice: Notice?
    /// Where the playback resumed, said with Play from Beginning for a while
    /// after it starts, and whether the item's start offered it already.
    @State private var resumed: TimeInterval?
    @State private var offered = false
    /// Whether the video has played since it loaded: until then the bar
    /// stands at the start, whatever position the engine reports.
    @State private var begun = false
    /// Where the playback resumed, said once the video has begun.
    @State private var resuming: TimeInterval?
    /// The item's runtime, the duration shown before the video loads.
    @State private var runtime: TimeInterval?
    /// Follows the Watch Together group while it plays the item.
    @State private var follower: GroupFollower?
    @State private var together = false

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
        GeometryReader { geo in
            ZStack {
                PlayerSurface(player: player, subtitleLift: subtitleLift(in: geo))
                Color.clear
                    .contentShape(.rect)
                    .gesture(
                        SpatialTapGesture(count: 2)
                            .onEnded { tap in
                                if locked {
                                    withAnimation(.easeOut(duration: MavioDuration.fast)) { controls.toggle() }
                                } else {
                                    Task { await player.skip(by: tap.location.x < geo.size.width / 2 ? -10 : 10) }
                                }
                                poke()
                            }
                            .exclusively(
                                before: TapGesture().onEnded {
                                    // The release of a held press is no tap.
                                    guard heldRate == nil, Date.now.timeIntervalSince(heldEnded) > 0.3 else { return }
                                    // A tap closes the panel before it hides the controls.
                                    withAnimation(.easeOut(duration: MavioDuration.fast)) {
                                        if panel != nil { panel = nil } else { controls.toggle() }
                                    }
                                    poke()
                                })
                    )
                    .simultaneousGesture(
                        LongPressGesture(minimumDuration: 0.5)
                            .sequenced(before: DragGesture(minimumDistance: 0))
                            .updating($holding) { value, state, _ in
                                if case .second(true, _) = value { state = true }
                            }
                    )
                    .simultaneousGesture(
                        DragGesture(minimumDistance: 16)
                            .onChanged { swiped($0, in: geo.size) }
                            .onEnded { _ in endSwipe() }
                    )
                VolumeView(volume: volume).frame(width: 1, height: 1).allowsHitTesting(false)
                if loading, failure == nil {
                    ProgressView().controlSize(.large).tint(palette.spinner)
                }
                if (controls && !locked) || failure != nil {
                    overlay(portrait: geo.size.width < geo.size.height).transition(.opacity)
                }
                if Orientation.phone, failure == nil {
                    sideButtons
                }
                if let resumed {
                    ResumedNotice(time: hms(resumed)) {
                        Task { await player.seek(to: 0) }
                        self.resumed = nil
                        poke()
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                    .padding(.bottom, controls && !locked ? 132 : 24)
                    .transition(.opacity)
                }
                Group {
                    if let notice {
                        PlayerIndicator(icon: notice.icon) {
                            Text(notice.text).type(MavioTypography.standard.callout).fontWeight(.semibold)
                        }
                    } else if let seekSwipe {
                        PlayerIndicator(icon: seekSwipe.forward ? "fastForward" : "rewind") {
                            Text("\(hms(seekSwipe.target)) / \(hms(player.duration))")
                                .type(MavioTypography.standard.callout).fontWeight(.semibold).monospacedDigit()
                        }
                    } else if heldRate != nil {
                        FastForwardIndicator(speed: Self.heldSpeed)
                    } else if let level {
                        LevelIndicator(level: level)
                    }
                }
                .transition(.opacity)
                .frame(maxHeight: .infinity, alignment: .top)
                .padding(.top, 72)
                .allowsHitTesting(false)
                if let panel, controls, !locked {
                    PanelView(
                        tab: Binding(get: { panel }, set: { self.panel = $0 }), tabs: tabs(of: panel),
                        width: min(360, geo.size.width - 32)
                    ) { panelContent($0) }
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
                    .padding(.trailing, MavioSpacing.s16)
                    .padding(.bottom, 120)
                    .padding(.top, 64)
                    .transition(.opacity.combined(with: .scale(scale: 0.96, anchor: .bottomTrailing)))
                }
                // Leaving turns the window upright first, so the screen under
                // the player never shows in landscape; opening, the player
                // stays black until the window has turned to landscape.
                if closing || (!opened && Orientation.phone && landscape && geo.size.width < geo.size.height) {
                    Color.black.ignoresSafeArea()
                }
            }
            .animation(.easeOut(duration: MavioDuration.fast), value: panel)
            .animation(.easeOut(duration: MavioDuration.fast), value: heldRate == nil)
            .animation(.easeOut(duration: MavioDuration.fast), value: level == nil)
            .animation(.easeOut(duration: MavioDuration.fast), value: seekSwipe == nil)
            .animation(.easeOut(duration: MavioDuration.fast), value: notice)
            .animation(.easeOut(duration: MavioDuration.fast), value: resumed == nil)
        }
        .background(.black)
        .preferredColorScheme(.dark)
        .environment(\.playerPalette, palette)
        .statusBarHidden(!controls || locked)
        .persistentSystemOverlays(.hidden)
        .sheet(isPresented: $together) {
            if let server = model.server(request.serverId) {
                SyncPlayView(server: server, watching: true) { navigation.router.play($0) }
                    .environment(\.theme, Theme(colors: .dark, layout: .phone))
            }
        }
        .task { await start(at: request.start) }
        .task { player.subtitleStyle = await SubtitleStyle.current(model.client) }
        .task {
            try? await Task.sleep(for: .seconds(1))
            opened = true
        }
        .task(id: request.serverId) {
            guard let server = model.server(request.serverId) else { return }
            admin = await model.administers(server) ?? false
        }
        .task(id: "\(request.itemId) \(admin) \(String(describing: kind))") {
            searching = false
            search =
                request.file == nil && admin && (kind == .movie || kind == .episode || kind == .jav)
                ? SubtitleSearch(model: model, serverId: request.serverId, itemId: request.itemId) : nil
        }
        .task(id: "\(searching) \(search?.language ?? "-")") {
            guard searching, let search else { return }
            await search.load(fallback: searchLanguages.first ?? "en")
            await search.search()
        }
        .onChange(of: panel) { _, panel in if panel != .subtitles { searching = false } }
        .onAppear {
            bind()
            navigation.player = control
        }
        .onDisappear {
            if navigation.player === control { navigation.player = nil }
            Orientation.set(.portrait)
        }
        // An iPhone's player turns to landscape, or upright when its button
        // turned it.
        .onChange(of: landscape, initial: true) { _, landscape in
            guard !closing else { return }
            Orientation.set(landscape ? .landscape : .portrait)
        }
        .task(id: ObjectIdentifier(session ?? Self.none)) { await report() }
        // The controls show while the video loads, a seek's included, and
        // stay a while after it plays; locked, only the lock shows a while.
        // The video has begun once it plays with its duration known and
        // nothing loading; the engine says it plays before it can.
        .onChange(of: player.isPlaying && player.duration > 0 && !loading) { _, ready in
            guard ready, !begun else { return }
            begun = true
            if let resuming {
                resumed = resuming
                self.resuming = nil
            }
        }

        .onChange(of: loading) { _, loading in
            if loading, !locked { withAnimation(.easeOut(duration: MavioDuration.fast)) { controls = true } }
        }
        .task(id: hideKey) {
            guard controls, !loading,
                locked || (player.isPlaying && panel == nil && scrubbing == nil && seekSwipe == nil)
            else { return }
            try? await Task.sleep(for: .seconds(Self.controlsTimeout))
            guard !Task.isCancelled else { return }
            withAnimation(.easeOut(duration: MavioDuration.normal)) { controls = false }
        }
        .task(id: notice) {
            guard notice != nil else { return }
            try? await Task.sleep(for: .seconds(2))
            if !Task.isCancelled { notice = nil }
        }
        .task(id: resumed) {
            guard resumed != nil else { return }
            try? await Task.sleep(for: .seconds(8))
            if !Task.isCancelled { resumed = nil }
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
        .onChange(of: holding) { _, held in
            if held {
                // A group's speed stays the group's.
                guard !locked, panel == nil, seekSwipe == nil, swipe == nil, !grouped else { return }
                heldRate = player.rate
                player.setRate(Self.heldSpeed)
            } else if let rate = heldRate {
                player.setRate(rate)
                heldRate = nil
                heldEnded = .now
            }
        }
        .onChange(of: player.ended) { _, ended in
            // The group moves on at the end.
            guard ended, follower?.group == nil else { return }
            if let next, autoplayNext { play(next) } else { close() }
        }
    }

    private static let none = NSObject()
    /// How long the controls stay after the last touch, on a touch screen.
    private static let controlsTimeout: TimeInterval = 5
    /// The speed a held press plays at.
    private static let heldSpeed: Float = 3
    /// How long a sideways swipe across the whole width seeks.
    private static let swipeSeek: TimeInterval = 180

    /// Whether the video loads, a seek's included.
    private var loading: Bool { player.isBuffering || player.seekHidesPicture }

    private var hideKey: String {
        "\(controls) \(player.isPlaying) \(panel != nil) \(scrubbing != nil) \(seekSwipe != nil) \(loading) \(locked) \(interactions)"
    }

    private func poke() {
        interactions += 1
    }

    // MARK: Gestures

    /// Follows a swipe: a vertical one sets the brightness on the left half
    /// and the volume on the right, a sideways one seeks, the screen's width
    /// being three minutes from where it started; one at the edges the
    /// system keeps sets nothing.
    private func swiped(_ drag: DragGesture.Value, in size: CGSize) {
        guard !locked, heldRate == nil, panel == nil, !swipeIgnored else { return }
        let (dx, dy) = (drag.translation.width, drag.translation.height)
        if swipe == nil, seekSwipe == nil {
            let start = drag.startLocation
            guard start.y > 60, start.y < size.height - 60 else {
                swipeIgnored = true
                return
            }
            if abs(dx) > abs(dy) {
                guard player.duration > 0 else {
                    swipeIgnored = true
                    return
                }
                seekSwipe = SeekSwipe(from: player.currentTime, target: player.currentTime)
            } else {
                let kind: SwipeLevel = start.x < size.width / 2 ? .brightness : .volume
                swipe = SwipeStart(kind: kind, value: kind == .brightness ? Brightness.value : volume.value)
            }
        }
        if let from = seekSwipe?.from {
            seekSwipe?.target = min(max(from + dx / max(size.width, 1) * Self.swipeSeek, 0), player.duration)
            return
        }
        guard let swipe else { return }
        let value = min(max(swipe.value - drag.translation.height / (size.height * 0.6), 0), 1)
        switch swipe.kind {
        case .brightness: Brightness.value = value
        case .volume: volume.value = value
        }
        level = LevelShown(kind: swipe.kind, value: value)
    }

    private func endSwipe() {
        if let seekSwipe {
            self.seekSwipe = nil
            swipeIgnored = false
            Task { await player.seek(to: seekSwipe.target) }
            poke()
            return
        }
        let ended = swipe != nil
        (swipe, swipeIgnored) = (nil, false)
        guard ended else { return }
        Task {
            try? await Task.sleep(for: .milliseconds(700))
            if swipe == nil { level = nil }
        }
    }

    // MARK: Playback

    private func isHLS(_ info: PlaybackInfo) -> Bool {
        info.url.range(of: #"\.m3u8(\?|$)"#, options: .regularExpression) != nil
    }

    private var airPlay: Bool {
        AVAudioSession.sharedInstance().currentRoute.outputs.contains { $0.portType == .airPlay }
    }

    /// Starts the playback on the server, at position, with the selected
    /// streams; a playback already going stops first.
    private func start(at position: TimeInterval?) async {
        failure = nil
        follow()
        if let file = request.file {
            await player.load(
                Media(
                    url: file,
                    engine: PlayerEngine.choose(
                        hls: false, container: file.pathExtension.lowercased(), audioCodec: nil, selectsTracks: false,
                        avPlayerContainers: DeviceProfile.avPlayerContainers,
                        avPlayerAudioCodecs: DeviceProfile.avPlayerAudioCodecs),
                    start: position ?? 0))
            player.nowPlaying.show(NowPlaying.Item(title: title))
            offerStart(at: position ?? 0)
            return
        }
        if let old = session {
            session = nil
            try? await old.stop(position: player.currentTime)
        }
        var savedPosition: TimeInterval?
        if source == nil,
            let details = try? await model.client.details(serverId: request.serverId, itemId: request.itemId)
        {
            savedPosition = details.position
            title = details.title
            kind = details.card.kind
            runtime = details.card.runtime
            if details.card.kind == .episode {
                next = details.next
                let number = details.episodeNumber.map {
                    MavioStrings.itemEpisodeShort(season: String(details.seasonNumber ?? 0), episode: String($0))
                }
                series = [details.series?.name, number].compactMap(\.self).joined(separator: " · ")
            }
            cachedSources = sources(details)
            source = cachedSources.first { $0.mediaSourceId == request.mediaSourceId } ?? cachedSources.first
            artwork = (details.card.thumb ?? details.card.poster).flatMap { URL(string: $0.url) }
            player.trickplay = TrickplaySheets.choose(
                details.trickplay.map {
                    TrickplaySheets(
                        width: Int($0.width), height: Int($0.height), columns: Int($0.columns), rows: Int($0.rows),
                        count: Int($0.count), interval: $0.interval, url: $0.url)
                }, wide: Int(ScrubPreview.width * 2))
            player.nowPlaying.next = next.map { _ in { playNext() } }
        }
        let local = model.server(request.serverId).map { isLocalAddress(address: $0.address) } ?? false
        let startPosition = position ?? savedPosition.flatMap { $0 > 0 ? $0 : nil }
        do {
            let session = try await model.client.play(
                serverId: request.serverId, itemId: request.itemId,
                capabilities: DeviceProfile.capabilities(airPlay: airPlay),
                options: PlaybackOptions(
                    mediaSourceId: source?.mediaSourceId ?? request.mediaSourceId, audioStreamIndex: audio,
                    subtitleStreamIndex: subtitle, maxBitrate: quality.bitrate(local: local),
                    startPosition: startPosition,
                    download: false, secondarySubtitleStreamIndex: secondary
                ))
            let info = session.info()
            self.session = session
            self.info = info
            let shown = info.secondarySubtitleStreamIndex ?? -1
            secondary = shown
            if let match = cachedSources.first(where: { $0.mediaSourceId == info.mediaSourceId }) { source = match }
            player.secondary = nil
            await load(info, start: info.startPosition ?? startPosition ?? 0, aether: false)
            let lines = await SecondarySubtitles.lines(info, index: shown)
            if secondary == shown, self.session === session { player.secondary = lines }
            offerStart(at: info.startPosition ?? position ?? 0)
            player.nowPlaying.show(NowPlaying.Item(title: title, subtitle: series, artwork: artwork))
        } catch is CancellationError {
        } catch {
            failure = error.shownReason
        }
    }

    /// Says where the item's playback resumed, with Play from Beginning,
    /// once as it starts; a group's position is the group's.
    private func offerStart(at position: TimeInterval) {
        guard !offered else { return }
        offered = true
        // It shows once the video has truly loaded and plays.
        if position >= 1, follower?.group == nil {
            if begun { resumed = position } else { resuming = position }
        }
    }

    @State private var cachedSources: [Source] = []
    /// The item's picture, which Now Playing shows.
    @State private var artwork: URL?

    /// The sources of this item on this server.
    private func sources(_ details: Details) -> [Source] {
        details.sources.filter { $0.serverId == request.serverId && $0.itemId == request.itemId }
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

    /// Plays the episode after this one in the player's place, the
    /// playback of this one ending first.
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
        (info, source, cachedSources, audio, subtitle, next, series) = (nil, nil, [], nil, nil, nil, nil)
        secondary = nil
        player.secondary = nil
        (failure, triedAether, panel, kind, offered, resumed, begun) = (nil, false, nil, nil, false, nil, false)
        resuming = nil
        Task { await start(at: episode.position) }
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

    /// Whether the player follows a group, which plays at the group's speed.
    private var grouped: Bool { follower?.group != nil }

    /// Whether there is something to play next: the group's next entry, or
    /// the next episode.
    private var hasNext: Bool { grouped ? follower?.hasNext == true || next != nil : next != nil }

    /// Plays the next episode, or in a group the group's next entry or the
    /// next episode in the group.
    private func playNext() {
        if let follower, follower.group != nil {
            follower.next(next.map { [$0.card.itemId] } ?? [])
        } else if let next {
            play(next)
        }
    }

    private func close() {
        guard !closing else { return }
        closing = true
        follower?.stop()
        let position = player.ended ? nil : player.currentTime
        player.stop()
        let session = session
        let client = model.client
        let request = request
        Task {
            if let session {
                try? await session.stop(position: position)
            } else if request.file != nil {
                try? await client.playedOffline(serverId: request.serverId, itemId: request.itemId, position: position)
            }
            model.bump(request.serverId)
        }
        guard Orientation.phone, !Orientation.portrait else {
            dismiss()
            return
        }
        // The window turns upright before the player goes, the player black.
        Orientation.set(.portrait)
        Task {
            for _ in 0..<30 where !Orientation.portrait {
                try? await Task.sleep(for: .milliseconds(50))
            }
            dismiss()
        }
    }

    // MARK: Controls

    private func overlay(portrait: Bool) -> some View {
        let palette = palette
        return ZStack {
            LinearGradient(
                stops: [
                    .init(color: palette.scrimBottom.opacity(0.8), location: 0), .init(color: .clear, location: 0.25),
                    .init(color: .clear, location: 0.65), .init(color: palette.scrimBottom, location: 1),
                ], startPoint: .top, endPoint: .bottom
            )
            .allowsHitTesting(false)
            .ignoresSafeArea()
            VStack(spacing: 0) {
                topBar
                Spacer()
                if let failure {
                    StatusView(
                        icon: "error", title: MavioStrings.stateError, message: failure,
                        action: (MavioStrings.actionRetry, { Task { await start(at: player.currentTime) } }))
                }
                Spacer()
                bottomBar(portrait: portrait)
                    .onGeometryChange(for: CGFloat.self) {
                        $0.frame(in: .global).minY
                    } action: {
                        bottomBarTop = $0
                    }
                    .onDisappear { bottomBarTop = nil }
            }
            .padding(.horizontal, MavioSpacing.s16)
            .padding(.vertical, MavioSpacing.s8)
        }
        .foregroundStyle(palette.inkPrimary)
    }

    private var topBar: some View {
        let palette = palette
        return HStack(spacing: MavioSpacing.s16) {
            Button(action: close) {
                Icon("close", size: 24).frame(width: 44, height: 44).contentShape(.rect)
            }
            .accessibilityLabel(MavioStrings.playerBack)
            VStack(alignment: .leading, spacing: 0) {
                if let series, !series.isEmpty {
                    Text(series).type(MavioTypography.standard.footnote).foregroundStyle(palette.inkSecondary)
                        .shadow(color: palette.shadowColor, radius: 6, y: 1)
                }
                Text(title).type(MavioTypography.standard.headline)
                    .shadow(color: palette.shadowColor, radius: 6, y: 1)
            }
            .lineLimit(1)
            Spacer()
            if let group = follower?.group {
                Button {
                    together = true
                    poke()
                } label: {
                    Label {
                        Text(groupChip(group)).lineLimit(1)
                    } icon: {
                        Icon("users", size: 16)
                    }
                    .type(MavioTypography.standard.footnote).fontWeight(.semibold)
                    .padding(.horizontal, 14)
                    .frame(height: 36)
                    .background(palette.glass, in: .capsule)
                    .overlay(Capsule().strokeBorder(palette.glassBorder))
                }
                .buttonStyle(.plain)
                .accessibilityLabel(MavioStrings.syncplayTitle)
            }
            RoutePicker(tint: UIColor(palette.inkPrimary)).frame(width: 44, height: 44)
        }
    }

    /// The lock on the left of an iPhone's player and the screenshot on its
    /// right, shown with the controls; locked, only the lock.
    private var sideButtons: some View {
        HStack {
            if controls {
                SideButton(
                    icon: locked ? "lock" : "unlock", fill: locked,
                    label: locked ? MavioStrings.playerUnlock : MavioStrings.playerLock
                ) {
                    locked.toggle()
                    if locked { panel = nil }
                    poke()
                }
                .transition(.opacity)
            }
            Spacer()
            if controls, !locked {
                SideButton(icon: "screenshot", label: MavioStrings.playerScreenshot) {
                    poke()
                    Task {
                        let saved = await screenshot()
                        notice = Notice(
                            icon: "screenshot",
                            text: saved ? MavioStrings.playerScreenshotPhotos : MavioStrings.playerScreenshotFailed)
                    }
                }
                .transition(.opacity)
            }
        }
        .padding(.horizontal, MavioSpacing.s16)
        .animation(.easeOut(duration: MavioDuration.fast), value: controls)
        .animation(.easeOut(duration: MavioDuration.fast), value: locked)
    }

    /// Saves the picture the player shows in the photo library, and says
    /// whether it did.
    private func screenshot() async -> Bool {
        guard let frame = await player.frame() else { return false }
        let status = await PHPhotoLibrary.requestAuthorization(for: .addOnly)
        guard status == .authorized || status == .limited else { return false }
        let image = UIImage(cgImage: frame)
        do {
            try await PHPhotoLibrary.shared().performChanges {
                PHAssetChangeRequest.creationRequestForAsset(from: image)
            }
            return true
        } catch {
            return false
        }
    }

    private func bottomBar(portrait: Bool) -> some View {
        // Until the video first plays, the time is its start and the
        // remaining the item's runtime.
        let total = begun ? player.duration : (player.duration > 0 ? player.duration : runtime ?? 0)
        let duration = max(total, 1)
        let position = begun ? scrubbing ?? seekSwipe?.target ?? player.currentTime : 0
        return VStack(spacing: MavioSpacing.s4) {
            scrubber(position: position, duration: duration)
                .overlay {
                    if let scrubbing {
                        GeometryReader { geo in
                            let x = Self.knob / 2 + (geo.size.width - Self.knob) * min(scrubbing / duration, 1)
                            let half = ScrubPreview.width / 2 + 4
                            ScrubPreview(
                                image: scrubImage, time: clock(scrubbing),
                                chapter: source?.chapters.last { $0.start <= scrubbing }?.name
                            )
                            .fixedSize()
                            .position(x: min(max(x, half), geo.size.width - half), y: 0)
                            .alignmentGuide(VerticalAlignment.center) { $0[.bottom] }
                            .offset(y: scrubImage == nil ? -28 : -76)
                        }
                    }
                }
                // A picture for every two seconds the thumb crosses.
                .task(id: scrubbing.map { Int($0 / 2) }) {
                    guard let scrubbing else {
                        scrubImage = nil
                        return
                    }
                    try? await Task.sleep(for: .milliseconds(60))
                    guard !Task.isCancelled, let image = await player.thumbnail(at: scrubbing) else { return }
                    if !Task.isCancelled { scrubImage = image }
                }
            HStack {
                Text(clock(position))
                Spacer()
                Text("-" + clock(max(0, total - position)))
            }
            .type(MavioTypography.standard.caption)
            .monospacedDigit()
            .foregroundStyle(palette.inkSecondary)
            .shadow(color: palette.shadowColor, radius: 6, y: 1)
            // An iPhone held upright fits its buttons closer together.
            HStack(spacing: portrait ? 0 : MavioSpacing.s8) {
                barButton(
                    player.isPlaying ? "pause" : "play", fill: true,
                    label: player.isPlaying ? MavioStrings.playerPause : MavioStrings.playerPlay
                ) { player.toggle() }
                if hasNext, portrait {
                    barButton("next", fill: true, label: MavioStrings.playerNextEpisode) { playNext() }
                } else if hasNext {
                    Button {
                        playNext()
                    } label: {
                        Label {
                            Text(MavioStrings.playerNextEpisode)
                        } icon: {
                            Icon("next", fill: true, size: 16)
                        }
                        .type(MavioTypography.standard.footnote).fontWeight(.semibold)
                        .padding(.horizontal, 14)
                        .frame(height: 36)
                        .glass(in: .capsule)
                    }
                    .buttonStyle(.plain)
                }
                Spacer(minLength: 0)
                AssistantButton(assistant: assistant, size: 24).frame(width: 44, height: 44)
                // A group plays at the group's speed.
                if !grouped {
                    speedButton
                }
                if let info, !info.subtitles.isEmpty || search != nil {
                    barButton(
                        "subtitles", fill: (info.subtitleStreamIndex ?? -1) >= 0, active: panel == .subtitles,
                        label: MavioStrings.playerSubtitles
                    ) { toggle(.subtitles) }
                }
                if request.file == nil {
                    barButton(
                        "settings", active: panel.map(PlayerPanel.settings.contains) ?? false,
                        label: MavioStrings.playerOptions
                    ) { toggle(.audio) }
                }
                if player.canPictureInPicture {
                    barButton("pictureInPicture", label: MavioStrings.playerPictureInPicture) {
                        panel = nil
                        player.togglePictureInPicture()
                    }
                }
                if Orientation.phone {
                    barButton("rotate", label: MavioStrings.playerRotate) { landscape.toggle() }
                }
            }
        }
    }

    private static let knob: CGFloat = 14

    /// The seek track with its chapters' gaps, dragged anywhere across it.
    private func scrubber(position: TimeInterval, duration: TimeInterval) -> some View {
        SeekTrack(
            fraction: position / duration,
            chapters: source?.chapters.map { $0.start / duration } ?? [],
            height: scrubbing == nil ? 4 : 6, knob: Self.knob
        )
        .frame(height: 32)
        .contentShape(.rect)
        .onGeometryChange(for: CGFloat.self) {
            $0.size.width
        } action: {
            scrubberWidth = $0
        }
        .gesture(
            DragGesture(minimumDistance: 0)
                .onChanged {
                    scrubbing = duration * SeekTrack.fraction(at: $0.location.x, width: scrubberWidth, knob: Self.knob)
                }
                .onEnded { _ in
                    guard let target = scrubbing else { return }
                    Task {
                        await player.seek(to: target)
                        scrubbing = nil
                    }
                    poke()
                }
        )
        .accessibilityElement()
        .accessibilityLabel(MavioStrings.playerPosition)
        .accessibilityValue(clock(position))
        .accessibilityAdjustableAction { direction in
            Task { await player.skip(by: direction == .increment ? 10 : -10) }
            poke()
        }
    }

    /// How far above the screen's bottom the subtitles keep, over the bottom
    /// bar while the controls show.
    private func subtitleLift(in geo: GeometryProxy) -> CGFloat {
        guard controls, failure == nil, let bottomBarTop else { return 0 }
        let bottom = geo.frame(in: .global).maxY + geo.safeAreaInsets.bottom
        return max(bottom - bottomBarTop + MavioSpacing.s8, 0)
    }

    /// Opens the panel on tab, or closes it when it shows a tab of that button.
    private func toggle(_ tab: PlayerPanel) {
        panel = panel.map { tabs(of: $0).contains(tab) } == true ? nil : tab
    }

    /// The speed the player plays at, a held press's aside, which opens the
    /// speeds.
    private var speedButton: some View {
        let active = panel == .speed
        let palette = palette
        return Button {
            toggle(.speed)
            poke()
        } label: {
            Text(speedText(heldRate != nil ? Self.heldSpeed : player.rate))
                .type(MavioTypography.standard.callout).fontWeight(.semibold).monospacedDigit()
                .lineLimit(1).fixedSize()
                .frame(minWidth: 44, minHeight: 44)
                .background(active ? palette.selectedSurface : .clear, in: .capsule)
                .contentShape(.rect)
        }
        .accessibilityLabel(MavioStrings.playerSpeed)
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    private func speedText(_ rate: Float) -> String { "\(rate.formatted())×" }

    private func barButton(
        _ icon: String, fill: Bool = false, active: Bool = false, label: String, action: @escaping () -> Void
    ) -> some View {
        let palette = palette
        return Button {
            action()
            poke()
        } label: {
            Icon(icon, fill: fill, size: 24)
                .frame(width: 44, height: 44)
                .background(active ? palette.selectedSurface : .clear, in: .circle)
                .contentShape(.circle)
        }
        .accessibilityLabel(label)
        .accessibilityAddTraits(active ? .isSelected : [])
    }

    /// A time as hours, minutes and seconds, 00:47:12.
    private func hms(_ seconds: TimeInterval) -> String {
        let s = seconds.isFinite ? max(Int(seconds), 0) : 0
        return String(format: "%02d:%02d:%02d", s / 3600, s / 60 % 60, s % 60)
    }

    private func clock(_ seconds: TimeInterval) -> String {
        guard seconds.isFinite else { return "0:00" }
        let s = Int(seconds)
        return s >= 3600
            ? String(format: "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
    }

    // MARK: Panel

    /// The tabs of the panel showing tab: the speeds and the subtitles show
    /// alone, the settings' tabs together.
    private func tabs(of tab: PlayerPanel) -> [PlayerPanel] {
        PlayerPanel.settings.contains(tab) ? PlayerPanel.settings : [tab]
    }

    /// The speeds to play at, which a group chooses instead.
    @ViewBuilder private var speeds: some View {
        let palette = palette
        Flow(spacing: 6, lineSpacing: 6) {
            ForEach([0.5, 0.75, 1, 1.25, 1.5, 2, 3, 4, 5] as [Float], id: \.self) { rate in
                let on = player.rate == rate
                Button {
                    player.setRate(rate)
                    poke()
                } label: {
                    Text(speedText(rate))
                        .type(MavioTypography.standard.footnote).fontWeight(.semibold).monospacedDigit()
                        .foregroundStyle(on ? palette.onFocus : palette.inkSecondary)
                        .padding(.horizontal, MavioSpacing.s12)
                        .frame(height: 32)
                        .background(on ? palette.focusSurface : palette.tileSurface, in: .capsule)
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .padding(.horizontal, 10)
    }

    /// The subtitles' tracks, and the providers' search for administrators.
    @ViewBuilder private var subtitleChoices: some View {
        PanelChoice(label: MavioStrings.playerSubtitlesOff, checked: (info?.subtitleStreamIndex ?? -1) < 0) {
            subtitle = -1
            restart()
        }
        ForEach(info?.subtitles ?? [], id: \.streamIndex) { track in
            PanelChoice(
                label: trackName(language: track.language, title: track.title, index: track.streamIndex),
                detail: track.detail,
                checked: track.streamIndex == info?.subtitleStreamIndex
            ) {
                subtitle = track.streamIndex
                restart()
            }
        }
        secondaryChoices
        styleChoices
        if search != nil {
            PanelAction(MavioStrings.playerFindSubtitles, icon: "search") {
                searching = true
                poke()
            }
            .padding(.top, MavioSpacing.s8)
        }
    }

    /// The secondary subtitle's choices (docs/clients.md §6.5): none or a
    /// text subtitle other than the one chosen, picked without starting
    /// again; a note while the one chosen is bilingual itself.
    @ViewBuilder private var secondaryChoices: some View {
        if let info {
            let primary = info.subtitleStreamIndex ?? -1
            let tracks = SecondarySubtitles.tracks(info, primary: primary)
            if !tracks.isEmpty {
                PanelHeading(MavioStrings.playerSecondarySubtitle)
                if SecondarySubtitles.bilingual(info, primary: primary) {
                    Text(MavioStrings.playerSecondaryBilingual).type(MavioTypography.standard.footnote)
                        .foregroundStyle(palette.inkMuted).padding(.horizontal, 10).padding(.bottom, 4)
                }
                PanelChoice(label: MavioStrings.playerSecondaryNone, checked: (secondary ?? -1) < 0) {
                    pickSecondary(-1)
                }
                ForEach(tracks, id: \.streamIndex) { track in
                    PanelChoice(
                        label: trackName(language: track.language, title: track.title, index: track.streamIndex),
                        detail: track.detail,
                        checked: track.streamIndex == secondary
                    ) {
                        pickSecondary(track.streamIndex)
                    }
                }
            }
        }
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
    @ViewBuilder private var styleChoices: some View {
        let palette = palette
        let style = player.subtitleStyle
        let chosen = info?.subtitles.first { $0.streamIndex == info?.subtitleStreamIndex }
        PanelHeading(MavioStrings.subtitleStyleTitle)
        HStack(spacing: 6) {
            Text(MavioStrings.subtitleStyleSize).type(MavioTypography.standard.callout).foregroundStyle(
                palette.inkPrimary)
            Spacer()
            ForEach(
                [(-1, MavioStrings.subtitleStyleSmaller, "−"), (1, MavioStrings.subtitleStyleLarger, "+")], id: \.0
            ) {
                step in
                Button {
                    restyle(\.size, style.stepped(step.0))
                } label: {
                    Text(step.2).type(MavioTypography.standard.callout).fontWeight(.semibold)
                        .foregroundStyle(palette.inkPrimary).frame(width: 40, height: 32)
                        .background(palette.tileSurface, in: .capsule)
                }
                .buttonStyle(.plain)
                .accessibilityLabel(step.1)
                .disabled(style.stepped(step.0) == style.size)
                if step.0 < 0 {
                    Text("\(Int((style.size * 100).rounded()))%").type(MavioTypography.standard.footnote)
                        .monospacedDigit().foregroundStyle(palette.inkSecondary).frame(minWidth: 48)
                }
            }
        }
        .padding(.horizontal, 10)
        .frame(minHeight: 40)
        if let format = chosen?.format.lowercased(), format == "ass" || format == "ssa" {
            PanelHeading(MavioStrings.subtitleStyleAssOverride)
            ForEach(SubtitleStyle.ASSOverride.all, id: \.self) { override in
                PanelChoice(label: override.label, checked: style.assOverride == override) {
                    restyle(\.assOverride, override)
                }
            }
        }
    }

    /// Changes a part of the subtitle style, drawn at once and saved where it is kept.
    private func restyle<V>(_ key: WritableKeyPath<SubtitleStyle, V>, _ value: V) {
        player.subtitleStyle[keyPath: key] = value
        let style = player.subtitleStyle
        poke()
        Task { try? await style.save(model.client) }
    }

    /// The languages the search offers besides the profile's: the
    /// device's, English and the audio's.
    private var searchLanguages: [String] {
        SubtitleSearch.languages((source?.audio ?? []).map(\.language))
    }

    /// The providers' subtitles of the item, as the web player's: back to
    /// the tracks, the languages to search in, and what was found, best
    /// first, each downloaded with its button, then played.
    @ViewBuilder private func searchContent(_ search: SubtitleSearch) -> some View {
        let palette = palette
        Button {
            searching = false
            poke()
        } label: {
            Label {
                Text(MavioStrings.playerSubtitles)
            } icon: {
                Icon("back", size: 18)
            }
            .type(MavioTypography.standard.callout).fontWeight(.semibold)
            .foregroundStyle(palette.inkPrimary)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .padding(.horizontal, 10)
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        PanelHeading(MavioStrings.itemsubsLanguage)
        Flow(spacing: 6, lineSpacing: 6) {
            if !search.missing.isEmpty {
                languageChip(MavioStrings.itemsubsWantedLanguages, "", search)
            }
            ForEach(searchLanguages, id: \.self) { l in
                languageChip(languageName(l) ?? l, l, search)
            }
        }
        .padding(.horizontal, 10)
        .padding(.bottom, MavioSpacing.s8)
        if search.transcribable {
            HStack(spacing: MavioSpacing.s8) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(MavioStrings.itemsubsTranscribe)
                        .type(MavioTypography.standard.callout).fontWeight(.medium)
                        .foregroundStyle(palette.inkPrimary)
                    if case .failed(let reason) = search.transcription {
                        Text(reason).type(MavioTypography.standard.caption)
                            .foregroundStyle(MavioColors.dark.danger)
                    } else if search.cloud {
                        Text(MavioStrings.itemsubsTranscribeCloud).type(MavioTypography.standard.caption)
                            .foregroundStyle(palette.inkMuted)
                    }
                }
                Spacer(minLength: 0)
                let state = search.transcription
                Button {
                    Task { _ = await search.transcribe() }
                } label: {
                    Text(
                        state == .done
                            ? MavioStrings.itemsubsTranslationQueued
                            : state == .busy ? "…" : MavioStrings.itemsubsTranscribe
                    )
                    .type(MavioTypography.standard.footnote).fontWeight(.semibold)
                    .foregroundStyle(palette.inkPrimary)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                    .background(state == .done ? palette.tileSurface : palette.selectedSurface, in: Capsule())
                }
                .buttonStyle(.plain)
                .disabled(state == .busy || state == .done)
            }
            .padding(.horizontal, 10)
            .padding(.bottom, MavioSpacing.s8)
        }
        ForEach(search.failedProviders, id: \.self) { provider in
            searchLine(MavioStrings.itemsubsProviderFailed(provider: provider), danger: true)
        }
        if let failure = search.failure { searchLine(failure, danger: true) }
        if search.busy {
            HStack(spacing: MavioSpacing.s8) {
                ProgressView().controlSize(.small)
                searchLine(MavioStrings.itemsubsSearching, danger: false)
            }
            .padding(.leading, 10)
        } else if search.results?.isEmpty == true, search.failure == nil {
            searchLine(MavioStrings.itemsubsNoResults, danger: false)
        }
        ForEach(search.results ?? [], id: \.self) { r in
            SearchResultRow(result: r, state: search.download(of: r)) {
                Task {
                    if let path = await search.download(r) { downloaded(path) }
                }
            }
        }
    }

    private func languageChip(_ label: String, _ language: String, _ search: SubtitleSearch) -> some View {
        let on = search.language == language
        let palette = palette
        return Button {
            search.language = language
            poke()
        } label: {
            Text(label)
                .type(MavioTypography.standard.footnote).fontWeight(.semibold)
                .foregroundStyle(on ? palette.onFocus : palette.inkSecondary)
                .padding(.horizontal, MavioSpacing.s12)
                .frame(height: 32)
                .background(on ? palette.focusSurface : palette.tileSurface, in: .capsule)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private func searchLine(_ text: String, danger: Bool) -> some View {
        Text(text)
            .type(MavioTypography.standard.footnote)
            .foregroundStyle(danger ? theme.colors.danger : palette.inkMuted)
            .padding(.horizontal, danger ? 10 : 0)
            .padding(.vertical, 2)
    }

    /// A subtitle downloaded from the search plays once the item's streams
    /// have it: playback starts again with it where it is.
    private func downloaded(_ path: String) {
        let itemId = request.itemId
        Task {
            let extras = await model.itemExtras(serverId: request.serverId, itemId: itemId)
            guard itemId == request.itemId else { return }
            searching = false
            guard let index = extras.subtitleStream(source: info?.mediaSourceId, path: path) else { return }
            subtitle = index
            restart()
        }
    }

    @ViewBuilder private func panelContent(_ tab: PlayerPanel) -> some View {
        switch tab {
        case .audio:
            if request.file == nil {
                ForEach(source?.audio ?? [], id: \.index) { stream in
                    PanelChoice(
                        label: audioLabel(stream), detail: audioDetail(stream),
                        checked: stream.index == info?.audioStreamIndex
                    ) {
                        audio = stream.index
                        restart()
                    }
                }
            }
        case .speed:
            speeds
        case .subtitles:
            if searching, let search {
                searchContent(search)
            } else {
                subtitleChoices
            }
        case .quality:
            ForEach(PlaybackQuality.allCases, id: \.self) { q in
                PanelChoice(label: q.label, checked: q == quality) {
                    guard q != quality else { return }
                    quality = q
                    restart()
                }
            }
        case .info:
            if let info {
                VStack(alignment: .leading, spacing: MavioSpacing.s16) {
                    PanelFact(MavioStrings.playerMethod, method(info.kind))
                    if let source {
                        PanelFact(
                            MavioStrings.playerSource,
                            [source.name, source.container?.split(separator: ",").first.map { $0.uppercased() }]
                                .compactMap(\.self).joined(separator: " · "))
                    }
                    VStack(alignment: .leading, spacing: 2) {
                        if let url = URL(string: info.url) {
                            PanelAction(MavioStrings.playerOpenExternal, icon: "external") { openURL(url) }
                        }
                        PanelAction(MavioStrings.playerCopyLink, icon: "copy") {
                            UIPasteboard.general.string = info.url
                        }
                    }
                }
                .padding(.horizontal, 10)
                .padding(.top, MavioSpacing.s4)
            }
        }
    }

    private func method(_ kind: PlayKind) -> String {
        switch kind {
        case .directPlay: MavioStrings.playerDirectPlay
        case .directStream: MavioStrings.playerDirectStream
        case .transcode: MavioStrings.playerTranscode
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

    private func audioLabel(_ stream: AudioStream) -> String {
        trackName(language: stream.language, title: stream.title, index: stream.index)
    }

    private func audioDetail(_ stream: AudioStream) -> String {
        let channels: String? =
            switch stream.channels {
            case 0: nil
            case 1: "Mono"
            case 2: "Stereo"
            case 6: "5.1"
            case 8: "7.1"
            default: "\(stream.channels) ch"
            }
        return [stream.codec.uppercased(), channels].compactMap { $0 }.joined(separator: " · ")
    }
}

/// The tabs of the player's panel.
enum PlayerPanel: CaseIterable, Identifiable {
    case speed, subtitles, audio, quality, info

    /// The tabs the settings' button opens.
    static let settings: [PlayerPanel] = [.audio, .quality, .info]

    var id: Self { self }

    var title: String {
        switch self {
        case .speed: MavioStrings.playerSpeed
        case .audio: MavioStrings.playerAudio
        case .subtitles: MavioStrings.playerSubtitles
        case .quality: MavioStrings.playerQuality
        case .info: MavioStrings.playerInfo
        }
    }
}

/// The panel over the player's lower right: its tabs over the choices of
/// the one shown, in glass.
private struct PanelView<Content: View>: View {
    @Binding var tab: PlayerPanel
    let tabs: [PlayerPanel]
    let width: CGFloat
    @ViewBuilder let content: (PlayerPanel) -> Content
    @Environment(\.playerPalette) private var palette

    var body: some View {
        VStack(spacing: 0) {
            if tabs.count > 1 {
                HStack(spacing: 2) {
                    ForEach(tabs) { t in
                        Button {
                            tab = t
                        } label: {
                            Text(t.title)
                                .type(MavioTypography.standard.footnote).fontWeight(.semibold)
                                .foregroundStyle(t == tab ? palette.inkPrimary : palette.inkMuted)
                                .frame(maxWidth: .infinity, minHeight: 32)
                                .background(t == tab ? palette.selectedSurface : .clear, in: .capsule)
                                .contentShape(.capsule)
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(t == tab ? .isSelected : [])
                    }
                }
                .padding(3)
                .background(palette.tileSurface, in: .capsule)
                .padding(MavioSpacing.s12)
            } else {
                Text(tab.title)
                    .type(MavioTypography.standard.headline)
                    .foregroundStyle(palette.inkPrimary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, MavioSpacing.s16 + 2)
                    .padding(.top, MavioSpacing.s16)
                    .padding(.bottom, MavioSpacing.s8)
                    .accessibilityAddTraits(.isHeader)
            }
            // A long list opens at its chosen entry.
            ViewThatFits(in: .vertical) {
                list
                ScrollViewReader { proxy in
                    ScrollView { list }
                        .scrollIndicators(.hidden)
                        .task(id: tab) { proxy.scrollTo(PanelChoice.chosen, anchor: .center) }
                }
            }
        }
        .frame(width: width)
        .background(palette.glass, in: RoundedRectangle(cornerRadius: 18))
        .overlay(RoundedRectangle(cornerRadius: 18).strokeBorder(palette.glassBorder))
        .environment(\.colorScheme, .dark)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(MavioStrings.playerOptions)
    }

    private var list: some View {
        VStack(alignment: .leading, spacing: 2) { content(tab) }
            .padding(.horizontal, MavioSpacing.s8)
            .padding(.bottom, MavioSpacing.s12)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A choice of the panel, checked when it is the current one.
private struct PanelChoice: View {
    /// The identity of the checked choice, which the panel scrolls to.
    static let chosen = "chosen"

    let label: String
    var detail: String? = nil
    let checked: Bool
    let action: () -> Void
    @Environment(\.playerPalette) private var palette

    var body: some View {
        Button(action: action) {
            HStack(spacing: MavioSpacing.s12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(label).type(MavioTypography.standard.callout)
                        .foregroundStyle(checked ? palette.inkPrimary : palette.inkSecondary)
                    if let detail, !detail.isEmpty {
                        Text(detail).type(MavioTypography.standard.footnote).foregroundStyle(palette.inkMuted)
                    }
                }
                Spacer(minLength: 0)
                if checked { Icon("check", size: 18).foregroundStyle(palette.accentBorder) }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, MavioSpacing.s8)
            .frame(minHeight: 44)
            .background(checked ? palette.selectedSurface : .clear, in: .rect(cornerRadius: 10))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(checked ? .isSelected : [])
        .id(checked ? Self.chosen : label)
    }
}

/// A subtitle the search found: its release name, its details, what it
/// does not match, and its download's button or state.
private struct SearchResultRow: View {
    let result: Mavio_Acquisition_V1_ScoredSubtitle
    let state: SubtitleSearch.Download?
    let download: () -> Void
    @Environment(\.theme) private var theme
    @Environment(\.playerPalette) private var palette

    var body: some View {
        HStack(alignment: .top, spacing: MavioSpacing.s12) {
            VStack(alignment: .leading, spacing: 2) {
                Text(SubtitleSearch.name(result)).type(MavioTypography.standard.callout).lineLimit(2)
                Text(SubtitleSearch.detail(result))
                    .type(MavioTypography.standard.footnote).foregroundStyle(palette.inkMuted)
                if !result.notMatched.isEmpty {
                    Text(MavioStrings.itemsubsNotMatched(fields: result.notMatched.joined(separator: ", ")))
                        .type(MavioTypography.standard.footnote).foregroundStyle(palette.inkMuted)
                }
                if result.blocklisted {
                    Text(MavioStrings.itemsubsBlocklisted)
                        .type(MavioTypography.standard.footnote).foregroundStyle(theme.colors.danger)
                }
                if case .failed(let reason) = state {
                    Text(reason).type(MavioTypography.standard.footnote).foregroundStyle(theme.colors.danger)
                }
            }
            Spacer(minLength: 0)
            switch state {
            case .busy:
                ProgressView().controlSize(.small).frame(width: 32, height: 32)
            case .done:
                Icon("check", size: 18)
                    .frame(width: 32, height: 32)
                    .accessibilityLabel(MavioStrings.itemsubsDownloaded)
            default:
                Button(action: download) {
                    Icon("downloads", size: 18)
                        .frame(width: 32, height: 32)
                        .background(palette.tileSurface, in: .circle)
                        .contentShape(.circle)
                }
                .buttonStyle(.plain)
                .disabled(!result.hasLanguage)
                .accessibilityLabel(MavioStrings.itemsubsDownload)
            }
        }
        .foregroundStyle(palette.inkPrimary)
        .padding(.horizontal, 10)
        .padding(.vertical, MavioSpacing.s8)
    }
}

/// A heading between the panel's choices.
private struct PanelHeading: View {
    let text: String
    @Environment(\.playerPalette) private var palette
    init(_ text: String) { self.text = text }

    var body: some View {
        Text(text.uppercased())
            .type(MavioTypography.standard.caption).fontWeight(.semibold)
            .foregroundStyle(palette.inkMuted)
            .padding(.horizontal, 10)
            .padding(.top, MavioSpacing.s12)
            .padding(.bottom, MavioSpacing.s4)
            .accessibilityAddTraits(.isHeader)
    }
}

/// A fact of the panel's Info: its label over its value.
private struct PanelFact: View {
    let label: String
    let value: String
    @Environment(\.playerPalette) private var palette
    init(_ label: String, _ value: String) { (self.label, self.value) = (label, value) }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label).type(MavioTypography.standard.footnote).foregroundStyle(palette.inkMuted)
            Text(value).type(MavioTypography.standard.callout).foregroundStyle(palette.inkPrimary)
        }
    }
}

/// An action of the panel's Info.
private struct PanelAction: View {
    let label: String
    let icon: String
    let action: () -> Void
    @Environment(\.playerPalette) private var palette
    init(_ label: String, icon: String, action: @escaping () -> Void) {
        (self.label, self.icon, self.action) = (label, icon, action)
    }

    var body: some View {
        Button(action: action) {
            Label {
                Text(label)
            } icon: {
                Icon(icon, size: 18)
            }
            .type(MavioTypography.standard.callout)
            .foregroundStyle(palette.inkPrimary)
            .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
            .padding(.horizontal, 10)
            .background(palette.tileSurface, in: .rect(cornerRadius: 10))
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }
}

/// The system's AirPlay picker.
struct RoutePicker: UIViewRepresentable {
    var tint: UIColor = UIColor(PlayerPalette.sdr.inkPrimary)

    func makeUIView(context: Context) -> AVRoutePickerView {
        let view = AVRoutePickerView()
        view.tintColor = tint
        view.prioritizesVideoDevices = true
        return view
    }

    func updateUIView(_ view: AVRoutePickerView, context: Context) {
        view.tintColor = tint
    }
}
