import XCTest
@testable import Shisho

/// The primary account: the one the app opens each time it starts, whichever
/// account it was on when it ended, while it's signed in.
final class PrimaryAccountTests: XCTestCase {
    private let server = URL(string: "https://shisho.example.com")!

    private func account(_ id: String, userID: Int = 1, signedOut: Bool = false, instanceID: String = "one") -> Account {
        Account(id: id, addresses: [server], username: "robin", userID: userID, deviceID: "device",
                serverVersion: "v1.0.0", thumbnailRenderKey: "r", capabilities: [], signedOut: signedOut,
                instanceID: instanceID)
    }

    /// A store whose list is kept in a folder of the test's own, and whose
    /// background work runs at once.
    private func store(index folder: URL, defaults: UserDefaults) -> AccountStore {
        AccountStore(indexURL: folder.appendingPathComponent("accounts.json"), defaults: defaults) { $0() }
    }

    private func defaults() throws -> UserDefaults {
        try XCTUnwrap(UserDefaults(suiteName: "PrimaryAccountTests-\(UUID().uuidString)"))
    }

    private let signedIn: (String) -> Bool = { _ in true }

    func testThePrimaryAccountOpensAtLaunch() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account("a"))
        accounts.save(account("b", userID: 2))
        XCTAssertTrue(accounts.setPrimary("a"))
        XCTAssertEqual(accounts.current?.id, "b", "making it primary doesn't switch to it")

        let relaunched = store(index: folder, defaults: defaults)
        XCTAssertEqual(relaunched.primary?.id, "a", "kept across launches")
        XCTAssertEqual(relaunched.launching(hasCredential: signedIn)?.id, "a")
        XCTAssertEqual(relaunched.current?.id, "a")
        XCTAssertEqual(store(index: folder, defaults: defaults).current?.id, "a", "it's the current account from then on")
    }

    func testWithoutAPrimaryTheLastAccountOpens() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account("a"))
        accounts.save(account("b", userID: 2))
        XCTAssertTrue(accounts.setPrimary("a"))
        XCTAssertTrue(accounts.setPrimary(nil), "no other account becomes primary")

        let relaunched = store(index: folder, defaults: defaults)
        XCTAssertNil(relaunched.primary)
        XCTAssertEqual(relaunched.launching(hasCredential: signedIn)?.id, "b")
    }

    /// The last account opens instead, and the primary stays marked for
    /// signing in again.
    func testASignedOutPrimaryLeavesTheLastAccount() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account("a"))
        accounts.save(account("c", userID: 3))
        accounts.save(account("b", userID: 2))
        accounts.setPrimary("a")
        accounts.save(account("a", signedOut: true), makeCurrent: false)

        XCTAssertEqual(store(index: folder, defaults: defaults).launching(hasCredential: signedIn)?.id, "b")
        accounts.save(account("a"), makeCurrent: false)
        accounts.setPrimary("c")
        XCTAssertEqual(store(index: folder, defaults: defaults).launching { $0 != "c" }?.id, "b", "c's credential is gone")
        XCTAssertEqual(store(index: folder, defaults: defaults).primary?.id, "c")
    }

    func testRemovingThePrimaryAccountLeavesNone() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let id = "test-\(UUID().uuidString)"
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account("b", userID: 2))
        accounts.save(account(id, signedOut: true), makeCurrent: false)
        accounts.setPrimary(id)

        XCTAssertTrue(accounts.remove(id))

        XCTAssertNil(accounts.primary)
        XCTAssertNil(store(index: folder, defaults: defaults).primary)
    }

    /// Signing in to a server set up again makes a new account in place of
    /// the old one, which stays primary as the new account.
    func testAReplacedPrimaryAccountPassesItOn() throws {
        let folder = try temporaryFolder()
        let defaults = try defaults()
        let old = "test-\(UUID().uuidString)"
        let accounts = store(index: folder, defaults: defaults)
        accounts.save(account(old))
        accounts.save(account("b", userID: 2))
        accounts.setPrimary(old)

        XCTAssertTrue(accounts.save(account("new", instanceID: "two"), replacing: account(old)))

        XCTAssertEqual(accounts.primary?.id, "new")
        XCTAssertEqual(store(index: folder, defaults: defaults).primary?.id, "new")
    }

    func testOnlyAnAccountOnTheListIsPrimary() throws {
        let accounts = store(index: try temporaryFolder(), defaults: try defaults())
        accounts.save(account("a"))
        XCTAssertFalse(accounts.setPrimary("unknown"))
        XCTAssertNil(accounts.primary)
    }
}
