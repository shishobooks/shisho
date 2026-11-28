import XCTest
@testable import Shisho

final class HomeEmptyStateTests: XCTestCase {
    private func state(_ counts: [Int?], syncing: Bool = false, holding: Bool = false, progress: Bool = false) -> HomeEmptyState {
        HomeEmptyState(shelfCounts: counts, syncing: syncing, holding: holding, progressShown: progress)
    }

    /// Just signed in, the device's copy is empty while the first sync
    /// brings it down, so Home says it's syncing rather than that there's
    /// nothing to pick up.
    func testAnEmptyHomeWhileSyncingSaysItsSyncing() {
        XCTAssertEqual(state([0, 0, 0], syncing: true), .syncing)
    }

    /// The banner above says how far a long download has got, so Home adds
    /// nothing of its own.
    func testALongDownloadLeavesItToTheBanner() {
        XCTAssertEqual(state([0, 0, 0], syncing: true, progress: true), .downloading)
    }

    /// While the first copy downloads, the shelves wait for it, whatever
    /// they've read.
    func testTheFirstDownloadHoldsTheShelves() {
        XCTAssertEqual(state([0, 0, 0], syncing: true, holding: true), .firstDownload)
        XCTAssertEqual(state([nil, nil, nil], syncing: true, holding: true, progress: true), .firstDownload)
    }

    func testAnEmptyHomeOnceSyncedSaysThereIsNothingToPickUp() {
        XCTAssertEqual(state([0, 0, 0]), .nothingToPickUp)
    }

    /// A shelf to show says nothing, syncing or not: the sync only updates it.
    func testAnyShelfShowingSaysNothing() {
        XCTAssertEqual(state([0, 2, 0], syncing: true), .shelves)
        XCTAssertEqual(state([1, 0, 0]), .shelves)
    }

    /// Until every shelf has been read from the device's copy, Home can't
    /// tell it's empty, so it says nothing rather than flash a notice.
    func testShelvesNotReadYetSayNothing() {
        XCTAssertEqual(state([0, nil, 0]), .shelves)
        XCTAssertEqual(state([nil, nil, nil], syncing: true), .shelves)
    }

    /// Only the first copy's download holds, and only while it runs: offline
    /// or after a failed sync, what has arrived shows.
    func testTheHoldIsForTheFirstCopyWhileItDownloads() {
        XCTAssertTrue(FirstDownloadHold.holds(firstCopy: true, syncing: true))
        XCTAssertFalse(FirstDownloadHold.holds(firstCopy: true, syncing: false))
        XCTAssertFalse(FirstDownloadHold.holds(firstCopy: false, syncing: true))
        XCTAssertFalse(FirstDownloadHold.holds(firstCopy: nil, syncing: true))
    }
}
