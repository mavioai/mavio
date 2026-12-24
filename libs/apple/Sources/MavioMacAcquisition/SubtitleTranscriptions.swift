#if os(macOS)
    import AppKit
    import MavioMac

    /// How many of the last lines transcribed are shown on a transcription's page.
    private let previewLines = 30

    private func jobTint(_ state: Mavio_Acquisition_V1_SubtitleJobState) -> UInt32 {
        switch state {
        case .running: 0x007AFF
        case .succeeded: 0x34C759
        case .failed: 0xFF3B30
        default: 0x8E8E93
        }
    }

    @MainActor private func jobLabel(_ state: Mavio_Acquisition_V1_SubtitleJobState) -> String {
        switch state {
        case .pending: MavioStrings.tasksPending
        case .running: MavioStrings.tasksRunning
        case .succeeded: MavioStrings.tasksSucceeded
        case .failed: MavioStrings.tasksFailed
        case .canceled: MavioStrings.tasksCanceled
        default: MavioStrings.subtitlesCleared
        }
    }

    @MainActor private func stepLabel(_ state: Mavio_Acquisition_V1_SubtitleTranscriptionStepState) -> String {
        switch state {
        case .pending: MavioStrings.tasksPending
        case .running: MavioStrings.tasksRunning
        case .done: MavioStrings.subtitlesStepDone
        case .failed: MavioStrings.tasksFailed
        default: ""
        }
    }

    @MainActor private func currentStep(
        _ tr: Mavio_Acquisition_V1_SubtitleTranscription
    ) -> (name: String, step: Mavio_Acquisition_V1_SubtitleTranscriptionStep)? {
        let steps: [(String, Mavio_Acquisition_V1_SubtitleTranscriptionStep?)] = [
            (MavioStrings.subtitlesStepAudio, tr.hasAudio ? tr.audio : nil),
            (MavioStrings.subtitlesStepLanguage, tr.hasLanguage ? tr.language : nil),
            (MavioStrings.subtitlesStepTranscribe, tr.hasTranscribe ? tr.transcribe : nil),
            (MavioStrings.subtitlesStepProofread, tr.hasProofread ? tr.proofread : nil),
            (MavioStrings.subtitlesStepSave, tr.hasSave ? tr.save : nil),
        ]
        for (name, step) in steps {
            if let step, step.state != .done, step.state != .pending {
                return (name, step)
            }
        }
        return nil
    }

    @MainActor private func segmentsLabel(_ s: Mavio_Acquisition_V1_SubtitleTranscriptionStep) -> String {
        if s.total > 0 {
            return MavioStrings.subtitlesSegments(done: "\(s.done)", total: "\(s.total)")
        }
        return MavioStrings.subtitlesSegmentsRead(done: "\(s.done)")
    }

    @MainActor private func timeLeftLabel(_ s: Mavio_Acquisition_V1_SubtitleTranscriptionStep, now: Date) -> String? {
        guard s.state == .running, s.hasStartTime, s.total > 0, s.done > 0, s.done < s.total else { return nil }
        let elapsed = now.timeIntervalSince(s.startTime.date)
        guard elapsed > 0 else { return nil }
        let per = elapsed / Double(s.done)
        return MavioStrings.subtitlesTimeLeft(length: lengthOf(per * Double(s.total - s.done)))
    }

    private func clockLabel(_ seconds: TimeInterval) -> String {
        let total = max(0, Int(seconds))
        let h = total / 3600
        let m = (total % 3600) / 60
        let s = total % 60
        return String(format: "%d:%02d:%02d", h, m, s)
    }

    /// The settings' Subtitles › Transcriptions (docs/clients.md §6.3.12):
    /// manual subtitle transcriptions, most recent first, auto-refreshing while
    /// any job is pending or running.
    final class SubtitleTranscriptionsPage: FormController {
        private var list: Mavio_Acquisition_V1_ListSubtitleTranscriptionsResponse?
        private var failure: String?
        private var limit: Int32 = 50
        private var loaded = false
        private var pollTask: Task<Void, Never>?

        override func viewDidLoad() {
            title = MavioStrings.subtitlesTranscriptions
            message = MavioStrings.subtitlesTranscriptionsDetail
            super.viewDidLoad()
        }

        override func viewWillAppear() {
            super.viewWillAppear()
            run { [weak self] in await self?.load() }
        }

        override func viewWillDisappear() {
            super.viewWillDisappear()
            pollTask?.cancel()
            pollTask = nil
        }

        private func load() async {
            var request = Mavio_Acquisition_V1_ListSubtitleTranscriptionsRequest()
            request.limit = limit
            do {
                list = try await model.call(
                    server, Procedure.subtitles("ListSubtitleTranscriptions"), request,
                    as: Mavio_Acquisition_V1_ListSubtitleTranscriptionsResponse.self)
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.shownReason
            }
            loaded = true
            render()
            schedulePollIfNeeded()
        }

        private func schedulePollIfNeeded() {
            pollTask?.cancel()
            let active = (list?.transcriptions ?? []).contains { $0.state == .pending || $0.state == .running }
            guard active else { return }
            pollTask = Task { [weak self] in
                try? await Task.sleep(for: .seconds(2))
                guard !Task.isCancelled else { return }
                await self?.load()
            }
        }

        override func sections() -> [NSView] {
            let items = list?.transcriptions ?? []
            var rows: [NSView] = items.map { tr in
                var parts: [String] = [jobLabel(tr.state)]
                if tr.state == .running || tr.state == .failed, let cur = currentStep(tr) {
                    var txt = cur.name
                    if tr.hasAudio, cur.step == tr.audio, cur.step.done > 0 {
                        txt += " (\(segmentsLabel(cur.step)))"
                    } else if tr.hasTranscribe, cur.step == tr.transcribe, cur.step.total > 0 {
                        txt +=
                            " (\(MavioStrings.subtitlesSegmentsTranscribed(done: "\(cur.step.done)", total: "\(cur.step.total)")))"
                    } else if tr.hasProofread, cur.step == tr.proofread, cur.step.total > 0 {
                        txt += " (\(cur.step.done)/\(cur.step.total))"
                    }
                    parts.append(txt)
                }
                if !tr.translateTo.isEmpty {
                    let langs = tr.translateTo.map { SubtitlesNaming.languageName($0.language) }.joined(separator: ", ")
                    parts.append("→ \(langs)")
                }
                if tr.hasFinishTime {
                    parts.append(fromNow(tr.finishTime.date))
                } else if tr.hasCreateTime {
                    parts.append(fromNow(tr.createTime.date))
                }
                if tr.state == .failed, !tr.error.isEmpty {
                    parts.append(tr.error)
                }
                let jobId = tr.jobID
                let context = context
                let server = server
                return tileRow(
                    tr.itemName.isEmpty ? MavioStrings.subtitlesItemGone : tr.itemName,
                    subtitle: dotted(parts), icon: "subtitles", tint: jobTint(tr.state)
                ) { [weak self] in
                    self?.push(SubtitleTranscriptionPage(context: context, server: server, jobId: jobId))
                }
            }
            if !loaded {
                rows.append(spinnerRow())
            } else if let failure {
                rows.append(note(failure, failed: true))
            } else if items.isEmpty {
                rows.append(note(MavioStrings.subtitlesNoTranscriptions))
            }
            if let total = list?.total, Int(total) > items.count {
                let more = MavioButton(MavioStrings.tasksShowMore, kind: .secondary, theme: theme) { [weak self] in
                    guard let self else { return }
                    self.limit = min(100, self.limit + 50)
                    self.run { [weak self] in await self?.load() }
                }
                rows.append(FormRow("", accessory: more, theme: theme))
            }
            return [card("", footer: MavioStrings.subtitlesTranscriptionsFooter, rows)]
        }
    }

    /// A single manual subtitle transcription's page: status, all 5 steps
    /// (including AI proofreading), recent transcribed cues, translations,
    /// and retry/cancel actions.
    final class SubtitleTranscriptionPage: FormController {
        private var jobId: String
        private var transcription: Mavio_Acquisition_V1_SubtitleTranscription?
        private var failure: String?
        private var actionError: String?
        private var busy = false
        private var confirmingCancel = false
        private var pollTask: Task<Void, Never>?

        init(context: MacContext, server: ServerRecord, jobId: String) {
            self.jobId = jobId
            super.init(context: context, server: server)
        }

        override func viewDidLoad() {
            title = MavioStrings.subtitlesTranscription
            super.viewDidLoad()
        }

        override func viewWillAppear() {
            super.viewWillAppear()
            run { [weak self] in await self?.load() }
        }

        override func viewWillDisappear() {
            super.viewWillDisappear()
            pollTask?.cancel()
            pollTask = nil
        }

        private func load() async {
            var request = Mavio_Acquisition_V1_GetSubtitleTranscriptionRequest()
            request.jobID = jobId
            do {
                let res = try await model.call(
                    server, Procedure.subtitles("GetSubtitleTranscription"), request,
                    as: Mavio_Acquisition_V1_GetSubtitleTranscriptionResponse.self)
                transcription = res.transcription
                title =
                    res.transcription.itemName.isEmpty
                    ? MavioStrings.subtitlesItemGone : res.transcription.itemName
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.shownReason
            }
            render()
            schedulePollIfNeeded()
        }

        private func schedulePollIfNeeded() {
            pollTask?.cancel()
            guard let state = transcription?.state, state == .pending || state == .running else { return }
            pollTask = Task { [weak self] in
                try? await Task.sleep(for: .seconds(2))
                guard !Task.isCancelled else { return }
                await self?.load()
            }
        }

        private func retryJob() {
            guard !busy else { return }
            busy = true
            actionError = nil
            render()
            run { [weak self] in
                guard let self else { return }
                var request = Mavio_Acquisition_V1_RetrySubtitleTranscriptionRequest()
                request.jobID = self.jobId
                do {
                    let res = try await self.model.call(
                        self.server, Procedure.subtitles("RetrySubtitleTranscription"), request,
                        as: Mavio_Acquisition_V1_RetrySubtitleTranscriptionResponse.self)
                    self.jobId = res.jobID
                    self.busy = false
                    await self.load()
                } catch is CancellationError {
                    self.busy = false
                } catch {
                    self.busy = false
                    self.actionError = error.shownReason
                    self.render()
                }
            }
        }

        private func cancelJob() {
            guard !busy else { return }
            busy = true
            actionError = nil
            render()
            run { [weak self] in
                guard let self else { return }
                var request = Mavio_Acquisition_V1_CancelSubtitleTranscriptionRequest()
                request.jobID = self.jobId
                do {
                    _ = try await self.model.call(
                        self.server, Procedure.subtitles("CancelSubtitleTranscription"), request,
                        as: Mavio_Acquisition_V1_CancelSubtitleTranscriptionResponse.self)
                    self.confirmingCancel = false
                    self.busy = false
                    await self.load()
                } catch is CancellationError {
                    self.busy = false
                } catch {
                    self.busy = false
                    self.actionError = error.shownReason
                    self.render()
                }
            }
        }

        override func sections() -> [NSView] {
            if let failure {
                return [card("", [note(failure, failed: true)])]
            }
            guard let x = transcription else {
                return [card("", [spinnerRow()])]
            }
            var views: [NSView] = []
            let running = x.state == .pending || x.state == .running
            let failed = x.state == .failed
            let now = Date()

            var statusRows: [NSView] = [
                FormRow(
                    MavioStrings.subtitlesState,
                    accessory: NSTextField.label(
                        jobLabel(x.state), theme.fonts.callout, color: theme.colors.textSecondary),
                    theme: theme)
            ]
            if x.hasCreateTime {
                statusRows.append(
                    FormRow(
                        MavioStrings.subtitlesAsked,
                        accessory: NSTextField.label(
                            fromNow(x.createTime.date), theme.fonts.callout, color: theme.colors.textSecondary),
                        theme: theme))
            }
            if x.hasFinishTime {
                statusRows.append(
                    FormRow(
                        MavioStrings.subtitlesStepDone,
                        accessory: NSTextField.label(
                            fromNow(x.finishTime.date), theme.fonts.callout, color: theme.colors.textSecondary),
                        theme: theme))
            }
            if failed, !x.error.isEmpty {
                statusRows.append(note(x.error, failed: true))
            }
            if failed || x.state == .succeeded {
                let button = MavioButton(
                    failed ? MavioStrings.subtitlesRetry : MavioStrings.subtitlesTranscribeAgain,
                    kind: failed ? .primary : .secondary, theme: theme
                ) { [weak self] in self?.retryJob() }
                button.working = busy
                button.isEnabled = !busy
                statusRows.append(FormRow("", accessory: button, theme: theme))
            } else if running {
                if confirmingCancel {
                    let confirm = MavioButton(
                        MavioStrings.subtitlesCancelTranscription, kind: .primary, theme: theme
                    ) { [weak self] in self?.cancelJob() }
                    confirm.working = busy
                    confirm.isEnabled = !busy
                    statusRows.append(FormRow(MavioStrings.subtitlesCancelConfirm, accessory: confirm, theme: theme))
                } else {
                    let cancel = MavioButton(
                        MavioStrings.subtitlesCancelTranscription, kind: .secondary, theme: theme
                    ) { [weak self] in
                        self?.confirmingCancel = true
                        self?.render()
                    }
                    cancel.isEnabled = !busy
                    statusRows.append(FormRow("", accessory: cancel, theme: theme))
                }
            }
            if let actionError {
                statusRows.append(note(actionError, failed: true))
            }
            views.append(card(MavioStrings.subtitlesJob, statusRows))

            func stepRow(_ name: String, _ step: Mavio_Acquisition_V1_SubtitleTranscriptionStep?, _ detail: String?)
                -> NSView
            {
                let label = step.map { stepLabel($0.state) } ?? ""
                return FormRow(
                    name, subtitle: detail?.isEmpty == false ? detail : nil,
                    accessory: NSTextField.label(label, theme.fonts.callout, color: theme.colors.textSecondary),
                    theme: theme)
            }
            let audioDetail: String? =
                x.hasAudio && (x.audio.done > 0 || x.audio.total > 0)
                ? dotted([segmentsLabel(x.audio), timeLeftLabel(x.audio, now: now)]) : nil
            let langDetail: String? =
                x.hasLanguage && !x.language.detail.isEmpty ? SubtitlesNaming.languageName(x.language.detail) : nil
            let transcribeDetail: String? =
                x.hasTranscribe
                ? dotted([
                    x.transcribe.total > 0
                        ? MavioStrings.subtitlesSegmentsTranscribed(
                            done: "\(x.transcribe.done)", total: "\(x.transcribe.total)") : nil,
                    x.transcribe.detail.isEmpty ? nil : x.transcribe.detail,
                    timeLeftLabel(x.transcribe, now: now),
                ]) : nil
            let proofreadDetail: String? =
                x.hasProofread
                ? dotted([
                    x.proofread.total > 0 ? "\(x.proofread.done)/\(x.proofread.total)" : nil,
                    x.proofread.detail.isEmpty ? nil : x.proofread.detail,
                    timeLeftLabel(x.proofread, now: now),
                ]) : nil
            let saveDetail: String? = x.hasSave && !x.save.detail.isEmpty ? x.save.detail : nil
            views.append(
                card(
                    MavioStrings.subtitlesSteps,
                    [
                        stepRow(MavioStrings.subtitlesStepAudio, x.hasAudio ? x.audio : nil, audioDetail),
                        stepRow(MavioStrings.subtitlesStepLanguage, x.hasLanguage ? x.language : nil, langDetail),
                        stepRow(
                            MavioStrings.subtitlesStepTranscribe, x.hasTranscribe ? x.transcribe : nil, transcribeDetail
                        ),
                        stepRow(
                            MavioStrings.subtitlesStepProofread, x.hasProofread ? x.proofread : nil, proofreadDetail),
                        stepRow(MavioStrings.subtitlesStepSave, x.hasSave ? x.save : nil, saveDetail),
                    ]))

            if !x.cues.isEmpty {
                let tail = x.cues.suffix(previewLines)
                let cueRows = tail.map { cue in
                    FormRow(
                        cue.text,
                        accessory: NSTextField.label(
                            clockLabel(TimeInterval(cue.start.seconds)), theme.fonts.footnote,
                            color: theme.colors.textSecondary),
                        theme: theme)
                }
                views.append(card(MavioStrings.subtitlesPreview, footer: MavioStrings.subtitlesPreviewFooter, cueRows))
            }

            if !x.translations.isEmpty {
                let trRows = x.translations.map { t in
                    FormRow(
                        SubtitlesNaming.languageName(t.language.language),
                        subtitle: t.error.isEmpty ? nil : t.error,
                        accessory: NSTextField.label(
                            jobLabel(t.state), theme.fonts.callout, color: theme.colors.textSecondary),
                        theme: theme)
                }
                views.append(card(MavioStrings.subtitlesTranslationsOf, trRows))
            }

            return views
        }
    }
#endif
