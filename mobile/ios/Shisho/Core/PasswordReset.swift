import Foundation

/// Replacing a temporary password an admin set, at sign-in, so a new user
/// gets set up in the app without visiting the web. The server takes the new
/// password with the temporary one (`SignInPayload.newPassword`) and signs
/// in with it.
enum PasswordReset {
    /// What a server that takes a new password at sign-in lists. One from
    /// before refuses the field, so the app has the user change it on the
    /// web.
    static let capability = "password_reset"

    /// The shortest password the server takes, as on the web.
    static let minimumLength = 8

    /// The longest password the server takes, in UTF-8 bytes: all of one
    /// that bcrypt uses.
    static let maximumBytes = 72

    enum Problem: Equatable {
        case tooShort
        case tooLong
        case mismatch
    }

    /// What's wrong with the new password and its confirmation, checked in
    /// the web's order, or nil when they can be sent. Its length is counted
    /// as the server counts it, in Unicode scalars and in bytes, and the
    /// confirmation has to be the same bytes, which Swift's == doesn't
    /// check: it takes "é" and "e" with a combining accent as equal.
    static func problem(newPassword: String, confirmation: String) -> Problem? {
        if newPassword.unicodeScalars.count < minimumLength { return .tooShort }
        if newPassword.utf8.count > maximumBytes { return .tooLong }
        if !newPassword.utf8.elementsEqual(confirmation.utf8) { return .mismatch }
        return nil
    }

    static func message(_ problem: Problem) -> String {
        switch problem {
        case .tooShort:
            String(localized: "Password must be at least 8 characters.")
        case .tooLong:
            String(localized: "Password must be at most 72 bytes. Accented letters and emoji take more than one byte each.")
        case .mismatch:
            String(localized: "Passwords do not match.")
        }
    }
}
