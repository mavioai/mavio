#if os(macOS)
    import AppKit
    import MavioMac

    /// Adult Content (docs/clients.md §6.3.35): where adult content appears
    /// for the user on the server, saved as it is chosen, and Hide on This
    /// Device, which a user who does not administer the server only turns
    /// on. While the device hides adult content, the placement is shown but
    /// not chosen.
    final class AdultPage: ServerPage {
        private var state: Mavio_Jav_V1_GetStateResponse?
        private var admin = false
        private var failure: String?
        private var busy = false
        private lazy var form = FormPage(title: MavioStrings.settingsAdult, theme: theme)

        override func viewDidLoad() {
            super.viewDidLoad()
            title = MavioStrings.settingsAdult
        }

        override func appeared() {
            run { [weak self] in await self?.load() }
        }

        private func render() {
            guard let state else {
                if let failure {
                    showError(failure) { [weak self] in
                        self?.show(LoadingView())
                        self?.appeared()
                    }
                }
                return
            }
            let choices = AdultPlacementChoice.allCases
            let choice = AdultPlacementChoice(state.placement)
            let popup = ActionPopUp(options: choices.map(\.title), selected: choices.firstIndex(of: choice) ?? 0) {
                [weak self] in self?.choose(choices[$0])
            }
            popup.isEnabled = !state.deviceHidden && !busy
            let placement = FormRow(
                MavioStrings.settingsAdultPlacement, subtitle: choice.detail,
                accessory: popup, theme: theme)
            let toggle = ActionSwitch(isOn: state.deviceHidden) { [weak self] in self?.hide($0) }
            // Only an administrator shows adult content again.
            toggle.isEnabled = !busy && (!state.deviceHidden || admin)
            let hide = FormRow(
                MavioStrings.settingsHideAdultOnDevice,
                subtitle: admin
                    ? MavioStrings.settingsHideAdultOnDeviceAdminDetail : MavioStrings.settingsHideAdultOnDeviceDetail,
                accessory: toggle, theme: theme)
            form.setSections([
                section(
                    MavioStrings.settingsAdultMessage,
                    footer: state.deviceHidden ? MavioStrings.settingsAdultHiddenOnDevice : nil, [placement]),
                section(footer: failure, [hide]),
            ])
            show(form)
            refocus()
        }

        private func load() async {
            async let administers = model.administers(server)
            do {
                state = try await model.adultState(server)
                failure = nil
            } catch is CancellationError {
                return
            } catch {
                failure = error.reason
            }
            admin = await administers ?? false
            render()
        }

        private func choose(_ choice: AdultPlacementChoice) {
            change { [weak self] in
                guard let self else { return }
                try await model.setAdultPlacement(server, choice.placement)
            }
        }

        private func hide(_ hidden: Bool) {
            change { [weak self] in
                guard let self else { return }
                try await model.setAdultHidden(server, hidden: hidden)
            }
        }

        /// Saves a change, then reads the state again.
        private func change(_ save: @escaping @MainActor () async throws -> Void) {
            busy = true
            render()
            run { [weak self] in
                var failed: String?
                do {
                    try await save()
                } catch {
                    failed = error.reason
                }
                guard let self else { return }
                busy = false
                await load()
                if let failed {
                    failure = failed
                    render()
                }
            }
        }
    }
#endif
