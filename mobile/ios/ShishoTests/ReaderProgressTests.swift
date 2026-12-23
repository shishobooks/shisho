import XCTest
@testable import Shisho

/// What a tap on the readout under the page shows next.
final class ReaderProgressTests: XCTestCase {
    private let chapter = ReaderProgress()
    private let book = ReaderProgress(inBook: true)

    func testATapStepsThroughTheChapterTheBookAndNone() {
        XCTAssertEqual(chapter.tapped(countsChapter: true), book)
        let none = book.tapped(countsChapter: true)
        XCTAssertEqual(none, ReaderProgress(inBook: true, hidden: true))
        XCTAssertEqual(none.tapped(countsChapter: true), chapter)
    }

    /// Scrolled, or in a book with no chapters, there's one count at most,
    /// so no tap changes nothing on screen, and the choice is kept for a
    /// book with both.
    func testWithoutAChapterToCountATapOnlyHidesAndShows() {
        for shown in [chapter, book] {
            let none = shown.tapped(countsChapter: false)
            XCTAssertEqual(none, ReaderProgress(inBook: shown.inBook, hidden: true))
            XCTAssertEqual(none.tapped(countsChapter: false), shown)
        }
    }
}
