import XCTest
@testable import Shisho

/// What a tap on the readout under the page shows next.
final class ReaderProgressTests: XCTestCase {
    private let chapter = ReaderProgress()
    private let book = ReaderProgress(inBook: true)

    func testATapStepsThroughTheChapterTheBookAndNone() {
        XCTAssertEqual(chapter.tapped(countsBoth: true), book)
        let none = book.tapped(countsBoth: true)
        XCTAssertEqual(none, ReaderProgress(inBook: true, hidden: true))
        XCTAssertEqual(none.tapped(countsBoth: true), chapter)
    }

    /// Scrolled, or in a book with no chapters, there's one count at most,
    /// so no tap changes nothing on screen, and the choice is kept for a
    /// book with both.
    func testWithoutTwoCountsATapOnlyHidesAndShows() {
        for shown in [chapter, book] {
            let none = shown.tapped(countsBoth: false)
            XCTAssertEqual(none, ReaderProgress(inBook: shown.inBook, hidden: true))
            XCTAssertEqual(none.tapped(countsBoth: false), shown)
        }
    }

    /// An earlier version kept only which pages left to count, under this
    /// key.
    func testAnEarlierVersionsChoiceCarriesOn() {
        XCTAssertEqual(ReaderProgress.inBookKey, "reader.pagesLeftInBook")
    }

    /// The chapter, or the book where there's none or it has no title, but
    /// not the book while the chapters are still being placed.
    func testTheReadoutNamesTheChapterOrTheBook() {
        XCTAssertEqual(ReaderProgress.title(chapter: "One", book: "Book"), "One")
        XCTAssertEqual(ReaderProgress.title(chapter: nil, book: "Book"), "Book")
        XCTAssertEqual(ReaderProgress.title(chapter: " ", book: "Book"), "Book")
        XCTAssertNil(ReaderProgress.title(chapter: nil, book: "Book", chaptersKnown: false))
        XCTAssertEqual(ReaderProgress.title(chapter: "One", book: "Book", chaptersKnown: false), "One")
    }
}
