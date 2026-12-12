import XCTest
@testable import Shisho

final class CountsTests: XCTestCase {
    /// A count outside a Text is inflected, never left as markup.
    func testBooksAreInflected() {
        XCTAssertEqual(Counts.books(1), "1 book")
        XCTAssertEqual(Counts.books(3), "3 books")
        XCTAssertEqual(Counts.subPublishers(1), "1 sub-publisher")
        XCTAssertEqual(Counts.subPublishers(2), "2 sub-publishers")
        XCTAssertEqual(Counts.files(1), "1 file")
        XCTAssertEqual(Counts.files(2), "2 files")
        XCTAssertEqual(Counts.subFiles(1), "1 sub-file")
        XCTAssertEqual(Counts.subFiles(2), "2 sub-files")
        XCTAssertEqual(Counts.filesInSubPublishers(1), "1 file in sub-publishers")
        XCTAssertEqual(Counts.filesInSubPublishers(3), "3 files in sub-publishers")
    }

    /// A word count in the ballpark, as the web shows it: exact under a
    /// thousand, then rounded.
    func testWordsAreRounded() {
        XCTAssertEqual(FileFacts.words(1), "1 word")
        XCTAssertEqual(FileFacts.words(850), "850 words")
        XCTAssertEqual(FileFacts.words(1500), "1.5K words")
        XCTAssertEqual(FileFacts.words(29327), "29K words")
        XCTAssertEqual(FileFacts.words(139_549), "140K words")
        XCTAssertEqual(FileFacts.words(1_234_567), "1.2M words")
        XCTAssertEqual(FileFacts.exactWords(29327), "29,327 words")
    }

    /// A File's URL links only to a web page, whatever case its scheme is
    /// in; anything else is plain text.
    func testOnlyAWebPageLinks() {
        XCTAssertEqual(FileFacts.webLink("https://example.com/book")?.absoluteString, "https://example.com/book")
        XCTAssertEqual(FileFacts.webLink("HTTP://example.com")?.host(), "example.com")
        for link in ["ftp://example.com/book", "mailto:someone@example.com", "javascript:alert(1)", "example.com", "not a url"] {
            XCTAssertNil(FileFacts.webLink(link), link)
        }
    }
}
