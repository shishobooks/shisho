import Foundation
import GRDB

/// SQLite's UINT collation (ext/misc/uint.c), which sorts text the way people
/// read the numbers in it: "Saga v2" before "Saga v10", and "v001" with "v1".
/// The server sorts titles with it (`sqliteconn.UintCollation`), so the
/// catalog registers it under the same name and sorts titles alike.
enum UintCollation {
    static let name = "uint"

    static let collation = DatabaseCollation(name) { compare($0, $1) }

    /// Compares lhs and rhs byte by byte, except that runs of ASCII digits
    /// compare by their value, whatever their length or leading zeros. A port
    /// of uintCollFunc in uint.c, as the server's `sqliteconn.CompareUint` is.
    /// Like uint.c, it reads a fraction's digits as a whole number, so "v1.25"
    /// sorts after "v1.5".
    static func compare(_ lhs: String, _ rhs: String) -> ComparisonResult {
        var lhs = lhs, rhs = rhs
        let order = lhs.withUTF8 { a in rhs.withUTF8 { b in compare(a, b) } }
        return order < 0 ? .orderedAscending : order > 0 ? .orderedDescending : .orderedSame
    }

    private static func compare(_ a: UnsafeBufferPointer<UInt8>, _ b: UnsafeBufferPointer<UInt8>) -> Int {
        var i = 0, j = 0
        while i < a.count && j < b.count {
            let x = Int(a[i]) - Int(b[j])
            if isDigit(a[i]) {
                if !isDigit(b[j]) { return x }
                while i < a.count && a[i] == zero { i += 1 }
                while j < b.count && b[j] == zero { j += 1 }
                var k = 0
                while i + k < a.count && isDigit(a[i + k]) && j + k < b.count && isDigit(b[j + k]) { k += 1 }
                if i + k < a.count && isDigit(a[i + k]) { return 1 }
                if j + k < b.count && isDigit(b[j + k]) { return -1 }
                for n in 0..<k where a[i + n] != b[j + n] {
                    return Int(a[i + n]) - Int(b[j + n])
                }
                i += k
                j += k
            } else if x != 0 {
                return x
            } else {
                i += 1
                j += 1
            }
        }
        return (a.count - i) - (b.count - j)
    }

    private static let zero = UInt8(ascii: "0")

    private static func isDigit(_ c: UInt8) -> Bool {
        c >= zero && c <= UInt8(ascii: "9")
    }
}
