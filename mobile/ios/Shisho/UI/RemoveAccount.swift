import SwiftUI

/// A signed-out account the user asked to remove from this device, with how
/// many changes it never sent, counted before asking, or nil when they
/// couldn't be.
struct AccountRemoval: Identifiable {
    let account: Account
    let unsentChanges: Int?
    var id: String { account.id }
}

extension View {
    /// Asks before removing a signed-out account from this device, naming it
    /// as signing out does, and saying what goes with it.
    func confirmingRemoval(_ removal: Binding<AccountRemoval?>) -> some View {
        modifier(ConfirmAccountRemoval(removal: removal))
    }
}

private struct ConfirmAccountRemoval: ViewModifier {
    @Environment(AppModel.self) private var model
    @Binding var removal: AccountRemoval?

    func body(content: Content) -> some View {
        content.confirmationDialog(
            title,
            isPresented: Binding(get: { removal != nil }, set: { if !$0 { removal = nil } }),
            titleVisibility: .visible,
            presenting: removal
        ) { removal in
            Button("Remove from This Device", role: .destructive) {
                Task { await model.removeAccount(removal.account.id) }
            }
            .accessibilityIdentifier("account.remove.confirm")
        } message: { removal in
            Text(message(removal))
        }
    }

    private var title: String {
        guard let account = removal?.account else { return String(localized: "Remove from This Device") }
        return String(localized: "Remove \(account.username) on \(account.serverURL.host() ?? account.serverURL.absoluteString)?")
    }

    private func message(_ removal: AccountRemoval) -> String {
        let deleted = String(localized: "Its copy of the library, its Downloads, and its settings will be deleted from this device.")
        switch removal.unsentChanges {
        case 1:
            return deleted + " " + String(localized: "A change made on this device never reached the server and will be lost.")
        case let count? where count > 1:
            return deleted + " " + String(localized: "\(count) changes made on this device never reached the server and will be lost.")
        // Changes that couldn't be counted might be there, so they're
        // warned of too.
        case nil:
            return deleted + " " + String(localized: "The app couldn't tell whether every change made on this device reached the server. Any that didn't will be lost.")
        default:
            return deleted
        }
    }
}
