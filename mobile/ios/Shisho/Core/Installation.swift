import Foundation
import UIKit

/// What this installation tells a Shisho server about itself.
enum Installation {
    /// The Device surface protocol this app speaks (ADR 0020).
    static let appProtocol = 1

    /// The platform the Device list names the app by, on iPad too.
    static let platform = "ios"

    /// The first Shisho release whose Device surface speaks `appProtocol`,
    /// named when a server is too old, and in each App Store release's
    /// What's New, which `tools/appstore` reads it from.
    static let minimumServerVersion = "0.10.0"

    /// Where to update the app: its App Store page.
    static let updateURL = URL(string: "https://apps.apple.com/app/id6840226801")!

    private static let installationIDKey = "installationID"

    /// The installation's own id, made the first time it's needed and kept
    /// across signing out and back in. It goes when the app is deleted.
    static var id: String {
        let defaults = UserDefaults.standard
        if let existing = defaults.string(forKey: installationIDKey) {
            return existing
        }
        let made = UUID().uuidString.lowercased()
        defaults.set(made, forKey: installationIDKey)
        return made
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
