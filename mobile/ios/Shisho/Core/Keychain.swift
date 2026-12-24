import Foundation
import Security

/// Keeps each account's Device credential in the Keychain, and the
/// installation's id, readable after the device is first unlocked so
/// syncing in the background works, and never backed up to another device.
/// iOS keeps both when the app is deleted.
enum Keychain {
    private static let service = "com.shishobooks.shisho.credential"
    private static let installationService = "com.shishobooks.shisho.installation"
    private static let installationAccount = "installation"

    static func installationID() -> KeptInstallationID {
        var query = installationQuery
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        switch SecItemCopyMatching(query as CFDictionary, &item) {
        case errSecSuccess:
            guard let data = item as? Data, let id = String(data: data, encoding: .utf8), !id.isEmpty else { return .missing }
            return .found(id)
        case errSecItemNotFound:
            return .missing
        default:
            return .unavailable
        }
    }

    /// Saves the installation's id, and says whether the Keychain took it.
    static func setInstallationID(_ id: String) -> Bool {
        SecItemDelete(installationQuery as CFDictionary)
        var query = installationQuery
        query[kSecValueData as String] = Data(id.utf8)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(query as CFDictionary, nil) == errSecSuccess
    }

    private static var installationQuery: [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: installationService,
            kSecAttrAccount as String: installationAccount,
        ]
    }

    static func credential(for accountID: String) -> String? {
        var query = baseQuery(accountID)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess,
              let data = item as? Data
        else { return nil }
        return String(data: data, encoding: .utf8)
    }

    struct WriteError: Error {
        let status: OSStatus
    }

    /// Saves the credential, or throws when the Keychain refuses it, such
    /// as for a build with no signature to own the item.
    static func setCredential(_ credential: String, for accountID: String) throws {
        removeCredential(for: accountID)
        var query = baseQuery(accountID)
        query[kSecValueData as String] = Data(credential.utf8)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(query as CFDictionary, nil)
        guard status == errSecSuccess else { throw WriteError(status: status) }
    }

    static func removeCredential(for accountID: String) {
        SecItemDelete(baseQuery(accountID) as CFDictionary)
    }

    private static func baseQuery(_ accountID: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: accountID,
        ]
    }
}
