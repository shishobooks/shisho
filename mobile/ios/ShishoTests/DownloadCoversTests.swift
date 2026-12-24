import os
import ShishoAPI
import UIKit
import XCTest
@testable import Shisho

/// A server that has every cover but File 10's, and keeps what it was asked.
private final class StubCoverServer: URLProtocol {
    private static let asked = OSAllocatedUnfairLock<[String]>(initialState: [])
    private static let down = OSAllocatedUnfairLock(initialState: false)
    private static let cover = UIGraphicsImageRenderer(size: CGSize(width: 2, height: 3)).pngData { context in
        UIColor.red.setFill()
        context.fill(CGRect(x: 0, y: 0, width: 2, height: 3))
    }

    static func reset() {
        asked.withLock { $0 = [] }
        down.withLock { $0 = false }
    }

    static func goDown() { down.withLock { $0 = true } }
    /// The covers asked for, as path, version, and size.
    static var requests: [String] { asked.withLock { $0 } }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let url = request.url!
        if url.path.hasSuffix("/cover") {
            let query = URLComponents(url: url, resolvingAgainstBaseURL: false)?.queryItems ?? []
            let value = { (name: String) in query.first { $0.name == name }?.value ?? "" }
            let request = "\(url.path) \(value("v")) \(value("size"))"
            Self.asked.withLock { $0.append(request) }
        }
        guard !Self.down.withLock({ $0 }) else {
            client?.urlProtocol(self, didFailWithError: URLError(.cannotConnectToHost))
            return
        }
        let found = url.path != "/mobile/files/10/cover"
        let response = HTTPURLResponse(url: url, statusCode: found ? 200 : 404, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": found ? "image/png" : "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: found ? Self.cover : Data(#"{"error":{"code":"not_found","message":"no cover"}}"#.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// Keeping the covers of what's downloaded, so they show offline.
final class DownloadCoversTests: XCTestCase {
    private var store: CatalogStore!
    private var covers: CoverCache!
    private var downloadCovers: DownloadCovers!

    override func setUpWithError() throws {
        StubCoverServer.reset()
        store = try temporaryStore()
        let account = UUID().uuidString
        addTeardownBlock { AccountData(accountID: account).removeFolders() }
        let client = APIClient(baseURL: URL(string: "https://shisho.test")!, credential: "c", protocolClasses: [StubCoverServer.self])
        covers = CoverCache(client: client, accountID: account, renderKey: "1")
        downloadCovers = DownloadCovers(client: client, store: store, covers: covers, gridSize: 256)
        try store.startOverIfNeeded()
        try apply([#"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"#,
                   book(1), book(2), book(3)], cursor: 4)
    }

    /// A Book with an ebook, whose cover is its own, and an audiobook with none.
    private func book(_ id: Int, fileCover: String = "f1") -> String {
        """
        {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
         "files":[{"id":\(id * 10),"file_type":"epub","file_role":"main","size_bytes":5,"cover_version":"\(fileCover)"},
                  {"id":\(id * 10 + 1),"file_type":"m4b","file_role":"main","size_bytes":5,"cover_version":""}],"cover_version":"b1"}}
        """
    }

    private func apply(_ entries: [String], cursor: Int) throws {
        let page = #"{"entries":[\#(entries.joined(separator: ","))],"cursor":\#(cursor)}"#
        try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(page.utf8)))
    }

    /// The File's own cover, which its Download's row shows, and its Book's,
    /// for the grid and the Book's page, are kept with none of them seen.
    /// Books with nothing downloaded are left to be seen.
    func testKeepsADownloadsCoversWithoutThemBeingSeen() async throws {
        try store.queueDownloads([20, 21])
        await downloadCovers.fetchMissing()
        XCTAssertEqual(Set(StubCoverServer.requests), ["/mobile/files/20/cover f1 512", "/mobile/books/2/cover b1 256"])
        XCTAssertEqual(StubCoverServer.requests.count, 2, "a Book with two Downloads has its cover fetched once")

        StubCoverServer.goDown()
        let own = await covers.image(.file(20), version: "f1", size: 128)
        let books = await covers.image(.book(2), version: "b1", size: 1024)
        XCTAssertNotNil(own)
        XCTAssertNotNil(books)
    }

    /// Every sync asks, so covers already here aren't fetched again; one
    /// edited since is.
    func testFetchesOnlyWhatIsntHere() async throws {
        try store.queueDownloads([20])
        await downloadCovers.fetchMissing()
        await downloadCovers.fetchMissing()
        XCTAssertEqual(StubCoverServer.requests.count, 2)

        try apply([book(2, fileCover: "f2")], cursor: 5)
        await downloadCovers.fetchMissing()
        XCTAssertEqual(StubCoverServer.requests.dropFirst(2), ["/mobile/files/20/cover f2 512"])
    }

    /// A cover the server doesn't have doesn't keep the rest from coming.
    func testOneCoverFailingDoesntHoldUpTheRest() async throws {
        try store.queueDownloads([10, 20])
        await downloadCovers.fetchMissing()
        XCTAssertFalse(covers.isKept(.file(10), version: "f1", size: 512))
        XCTAssertTrue(covers.isKept(.book(1), version: "b1", size: 256))
        XCTAssertTrue(covers.isKept(.file(20), version: "f1", size: 512))
    }

    /// Several asking at once, as each Download queued and the sync do,
    /// fetch each cover once.
    func testAskingAtOnceFetchesOnce() async throws {
        try store.queueDownloads([20])
        let downloadCovers = downloadCovers!
        await withTaskGroup(of: Void.self) { group in
            for _ in 0..<4 { group.addTask { await downloadCovers.fetchMissing() } }
        }
        XCTAssertEqual(StubCoverServer.requests.count, 2)
    }

    /// Another account takes over: nothing more is fetched for this one.
    func testStoppedFetchesNothing() async throws {
        try store.queueDownloads([20])
        await downloadCovers.stop()
        await downloadCovers.fetchMissing()
        XCTAssertEqual(StubCoverServer.requests, [])
    }

    /// With the server gone, the rest wait for the next sync rather than
    /// each finding that out.
    func testLosingTheServerStopsIt() async throws {
        try store.queueDownloads([10, 20, 30])
        StubCoverServer.goDown()
        await downloadCovers.fetchMissing()
        XCTAssertEqual(StubCoverServer.requests.count, 1)
    }
}
