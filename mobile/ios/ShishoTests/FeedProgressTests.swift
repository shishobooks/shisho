import XCTest
@testable import Shisho

/// How far a pull of the change feed has got, as the banner shows it.
final class FeedProgressTests: XCTestCase {
    /// Each page adds what it brought to what's done, and the server's
    /// count of what's left makes up the rest of the total.
    func testALongDownloadCountsItsPages() {
        var counter = FeedProgressCounter()
        XCTAssertEqual(counter.page(entries: 500, remaining: 9_500, hasMore: true), FeedProgress(done: 500, total: 10_000))
        XCTAssertEqual(counter.page(entries: 500, remaining: 9_000, hasMore: true), FeedProgress(done: 1_000, total: 10_000))
        XCTAssertEqual(counter.page(entries: 500, remaining: 8_500, hasMore: true)?.fraction ?? 0, 0.15, accuracy: 0.0001)
    }

    /// Records changed on the server while the download runs are counted
    /// as they're seen, so the total can grow.
    func testTheTotalGrowsWithChangesMadeMeanwhile() {
        var counter = FeedProgressCounter()
        _ = counter.page(entries: 500, remaining: 500, hasMore: true)
        XCTAssertEqual(counter.page(entries: 500, remaining: 100, hasMore: true), FeedProgress(done: 1_000, total: 1_100))
    }

    /// A sync that fits on one page, as most do, shows nothing, and the last
    /// page of a long one ends its progress.
    func testTheLastPageShowsNothing() {
        var counter = FeedProgressCounter()
        XCTAssertNil(counter.page(entries: 12, remaining: 0, hasMore: false))

        _ = counter.page(entries: 500, remaining: 20, hasMore: true)
        XCTAssertNil(counter.page(entries: 20, remaining: 0, hasMore: false))
    }

    /// A server from before the count shows no progress, rather than a bar
    /// that can't say how far it is.
    func testAServerThatDoesntCountShowsNothing() {
        var counter = FeedProgressCounter()
        XCTAssertNil(counter.page(entries: 500, remaining: nil, hasMore: true))
    }

    /// A download started over from the start counts from nothing again.
    func testStartingOverCountsFromNothing() {
        var counter = FeedProgressCounter()
        _ = counter.page(entries: 500, remaining: 500, hasMore: true)
        counter.startOver()
        XCTAssertEqual(counter.page(entries: 500, remaining: 600, hasMore: true), FeedProgress(done: 500, total: 1_100))
    }

    func testTheFractionStaysInRange() {
        XCTAssertEqual(FeedProgress(done: 0, total: 0).fraction, 0)
        XCTAssertEqual(FeedProgress(done: 12, total: 10).fraction, 1)
    }
}
