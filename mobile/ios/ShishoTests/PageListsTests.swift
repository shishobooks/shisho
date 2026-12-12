import os
import ShishoAPI
import XCTest
@testable import Shisho

/// A server whose File 10 can't be read, and whose File 20 lists two pages;
/// it answers anything else with an empty 204, and keeps what each asked.
private final class StubPageServer: URLProtocol {
    private static let asked = OSAllocatedUnfairLock<[String]>(initialState: [])

    static func reset() { asked.withLock { $0 = [] } }
    static var requests: [String] { asked.withLock { $0 } }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let url = request.url!
        Self.asked.withLock { $0.append(url.path + (url.query.map { "?" + $0 } ?? "")) }
        let (status, body): (Int, String) = switch url.path {
        case "/mobile/files/10/pages": (500, #"{"error":{"code":"internal_error","message":"unreadable"}}"#)
        case "/mobile/files/20/pages": (200, #"{"pages":["1.jpg","2.jpg"]}"#)
        default: (204, "")
        }
        let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// Fetching the pages of downloaded CBZs from a server that lists them apart
/// from the feed (`page_lists`).
final class PageListsTests: XCTestCase {
    private var store: CatalogStore!
    private var client: APIClient!

    override func setUpWithError() throws {
        StubPageServer.reset()
        store = try temporaryStore()
        client = APIClient(baseURL: URL(string: "https://shisho.test")!, credential: "c", protocolClasses: [StubPageServer.self])
        let comic = { (id: Int) in
            """
            {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Comic \(id)","sort_title":"Comic \(id)",
             "files":[{"id":\(id * 10),"file_type":"cbz","file_role":"main","size_bytes":5,"page_count":2,"pages":[]}],"cover_version":"1"}}
            """
        }
        let library = #"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Comics","cover_aspect_ratio":"book"}}"#
        try store.startOverIfNeeded()
        try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self,
                                                   from: Data(#"{"entries":[\#(library),\#(comic(1)),\#(comic(2))],"cursor":3}"#.utf8)))
        try store.queueDownloads([10, 20])
    }

    private func needing() throws -> [Int] {
        try store.pool.read(CatalogStore.filesNeedingPageLists).map(\.fileID)
    }

    /// A File the server can't read is tried again later, and doesn't keep
    /// the Files after it from getting their lists.
    func testOneFileFailingDoesntHoldUpTheRest() async throws {
        await PageLists(client: client, store: store) { [PageLists.capability] }.fetchMissing()
        XCTAssertEqual(StubPageServer.requests, ["/mobile/files/10/pages", "/mobile/files/20/pages"])
        XCTAssertEqual(try needing(), [10])
        let pages = try await store.pool.read { try CatalogStore.readingFile($0, fileID: 20)?.pages }
        XCTAssertEqual(pages, ["1.jpg", "2.jpg"])
    }

    /// A downloaded CBZ needs its list until it has one, and only from a
    /// server that lists them; the reader waits for a connection for it.
    func testADownloadedCBZNeedsItsListUntilItHasOne() async throws {
        let pageLists = PageLists(client: client, store: store) { [PageLists.capability] }
        let needs20 = await pageLists.needs(fileID: 20)
        let needs30 = await pageLists.needs(fileID: 30)
        XCTAssertTrue(needs20)
        XCTAssertFalse(needs30, "no such Download")
        let unlisted = await PageLists(client: client, store: store) { [] }.needs(fileID: 20)
        XCTAssertFalse(unlisted, "the feed sends the pages")
        await pageLists.ensure(fileID: 20)
        let stillNeeds = await pageLists.needs(fileID: 20)
        XCTAssertFalse(stillNeeds)
    }

    /// A server without it is never asked, as one from before it would
    /// answer with something else.
    func testAServerWithoutPageListsIsntAsked() async throws {
        await PageLists(client: client, store: store) { [] }.fetchMissing()
        XCTAssertEqual(StubPageServer.requests, [])
    }

    /// The feed is asked to leave pages out only of a server listing
    /// `page_lists`: an older one refuses a request field it doesn't know.
    func testTheFeedLeavesPagesOutOnlyWhereTheServerOffersIt() async throws {
        for listed in [[], [PageLists.capability]] {
            StubPageServer.reset()
            let pageLists = PageLists(client: client, store: store) { listed }
            // The stub's empty answer isn't a feed page; only what was asked
            // matters here.
            try? await SyncEngine(client: client, store: store, capabilities: { listed }, pageLists: pageLists).run()
            let feed = try XCTUnwrap(StubPageServer.requests.first { $0.hasPrefix("/mobile/changes") })
            XCTAssertEqual(feed.contains("without_pages=true"), !listed.isEmpty, "\(listed)")
        }
    }
}
