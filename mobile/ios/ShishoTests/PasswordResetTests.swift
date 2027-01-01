import XCTest
@testable import Shisho

final class PasswordResetTests: XCTestCase {
    /// The same checks as the web's, in the same order, so a short password
    /// that also doesn't match says it's too short.
    func testChecksLengthThenMatch() {
        XCTAssertEqual(PasswordReset.problem(newPassword: "short", confirmation: "other"), .tooShort)
        XCTAssertEqual(PasswordReset.problem(newPassword: "1234567", confirmation: "1234567"), .tooShort)
        XCTAssertEqual(PasswordReset.problem(newPassword: "12345678", confirmation: "12345679"), .mismatch)
        XCTAssertNil(PasswordReset.problem(newPassword: "12345678", confirmation: "12345678"))
    }

    /// The server counts Unicode scalars, not bytes, so a short password of
    /// letters outside ASCII isn't taken as long, and an emoji of several
    /// scalars counts as each.
    func testCountsAsTheServerDoes() {
        XCTAssertEqual(PasswordReset.problem(newPassword: "ééééééé", confirmation: "ééééééé"), .tooShort)
        XCTAssertNil(PasswordReset.problem(newPassword: "👨‍👩‍👧‍👦x", confirmation: "👨‍👩‍👧‍👦x"))
    }

    /// bcrypt uses only 72 bytes of a password, so the server refuses a
    /// longer one, in bytes: an accented letter takes two.
    func testRefusesOver72Bytes() {
        let longest = String(repeating: "é", count: 36)
        let tooLong = String(repeating: "é", count: 37)
        XCTAssertNil(PasswordReset.problem(newPassword: longest, confirmation: longest))
        XCTAssertEqual(PasswordReset.problem(newPassword: tooLong, confirmation: tooLong), .tooLong)
    }

    /// Swift's == treats "é" and "e" with a combining accent as equal, but
    /// the server compares the bytes sent, so the confirmation has to be
    /// the same bytes.
    func testMatchesTheSameBytes() {
        XCTAssertEqual(PasswordReset.problem(newPassword: "1234567\u{E9}", confirmation: "1234567e\u{301}"), .mismatch)
    }
}
