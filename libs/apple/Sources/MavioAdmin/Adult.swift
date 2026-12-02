import MavioKit
import MavioUI
import SwiftUI

/// Adult Content (docs/clients.md §6.3.35): where adult content appears for
/// the user on the server, saved as it is chosen, and Hide on This Device,
/// which a user who does not administer the server only turns on. While the
/// device hides adult content, the placement is shown but not chosen.
struct AdultView: View {
    let server: ServerRecord
    @Environment(AppModel.self) private var model
    @Environment(\.theme) private var theme
    @State private var state: Mavio_Jav_V1_GetStateResponse?
    @State private var admin = false
    @State private var failure: String?
    @State private var busy = false

    var body: some View {
        SettingsList {
            if let state {
                let choice = AdultPlacementChoice(state.placement)
                Section {
                    Picker(selection: Binding(get: { choice }, set: choose)) {
                        ForEach(AdultPlacementChoice.allCases, id: \.self) { Text($0.title).tag($0) }
                    } label: {
                        RowLabel(label: MavioStrings.settingsAdultPlacement, detail: choice.detail)
                    }
                    .disabled(state.deviceHidden || busy)
                } header: {
                    Text(MavioStrings.settingsAdultMessage)
                } footer: {
                    if state.deviceHidden { Text(MavioStrings.settingsAdultHiddenOnDevice) }
                }
                Section {
                    Toggle(isOn: Binding(get: { state.deviceHidden }, set: hide)) {
                        RowLabel(
                            label: MavioStrings.settingsHideAdultOnDevice,
                            detail: admin
                                ? MavioStrings.settingsHideAdultOnDeviceAdminDetail
                                : MavioStrings.settingsHideAdultOnDeviceDetail)
                    }
                    // Only an administrator shows adult content again.
                    .disabled(busy || (state.deviceHidden && !admin))
                } footer: {
                    if let failure { Text(failure).foregroundStyle(theme.colors.danger) }
                }
            } else if let failure {
                Section { Text(failure).foregroundStyle(theme.colors.danger) }
            }
        }
        .overlay { if state == nil && failure == nil { ProgressView() } }
        .hiddenListBackground()
        .background(theme.colors.background)
        .navigationTitle(MavioStrings.settingsAdult)
        .inlineTitle()
        .pullToRefresh { await load() }
        .task { await load() }
    }

    private func load() async {
        async let administers = model.administers(server)
        do {
            state = try await model.adultState(server)
            failure = nil
        } catch is CancellationError {
        } catch {
            failure = error.reason
        }
        admin = await administers ?? false
    }

    private func choose(_ choice: AdultPlacementChoice) {
        change { try await model.setAdultPlacement(server, choice.placement) }
    }

    private func hide(_ hidden: Bool) {
        change { try await model.setAdultHidden(server, hidden: hidden) }
    }

    /// Saves a change, then reads the state again.
    private func change(_ save: @escaping @MainActor () async throws -> Void) {
        busy = true
        Task {
            defer { busy = false }
            do {
                try await save()
                failure = nil
            } catch {
                failure = error.reason
            }
            await load()
        }
    }
}
