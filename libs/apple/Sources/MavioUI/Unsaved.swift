import MavioDesign
import SwiftUI

// Leaving a form or an editing sheet whose changes are not saved asks
// first, as the web UI's (docs/clients.md §6): its back button or Cancel,
// a sheet's swipe down, and Apple TV's Menu. A save that succeeds leaves
// without asking, as nothing is changed once it is saved.

extension View {
    /// Asks before leaving while changed, offering to discard the changes.
    /// A page pushed on a stack trades its back button for one that asks;
    /// a sheet's form, when sheet, has Cancel, which asks, and cannot be
    /// swiped away while changed.
    public func unsavedGuard(_ changed: Bool, sheet: Bool = false) -> some View {
        modifier(UnsavedGuard(changed: changed, sheet: sheet))
    }
}

private struct UnsavedGuard: ViewModifier {
    let changed: Bool
    let sheet: Bool
    @Environment(\.dismiss) private var dismiss
    @State private var asking = false

    func body(content: Content) -> some View {
        exiting(
            content
                .navigationBarBackButtonHidden(changed && !sheet)
                .toolbar { leaving }
                .interactiveDismissDisabled(changed)
        )
        .alert(MavioStrings.unsavedTitle, isPresented: $asking) {
            Button(MavioStrings.unsavedDiscard, role: .destructive) { dismiss() }
            Button(MavioStrings.actionCancel, role: .cancel) {}
        } message: {
            Text(MavioStrings.unsavedMessage)
        }
    }

    /// Cancel of a sheet, or the back button of a changed page.
    @ToolbarContentBuilder private var leaving: some ToolbarContent {
        if sheet {
            ToolbarItem(placement: .cancellationAction) {
                Button(MavioStrings.actionCancel, action: leave)
            }
        }
        if !sheet && changed && hasBackButton {
            ToolbarItem(placement: .navigation) {
                Button(action: leave) {
                    Label(MavioStrings.actionBack, systemImage: "chevron.backward")
                }
            }
        }
    }

    /// Apple TV's Menu asking while changed.
    private func exiting(_ view: some View) -> some View {
        #if os(tvOS)
            let ask: (() -> Void)? = changed ? { asking = true } : nil
            return view.onExitCommand(perform: ask)
        #else
            return view
        #endif
    }

    /// Whether a pushed page has a back button to trade: Apple TV returns
    /// with Menu instead.
    private var hasBackButton: Bool {
        #if os(tvOS)
            false
        #else
            true
        #endif
    }

    /// Leaves, asking first while changed.
    private func leave() {
        if changed { asking = true } else { dismiss() }
    }
}
