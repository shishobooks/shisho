import XCTest
@testable import Shisho

/// The same cases as the server's `TestCompareUint` (pkg/sqliteconn) and
/// Android's `UintCollationTest`, which all three order as SQLite's uint.c does.
final class UintCollationTests: XCTestCase {
    private let cases: [(String, String, ComparisonResult)] = [
        ("Naruto v2", "Naruto v10", .orderedAscending),
        ("Naruto v10", "Naruto v2", .orderedDescending),
        ("Naruto v1", "Naruto v001", .orderedSame),
        ("Naruto v001", "Naruto v2", .orderedAscending),
        ("Naruto v1.5", "Naruto v2", .orderedAscending),
        ("Naruto v1.5", "Naruto v1.10", .orderedAscending),
        ("Naruto v9", "Naruto v9 Extra", .orderedAscending),
        ("Naruto", "Naruto v1", .orderedAscending),
        ("x00123y", "x123y", .orderedSame),
        ("Catch-22", "Catch-3", .orderedDescending),
        ("1984", "2001", .orderedAscending),
        ("99 Bottles", "100 Bottles", .orderedAscending),
        ("Book 2", "Book B", .orderedAscending),
        ("Book", "book", .orderedAscending),
        ("Zebra", "apple", .orderedAscending),
        ("Saga 12345678901234567890", "Saga 9", .orderedDescending),
        ("", "a", .orderedAscending),
        ("same", "same", .orderedSame),
    ]

    func testOrdersNumbersByValue() {
        for (a, b, want) in cases {
            XCTAssertEqual(UintCollation.compare(a, b), want, "\(a) vs \(b)")
        }
    }
}
