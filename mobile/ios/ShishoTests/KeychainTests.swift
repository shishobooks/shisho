import XCTest
@testable import Shisho

final class KeychainTests: XCTestCase {
    /// The credential has to survive the app closing, so a build that can't
    /// write the Keychain fails here rather than signing everyone out.
    func testKeepsACredential() throws {
        let account = "test-\(UUID().uuidString)"
        defer { Keychain.removeCredential(for: account) }
        try Keychain.setCredential("secret", for: account)
        XCTAssertEqual(Keychain.credential(for: account), "secret")
        Keychain.removeCredential(for: account)
        XCTAssertNil(Keychain.credential(for: account))
    }

    /// A credential keeps where it came from, so one no account holds after
    /// a reinstall goes back only to its own server.
    func testKeepsWhereACredentialCameFrom() throws {
        let account = "test-\(UUID().uuidString)"
        defer { Keychain.removeCredential(for: account) }
        let origin = Keychain.CredentialOrigin(instanceID: "server", deviceID: "device",
                                               addresses: [URL(string: "https://books.example.com")!])
        try Keychain.setCredential("secret", for: account)
        XCTAssertNil(Keychain.keptCredentials().first { $0.accountID == account }?.origin)

        Keychain.noteOrigin(origin, for: account)

        let kept = try XCTUnwrap(Keychain.keptCredentials().first { $0.accountID == account })
        XCTAssertEqual(kept, Keychain.KeptCredential(accountID: account, credential: "secret", origin: origin))
        try Keychain.setCredential("newer", for: account, from: origin)
        XCTAssertEqual(Keychain.keptCredentials().first { $0.accountID == account }?.credential, "newer")
    }
}
