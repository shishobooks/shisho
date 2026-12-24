import Foundation
import UIKit

/// What the Keychain holds of the installation id.
enum KeptInstallationID: Equatable {
    case found(String)
    case missing
    /// The Keychain can't be read now, such as before the phone's first
    /// unlock since it started.
    case unavailable
}

/// Where the installation id is kept outside the app's own data, so it
/// outlives deleting the app.
protocol InstallationIDVault {
    func read() -> KeptInstallationID
    /// Keeps id, and says whether it could.
    func write(_ id: String) -> Bool
}

/// The installation id's place in the Keychain, readable once the phone is
/// first unlocked and, like the credentials, never carried to another phone
/// by a backup.
struct KeychainInstallationIDVault: InstallationIDVault {
    func read() -> KeptInstallationID { Keychain.installationID() }
    func write(_ id: String) -> Bool { Keychain.setInstallationID(id) }
}

/// What this installation tells a Shisho server about itself.
enum Installation {
    /// The platform the Device list names the app by, on iPad too.
    static let platform = "ios"

    /// The first Shisho release whose Device surface speaks a protocol this
    /// app does (`AppProtocol.supported`), named when a server is too old.
    /// `tools/appstore` reads it from here for each App Store release's
    /// What's New.
    static let minimumServerVersion = "0.10.0"

    /// Where to update the app: its App Store page.
    static let updateURL = URL(string: "https://apps.apple.com/app/id6840226801")!

    private static let installationIDKey = "installationID"
    /// Set once the id in the settings is also in the Keychain. Settings
    /// with it but a Keychain without the id came from a backup of another
    /// phone, whose id isn't this one's.
    private static let inKeychainKey = "installationIDInKeychain"

    /// The installation's own id, made the first time it's needed. The
    /// server takes this installation's Device back by it when it signs in
    /// again, so it's kept across signing out and back in, and in the
    /// Keychain, across deleting and reinstalling the app.
    static var id: String {
        id(vault: KeychainInstallationIDVault(), defaults: .standard)
    }

    static func id(vault: some InstallationIDVault, defaults: UserDefaults) -> String {
        switch vault.read() {
        case .found(let kept):
            return kept
        case .unavailable:
            // Before the phone's first unlock since it started, or in a
            // build that can't use the Keychain: the copy in the settings
            // stands in. Signing in, the one thing the id is for, can't
            // happen before the first unlock anyway.
            if let copy = defaults.string(forKey: installationIDKey) { return copy }
            let made = newID()
            defaults.set(made, forKey: installationIDKey)
            return made
        case .missing:
            // An install from before the id was kept in the Keychain keeps
            // its id, so its Device is still its own.
            let earlier = defaults.bool(forKey: inKeychainKey) ? nil : defaults.string(forKey: installationIDKey)
            let id = earlier ?? newID()
            defaults.set(id, forKey: installationIDKey)
            if vault.write(id) {
                defaults.set(true, forKey: inKeychainKey)
            }
            return id
        }
    }

    private static func newID() -> String {
        UUID().uuidString.lowercased()
    }

    /// The app's version and build, such as "0.1.0 (1)".
    static var appVersion: String {
        let info = Bundle.main.infoDictionary ?? [:]
        let version = info["CFBundleShortVersionString"] as? String ?? "0"
        let build = info["CFBundleVersion"] as? String ?? "0"
        return "\(version) (\(build))"
    }

    /// The hardware's name for the Device list, such as "iPhone 17 Pro".
    /// iOS gives apps the name the user chose only with an entitlement, so
    /// this is the model; people can rename the Device on the web.
    @MainActor static var deviceName: String {
        DeviceModels.current ?? UIDevice.current.model
    }
}
