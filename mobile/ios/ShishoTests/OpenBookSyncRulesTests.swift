import XCTest
@testable import Shisho

/// When the app syncs while a reader or the player is open (#997), so a
/// place another device sends moments later is offered without leaving
/// the app.
final class OpenBookSyncRulesTests: XCTestCase {
    private let opened = Date(timeIntervalSince1970: 1_800_000_000)

    private func next(after seconds: TimeInterval, foreground: Bool = true) -> TimeInterval? {
        OpenBookSyncRules.nextSync(openedAt: opened, foreground: foreground, after: opened.addingTimeInterval(seconds))
            .map { $0.timeIntervalSince(opened) }
    }

    /// The first comes about 30 seconds after the book opens: long enough
    /// for an e-reader just put to sleep to have sent its place.
    func testTheFirstSyncIsAboutThirtySecondsAfterOpening() {
        XCTAssertEqual(next(after: 0), 30)
        XCTAssertEqual(next(after: 12), 30)
    }

    /// Then every couple of minutes, counted from the first.
    func testThenEveryCoupleOfMinutes() {
        XCTAssertEqual(next(after: 30), 150, "the one due now has run")
        XCTAssertEqual(next(after: 31), 150)
        XCTAssertEqual(next(after: 149), 150)
        XCTAssertEqual(next(after: 150), 270)
        XCTAssertEqual(next(after: 1000), 1110)
    }

    /// A late wake, as after the phone was busy, catches up with one sync
    /// rather than one for each that was missed.
    func testALateWakeSyncsOnce() {
        XCTAssertEqual(next(after: 600), 630)
    }

    /// Never in the background, and never with nothing open.
    func testNeverInTheBackgroundOrWithNothingOpen() {
        XCTAssertNil(next(after: 0, foreground: false))
        XCTAssertNil(next(after: 100, foreground: false))
        XCTAssertNil(OpenBookSyncRules.nextSync(openedAt: nil, foreground: true, after: opened))
    }
}
