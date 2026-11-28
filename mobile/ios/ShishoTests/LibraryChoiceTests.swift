import XCTest
@testable import Shisho

final class LibraryChoiceTests: XCTestCase {
    /// A new account opens on the user's default Library once its first
    /// copy arrives, as the web opens on it, and on All Libraries without
    /// one.
    func testTheFirstCopyOpensOnTheDefaultLibrary() {
        XCTAssertEqual(LibraryChoice.afterSync(picked: nil, showing: 0, firstCopy: true, defaultLibrary: 3), 3)
        XCTAssertEqual(LibraryChoice.afterSync(picked: nil, showing: 0, firstCopy: true, defaultLibrary: nil), 0)
    }

    /// An account that already had a copy keeps the Library showing, so a
    /// default set on the web later never moves someone mid-use.
    func testALaterSyncKeepsTheLibraryShowing() {
        XCTAssertEqual(LibraryChoice.afterSync(picked: nil, showing: 0, firstCopy: false, defaultLibrary: 3), 0)
    }

    /// A Library picked on this device stays picked.
    func testAPickStays() {
        XCTAssertNil(LibraryChoice.afterSync(picked: 2, showing: 2, firstCopy: true, defaultLibrary: 3))
    }
}
