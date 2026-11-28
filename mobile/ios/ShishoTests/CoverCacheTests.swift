import UIKit
import XCTest
@testable import Shisho

final class CoverCacheTests: XCTestCase {
    /// Offline, a cover kept at another size stands in for the one asked
    /// for, so a Book seen in the grid still has its cover on its own page.
    /// Another version of the cover never does: it was replaced.
    func testFallsBackToAnotherSizeOfTheSameCoverOffline() async throws {
        let account = UUID().uuidString
        let unreachable = APIClient(baseURL: URL(string: "http://127.0.0.1:9")!, credential: nil)
        let cache = CoverCache(client: unreachable, accountID: account, renderKey: "1")
        let folder = CoverCache.folder(accountID: account).appendingPathComponent("7", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { AccountData(accountID: account).removeFolders() }
        let png = UIGraphicsImageRenderer(size: CGSize(width: 2, height: 3)).pngData { context in
            UIColor.red.setFill()
            context.fill(CGRect(x: 0, y: 0, width: 2, height: 3))
        }
        try png.write(to: folder.appendingPathComponent("7-v1-512-r1.jpg"))

        let stand = await cache.image(bookID: 7, version: "v1", size: 1024)
        XCTAssertNotNil(stand)
        let replaced = await cache.image(bookID: 7, version: "v2", size: 1024)
        XCTAssertNil(replaced)
    }

    /// Downloading every cover skips one already on the device without
    /// reading it, since a sync runs it every couple of minutes while a
    /// book is open (#997). Only the exact size and version counts.
    func testKnowsACoverIsKeptWithoutReadingIt() throws {
        let account = UUID().uuidString
        let cache = CoverCache(client: APIClient(baseURL: URL(string: "http://127.0.0.1:9")!, credential: nil), accountID: account, renderKey: "1")
        let folder = CoverCache.folder(accountID: account).appendingPathComponent("7", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        defer { AccountData(accountID: account).removeFolders() }
        try Data("not a picture".utf8).write(to: folder.appendingPathComponent("7-v1-512-r1.jpg"))

        XCTAssertTrue(cache.isKept(.book(7), version: "v1", size: 512))
        XCTAssertFalse(cache.isKept(.book(7), version: "v1", size: 1024))
        XCTAssertFalse(cache.isKept(.book(7), version: "v2", size: 512))
        XCTAssertFalse(cache.isKept(.book(8), version: "v1", size: 512))
    }

    /// Covers downloaded before a flight stay: iOS clears Caches when
    /// storage runs low, so they're kept with the account's data, out of
    /// iCloud backup since they can all be downloaded again.
    func testCoversAreKeptWhereIOSDoesntClearThem() throws {
        let account = UUID().uuidString
        defer { AccountData(accountID: account).removeFolders() }
        let folder = CoverCache.folder(accountID: account)
        let support = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
        XCTAssertTrue(folder.path.hasPrefix(support.path), folder.path)
        XCTAssertTrue(folder.path.hasPrefix(AccountData(accountID: account).folder.path), "removed with the account")

        _ = CoverCache(client: APIClient(baseURL: URL(string: "http://127.0.0.1:9")!, credential: nil), accountID: account, renderKey: "1")
        let values = try folder.resourceValues(forKeys: [.isExcludedFromBackupKey])
        XCTAssertEqual(values.isExcludedFromBackup, true)
    }
}
