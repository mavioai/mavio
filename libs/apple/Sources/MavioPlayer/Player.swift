import AVFoundation
import AVKit
import AetherEngine
import CoreImage
import MediaAccessibility
import Observation

/// What the player's controls ask instead of the player while it follows a
/// SyncPlay group: playing, pausing and seeking go to the group, which
/// tells the player when to.
@MainActor
public protocol PlayerGroup: AnyObject {
    /// Asks the group to play.
    func unpause()
    /// Asks the group to pause.
    func pause()
    /// Asks the group to move to a position, in seconds.
    func seek(to seconds: TimeInterval)
}

/// Plays media on one of the two engines behind one interface, which the
/// apps' controls drive.
@MainActor
@Observable
public final class Player {
    /// The engine playing, unset before a load.
    public private(set) var engine: PlayerEngine?
    /// AVPlayer, when it plays.
    public private(set) var avPlayer: AVPlayer?
    /// AetherEngine, when it plays.
    public private(set) var aether: AetherEngine?
    /// The position, in seconds.
    public private(set) var currentTime: TimeInterval = 0
    /// The duration, in seconds; 0 until known.
    public private(set) var duration: TimeInterval = 0
    /// Whether it plays.
    public private(set) var isPlaying = false
    /// Whether it waits for data.
    public private(set) var isBuffering = false
    /// Whether it played to the end.
    public private(set) var ended = false
    /// Why it failed.
    public private(set) var failure: String?
    /// Whether a seek is under way, from its start until the frame of its
    /// time is there: the subtitles hide, so that they never run ahead of
    /// the picture.
    public private(set) var isSeekPending = false
    /// Whether the picture hides behind the activity indicator: a seek that
    /// has not landed within a beat, so that one within what is buffered
    /// does not flash, hides the old frame until the new one is there.
    public private(set) var seekHidesPicture = false
    /// The speed.
    public private(set) var rate: Float = 1
    /// The volume, from 0 to 1, kept from one item to the next.
    public private(set) var volume: Float = 1
    /// Whether the sound is muted, kept from one item to the next.
    public private(set) var isMuted = false
    /// How much later the subtitles AetherEngine hands over show, in
    /// seconds.
    public var subtitleOffset: TimeInterval = 0
    /// How much later the sound comes than the picture, in seconds, on
    /// AetherEngine.
    public private(set) var audioOffset: TimeInterval = 0
    /// The unique ID of the audio device AVPlayer plays to, nil for the
    /// system's.
    public private(set) var audioDevice: String?
    /// AetherEngine's subtitle cues, which the overlay draws.
    public private(set) var cues: [SubtitleCue] = []
    /// The source time the cues are drawn against.
    public private(set) var cueTime: TimeInterval = 0
    /// The secondary subtitle drawn under the subtitle chosen; nil for none.
    public var secondary: (any SecondaryLines)?
    /// The renderer of the ASS track AetherEngine shows, which draws it in
    /// its styles with the cues' event lines added; nil for other tracks,
    /// whose cues the overlay draws itself.
    public private(set) var styledSubtitles: ASSRenderer?
    /// The picture at the position AetherEngine moved to while paused, which
    /// its display shows only once it plays again; nil otherwise.
    public private(set) var still: CGImage?
    /// AetherEngine's picture size, in square pixels; zero until known.
    public private(set) var videoSize: CGSize = .zero
    /// Coordinates mutually exclusive Music audio and inline MV playback surfaces,
    /// ±5s handoff timestamps, and >=15 min Concert full-player routing.
    public let musicCoordinator = MusicPlaybackCoordinator()

    /// Switches the coordinated Music surface (`audio` <-> `mv`) and returns the
    /// synced handoff timestamp in seconds (`0` when duration differs by >5s).
    public func switchMusicSurface(
        to surface: MusicPlaybackCoordinator.Surface,
        fromDuration: TimeInterval,
        toDuration: TimeInterval
    ) -> TimeInterval {
        musicCoordinator.setSurface(surface)
        return MusicPlaybackCoordinator.handoffPosition(
            fromPosition: currentTime,
            fromDuration: fromDuration,
            toDuration: toDuration
        )
    }
    /// The secondary subtitle's line at the time drawn, shifted as the
    /// subtitles are; nil for none.
    public var secondaryLine: String? {
        guard let secondary else { return nil }
        return secondary.text(at: (aether != nil ? cueTime : currentTime - subtitleOffset))
    }
    /// The user's subtitle style, which the overlay, libass and AVPlayer
    /// draw subtitles in.
    public var subtitleStyle = SubtitleStyle() {
        didSet { if subtitleStyle != oldValue { applySubtitleStyle() } }
    }
    /// The subtitle style drawn: the user's, or the system's caption style
    /// while it is followed.
    public private(set) var drawnSubtitleStyle = SubtitleStyle().resolved()
    /// Picture in Picture of AVPlayer's layer, once the surface made it.
    public var pictureInPicture: AVPictureInPictureController?
    /// The SyncPlay group the player follows, which its controls, Now
    /// Playing's and the remote's ask instead, its speed staying the
    /// group's; nil while it plays on its own.
    public var group: (any PlayerGroup)?
    /// The server's thumbnail sheets of what plays, which the scrubber's
    /// pictures come from first; the app sets them with each item.
    @ObservationIgnored public var trickplay: TrickplaySheets?
    /// Now Playing and the remote commands, which the app gives the item.
    @ObservationIgnored public private(set) lazy var nowPlaying = NowPlaying(player: self)

    @ObservationIgnored private var poll: Task<Void, Never>?
    #if os(iOS) || os(macOS)
        /// Picture in Picture while AetherEngine plays.
        @ObservationIgnored private var aetherPictureInPicture: AetherPictureInPicture?
    #endif
    @ObservationIgnored private var endObserver: NSObjectProtocol?
    /// AVPlayer's frames, for the frame shown now.
    @ObservationIgnored private var videoOutput: AVPlayerItemVideoOutput?
    /// The file AVPlayer plays directly, whose pictures the scrubber shows.
    @ObservationIgnored private var thumbnails: Thumbnails?
    /// The still being fetched after a paused seek.
    @ObservationIgnored private var stillTask: Task<Void, Never>?
    /// The script header the styled renderer was made for.
    @ObservationIgnored private var styledHeader: String?
    /// The cues the styled renderer has, by their ID and start.
    @ObservationIgnored private var styledCues: Set<StyledCue> = []
    /// What plays, which a recovery loads again.
    @ObservationIgnored private var media: Media?
    /// Whether what plays has played, after which a failure is recovered
    /// from rather than taken for media the engine refuses.
    @ObservationIgnored private var played = false
    /// The recoveries in a row, and the position of the last.
    @ObservationIgnored private var recoveries = 0
    @ObservationIgnored private var recoveredAt = -TimeInterval.infinity
    /// Whether it is to play rather than stay paused, which a recovery
    /// keeps.
    @ObservationIgnored private var wantsPlay = true
    /// The seek under way, which a newer one replaces.
    @ObservationIgnored private var seekID = 0

    /// A player with nothing loaded.
    public init() {
        // The system's caption style followed as it changes.
        captionObserver = NotificationCenter.default.addObserver(
            forName: Notification.Name(kMACaptionAppearanceSettingsChangedNotification as String), object: nil,
            queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                guard let self, self.subtitleStyle.followSystem else { return }
                self.applySubtitleStyle()
            }
        }
    }

    @ObservationIgnored private var captionObserver: NSObjectProtocol?

    /// Draws the subtitles in the subtitle style anew: the overlay's, the
    /// ASS track's and AVPlayer's.
    private func applySubtitleStyle() {
        drawnSubtitleStyle = subtitleStyle.resolved()
        styledSubtitles?.setStyle(subtitleStyle)
        avPlayer?.currentItem?.textStyleRules = Self.textStyleRules(subtitleStyle)
    }

    /// AVPlayer's rules of a subtitle style; none while the system's, which
    /// AVPlayer follows itself, is followed.
    static func textStyleRules(_ style: SubtitleStyle) -> [AVTextStyleRule]? {
        guard !style.followSystem else { return nil }
        let argb = { (rgba: UInt32) -> [CGFloat] in
            [rgba & 0xFF, rgba >> 24 & 0xFF, rgba >> 16 & 0xFF, rgba >> 8 & 0xFF].map { CGFloat($0) / 255 }
        }
        let edge: CFString =
            switch style.edge {
            case .none: kCMTextMarkupCharacterEdgeStyle_None
            case .outline: kCMTextMarkupCharacterEdgeStyle_Uniform
            case .raised: kCMTextMarkupCharacterEdgeStyle_Raised
            case .depressed: kCMTextMarkupCharacterEdgeStyle_Depressed
            case .shadow, .dropShadow: kCMTextMarkupCharacterEdgeStyle_DropShadow
            }
        var attributes: [String: Any] = [
            kCMTextMarkupAttribute_ForegroundColorARGB as String: argb(style.textColor),
            kCMTextMarkupAttribute_CharacterBackgroundColorARGB as String: argb(style.backgroundColor),
            kCMTextMarkupAttribute_BaseFontSizePercentageRelativeToVideoHeight as String:
                style.size * SubtitleStyle.sizeFraction * 100,
            kCMTextMarkupAttribute_BoldStyle as String: style.bold,
            kCMTextMarkupAttribute_CharacterEdgeStyle as String: edge,
        ]
        let family: CFString? =
            switch style.font {
            case .system: nil
            case .sans: kCMTextMarkupGenericFontName_ProportionalSansSerif
            case .serif: kCMTextMarkupGenericFontName_ProportionalSerif
            case .rounded: kCMTextMarkupGenericFontName_Casual
            case .monospace: kCMTextMarkupGenericFontName_MonospaceSansSerif
            }
        if let family { attributes[kCMTextMarkupAttribute_GenericFontFamilyName as String] = family }
        return AVTextStyleRule(textMarkupAttributes: attributes).map { [$0] }
    }

    /// Plays media, replacing what played.
    public func load(_ media: Media) async {
        recoveries = 0
        recoveredAt = -.infinity
        await start(media)
    }

    private func start(_ media: Media) async {
        teardown()
        self.media = media
        played = false
        wantsPlay = true
        ended = false
        failure = nil
        currentTime = media.start
        duration = 0
        isBuffering = true
        #if os(iOS) || os(tvOS)
            try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
            try? AVAudioSession.sharedInstance().setActive(true)
        #endif
        switch media.engine {
        case .avPlayer: await loadAVPlayer(media)
        case .aether: await loadAether(media)
        }
        startPolling()
    }

    private func loadAVPlayer(_ media: Media) async {
        let item = AVPlayerItem(url: media.url)
        item.textStyleRules = Self.textStyleRules(subtitleStyle)
        let output = AVPlayerItemVideoOutput(pixelBufferAttributes: [
            kCVPixelBufferPixelFormatTypeKey as String: kCVPixelFormatType_32BGRA
        ])
        item.add(output)
        videoOutput = output
        let player = AVPlayer(playerItem: item)
        player.allowsExternalPlayback = true
        player.defaultRate = rate
        player.volume = volume
        player.isMuted = isMuted
        #if os(macOS)
            player.audioOutputDeviceUniqueID = audioDevice
        #endif
        avPlayer = player
        engine = .avPlayer
        if media.url.pathExtension.lowercased() != "m3u8" { thumbnails = Thumbnails(asset: item.asset) }
        endObserver = NotificationCenter.default.addObserver(
            forName: AVPlayerItem.didPlayToEndTimeNotification, object: item, queue: .main
        ) { [weak self] _ in
            MainActor.assumeIsolated {
                self?.ended = true
                self?.isPlaying = false
            }
        }
        if media.start > 0 {
            await player.seek(
                to: CMTime(seconds: media.start, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero
            )
        }
        player.play()
        isPlaying = true
        await selectRendition(media.subtitleRendition)
    }

    /// Shows the HLS subtitle rendition in a language, the first when none
    /// matches, or none.
    private func selectRendition(_ language: String?) async {
        guard let item = avPlayer?.currentItem,
            let group = try? await item.asset.loadMediaSelectionGroup(for: .legible)
        else { return }
        guard let language else {
            item.select(nil, in: group)
            return
        }
        let option =
            group.options.first { $0.extendedLanguageTag?.lowercased() == language.lowercased() }
            ?? group.options.first
        item.select(option, in: group)
    }

    private func loadAether(_ media: Media) async {
        do {
            let engine = try AetherEngine()
            engine.volume = isMuted ? 0 : volume
            aether = engine
            self.engine = .aether
            // ASS tracks keep their event lines, which libass draws.
            var options = LoadOptions(preserveASSMarkup: true)
            options.audioDelaySeconds = audioOffset
            _ = try await engine.load(
                url: media.url,
                startPosition: media.start > 0 ? media.start : nil,
                options: options,
                audioSourceStreamIndex: media.audioStream.map(Int32.init)
            )
            if let file = media.subtitleFile {
                let track = engine.addExternalSubtitleTrack(
                    ExternalSubtitleTrack(url: file.url, name: file.title, language: file.language))
                engine.selectSubtitleTrack(index: track.id)
            } else if let stream = media.subtitleStream {
                engine.selectSubtitleTrack(index: stream)
            }
            engine.setRate(rate)
            engine.play()
            isPlaying = true
        } catch is CancellationError {
        } catch {
            failure = error.localizedDescription
        }
    }

    private func startPolling() {
        poll = Task { [weak self] in
            while !Task.isCancelled {
                self?.tick()
                self?.nowPlaying.sync()
                try? await Task.sleep(for: .milliseconds(200))
            }
        }
    }

    private func tick() {
        if let player = avPlayer, let item = player.currentItem {
            let t = player.currentTime().seconds
            if t.isFinite, !isSeeking { currentTime = t }
            let d = item.duration.seconds
            if d.isFinite, d > 0 { duration = d }
            isPlaying = player.timeControlStatus != .paused
            isBuffering =
                player.timeControlStatus == .waitingToPlayAtSpecifiedRate || item.status == .unknown || seekHidesPicture
            let size = item.presentationSize
            if size.width > 0, size.height > 0, size != videoSize { videoSize = size }
            if item.status == .readyToPlay, isPlaying { played = true }
            if item.status == .failed, failure == nil {
                failed(item.error?.localizedDescription ?? "AVPlayer failed")
                return
            }
        } else if let engine = aether {
            if !isSeeking { currentTime = engine.clock.currentTime }
            duration = engine.duration
            cues = engine.subtitleCues
            cueTime = engine.clock.sourceTime - subtitleOffset
            updateStyledSubtitles(engine)
            let size = CGSize(
                width: Double(engine.sourceVideoWidth) * engine.sourceVideoPixelAspectRatio,
                height: Double(engine.sourceVideoHeight))
            if size != videoSize { videoSize = size }
            switch engine.state {
            case .playing:
                isPlaying = true
                played = true
            case .ended:
                isPlaying = false
                ended = true
            case let .error(message):
                isPlaying = false
                if failure == nil {
                    failed(message)
                    return
                }
            default: isPlaying = false
            }
            isBuffering = engine.isBuffering || engine.state == .loading || seekHidesPicture
            #if os(iOS) || os(macOS)
                // A session's layer, once it has one, takes Picture in Picture.
                let layer = AetherPictureInPicture.layer(of: engine)
                if layer !== aetherPictureInPicture?.layer {
                    aetherPictureInPicture = layer == nil ? nil : AetherPictureInPicture(engine: engine)
                    pictureInPicture = aetherPictureInPicture?.controller
                }
            #endif
        }
    }

    @ObservationIgnored private var isSeeking = false

    /// Takes a failure: one after the media played, as a decoder failing on
    /// a frame or the network dropping, loads it again where it was and
    /// plays on; three within ten seconds of the media fail the playback.
    private func failed(_ message: String) {
        if currentTime - recoveredAt > 10 { recoveries = 0 }
        guard played, let media, recoveries < 3 else {
            failure = message
            return
        }
        recoveries += 1
        recoveredAt = currentTime
        var again = media
        again.start = currentTime
        let paused = !wantsPlay
        poll?.cancel()
        poll = nil
        isBuffering = true
        Task { [weak self] in
            // A beat apart, so that a network coming back has a moment.
            try? await Task.sleep(for: .seconds(1))
            guard let self, self.media?.url == media.url, self.failure == nil else { return }
            await self.start(again)
            if paused { self.groupPause() }
        }
    }

    /// Plays, or asks the group to.
    public func play() {
        if let group { group.unpause() } else { groupPlay() }
    }

    /// Plays, as the group says.
    public func groupPlay() {
        clearStill()
        wantsPlay = true
        avPlayer?.play()
        aether?.play()
        isPlaying = true
        #if os(iOS) || os(macOS)
            aetherPictureInPicture?.invalidate()
        #endif
        nowPlaying.sync()
    }

    /// Pauses, or asks the group to.
    public func pause() {
        if let group { group.pause() } else { groupPause() }
    }

    /// Pauses, as the group says.
    public func groupPause() {
        wantsPlay = false
        avPlayer?.pause()
        aether?.pause()
        isPlaying = false
        #if os(iOS) || os(macOS)
            aetherPictureInPicture?.invalidate()
        #endif
        nowPlaying.sync()
    }

    /// Plays or pauses.
    public func toggle() {
        isPlaying ? pause() : play()
    }

    /// Moves to a position, in seconds, or asks the group to.
    public func seek(to seconds: TimeInterval) async {
        if let group {
            group.seek(to: max(0, duration > 0 ? min(seconds, duration) : seconds))
        } else {
            await groupSeek(to: seconds)
        }
    }

    /// Moves to a position, in seconds, as the group says.
    public func groupSeek(to seconds: TimeInterval) async {
        let target = max(0, duration > 0 ? min(seconds, duration) : seconds)
        currentTime = target
        isSeeking = true
        defer { isSeeking = false }
        seekID += 1
        let id = seekID
        isSeekPending = true
        // A seek that has not landed within a beat hides the old frame; one
        // while it is hidden keeps it hidden.
        Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(200))
            guard let self, self.seekID == id, self.isSeekPending else { return }
            self.seekHidesPicture = true
            self.isBuffering = true
        }
        if let player = avPlayer {
            await player.seek(to: CMTime(seconds: target, preferredTimescale: 600))
            await frameShown(of: player)
        }
        if let engine = aether {
            clearStill()
            await engine.seek(to: target)
            if !isPlaying {
                showStill(of: engine, at: target)
                await stillTask?.value
            }
        }
        if seekID == id { (isSeekPending, seekHidesPicture) = (false, false) }
        nowPlaying.sync(force: true)
    }

    /// Waits until AVPlayer has the frame of where it is, or for a while:
    /// a seek lands once its frame is there, not when it is done.
    private func frameShown(of player: AVPlayer) async {
        // Sound alone has no frame to wait for.
        guard let output = videoOutput, let size = player.currentItem?.presentationSize, size != .zero
        else { return }
        for _ in 0..<50 {
            guard player === avPlayer, let item = player.currentItem, item.status != .failed else { return }
            if output.hasNewPixelBuffer(forItemTime: item.currentTime()) { return }
            try? await Task.sleep(for: .milliseconds(30))
        }
    }

    /// A small picture of a position, for the scrubber: from the server's
    /// thumbnail sheets, else AetherEngine's from what it has read, or a
    /// file's that AVPlayer plays directly; nil for HLS on AVPlayer without
    /// sheets and while none is at hand.
    public func thumbnail(at seconds: TimeInterval) async -> CGImage? {
        if let trickplay, let image = await trickplay.thumbnail(at: seconds) { return image }
        if let engine = aether {
            return await engine.scrubThumbnail(atSeconds: seconds, maxWidth: 320)
        }
        return await thumbnails?.image(at: seconds)
    }

    /// The frame shown now, at the video's size, for Live Text and
    /// screenshots; nil while there is none.
    public func frame() async -> CGImage? {
        if let engine = aether {
            let width = max(Int(videoSize.width), 640)
            return await engine.scrubPreviewFrame(atSeconds: currentTime, refined: true, maxWidth: width) {
                false
            }?.image
        }
        guard let output = videoOutput, let item = avPlayer?.currentItem,
            let buffer = output.copyPixelBuffer(forItemTime: item.currentTime(), itemTimeForDisplay: nil)
        else { return nil }
        let image = CIImage(cvPixelBuffer: buffer)
        return CIContext().createCGImage(image, from: image.extent)
    }

    /// Shows the frame at a position AetherEngine moved to while paused, which
    /// its software path draws only once it plays.
    private func showStill(of engine: AetherEngine, at seconds: TimeInterval) {
        let width = max(Int(videoSize.width), 640)
        stillTask = Task { [weak self] in
            let frame = await engine.scrubPreviewFrame(atSeconds: seconds, refined: true, maxWidth: width) {
                false
            }
            guard !Task.isCancelled, let self, !self.isPlaying, let frame else { return }
            self.still = frame.image
        }
    }

    private func clearStill() {
        stillTask?.cancel()
        stillTask = nil
        still = nil
    }

    /// Moves by an offset, in seconds.
    public func skip(by seconds: TimeInterval) async {
        await seek(to: currentTime + seconds)
    }

    /// Plays at a speed, unless it follows a group.
    public func setRate(_ rate: Float) {
        if group == nil { groupRate(rate) }
    }

    /// Plays at a speed a little faster or slower than the group, to keep
    /// up with it.
    public func groupRate(_ rate: Float) {
        self.rate = rate
        if let player = avPlayer {
            player.defaultRate = rate
            if isPlaying { player.rate = rate }
        }
        aether?.setRate(rate)
        nowPlaying.sync()
    }

    /// Sets the volume, from 0 to 1, which unmutes.
    public func setVolume(_ volume: Float) {
        self.volume = min(max(volume, 0), 1)
        isMuted = false
        applyVolume()
    }

    /// Mutes or unmutes the sound.
    public func setMuted(_ muted: Bool) {
        isMuted = muted
        applyVolume()
    }

    /// Whether the subtitles' and the sound's offsets apply: AetherEngine
    /// draws its subtitles and times its sound, AVPlayer does both itself.
    public var canOffset: Bool { aether != nil }

    /// Has the sound come later than the picture by seconds, or earlier.
    public func setAudioOffset(_ seconds: TimeInterval) {
        audioOffset = seconds
        aether?.setAudioDelay(seconds)
    }

    /// Whether the sound's device can be chosen: AVPlayer's can.
    public var canChooseAudioDevice: Bool { avPlayer != nil }

    /// Plays the sound to the device of a unique ID, nil for the system's.
    public func setAudioDevice(_ id: String?) {
        audioDevice = id
        #if os(macOS)
            avPlayer?.audioOutputDeviceUniqueID = id
        #endif
    }

    private func applyVolume() {
        avPlayer?.volume = volume
        avPlayer?.isMuted = isMuted
        aether?.volume = isMuted ? 0 : volume
    }

    /// Whether Picture in Picture can start.
    public var canPictureInPicture: Bool {
        AVPictureInPictureController.isPictureInPictureSupported() && pictureInPicture != nil
    }

    /// Starts or stops Picture in Picture.
    public func togglePictureInPicture() {
        guard let pip = pictureInPicture else { return }
        if pip.isPictureInPictureActive {
            pip.stopPictureInPicture()
        } else {
            pip.startPictureInPicture()
        }
    }

    /// Stops playing and lets the engine go.
    public func stop() {
        teardown()
        media = nil
        nowPlaying.end()
    }

    /// Makes the styled renderer of the track AetherEngine shows when it is
    /// ASS, with the fonts the file attaches, and adds the cues it lacks.
    private func updateStyledSubtitles(_ engine: AetherEngine) {
        // An embedded track carries its header; an external one's is the
        // sidecar's, which the engine may keep after another track is chosen.
        let track = engine.activeSubtitleTrackIndex.flatMap { index in
            engine.subtitleTracks.first { $0.id == index }
        }
        let header =
            !engine.isSubtitleActive
            ? nil
            : track.map { $0.isExternal ? engine.sidecarASSHeader : $0.assHeader } ?? engine.sidecarASSHeader
        if header != styledHeader {
            styledHeader = header
            styledCues = []
            let fonts = Dictionary(
                engine.fontAttachments.map { ($0.filename, $0.data) }, uniquingKeysWith: { first, _ in first })
            styledSubtitles = header.flatMap { ASSRenderer(header: $0, fonts: fonts) }
            styledSubtitles?.setStyle(subtitleStyle)
        }
        guard let styledSubtitles else { return }
        for cue in cues where styledCues.insert(StyledCue(id: cue.id, start: cue.startTime)).inserted {
            styledSubtitles.add(cue: cue)
        }
    }

    private func teardown() {
        poll?.cancel()
        poll = nil
        if let endObserver { NotificationCenter.default.removeObserver(endObserver) }
        endObserver = nil
        videoOutput = nil
        avPlayer?.pause()
        avPlayer?.replaceCurrentItem(with: nil)
        avPlayer = nil
        pictureInPicture = nil
        #if os(iOS) || os(macOS)
            aetherPictureInPicture = nil
        #endif
        aether?.stop()
        aether = nil
        engine = nil
        cues = []
        clearStill()
        thumbnails = nil
        (styledSubtitles, styledHeader, styledCues) = (nil, nil, [])
        videoSize = .zero
        isPlaying = false
        (isSeekPending, seekHidesPicture) = (false, false)
    }
}

/// A cue the styled renderer has: its ID, which a new decoder may give
/// again, with its start.
private struct StyledCue: Hashable {
    let id: Int
    let start: TimeInterval
}

/// The pictures of a file AVPlayer plays directly, for the scrubber, within
/// two seconds of where they are asked for. The generator answers on a
/// queue of its own, so one is shared across requests.
private final class Thumbnails: @unchecked Sendable {
    private let generator: AVAssetImageGenerator

    init(asset: AVAsset) {
        generator = AVAssetImageGenerator(asset: asset)
        generator.appliesPreferredTrackTransform = true
        generator.maximumSize = CGSize(width: 320, height: 320)
        let tolerance = CMTime(seconds: 2, preferredTimescale: 600)
        (generator.requestedTimeToleranceBefore, generator.requestedTimeToleranceAfter) = (tolerance, tolerance)
    }

    func image(at seconds: TimeInterval) async -> CGImage? {
        try? await generator.image(at: CMTime(seconds: seconds, preferredTimescale: 600)).image
    }
}
