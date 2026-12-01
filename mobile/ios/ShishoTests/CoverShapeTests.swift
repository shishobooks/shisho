import XCTest
@testable import Shisho

/// A cover among others takes the Library's cover aspect ratio, so a grid's
/// covers line up; a cover on its own, as on the Book's screen, takes the
/// shape of the File it comes from, as the web's book page does
/// (`getOwnCoverShape` in app/utils/coverSelection.ts).
final class CoverShapeTests: XCTestCase {
    private let square: CGFloat = 1
    private let book: CGFloat = 2.0 / 3.0

    private func summary(_ aspect: String, _ fileTypes: [String]) -> BookSummary {
        BookSummary(id: 1, libraryID: 1, title: "Book", authors: "", coverVersion: "", coverAspectRatio: aspect, fileTypes: fileTypes)
    }

    private func own(_ aspect: String, _ files: [(String, Bool)]) -> CGFloat {
        CoverView.ownAspectRatio(coverAspectRatio: aspect, files: files.map { CoverSource(fileType: $0.0, hasCover: $0.1) })
    }

    func testAGridFollowsTheLibrarysSetting() {
        XCTAssertEqual(CoverView.aspectRatio(of: summary("audiobook", ["epub"])), square)
        XCTAssertEqual(CoverView.aspectRatio(of: summary("book", ["m4b"])), book)
    }

    func testAnEbookOnlyBookIsBookShapedOnItsOwnInAnAudiobookLibrary() {
        XCTAssertEqual(own("audiobook", [("epub", true)]), book)
        XCTAssertEqual(own("audiobook_fallback_book", [("cbz", true)]), book)
    }

    func testAnAudiobookOnlyBookIsSquareOnItsOwnInABookLibrary() {
        XCTAssertEqual(own("book", [("m4b", true)]), square)
        XCTAssertEqual(own("book_fallback_audiobook", [("m4b", true)]), square)
    }

    /// With both kinds, the cover comes from the kind the setting prefers.
    func testABookWithBothKindsTakesThePreferredKindsShape() {
        XCTAssertEqual(own("audiobook", [("epub", true), ("m4b", true)]), square)
        XCTAssertEqual(own("audiobook_fallback_book", [("epub", true), ("m4b", true)]), square)
        XCTAssertEqual(own("book", [("epub", true), ("m4b", true)]), book)
        XCTAssertEqual(own("book_fallback_audiobook", [("epub", true), ("m4b", true)]), book)
    }

    /// The server takes the cover from a File that has one, whichever kind
    /// the setting prefers, so the shape follows that File.
    func testTheShapeFollowsTheFileWithTheCover() {
        XCTAssertEqual(own("book", [("epub", false), ("m4b", true)]), square)
        XCTAssertEqual(own("audiobook", [("epub", true), ("m4b", false)]), book)
    }

    /// With no cover, the drawn one takes the shape of the kind that would
    /// give one.
    func testWithNoCoverTheShapeIsTheKindThatWouldGiveOne() {
        XCTAssertEqual(own("book", [("epub", false), ("m4b", false)]), book)
        XCTAssertEqual(own("audiobook", [("epub", false), ("m4b", false)]), square)
        XCTAssertEqual(own("book", [("m4b", false)]), square)
        XCTAssertEqual(own("audiobook", []), book)
    }
}
