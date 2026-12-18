import XCTest
@testable import Shisho

/// Which account takes over when one's sign-in ends, by the user signing
/// out or by the server ending it, so the user's other libraries stay in
/// reach.
final class AccountSwitchingTests: XCTestCase {
    private func account(_ id: String, signedOut: Bool = false) -> Account {
        Account(id: id, addresses: [URL(string: "https://\(id).example.com")!], username: "robin", userID: 1, deviceID: "d",
                serverVersion: "0.10.0", thumbnailRenderKey: "", capabilities: [], signedOut: signedOut, instanceID: "i")
    }

    func testTheFirstOtherAccountStillSignedInTakesOver() {
        let accounts = [account("a"), account("b", signedOut: true), account("c"), account("d")]
        let next = AccountSwitching.next(after: "a", in: accounts) { $0 != "c" }
        XCTAssertEqual(next?.id, "d", "b is signed out, and c has no credential on this device")
    }

    func testNoneWhenNoOtherAccountIsSignedIn() {
        let accounts = [account("a"), account("b", signedOut: true)]
        XCTAssertNil(AccountSwitching.next(after: "a", in: accounts) { _ in true })
    }

    func testTheOtherAccountsTheSignInScreenOffers() {
        let accounts = [account("a", signedOut: true), account("c", signedOut: true), account("b"), account("d")]
        let offered = AccountSwitching.onSignInScreen(in: accounts, except: "a") { $0 != "d" }
        XCTAssertEqual(
            offered.map(\.id), ["b", "c", "d"],
            "signed in first, then signed out, which d is without its credential; not a, whose own sign-in the screen is for"
        )
    }

    /// The primary account takes over first, while it's signed in.
    func testThePrimaryAccountTakesOverFirst() {
        let accounts = [account("a"), account("b"), account("c")]
        XCTAssertEqual(AccountSwitching.next(after: "a", in: accounts, primaryID: "c") { _ in true }?.id, "c")
        XCTAssertEqual(AccountSwitching.next(after: "a", in: accounts, primaryID: "c") { $0 != "c" }?.id, "b", "c's credential is gone")
        XCTAssertEqual(AccountSwitching.next(after: "a", in: accounts, primaryID: "a") { _ in true }?.id, "b", "a is the one signed out of")
    }

    /// Pressing and holding an account offers to stop it being primary, or
    /// with several accounts, to make a signed-in one primary.
    func testWhatAnAccountOffersForBeingPrimary() {
        let signedIn = account("a")
        XCTAssertEqual(AccountSwitching.primaryAction(for: signedIn, primaryID: "a", accountCount: 2) { _ in true }, .remove)
        XCTAssertEqual(AccountSwitching.primaryAction(for: account("a", signedOut: true), primaryID: "a", accountCount: 1) { _ in true }, .remove)
        XCTAssertEqual(AccountSwitching.primaryAction(for: signedIn, primaryID: "b", accountCount: 2) { _ in true }, .make)
        XCTAssertEqual(AccountSwitching.primaryAction(for: signedIn, primaryID: nil, accountCount: 2) { _ in true }, .make)
        XCTAssertNil(AccountSwitching.primaryAction(for: signedIn, primaryID: nil, accountCount: 1) { _ in true }, "nothing else opens at launch")
        XCTAssertNil(AccountSwitching.primaryAction(for: account("a", signedOut: true), primaryID: nil, accountCount: 2) { _ in true })
        XCTAssertNil(AccountSwitching.primaryAction(for: signedIn, primaryID: nil, accountCount: 2) { _ in false }, "its credential is gone")
    }

    func testTheSignInScreenListsEveryAccountOnceTheLastIsSignedOutOf() {
        // Signing out of the last account leaves the screen empty, with no
        // other way to reach these to sign in again or remove them.
        let accounts = [account("a", signedOut: true), account("b", signedOut: true)]
        XCTAssertEqual(AccountSwitching.onSignInScreen(in: accounts, except: nil) { _ in true }.map(\.id), ["a", "b"])
    }
}
