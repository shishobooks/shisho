import XCTest
@testable import Shisho

/// The Reading Stats charts' rules that VoiceOver reaches.
final class StatsChartTests: XCTestCase {
    /// VoiceOver's actions step through the periods from the first, or
    /// back from the last, and stop at either end.
    func testVoiceOverStepsThroughThePeriodsAndStopsAtTheEnds() {
        XCTAssertEqual(StatsText.step(nil, by: 1, count: 12), 0)
        XCTAssertEqual(StatsText.step(nil, by: -1, count: 12), 11)
        XCTAssertEqual(StatsText.step(3, by: 1, count: 12), 4)
        XCTAssertEqual(StatsText.step(11, by: 1, count: 12), 11)
        XCTAssertEqual(StatsText.step(0, by: -1, count: 12), 0)
        XCTAssertNil(StatsText.step(nil, by: 1, count: 0))
    }
}
