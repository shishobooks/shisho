import XCTest
@testable import Shisho

/// Each tab's pages, and its search closing whenever its stack changes: on
/// iOS 26 a stack with a page over an active search ignores being emptied.
final class TabNavigationTests: XCTestCase {
    func testPushingAPageClosesThatTabsSearch() {
        var navigation = TabNavigation()
        navigation.push(.search, on: .library)
        navigation.searchActive = [.library, .lists]

        navigation.push(.browse(.person), on: .library)

        XCTAssertEqual(navigation.path(.library), [.search, .browse(.person)])
        XCTAssertEqual(navigation.searchActive, [.lists])
    }

    func testGoingBackToTheFirstScreenClosesTheSearchAndEmptiesThePath() {
        var navigation = TabNavigation()
        navigation.push(.search, on: .library)
        navigation.push(.browse(.person), on: .library)
        navigation.push(.search, on: .lists)
        navigation.searchActive = [.library, .lists]

        navigation.popToRoot(.library)

        XCTAssertEqual(navigation.path(.library), [])
        XCTAssertEqual(navigation.path(.lists), [.search])
        XCTAssertEqual(navigation.searchActive, [.lists])
    }

    func testGoingBackOnePageClosesTheSearch() {
        var navigation = TabNavigation()
        navigation.push(.search, on: .downloads)
        navigation.push(.browse(.series), on: .downloads)
        navigation.searchActive = [.downloads]

        navigation.popLast(.downloads)

        XCTAssertEqual(navigation.path(.downloads), [.search])
        XCTAssertEqual(navigation.searchActive, [])
    }

    /// The stack's own Back sets a shorter path, which closes the search as
    /// popLast does, so the next screen with one doesn't open it active.
    func testGoingBackThroughTheStackClosesTheSearch() {
        var navigation = TabNavigation()
        navigation.push(.search, on: .library)
        navigation.searchActive = [.library]

        navigation.setPath([], on: .library)

        XCTAssertEqual(navigation.path(.library), [])
        XCTAssertEqual(navigation.searchActive, [])
    }

    func testDeletingAListLeavesItsPageOnTheTabItWasOpenedOn() {
        let book = BookSummary(id: 1, libraryID: 1, title: "Book", authors: "", coverVersion: "", coverAspectRatio: "book", fileTypes: [])
        var onLists = TabNavigation()
        onLists.push(.list(id: 3, name: "Beach"), on: .lists)
        onLists.push(.book(book), on: .lists)
        onLists.push(.list(id: 3, name: "Beach"), on: .lists)
        onLists.leaveDeletedList(on: .lists)
        XCTAssertEqual(onLists.path(.lists), [])
        // From a Book's related Lists on Home, back to the Book.
        var onHome = TabNavigation()
        onHome.push(.list(id: 3, name: "Beach"), on: .lists)
        onHome.push(.book(book), on: .home)
        onHome.push(.list(id: 3, name: "Beach"), on: .home)
        onHome.leaveDeletedList(on: .home)
        XCTAssertEqual(onHome.path(.home), [.book(book)])
        XCTAssertEqual(onHome.path(.lists), [.list(id: 3, name: "Beach")])
    }

    /// TabTapGuard undoes a tap only over the very state it left, so a tab
    /// back at its first screen is the same as one never left.
    func testATabBackAtItsFirstScreenEqualsOneNeverLeft() {
        var popped = TabNavigation()
        popped.push(.search, on: .library)
        popped.popToRoot(.library)
        popped.push(.search, on: .home)
        popped.popLast(.home)
        popped.setPath([], on: .lists)

        XCTAssertEqual(popped, TabNavigation())
    }

    func testAListMadeHereIsTheSamePageByItsLocalID() {
        XCTAssertTrue(Route.list(id: -3, name: "Trip", localID: "made-here").isSamePage(as: .list(id: 40, name: "Trip", localID: "made-here")))
        XCTAssertFalse(Route.list(id: -3, name: "Trip").isSamePage(as: .list(id: 40, name: "Trip")))
    }
}
