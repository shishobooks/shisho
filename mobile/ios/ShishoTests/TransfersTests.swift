import XCTest
@testable import Shisho

/// Which transfer is a File's own, so an event from one that was replaced
/// never changes the one that replaced it.
final class TransfersTests: XCTestCase {
    func testOnlyTheCurrentTransfersEventsCount() {
        var transfers = Transfers<Int, String>()
        transfers.started(key: 1, id: "a")
        XCTAssertTrue(transfers.isCurrent(key: 1, id: "a"))
        XCTAssertTrue(transfers.busy(key: 1))

        // Removed, then downloaded again before the first one's end arrives.
        XCTAssertEqual(transfers.drop(key: 1), "a")
        transfers.started(key: 1, id: "b")
        XCTAssertEqual(transfers.ended(key: 1, id: "a"), .stale)
        XCTAssertTrue(transfers.isCurrent(key: 1, id: "b"), "the late end leaves the new transfer alone")
        XCTAssertEqual(transfers.ended(key: 1, id: "b"), .current)
        XCTAssertFalse(transfers.busy(key: 1))
    }

    /// One stopped on purpose, to carry on later, keeps the File busy until
    /// its end arrives with what to carry on from, so it isn't started twice.
    func testAPausedTransferStaysBusyUntilItEnds() {
        var transfers = Transfers<Int, String>()
        transfers.started(key: 1, id: "a")
        XCTAssertEqual(transfers.pause(key: 1), "a")
        XCTAssertFalse(transfers.isCurrent(key: 1, id: "a"))
        XCTAssertTrue(transfers.busy(key: 1))
        XCTAssertEqual(transfers.ended(key: 1, id: "a"), .paused)
        XCTAssertFalse(transfers.busy(key: 1))
    }

    /// iOS cancels transfers when the app is force-quit and reports them at
    /// the next launch, when nothing is running for the File.
    func testAnEndWithNothingRunningIsAnOrphan() {
        var transfers = Transfers<Int, String>()
        XCTAssertEqual(transfers.ended(key: 1, id: "old"), .orphan)
        transfers.started(key: 1, id: "new")
        XCTAssertEqual(transfers.ended(key: 1, id: "old"), .stale)
    }
}

/// What each background transfer fetches, kept in its description across
/// launches.
final class TransferKeyTests: XCTestCase {
    func testATagNamesTheFileAndTrack() {
        XCTAssertEqual(TransferKey(fileID: 12).tag, "12")
        XCTAssertEqual(TransferKey(tag: "12"), TransferKey(fileID: 12))
        let track = TransferKey(fileID: 12, track: "0002-4096-30500")
        XCTAssertEqual(TransferKey(tag: track.tag), track)
        XCTAssertEqual(track.trackSize, 4096)
        XCTAssertNil(TransferKey(tag: nil))
        XCTAssertNil(TransferKey(tag: "zip"))
    }

    /// One File's transfers each carry on from their own resume data, and
    /// dropping some leaves the others'.
    func testEachTransferKeepsItsOwnResumeData() throws {
        let folder = try temporaryFolder()
        let whole = TransferKey(fileID: 12)
        let first = TransferKey(fileID: 12, track: "0001-1-1000")
        let second = TransferKey(fileID: 12, track: "0002-2-2000")
        let other = TransferKey(fileID: 13)
        let request = URL(string: "https://shisho.test/mobile/files/12/download")!
        for key in [whole, first, second, other] {
            DownloadResume.save(Data(key.tag.utf8), key, madeAt: request, in: folder)
        }
        DownloadResume.prune(fileID: 12, keeping: [first, second], in: folder)
        XCTAssertNil(DownloadResume.take(whole, in: folder, at: request), "the whole File's, from before it had Tracks")
        XCTAssertEqual(DownloadResume.take(second, in: folder, at: request), Data(second.tag.utf8))
        XCTAssertEqual(DownloadResume.take(first, in: folder, at: request), Data(first.tag.utf8))
        XCTAssertNotNil(DownloadResume.take(other, in: folder, at: request), "another File's")
    }
}
