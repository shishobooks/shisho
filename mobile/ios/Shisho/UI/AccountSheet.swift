import SwiftUI

/// The signed-in account: which server, the versions on both sides, the
/// last sync, the app's acknowledgements, and signing out, with every other
/// account on this device to switch to at once, each with its own copy of
/// its library.
struct AccountSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var confirmingSignOut = false
    @State private var showingDiagnostics = false
    @State private var showingAcknowledgements = false
    @State private var showingLook = false
    @State private var syncState: SyncState?
    @State private var removal: AccountRemoval?
    @State private var addingAddress = false
    /// An address just added that didn't answer, which the card says.
    @State private var addedUnreachable = false
    /// About the space a line of an address has under its baseline, which
    /// the In use badge's box gets below it, when it's under the address, to
    /// match. Android measures it from the text instead.
    @ScaledMetric(relativeTo: .subheadline) private var underBaseline: CGFloat = 4.5

    var body: some View {
        NavigationStack {
            ScrollView {
                // As saved now, as with addresses added here.
                if let account = model.currentAccount {
                    VStack(spacing: 20) {
                        identity(account)
                        accountsCard(account)
                        addressesCard
                        detailsCard(account)
                        acknowledgementsCard
                        actions
                        Text("Signing out stops this device syncing with your account. The library stays on it, and signing in again brings it up to date.")
                            .font(.geist(.footnote))
                            .foregroundStyle(Theme.mutedForeground)
                            .multilineTextAlignment(.center)
                            .padding(.horizontal, 8)
                    }
                    .padding(20)
                    .frame(maxWidth: 520)
                    .frame(maxWidth: .infinity)
                }
            }
            .background(Theme.background)
            // The sheet's own, the system's gray, shows wherever the
            // content's doesn't reach, as along the bottom on some phones.
            .presentationBackground(Theme.background)
            .navigationTitle("Account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                        .font(.geist(.body, weight: .semibold))
                        .accessibilityIdentifier("account.done")
                }
            }
            .sheet(isPresented: $showingDiagnostics) {
                DiagnosticsSheet()
            }
            .sheet(isPresented: $showingAcknowledgements) {
                AcknowledgementsSheet()
            }
            .confirmationDialog(signOutTitle, isPresented: $confirmingSignOut, titleVisibility: .visible) {
                Button("Sign Out", role: .destructive) {
                    dismiss()
                    Task { await model.signOut() }
                }
                .accessibilityIdentifier("account.signOut.confirm")
            }
        }
        .tint(Theme.primary)
        .sheetDetents([.medium, .large])
        .presentationDragIndicator(.visible)
        .presentationCornerRadius(24)
        .observing(model.session?.store, id: model.session?.account.id ?? "", into: $syncState) { db in
            try CatalogStore.syncState(db)
        }
    }

    /// Every account on this device: tapping one opens its library at once,
    /// from its own copy, and syncs it. Pressing and holding one, as
    /// VoiceOver's actions do, makes it primary or stops it being primary.
    /// It also offers to remove a signed-out one from this device, and the
    /// sheet stays open without it.
    private func accountsCard(_ current: Account) -> some View {
        let all = model.allAccounts
        let primaryID = model.primaryAccountID
        return VStack(spacing: 8) {
            VStack(spacing: 0) {
                ForEach(all) { account in
                    let signedOut = model.isSignedOut(account)
                    let isPrimary = account.id == primaryID
                    let primaryAction = model.primaryAction(for: account, primaryID: primaryID, accountCount: all.count)
                    Button {
                        guard account.id != current.id else { return }
                        dismiss()
                        model.switchAccount(to: account.id)
                    } label: {
                        HStack(spacing: 12) {
                            AccountAvatar(account: account, size: 32)
                            VStack(alignment: .leading, spacing: 2) {
                                // The badge goes under the name when they don't
                                // fit side by side, so the name doesn't break
                                // mid-word for it.
                                if isPrimary {
                                    ViewThatFits(in: .horizontal) {
                                        HStack(spacing: 6) {
                                            username(account)
                                            PrimaryAccountBadge()
                                        }
                                        VStack(alignment: .leading, spacing: 4) {
                                            username(account)
                                            PrimaryAccountBadge()
                                        }
                                    }
                                } else {
                                    username(account)
                                }
                                Text(signedOut
                                     ? String(localized: "\(account.serverName) · Signed out")
                                     : account.serverName)
                                    .font(.geist(.footnote))
                                    .foregroundStyle(Theme.mutedForeground)
                                    .lineLimit(1)
                            }
                            Spacer()
                            if account.id == current.id {
                                Icon(.check, size: 18, relativeTo: .subheadline)
                                    .foregroundStyle(Theme.primary)
                            }
                        }
                        .padding(.horizontal, 16)
                        .frame(minHeight: 56)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(account.id == current.id ? .isSelected : [])
                    .accessibilityHint(account.id == current.id ? "" : String(localized: "Switches to this account"))
                    .accessibilityIdentifier("account.switch.\(account.username)")
                    .contextMenu {
                        switch primaryAction {
                        case .remove:
                            Button { model.setPrimaryAccount(nil) } label: {
                                Label("Remove Primary Status", menuIcon: .starOff)
                            }
                            .accessibilityIdentifier("account.primary.remove")
                        case .make:
                            Button { model.setPrimaryAccount(account.id) } label: {
                                Label("Make Primary", menuIcon: .star)
                            }
                            .accessibilityIdentifier("account.primary.make")
                        case nil:
                            EmptyView()
                        }
                        if signedOut {
                            Button(role: .destructive) { askToRemove(account) } label: {
                                Label("Remove from This Device", menuIcon: .trash)
                            }
                            .accessibilityIdentifier("account.remove")
                        }
                    }
                    .accessibilityActions {
                        switch primaryAction {
                        case .remove:
                            Button("Remove Primary Status") { model.setPrimaryAccount(nil) }
                        case .make:
                            Button("Make Primary") { model.setPrimaryAccount(account.id) }
                        case nil:
                            EmptyView()
                        }
                        if signedOut {
                            Button("Remove from This Device") { askToRemove(account) }
                        }
                    }
                    Divider().overlay(Theme.border)
                }
                Button {
                    dismiss()
                    model.addingAccount = true
                } label: {
                    Label("Add Server", icon: .plus, size: 17)
                        .font(.geist(.subheadline, weight: .semibold))
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 16)
                        .frame(minHeight: 48)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.primary)
                .accessibilityIdentifier("account.add")
            }
            .cardStyle()
            .confirmingRemoval($removal)
            if all.count > 1 {
                Text("The primary account opens each time the app starts. Press and hold an account to change it.")
                    .font(.geist(.footnote))
                    .foregroundStyle(Theme.mutedForeground)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 16)
            }
        }
    }

    private func username(_ account: Account) -> some View {
        Text(account.username)
            .font(.geist(.subheadline, weight: .semibold))
            .foregroundStyle(Theme.foreground)
    }

    private func askToRemove(_ account: Account) {
        Task { removal = AccountRemoval(account: account, unsentChanges: await model.unsentChanges(account)) }
    }

    /// Names the account as well as its server, since several accounts can
    /// be on one server.
    private var signOutTitle: String {
        guard let account = model.currentAccount else { return String(localized: "Sign out?") }
        return String(localized: "Sign out \(account.username) on \(account.serverNameInText)?")
    }

    private func identity(_ account: Account) -> some View {
        VStack(spacing: 10) {
            Button { showingLook = true } label: {
                AccountAvatar(account: account, size: 68)
                    .overlay(alignment: .bottomTrailing) {
                        Icon(.pencil, size: 13, relativeTo: nil)
                            .foregroundStyle(Theme.foreground)
                            .frame(width: 26, height: 26)
                            .background(Theme.card, in: Circle())
                            .overlay(Circle().strokeBorder(Theme.border))
                            .offset(x: 2, y: 2)
                    }
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Change avatar")
            .accessibilityHint("Picks a color and an icon for this account")
            .accessibilityIdentifier("account.avatar")
            Text(account.username)
                .font(.geist(.title3, weight: .bold))
            Text(account.serverNameInText)
                .font(.geist(.subheadline))
                .foregroundStyle(Theme.mutedForeground)
        }
        .padding(.top, 4)
        .sheet(isPresented: $showingLook) {
            AccountLookSheet(account: account)
        }
    }

    /// The account's Server Addresses, in order of preference, marking the
    /// one in use, to add to, remove from, and reorder.
    private var addressesCard: some View {
        let addresses = model.currentAccount?.addresses ?? []
        return VStack(alignment: .leading, spacing: 8) {
            Text("Addresses")
                .font(.geist(.subheadline))
                .foregroundStyle(Theme.mutedForeground)
                .padding(.horizontal, 16)
                .accessibilityAddTraits(.isHeader)
                // On the header, not the card: on a container it would
                // replace its rows' own.
                .accessibilityIdentifier("account.addresses")
            VStack(spacing: 0) {
                ForEach(Array(addresses.enumerated()), id: \.element) { index, address in
                    addressRow(address, index: index, count: addresses.count)
                    Divider().overlay(Theme.border)
                }
                if model.addressShown.address == nil {
                    Text("None answering")
                        .font(.geist(.subheadline))
                        .foregroundStyle(Theme.mutedForeground)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 16)
                        .padding(.vertical, 12)
                        .accessibilityIdentifier("account.addresses.none")
                    Divider().overlay(Theme.border)
                }
                Button {
                    addedUnreachable = false
                    addingAddress = true
                } label: {
                    Label("Add Address", icon: .plus, size: 17)
                        .font(.geist(.subheadline, weight: .semibold))
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(.horizontal, 16)
                        .frame(minHeight: 48)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(Theme.primary)
                .accessibilityIdentifier("account.address.add")
            }
            .cardStyle()
            if addedUnreachable {
                Text("Added, but it couldn't be reached just now. The app uses it whenever it answers.")
                    .font(.geist(.footnote))
                    .foregroundStyle(Theme.mutedForeground)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, 16)
                    .accessibilityIdentifier("account.addresses.note")
            }
            Text("The app uses the first address in this list that answers. Put the one for your home network first.")
                .font(.geist(.footnote))
                .foregroundStyle(Theme.mutedForeground)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 16)
        }
        .sheet(isPresented: $addingAddress) {
            AddAddressSheet { added in
                addedUnreachable = added == .savedUnreachable
            }
        }
    }

    private func addressRow(_ address: URL, index: Int, count: Int) -> some View {
        let inUse = model.addressShown.address == address
        let text = Text(verbatim: ServerAddresses.breakingAnywhere(address.absoluteString))
            .font(.geist(.subheadline))
            .foregroundStyle(Theme.foreground)
            .accessibilityLabel(Text(verbatim: address.absoluteString))
            .accessibilityIdentifier("account.address.\(index)")
        let badge = Badge(text: String(localized: "In use"))
            .accessibilityIdentifier("account.address.\(index).inUse")
        return HStack(spacing: 10) {
            // The badge goes under the address when they don't fit side by
            // side, and a long address wraps, filling its lines, rather than
            // hiding its middle.
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 6) {
                    text.fixedSize()
                    if inUse { badge }
                }
                VStack(alignment: .leading, spacing: 4) {
                    text.fixedSize(horizontal: false, vertical: true)
                    if inUse { badge.padding(.bottom, underBaseline) }
                }
            }
            // A line of the address and this come to about the row's minimum
            // height, so a wrapped address is inset as a one-line one is,
            // rather than a one-line one being centered in a taller row.
            .padding(.vertical, 14)
            Spacer(minLength: 0)
            Menu {
                if index > 0 {
                    Button { model.moveAddress(address, by: -1) } label: {
                        Label("Move Up", menuIcon: .arrowUp)
                    }
                    .accessibilityIdentifier("account.address.moveUp")
                }
                if index < count - 1 {
                    Button { model.moveAddress(address, by: 1) } label: {
                        Label("Move Down", menuIcon: .arrowDown)
                    }
                    .accessibilityIdentifier("account.address.moveDown")
                }
                Button(role: .destructive) { model.removeAddress(address) } label: {
                    Label("Remove", menuIcon: .trash)
                }
                .disabled(count <= 1)
                .accessibilityIdentifier("account.address.remove")
            } label: {
                Icon(.ellipsis, size: 18, relativeTo: .subheadline)
                    .foregroundStyle(Theme.mutedForeground)
                    .frame(minWidth: 44, minHeight: 44)
            }
            .accessibilityLabel(String(localized: "Address options"))
            .accessibilityValue(inUse ? String(localized: "In use") : "")
            .accessibilityIdentifier("account.address.\(index).menu")
        }
        .padding(.leading, 16)
        .padding(.trailing, 4)
        .frame(minHeight: 48)
    }

    private func detailsCard(_ account: Account) -> some View {
        VStack(spacing: 0) {
            row("Server version", value: account.serverVersion)
            Divider().overlay(Theme.border)
            row("App version", value: Installation.appVersion)
            Divider().overlay(Theme.border)
            HStack {
                Text("Last synced")
                    .foregroundStyle(Theme.mutedForeground)
                Spacer()
                if model.isSyncing {
                    ProgressView().controlSize(.small)
                } else if let date = syncState?.lastSyncedAt {
                    Text(date, format: .relative(presentation: .named))
                } else {
                    Text("Never")
                }
            }
            .font(.geist(.subheadline))
            .padding(.horizontal, 16)
            .frame(minHeight: 48)
            .accessibilityElement(children: .combine)
        }
        .cardStyle()
    }

    /// Opens what the app ships under licenses that ask to be passed on.
    private var acknowledgementsCard: some View {
        Button {
            showingAcknowledgements = true
        } label: {
            HStack(spacing: 12) {
                Text("Acknowledgements")
                    .foregroundStyle(Theme.foreground)
                Spacer()
                Icon(.chevronRight, size: 16, relativeTo: .subheadline)
                    .foregroundStyle(Theme.mutedForeground)
                    .accessibilityHidden(true)
            }
            .font(.geist(.subheadline))
            .padding(.horizontal, 16)
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .cardStyle()
        .accessibilityIdentifier("account.acknowledgements")
    }

    private func row(_ label: LocalizedStringKey, value: String) -> some View {
        HStack(spacing: 12) {
            Text(label)
                .foregroundStyle(Theme.mutedForeground)
            Spacer()
            Text(value)
                .lineLimit(1)
                .truncationMode(.middle)
        }
        .font(.geist(.subheadline))
        .padding(.horizontal, 16)
        .frame(minHeight: 48)
        .accessibilityElement(children: .combine)
    }

    private var actions: some View {
        VStack(spacing: 10) {
            Button {
                Task { await model.syncNow() }
            } label: {
                Label("Sync Now", icon: .refresh)
            }
            .buttonStyle(OutlineButtonStyle())
            .disabled(model.isSyncing)
            .accessibilityIdentifier("account.sync")

            Button {
                showingDiagnostics = true
            } label: {
                Label("Export Diagnostics", icon: .fileSearch)
            }
            .buttonStyle(OutlineButtonStyle())
            .accessibilityIdentifier("account.diagnostics")

            Button(role: .destructive) {
                confirmingSignOut = true
            } label: {
                Label("Sign Out", icon: .logOut)
            }
            .buttonStyle(OutlineButtonStyle(role: .destructive))
            .accessibilityIdentifier("account.signOut")
        }
    }
}

/// The diagnostics export: the device's log of syncs, journal results, and
/// player errors, with server addresses and credentials removed, shown in
/// full before it's shared. Titles are left out unless included.
struct DiagnosticsSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var includeTitles = false
    @State private var text: String?
    @State private var file: URL?

    var body: some View {
        NavigationStack {
            VStack(alignment: .leading, spacing: 14) {
                SettingsCard {
                    SettingToggle(title: "Include titles",
                                  description: "Server addresses and sign-in details are always removed. Books and Files are named by id unless you include titles.",
                                  isOn: $includeTitles, identifier: "diagnostics.includeTitles")
                }
                ScrollView {
                    Text(text ?? "")
                        .font(.geistMono(.caption))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
                .background(Theme.card, in: RoundedRectangle(cornerRadius: Theme.radius, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: Theme.radius, style: .continuous).strokeBorder(Theme.border))
                .accessibilityIdentifier("diagnostics.text")
            }
            .padding(20)
            .background(Theme.background)
            .presentationBackground(Theme.background)
            .navigationTitle("Diagnostics")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Done") { dismiss() }
                        .accessibilityIdentifier("diagnostics.done")
                }
                ToolbarItem(placement: .primaryAction) {
                    if let file {
                        // Sized as the other bar buttons' icons, so it sits in the
                        // middle of its circle.
                        ShareLink(item: file) {
                            Icon(.share, size: 20, relativeTo: nil)
                        }
                        .accessibilityLabel("Share")
                        .accessibilityIdentifier("diagnostics.share")
                    }
                }
            }
            .task(id: includeTitles) {
                let exported = await model.diagnosticsText(includeTitles: includeTitles)
                text = exported
                let url = FileManager.default.temporaryDirectory.appendingPathComponent("Shisho Diagnostics.txt")
                file = (try? Data(exported.utf8).write(to: url, options: .atomic)) == nil ? nil : url
            }
        }
        .tint(Theme.primary)
        .presentationDragIndicator(.visible)
    }
}

/// Marks the account the app opens each time it starts.
private struct PrimaryAccountBadge: View {
    var body: some View {
        Badge(text: String(localized: "Primary"))
    }
}

/// A small label in the primary color, beside what it marks.
private struct Badge: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.geist(.caption2, weight: .semibold))
            .foregroundStyle(Theme.primary)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Theme.primary.opacity(0.12), in: RoundedRectangle(cornerRadius: 4, style: .continuous))
            .fixedSize()
    }
}

/// Adds an address to the account showing, once it has said which server it
/// is: another server's is refused, and one that doesn't answer is kept.
private struct AddAddressSheet: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var text = ""
    @State private var busy = false
    @State private var adding: Task<Void, Never>?
    @State private var message: String?
    @FocusState private var focused: Bool
    let added: (AppModel.AddedAddress) -> Void

    var body: some View {
        // Laid out as sign-in is, and as Android's is: the labeled field, any
        // problem under it, and Add below them.
        NavigationStack {
            // Scrolls at large text sizes, where a problem shown pushes the
            // rest past the keyboard.
            ScrollView {
                VStack(spacing: 18) {
                    LabeledInput(label: "Address", icon: .server, focused: focused) {
                        TextField(text: $text, prompt: Text(verbatim: "https://shisho.example.com")) {
                            Text("Address")
                        }
                        .textContentType(.URL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .submitLabel(.done)
                        .focused($focused)
                        .onSubmit(add)
                        .onChange(of: text) {
                            message = nil
                            // What was being checked isn't what's there now.
                            if busy {
                                adding?.cancel()
                                busy = false
                            }
                        }
                        .accessibilityIdentifier("address.field")
                    }
                    if let message {
                        NoticeCard(text: message, icon: .triangleAlert, tint: Theme.destructive) { EmptyView() }
                            .accessibilityIdentifier("address.message")
                    }
                    Button(action: add) {
                        ZStack {
                            Text("Add").opacity(busy ? 0 : 1)
                            if busy {
                                ProgressView()
                                    .tint(Theme.primaryForeground)
                            }
                        }
                    }
                    .buttonStyle(PrimaryButtonStyle())
                    .disabled(busy || text.trimmingCharacters(in: .whitespaces).isEmpty)
                    .accessibilityIdentifier("address.save")
                }
                .padding(20)
            }
            .scrollBounceBehavior(.basedOnSize)
            .background(Theme.background)
            .presentationBackground(Theme.background)
            .navigationTitle("Add Address")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    // At once, not once the sheet has gone, so an address
                    // that answers meanwhile isn't added.
                    Button("Cancel") {
                        adding?.cancel()
                        dismiss()
                    }
                    .accessibilityIdentifier("address.cancel")
                }
            }
            .onAppear { focused = true }
            // Closing it cancels an address still being asked.
            .onDisappear { adding?.cancel() }
        }
        .tint(Theme.primary)
        // Full height, so the keyboard leaves the Add button in view.
        .presentationDetents([.large])
        .presentationDragIndicator(.visible)
    }

    private func add() {
        guard !busy, !text.trimmingCharacters(in: .whitespaces).isEmpty else { return }
        busy = true
        message = nil
        adding = Task {
            let result = await model.addAddress(text)
            guard !Task.isCancelled else { return }
            busy = false
            switch result {
            case nil:
                dismiss()
            case .saved?, .savedUnreachable?:
                if let result { added(result) }
                dismiss()
            case .refused?:
                message = String(localized: "That address is a different Shisho server, so it can't be added to this account.")
            case .alreadyListed?:
                message = String(localized: "This account already has that address.")
            case .invalid(let problem)?:
                message = problem
            }
        }
    }
}
