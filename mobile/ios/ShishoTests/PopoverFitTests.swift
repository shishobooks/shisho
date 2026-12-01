import SwiftUI
import XCTest
@testable import Shisho

/// The height an iPad's reader popover asks for, from its panel's
/// measurements: the panel less its scroll view, plus all the content.
@MainActor
final class PopoverFitTests: XCTestCase {
    /// A popover opened at a guess shrinks or grows to show all its
    /// content: here a 64-point bar over 872 points of settings.
    func testItAsksForThePanelWithAllItsContent() {
        XCTAssertEqual(PopoverFit.fittedHeight(panel: 980, scroll: 916, content: 872, asked: 980), 936)
        XCTAssertEqual(PopoverFit.fittedHeight(panel: 400, scroll: 336, content: 872, asked: 400), 936)
    }

    /// Once it shows everything, nothing changes, whichever measurement
    /// came in last, and a point is layout rounding.
    func testItSettles() {
        XCTAssertNil(PopoverFit.fittedHeight(panel: 936, scroll: 872, content: 872, asked: 936))
        XCTAssertNil(PopoverFit.fittedHeight(panel: 936, scroll: 872, content: 872.5, asked: 936))
    }

    /// A popover the screen holds shorter than it asked can't grow, so
    /// content that keeps growing, as a long list's estimate does while it
    /// scrolls, doesn't ask again; content that shrinks under it does.
    func testACappedPopoverAsksOnlyToShrink() {
        XCTAssertNil(PopoverFit.fittedHeight(panel: 1293, scroll: 1229, content: 1600, asked: 1568))
        XCTAssertEqual(PopoverFit.fittedHeight(panel: 1293, scroll: 1229, content: 600, asked: 1568), 664)
    }

    /// Nothing is asked before every measurement is in.
    func testItWaitsForEveryMeasurement() {
        XCTAssertNil(PopoverFit.fittedHeight(panel: 980, scroll: 0, content: 872, asked: 980))
        XCTAssertNil(PopoverFit.fittedHeight(panel: 980, scroll: 916, content: 0, asked: 980))
    }

    /// A reader panel keeps the way it opened, a popover on an iPad's
    /// regular width and a sheet otherwise, until it closes.
    func testAPanelOpensAsTheWindowAllows() {
        XCTAssertEqual(PanelStyle(.regular), .popover)
        XCTAssertEqual(PanelStyle(.compact), .sheet)
        XCTAssertEqual(PanelStyle(nil), .sheet)
    }

    /// When the window changes size with a panel open, the presentation it
    /// isn't shown in closing doesn't close it.
    func testClosingTheOtherStyleLeavesThePanelOpen() {
        let shown = Box(.popover)
        let binding = Binding(get: { shown.value }, set: { shown.value = $0 })
        XCTAssertFalse(binding.shows(.sheet).wrappedValue)
        XCTAssertTrue(binding.shows(.popover).wrappedValue)
        binding.shows(.sheet).wrappedValue = false
        XCTAssertEqual(shown.value, .popover)
        binding.shows(.popover).wrappedValue = false
        XCTAssertNil(shown.value)
    }
}

@MainActor private final class Box {
    var value: PanelStyle?

    init(_ value: PanelStyle?) {
        self.value = value
    }
}
