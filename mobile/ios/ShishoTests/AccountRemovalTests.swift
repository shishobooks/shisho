import GRDB
import XCTest
@testable import Shisho

/// Removing a signed-out account from this device: it leaves the list, and
/// everything kept for it goes, while a signed-in account is signed out
/// first.
final class AccountRemovalTests: XCTestCase {
    private let server = URL(string: "https://shisho.example.com")!

    private func account(_ id: String, signedOut: Bool) -> Account {
        Account(id: id, addresses: [server], username: "robin", userID: 1, deviceID: "device",
                serverVersion: "v1.0.0", thumbnailRenderKey: "r", capabilities: [], signedOut: signedOut,
                instanceID: "one")
    }

    /// A store whose list is kept in a folder of the test's own, and whose
    /// background work runs at once.
    private func store(index folder: URL, defaults: UserDefaults) -> AccountStore {
        AccountStore(indexURL: folder.appendingPathComponent("accounts.json"), defaults: defaults) { $0() }
    }

    private func fill(_ id: String, defaults: UserDefaults) throws {
        let data = AccountData(accountID: id)
        for folder in data.folders {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            try Data("x".utf8).write(to: folder.appendingPathComponent("file"))
        }
        try Keychain.setCredential("secret", for: id)
        defaults.set(3, forKey: data.libraryIDKey)
        defaults.set("title", forKey: data.sortKey(libraryID: 3))
        defaults.set(1.5, forKey: data.speedKey(fileID: 7))
    }

    private func defaults() throws -> UserDefaults {
        try XCTUnwrap(UserDefaults(suiteName: "AccountRemovalTests-\(UUID().uuidString)"))
    }

    func testRemovingASignedOutAccountRemovesItAndEverythingKeptForIt() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let removed = "test-\(UUID().uuidString)"
        let kept = "test-\(UUID().uuidString)"
        defer {
            for id in [removed, kept] {
                AccountData(accountID: id).remove(defaults: defaults)
            }
        }
        try fill(removed, defaults: defaults)
        try fill(kept, defaults: defaults)
        Keychain.removeCredential(for: removed)
        // Kept as an earlier credential by a sign-out that never reached the
        // server, which mustn't outlive the account.
        try Keychain.setCredential("earlier", for: EarlierCredentials.keychainAccount(for: removed))
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account(kept, signedOut: false))
        // The sign-in screen for it is showing.
        accounts.save(account(removed, signedOut: true))

        XCTAssertTrue(accounts.remove(removed))

        XCTAssertEqual(accounts.accounts.map(\.id), [kept])
        XCTAssertNil(accounts.current, "the plain sign-in screen shows")
        XCTAssertEqual(store(index: folder, defaults: defaults).accounts.map(\.id), [kept], "kept across launches")
        for folder in AccountData(accountID: removed).folders {
            XCTAssertFalse(FileManager.default.fileExists(atPath: folder.path), folder.path)
        }
        XCTAssertNil(Keychain.credential(for: EarlierCredentials.keychainAccount(for: removed)))
        let gone = AccountData(accountID: removed)
        for key in [gone.libraryIDKey, gone.sortKey(libraryID: 3), gone.speedKey(fileID: 7)] {
            XCTAssertNil(defaults.object(forKey: key), key)
        }

        for folder in AccountData(accountID: kept).folders {
            XCTAssertTrue(FileManager.default.fileExists(atPath: folder.appendingPathComponent("file").path), folder.path)
        }
        XCTAssertEqual(Keychain.credential(for: kept), "secret")
        XCTAssertEqual(defaults.integer(forKey: AccountData(accountID: kept).libraryIDKey), 3)
    }

    /// One the server signed out keeps its credential's place empty; one
    /// whose credential went another way is signed out all the same.
    func testOnlyASignedOutAccountIsRemoved() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let signedIn = "test-\(UUID().uuidString)"
        let lost = "test-\(UUID().uuidString)"
        defer {
            for id in [signedIn, lost] {
                AccountData(accountID: id).remove(defaults: defaults)
            }
        }
        try fill(signedIn, defaults: defaults)
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account(lost, signedOut: false), makeCurrent: false)
        accounts.save(account(signedIn, signedOut: false))

        XCTAssertFalse(accounts.remove(signedIn))
        XCTAssertEqual(accounts.accounts.map(\.id), [lost, signedIn])
        XCTAssertEqual(Keychain.credential(for: signedIn), "secret")
        XCTAssertTrue(FileManager.default.fileExists(atPath: AccountData(accountID: signedIn).folder.path))

        XCTAssertTrue(accounts.remove(lost), "it has no credential on this device")
        XCTAssertEqual(accounts.current?.id, signedIn)
        XCTAssertFalse(accounts.remove("unknown"))
    }

    /// Unsaved, the account is still on the list, with everything kept for it.
    func testARemovalThatCannotBeSavedChangesNothing() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let id = "test-\(UUID().uuidString)"
        defer { AccountData(accountID: id).remove(defaults: defaults) }
        try fill(id, defaults: defaults)
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account(id, signedOut: true))

        try FileManager.default.setAttributes([.posixPermissions: 0o555], ofItemAtPath: folder.path)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: folder.path) }
        XCTAssertFalse(accounts.remove(id))

        XCTAssertEqual(accounts.accounts.map(\.id), [id])
        XCTAssertEqual(accounts.current?.id, id)
        XCTAssertEqual(Keychain.credential(for: id), "secret")
        XCTAssertEqual(defaults.integer(forKey: AccountData(accountID: id).libraryIDKey), 3)
        XCTAssertTrue(FileManager.default.fileExists(atPath: AccountData(accountID: id).folder.path))
    }

    /// The confirmation says how many changes the account never sent, as
    /// Diagnostics counts them, without making a database for one that has
    /// none.
    func testUnsentChangesAreCountedFromTheAccountsDatabase() async throws {
        let path = try temporaryDatabasePath()
        let none = try await CatalogStore.unsentChanges(atPath: path)
        XCTAssertEqual(none, 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: path))

        let store = try temporaryStore(path: path)
        try await store.pool.write { db in
            for id in ["a", "b"] {
                try db.execute(sql: "INSERT INTO journal (event_id, type, at, payload) VALUES (?, 'bookmark_create', 0, '{}')", arguments: [id])
            }
        }
        let two = try await CatalogStore.unsentChanges(atPath: path)
        XCTAssertEqual(two, 2)
    }
}
