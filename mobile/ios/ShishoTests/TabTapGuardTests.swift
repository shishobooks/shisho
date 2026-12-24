import XCTest
@testable import Shisho

/// Swiping out of the app, or back into it, along the bottom of the screen
/// can land on the tab bar: such a tap is ignored, or undone as the app
/// leaves, so the app comes back on the tab it was on.
final class TabTapGuardTests: XCTestCase {
    private func state(_ tab: AppTab, pages: [Route] = []) -> TabTapGuard.State {
        var navigation = TabNavigation()
        for page in pages { navigation.push(page, on: tab) }
        return TabTapGuard.State(tab: tab, navigation: navigation)
    }

    func testATapWhileTheAppIsInFrontCounts() {
        var taps = TabTapGuard()

        XCTAssertTrue(taps.allows(at: 100))
        taps.tapped(from: state(.home), to: state(.lists), at: 100)
        XCTAssertNil(taps.resigned(at: 105, showing: state(.lists)))
    }

    func testATapJustBeforeTheAppLeavesIsUndone() {
        var taps = TabTapGuard()
        let was = state(.library, pages: [.browse(.series)])
        taps.tapped(from: was, to: state(.lists), at: 100)

        XCTAssertEqual(taps.resigned(at: 100.49, showing: state(.lists)), was)
    }

    func testATapAWindowBeforeTheAppLeavesStays() {
        var taps = TabTapGuard()
        taps.tapped(from: state(.home), to: state(.lists), at: 100)

        XCTAssertNil(taps.resigned(at: 100 + TabTapGuard.window, showing: state(.lists)))
    }

    func testATapOnTheTabShowingThatWentBackToItsFirstScreenIsUndone() {
        var taps = TabTapGuard()
        let was = state(.lists, pages: [.list(id: 3, name: "Queue", localID: nil)])
        taps.tapped(from: was, to: state(.lists), at: 100)

        XCTAssertEqual(taps.resigned(at: 100.2, showing: state(.lists)), was)
    }

    func testATapIsntUndoneOverAChangeMadeSince() {
        var taps = TabTapGuard()
        taps.tapped(from: state(.home), to: state(.lists), at: 100)

        // A List opened after the tap says the tap was meant.
        let since = state(.lists, pages: [.list(id: 3, name: "Queue", localID: nil)])
        XCTAssertNil(taps.resigned(at: 100.3, showing: since))
    }

    func testAForgottenTapIsntUndone() {
        var taps = TabTapGuard()
        taps.tapped(from: state(.home, pages: [.search]), to: state(.lists), at: 100)

        // As when another account takes over, whose pages these aren't.
        taps.forget()
        XCTAssertNil(taps.resigned(at: 100.2, showing: state(.lists)))
    }

    func testOnlyTheLastTapIsUndoneAndOnlyOnce() {
        var taps = TabTapGuard()
        taps.tapped(from: state(.home), to: state(.library), at: 100)
        taps.tapped(from: state(.library), to: state(.lists), at: 100.1)

        XCTAssertEqual(taps.resigned(at: 100.2, showing: state(.lists)), state(.library))
        XCTAssertNil(taps.resigned(at: 100.3, showing: state(.library)))
    }

    func testATapWhileTheAppIsNotInFrontIsIgnored() {
        var taps = TabTapGuard()
        _ = taps.resigned(at: 100, showing: state(.home))

        XCTAssertFalse(taps.allows(at: 100.1))
        taps.enteredBackground()
        XCTAssertFalse(taps.allows(at: 160))
    }

    func testATapJustAfterComingBackFromTheBackgroundIsIgnored() {
        var taps = TabTapGuard()
        _ = taps.resigned(at: 100, showing: state(.home))
        taps.enteredBackground()
        // iOS passes through inactive on the way back in too.
        _ = taps.resigned(at: 130, showing: state(.home))
        taps.becameActive(at: 130)

        XCTAssertFalse(taps.allows(at: 130.2))
        XCTAssertTrue(taps.allows(at: 130 + TabTapGuard.window))
    }

    func testATapJustAfterAnInterruptionThatStayedOnScreenCounts() {
        var taps = TabTapGuard()
        // Control Center, pulled down and closed, never leaves the screen.
        _ = taps.resigned(at: 100, showing: state(.home))
        taps.becameActive(at: 103)

        XCTAssertTrue(taps.allows(at: 103.1))
    }

    func testTheFirstTapAfterLaunchCounts() {
        let taps = TabTapGuard()

        XCTAssertTrue(taps.allows(at: 0.1))
    }
}
