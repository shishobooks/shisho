import XCTest
@testable import Shisho

/// The installation id, which the server takes the installation's Device
/// back by when it signs in again: kept in the Keychain so deleting and
/// reinstalling the app keeps it, but not carried to another phone by a
/// backup.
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

    /// A backup brings the app's settings to another phone, but not its
    /// Keychain item, so that phone gets an id of its own rather than taking
    /// the first phone's Device.
    func testABackupRestoredOnAnotherPhoneMakesANewID() throws {
        let first = Vault()
        let defaults = try defaults()
        let id = Installation.id(vault: first, defaults: defaults)

        let restored = Vault()
        let made = Installation.id(vault: restored, defaults: defaults)

        XCTAssertNotEqual(made, id)
        XCTAssertEqual(restored.kept, .found(made))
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
