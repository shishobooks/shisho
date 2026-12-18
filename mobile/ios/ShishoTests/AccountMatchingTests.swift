import XCTest
@testable import Shisho

/// A sign-in is the same account only on the same server instance: a server
/// set up again from scratch at the same address hands out the same user
/// ids, and its journal must not reach the new one.
final class AccountMatchingTests: XCTestCase {
    private let server = URL(string: "https://shisho.example.com")!

    private func account(_ id: String, server: URL? = nil, userID: Int = 1, instanceID: String) -> Account {
        Account(id: id, addresses: [server ?? self.server], username: "robin", userID: userID, deviceID: "device",
                serverVersion: "v1.0.0", thumbnailRenderKey: "r", capabilities: [], signedOut: false,
                instanceID: instanceID)
    }

    func testNoStoredAccountIsNew() {
        let stored = [account("a", userID: 2, instanceID: "one"),
                      account("b", server: URL(string: "https://other.example.com")!, instanceID: "one")]
        XCTAssertEqual(AccountStore.match(stored, address: server, userID: 1, instanceID: "one"), .new)
    }

    func testTheSameInstanceIsTheSameAccount() {
        let stored = account("a", instanceID: "one")
        XCTAssertEqual(AccountStore.match([stored], address: server, userID: 1, instanceID: "one"), .same(stored))
    }

    func testAnotherInstanceReplacesTheAccount() {
        let stored = account("a", instanceID: "one")
        XCTAssertEqual(AccountStore.match([stored], address: server, userID: 1, instanceID: "two"), .replaced(stored))
    }

    /// An account left behind beside the one that replaced it, as by the
    /// app being killed midway, never replaces it again.
    func testTheAccountForThisInstanceWinsOverAnOlderOne() {
        let older = account("a", instanceID: "one")
        let current = account("b", instanceID: "two")
        XCTAssertEqual(AccountStore.match([older, current], address: server, userID: 1, instanceID: "two"), .same(current))
    }

    /// Signing in again to an account finds it at any of its addresses, so
    /// its journal is kept.
    func testAnAccountIsFoundAtAnyOfItsAddresses() {
        let home = URL(string: "http://192.168.1.20:8080")!
        var stored = account("a", instanceID: "one")
        stored.addresses = [home, server]
        XCTAssertEqual(AccountStore.match([stored], address: server, userID: 1, instanceID: "one"), .same(stored))
        XCTAssertEqual(AccountStore.match([stored], address: home, userID: 1, instanceID: "one"), .same(stored))
    }

    /// A sign-in at a new address of a server already signed in to, as the
    /// same user, is offered as an address for that account instead.
    func testANewAddressOfAnAccountIsOffered() {
        let home = URL(string: "http://192.168.1.20:8080")!
        let stored = account("a", instanceID: "one")
        let signedIn: (String) -> Bool = { _ in true }
        XCTAssertEqual(AccountStore.addressOffer([stored], address: home, instanceID: "one", username: "Robin", hasCredential: signedIn), stored)
        // Not for another user, another server, an address it has, or an
        // account signed out, which needs signing in again anyway.
        XCTAssertNil(AccountStore.addressOffer([stored], address: home, instanceID: "one", username: "sam", hasCredential: signedIn))
        XCTAssertNil(AccountStore.addressOffer([stored], address: home, instanceID: "two", username: "robin", hasCredential: signedIn))
        XCTAssertNil(AccountStore.addressOffer([stored], address: server, instanceID: "one", username: "robin", hasCredential: signedIn))
        XCTAssertNil(AccountStore.addressOffer([stored], address: home, instanceID: "one", username: "robin", hasCredential: { _ in false }))
        XCTAssertNil(AccountStore.addressOffer([account("b", instanceID: "")], address: home, instanceID: "", username: "robin", hasCredential: signedIn))
    }

    /// Another server at a home address of an account with an internet one
    /// is someone else's on this network, so signing in to it there makes
    /// another account rather than deleting this one. One with only home
    /// addresses is still replaced.
    func testAnotherInstanceAtAHomeAddressOfAnAccountWithAnInternetOneIsAnotherAccount() {
        let home = URL(string: "http://192.168.1.20:8080")!
        var stored = account("a", instanceID: "one")
        stored.addresses = [home, server]
        XCTAssertEqual(AccountStore.match([stored], address: home, userID: 1, instanceID: "two"), .new)
        XCTAssertEqual(AccountStore.match([stored], address: server, userID: 1, instanceID: "two"), .replaced(stored))
        let local = account("b", server: home, instanceID: "one")
        XCTAssertEqual(AccountStore.match([local], address: home, userID: 1, instanceID: "two"), .replaced(local))
    }

    /// Signing in again at the address of an account signed out is to that
    /// account, not an offer of the address to another of the same user.
    func testNoOfferOfAnAddressAnotherAccountOfTheUserHas() {
        let home = URL(string: "http://192.168.1.20:8080")!
        let signedIn = account("a", instanceID: "one")
        let signedOut = account("b", server: home, instanceID: "one")
        XCTAssertNil(AccountStore.addressOffer([signedIn, signedOut], address: home, instanceID: "one", username: "robin",
                                               hasCredential: { $0 == "a" }))
    }

    /// An account saved before it could have several addresses opens with
    /// its one, and is saved so an older build still finds it.
    func testAnAccountFromBeforeAddressesKeepsItsOne() throws {
        let legacy = #"""
        {"id":"a","serverURL":"https:\/\/shisho.example.com","username":"robin","userID":1,"deviceID":"d",
         "serverVersion":"v1","thumbnailRenderKey":"r","capabilities":[],"signedOut":false,"instanceID":"one"}
        """#
        let decoded = try JSONDecoder().decode(Account.self, from: Data(legacy.utf8))
        XCTAssertEqual(decoded.addresses, [server])

        var moved = decoded
        moved.addresses = [URL(string: "http://192.168.1.20:8080")!, server]
        let encoded = try JSONSerialization.jsonObject(with: JSONEncoder().encode(moved)) as? [String: Any]
        XCTAssertEqual(encoded?["serverURL"] as? String, "http://192.168.1.20:8080")
        XCTAssertEqual(try JSONDecoder().decode(Account.self, from: JSONEncoder().encode(moved)), moved)
    }

    /// Removing an account removes everything kept for it, and nothing of
    /// another account's.
    func testRemovingAnAccountRemovesEverythingKeptForIt() throws {
        let removed = "test-\(UUID().uuidString)"
        let kept = "test-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: "AccountMatchingTests-\(UUID().uuidString)"))
        let fileManager = FileManager.default
        defer {
            for id in [removed, kept] {
                AccountData(accountID: id).remove(defaults: defaults)
            }
        }
        for id in [removed, kept] {
            let data = AccountData(accountID: id)
            for folder in data.folders {
                try fileManager.createDirectory(at: folder, withIntermediateDirectories: true)
                try Data("x".utf8).write(to: folder.appendingPathComponent("file"))
            }
            try Keychain.setCredential("secret", for: id)
            defaults.set(3, forKey: data.libraryIDKey)
            defaults.set("title", forKey: data.sortKey(libraryID: 3))
            defaults.set(7, forKey: data.lastFileKey)
            defaults.set(1.5, forKey: data.speedKey(fileID: 7))
        }

        AccountData(accountID: removed).remove(defaults: defaults)

        for folder in AccountData(accountID: removed).folders {
            XCTAssertFalse(fileManager.fileExists(atPath: folder.path), folder.path)
        }
        XCTAssertNil(Keychain.credential(for: removed))
        let gone = AccountData(accountID: removed)
        for key in [gone.libraryIDKey, gone.sortKey(libraryID: 3), gone.lastFileKey, gone.speedKey(fileID: 7)] {
            XCTAssertNil(defaults.object(forKey: key), key)
        }

        for folder in AccountData(accountID: kept).folders {
            XCTAssertTrue(fileManager.fileExists(atPath: folder.appendingPathComponent("file").path), folder.path)
        }
        XCTAssertEqual(Keychain.credential(for: kept), "secret")
        let stays = AccountData(accountID: kept)
        XCTAssertEqual(defaults.integer(forKey: stays.libraryIDKey), 3)
        XCTAssertEqual(defaults.string(forKey: stays.sortKey(libraryID: 3)), "title")
        XCTAssertEqual(defaults.double(forKey: stays.speedKey(fileID: 7)), 1.5)
    }

    /// A removed account stays listed as removing until a launch finds its
    /// folders gone, so a quit while they're deleted doesn't leave them.
    func testRemovingGoesOnUntilTheFoldersAreGone() throws {
        let left = UUID().uuidString.lowercased()
        let gone = UUID().uuidString.lowercased()
        let cache = CoverCache.folder(accountID: left)
        try FileManager.default.createDirectory(at: cache, withIntermediateDirectories: true)
        defer { AccountData(accountID: left).removeFolders() }

        XCTAssertEqual(AccountStore.withFoldersLeft([left, gone]), [left])
        AccountData(accountID: left).removeFolders()
        XCTAssertEqual(AccountStore.withFoldersLeft([left, gone]), [])
    }
}
