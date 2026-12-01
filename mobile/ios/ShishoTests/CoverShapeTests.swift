import XCTest
@testable import Shisho

/// A cover among others takes the Library's cover aspect ratio, so a grid's
/// covers line up; a cover on its own, as on the Book's screen, takes the
/// shape of the File it comes from, as the web's book page does.
final class CoverShapeTests: XCTestCase {
    private let square: CGFloat = 1
    private let book: CGFloat = 2.0 / 3.0

    private func summary(_ aspect: String, _ fileTypes: [String]) -> BookSummary {
        BookSummary(id: 1, libraryID: 1, title: "Book", authors: "", coverVersion: "", coverAspectRatio: aspect, fileTypes: fileTypes)
    }

    func testAGridFollowsTheLibrarysSetting() {
        XCTAssertEqual(CoverView.aspectRatio(of: summary("audiobook", ["epub"])), square)
        XCTAssertEqual(CoverView.aspectRatio(of: summary("book", ["m4b"])), book)
    }

    func testAnEbookOnlyBookIsBookShapedOnItsOwnInAnAudiobookLibrary() {
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("audiobook", ["epub"])), book)
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("audiobook_fallback_book", ["cbz"])), book)
    }

    func testAnAudiobookOnlyBookIsSquareOnItsOwnInABookLibrary() {
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("book", ["m4b"])), square)
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("book_fallback_audiobook", ["m4b"])), square)
    }

    /// With both kinds, the cover comes from the kind the setting prefers.
    func testABookWithBothKindsTakesThePreferredKindsShape() {
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("audiobook", ["epub", "m4b"])), square)
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("audiobook_fallback_book", ["epub", "m4b"])), square)
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("book", ["epub", "m4b"])), book)
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("book_fallback_audiobook", ["epub", "m4b"])), book)
    }

    func testABookWithNoFilesIsBookShaped() {
        XCTAssertEqual(CoverView.ownAspectRatio(of: summary("audiobook", [])), book)
    }
}
