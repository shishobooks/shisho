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

    /// Where a credential came from: its server, by instance id and the
    /// addresses it was used at, and the Device it signs in as. It's kept
    /// with the credential so that once no account here holds it, as after
    /// the app was deleted and installed again, it goes back only to the
    /// server that gave it. Any server can claim an instance id, so the
    /// addresses count too.
    struct CredentialOrigin: Codable, Equatable, Sendable {
        var instanceID: String
        var deviceID: String
        var addresses: [URL]
    }

    /// A credential in the Keychain, the account it was saved for, and,
    /// when this version or a later one saved it, where it came from.
    struct KeptCredential: Equatable, Sendable {
        let accountID: String
        let credential: String
        let origin: CredentialOrigin?
    }

    /// Every credential in the Keychain, those of accounts no longer here
    /// included.
    static func keptCredentials() -> [KeptCredential] {
        var query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
        ]
        query[kSecReturnAttributes as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitAll
        var items: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &items) == errSecSuccess,
              let found = items as? [[String: Any]]
        else { return [] }
        return found.compactMap { attributes in
            guard let accountID = attributes[kSecAttrAccount as String] as? String,
                  let credential = credential(for: accountID)
            else { return nil }
            let origin = (attributes[kSecAttrGeneric as String] as? Data)
                .flatMap { try? JSONDecoder().decode(CredentialOrigin.self, from: $0) }
            return KeptCredential(accountID: accountID, credential: credential, origin: origin)
        }
    }

    /// Records where the account's credential came from, for one saved
    /// before credentials kept it.
    static func noteOrigin(_ origin: CredentialOrigin, for accountID: String) {
        guard let data = try? JSONEncoder().encode(origin) else { return }
        SecItemUpdate(baseQuery(accountID) as CFDictionary, [kSecAttrGeneric as String: data] as CFDictionary)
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
    static func setCredential(_ credential: String, for accountID: String, from origin: CredentialOrigin? = nil) throws {
        removeCredential(for: accountID)
        var query = baseQuery(accountID)
        query[kSecValueData as String] = Data(credential.utf8)
        if let origin, let data = try? JSONEncoder().encode(origin) {
            query[kSecAttrGeneric as String] = data
        }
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
