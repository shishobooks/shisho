import os
import ShishoAPI
import UIKit
import XCTest
@testable import Shisho

/// A server that has every cover but File 10's, and keeps what it was asked.
/// It never finishes File 11's, and answers nothing once it's down.
private final class StubCoverServer: URLProtocol {
    private static let asked = OSAllocatedUnfairLock<[String]>(initialState: [])
    private static let checked = OSAllocatedUnfairLock(initialState: 0)
    private static let down = OSAllocatedUnfairLock(initialState: false)
    private static let held = OSAllocatedUnfairLock<String?>(initialState: nil)
    private static let cover = UIGraphicsImageRenderer(size: CGSize(width: 2, height: 3)).pngData { context in
        UIColor.red.setFill()
        context.fill(CGRect(x: 0, y: 0, width: 2, height: 3))
    }

    static func reset() {
        asked.withLock { $0 = [] }
        checked.withLock { $0 = 0 }
        down.withLock { $0 = false }
        held.withLock { $0 = nil }
    }

    static func goDown() { down.withLock { $0 = true } }
    static func comeBack() { down.withLock { $0 = false } }
    /// Keeps the cover at path waiting for its answer until `release`.
    static func hold(_ path: String) { held.withLock { $0 = path } }
    static func release() { held.withLock { $0 = nil } }
    /// How often it was asked which server it is.
    static var checks: Int { checked.withLock { $0 } }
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
            while Self.held.withLock({ $0 == url.path }) { usleep(5000) }
        } else if url.path.hasSuffix("/mobile/server") {
            Self.checked.withLock { $0 += 1 }
        }
        guard !Self.down.withLock({ $0 }) else {
            client?.urlProtocol(self, didFailWithError: URLError(.cannotConnectToHost))
            return
        }
        guard url.path != "/mobile/files/11/cover" else {
            client?.urlProtocol(self, didFailWithError: URLError(.timedOut))
            return
        }
        guard !url.path.hasSuffix("/mobile/server") else {
            let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": "application/json"])!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(#"{"instance_id":"one"}"#.utf8))
            client?.urlProtocolDidFinishLoading(self)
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
    private let clock = OSAllocatedUnfairLock(initialState: Date(timeIntervalSince1970: 1_000_000))

    override func setUpWithError() throws {
        StubCoverServer.reset()
        store = try temporaryStore()
        let account = UUID().uuidString
        addTeardownBlock {
            StubCoverServer.release()
            AccountData(accountID: account).removeFolders()
        }
        let client = APIClient(baseURL: URL(string: "https://shisho.test")!, credential: "c", protocolClasses: [StubCoverServer.self])
        covers = CoverCache(client: client, accountID: account, renderKey: "1")
        downloadCovers = DownloadCovers(client: client, store: store, covers: covers, gridSize: 256,
                                        now: { [clock] in clock.withLock { $0 } })
        try store.startOverIfNeeded()
        try apply([#"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"#,
                   book(1), book(2), book(3)], cursor: 4)
    }

    /// A Book with an ebook, whose cover is its own, and an audiobook with
    /// none unless it's given.
    private func book(_ id: Int, fileCover: String = "f1", audiobookCover: String = "") -> String {
        """
        {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
         "files":[{"id":\(id * 10),"file_type":"epub","file_role":"main","size_bytes":5,"cover_version":"\(fileCover)"},
                  {"id":\(id * 10 + 1),"file_type":"m4b","file_role":"main","size_bytes":5,"cover_version":"\(audiobookCover)"}],"cover_version":"b1"}}
        """
    }

    /// Waits for the server to be asked for the cover at path.
    private static func waitUntilAsked(for path: String) async throws {
        let deadline = Date().addingTimeInterval(15)
        while !StubCoverServer.requests.contains(where: { $0.hasPrefix(path + " ") }) {
            guard Date() < deadline else { return XCTFail("\(path) was never asked for") }
            try await Task.sleep(for: .milliseconds(5))
        }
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
    /// each finding that out, and none counts as the server not having it.
    func testLosingTheServerStopsIt() async throws {
        try store.queueDownloads([10, 20, 30])
        StubCoverServer.goDown()
        await downloadCovers.fetchMissing()
        XCTAssertEqual(StubCoverServer.requests.count, 1)
        // The failed request may have it checked too, apart from the run.
        XCTAssertLessThanOrEqual(StubCoverServer.checks, 2, "the server is asked once whether it's there, not for every cover")
    }

    /// The server last heard not to answer may be back: it's asked first,
    /// so a cover that was never asked for doesn't count as failing.
    func testAServerFoundBackIsAskedForEveryCover() async throws {
        try store.queueDownloads([20])
        StubCoverServer.goDown()
        await downloadCovers.fetchMissing()
        StubCoverServer.comeBack()
        await downloadCovers.fetchMissing()
        XCTAssertTrue(covers.isKept(.file(20), version: "f1", size: 512))
        XCTAssertTrue(covers.isKept(.book(2), version: "b1", size: 256))
    }

    /// A cover that times out marks the server unreachable, and asking it
    /// brings the app back online, which syncs, which asks for covers
    /// again: one that keeps timing out waits longer each time, or that
    /// would never end.
    func testACoverThatKeepsFailingWaitsBeforeItsAskedForAgain() async throws {
        try apply([book(1, audiobookCover: "a1")], cursor: 5)
        try store.queueDownloads([20, 11])
        let asked = { StubCoverServer.requests.count { $0.hasPrefix("/mobile/files/11/cover ") } }
        await downloadCovers.fetchMissing()
        XCTAssertTrue(covers.isKept(.file(20), version: "f1", size: 512), "it doesn't keep the rest from coming")
        await downloadCovers.fetchMissing()
        XCTAssertEqual(asked(), 1)

        clock.withLock { $0 += 61 }
        await downloadCovers.fetchMissing()
        XCTAssertEqual(asked(), 2)
        clock.withLock { $0 += 61 }
        await downloadCovers.fetchMissing()
        XCTAssertEqual(asked(), 2, "longer each time")

        try apply([book(1, audiobookCover: "a2")], cursor: 6)
        await downloadCovers.fetchMissing()
        XCTAssertEqual(asked(), 3, "another cover is asked for at once")
    }

    /// What's downloaded while many covers are being fetched, as after the
    /// update that began keeping them, comes before the rest of those.
    func testADownloadQueuedDuringARunComesNext() async throws {
        try store.queueDownloads([20, 30])
        StubCoverServer.hold("/mobile/files/30/cover")
        let downloadCovers = downloadCovers!
        let run = Task { await downloadCovers.fetchMissing() }
        try await Self.waitUntilAsked(for: "/mobile/files/30/cover")

        try apply([book(4)], cursor: 5)
        try store.queueDownloads([40])
        let asking = Task { await downloadCovers.fetchMissing() }
        while await !downloadCovers.again { try await Task.sleep(for: .milliseconds(5)) }
        StubCoverServer.release()
        await asking.value
        XCTAssertTrue(covers.isKept(.file(40), version: "f1", size: 512), "asking waits for what it asked for")
        await run.value
        XCTAssertEqual(StubCoverServer.requests.map { $0.components(separatedBy: " ")[0] },
                       ["/mobile/files/30/cover", "/mobile/files/40/cover", "/mobile/books/4/cover",
                        "/mobile/books/3/cover", "/mobile/files/20/cover", "/mobile/books/2/cover"])
    }

    /// A cover on its way when the account goes isn't written back into its
    /// folders after they're deleted.
    func testStoppingKeepsWhatWasOnItsWayFromBeingKept() async throws {
        try store.queueDownloads([20])
        StubCoverServer.hold("/mobile/files/20/cover")
        let downloadCovers = downloadCovers!
        let run = Task { await downloadCovers.fetchMissing() }
        try await Self.waitUntilAsked(for: "/mobile/files/20/cover")
        await downloadCovers.stop()
        StubCoverServer.release()
        await run.value
        XCTAssertFalse(covers.isKept(.file(20), version: "f1", size: 512))
        XCTAssertEqual(StubCoverServer.requests.count, 1)
    }

    /// A cover gone from disk that's still in memory, as when another
    /// version's pruned it, is put back.
    func testACoverOnlyInMemoryIsKept() async throws {
        try store.queueDownloads([20])
        await downloadCovers.fetchMissing()
        _ = await covers.image(.file(20), version: "f0", size: 512)
        XCTAssertFalse(covers.isKept(.file(20), version: "f1", size: 512))
        await downloadCovers.fetchMissing()
        XCTAssertTrue(covers.isKept(.file(20), version: "f1", size: 512))
    }

    /// Queuing a File, by any way of asking for it, fetches its covers while
    /// it's on its way.
    @MainActor
    func testQueuingAFileFetchesItsCovers() async throws {
        let account = Account(id: "test-\(UUID().uuidString)", addresses: [URL(string: "https://shisho.test")!], username: "u", userID: 1,
                              deviceID: "me", serverVersion: "dev", thumbnailRenderKey: "1", capabilities: [], signedOut: false,
                              instanceID: "")
        let session = try AccountSession(account: account, credential: "c", onCapabilities: { _ in }, protocolClasses: [StubCoverServer.self])
        addTeardownBlock { @MainActor in
            session.downloads.stop()
            AccountData(accountID: account.id).remove()
        }
        await session.client.checkServer()
        try session.store.startOverIfNeeded()
        let page = #"{"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}},\#(book(2))],"cursor":3}"#
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(page.utf8)))
        XCTAssertTrue(session.downloads.download([20]))
        try await Self.waitUntilAsked(for: "/mobile/books/2/cover")
        XCTAssertTrue(session.covers.isKept(.file(20), version: "f1", size: 512))
    }
}
