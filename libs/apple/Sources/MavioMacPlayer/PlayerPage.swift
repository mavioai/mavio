#if os(macOS)
    import AppKit
    import MavioCommon
    import MavioMac
    import MavioPlayer

    /// The player of a window of its own (docs/clients.md §4.4, §6.6): the
    /// picture, and over it while the pointer moves or the playback is paused
    /// a controller of the title, the timeline, play and pause, seeking, the
    /// next episode, the Watch Together group's chip while the player
    /// follows one, the subtitles, the audio, Picture in Picture and full
    /// screen, with the volume, the speed, and the window floating on top.
    /// Space and K play and pause, left and right and J and L seek, up and
    /// down set the volume and M mutes, [ and ] change the speed and \
    /// resets it, Z and X move the subtitles, S saves a screenshot in the
    /// Pictures folder and ⇧S copies it, F puts the window in full screen
    /// and Escape takes it out; a click plays and pauses, a double click
    /// puts the window in full screen, the wheel and trackpad seek and set
    /// the volume, and a pinch resizes the window. The window keeps the
    /// video's aspect, and a paused picture's text can be selected.
    ///
    /// In television mode (docs/tv.md §7) the controller is the title, the
    /// time and the timeline over a row of tabs — Info, Episodes, Chapters,
    /// Subtitles, Audio, Quality, Speed and More — each opening its panel
    /// of glass above them. On the picture left and right seek, by 10
    /// seconds and by 30 and 60 as the presses go on, landing a second
    /// after the last; select pauses and plays; down shows the controller
    /// and then enters the tabs; up hides it. In the tabs left and right
    /// move among them, the panel following, up and select enter the
    /// panel and down leaves the tabs; in a panel the arrows move among
    /// its tiles and down from its last row returns to its tab. Back
    /// leaves the panel for its tab, then the tabs, then hides the
    /// controller, then closes the player.
    ///
    /// The playback stops, reporting where, as the page leaves its window.
    @MainActor
    final class PlayerPage: Page {
        /// The desktop's menus.
        private enum Picker { case subtitles, audio, speed, quality, info }

        /// What a gesture of the wheel or trackpad changes.
        private enum ScrollAxis { case seek, volume }

        /// What television mode's focus is on: the picture taking the keys,
        /// the tabs, or the open panel.
        private enum TVFocus: Equatable {
            case picture
            case tabs
            case panel
        }

        /// A seek of television mode on its way: where it goes, where it
        /// began, and how far a press moves it.
        private struct Scrub {
            var target: TimeInterval
            var origin: TimeInterval
            var step: TimeInterval
        }

        private let close: @MainActor () -> Void
        private var request: PlayRequest
        private let player = Player()
        private var session: PlaybackSession? { didSet { startReporting() } }
        private var info: PlaybackInfo?
        private var source: Source?
        private var sources: [Source] = []
        private var itemTitle: String
        private var series: String?
        private var next: Episode?
        private var artwork: URL?
        private var audio: Int32?
        private var subtitle: Int32?
        /// The secondary subtitle's stream (docs/clients.md §6.5), -1 for
        /// none; nil until the server picks it by the user's languages.
        private var secondary: Int32?
        /// The quality picked for this playback, over the device's setting.
        private var quality: PlaybackQuality?
        private var failure: String?
        private var triedAether = false
        private var controls = true
        private var controllerShown = true
        private var menuOpen = false
        private var scrubbing: TimeInterval?
        /// Whether a drag of the seek bar paused what played, which plays
        /// on as it ends.
        private var resumeAfterScrub = false
        /// What a gesture of the wheel or trackpad changes, taken at its
        /// start.
        private var scrollAxis: ScrollAxis?
        /// Where the wheel or trackpad seeks to.
        private var scrollTarget: TimeInterval?
        /// Whether the wheel's or trackpad's seek is on its way.
        private var scrollSeeking = false
        /// Whether the gesture seeking has ended, for the playback to go on.
        private var scrollEnded = true
        /// Whether a trackpad's seek paused what played, which plays on as
        /// it ends.
        private var resumeAfterScroll = false
        /// The video's size the window was last fitted to.
        private var fittedSize = CGSize.zero
        /// How far a pinch has gone in full screen, and whether it entered
        /// or left full screen already.
        private var pinch: CGFloat = 0
        private var pinchDone = false
        private var stopped = false
        private var wasPlaying = false
        private var wasBuffering = false
        private var lastFailure: String?
        private var lastEnded = false
        // Television mode's state.
        /// The tab whose panel shows, nil while focus is on the picture.
        private var tvTab: TVTab?
        private var tvFocus = TVFocus.picture
        private var details: Details?
        /// The series' details, for the seasons of the episodes' panel.
        private var seriesDetails: Details?
        /// The season the episodes' panel shows.
        private var season: String?
        private var admin = false
        /// What the server's item tells beyond the details: the credits'
        /// start and the chapters' images.
        private var extras = ItemExtras.none
        /// The providers' subtitle search, for administrators playing a
        /// movie or an episode.
        private var search: SubtitleSearch?
        /// Whether the subtitles' panel shows the search.
        private var searching = false
        private var searchObserver: Observer?
        private var extrasTask: Task<Void, Never>?
        private var searchTask: Task<Void, Never>?
        private var scrub: Scrub?
        private var presses = 0
        private var lastPress = Date.distantPast
        private var commitTask: Task<Void, Never>?
        private var clockTask: Task<Void, Never>?
        /// Whether back dismissed the card of the next episode, which then
        /// does not start at the end.
        private var upNextDismissed = false
        /// Follows the Watch Together group while it plays the item.
        private var follower: GroupFollower?
        private var groupObserver: Observer?

        private var loadTask: Task<Void, Never>?
        private var reportTask: Task<Void, Never>?
        private var hideTask: Task<Void, Never>?
        private var clickTask: Task<Void, Never>?
        private var previewTask: Task<Void, Never>?
        private var stateObserver: Observer?
        private var timeObserver: Observer?

        // MARK: Views

        private let picture: PictureView
        private let liveText = LiveTextView()
        /// Where the paused picture's text was looked for, nil while it plays.
        private var liveTextAt: TimeInterval?
        private let spinner = NSProgressIndicator()
        private let controller = PassThroughView()
        private let statusHolder = PassThroughView()
        private let seriesLabel: NSTextField
        private let titleLabel: NSTextField
        // The desktop's controller.
        private let seekBar = SeekBar()
        private let preview: ScrubPreview
        private let notice: PlayerNotice
        private let muteButton: IconButton
        private let speedButton: IconButton
        private let floatButton: IconButton
        private let qualityButton: IconButton
        private let infoButton: IconButton
        private let tip: PlayerTip
        private let volumeSlider = NSSlider()
        /// The controls the pointer keeps showing while it is over them.
        private var controlsArea: NSView?
        private var previewLeading: NSLayoutConstraint?
        private var previewAbove: NSLayoutConstraint?
        private var previewBelow: NSLayoutConstraint?
        private let elapsedLabel: NSTextField
        private let remainingLabel: NSTextField
        private let playButton: IconButton
        private let nextButton: IconButton
        private let groupButton: MavioButton
        private let subtitlesButton: IconButton
        private let audioButton: IconButton
        private let pictureInPictureButton: IconButton
        // Television mode's controller.
        private let tvShade = ShadeView([(0.5, 0), (0.8, 0.55), (1, 0.9)])
        private let tvPanelShade = ShadeView([(0.2, 0), (0.6, 0.55), (1, 0.9)])
        private let tvTitle: NSTextField
        private let tvSubtitle: NSTextField
        private let tvBadges = NSStackView.horizontal([], spacing: MavioSpacing.s12)
        private let tvTime: NSTextField
        private let tvEnds: NSTextField
        private let tvTimeline: TVTimeline
        private let tvFilmstrip: TVFilmstrip
        private let tvBar = NSStackView.vertical([], spacing: 0)
        private let tvPanel: TVPanel
        private let tvTabs = NSStackView.horizontal([], spacing: MavioSpacing.s8)
        private var tvPills: [TVTabPill] = []
        private let tvChip: TVChip
        private let tvClock: NSTextField
        private let tvUpNext: TVUpNextCard
        private var noticeBottom: NSLayoutConstraint?

        /// The player of request in context; close closes its window.
        init(context: MacContext, request: PlayRequest, close: @escaping @MainActor () -> Void) {
            self.close = close
            self.request = request
            itemTitle = request.title
            let theme = context.theme
            let tv = theme.isTV
            picture = PictureView(player: player)
            let pal = MacPlayerPalette.sdr
            seriesLabel = .label("", theme.fonts.callout, color: pal.inkSecondary)
            titleLabel = .label(request.title, theme.fonts.title2, color: pal.inkPrimary)
            if !tv { titleLabel.font = .systemFont(ofSize: theme.fonts.title2.size, weight: .bold) }
            let digits = NSFont.monospacedDigitSystemFont(ofSize: theme.fonts.footnote.size, weight: .regular)
            elapsedLabel = .label("0:00", theme.fonts.footnote, color: pal.inkSecondary)
            remainingLabel = .label("-0:00", theme.fonts.footnote, color: pal.inkSecondary)
            elapsedLabel.font = digits
            remainingLabel.font = digits
            playButton = IconButton("pause", MavioStrings.playerPause, size: 28) {}
            nextButton = IconButton("next", MavioStrings.playerNextEpisode) {}
            groupButton = MavioButton("", icon: "users", kind: .artworkSecondary, theme: theme)
            subtitlesButton = IconButton("subtitles", MavioStrings.playerSubtitles, fill: false) {}
            audioButton = IconButton("audio", MavioStrings.playerAudio, fill: false) {}
            pictureInPictureButton = IconButton("pictureInPicture", MavioStrings.playerPictureInPicture) {}
            preview = ScrubPreview(theme: theme)
            notice = PlayerNotice(theme: theme)
            muteButton = IconButton("volume", MavioStrings.playerMute) {}
            speedButton = IconButton("speed", MavioStrings.playerSpeed, fill: false) {}
            floatButton = IconButton("pin", MavioStrings.playerFloatOnTop, fill: false) {}
            qualityButton = IconButton("quality", MavioStrings.playerQuality, fill: false) {}
            infoButton = IconButton("info", MavioStrings.playerInfo, fill: false) {}
            tip = PlayerTip(theme: theme)
            tvTitle = .label(request.title, theme.fonts.title1, color: pal.inkPrimary)
            tvTitle.font = .systemFont(ofSize: 40, weight: .bold)
            tvSubtitle = .label("", theme.fonts.headline, color: pal.inkSecondary)
            tvTime = .label("", theme.fonts.title3, color: pal.inkPrimary)
            tvEnds = .label("", theme.fonts.callout, color: pal.inkMuted)
            tvTimeline = TVTimeline(theme: theme)
            tvFilmstrip = TVFilmstrip(theme: theme)
            tvPanel = TVPanel(theme: theme)
            tvChip = TVChip(icon: "users", theme: theme)
            tvClock = .label("", theme.fonts.title3, color: pal.inkSecondary)
            tvClock.font = .monospacedDigitSystemFont(ofSize: 28, weight: .medium)
            let glow = NSShadow()
            glow.shadowColor = .black.withAlphaComponent(0.6)
            glow.shadowBlurRadius = 8
            tvClock.shadow = glow
            tvUpNext = TVUpNextCard(theme: theme)
            super.init(context: context)
        }

        isolated deinit { stop() }

        // MARK: Building

        override func loadView() {
            let root = PlayerRootView()
            root.frame = NSRect(x: 0, y: 0, width: 1280, height: 720)
            root.appearance = NSAppearance(named: .darkAqua)
            root.wantsLayer = true
            root.layer?.backgroundColor = .black
            root.onKey = { [weak self] in self?.key($0) ?? false }
            root.onMove = { [weak self] in
                guard let self, !self.theme.isTV else { return }
                self.poke()
            }
            root.onClick = { [weak self] in self?.clicked($0) }
            root.onExit = { [weak self] in
                guard let self, !self.theme.isTV else { return }
                self.pointerLeft()
            }
            root.onMagnify = { [weak self] in
                guard let self, !self.theme.isTV else { return }
                self.pinched($0)
            }
            root.onScroll = { [weak self] in
                guard let self, !self.theme.isTV else { return }
                self.scrolled($0)
            }
            root.onWindow = { [weak self] window in
                guard let self else { return }
                if let window {
                    window.makeFirstResponder(self.view)
                    if !self.theme.isTV { self.applyFloating() }
                } else {
                    // The window closed, or another video took its place.
                    self.stop()
                }
            }
            view = root
            root.addFilling(picture)
            if !theme.isTV, LiveTextView.isSupported { root.addFilling(liveText) }
            spinner.style = .spinning
            spinner.controlSize = .large
            spinner.isDisplayedWhenStopped = false
            root.addSubview(spinner)
            spinner.center(in: root)
            root.addFilling(controller)
            if theme.isTV { buildTV() } else { buildDesktop() }
            controller.addFilling(statusHolder)
            root.addSubview(notice)
            if theme.isTV {
                // Over the controls while they show, at the bottom left.
                noticeBottom = notice.bottomAnchor.constraint(equalTo: root.bottomAnchor, constant: -54)
                NSLayoutConstraint.activate([
                    noticeBottom!,
                    notice.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 96),
                ])
            } else {
                NSLayoutConstraint.activate([
                    notice.topAnchor.constraint(equalTo: root.topAnchor, constant: 40),
                    notice.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: MavioSpacing.s20),
                ])
            }
        }

        private func buildDesktop() {
            controller.addFilling(
                ShadeView([(0, 0.5), (0.2, 0), (0.6, 0), (1, 0.8)]))
            let titles = NSStackView.vertical([seriesLabel, titleLabel], spacing: MavioSpacing.s2)
            seekBar.onHover = { [weak self] in self?.hover($0, at: $1) }
            seekBar.onScrubStart = { [weak self] in self?.scrubStarted() }
            seekBar.onScrub = { [weak self] in
                self?.scrubbing = $0
                self?.timeChanged()
            }
            seekBar.onScrubEnd = { [weak self] in self?.scrubEnded(at: $0) }
            for label in [elapsedLabel, remainingLabel] {
                label.setContentCompressionResistancePriority(.required, for: .horizontal)
                label.setContentHuggingPriority(.required, for: .horizontal)
            }
            let timeRow = NSStackView.horizontal([elapsedLabel, seekBar, remainingLabel], spacing: MavioSpacing.s12)
            let seekBack = IconButton("seekBack", MavioStrings.playerSeekBack(count: 10)) { [weak self] in
                self?.seek(by: -10)
            }
            let seekForward = IconButton("seekForward", MavioStrings.playerSeekForward(count: 10)) { [weak self] in
                self?.seek(by: 10)
            }
            let fullScreen = IconButton("fullScreen", MavioStrings.playerFullScreen) { [weak self] in
                self?.toggleFullScreen()
            }
            playButton.onPress = { [weak self] in self?.toggle() }
            nextButton.onPress = { [weak self] in self?.playNext() }
            groupButton.onPress = { [weak self] in self?.openGroup() }
            subtitlesButton.onPress = { [weak self] in
                guard let self else { return }
                self.showMenu(.subtitles, from: self.subtitlesButton)
            }
            audioButton.onPress = { [weak self] in
                guard let self else { return }
                self.showMenu(.audio, from: self.audioButton)
            }
            pictureInPictureButton.onPress = { [weak self] in self?.player.togglePictureInPicture() }
            muteButton.onPress = { [weak self] in self?.toggleMute() }
            speedButton.onPress = { [weak self] in
                guard let self else { return }
                self.showMenu(.speed, from: self.speedButton)
            }
            floatButton.onPress = { [weak self] in self?.toggleFloating() }
            qualityButton.onPress = { [weak self] in
                guard let self else { return }
                self.showMenu(.quality, from: self.qualityButton)
            }
            infoButton.onPress = { [weak self] in
                guard let self else { return }
                self.showMenu(.info, from: self.infoButton)
            }
            volumeSlider.controlSize = .small
            volumeSlider.minValue = 0
            volumeSlider.maxValue = 1
            volumeSlider.isContinuous = true
            volumeSlider.refusesFirstResponder = true
            volumeSlider.trackFillColor = MacPlayerPalette.sdr.trackPlayed
            volumeSlider.target = self
            volumeSlider.action = #selector(volumeSlid)
            volumeSlider.setAccessibilityLabel(MavioStrings.playerVolume)
            volumeSlider.widthAnchor.constraint(equalToConstant: 80).isActive = true
            let buttons = NSStackView.horizontal(
                [
                    seekBack, playButton, seekForward, muteButton, volumeSlider, nextButton, groupButton, Spacer(),
                ] + assistantButton() + [
                    speedButton, subtitlesButton, audioButton, qualityButton, infoButton, floatButton,
                    pictureInPictureButton, fullScreen,
                ],
                spacing: MavioSpacing.s16)
            for case let button as IconButton in buttons.arrangedSubviews {
                let press = button.onPress
                button.onPress = { [weak self] in
                    self?.tip.hide()
                    press()
                }
                button.onHover = { [weak self] button, on in
                    if on { self?.tip.show(button.label, above: button) } else { self?.tip.hide() }
                }
            }
            let bottom = NSStackView.vertical([titles, timeRow, buttons], spacing: MavioSpacing.s12)
            controlsArea = bottom
            controller.addSubview(bottom)
            NSLayoutConstraint.activate([
                bottom.leadingAnchor.constraint(equalTo: controller.leadingAnchor, constant: MavioSpacing.s24),
                bottom.trailingAnchor.constraint(equalTo: controller.trailingAnchor, constant: -MavioSpacing.s24),
                bottom.bottomAnchor.constraint(equalTo: controller.bottomAnchor, constant: -MavioSpacing.s20),
                bottom.topAnchor.constraint(greaterThanOrEqualTo: controller.topAnchor, constant: MavioSpacing.s24),
                timeRow.widthAnchor.constraint(equalTo: bottom.widthAnchor),
                buttons.widthAnchor.constraint(equalTo: bottom.widthAnchor),
            ])
            controller.addSubview(preview)
            previewLeading = preview.leadingAnchor.constraint(equalTo: controller.leadingAnchor)
            previewAbove = preview.bottomAnchor.constraint(equalTo: seekBar.topAnchor, constant: -MavioSpacing.s8)
            previewBelow = preview.topAnchor.constraint(equalTo: seekBar.bottomAnchor, constant: MavioSpacing.s8)
            previewLeading?.isActive = true
            previewAbove?.isActive = true
            controller.addSubview(tip)
        }

        private func buildTV() {
            controller.addFilling(tvShade)
            controller.addFilling(tvPanelShade)
            tvPanelShade.isHidden = true
            tvTime.font = .monospacedDigitSystemFont(ofSize: 28, weight: .regular)
            for label in [tvTime, tvEnds] {
                label.setContentCompressionResistancePriority(.required, for: .horizontal)
                label.alignment = .right
            }
            let line = NSStackView.horizontal([tvSubtitle, tvBadges], spacing: MavioSpacing.s12)
            let titles = NSStackView.vertical([tvTitle, line], spacing: MavioSpacing.s4)
            let times = NSStackView.vertical([tvTime, tvEnds], spacing: MavioSpacing.s4, alignment: .trailing)
            let header = NSStackView.horizontal(
                [titles, Spacer(), times], spacing: MavioSpacing.s32, alignment: .bottom)
            tvFilmstrip.isHidden = true
            tvBar.setViews([tvFilmstrip, header, tvTimeline])
            tvBar.setCustomSpacing(MavioSpacing.s24, after: tvFilmstrip)
            for view in [tvFilmstrip, header, tvTimeline] {
                view.widthAnchor.constraint(equalTo: tvBar.widthAnchor).isActive = true
            }
            tvPanel.isHidden = true
            let content = NSStackView.vertical([tvBar, tvPanel, tvTabs], spacing: 0)
            content.setCustomSpacing(MavioSpacing.s20, after: tvPanel)
            content.setCustomSpacing(MavioSpacing.s16, after: tvBar)
            controlsArea = content
            controller.addSubview(content)
            NSLayoutConstraint.activate([
                content.leadingAnchor.constraint(equalTo: controller.leadingAnchor, constant: 96),
                content.trailingAnchor.constraint(equalTo: controller.trailingAnchor, constant: -96),
                content.bottomAnchor.constraint(equalTo: controller.bottomAnchor, constant: -38),
                content.topAnchor.constraint(greaterThanOrEqualTo: controller.topAnchor, constant: 60),
                tvBar.widthAnchor.constraint(equalTo: content.widthAnchor),
                tvPanel.widthAnchor.constraint(equalTo: content.widthAnchor),
                tvPanel.heightAnchor.constraint(lessThanOrEqualTo: controller.heightAnchor, multiplier: 0.58),
                tvClock.topAnchor.constraint(equalTo: controller.topAnchor, constant: 48),
                tvClock.trailingAnchor.constraint(equalTo: controller.trailingAnchor, constant: -96),
            ])
            // The group's chip at the top left, the time of day at the top
            // right, and the card of the next episode at the bottom right.
            tvChip.isHidden = true
            tvUpNext.isHidden = true
            controller.addSubview(tvClock)
            let root = view
            for chip in [tvChip, tvUpNext] as [NSView] { root.addSubview(chip) }
            NSLayoutConstraint.activate([
                tvChip.topAnchor.constraint(equalTo: root.topAnchor, constant: 54),
                tvChip.leadingAnchor.constraint(equalTo: root.leadingAnchor, constant: 96),
                tvClock.topAnchor.constraint(equalTo: root.topAnchor, constant: 48),
                tvClock.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -96),
                tvUpNext.bottomAnchor.constraint(equalTo: root.bottomAnchor, constant: -60),
                tvUpNext.trailingAnchor.constraint(equalTo: root.trailingAnchor, constant: -96),
            ])
            tvUpNext.addGestureRecognizer(NSClickGestureRecognizer(target: self, action: #selector(upNextClicked)))
        }

        @objc private func upNextClicked() { playNext() }

        override func viewDidLoad() {
            super.viewDidLoad()
            let defaults = UserDefaults.standard
            player.setVolume(defaults.object(forKey: DeviceSetting.playerVolume) as? Float ?? 1)
            player.setMuted(defaults.bool(forKey: DeviceSetting.playerMuted))
            player.setAudioOffset(defaults.double(forKey: DeviceSetting.audioOffset))
            updateVolume()
            updateDetails()
            stateObserver = Observer { [weak self] in self?.playerChanged() }
            groupObserver = Observer { [weak self] in
                guard let self else { return }
                _ = self.follower?.group
                self.updateDetails()
            }
            timeObserver = Observer { [weak self] in self?.timeChanged() }
            loadTask = Task { [weak self] in
                guard let self else { return }
                await self.start(at: self.request.start)
            }
            loadExtras()
            Task { [weak self] in
                guard let self, let server = self.model.server(self.request.serverId) else { return }
                self.admin = await self.model.administers(server) ?? false
                self.updateSearch()
                if self.tvTab == .info { self.showPanel() }
            }
            if theme.isTV {
                clockTask = Task { [weak self] in
                    while !Task.isCancelled {
                        self?.tvClock.stringValue = Date.now.formatted(date: .omitted, time: .shortened)
                        try? await Task.sleep(for: .seconds(10))
                    }
                }
            }
        }

        override func viewDidLayout() {
            super.viewDidLayout()
            liftSubtitles()
        }

        override func viewDidAppear() {
            super.viewDidAppear()
            view.window?.makeFirstResponder(view)
        }

        // MARK: Following the player

        /// Follows the player's state: the button, the spinner, the
        /// controller, and the failures and the end, as they come.
        private func playerChanged() {
            let size = player.videoSize
            if size.width > 0, size.height > 0, size != fittedSize {
                Task { [weak self] in self?.fitWindow(to: size) }
            }
            let playing = player.isPlaying
            let buffering = player.isBuffering
            let failed = player.failure
            let ended = player.ended
            pictureInPictureButton.isHidden = theme.isTV || !player.canPictureInPicture
            playButton.set(
                playing ? "pause" : "play", playing ? MavioStrings.playerPause : MavioStrings.playerPlay)
            if buffering && failure == nil { spinner.startAnimation(nil) } else { spinner.stopAnimation(nil) }
            if playing != wasPlaying || buffering != wasBuffering {
                wasBuffering = buffering
                Task { [weak self] in
                    guard let self else { return }
                    self.updateLiveText(at: self.player.currentTime)
                }
            }
            if playing != wasPlaying {
                wasPlaying = playing
                updateController()
                scheduleHide()
            }
            if failed != lastFailure {
                lastFailure = failed
                if let failed { Task { [weak self] in self?.playerFailed(failed) } }
            }
            if ended != lastEnded {
                lastEnded = ended
                if ended { Task { [weak self] in self?.playerEnded() } }
            }
        }

        private func timeChanged() {
            if theme.isTV { updateUpNext() }
            let duration = player.duration
            let position = scrubbing ?? player.currentTime
            updateLiveText(at: position)
            // The time is told only while the controller shows it.
            guard controllerShown else { return }
            if theme.isTV {
                tvTimeChanged()
                return
            }
            elapsedLabel.stringValue = clock(position)
            remainingLabel.stringValue = "-" + clock(max(duration - position, 0))
            guard scrubbing == nil else { return }
            seekBar.set(position: position, duration: duration)
        }

        private func playerFailed(_ message: String) {
            // AVPlayer refused a file the server let it play as it is:
            // AetherEngine plays it instead.
            if player.engine == .avPlayer, let info, !isHLS(info), !triedAether {
                triedAether = true
                Task { [weak self] in
                    guard let self else { return }
                    await self.load(info, start: self.player.currentTime, aether: true)
                }
            } else {
                setFailure(message)
            }
        }

        private func playerEnded() {
            guard !stopped else { return }
            // The group moves on at the end.
            guard follower?.group == nil else { return }
            let autoplayNext = UserDefaults.standard.object(forKey: DeviceSetting.autoplayNext) as? Bool ?? true
            if let next, autoplayNext, !upNextDismissed { play(next) } else { close() }
        }

        /// Shows what the title, the next episode and the tracks are.
        private func updateDetails() {
            if let series, !series.isEmpty {
                seriesLabel.stringValue = series
                seriesLabel.isHidden = false
            } else {
                seriesLabel.isHidden = true
            }
            titleLabel.stringValue = itemTitle
            let hasSubtitles = !(info?.subtitles.isEmpty ?? true)
            let hasAudio = (source?.audio.count ?? 0) > 1
            let group = follower?.group
            nextButton.isHidden = !hasNext
            subtitlesButton.isHidden = !hasSubtitles && search == nil
            audioButton.isHidden = !hasAudio
            groupButton.isHidden = group == nil
            qualityButton.isHidden = request.file != nil
            infoButton.isHidden = info == nil
            if let group { groupButton.title = groupChip(group) }
            seekBar.set(chapters: source?.chapters.map(\.start) ?? [])
            if theme.isTV { updateTV() }
        }

        private func setFailure(_ message: String?) {
            failure = message
            for view in statusHolder.subviews { view.removeFromSuperview() }
            if let message {
                let status = StatusView(
                    icon: "error", title: MavioStrings.stateError, message: message,
                    action: (
                        MavioStrings.actionRetry,
                        { [weak self] in
                            guard let self else { return }
                            self.loadTask = Task { [weak self] in
                                guard let self else { return }
                                await self.start(at: self.player.currentTime)
                            }
                        }
                    ), theme: theme)
                statusHolder.addSubview(status)
                NSLayoutConstraint.activate([
                    status.centerXAnchor.constraint(equalTo: statusHolder.centerXAnchor),
                    status.topAnchor.constraint(equalTo: statusHolder.topAnchor),
                    status.bottomAnchor.constraint(equalTo: statusHolder.bottomAnchor),
                    status.widthAnchor.constraint(lessThanOrEqualToConstant: 480),
                    status.widthAnchor.constraint(lessThanOrEqualTo: statusHolder.widthAnchor),
                ])
                let wide = status.widthAnchor.constraint(equalToConstant: 480)
                wide.priority = .defaultHigh
                wide.isActive = true
                spinner.stopAnimation(nil)
            }
            updateController()
            scheduleHide()
        }

        // MARK: The controller

        /// Shows the controller, and hides it again once nothing happens
        /// for a while.
        private func poke() {
            if !controls {
                controls = true
                updateController()
            }
            scheduleHide()
        }

        private func setControls(_ shown: Bool) {
            controls = shown
            if !shown, theme.isTV, tvTab != nil { leaveTabs() }
            updateController()
            scheduleHide()
        }

        private func updateController() {
            let visible =
                controls || failure != nil || (!theme.isTV && !player.isPlaying) || tvTab != nil || scrub != nil
            if theme.isTV { updateUpNext() }
            guard visible != controllerShown else { return }
            controllerShown = visible
            if !visible { tip.hide() }
            if visible {
                controller.isHidden = false
                timeChanged()
            }
            liftSubtitles()
            nonisolated(unsafe) weak var page = self
            NSAnimationContext.runAnimationGroup { context in
                context.duration = MavioDuration.fast
                context.timingFunction = CAMediaTimingFunction(name: .easeOut)
                controller.animator().alphaValue = visible ? 1 : 0
            } completionHandler: {
                MainActor.assumeIsolated {
                    guard let page, !page.controllerShown else { return }
                    page.controller.isHidden = true
                }
            }
        }

        /// Hides the controller after a while of playing with nothing
        /// happening, unless a menu, the scrubber or the panel is in use.
        private func scheduleHide() {
            hideTask?.cancel()
            guard controls, player.isPlaying, !menuOpen, scrubbing == nil, failure == nil, tvTab == nil, scrub == nil
            else {
                return
            }
            hideTask = Task { [weak self] in
                try? await Task.sleep(for: .seconds(MavioDuration.controlsHide))
                guard !Task.isCancelled, let self else { return }
                if self.pointerOverControls {
                    self.scheduleHide()
                    return
                }
                self.setControls(false)
                if !self.theme.isTV { NSCursor.setHiddenUntilMouseMoves(true) }
            }
        }

        /// Keeps text subtitles above the controls while they show.
        private func liftSubtitles() {
            guard let area = controlsArea else { return }
            let top = picture.convert(area.bounds, from: area).minY
            let room = theme.isTV ? MavioSpacing.s16 : MavioSpacing.s8
            picture.subtitleLift = controllerShown ? max(picture.bounds.height - top + room, 0) : 0
            // Television mode's notice keeps over the controls while they show.
            noticeBottom?.constant = controllerShown ? -max(picture.bounds.height - top + MavioSpacing.s20, 54) : -54
        }

        /// Whether the pointer is over the controls, which stay while it is.
        private var pointerOverControls: Bool {
            guard !theme.isTV, let area = controlsArea, let window = view.window, window.isKeyWindow else {
                return false
            }
            let point = area.convert(window.mouseLocationOutsideOfEventStream, from: nil)
            return area.bounds.contains(point)
        }

        /// The pointer left the window: the controls hide at once while it
        /// plays.
        private func pointerLeft() {
            guard controls, player.isPlaying, !menuOpen, scrubbing == nil, failure == nil else { return }
            hideTask?.cancel()
            setControls(false)
        }

        // MARK: Keys and pointer

        private func key(_ event: NSEvent) -> Bool {
            if !event.modifierFlags.intersection([.command, .control, .option]).isEmpty { return false }
            return theme.isTV ? tvKey(event) : desktopKey(event)
        }

        private func desktopKey(_ event: NSEvent) -> Bool {
            switch event.keyCode {
            case 123: seek(by: -5)
            case 124: seek(by: 5)
            case 126: changeVolume(by: 0.05)
            case 125: changeVolume(by: -0.05)
            case 53:
                guard let window = view.window, window.styleMask.contains(.fullScreen) else { return false }
                window.toggleFullScreen(nil)
            default:
                switch event.charactersIgnoringModifiers?.lowercased() {
                case " ", "k": toggle()
                case "j": seek(by: -10)
                case "l": seek(by: 10)
                case "f": toggleFullScreen()
                case "m": toggleMute()
                case "s": screenshot(copy: event.modifierFlags.contains(.shift))
                case "[": stepRate(up: false)
                case "]": stepRate(up: true)
                case "\\": setRate(1)
                case "z" where player.canOffset: offsetSubtitles(to: player.subtitleOffset - 0.1)
                case "x" where player.canOffset: offsetSubtitles(to: player.subtitleOffset + 0.1)
                default: return false
                }
            }
            return true
        }

        /// The remote's keys (docs/tv.md §7): the arrows, select (Return,
        /// Enter or Space) and back (Escape or Backspace).
        private func tvKey(_ event: NSEvent) -> Bool {
            switch event.keyCode {
            case 123: tvMove(.left)
            case 124: tvMove(.right)
            case 125: tvMove(.down)
            case 126: tvMove(.up)
            case 36, 76, 49: tvSelect()
            case 53, 51: back()
            default: return false
            }
            return true
        }

        /// An arrow: on the picture left and right seek, down shows the
        /// controller and then enters its tabs, up hides it; in the tabs
        /// left and right move among them, up enters the panel and down
        /// leaves them; in the panel focus moves among its tiles.
        private func tvMove(_ direction: FocusDirection) {
            switch tvFocus {
            case .picture:
                switch direction {
                case .left, .right:
                    nudge(direction == .left ? -1 : 1)
                case .down:
                    if scrub != nil {
                        commit()
                    } else if controls, let first = tabs.first {
                        openTab(first)
                    }
                    poke()
                case .up:
                    if scrub != nil {
                        commit()
                        poke()
                    } else if controls, player.isPlaying {
                        setControls(false)
                    } else {
                        poke()
                    }
                }
            case .tabs:
                let tabs = tabs
                switch direction {
                case .left, .right:
                    if let tvTab, let index = tabs.firstIndex(of: tvTab) {
                        let next = index + (direction == .left ? -1 : 1)
                        if tabs.indices.contains(next) { openTab(tabs[next]) }
                    }
                case .up:
                    enterPanel()
                case .down:
                    leaveTabs()
                }
                poke()
            case .panel:
                if !tvPanel.move(direction) {
                    tvPanel.clearFocus()
                    tvFocus = .tabs
                    updateTabs()
                }
                poke()
            }
        }

        /// Select: on the picture it lands a seek, starts the next episode
        /// its card offers, else pauses, showing the controller for as long
        /// as it is paused, and plays on, hiding it; on a tab it enters the
        /// panel; in the panel it picks.
        private func tvSelect() {
            switch tvFocus {
            case .picture:
                if scrub != nil {
                    commit()
                } else if upNextShown, !controls {
                    playNext()
                } else {
                    player.toggle()
                    if player.isPlaying { setControls(false) } else { poke() }
                }
            case .tabs:
                enterPanel()
                poke()
            case .panel:
                tvPanel.activate()
                poke()
            }
        }

        /// Back: a seek returning to where it began, the panel for its tab,
        /// the tabs, the card of the next episode, the controller, and then
        /// the player.
        private func back() {
            if scrub != nil {
                cancelScrub()
            } else if tvFocus == .panel {
                tvPanel.clearFocus()
                tvFocus = .tabs
                updateTabs()
                poke()
            } else if tvFocus == .tabs {
                leaveTabs()
            } else if upNextShown, !controls {
                upNextDismissed = true
                updateUpNext()
            } else if controls, failure == nil {
                setControls(false)
            } else {
                close()
            }
        }

        /// A click plays and pauses, once it is not a double click, which
        /// puts the window in full screen.
        private func clicked(_ count: Int) {
            clickTask?.cancel()
            if count >= 2 {
                toggleFullScreen()
                return
            }
            clickTask = Task { [weak self] in
                try? await Task.sleep(for: .seconds(NSEvent.doubleClickInterval))
                guard !Task.isCancelled, let self else { return }
                self.toggle()
                // The click shows the pointer no more than a move would.
                if !self.controls { NSCursor.setHiddenUntilMouseMoves(true) }
            }
        }

        private func toggle() {
            player.toggle()
            poke()
        }

        private func seek(by seconds: TimeInterval) {
            Task { await player.skip(by: seconds) }
            poke()
        }

        private func toggleFullScreen() {
            view.window?.toggleFullScreen(nil)
        }

        /// The assistant button of the desktop's row, as the web UI's.
        private func assistantButton() -> [NSView] {
            guard let assistant = context.assistant else { return [] }
            let button = AssistantButton(
                assistant: assistant, theme: theme, side: 36, size: 22, color: MacPlayerPalette.sdr.inkPrimary)
            button.toolTip = nil
            button.onHover = { [weak self, weak button] on in
                guard let self, let button else { return }
                if on { self.tip.show(MavioStrings.assistantTitle, above: button) } else { self.tip.hide() }
            }
            return [button]
        }

        // MARK: Offsets, speed and floating

        /// Shows the subtitles seconds later, or earlier.
        private func offsetSubtitles(to seconds: TimeInterval) {
            player.subtitleOffset = (seconds * 10).rounded() / 10
            notice.show("subtitles", "\(MavioStrings.playerSubtitleOffset) \(Self.offsetLabel(player.subtitleOffset))")
        }

        /// Has the sound come seconds later, or earlier, kept for the
        /// next videos as it is the setup's.
        private func offsetAudio(to seconds: TimeInterval) {
            let offset = (seconds * 10).rounded() / 10
            player.setAudioOffset(offset)
            UserDefaults.standard.set(offset, forKey: DeviceSetting.audioOffset)
            notice.show("audio", "\(MavioStrings.playerAudioOffset) \(Self.offsetLabel(offset))")
        }

        private func setRate(_ rate: Float) {
            guard !grouped else { return }
            player.setRate(min(max(rate, 0.25), 4))
            notice.show("speed", Self.rateLabel(player.rate))
        }

        /// Moves the speed to the next of the menu's speeds up or down.
        private func stepRate(up: Bool) {
            let rates: [Float] = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2]
            let rate = player.rate
            let next = up ? rates.first { $0 > rate + 0.01 } : rates.last { $0 < rate - 0.01 }
            setRate(next ?? rate)
        }

        /// Keeps the window above the others, or no longer.
        private func toggleFloating() {
            let floats = !UserDefaults.standard.bool(forKey: DeviceSetting.playerFloats)
            UserDefaults.standard.set(floats, forKey: DeviceSetting.playerFloats)
            applyFloating()
        }

        private func applyFloating() {
            let floats = UserDefaults.standard.bool(forKey: DeviceSetting.playerFloats)
            view.window?.level = floats ? .floating : .normal
            floatButton.set("pin", MavioStrings.playerFloatOnTop, fill: floats)
        }

        private static func offsetLabel(_ seconds: TimeInterval) -> String {
            seconds == 0 ? "0 s" : String(format: "%+.1f s", seconds)
        }

        private static func rateLabel(_ rate: Float) -> String {
            rate == 1 ? "1×" : "\(rate.formatted(.number.precision(.fractionLength(0...2))))×"
        }

        /// How the server plays the item, as the web UI's info says.
        private static func methodLabel(_ kind: PlayKind) -> String {
            switch kind {
            case .directPlay: MavioStrings.playerDirectPlay
            case .directStream: MavioStrings.playerDirectStream
            case .transcode: MavioStrings.playerTranscode
            }
        }

        /// A line of the info menu that tells, not does.
        private static func fact(_ text: String) -> NSMenuItem {
            let item = NSMenuItem(title: text, action: nil, keyEquivalent: "")
            item.isEnabled = false
            return item
        }

        /// The quality picked for this playback, else the device's.
        private var currentQuality: PlaybackQuality {
            quality
                ?? UserDefaults.standard.string(forKey: PlaybackQuality.key).flatMap(PlaybackQuality.init(rawValue:))
                ?? .auto
        }

        // MARK: Live Text and screenshots

        /// Looks for the text of the picture once it stays paused at a
        /// place, and lets it go as it plays or moves.
        private func updateLiveText(at position: TimeInterval) {
            guard !theme.isTV, LiveTextView.isSupported else { return }
            guard !player.isPlaying, !player.isBuffering, player.duration > 0, scrubbing == nil else {
                if liveTextAt != nil {
                    liveTextAt = nil
                    liveText.clear()
                }
                return
            }
            if let at = liveTextAt, abs(at - position) < 0.05 { return }
            liveTextAt = position
            liveText.analyze { [weak self] in await self?.player.frame() }
        }

        /// Saves the picture in the Pictures folder, or copies it.
        private func screenshot(copy: Bool) {
            let name = "\(itemTitle) \(clock(player.currentTime))"
            Task { [weak self] in
                guard let self, let image = await self.player.frame() else { return }
                if copy {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.writeObjects([NSImage(cgImage: image, size: .zero)])
                    self.notice.show("copy", MavioStrings.playerScreenshotCopied)
                    return
                }
                guard let data = NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]),
                    let folder = FileManager.default.urls(for: .picturesDirectory, in: .userDomainMask).first
                else { return }
                let base = name.replacing("/", with: "-").replacing(":", with: ".")
                var url = folder.appending(path: base + ".png")
                var n = 2
                while FileManager.default.fileExists(atPath: url.path(percentEncoded: false)) {
                    url = folder.appending(path: "\(base) \(n).png")
                    n += 1
                }
                do {
                    try data.write(to: url)
                    self.notice.show("photos", MavioStrings.playerScreenshotSaved)
                } catch {
                    self.notice.show("error", error.localizedDescription)
                }
            }
        }

        // MARK: The window

        /// Locks the window to the video's aspect and sizes it: at a pixel
        /// a pixel for its first video, keeping its area for the next,
        /// about its center and within the screen's visible frame.
        private func fitWindow(to size: CGSize) {
            guard let window = view.window, !window.styleMask.contains(.fullScreen) else { return }
            let first = fittedSize == .zero
            fittedSize = size
            window.contentAspectRatio = size
            let current = window.contentRect(forFrameRect: window.frame).size
            var target: CGSize
            if first {
                target = window.convertFromBacking(NSRect(origin: .zero, size: size)).size
            } else {
                let scale = (current.width * current.height / (size.width * size.height)).squareRoot()
                target = CGSize(width: size.width * scale, height: size.height * scale)
            }
            resize(window, to: target)
        }

        /// Resizes the window's content about its center to size, of the
        /// video's aspect, no smaller than the window allows and no larger
        /// than the screen's visible frame.
        private func resize(_ window: NSWindow, to size: CGSize) {
            guard size.width > 0, size.height > 0 else { return }
            var target = size
            if let visible = (window.screen ?? NSScreen.main)?.visibleFrame {
                let most = window.contentRect(forFrameRect: visible).size
                let shrink = min(1, most.width / target.width, most.height / target.height)
                target = CGSize(width: target.width * shrink, height: target.height * shrink)
            }
            let least = window.contentMinSize
            let grow = max(1, least.width / target.width, least.height / target.height)
            target = CGSize(width: (target.width * grow).rounded(), height: (target.height * grow).rounded())
            let old = window.frame
            var frame = window.frameRect(forContentRect: NSRect(origin: .zero, size: target))
            frame.origin = NSPoint(x: old.midX - frame.width / 2, y: old.midY - frame.height / 2)
            if let visible = (window.screen ?? NSScreen.main)?.visibleFrame {
                frame.origin.x = min(max(frame.minX, visible.minX), visible.maxX - frame.width)
                frame.origin.y = min(max(frame.minY, visible.minY), visible.maxY - frame.height)
            }
            window.setFrame(frame, display: true)
        }

        /// A pinch resizes the window about its center; pinching out past
        /// the screen enters full screen, and pinching in full screen
        /// leaves it.
        private func pinched(_ event: NSEvent) {
            guard let window = view.window else { return }
            if event.phase.contains(.began) {
                pinch = 0
                pinchDone = false
            }
            guard !pinchDone, event.phase.intersection([.ended, .cancelled]).isEmpty else { return }
            if window.styleMask.contains(.fullScreen) {
                pinch += event.magnification
                if pinch < -0.15 {
                    pinchDone = true
                    window.toggleFullScreen(nil)
                }
                return
            }
            let current = window.contentRect(forFrameRect: window.frame).size
            let factor = 1 + event.magnification
            let target = CGSize(width: current.width * factor, height: current.height * factor)
            if event.magnification > 0, let visible = window.screen?.visibleFrame {
                let most = window.contentRect(forFrameRect: visible).size
                if current.width >= most.width - 1 || current.height >= most.height - 1 {
                    pinch += event.magnification
                    if pinch > 0.15 {
                        pinchDone = true
                        window.toggleFullScreen(nil)
                    }
                    return
                }
            }
            resize(window, to: target)
        }

        // MARK: The volume

        /// Changes the volume by an amount, unmuting, with a tap of the
        /// trackpad as it reaches all of it.
        private func changeVolume(by amount: Float) {
            let old = player.isMuted ? 0 : player.volume
            let new = min(max(old + amount, 0), 1)
            player.setVolume(new)
            if new == 1, old < 1 {
                NSHapticFeedbackManager.defaultPerformer.perform(.levelChange, performanceTime: .now)
            }
            volumeChanged()
        }

        private func toggleMute() {
            player.setMuted(!player.isMuted)
            volumeChanged()
        }

        @objc private func volumeSlid(_ sender: NSSlider) {
            player.setVolume(Float(sender.doubleValue))
            volumeChanged()
        }

        /// Keeps the volume for the next videos and tells it.
        private func volumeChanged() {
            UserDefaults.standard.set(player.volume, forKey: DeviceSetting.playerVolume)
            UserDefaults.standard.set(player.isMuted, forKey: DeviceSetting.playerMuted)
            updateVolume()
            let level = player.isMuted ? 0 : Double(player.volume)
            notice.show(level == 0 ? "mute" : "volume", "\(Int((level * 100).rounded()))%", level: level)
        }

        private func updateVolume() {
            let muted = player.isMuted || player.volume == 0
            muteButton.set(muted ? "mute" : "volume", muted ? MavioStrings.playerUnmute : MavioStrings.playerMute)
            volumeSlider.doubleValue = player.isMuted ? 0 : Double(player.volume)
        }

        // MARK: The wheel and trackpad

        /// The wheel and trackpad: sideways seeks and up and down sets the
        /// volume, which of them taken at a gesture's start, and over the
        /// seek bar always seeking. A trackpad's seek pauses until the
        /// fingers lift; the momentum after moves nothing.
        private func scrolled(_ event: NSEvent) {
            guard event.momentumPhase.isEmpty else { return }
            let gesture = !event.phase.isEmpty
            if event.phase.contains(.began) { scrollAxis = nil }
            if gesture, !event.phase.intersection([.ended, .cancelled]).isEmpty {
                scrollAxis = nil
                scrollEnded = true
                finishScroll()
                return
            }
            // How the fingers or the wheel moved, whichever way the system scrolls.
            let inverted = event.isDirectionInvertedFromDevice
            let right = Double(inverted ? event.scrollingDeltaX : -event.scrollingDeltaX)
            let up = Double(inverted ? -event.scrollingDeltaY : event.scrollingDeltaY)
            guard right != 0 || up != 0 else { return }
            let overBar =
                controllerShown && seekBar.bounds.contains(seekBar.convert(event.locationInWindow, from: nil))
            if !gesture || scrollAxis == nil {
                scrollAxis = overBar || abs(right) > abs(up) ? .seek : .volume
            }
            let precise = event.hasPreciseScrollingDeltas
            switch scrollAxis {
            case .seek:
                let delta = overBar && abs(up) > abs(right) ? up : right
                if scrollTarget == nil {
                    scrollEnded = !gesture
                    resumeAfterScroll = gesture && player.isPlaying && !grouped
                    if resumeAfterScroll { player.pause() }
                }
                let duration = player.duration
                let target = min(
                    max((scrollTarget ?? player.currentTime) + delta * (precise ? 0.25 : 5), 0),
                    duration > 0 ? duration : .infinity)
                scrollTarget = target
                notice.show(
                    delta >= 0 ? "seekForward" : "seekBack", "\(clock(target)) / \(clock(duration))",
                    level: duration > 0 ? target / duration : nil)
                seekToScrollTarget()
            case .volume:
                changeVolume(by: Float(up) * (precise ? 0.005 : 0.05))
            case nil:
                break
            }
        }

        /// Seeks to where the wheel or trackpad points, one seek at a time,
        /// the last place it pointed to once the one on its way is done.
        private func seekToScrollTarget() {
            guard !scrollSeeking, let target = scrollTarget else { return }
            scrollSeeking = true
            Task { [weak self] in
                guard let self else { return }
                await self.player.seek(to: target)
                self.scrollSeeking = false
                if let latest = self.scrollTarget, latest != target {
                    self.seekToScrollTarget()
                } else {
                    self.finishScroll()
                }
            }
        }

        /// Once the gesture has ended and its seek is done, plays on what
        /// it paused.
        private func finishScroll() {
            guard scrollEnded, !scrollSeeking else { return }
            scrollTarget = nil
            if resumeAfterScroll { player.play() }
            resumeAfterScroll = false
        }

        // MARK: Seeking on the bar

        /// A drag of the seek bar pauses what plays on its own, until it
        /// ends.
        private func scrubStarted() {
            hideTask?.cancel()
            scrubbing = player.currentTime
            resumeAfterScrub = player.isPlaying && !grouped
            if resumeAfterScrub { player.pause() }
        }

        private func scrubEnded(at target: TimeInterval) {
            scrubbing = target
            timeChanged()
            Task { [weak self] in
                guard let self else { return }
                await self.player.seek(to: target)
                self.scrubbing = nil
                if self.resumeAfterScrub { self.player.play() }
                self.resumeAfterScrub = false
                self.timeChanged()
                self.scheduleHide()
            }
        }

        /// Shows over the pointer's time on the seek bar its picture, the
        /// chapter's name and the time, above the bar or, where that does
        /// not fit, below it; nil hides them.
        private func hover(_ time: TimeInterval?, at x: CGFloat) {
            previewTask?.cancel()
            guard let time else {
                preview.isHidden = true
                return
            }
            let chapter = source?.chapters.last { $0.start <= time }?.name
            preview.set(time: time, chapter: chapter)
            if preview.isHidden { preview.set(picture: nil) }
            preview.isHidden = false
            place(preview: x)
            previewTask = Task { [weak self] in
                guard let self else { return }
                let picture = await self.player.thumbnail(at: time)
                guard !Task.isCancelled else { return }
                if let picture {
                    self.preview.set(picture: picture)
                    self.place(preview: x)
                }
            }
        }

        private func place(preview x: CGFloat) {
            controller.layoutSubtreeIfNeeded()
            let size = preview.fittingSize
            let center = seekBar.convert(NSPoint(x: x, y: 0), to: controller).x
            let margin = MavioSpacing.s8
            previewLeading?.constant = min(
                max(center - size.width / 2, margin), max(controller.bounds.width - size.width - margin, margin))
            // The controller is flipped: the bar's top is how much room there is above it.
            let above = seekBar.convert(seekBar.bounds, to: controller).minY - MavioSpacing.s8 >= size.height + margin
            previewAbove?.isActive = above
            previewBelow?.isActive = !above
        }

        // MARK: Tracks

        /// The desktop's menu of the subtitles or the audio, under its
        /// button.
        private func showMenu(_ which: Picker, from button: NSButton) {
            let menu = NSMenu()
            switch which {
            case .subtitles:
                let current = info?.subtitleStreamIndex ?? -1
                menu.addItem(.sectionHeader(title: MavioStrings.playerSubtitles))
                menu.addItem(choice(MavioStrings.playerSubtitlesOff, current < 0) { $0.subtitle = -1 })
                for track in info?.subtitles ?? [] {
                    let label = [
                        trackName(language: track.language, title: track.title, index: track.streamIndex),
                        track.detail,
                    ].joined(separator: " · ")
                    menu.addItem(choice(label, track.streamIndex == current) { $0.subtitle = track.streamIndex })
                }
                addSecondary(to: menu, primary: current)
                if player.canOffset {
                    menu.addItem(.separator())
                    addOffset(to: menu, MavioStrings.playerSubtitleOffset, player.subtitleOffset) {
                        $0.offsetSubtitles(to: $1)
                    }
                }
                addStyle(to: menu, track: info?.subtitles.first { $0.streamIndex == current })
                if search != nil {
                    menu.addItem(.separator())
                    menu.addItem(
                        MenuAction(MavioStrings.playerFindSubtitles + "…") { [weak self] in self?.openSearch() })
                }
            case .audio:
                let current = info?.audioStreamIndex ?? -1
                menu.addItem(.sectionHeader(title: MavioStrings.playerAudio))
                for stream in source?.audio ?? [] {
                    let label = trackLabel(stream.language, stream.title, stream.codec, stream.index)
                    menu.addItem(choice(label, stream.index == current) { $0.audio = stream.index })
                }
                if player.canOffset {
                    menu.addItem(.separator())
                    addOffset(to: menu, MavioStrings.playerAudioOffset, player.audioOffset) {
                        $0.offsetAudio(to: $1)
                    }
                }
                if player.canChooseAudioDevice {
                    menu.addItem(.separator())
                    menu.addItem(.sectionHeader(title: MavioStrings.playerAudioDevice))
                    let current = player.audioDevice
                    let system = MenuAction(MavioStrings.playerAudioDeviceSystem) { [weak self] in
                        self?.player.setAudioDevice(nil)
                    }
                    system.state = current == nil ? .on : .off
                    menu.addItem(system)
                    for device in AudioDevice.outputs() {
                        let item = MenuAction(device.name) { [weak self] in self?.player.setAudioDevice(device.id) }
                        item.state = device.id == current ? .on : .off
                        menu.addItem(item)
                    }
                }
            case .quality:
                let current = currentQuality
                menu.addItem(.sectionHeader(title: MavioStrings.playerQuality))
                for quality in PlaybackQuality.allCases {
                    let item = MenuAction(quality.label) { [weak self] in
                        guard let self, quality != self.currentQuality else { return }
                        self.quality = quality
                        self.restart()
                    }
                    item.state = quality == current ? .on : .off
                    menu.addItem(item)
                }
            case .info:
                guard let info else { return }
                menu.addItem(.sectionHeader(title: MavioStrings.playerMethod))
                menu.addItem(Self.fact(Self.methodLabel(info.kind)))
                if let source {
                    menu.addItem(.sectionHeader(title: MavioStrings.playerSource))
                    menu.addItem(
                        Self.fact(
                            [source.name, source.container?.uppercased()].compactMap(\.self).filter { !$0.isEmpty }
                                .joined(separator: " · ")))
                }
                menu.addItem(.separator())
                let url = info.url
                menu.addItem(
                    MenuAction(MavioStrings.playerOpenExternal) {
                        if let url = URL(string: url) { NSWorkspace.shared.open(url) }
                    })
                menu.addItem(
                    MenuAction(MavioStrings.playerCopyLink) {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(url, forType: .string)
                    })
            case .speed:
                menu.addItem(.sectionHeader(title: MavioStrings.playerSpeed))
                for rate: Float in [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2] {
                    let item = MenuAction(Self.rateLabel(rate)) { [weak self] in self?.setRate(rate) }
                    item.state = rate == player.rate ? .on : .off
                    item.isEnabled = !grouped
                    menu.addItem(item)
                }
            }
            menuOpen = true
            hideTask?.cancel()
            // Above the button, as the controller is at the bottom; AppKit
            // moves it down where there is no room.
            menu.popUp(positioning: nil, at: NSPoint(x: 0, y: -menu.size.height - 4), in: button)
            menuOpen = false
            poke()
        }

        /// An offset's header with its value, and the items moving it a
        /// tenth of a second earlier or later and back to none.
        private func addOffset(
            to menu: NSMenu, _ title: String, _ value: TimeInterval,
            set: @escaping @MainActor (PlayerPage, TimeInterval) -> Void
        ) {
            menu.addItem(.sectionHeader(title: "\(title): \(Self.offsetLabel(value))"))
            menu.addItem(
                MenuAction(MavioStrings.playerOffsetEarlier) { [weak self] in
                    guard let self else { return }
                    set(self, value - 0.1)
                })
            menu.addItem(
                MenuAction(MavioStrings.playerOffsetLater) { [weak self] in
                    guard let self else { return }
                    set(self, value + 0.1)
                })
            let reset = MenuAction(MavioStrings.playerOffsetReset) { [weak self] in
                guard let self else { return }
                set(self, 0)
            }
            reset.isEnabled = value != 0
            menu.addItem(reset)
        }

        /// The secondary subtitle's choices (docs/clients.md §6.5): none or a
        /// text subtitle other than the one at primary, picked without
        /// starting again; a note while that one is bilingual itself.
        private func addSecondary(to menu: NSMenu, primary: Int32) {
            guard let info else { return }
            let tracks = SecondarySubtitles.tracks(info, primary: primary)
            guard !tracks.isEmpty else { return }
            let shown = secondary ?? -1
            menu.addItem(.separator())
            menu.addItem(.sectionHeader(title: MavioStrings.playerSecondarySubtitle))
            if SecondarySubtitles.bilingual(info, primary: primary) {
                let note = NSMenuItem(title: MavioStrings.playerSecondaryBilingual, action: nil, keyEquivalent: "")
                note.isEnabled = false
                menu.addItem(note)
            }
            let none = MenuAction(MavioStrings.playerSecondaryNone) { [weak self] in self?.pickSecondary(-1) }
            none.state = shown < 0 ? .on : .off
            menu.addItem(none)
            for track in tracks {
                let label = [
                    trackName(language: track.language, title: track.title, index: track.streamIndex),
                    track.detail,
                ].joined(separator: " · ")
                let item = MenuAction(label) { [weak self] in self?.pickSecondary(track.streamIndex) }
                item.state = track.streamIndex == shown ? .on : .off
                menu.addItem(item)
            }
        }

        /// The secondary subtitle's group of television mode's panel.
        private func secondaryGroup(primary: Int32) -> TVGroupModel? {
            guard let info else { return nil }
            let tracks = SecondarySubtitles.tracks(info, primary: primary)
            guard !tracks.isEmpty else { return nil }
            let shown = secondary ?? -1
            var items: [TVItem] = []
            if SecondarySubtitles.bilingual(info, primary: primary) {
                items.append(TVItem(id: "secondary-note", kind: .text(MavioStrings.playerSecondaryBilingual)))
            }
            items.append(
                .tile("secondary-none", MavioStrings.playerSecondaryNone, checked: shown < 0) { [weak self] in
                    self?.pickSecondary(-1)
                    self?.showPanel()
                })
            for track in tracks {
                let name = trackName(language: track.language, title: track.title, index: track.streamIndex)
                items.append(
                    .tile(
                        "secondary-\(track.streamIndex)", name, detail: track.detail,
                        checked: track.streamIndex == shown, compact: false
                    ) { [weak self] in
                        self?.pickSecondary(track.streamIndex)
                        self?.showPanel()
                    })
            }
            return TVGroupModel(
                id: "secondary", title: MavioStrings.playerSecondarySubtitle,
                rows: [TVRowModel(id: "secondary", items: items)])
        }

        /// Shows the secondary subtitle at index, -1 for none, as the server hears.
        private func pickSecondary(_ index: Int32) {
            guard let info, index != secondary else { return }
            secondary = index
            let session = session
            Task { [weak self] in
                try? await session?.selectSecondarySubtitle(streamIndex: index)
                let lines = await SecondarySubtitles.lines(info, index: index)
                guard let self, self.secondary == index else { return }
                self.player.secondary = lines
            }
        }

        /// The subtitle style's quick choices (docs/clients.md §6.3.36): its
        /// size a step smaller or larger and an ASS track's override, each
        /// saved where the style is kept.
        private func addStyle(to menu: NSMenu, track: SubtitleTrack?) {
            let style = player.subtitleStyle
            menu.addItem(.separator())
            menu.addItem(
                .sectionHeader(
                    title: "\(MavioStrings.subtitleStyleSize): \(Int((style.size * 100).rounded()))%"))
            for (step, label) in [(-1, MavioStrings.subtitleStyleSmaller), (1, MavioStrings.subtitleStyleLarger)] {
                let item = MenuAction(label) { [weak self] in self?.restyle(\.size, style.stepped(step)) }
                item.isEnabled = style.stepped(step) != style.size
                menu.addItem(item)
            }
            if let format = track?.format.lowercased(), format == "ass" || format == "ssa" {
                menu.addItem(.separator())
                menu.addItem(.sectionHeader(title: MavioStrings.subtitleStyleAssOverride))
                for override in SubtitleStyle.ASSOverride.all {
                    let item = MenuAction(override.label) { [weak self] in self?.restyle(\.assOverride, override) }
                    item.state = style.assOverride == override ? .on : .off
                    menu.addItem(item)
                }
            }
        }

        /// Changes a part of the subtitle style, drawn at once and saved where it is kept.
        private func restyle<V>(_ key: WritableKeyPath<SubtitleStyle, V>, _ value: V) {
            player.subtitleStyle[keyPath: key] = value
            let style = player.subtitleStyle
            let client = model.client
            let kind: DeviceKind = theme.isTV ? .tv : .computer
            Task { try? await style.save(client, kind: kind) }
        }

        private func choice(_ label: String, _ checked: Bool, pick: @escaping @MainActor (PlayerPage) -> Void)
            -> NSMenuItem
        {
            let item = MenuAction(label) { [weak self] in
                guard let self else { return }
                pick(self)
                self.restart()
            }
            item.state = checked ? .on : .off
            return item
        }

        // MARK: Television mode's controller

        /// The tabs that apply, in their order.
        private var tabs: [TVTab] {
            var tabs: [TVTab] = [.info]
            if details?.series != nil { tabs.append(.episodes) }
            if (source?.chapters.count ?? 0) > 1 { tabs.append(.chapters) }
            if !(info?.subtitles.isEmpty ?? true) || search != nil { tabs.append(.subtitles) }
            // The audio's tab holds the volume too, so it is always there.
            tabs.append(.audio)
            if request.file == nil { tabs.append(.quality) }
            if !grouped { tabs.append(.speed) }
            tabs.append(.more)
            return tabs
        }

        /// Shows the tabs, the panel and the title as they are now.
        private func updateTV() {
            let tabs = tabs
            if tvPills.map(\.tab) != tabs {
                tvPills = tabs.map { tab in
                    let pill = TVTabPill(tab, theme: theme)
                    pill.onPress = { [weak self] in
                        self?.openTab(tab)
                        self?.enterPanel()
                    }
                    return pill
                }
                tvTabs.setViews(tvPills)
            }
            // The panel's tab gone, as subtitles found to be none, leaves the tabs.
            if let tvTab, !tabs.contains(tvTab) { leaveTabs() }
            updateTabs()
            if let details, details.card.kind == .episode {
                tvTitle.stringValue = details.series?.name ?? itemTitle
                let number = details.episodeNumber.map {
                    MavioStrings.itemEpisodeNumber(season: String(details.seasonNumber ?? 0), episode: String($0))
                }
                let name = details.series == nil ? nil : details.title
                tvSubtitle.stringValue = [number, name].compactMap(\.self).joined(separator: " · ")
            } else {
                tvTitle.stringValue = itemTitle
                tvSubtitle.stringValue = ""
            }
            tvSubtitle.isHidden = tvSubtitle.stringValue.isEmpty
            let pal = MacPlayerPalette.of(hdr: info?.kind != .transcode && source?.range != nil)
            tvTitle.textColor = pal.inkPrimary
            tvSubtitle.textColor = pal.inkSecondary
            tvTime.textColor = pal.inkPrimary
            tvEnds.textColor = pal.inkMuted
            tvClock.textColor = pal.inkSecondary
            seriesLabel.textColor = pal.inkSecondary
            titleLabel.textColor = pal.inkPrimary
            elapsedLabel.textColor = pal.inkSecondary
            remainingLabel.textColor = pal.inkSecondary
            volumeSlider.trackFillColor = pal.trackPlayed
            let badges = [source?.resolution, source?.range, source?.surround].compactMap(\.self)
            tvBadges.setViews(
                badges.map { badge in
                    let label = NSTextField.label(badge, theme.fonts.caption, color: pal.inkSecondary)
                    label.font = .systemFont(ofSize: theme.fonts.caption.size, weight: .semibold)
                    let box = Box(fill: pal.badgeFill, radius: 6)
                    box.border = pal.badgeBorder
                    box.addFilling(label, insets: NSEdgeInsets(top: 2, left: 8, bottom: 2, right: 8))
                    return box
                })
            if let group = follower?.group {
                tvChip.text = groupChip(group)
                tvChip.isHidden = false
            } else {
                tvChip.isHidden = true
            }
            if tvTab != nil { showPanel() }
        }

        /// Shows which tab's panel shows and which tab has focus.
        private func updateTabs() {
            for pill in tvPills {
                pill.selected = pill.tab == tvTab
                pill.isFocused = tvFocus == .tabs && pill.tab == tvTab
            }
        }

        /// Puts focus on a tab, its panel showing above the tabs.
        private func openTab(_ tab: TVTab) {
            let changed = tab != tvTab
            if changed { searching = false }
            tvTab = tab
            tvFocus = .tabs
            tvPanel.clearFocus()
            if changed || tvPanel.isHidden {
                showPanel()
                if tab == .episodes { loadSeries() }
            }
            tvBar.isHidden = true
            tvPanel.isHidden = false
            tvShade.isHidden = true
            tvPanelShade.isHidden = false
            hideTask?.cancel()
            updateTabs()
            updateController()
        }

        /// Moves focus into the panel, on its current choice, else its first.
        private func enterPanel() {
            guard tvTab != nil, !tvPanel.isEmpty else { return }
            tvFocus = .panel
            tvPanel.focusDefault()
            updateTabs()
        }

        /// Leaves the tabs for the picture, the panel closing.
        private func leaveTabs() {
            searching = false
            tvTab = nil
            tvFocus = .picture
            tvPanel.clearFocus()
            tvPanel.isHidden = true
            tvBar.isHidden = false
            tvShade.isHidden = false
            tvPanelShade.isHidden = true
            updateTabs()
            tvTimeChanged()
            poke()
        }

        /// Builds the open tab's panel again, focus staying where it is.
        private func showPanel() {
            guard let tvTab else { return }
            let player = player
            tvPanel.show(groups(tvTab)) { await player.thumbnail(at: $0) }
            if tvFocus == .panel, tvPanel.focus == nil {
                tvFocus = .tabs
                updateTabs()
            }
        }

        /// Loads what the server's item tells beyond the details.
        private func loadExtras() {
            extras = .none
            extrasTask?.cancel()
            guard request.file == nil else { return }
            let (serverId, itemId) = (request.serverId, request.itemId)
            extrasTask = Task { [weak self] in
                guard let self else { return }
                let loaded = await self.model.itemExtras(serverId: serverId, itemId: itemId)
                guard !Task.isCancelled, itemId == self.request.itemId else { return }
                self.extras = loaded
                if self.tvTab == .chapters { self.showPanel() }
            }
        }

        /// Offers the providers' subtitle search to administrators playing
        /// a movie or an episode.
        private func updateSearch() {
            let kind = details?.card.kind
            let wanted = request.file == nil && admin && (kind == .movie || kind == .episode || kind == .jav)
            if wanted, search?.itemId == request.itemId, search?.serverId == request.serverId { return }
            searchTask?.cancel()
            searchObserver?.cancel()
            searching = false
            search = wanted ? SubtitleSearch(model: model, serverId: request.serverId, itemId: request.itemId) : nil
            if let search, theme.isTV {
                // The search's panel follows its state as it loads.
                searchObserver = Observer { [weak self] in
                    _ = (search.language, search.results, search.failure, search.downloads, search.missing)
                    guard let self, self.searching, self.tvTab == .subtitles else { return }
                    Task { @MainActor [weak self] in self?.showPanel() }
                }
            }
            updateDetails()
        }

        /// The languages the search offers besides the profile's: the
        /// device's, English and the audio's.
        private var searchLanguages: [String] {
            SubtitleSearch.languages((source?.audio ?? []).map(\.language))
        }

        /// Loads the item's missing languages and searches in the one chosen.
        private func runSearch() {
            guard let search else { return }
            let fallback = searchLanguages.first ?? "en"
            searchTask?.cancel()
            searchTask = Task {
                await search.load(fallback: fallback)
                await search.search()
            }
        }

        /// Opens the search's dialog over the player's window.
        private func openSearch() {
            guard let search else { return }
            SubtitleSearchDialog(search: search, title: itemTitle, languages: searchLanguages, theme: theme) {
                [weak self] path in self?.downloaded(path)
            }.present(over: self)
        }

        /// A subtitle downloaded from the search plays once the item's
        /// streams have it: playback starts again with it where it is.
        private func downloaded(_ path: String) {
            let (serverId, itemId) = (request.serverId, request.itemId)
            Task { [weak self] in
                guard let self else { return }
                let fresh = await self.model.itemExtras(serverId: serverId, itemId: itemId)
                guard itemId == self.request.itemId else { return }
                self.extras = fresh
                if self.searching {
                    self.searching = false
                    if self.tvTab == .subtitles { self.showPanel() }
                }
                guard let index = fresh.subtitleStream(source: self.info?.mediaSourceId, path: path) else { return }
                self.subtitle = index
                self.restart()
                self.tell("subtitles", MavioStrings.itemsubsDownloaded)
            }
        }

        /// The search's panel: back to the tracks, the languages to search
        /// in, and what was found, best first, each downloaded when chosen.
        private func searchGroups(_ search: SubtitleSearch) -> [TVGroupModel] {
            var languages: [TVItem] = [
                .tile("search-back", MavioStrings.playerSubtitles, icon: "back") { [weak self] in
                    guard let self else { return }
                    self.searching = false
                    self.showPanel()
                    self.tvPanel.focus(on: "sub-find")
                }
            ]
            let choose: @MainActor (String) -> Void = { [weak self] language in
                guard let self, search.language != language else { return }
                search.language = language
                self.runSearch()
            }
            if !search.missing.isEmpty {
                languages.append(
                    .tile("search-wanted", MavioStrings.itemsubsWantedLanguages, checked: search.language == "") {
                        choose("")
                    })
            }
            for l in searchLanguages {
                languages.append(
                    .tile("search-\(l)", languageName(l) ?? l, checked: search.language == l, compact: false) {
                        choose(l)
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
            var rows = [TVRowModel(id: "search-languages", items: languages)]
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
                var tile = TVTileModel(
                    name: SubtitleSearch.name(r), detail: SubtitleSearch.detail(r),
                    icon: state == .done ? "check" : "downloads", checked: nil, compact: false, accessibility: nil
                ) { [weak self] in
                    Task { [weak self] in
                        if let path = await search.download(r) { self?.downloaded(path) }
                    }
                }
                tile.wide = true
                tile.note = notes.isEmpty ? nil : notes.joined(separator: " · ")
                tile.trailing = trailing
                rows.append(TVRowModel(id: "res-\(key)", items: [TVItem(id: "res-\(key)", kind: .tile(tile))]))
            }
            var header: NSView?
            if !lines.isEmpty {
                let pal = MacPlayerPalette.of(hdr: info?.kind != .transcode && source?.range != nil)
                header = NSStackView.vertical(
                    lines.map { line in
                        NSTextField.label(
                            line.0, theme.fonts.callout,
                            color: line.1 ? theme.colors.danger : pal.inkMuted, lines: 0)
                    }, spacing: MavioSpacing.s8)
            }
            return [TVGroupModel(id: "search", title: nil, header: header, rows: rows)]
        }

        /// Loads the series' seasons and episodes for the episodes' panel.
        private func loadSeries() {
            guard seriesDetails == nil, let id = details?.series?.itemId else { return }
            let serverId = request.serverId
            Task { [weak self] in
                guard let self,
                    let loaded = try? await self.model.client.details(serverId: serverId, itemId: id),
                    serverId == self.request.serverId
                else { return }
                self.seriesDetails = loaded
                if self.tvTab == .episodes { self.showPanel() }
            }
        }

        /// Tells a change at the bottom left.
        private func tell(_ icon: String, _ text: String) {
            notice.show(icon, text)
        }

        /// The time, the timeline and the thumbnails of a seek.
        private func tvTimeChanged() {
            let pal = MacPlayerPalette.of(hdr: info?.kind != .transcode && source?.range != nil)
            let duration = player.duration
            let at = scrub?.target ?? player.currentTime
            let time = NSMutableAttributedString(
                string: clock(at),
                attributes: [
                    .font: NSFont.monospacedDigitSystemFont(ofSize: 28, weight: .semibold),
                    .foregroundColor: pal.inkPrimary,
                ])
            time.append(
                NSAttributedString(
                    string: " / " + clock(duration),
                    attributes: [
                        .font: NSFont.monospacedDigitSystemFont(ofSize: 28, weight: .regular),
                        .foregroundColor: pal.inkMuted,
                    ]))
            tvTime.attributedStringValue = time
            if duration > 0 {
                let left = max(duration - at, 0) / Double(max(player.rate, 0.1))
                tvEnds.stringValue = MavioStrings.itemEndsAt(
                    time: Date.now.addingTimeInterval(left).formatted(date: .omitted, time: .shortened))
                tvEnds.isHidden = false
            } else {
                tvEnds.isHidden = true
            }
            let thumbnails = scrub != nil && player.trickplay != nil
            tvTimeline.set(
                position: player.currentTime, duration: duration, target: scrub?.target,
                chapters: source?.chapters.map(\.start) ?? [], labelled: !thumbnails)
            if let scrub, thumbnails {
                let player = player
                tvFilmstrip.set(target: scrub.target, step: scrub.step, duration: duration) {
                    await player.thumbnail(at: $0)
                }
            }
            if tvFilmstrip.isHidden == thumbnails { tvFilmstrip.isHidden = !thumbnails }
        }

        /// Seeks by 10 seconds, by 30 after three presses close together
        /// and by 60 after eight, landing a second after the last.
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
            commitTask = Task { [weak self] in
                try? await Task.sleep(for: .seconds(1))
                guard !Task.isCancelled else { return }
                self?.commit()
            }
            hideTask?.cancel()
            controls = true
            updateController()
            tvTimeChanged()
        }

        /// Lands the seek.
        private func commit() {
            commitTask?.cancel()
            if let target = scrub?.target { Task { await player.seek(to: target) } }
            scrub = nil
            presses = 0
            tvTimeChanged()
            scheduleHide()
        }

        /// Back while seeking: it stays where it began.
        private func cancelScrub() {
            commitTask?.cancel()
            scrub = nil
            presses = 0
            tvTimeChanged()
            poke()
        }

        private var autoplayNext: Bool {
            UserDefaults.standard.object(forKey: DeviceSetting.autoplayNext) as? Bool ?? true
        }

        /// When the card of the next episode shows and starts it: from the
        /// credits, else 25 seconds before the end (docs/tv.md §7).
        private var upNextTiming: UpNext { UpNext(duration: player.duration, credits: extras.credits) }

        /// Whether the card of the next episode shows, unless dismissed.
        private var upNextShown: Bool {
            guard next != nil, autoplayNext, !upNextDismissed, scrub == nil, !grouped, failure == nil else {
                return false
            }
            return upNextTiming.shows(at: player.currentTime)
        }

        /// Shows the card of the next episode while the controller hides,
        /// starting the next as its countdown runs out within the credits.
        private func updateUpNext() {
            let shown = upNextShown
            if shown, let next, upNextTiming.starts(at: player.currentTime) {
                tvUpNext.isHidden = true
                play(next)
                return
            }
            let show = shown && !controls && tvTab == nil
            if show, let next {
                tvUpNext.show(next, in: upNextTiming.seconds(at: player.currentTime))
            }
            if tvUpNext.isHidden == show { tvUpNext.isHidden = !show }
        }

        // MARK: Television mode's panels

        private static let speeds: [Float] = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2]

        /// The groups of a tab's panel.
        private func groups(_ tab: TVTab) -> [TVGroupModel] {
            switch tab {
            case .info: infoGroups
            case .episodes: episodeGroups
            case .chapters: chapterGroups
            case .subtitles: subtitleGroups
            case .audio: audioGroups
            case .quality:
                [
                    TVGroupModel(
                        id: "quality",
                        rows: [
                            TVRowModel(
                                id: "quality",
                                items: PlaybackQuality.allCases.map { q in
                                    .tile("q-\(q.rawValue)", q.label, checked: q == currentQuality, compact: false) {
                                        [weak self] in
                                        guard let self, q != self.currentQuality else { return }
                                        self.quality = q
                                        self.restart()
                                        self.showPanel()
                                        self.tell("quality", "\(MavioStrings.playerQuality) · \(q.label)")
                                    }
                                })
                        ])
                ]
            case .speed:
                [
                    TVGroupModel(
                        id: "speed",
                        rows: [
                            TVRowModel(
                                id: "speed",
                                items: Self.speeds.map { r in
                                    .tile(
                                        "speed-\(r)", Self.rateLabel(r),
                                        detail: r == 1 ? MavioStrings.playerSpeedNormal : nil,
                                        checked: abs(player.rate - r) < 0.01
                                    ) { [weak self] in
                                        self?.setRate(r)
                                        self?.showPanel()
                                    }
                                })
                        ])
                ]
            case .more: moreGroups
            }
        }

        private var infoGroups: [TVGroupModel] {
            var facts: [(String, String)] = []
            if admin, let info {
                facts.append((MavioStrings.playerMethod, Self.methodLabel(info.kind)))
                if let source {
                    facts.append(
                        (
                            MavioStrings.playerSource,
                            [source.name, source.container?.uppercased()].compactMap(\.self).filter { !$0.isEmpty }
                                .joined(separator: " · ")
                        ))
                }
            }
            var tiles: [TVItem] = []
            if let url = info?.url {
                tiles.append(
                    .tile("external", MavioStrings.playerOpenExternal, icon: "external") {
                        if let url = URL(string: url) { NSWorkspace.shared.open(url) }
                    })
                tiles.append(
                    .tile("copy", MavioStrings.playerCopyLink, icon: "copy") { [weak self] in
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(url, forType: .string)
                        self?.tell("copy", MavioStrings.playerCopyLink)
                    })
            }
            if let group = follower?.group {
                tiles.append(.tile("group", groupChip(group), icon: "users") { [weak self] in self?.openGroup() })
            }
            return [
                TVGroupModel(
                    id: "info", header: details.map { tvInfoHeader($0, facts: facts, theme: theme) },
                    rows: tiles.isEmpty ? [] : [TVRowModel(id: "info", items: tiles)])
            ]
        }

        private var episodeGroups: [TVGroupModel] {
            guard let details else { return [] }
            let seasons = seriesDetails?.children ?? []
            let current = season ?? details.episodes.first { $0.card.itemId == request.itemId }?.seasonId
            let episodes = seriesDetails.map { s in s.episodes.filter { $0.seasonId == current } } ?? details.episodes
            var rows: [TVRowModel] = []
            if seasons.count > 1 {
                rows.append(
                    TVRowModel(
                        id: "seasons",
                        items: seasons.map { s in
                            .tile("season-\(s.itemId)", s.title, checked: s.itemId == current) { [weak self] in
                                self?.season = s.itemId
                                self?.showPanel()
                            }
                        }))
            }
            rows.append(
                TVRowModel(
                    id: "episodes",
                    items: episodes.map { e in
                        let playing = e.card.itemId == request.itemId
                        return TVItem(
                            id: "ep-\(e.card.itemId)",
                            kind: .card(
                                TVCardModel(
                                    title: [e.number.map { "\($0). " }, e.card.title].compactMap(\.self).joined(),
                                    detail: e.card.runtime.map(tvRuntime),
                                    art: .url(e.card.thumb?.url ?? e.card.backdrop?.url),
                                    progress: playing ? nil : e.card.played ? 1 : e.card.progress.map(Double.init),
                                    badge: playing ? MavioStrings.playerPlaying : nil, current: playing
                                ) { [weak self] in
                                    if !playing { self?.play(e) }
                                }))
                    }))
            return [TVGroupModel(id: "episodes", rows: rows)]
        }

        private var chapterGroups: [TVGroupModel] {
            let chapters = source?.chapters ?? []
            let now = player.currentTime + 0.5
            let current = chapters.lastIndex { $0.start <= now }
            return [
                TVGroupModel(
                    id: "chapters",
                    rows: [
                        TVRowModel(
                            id: "chapters",
                            items: chapters.enumerated().map { i, c in
                                let name = c.name.flatMap { $0.isEmpty ? nil : $0 } ?? clock(c.start)
                                let image = extras.chapterImage(
                                    source: info?.mediaSourceId ?? source?.mediaSourceId, index: i,
                                    width: Int(TVFilmstrip.wide))
                                return TVItem(
                                    id: "ch-\(i)",
                                    kind: .card(
                                        TVCardModel(
                                            title: name, detail: clock(c.start),
                                            art: image.map { .url($0) } ?? .thumbnail(c.start),
                                            progress: nil, badge: nil, current: i == current
                                        ) { [weak self] in
                                            guard let self else { return }
                                            Task { await self.player.seek(to: c.start) }
                                            self.tell("seekForward", name)
                                        }))
                            })
                    ])
            ]
        }

        private var subtitleGroups: [TVGroupModel] {
            if searching, let search { return searchGroups(search) }
            let chosen = info?.subtitleStreamIndex ?? -1
            var tracks: [TVItem] = [
                .tile("sub--1", MavioStrings.playerSubtitlesOff, checked: chosen < 0, compact: false) { [weak self] in
                    guard let self, chosen >= 0 else { return }
                    self.subtitle = -1
                    self.restart()
                    self.tell("subtitles", "\(MavioStrings.playerSubtitles) · \(MavioStrings.playerSubtitlesOff)")
                }
            ]
            for track in info?.subtitles ?? [] {
                let name = trackName(language: track.language, title: track.title, index: track.streamIndex)
                tracks.append(
                    .tile(
                        "sub-\(track.streamIndex)", name,
                        detail: track.detail,
                        checked: track.streamIndex == chosen, compact: false
                    ) { [weak self] in
                        guard let self, track.streamIndex != chosen else { return }
                        self.subtitle = track.streamIndex
                        self.restart()
                        self.tell("subtitles", "\(MavioStrings.playerSubtitles) · \(name)")
                    })
            }
            if search != nil {
                tracks.append(
                    .tile("sub-find", MavioStrings.playerFindSubtitles, icon: "search") { [weak self] in
                        guard let self else { return }
                        self.searching = true
                        self.runSearch()
                        self.showPanel()
                        self.tvPanel.focus(on: "search-back")
                    })
            }
            var groups = [TVGroupModel(id: "subtitles", rows: [TVRowModel(id: "subtitles", items: tracks)])]
            if let group = secondaryGroup(primary: chosen) { groups.append(group) }
            if chosen >= 0, player.canOffset {
                groups.append(
                    offsetGroup("offset", MavioStrings.playerSubtitleOffset, player.subtitleOffset) {
                        $0.offsetSubtitles(to: $1)
                    })
            }
            return groups
        }

        /// An offset's group: earlier, its value, later, and back to none.
        private func offsetGroup(
            _ id: String, _ title: String, _ value: TimeInterval,
            set: @escaping @MainActor (PlayerPage, TimeInterval) -> Void
        ) -> TVGroupModel {
            var row: [TVItem] = [
                .tile("\(id)-earlier", MavioStrings.playerOffsetEarlier) { [weak self] in
                    guard let self else { return }
                    set(self, value - 0.1)
                    self.showPanel()
                },
                TVItem(id: "\(id)-value", kind: .text(Self.offsetLabel(value))),
                .tile("\(id)-later", MavioStrings.playerOffsetLater) { [weak self] in
                    guard let self else { return }
                    set(self, value + 0.1)
                    self.showPanel()
                },
            ]
            if value != 0 {
                row.append(
                    .tile("\(id)-reset", MavioStrings.playerOffsetReset) { [weak self] in
                        guard let self else { return }
                        set(self, 0)
                        self.showPanel()
                    })
            }
            return TVGroupModel(id: id, title: title, rows: [TVRowModel(id: id, items: row)])
        }

        private var audioGroups: [TVGroupModel] {
            let chosen = info?.audioStreamIndex
            let tracks: [TVItem] = (source?.audio ?? []).map { stream in
                let name = trackName(language: stream.language, title: stream.title, index: stream.index)
                return .tile(
                    "audio-\(stream.index)", name, detail: stream.codec.uppercased(), checked: stream.index == chosen,
                    compact: false
                ) { [weak self] in
                    guard let self, stream.index != chosen else { return }
                    self.audio = stream.index
                    self.restart()
                    self.tell("audio", "\(MavioStrings.playerAudio) · \(name)")
                }
            }
            var groups: [TVGroupModel] = []
            if !tracks.isEmpty {
                groups.append(TVGroupModel(id: "audio", rows: [TVRowModel(id: "audio", items: tracks)]))
            }
            // The volume, as the desktop's controller sets it.
            let level = player.isMuted ? 0 : Int((player.volume * 100).rounded())
            let muted = player.isMuted || player.volume == 0
            groups.append(
                TVGroupModel(
                    id: "volume", title: MavioStrings.playerVolume,
                    rows: [
                        TVRowModel(
                            id: "volume",
                            items: [
                                .tile(
                                    "volume-mute", muted ? MavioStrings.playerUnmute : MavioStrings.playerMute,
                                    icon: muted ? "mute" : "volume"
                                ) { [weak self] in
                                    self?.toggleMute()
                                    self?.showPanel()
                                },
                                .tile("volume-down", "−", accessibility: MavioStrings.playerVolumeDown) {
                                    [weak self] in
                                    self?.changeVolume(by: -0.1)
                                    self?.showPanel()
                                },
                                TVItem(id: "volume-value", kind: .text("\(level)%")),
                                .tile("volume-up", "+", accessibility: MavioStrings.playerVolumeUp) {
                                    [weak self] in
                                    self?.changeVolume(by: 0.1)
                                    self?.showPanel()
                                },
                            ])
                    ]))
            if player.canOffset {
                groups.append(
                    offsetGroup("audio-offset", MavioStrings.playerAudioOffset, player.audioOffset) {
                        $0.offsetAudio(to: $1)
                    })
            }
            if player.canChooseAudioDevice {
                let current = player.audioDevice
                var devices: [TVItem] = [
                    .tile(
                        "device-system", MavioStrings.playerAudioDeviceSystem, checked: current == nil, compact: false
                    ) { [weak self] in
                        self?.player.setAudioDevice(nil)
                        self?.showPanel()
                    }
                ]
                for device in AudioDevice.outputs() {
                    devices.append(
                        .tile("device-\(device.id)", device.name, checked: device.id == current, compact: false) {
                            [weak self] in
                            self?.player.setAudioDevice(device.id)
                            self?.showPanel()
                        })
                }
                groups.append(
                    TVGroupModel(
                        id: "device", title: MavioStrings.playerAudioDevice,
                        rows: [TVRowModel(id: "device", items: devices)]))
            }
            return groups
        }

        private var moreGroups: [TVGroupModel] {
            var groups: [TVGroupModel] = []
            var playback: [TVItem] = []
            if hasNext {
                playback.append(
                    .tile("next", MavioStrings.playerNextEpisode, icon: "next") { [weak self] in self?.playNext() })
            }
            if details?.card.kind == .episode {
                let on = autoplayNext
                playback.append(
                    .tile(
                        "autoplay", MavioStrings.settingsAutoplayNext,
                        detail: on ? MavioStrings.playerOn : MavioStrings.playerOff, checked: on
                    ) { [weak self] in
                        UserDefaults.standard.set(!on, forKey: DeviceSetting.autoplayNext)
                        self?.showPanel()
                    })
            }
            if !playback.isEmpty {
                groups.append(
                    TVGroupModel(
                        id: "playback", title: MavioStrings.playerPlayback,
                        rows: [TVRowModel(id: "playback", items: playback)]))
            }
            let fullScreen = view.window?.styleMask.contains(.fullScreen) ?? false
            let floats = UserDefaults.standard.bool(forKey: DeviceSetting.playerFloats)
            var display: [TVItem] = [
                .tile(
                    "fullscreen", MavioStrings.playerFullScreen, icon: "fullScreen", checked: fullScreen
                ) { [weak self] in
                    self?.toggleFullScreen()
                    Task { [weak self] in
                        try? await Task.sleep(for: .seconds(1))
                        self?.showPanel()
                    }
                },
                .tile("float", MavioStrings.playerFloatOnTop, icon: "pin", checked: floats) { [weak self] in
                    self?.toggleFloating()
                    self?.showPanel()
                },
            ]
            if player.canPictureInPicture {
                display.append(
                    .tile("pip", MavioStrings.playerPictureInPicture, icon: "pictureInPicture") { [weak self] in
                        self?.player.togglePictureInPicture()
                    })
            }
            if let assistant = context.assistant {
                display.append(
                    .tile("assistant", MavioStrings.assistantTitle, icon: "microphone") { [weak self] in
                        self?.leaveTabs()
                        assistant.tap()
                    })
            }
            groups.append(
                TVGroupModel(
                    id: "display", title: MavioStrings.playerDisplay, rows: [TVRowModel(id: "display", items: display)])
            )
            if let group = follower?.group {
                groups.append(
                    TVGroupModel(
                        id: "group", title: MavioStrings.syncplayTitle,
                        rows: [
                            TVRowModel(
                                id: "group",
                                items: [
                                    .tile("group-more", groupChip(group), icon: "users") { [weak self] in
                                        self?.openGroup()
                                    }
                                ])
                        ]))
            }
            return groups
        }

        /// A track's name, its language then its title, with its format
        /// and whether it is forced.
        private func trackLabel(
            _ code: String?, _ title: String?, _ format: String, _ index: Int32, forced: Bool = false
        ) -> String {
            let detail = [format.uppercased(), forced ? MavioStrings.subtitlesForced : ""].filter { !$0.isEmpty }
            return ([trackName(language: code, title: title, index: index)] + detail).joined(separator: " · ")
        }

        // MARK: Playback

        private func isHLS(_ info: PlaybackInfo) -> Bool {
            info.url.range(of: #"\.m3u8(\?|$)"#, options: .regularExpression) != nil
        }

        /// Starts the playback on the server, at position, with the selected
        /// streams; a playback already going stops first. A downloaded file
        /// plays without the server.
        private func start(at position: TimeInterval?) async {
            setFailure(nil)
            player.subtitleStyle = await SubtitleStyle.current(model.client, kind: theme.isTV ? .tv : .computer)
            follow()
            if let file = request.file {
                await player.load(
                    Media(
                        url: file,
                        engine: PlayerEngine.choose(
                            hls: false, container: file.pathExtension.lowercased(), audioCodec: nil,
                            selectsTracks: false, avPlayerContainers: DeviceProfile.avPlayerContainers,
                            avPlayerAudioCodecs: DeviceProfile.avPlayerAudioCodecs),
                        start: position ?? 0))
                player.nowPlaying.show(NowPlaying.Item(title: itemTitle))
                return
            }
            if let old = session {
                session = nil
                try? await old.stop(position: player.currentTime)
            }
            if source == nil,
                let details = try? await model.client.details(serverId: request.serverId, itemId: request.itemId)
            {
                itemTitle = details.card.title
                self.details = details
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
                    }, wide: Int(theme.isTV ? TVFilmstrip.wide : ScrubPreview.width * 2))
                player.nowPlaying.next = next.map { _ in
                    { [weak self] in self?.playNext() }
                }
                updateSearch()
                updateDetails()
            }
            let local = model.server(request.serverId).map { isLocalAddress(address: $0.address) } ?? false
            let quality = currentQuality
            let startPosition = position ?? details?.position.flatMap { $0 > 0 ? $0 : nil }
            do {
                let session = try await model.client.play(
                    serverId: request.serverId, itemId: request.itemId,
                    capabilities: DeviceProfile.capabilities(airPlay: false),
                    options: PlaybackOptions(
                        mediaSourceId: source?.mediaSourceId, audioStreamIndex: audio, subtitleStreamIndex: subtitle,
                        maxBitrate: quality.bitrate(local: local), startPosition: startPosition, download: false,
                        secondarySubtitleStreamIndex: secondary))
                guard !stopped else {
                    try? await session.stop(position: startPosition)
                    return
                }
                let info = session.info()
                self.session = session
                self.info = info
                let shown = info.secondarySubtitleStreamIndex ?? -1
                secondary = shown
                if let match = sources.first(where: { $0.mediaSourceId == info.mediaSourceId }) { source = match }
                updateDetails()
                player.secondary = nil
                await load(info, start: info.startPosition ?? startPosition ?? 0, aether: false)
                let lines = await SecondarySubtitles.lines(info, index: shown)
                if secondary == shown, self.session === session { player.secondary = lines }
                player.nowPlaying.show(NowPlaying.Item(title: itemTitle, subtitle: series, artwork: artwork))
                view.window?.title = itemTitle
            } catch is CancellationError {
            } catch {
                setFailure(error.shownReason)
            }
        }

        /// Plays what the server returned on the engine that suits it.
        private func load(_ info: PlaybackInfo, start: TimeInterval, aether: Bool) async {
            guard !stopped, let url = URL(string: info.url) else { return }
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
        private func startReporting() {
            reportTask?.cancel()
            guard let session, !stopped else {
                reportTask = nil
                return
            }
            let player = player
            reportTask = Task {
                while !Task.isCancelled {
                    try? await session.update(position: player.currentTime, paused: !player.isPlaying)
                    try? await Task.sleep(for: .seconds(1))
                }
            }
        }

        /// Starts again where it is with the tracks chosen.
        private func restart() {
            let position = player.currentTime
            let playing = player.isPlaying
            triedAether = false
            loadTask = Task { [weak self] in
                guard let self else { return }
                await self.start(at: position)
                // A paused video stays paused across a change of track.
                if !playing { self.player.pause() }
            }
        }

        /// What the player plays.
        var playing: PlayRequest { request }

        /// Follows the group as the player loads an item.
        private func follow() {
            follower?.stop()
            let follower = GroupFollower(
                model: model, player: player, serverId: request.serverId, itemId: request.itemId,
                onStop: { [weak self] in self?.close() })
            follower.start()
            self.follower = follower
        }

        /// Whether the player follows a group.
        private var grouped: Bool { follower?.group != nil }

        /// Whether there is something to play next: the group's next entry,
        /// or the next episode.
        private var hasNext: Bool { next != nil || grouped && follower?.hasNext == true }

        /// Plays the next episode, or in a group the group's next entry or
        /// the next episode in the group.
        private func playNext() {
            if let follower, follower.group != nil {
                follower.next(next.map { [$0.card.itemId] } ?? [])
            } else if let next {
                play(next)
            }
        }

        /// Opens the group's dialog over the player.
        private func openGroup() {
            guard let server = model.server(request.serverId) else { return }
            SyncPlayDialog(context: context, server: server, watching: true).present(over: self)
        }

        /// Plays the episode after this one in the player's place.
        private func play(_ episode: Episode) {
            guard !stopped else { return }
            let position = player.ended ? nil : player.currentTime
            if let old = session {
                session = nil
                let serverId = request.serverId
                let model = model
                Task {
                    try? await old.stop(position: position)
                    model.bump(serverId)
                }
            }
            request = PlayRequest(serverId: request.serverId, itemId: episode.card.itemId, title: episode.card.title)
            itemTitle = episode.card.title
            (info, source, sources, audio, subtitle, next, series) = (nil, nil, [], nil, nil, nil, nil)
            secondary = nil
            player.secondary = nil
            player.trickplay = nil
            triedAether = false
            (details, seriesDetails, season, upNextDismissed) = (nil, nil, nil, false)
            if tvTab != nil { leaveTabs() }
            loadExtras()
            updateSearch()
            updateDetails()
            loadTask = Task { [weak self] in await self?.start(at: episode.position) }
        }

        /// Stops the playback, reporting where it stopped.
        private func stop() {
            guard !stopped else { return }
            stopped = true
            for task in [
                loadTask, reportTask, hideTask, clickTask, previewTask, commitTask, clockTask, extrasTask, searchTask,
            ] {
                task?.cancel()
            }
            searchObserver?.cancel()
            stateObserver?.cancel()
            timeObserver?.cancel()
            groupObserver?.cancel()
            follower?.stop()
            let position = player.ended ? nil : player.currentTime
            player.stop()
            picture.release()
            let session = session
            let serverId = request.serverId
            let model = model
            Task {
                try? await session?.stop(position: position)
                model.bump(serverId)
            }
        }
    }

    /// The player's root view: it takes the keys, and the clicks and the
    /// pointer's moves that nothing over the picture takes; a drag moves the
    /// window.
    @MainActor
    private final class PlayerRootView: FlippedView {
        /// Handles a key, returning whether it did.
        var onKey: (@MainActor (NSEvent) -> Bool)?
        /// The pointer moved.
        var onMove: (@MainActor () -> Void)?
        /// A click, of its count.
        var onClick: (@MainActor (Int) -> Void)?
        /// The wheel or trackpad scrolled.
        var onScroll: (@MainActor (NSEvent) -> Void)?
        /// The trackpad pinched.
        var onMagnify: (@MainActor (NSEvent) -> Void)?
        /// The pointer left the view.
        var onExit: (@MainActor () -> Void)?
        /// The view moved into a window, or out of one.
        var onWindow: (@MainActor (NSWindow?) -> Void)?
        private var tracking: NSTrackingArea?
        private var down: NSEvent?
        private var dragged = false
        private var wasInWindow = false

        override var acceptsFirstResponder: Bool { true }
        override var mouseDownCanMoveWindow: Bool { false }

        override func keyDown(with event: NSEvent) {
            if onKey?(event) != true { super.keyDown(with: event) }
        }

        override func updateTrackingAreas() {
            super.updateTrackingAreas()
            if let tracking { removeTrackingArea(tracking) }
            let area = NSTrackingArea(
                rect: bounds, options: [.mouseMoved, .mouseEnteredAndExited, .activeInKeyWindow, .inVisibleRect],
                owner: self)
            addTrackingArea(area)
            tracking = area
        }

        override func mouseMoved(with event: NSEvent) { onMove?() }
        override func mouseEntered(with event: NSEvent) { onMove?() }
        override func scrollWheel(with event: NSEvent) { onScroll?(event) }
        override func magnify(with event: NSEvent) { onMagnify?(event) }
        override func mouseExited(with event: NSEvent) { onExit?() }

        override func mouseDown(with event: NSEvent) {
            window?.makeFirstResponder(self)
            down = event
            dragged = false
        }

        override func mouseDragged(with event: NSEvent) {
            guard !dragged, let down else { return }
            dragged = true
            window?.performDrag(with: down)
        }

        override func mouseUp(with event: NSEvent) {
            defer { down = nil }
            guard !dragged else { return }
            onClick?(event.clickCount)
        }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            if window != nil {
                wasInWindow = true
                onWindow?(window)
            } else if wasInWindow {
                onWindow?(nil)
            }
        }
    }

    extension PlayerPage: AssistantPlayer {
        var assistantServerId: String { request.serverId }

        var assistantPlaying: Mavio_Assistant_V1_AskPlaying {
            Assistant.playing(
                itemId: request.itemId, position: player.currentTime, paused: !player.isPlaying,
                speed: Double(player.rate), audio: info?.audioStreamIndex, subtitle: info?.subtitleStreamIndex)
        }

        func assistantControl(_ command: Mavio_Assistant_V1_ControlCommand, value: Double) -> Bool {
            switch command {
            case .pause: player.pause()
            case .resume: player.play()
            case .stop: close()
            case .seek: Task { await player.seek(to: value) }
            case .seekBy: seek(by: value)
            case .speed:
                guard value > 0, !grouped else { return false }
                player.setRate(Float(value))
            case .next:
                guard hasNext else { return false }
                playNext()
            case .fullscreen:
                guard let window = view.window else { return false }
                if !window.styleMask.contains(.fullScreen) { window.toggleFullScreen(nil) }
            default: return false
            }
            poke()
            return true
        }

        func assistantStreams(audio: Int32?, subtitle: Int32?) -> Bool {
            guard info != nil else { return false }
            if let audio { self.audio = audio }
            if let subtitle { self.subtitle = subtitle }
            restart()
            return true
        }
    }
#endif
