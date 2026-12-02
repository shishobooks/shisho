@testable import Shisho
import XCTest

final class CFISpanTests: XCTestCase {
    private func span(_ cfi: String) throws -> CFISpan {
        try XCTUnwrap(CFISpan(cfi), cfi)
    }

    private func order(_ a: String, _ b: String) throws -> Int {
        CFISpan.order(try span(a).start, try span(b).start)
    }

    /// Places are ordered as foliate orders them: step by step, a parent
    /// before what's in it, then by the character offset.
    func testOrdersPlacesAsFoliateDoes() throws {
        XCTAssertEqual(try order("epubcfi(/6/4!/4/2)", "epubcfi(/6/6!/4/2)"), -1, "an earlier section")
        XCTAssertEqual(try order("epubcfi(/6/22!/4/2/10/1:5)", "epubcfi(/6/22!/4/2/8/1:500)"), 1, "a later paragraph")
        XCTAssertEqual(try order("epubcfi(/6/22!/4/2/8/1:5)", "epubcfi(/6/22!/4/2/8/1:7)"), -1, "earlier in the text")
        XCTAssertEqual(try order("epubcfi(/6/22!/4/2)", "epubcfi(/6/22!/4/2/8/1:7)"), -1, "an element before what's in it")
        XCTAssertEqual(try order("epubcfi(/6/22[ch2]!/4[body]/2/8/1:7[ab^]c])", "epubcfi(/6/22!/4/2/8/1:7)"), 0,
                       "assertions say nothing of where it is")
        XCTAssertEqual(try order("epubcfi(/6/22!/4/2/8/1:7)", "epubcfi(/6/22!/4/2/8/1:7)"), 0)
    }

    /// A range spans the page a reader saved: its parent with its start,
    /// to its parent with its end.
    func testARangeSpansItsStartToItsEnd() throws {
        let page = try span("epubcfi(/6/22!/4/2,/308/6/1:13,/322/1:127)")
        XCTAssertEqual(page.start, try span("epubcfi(/6/22!/4/2/308/6/1:13)").start)
        XCTAssertEqual(page.end, try span("epubcfi(/6/22!/4/2/322/1:127)").start)
        XCTAssertTrue(page.contains(try span("epubcfi(/6/22!/4/2/310/1:40)").start))
        XCTAssertTrue(page.contains(try span("epubcfi(/6/22!/4/2/308/6/1:13)").start), "its own start")
        XCTAssertFalse(page.contains(try span("epubcfi(/6/22!/4/2/306/1:0)").start))
        XCTAssertFalse(page.contains(try span("epubcfi(/6/22!/4/2/322/1:128)").start))
    }

    func testOverlapsWhenEitherStartsInTheOther() throws {
        let page = try span("epubcfi(/6/22!/4/2,/308/1:0,/322/1:0)")
        XCTAssertTrue(page.overlaps(try span("epubcfi(/6/22!/4/2/320/1:9)")))
        XCTAssertTrue(page.overlaps(try span("epubcfi(/6/22!/4/2,/300/1:0,/310/1:0)")), "a page that ends in this one")
        XCTAssertFalse(page.overlaps(try span("epubcfi(/6/22!/4/2,/290/1:0,/300/1:0)")))
    }

    /// A page ends where the next starts: the place at its end is on the
    /// next page, and two pages side by side don't overlap.
    func testPagesSideBySideDontOverlap() throws {
        let page = try span("epubcfi(/6/22!/4/2,/308/1:0,/322/1:0)")
        let next = try span("epubcfi(/6/22!/4/2,/322/1:0,/336/1:0)")
        XCTAssertFalse(page.contains(next.start))
        XCTAssertTrue(next.contains(next.start))
        XCTAssertFalse(page.overlaps(next))
        XCTAssertFalse(next.overlaps(page))
        XCTAssertTrue(page.overlaps(try span("epubcfi(/6/22!/4/2/308/1:0)")), "a point at its start")
        XCTAssertTrue(try span("epubcfi(/6/22!/4/2/308/1:0)").overlaps(try span("epubcfi(/6/22!/4/2/308/1:0)")),
                      "the same point")
    }

    /// A page that ends with a picture ends its range at the picture, which
    /// shows whole: the picture is on the page.
    func testAPageEndingAtAPictureHoldsIt() throws {
        let page = try span("epubcfi(/6/6!/4,/2/1:0,/4[plate])")
        XCTAssertTrue(page.overlaps(try span("epubcfi(/6/6!/4/4[plate])")))
        XCTAssertFalse(page.overlaps(try span("epubcfi(/6/6!/4/6/1:0)")))
    }

    func testRefusesWhatIsntACFI() {
        XCTAssertNil(CFISpan("/body/DocFragment[11]/body/p[1]"))
        XCTAssertNil(CFISpan("epubcfi()"))
        XCTAssertNil(CFISpan("epubcfi(/6/4!/4/x)"))
        XCTAssertNil(CFISpan("epubcfi(/6/4,/2)"))
    }
}
