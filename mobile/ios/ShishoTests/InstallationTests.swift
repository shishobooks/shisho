import XCTest
@testable import Shisho

/// The installation id, which the server takes the installation's Device
/// back by when it signs in again: kept in the Keychain so deleting and
/// reinstalling the app keeps it.
final class InstallationTests: XCTestCase {
    /// A Keychain held in memory.
    private final class Vault: InstallationIDVault {
        var kept: KeptInstallationID = .missing
        var writable = true

        func read() -> KeptInstallationID { kept }

        func write(_ id: String) -> Bool {
            guard writable else { return false }
            kept = .found(id)
            return true
        }
    }

    private func defaults() throws -> UserDefaults {
        try XCTUnwrap(UserDefaults(suiteName: "InstallationTests-\(UUID().uuidString)"))
    }

    func testAFreshInstallMakesAnIDAndKeepsIt() throws {
        let vault = Vault()
        let defaults = try defaults()

        let id = Installation.id(vault: vault, defaults: defaults)

        XCTAssertFalse(id.isEmpty)
        XCTAssertEqual(vault.kept, .found(id))
        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), id)
    }

    func testAReinstallTakesTheIDBackFromTheKeychain() throws {
        let vault = Vault()
        vault.kept = .found("kept")

        XCTAssertEqual(Installation.id(vault: vault, defaults: try defaults()), "kept")
    }

    func testAnInstallFromBeforeTheKeychainKeepsItsID() throws {
        let vault = Vault()
        let defaults = try defaults()
        defaults.set("earlier", forKey: "installationID")

        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), "earlier")
        XCTAssertEqual(vault.kept, .found("earlier"))
    }

    /// A reinstall's id read while the Keychain could be read stands in
    /// once it can't, rather than a new one.
    func testAReinstallKeepsItsIDWhileTheKeychainCantBeRead() throws {
        let vault = Vault()
        vault.kept = .found("kept")
        let defaults = try defaults()
        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), "kept")

        vault.kept = .unavailable

        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), "kept")
    }

    /// Before the phone's first unlock since it started, the Keychain can't
    /// be read, and the copy in the settings stands in.
    func testAKeychainThatCantBeReadUsesTheSettingsCopy() throws {
        let vault = Vault()
        let defaults = try defaults()
        let id = Installation.id(vault: vault, defaults: defaults)

        vault.kept = .unavailable
        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), id)

        let empty = try self.defaults()
        let made = Installation.id(vault: vault, defaults: empty)
        XCTAssertEqual(Installation.id(vault: vault, defaults: empty), made)
    }

    /// A build that can't write the Keychain keeps one id all the same.
    func testAKeychainThatRefusesTheIDKeepsItInTheSettings() throws {
        let vault = Vault()
        vault.writable = false
        let defaults = try defaults()

        let id = Installation.id(vault: vault, defaults: defaults)

        XCTAssertEqual(Installation.id(vault: vault, defaults: defaults), id)
    }
}

/// Which kept credentials a sign-in sends: only those its own server gave,
/// at the address it signs in at, that no account here holds.
final class EarlierCredentialsTests: XCTestCase {
    private let address = URL(string: "https://books.example.com")!

    private func kept(_ account: String, instance: String?, at address: URL? = nil) -> Keychain.KeptCredential {
        Keychain.KeptCredential(accountID: account, credential: "credential-\(account)", origin: instance.map {
            Keychain.CredentialOrigin(instanceID: $0, deviceID: "device-\(account)", addresses: [address ?? self.address])
        })
    }

    func testSendsOnlyThisServersCredentialsNoAccountHolds() {
        let all = [
            kept("gone", instance: "server"),
            kept("here", instance: "server"),
            kept("elsewhere", instance: "other"),
            // A server anywhere can claim the instance id.
            kept("claimed", instance: "server", at: URL(string: "https://lookalike.example.com")!),
            // Saved before credentials kept their origin, so it may be
            // another server's.
            kept("unknown", instance: nil),
        ]

        let sent = EarlierCredentials.toSend(all, instanceID: "server", address: address, accountIDs: ["here"])

        XCTAssertEqual(sent.map(\.accountID), ["gone"])
    }

    func testSendsNoneToAServerWithoutAnInstanceID() {
        XCTAssertEqual(EarlierCredentials.toSend([kept("gone", instance: "")], instanceID: "", address: address, accountIDs: []), [])
    }

    func testSendsNoMoreThanTheServerTakes() {
        let all = (0..<20).map { kept("gone-\($0)", instance: "server") }

        XCTAssertEqual(EarlierCredentials.toSend(all, instanceID: "server", address: address, accountIDs: []).count,
                       EarlierCredentials.limit)
    }
}
