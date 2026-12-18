import SwiftUI

struct SignInView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.horizontalSizeClass) private var sizeClass
    @State private var server = ""
    @State private var username = ""
    @State private var password = ""
    @State private var busy = false
    @State private var error: SignInError?
    @State private var failures = 0
    @State private var removal: AccountRemoval?
    /// A sign-in at a new address of an account on this device, which is
    /// asked whether to add the address to it instead.
    @State private var addressOffer: AddressOffer?
    @FocusState private var focus: Field?
    /// Signing in to another account, from the Account sheet: the screen
    /// opens as a sheet that can be cancelled.
    var addingAccount = false

    private enum Field: CaseIterable { case server, username, password }

    /// The keyboard bar's height and a margin under the focused field.
    private static let keyboardBarClearance: CGFloat = 64

    private var canSubmit: Bool {
        !busy && !server.isEmpty && !username.isEmpty && !password.isEmpty
    }

    var body: some View {
        ScrollViewReader { scroller in
            GeometryReader { proxy in
                ScrollView {
                    VStack(spacing: 28) {
                        if !addingAccount {
                            brand
                                .padding(.top, 48)
                        }

                        if addingAccount {
                            Text("Sign in to another server, or as someone else on this one. Switch between them in Account.")
                                .font(.geist(.subheadline))
                                .foregroundStyle(Theme.mutedForeground)
                                .multilineTextAlignment(.center)
                                .padding(.top, 16)
                        } else if let account = model.signedOutAccount, model.serverReplacedAccountID == account.id {
                            // Kept with an error under the form, so the
                            // account can still be removed when signing in
                            // to it fails.
                            NoticeCard(
                                text: String(localized: "The server at \(account.serverNameInText) was set up again since \(account.username) signed in, so it's a different server now. Sign in again to start fresh on it. Changes this device hadn't sent were for the earlier server, so none go to this one."),
                                icon: .server,
                                tint: Theme.primary
                            ) { removeLink(account) }
                            .accessibilityIdentifier("signin.serverReplaced")
                        } else if let account = model.signedOutAccount {
                            NoticeCard(
                                text: String(localized: "This device was signed out of \(account.username) on \(account.serverNameInText). Sign in again to keep syncing. Everything on this device is still here."),
                                icon: .userX,
                                tint: Theme.primary
                            ) { removeLink(account) }
                            .accessibilityIdentifier("signin.signedOut")
                        }

                        VStack(spacing: 16) {
                            LabeledInput(label: "Server", icon: .server, focused: focus == .server) {
                                // Verbatim: a LocalizedStringKey reads Markdown,
                                // which can draw a bare address as a blue link.
                                TextField(text: $server, prompt: Text(verbatim: "https://shisho.example.com")) {
                                    Text("Server address")
                                }
                                .textContentType(.URL)
                                .keyboardType(.URL)
                                .textInputAutocapitalization(.never)
                                .autocorrectionDisabled()
                                .submitLabel(.next)
                                .focused($focus, equals: .server)
                                .onSubmit { focus = .username }
                                .accessibilityLabel("Server address")
                                .accessibilityIdentifier("signin.server")
                            }
                            .id(Field.server)
                            LabeledInput(label: "Username", icon: .user, focused: focus == .username) {
                                TextField("Username", text: $username)
                                    .textContentType(.username)
                                    .textInputAutocapitalization(.never)
                                    .autocorrectionDisabled()
                                    .submitLabel(.next)
                                    .focused($focus, equals: .username)
                                    .onSubmit { focus = .password }
                                    .accessibilityIdentifier("signin.username")
                            }
                            .id(Field.username)
                            LabeledInput(label: "Password", icon: .lock, focused: focus == .password) {
                                SecureField("Password", text: $password)
                                    .textContentType(.password)
                                    .submitLabel(.go)
                                    .focused($focus, equals: .password)
                                    .onSubmit(submit)
                                    .accessibilityIdentifier("signin.password")
                            }
                            .id(Field.password)
                        }

                        if let error {
                            NoticeCard(text: error.message, icon: .triangleAlert, tint: Theme.destructive) {
                                if error.offersUpdate {
                                    UpdateAppLink()
                                }
                                if error.offersSettings {
                                    SettingsLink()
                                }
                            }
                            .accessibilityIdentifier("signin.error")
                            .transition(.move(edge: .top).combined(with: .opacity))
                        }

                        VStack(spacing: 14) {
                            Button(action: submit) {
                                ZStack {
                                    Text("Sign In").opacity(busy ? 0 : 1)
                                    if busy {
                                        ProgressView()
                                            .tint(Theme.primaryForeground)
                                            .accessibilityLabel("Signing in")
                                    }
                                }
                            }
                            .buttonStyle(PrimaryButtonStyle())
                            .disabled(!canSubmit)
                            .accessibilityIdentifier("signin.submit")

                            Text("Use the same username and password as on the web. The server's address is the one you open in a browser.")
                                .font(.geist(.footnote))
                                .foregroundStyle(Theme.mutedForeground)
                                .multilineTextAlignment(.center)
                        }

                        if !addingAccount {
                            // Not while a sign-in is under way, whose answer
                            // would open its account over the one picked.
                            OtherAccounts(remove: askToRemove)
                                .disabled(busy)
                        }
                    }
                    .padding(.horizontal, 24)
                    .padding(.bottom, 32)
                    .frame(maxWidth: 460)
                    .frame(maxWidth: .infinity)
                    // Centered on an iPad's tall screen, where the form at the
                    // top leaves most of the screen empty under it. A phone's
                    // form nearly fills it, so it stays at the top.
                    .frame(minHeight: sizeClass == .regular ? proxy.size.height : nil)
                    .animation(.spring(response: 0.35, dampingFraction: 0.85), value: error?.message)
                }
                .scrollDismissesKeyboard(.interactively)
                // The bar of Previous, Next, and Done floats over the keyboard on
                // iOS 26 rather than being part of it, so the room the keyboard
                // takes doesn't count it: the focused field is kept above it too.
                .safeAreaPadding(.bottom, focus == nil ? 0 : Self.keyboardBarClearance)
                .onChange(of: focus) { _, field in
                    guard let field else { return }
                    // After the keyboard and the room above it have settled.
                    Task {
                        try? await Task.sleep(for: .milliseconds(50))
                        withAnimation(.easeOut(duration: 0.25)) {
                            scroller.scrollTo(field, anchor: UnitPoint(x: 0.5, y: 0.9))
                        }
                    }
                }
            }
        }
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Button { moveFocus(by: -1) } label: { Icon(.chevronUp, relativeTo: nil) }
                    .disabled(focus == Field.allCases.first)
                    .accessibilityLabel("Previous field")
                    .accessibilityIdentifier("keyboard.previous")
                Button { moveFocus(by: 1) } label: { Icon(.chevronDown, relativeTo: nil) }
                    .disabled(focus == Field.allCases.last)
                    .accessibilityLabel("Next field")
                    .accessibilityIdentifier("keyboard.next")
                Spacer()
                if #available(iOS 26, *) {
                    Button(role: .confirm) { focus = nil }
                        .accessibilityIdentifier("keyboard.done")
                } else {
                    Button("Done") { focus = nil }
                        .fontWeight(.semibold)
                        .accessibilityIdentifier("keyboard.done")
                }
            }
        }
        // A sign-in that couldn't get through while iOS asked for the Local
        // Network permission tries again once the prompt is answered.
        .onChange(of: scenePhase) { old, phase in
            if old == .inactive, phase == .active, error?.retriesWhenActive == true {
                submit()
            }
        }
        .background(backdrop)
        .sensoryFeedback(.error, trigger: failures)
        .onAppear {
            if let account = model.signedOutAccount {
                server = account.addresses.first?.absoluteString ?? ""
                username = account.username
            }
        }
        // Another signed-out account picked from the list below fills in its
        // details; removed from this device, the account's details go with
        // it, as they were never there.
        .onChange(of: model.signedOutAccount?.id) { _, _ in
            guard !addingAccount else { return }
            server = model.signedOutAccount?.addresses.first?.absoluteString ?? ""
            username = model.signedOutAccount?.username ?? ""
            password = ""
            error = nil
        }
        .confirmingRemoval($removal)
        .confirmationDialog(addressOfferTitle, isPresented: Binding(get: { addressOffer != nil }, set: { if !$0 { addressOffer = nil } }),
                            titleVisibility: .visible, presenting: addressOffer) { offer in
            Button("Add Address") {
                addressOffer = nil
                model.acceptAddressOffer(offer)
            }
            .accessibilityIdentifier("signin.addAddress.confirm")
            Button("Sign In Separately") {
                addressOffer = nil
                signIn(offeringAddress: false)
            }
            .accessibilityIdentifier("signin.addAddress.separate")
            Button("Cancel", role: .cancel) { addressOffer = nil }
                .accessibilityIdentifier("signin.addAddress.cancel")
        } message: { offer in
            Text("\(offer.account.username) is already on this device for this server. Adding the address lets it use this one too, without signing in again.")
        }
    }

    private var addressOfferTitle: String {
        guard let offer = addressOffer else { return "" }
        return String(localized: "Add this address to \(offer.account.username) on \(offer.account.serverNameInText)?")
    }

    /// Asks before removing a signed-out account from this device, with how
    /// many changes it never sent.
    private func askToRemove(_ account: Account) {
        Task { removal = AccountRemoval(account: account, unsentChanges: await model.unsentChanges(account)) }
    }

    /// Removes the signed-out account from this device instead of signing
    /// in to it again, as the Account sheet does.
    private func removeLink(_ account: Account) -> some View {
        Button(role: .destructive) {
            askToRemove(account)
        } label: {
            Label("Remove from This Device", icon: .trash)
                .font(.geist(.subheadline, weight: .semibold))
        }
        .foregroundStyle(Theme.destructive)
        .frame(minHeight: 44)
        .contentShape(Rectangle())
        .disabled(busy)
        .accessibilityIdentifier("signin.remove")
    }

    /// The app icon as the home screen shows it: debug builds are Shisho
    /// Dev, whose icon is blue (`AppIconDev`).
    #if DEBUG
    private static let logo = "LogoDev"
    #else
    private static let logo = "Logo"
    #endif

    private var brand: some View {
        VStack(spacing: 18) {
            Image(SignInView.logo)
                .resizable()
                .scaledToFit()
                .frame(width: 84, height: 84)
                .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                .shadow(color: Theme.primary.opacity(0.35), radius: 22, y: 10)
                .accessibilityHidden(true)
            Wordmark(size: 30, showsMark: false)
            Text("Your library, in your pocket.")
                .font(.geist(.callout))
                .foregroundStyle(Theme.mutedForeground)
        }
    }

    /// A soft glow of the primary color behind the brand.
    private var backdrop: some View {
        ZStack(alignment: .top) {
            Theme.background
            RadialGradient(colors: [Theme.primary.opacity(0.16), .clear], center: .top, startRadius: 0, endRadius: 420)
                .frame(height: 520)
        }
        .ignoresSafeArea()
        .accessibilityHidden(true)
    }

    private func moveFocus(by step: Int) {
        guard let focus, let index = Field.allCases.firstIndex(of: focus) else { return }
        let next = index + step
        if Field.allCases.indices.contains(next) {
            self.focus = Field.allCases[next]
        }
    }

    private func submit() {
        signIn(offeringAddress: true)
    }

    private func signIn(offeringAddress: Bool) {
        guard canSubmit else { return }
        busy = true
        error = nil
        Task {
            do {
                let outcome = try await model.signIn(server: server, username: username, password: password,
                                                     offeringAddress: offeringAddress)
                if case .offersAddress(let offer) = outcome {
                    addressOffer = offer
                }
            } catch let signInError as SignInError {
                error = signInError
                failures += 1
            } catch {
                self.error = SignInError(message: error.localizedDescription)
                failures += 1
            }
            busy = false
        }
    }
}

/// The other accounts on this device, under the sign-in screen: those
/// signed in, a tap from their libraries, then those signed out, a tap from
/// signing in to them again. Pressing and holding a signed-out one offers to
/// remove it, as in the Account sheet, which can't be reached once every
/// account is signed out.
private struct OtherAccounts: View {
    @Environment(AppModel.self) private var model
    let remove: (Account) -> Void

    var body: some View {
        let accounts = model.signInScreenAccounts
        if !accounts.isEmpty {
            VStack(alignment: .leading, spacing: 10) {
                Text("Or open another account")
                    .font(.geist(.subheadline))
                    .foregroundStyle(Theme.mutedForeground)
                    .accessibilityAddTraits(.isHeader)
                VStack(spacing: 0) {
                    ForEach(Array(accounts.enumerated()), id: \.element.id) { index, account in
                        if index > 0 { Divider().overlay(Theme.border) }
                        row(account, signedOut: model.isSignedOut(account))
                    }
                }
                .cardStyle()
            }
        }
    }

    private func row(_ account: Account, signedOut: Bool) -> some View {
        let host = account.serverName
        return Button { model.switchAccount(to: account.id) } label: {
            HStack(spacing: 12) {
                AccountAvatar(account: account, size: 32)
                VStack(alignment: .leading, spacing: 2) {
                    Text(account.username)
                        .font(.geist(.subheadline, weight: .semibold))
                        .foregroundStyle(Theme.foreground)
                    Text(signedOut ? String(localized: "\(host) · Signed out") : host)
                        .font(.geist(.footnote))
                        .foregroundStyle(Theme.mutedForeground)
                        .lineLimit(1)
                }
                Spacer()
                Icon(.chevronRight, size: 16, relativeTo: .subheadline)
                    .foregroundStyle(Theme.mutedForeground)
            }
            .padding(.horizontal, 16)
            .frame(minHeight: 56)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(signedOut
                            ? String(localized: "\(account.username) on \(host), signed out")
                            : String(localized: "\(account.username) on \(host)"))
        .accessibilityHint(signedOut ? String(localized: "Signs in to this account again") : String(localized: "Opens this account"))
        .accessibilityIdentifier(signedOut ? "signin.signedOutAccount.\(account.username)" : "signin.otherAccount")
        .contextMenu {
            if signedOut {
                Button(role: .destructive) { remove(account) } label: {
                    Label("Remove from This Device", menuIcon: .trash)
                }
                .accessibilityIdentifier("account.remove")
            }
        }
        .accessibilityActions {
            if signedOut {
                Button("Remove from This Device") { remove(account) }
            }
        }
    }
}
