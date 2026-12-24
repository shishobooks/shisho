import SwiftUI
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

final class StatsRowHeaderTests: XCTestCase {
    @MainActor
    func testOneLongRowStacksEveryValueInTheCard() throws {
        func height(_ labels: [String], width: CGFloat, size: DynamicTypeSize = .large) throws -> CGFloat {
            let places = labels.map { StatsText.Place(label: $0, readingSeconds: 5880, listeningSeconds: 64200) }
            let card = PlaceList(places: places)
                .frame(width: width)
                .dynamicTypeSize(size)
            return try XCTUnwrap(ImageRenderer(content: card).uiImage).size.height
        }

        let phone = "iPhone 16 Pro (this device)"
        let compact = try height(["Kobo", "Phone"], width: 320)
        let stacked = try height([phone, phone], width: 320)
        XCTAssertGreaterThan(stacked, compact)
        XCTAssertEqual(try height(["Kobo", phone], width: 600, size: .accessibility3),
                       try height([phone, phone], width: 600, size: .accessibility3))
        XCTAssertGreaterThan(try height(["Kobo", "Office\nPhone"], width: 600), stacked)
        XCTAssertEqual(try height(["Kobo", phone], width: 320), stacked)
        XCTAssertEqual(try height([phone, "Kobo"], width: 600), compact)
        XCTAssertGreaterThan(try height([phone + " " + phone, "Kobo"], width: 320), stacked)
    }
}
