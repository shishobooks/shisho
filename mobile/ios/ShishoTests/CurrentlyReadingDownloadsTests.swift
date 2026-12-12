import XCTest
@testable import Shisho

/// Downloading what's being read: which Files download, and which are
/// remembered so a Download the user removed stays removed.
final class CurrentlyReadingDownloadsTests: XCTestCase {
    func testDownloadsEachBooksFile() {
        let plan = CurrentlyReadingDownloads.plan(files: [50, 30], handled: [])
        XCTAssertEqual(plan.download, [50, 30])
        XCTAssertEqual(plan.handled, [50, 30])
    }

    func testARemovedDownloadStaysRemovedWhileItsBookIsBeingRead() {
        // The user removed 50's Download.
        let plan = CurrentlyReadingDownloads.plan(files: [50, 30], handled: [50, 30])
        XCTAssertEqual(plan.download, [])
    }

    func testABookStartedDownloadsItsFile() {
        let plan = CurrentlyReadingDownloads.plan(files: [90, 50], handled: [50])
        XCTAssertEqual(plan.download, [90])
        XCTAssertEqual(plan.handled, [90, 50])
    }

    func testMovingToAnotherFileDownloadsThatOne() {
        // The Book's audiobook, 51, was listened to after its ebook, 50.
        let plan = CurrentlyReadingDownloads.plan(files: [51], handled: [50])
        XCTAssertEqual(plan.download, [51])
        XCTAssertEqual(plan.handled, [51], "50 downloads again if the Book goes back to it")
    }

    func testABookFinishedIsForgotten() {
        let plan = CurrentlyReadingDownloads.plan(files: [30], handled: [50, 30])
        XCTAssertEqual(plan.download, [])
        XCTAssertEqual(plan.handled, [30], "50 downloads again if its Book is started again")
    }

    func testNothingBeingReadForgetsEverything() {
        let plan = CurrentlyReadingDownloads.plan(files: [], handled: [50])
        XCTAssertEqual(plan.download, [])
        XCTAssertEqual(plan.handled, [])
    }
}
