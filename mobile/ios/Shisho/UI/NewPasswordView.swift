import SwiftUI

/// The page a sign-in with a temporary password moves on to, which asks for
/// a new password and signs in with it, as the web's Password Reset Required
/// page does. Back leaves it for the sign-in form, to fix the server or
/// username, or sign in as someone else.
struct NewPasswordView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.horizontalSizeClass) private var sizeClass
    let reset: PendingPasswordReset
    @State private var newPassword = ""
    @State private var confirmation = ""
    @State private var busy = false
    @State private var error: SignInError?
    @State private var failures = 0
    @FocusState private var focus: Field?

    private enum Field { case newPassword, confirmation }

    private let fields: [Field] = [.newPassword, .confirmation]

    private var canSubmit: Bool {
        !busy && !newPassword.isEmpty && !confirmation.isEmpty
    }

    var body: some View {
        FormScrollView(focus: focus) { size in
            VStack(spacing: 28) {
                heading
                    .padding(.top, 16)

                passwordFields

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

                Button(action: submit) {
                    ZStack {
                        Text("Change Password").opacity(busy ? 0 : 1)
                        if busy {
                            ProgressView()
                                .tint(Theme.primaryForeground)
                                .accessibilityLabel("Changing password")
                        }
                    }
                }
                .buttonStyle(PrimaryButtonStyle())
                .disabled(!canSubmit)
                .accessibilityIdentifier("signin.changePassword")
            }
            .padding(.horizontal, 24)
            .padding(.bottom, 32)
            .frame(maxWidth: 460)
            .frame(maxWidth: .infinity)
            // Centered on an iPad's tall screen, as the sign-in form is.
            .frame(minHeight: sizeClass == .regular ? size.height : nil)
            .animation(.spring(response: 0.35, dampingFraction: 0.85), value: error?.message)
        }
        .toolbar { KeyboardBar(fields: fields, focus: $focus) }
        .toolbar(.visible, for: .navigationBar)
        // Once the new password has gone, the sign-in it finishes can't be
        // left half done: not by Back, nor by swiping Add Server away, which
        // would drop a sign-in whose password the server has changed.
        .navigationBarBackButtonHidden(busy)
        .interactiveDismissDisabled(busy)
        .signInBackdrop()
        .sensoryFeedback(.error, trigger: failures)
        .onAppear { focus = .newPassword }
    }

    private var heading: some View {
        VStack(spacing: 6) {
            Text("Password Reset Required")
                .font(.geist(.title3, weight: .semibold))
                .foregroundStyle(Theme.foreground)
                .accessibilityAddTraits(.isHeader)
                .accessibilityIdentifier("signin.passwordReset")
            Text("Your password is a temporary one. Set a new password for \(reset.username) to continue.")
                .font(.geist(.subheadline))
                .foregroundStyle(Theme.mutedForeground)
        }
        .multilineTextAlignment(.center)
    }

    // Plain password fields, not .newPassword ones: iOS offers a strong
    // password only to apps with an associated domain, and the app signs in
    // to servers at any address, so the one it offered filled nothing.
    private var passwordFields: some View {
        VStack(spacing: 16) {
            VStack(alignment: .leading, spacing: 6) {
                LabeledInput(label: "New Password", icon: .lock, focused: focus == .newPassword) {
                    SecureField("Enter a new password", text: $newPassword)
                        .textContentType(.password)
                        .submitLabel(.next)
                        .focused($focus, equals: .newPassword)
                        .onSubmit { focus = .confirmation }
                        .accessibilityLabel("New Password")
                        .accessibilityIdentifier("signin.newPassword")
                }
                Text("Password must be at least 8 characters")
                    .font(.geist(.footnote))
                    .foregroundStyle(Theme.mutedForeground)
            }
            .id(Field.newPassword)
            LabeledInput(label: "Confirm New Password", icon: .lock, focused: focus == .confirmation) {
                SecureField("Confirm your new password", text: $confirmation)
                    .textContentType(.password)
                    .submitLabel(.go)
                    .focused($focus, equals: .confirmation)
                    .onSubmit(submit)
                    .accessibilityLabel("Confirm New Password")
                    .accessibilityIdentifier("signin.confirmPassword")
            }
            .id(Field.confirmation)
        }
    }

    private func submit() {
        guard canSubmit else { return }
        if let problem = PasswordReset.problem(newPassword: newPassword, confirmation: confirmation) {
            error = SignInError(message: PasswordReset.message(problem))
            failures += 1
            return
        }
        busy = true
        error = nil
        let newPassword = newPassword
        Task {
            do {
                // The address was offered, or not, before the temporary
                // password was found out.
                _ = try await model.signIn(server: reset.server, username: reset.username, password: reset.password,
                                           newPassword: newPassword, offeringAddress: false)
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
