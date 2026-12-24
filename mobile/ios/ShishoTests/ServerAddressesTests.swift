import XCTest
@testable import Shisho

/// Which of an account's Server Addresses the app uses, and how the account
/// is named by them (#1127).
final class ServerAddressesTests: XCTestCase {
    private let home = URL(string: "http://192.168.1.20:8080")!
    private let away = URL(string: "https://books.example.com")!
    private let tailnet = URL(string: "http://100.64.0.7:5173")!

    // MARK: - Choosing

    func testTheMostPreferredAddressThatAnswersAsTheServerIsUsed() {
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .same, away: .same]), .use(home))
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .none, away: .same]), .use(away))
        XCTAssertEqual(ServerAddresses.choose([home, tailnet, away], answers: [home: .other, tailnet: .none, away: .same]), .use(away))
    }

    func testNoAnswerIsNoneInUse() {
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .none, away: .none]), .none(replaced: false))
        XCTAssertEqual(ServerAddresses.choose([home], answers: [:]), .none(replaced: false))
    }

    /// A local address can be someone else's Shisho on someone else's
    /// network, so another server there is only skipped.
    func testAnotherServerAtALocalAddressIsSkipped() {
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .other, away: .none]), .none(replaced: false))
    }

    func testAnotherServerAtAnInternetAddressWasSetUpAgain() {
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .none, away: .other]), .none(replaced: true))
        XCTAssertEqual(ServerAddresses.choose([away], answers: [away: .other]), .none(replaced: true))
    }

    /// A sync that couldn't reach its address goes again at once when
    /// another address took over while it failed, which the check after an
    /// unreachable failure can finish before the failure is recorded.
    func testASyncThatFailedGoesAgainAtAnotherAddressInUse() {
        XCTAssertTrue(ServerAddresses.syncAgain(failedAt: home, inUse: away))
        XCTAssertFalse(ServerAddresses.syncAgain(failedAt: home, inUse: home))
        XCTAssertFalse(ServerAddresses.syncAgain(failedAt: home, inUse: nil))
        XCTAssertTrue(ServerAddresses.syncAgain(failedAt: nil, inUse: away))
    }

    /// A stream that failed while playing plays on once another address
    /// takes over. One that wasn't playing, or with the same address or
    /// none in use, stays.
    func testAStreamThatFailedWhilePlayingPlaysOnAtAnotherAddress() {
        XCTAssertTrue(ServerAddresses.playAgain(failedPlayingAt: home, inUse: away))
        XCTAssertFalse(ServerAddresses.playAgain(failedPlayingAt: home, inUse: home))
        XCTAssertFalse(ServerAddresses.playAgain(failedPlayingAt: home, inUse: nil))
        XCTAssertFalse(ServerAddresses.playAgain(failedPlayingAt: nil, inUse: away))
        XCTAssertTrue(ServerAddresses.playAgain(failedPlayingAt: home.appending(path: "remote"), inUse: home))
    }

    /// A paused stream loaded from an address no longer in use, as after a
    /// switch while it was paused, loads again from the one in use when
    /// played, rather than asking the old one for more. With the same
    /// address or none in use, or nothing streamed, it plays what it has.
    /// An address under another's path is still another address.
    func testAPausedStreamFromAnotherAddressLoadsAgainWhenPlayed() {
        XCTAssertTrue(ServerAddresses.loadAgain(loadedFrom: home, inUse: away))
        XCTAssertFalse(ServerAddresses.loadAgain(loadedFrom: home, inUse: home))
        XCTAssertFalse(ServerAddresses.loadAgain(loadedFrom: home, inUse: nil))
        XCTAssertFalse(ServerAddresses.loadAgain(loadedFrom: nil, inUse: away))
        XCTAssertTrue(ServerAddresses.loadAgain(loadedFrom: home.appending(path: "remote"), inUse: home))
    }

    /// While the account's own server answers somewhere, it wasn't set up
    /// again.
    func testTheServerAnsweringElsewhereIsNotSetUpAgain() {
        XCTAssertEqual(ServerAddresses.choose([home, away], answers: [home: .same, away: .other]), .use(home))
    }

    /// An account with only local addresses keeps the notice it had with
    /// one address.
    func testAnAccountWithOnlyLocalAddressesStillHearsItWasSetUpAgain() {
        XCTAssertEqual(ServerAddresses.choose([home], answers: [home: .other]), .none(replaced: true))
        XCTAssertEqual(ServerAddresses.choose([home, tailnet], answers: [home: .none, tailnet: .other]), .none(replaced: true))
    }

    func testAnotherServerMeansSetUpAgainOnlyWhereItCantBeSomeoneElses() {
        XCTAssertTrue(ServerAddresses.replacedAt(away, addresses: [home, away]))
        XCTAssertFalse(ServerAddresses.replacedAt(home, addresses: [home, away]))
        XCTAssertTrue(ServerAddresses.replacedAt(home, addresses: [home, tailnet]))
    }

    func testTheChoiceIsSettledOnceNothingMorePreferredCanAnswer() {
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [:]))
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [away: .same]))
        XCTAssertTrue(ServerAddresses.settled([home, away], answers: [home: .none, away: .same]))
        XCTAssertTrue(ServerAddresses.settled([home, away], answers: [home: .same]))
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [home: .none]))
        XCTAssertTrue(ServerAddresses.settled([home, away], answers: [home: .none, away: .none]))
    }

    /// Once the more preferred addresses have had their wait, any address
    /// that answered as the server settles the check: a home address away
    /// from home, which can go unanswered until the check's limit, doesn't
    /// hold it up. Until one answers, the check keeps waiting.
    func testALessPreferredAnswerSettlesOnceTheMorePreferredHadTheirWait() {
        XCTAssertTrue(ServerAddresses.settled([home, away], answers: [away: .same], waitedForPreferred: true))
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [:], waitedForPreferred: true))
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [away: .none], waitedForPreferred: true))
        XCTAssertFalse(ServerAddresses.settled([home, away], answers: [away: .other], waitedForPreferred: true))
        XCTAssertTrue(ServerAddresses.settled([home, away], answers: [home: .none, away: .none], waitedForPreferred: true))
    }

    func testAnAnswerIsTheSameServerByItsInstance() {
        XCTAssertEqual(ServerAddresses.answer(instance: "one", account: "one"), .same)
        XCTAssertEqual(ServerAddresses.answer(instance: "two", account: "one"), .other)
        XCTAssertEqual(ServerAddresses.answer(instance: nil, account: "one"), .none)
        XCTAssertEqual(ServerAddresses.answer(instance: "", account: "one"), .none)
        // An account from before servers had an instance id takes any.
        XCTAssertEqual(ServerAddresses.answer(instance: "two", account: ""), .same)
    }

    // MARK: - Adding and ordering

    func testAddingAnAddressDependsOnHowItAnswers() {
        XCTAssertEqual(ServerAddresses.adding(.same), .saved)
        XCTAssertEqual(ServerAddresses.adding(.other), .refused)
        XCTAssertEqual(ServerAddresses.adding(.none), .savedUnreachable)
    }

    func testMovingAnAddress() {
        XCTAssertEqual(ServerAddresses.moved([home, away, tailnet], from: 2, by: -1), [home, tailnet, away])
        XCTAssertEqual(ServerAddresses.moved([home, away, tailnet], from: 0, by: 1), [away, home, tailnet])
        XCTAssertEqual(ServerAddresses.moved([home, away], from: 0, by: -1), [home, away])
        XCTAssertEqual(ServerAddresses.moved([home, away], from: 1, by: 1), [home, away])
    }

    // MARK: - Naming

    /// In text that wraps, a long name breaks after a dot or before its
    /// port, not partway through a word.
    func testANameInTextBreaksAtItsDotsAndPort() {
        XCTAssertEqual(ServerAddresses.wrapping("192-168-2-140.nip.io:8443"), "192-168-2-140.\u{200B}nip.\u{200B}io\u{200B}:8443")
        XCTAssertEqual(ServerAddresses.wrapping("nas"), "nas")
    }

    /// An address in a row can break anywhere, so a long one fills its lines
    /// rather than leaving its scheme on a line of its own.
    func testAnAddressInARowBreaksAnywhere() {
        XCTAssertEqual(ServerAddresses.breakingAnywhere("http://nas"), "h\u{200B}t\u{200B}t\u{200B}p\u{200B}:\u{200B}/\u{200B}/\u{200B}n\u{200B}a\u{200B}s")
        XCTAssertEqual(ServerAddresses.breakingAnywhere("n"), "n")
        // Never between a letter and a mark that combines with it.
        XCTAssertEqual(ServerAddresses.breakingAnywhere("e\u{301}a"), "e\u{301}\u{200B}a")
        XCTAssertEqual(ServerAddresses.breakingAnywhere(""), "")
    }

    func testAnAccountIsNamedByItsFirstInternetAddress() {
        XCTAssertEqual(ServerAddresses.name([home, away]), "books.example.com")
        XCTAssertEqual(ServerAddresses.name([home, tailnet]), "192.168.1.20:8080")
    }

    func testThePortShowsWhenItIsNotTheSchemesDefault() {
        XCTAssertEqual(ServerAddresses.name([URL(string: "https://books.example.com:8443")!]), "books.example.com:8443")
        XCTAssertEqual(ServerAddresses.name([URL(string: "https://books.example.com:443")!]), "books.example.com")
        XCTAssertEqual(ServerAddresses.name([URL(string: "http://nas:80")!]), "nas")
        XCTAssertEqual(ServerAddresses.name([URL(string: "http://nas:5173/shisho")!]), "nas:5173")
        XCTAssertEqual(ServerAddresses.name([URL(string: "http://[fd00::1]:8080")!]), "[fd00::1]:8080")
        XCTAssertEqual(ServerAddresses.name([URL(string: "http://[fd00::1]")!]), "fd00::1")
    }

    // MARK: - The address shown

    /// A network change stops using a plain HTTP home address until a check
    /// finds it answering again, which on the same network it does at once:
    /// the Account sheet keeps showing it in use meanwhile, rather than
    /// flashing None answering.
    func testTheAddressShownStaysWhileACheckAfterANetworkChangeRuns() {
        var shown = ShownAddress()
        shown.inUse(home)
        let change = shown.networkChanged(available: true)
        shown.inUse(nil)
        XCTAssertEqual(shown.address, home)
        shown.checked(change, inUse: home)
        XCTAssertEqual(shown.address, home)
    }

    func testTheAddressShownMovesWhenTheCheckFindsAnother() {
        var shown = ShownAddress()
        shown.inUse(home)
        let change = shown.networkChanged(available: true)
        shown.inUse(nil)
        shown.inUse(away)
        XCTAssertEqual(shown.address, away)
        shown.checked(change, inUse: away)
        XCTAssertEqual(shown.address, away)
    }

    func testTheAddressShownIsNoneOnceTheCheckFindsNone() {
        var shown = ShownAddress()
        shown.inUse(home)
        let change = shown.networkChanged(available: true)
        shown.inUse(nil)
        shown.checked(change, inUse: nil)
        XCTAssertNil(shown.address)
    }

    /// Only the check after the latest change settles it.
    func testOnlyTheLatestNetworkChangesCheckSettlesTheAddressShown() {
        var shown = ShownAddress()
        shown.inUse(home)
        let first = shown.networkChanged(available: true)
        shown.inUse(nil)
        let second = shown.networkChanged(available: true)
        shown.checked(first, inUse: nil)
        XCTAssertEqual(shown.address, home)
        shown.checked(second, inUse: home)
        XCTAssertEqual(shown.address, home)
        // Settled: an address dropped now shows at once.
        shown.inUse(nil)
        XCTAssertNil(shown.address)
    }

    func testWithNoNetworkNoAddressShows() {
        var shown = ShownAddress()
        shown.inUse(away)
        _ = shown.networkChanged(available: false)
        XCTAssertNil(shown.address)
        shown.inUse(nil)
        XCTAssertNil(shown.address)
    }

    // MARK: - Diagnostics

    /// Diagnostics list every address of an account, and which is in use,
    /// without naming any.
    func testDiagnosticsListEveryAddressWithoutNamingIt() {
        let line = Diagnostics.addressesLine(Diagnostics.AddressSummary(addresses: [home, away], showing: true, inUse: away))
        XCTAssertEqual(line, "address 1 (local), address 2 (internet), in use: address 2")
        XCTAssertFalse(line.contains("example.com"))
        XCTAssertEqual(Diagnostics.addressesLine(Diagnostics.AddressSummary(addresses: [away], showing: false, inUse: nil)),
                       "address 1 (internet)")
        XCTAssertEqual(Diagnostics.addressesLine(Diagnostics.AddressSummary(addresses: [home], showing: true, inUse: nil)),
                       "address 1 (local), in use: none answering")
    }
}
