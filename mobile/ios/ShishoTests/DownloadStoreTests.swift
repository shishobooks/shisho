import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

extension CatalogStore {
    /// Records a finished transfer's row, without its file, as
    /// `DownloadCopies.publish` does.
    @discardableResult
    func markDownloaded(fileID: Int, sizeBytes: Int) throws -> UUID? {
        try pool.write { try CatalogStore.markDownloaded($0, fileID: fileID, sizeBytes: sizeBytes) }
    }
}

/// Downloads' rows in the account's database (ADR 0022): what can be
/// queued, what a finished transfer records, and which go when their File
/// leaves the catalog.
final class DownloadStoreTests: XCTestCase {
    private var store: CatalogStore!

    override func setUpWithError() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        try store.apply(page(#"{"entries":[\#(library),\#(book(1, files: [(10, "m4b", "main"), (11, "epub", "main"), (12, "pdf", "supplement")])),\#(book(2, files: [(20, "epub", "main"), (21, "cbr", "main")])),\#(book(3, files: [(30, "epub", "main")], series: false))],"cursor":3}"#))
    }

    private func page(_ json: String) throws -> Shishoapp.FeedResponse {
        try makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8))
    }

    private let library = #"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"#

    private func book(_ id: Int, files: [(Int, String, String)], series: Bool = true, sizes: [Int: Int] = [:]) -> String {
        let fileJSON = files.map {
            #"{"id":\#($0.0),"file_type":"\#($0.1)","file_role":"\#($0.2)","size_bytes":\#(sizes[$0.0] ?? $0.0 * 100),"display_name":"File \#($0.0)"}"#
        }.joined(separator: ",")
        let seriesJSON = series ? #"[{"series_id":1,"name":"Saga","sort_name":"Saga","number":\#(id)}]"# : "[]"
        return """
        {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
         "created_at":"2026-01-01T00:00:00Z","series":\(seriesJSON),"files":[\(fileJSON)],"cover_version":"\(id)-1"}}
        """
    }

    private func rows() throws -> [DownloadRow] {
        try store.pool.read(CatalogStore.downloads)
    }

    func testQueuesOnlyFilesItCanDownloadOnce() throws {
        // A File Type this version doesn't know, and one not in the catalog,
        // aren't queued.
        XCTAssertEqual(try store.queueDownloads([10, 21, 99]), [10])
        XCTAssertEqual(try store.queueDownloads([10, 11]), [11], "one already queued isn't queued again")
        XCTAssertEqual(try rows().map(\.fileID), [10, 11])
        XCTAssertEqual(try rows().first?.state, .queued)
        XCTAssertEqual(try rows().first?.sizeBytes, 1000, "the catalog's size, until it's downloaded")

        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 987))
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.state, .done)
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.sizeBytes, 987)
        XCTAssertEqual(try store.queueDownloads([10]), [], "a finished Download isn't downloaded again")

        try store.markDownloadFailed(fileID: 11, message: "gone")
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.error, "gone")
        XCTAssertEqual(try store.queueDownloads([11]), [11], "a failed one is tried again")
        let retried = try XCTUnwrap(store.pool.read { try CatalogStore.download($0, fileID: 11) })
        XCTAssertEqual(retried.state, .queued)
        XCTAssertNil(retried.error)
    }

    func testAFinishedTransferForARemovedDownloadIsntKept() throws {
        try store.queueDownloads([10])
        try store.deleteDownloads([10])
        XCTAssertNil(try store.markDownloaded(fileID: 10, sizeBytes: 5))
        XCTAssertEqual(try rows(), [])
    }

    /// A Book's update deletes and inserts its Files' rows again, which
    /// leaves its Downloads alone; a File gone from it, or the Book gone,
    /// orphans them.
    func testDownloadsWhoseFileLeftTheCatalogAreOrphaned() throws {
        try store.queueDownloads([10, 11, 20, 30])
        try store.apply(page(#"{"entries":[\#(book(1, files: [(10, "m4b", "main"), (12, "pdf", "supplement")]))],"cursor":5}"#))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads), [11])

        try store.apply(page(#"{"entries":[{"kind":"book","id":2,"deleted":true,"library_id":1}],"cursor":6}"#))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads).sorted(), [11, 20])

        // Losing the Library drops its Books.
        try store.reconcileAccess(Shishoapp.FeedAccess(libraryIds: [], listIds: []), force: true)
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads).sorted(), [10, 11, 20, 30])
    }

    /// A finished Download whose file is gone downloads again.
    func testRequeues() throws {
        try store.queueDownloads([10, 11])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 5))

        try store.requeueDownloads([10])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.state, .queued)
        XCTAssertEqual(try store.queueDownloads([10]), [], "already queued")
    }

    /// A File replaced on the server, which the catalog sees as a new size,
    /// downloads again; one whose bytes on the device differ from the
    /// catalog's size, but whose catalog size hasn't changed, doesn't.
    func testAReplacedFileDownloadsAgain() throws {
        try store.queueDownloads([10, 11])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 987))
        XCTAssertNotNil(try store.markDownloaded(fileID: 11, sizeBytes: 1100))
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [], "the catalog's size is the one it was queued at")

        try store.apply(page(#"{"entries":[\#(book(1, files: [(10, "m4b", "main"), (11, "epub", "main"), (12, "pdf", "supplement")], sizes: [10: 5000]))],"cursor":5}"#))
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [10])

        XCTAssertEqual(try store.requeueReplaced(), [10])
        let row = try XCTUnwrap(store.pool.read { try CatalogStore.download($0, fileID: 10) })
        XCTAssertEqual(row.state, .queued)
        XCTAssertEqual(row.sizeBytes, 5000)
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [], "queued at its new size")
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 4999))
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [])
    }

    /// A paused Download stays on its way, with what it has so far, and
    /// asking for it again, as the automatic rules do, doesn't start it.
    /// Only one on its way pauses.
    func testAPausedDownloadStaysPausedUntilResumed() throws {
        try store.queueDownloads([10, 11, 30])
        XCTAssertNotNil(try store.markDownloaded(fileID: 30, sizeBytes: 5))
        XCTAssertEqual(try store.pauseDownloads([10, 30, 99]), [10], "only one on its way")
        let paused = try XCTUnwrap(store.pool.read { try CatalogStore.download($0, fileID: 10) })
        XCTAssertEqual(paused.state, .queued)
        XCTAssertTrue(paused.paused)
        XCTAssertEqual(try store.pauseDownloads([10]), [], "already paused")
        XCTAssertEqual(try store.queueDownloads([10]), [], "asking again doesn't start it")
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.paused, true)
        XCTAssertEqual(try store.pool.read(CatalogStore.storedDownloads).first { $0.fileID == 10 }?.paused, true)
        XCTAssertEqual(try store.pool.read { try CatalogStore.bookDownloads($0, bookID: 1) }.files.first?.paused, true)

        XCTAssertEqual(try store.resumeDownloads([10, 11]), [10], "only one paused")
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.paused, false)
    }

    /// Stopping takes only Downloads still on its way, so one that arrived
    /// as Stop was confirmed stays.
    func testStoppingLeavesOneThatArrived() throws {
        try store.queueDownloads([10, 11, 30])
        XCTAssertNotNil(try store.markDownloaded(fileID: 30, sizeBytes: 5))
        XCTAssertEqual(try store.deleteQueuedDownloads([10, 30, 99]), [10])
        XCTAssertNil(try store.pool.read { try CatalogStore.download($0, fileID: 10) })
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 30) }?.state, .done)
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.state, .queued)
    }

    /// A paused Download keeps how far it got, which its ring shows, until
    /// it's paused further along or asked for afresh.
    func testAPausedDownloadKeepsHowFarItGot() throws {
        try store.queueDownloads([10, 11])
        try store.pauseDownloads([10, 11], fractions: [10: 0.4])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.pausedFraction, 0.4)
        XCTAssertNil(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.pausedFraction, "never running, nothing known")
        XCTAssertEqual(try store.pool.read { try CatalogStore.bookDownloads($0, bookID: 1) }.files.first { $0.fileID == 10 }?.pausedFraction, 0.4)
        XCTAssertEqual(try store.pool.read(CatalogStore.storedDownloads).first { $0.fileID == 10 }?.pausedFraction, 0.4,
                       "the Downloads tab shows it too")
        try store.resumeDownloads([10])
        try store.pauseDownloads([10])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.pausedFraction, 0.4,
                       "paused again before it ran, as far as before")
        try store.resumeDownloads([10])
        try store.pauseDownloads([10], fractions: [10: 0.7])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.pausedFraction, 0.7)
        try store.forgetPausedFraction(fileID: 10)
        XCTAssertNil(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.pausedFraction, "its transfer started over")
        // 11 is paused already, so it runs first to pause partway.
        try store.resumeDownloads([11])
        try store.pauseDownloads([11], fractions: [11: 0.3])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.pausedFraction, 0.3)
        try store.resumeDownloads([11])
        _ = try store.pool.write { try CatalogStore.markDownloaded($0, fileID: 11, sizeBytes: 1) }
        XCTAssertNil(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.pausedFraction,
                     "done, so a replacement queued later starts from nothing")
        try store.markDownloadFailed(fileID: 10, message: "gone")
        try store.queueDownloads([10])
        try store.pauseDownloads([10])
        XCTAssertNil(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.pausedFraction, "asked for afresh")
    }

    /// Paused is about a Download on its way: one that finishes anyway, as
    /// by opening it in the reader, or fails and is asked for again, isn't.
    func testFinishingOrFailingEndsThePause() throws {
        try store.queueDownloads([10, 11])
        try store.pauseDownloads([10, 11])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 5))
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 10) }?.paused, false)
        try store.markDownloadFailed(fileID: 11, message: "gone")
        XCTAssertEqual(try store.queueDownloads([11]), [11])
        XCTAssertEqual(try store.pool.read { try CatalogStore.download($0, fileID: 11) }?.paused, false)
    }

    func testASeriesDownloadsItsBooksFilesItKnows() throws {
        let files = try store.pool.read { try CatalogStore.downloadableFiles($0, seriesID: 1) }
        XCTAssertEqual(files, [10, 11, 12, 20], "supplements too, after their Book's main Files, and no File Type this version doesn't know")
        XCTAssertEqual(try store.pool.read { try CatalogStore.notDownloaded($0, fileIDs: files) }, 4)
        try store.queueDownloads(files)
        XCTAssertEqual(try store.pool.read { try CatalogStore.notDownloaded($0, fileIDs: files) }, 0)
        try store.markDownloadFailed(fileID: 20, message: "gone")
        XCTAssertEqual(try store.pool.read { try CatalogStore.notDownloaded($0, fileIDs: files) }, 1)
    }

    func testAListDownloadsItsBooks() throws {
        try store.apply(page("""
        {"entries":[{"kind":"list","id":7,"list":{"id":7,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":3,"username":"ann"},
         "permission":"viewer","books":[{"book_id":3,"sort_order":1,"added_at":"2026-01-02T00:00:00Z"}]}}],"cursor":8}
        """))
        XCTAssertEqual(try store.pool.read { try CatalogStore.downloadableFiles($0, listID: 7) }, [30])
    }

    /// A queued Download keeps the size it was queued at, and the tab says
    /// the catalog's, which is what the transfer counts against.
    func testAQueuedDownloadShowsTheCatalogsSize() throws {
        try store.queueDownloads([10])
        try store.apply(page(#"{"entries":[\#(book(1, files: [(10, "m4b", "main"), (11, "epub", "main"), (12, "pdf", "supplement")], sizes: [10: 5000]))],"cursor":5}"#))
        let stored = try XCTUnwrap(store.pool.read(CatalogStore.storedDownloads).first { $0.fileID == 10 })
        XCTAssertEqual(stored.sizeBytes, 1000, "the size it was queued at")
        XCTAssertEqual(stored.fileSizeBytes, 5000)
    }

    func testTheDownloadsTabListsEachWithItsBook() throws {
        try store.queueDownloads([10, 30])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 900))
        let stored = try store.pool.read(CatalogStore.storedDownloads)
        XCTAssertEqual(stored.map(\.fileID).sorted(), [10, 30])
        let audiobook = try XCTUnwrap(stored.first { $0.fileID == 10 })
        XCTAssertEqual(audiobook.book.title, "Book 1")
        XCTAssertEqual(audiobook.label, "File 10")
        XCTAssertEqual(audiobook.state, .done)
        XCTAssertEqual(DownloadManager.totalSize(stored), 900, "only finished Downloads take space")
    }
}

extension DownloadStoreTests {
    /// The Library's Downloaded filter and dimming, and the tab's badge,
    /// count only finished Downloads, and the badge only those on their way.
    func testWhatsDownloadedAndWhatsOnItsWay() throws {
        try store.queueDownloads([10, 20])
        XCTAssertNotNil(try store.markDownloaded(fileID: 20, sizeBytes: 5))
        XCTAssertEqual(try store.pool.read(CatalogStore.downloadedBookIDs), [2])
        XCTAssertEqual(try store.pool.read(CatalogStore.downloadingCount), 1)
        let filtered = try store.pool.read { try CatalogStore.books($0, libraryID: nil, filter: LibraryFilter(downloaded: true)) }
        XCTAssertEqual(filtered.map(\.id), [2])
    }

    /// Each Download's row says how far the user is: this device's place
    /// before the server's.
    func testTheDownloadsTabShowsProgress() throws {
        try store.queueDownloads([10, 11, 30])
        try store.apply(page(#"{"entries":[{"kind":"reading_position","id":11,"reading_position":{"file_id":11,"percentage":0.4,"occurred_at":"2026-01-01T00:00:00Z","source":"web_reader"}}],"cursor":4}"#))
        try store.recordPosition(fileID: 10, seconds: 0, percentage: 0.25, at: Date(), atEnd: false, sitting: nil)
        let stored = try store.pool.read(CatalogStore.storedDownloads)
        XCTAssertEqual(stored.first { $0.fileID == 10 }?.progress, 0.25)
        XCTAssertEqual(stored.first { $0.fileID == 11 }?.progress, 0.4)
        XCTAssertNil(stored.first { $0.fileID == 30 }?.progress)
    }
}

final class DownloadRulesTests: XCTestCase {
    /// The reader waits for a Download already transferring rather than
    /// start a second, but not one that can't move now, as one waiting for
    /// Wi-Fi: the reader downloads on any network.
    func testTheReaderJoinsOnlyATransferThatCanMove() {
        XCTAssertTrue(DownloadRules.joinsTransfer(running: true, wait: nil))
        XCTAssertFalse(DownloadRules.joinsTransfer(running: true, wait: .wifi))
        XCTAssertFalse(DownloadRules.joinsTransfer(running: true, wait: .connection))
        XCTAssertFalse(DownloadRules.joinsTransfer(running: false, wait: nil))
    }

    /// In front, iOS is handed only as many transfers as it runs, each
    /// File getting one before any gets a second; away, every one.
    func testHowManyTransfersIOSIsHanded() {
        // Three Files queued, none running: the first two start.
        XCTAssertEqual(DownloadRules.starts([(["a"], false), (["b"], false), (["c"], false)], running: 0, inFront: true), ["a", "b"])
        // One running: the next takes the place left.
        XCTAssertEqual(DownloadRules.starts([(["b"], false), (["c"], false)], running: 1, inFront: true), ["b"])
        XCTAssertEqual(DownloadRules.starts([(["c"], false)], running: 2, inFront: true), [])
        // One File of several Tracks takes both places, Track by Track.
        XCTAssertEqual(DownloadRules.starts([(["a1", "a2", "a3"], false)], running: 0, inFront: true), ["a1", "a2"])
        // A File with nothing running goes before another's next Track.
        XCTAssertEqual(DownloadRules.starts([(["a2", "a3"], true), (["b1", "b2"], false)], running: 1, inFront: true), ["b1"])
        XCTAssertEqual(DownloadRules.starts([(["a1", "a2"], false), (["b1"], false)], running: 0, inFront: true), ["a1", "b1"])
        // Away from the screen, every one.
        XCTAssertEqual(DownloadRules.starts([(["a2", "a3"], true), (["b1"], false), (["c"], false)], running: 2, inFront: false),
                       ["a2", "a3", "b1", "c"])
    }

    func testWiFiOnlyWaitsOffWiFi() {
        XCTAssertNil(DownloadRules.wait(wifiOnly: false, network: .cellular))
        XCTAssertNil(DownloadRules.wait(wifiOnly: true, network: .wifi))
        XCTAssertEqual(DownloadRules.wait(wifiOnly: true, network: .cellular), .wifi)
        XCTAssertEqual(DownloadRules.wait(wifiOnly: false, network: .offline), .connection)
        XCTAssertEqual(DownloadRules.wait(wifiOnly: true, network: .offline), .connection)
    }

    func testStatus() {
        let queued = DownloadRow(fileID: 1, fileType: "m4b", state: .queued, sizeBytes: 10, error: nil)
        XCTAssertEqual(DownloadRules.status(nil, running: false, progress: nil, wait: nil), .notDownloaded)
        XCTAssertEqual(DownloadRules.status(queued, running: true, progress: 0.5, wait: nil), .running(0.5))
        XCTAssertEqual(DownloadRules.status(queued, running: false, progress: nil, wait: .wifi), .waiting(.wifi))
        XCTAssertEqual(DownloadRules.status(queued, running: true, progress: 0.5, wait: .wifi), .waiting(.wifi),
                       "a transfer iOS holds off cellular waits for Wi-Fi")
        XCTAssertEqual(DownloadRules.status(queued, running: false, progress: nil, wait: nil), .waiting(.turn))
        let done = DownloadRow(fileID: 1, fileType: "m4b", state: .done, sizeBytes: 10, error: nil)
        XCTAssertEqual(DownloadRules.status(done, running: false, progress: nil, wait: .wifi), .downloaded)
        let failed = DownloadRow(fileID: 1, fileType: "m4b", state: .failed, sizeBytes: 10, error: "gone")
        XCTAssertEqual(DownloadRules.status(failed, running: false, progress: nil, wait: nil), .failed("gone"))
        var paused = queued
        paused.paused = true
        XCTAssertEqual(DownloadRules.status(paused, running: false, progress: nil, wait: nil), .paused(nil))
        paused.pausedFraction = 0.4
        XCTAssertEqual(DownloadRules.status(paused, running: true, progress: 0.5, wait: .wifi), .paused(0.4),
                       "paused by the user, whatever the network, and while its transfer stops, with how far it had got")

        XCTAssertEqual(DownloadRules.status(queued, running: false, progress: 0.4, wait: nil, pausing: true), .paused(0.4),
                       "just paused, before its row says so, it isn't taken for one waiting its turn")
        XCTAssertEqual(DownloadRules.status(queued, running: true, progress: 0.4, wait: .wifi, pausing: true), .paused(0.4))
        XCTAssertEqual(DownloadRules.status(done, running: false, progress: nil, wait: nil, pausing: true), .downloaded)
    }

    /// A finished transfer is the File only when it's a success that wasn't
    /// cut off; a resumed one's response is the 206 for the rest.
    func testChecksAFinishedTransfer() throws {
        let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try Data("12345".utf8).write(to: file)
        defer { try? FileManager.default.removeItem(at: file) }
        let url = URL(string: "https://shisho.example.com/mobile/files/1/download")!
        func response(_ status: Int, _ headers: [String: String]) -> HTTPURLResponse {
            HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1", headerFields: headers)!
        }

        XCTAssertNoThrow(try APIClient.checkDownloaded(file, response: response(200, ["Content-Length": "5", "Content-Type": "audio/mp4"])))
        XCTAssertNoThrow(try APIClient.checkDownloaded(file, response: response(206, ["Content-Length": "2", "Content-Type": "audio/mp4"])))
        XCTAssertThrowsError(try APIClient.checkDownloaded(file, response: response(200, ["Content-Length": "9", "Content-Type": "audio/mp4"]))) {
            XCTAssertEqual($0 as? APIError, .unreachable("The download stopped partway"))
        }
        XCTAssertThrowsError(try APIClient.checkDownloaded(file, response: response(200, ["Content-Length": "5", "Content-Type": "text/html"]))) {
            XCTAssertEqual($0 as? APIError, .blockedByProxy)
        }
        try Data(#"{"error":{"code":"not_found","message":"File not found"}}"#.utf8).write(to: file)
        XCTAssertThrowsError(try APIClient.checkDownloaded(file, response: response(404, ["Content-Type": "application/json"]))) {
            XCTAssertEqual($0 as? APIError, .server(status: 404, message: "File not found"))
        }
    }

    /// A transfer is at the address in use, at another the account lists,
    /// which is asked whether it still answers, or at one it no longer
    /// lists, which it leaves at once.
    func testWhichAddressATransferGoesTo() {
        let home = URL(string: "http://192.168.1.10:5173")!
        let away = URL(string: "https://example.com/shisho")!
        let root = URL(string: "https://example.com")!
        func download(_ base: String) -> URL { URL(string: base + "/mobile/files/1/download")! }

        XCTAssertEqual(DownloadRules.transferAddress(download("http://192.168.1.10:5173"), inUse: home, listed: [home, away]), .inUse)
        XCTAssertEqual(DownloadRules.transferAddress(download("https://example.com/shisho"), inUse: home, listed: [home, away]),
                       .listed(away))
        XCTAssertEqual(DownloadRules.transferAddress(download("https://example.com/shisho"), inUse: home, listed: [home]), .unlisted,
                       "an address removed from the account")
        XCTAssertEqual(DownloadRules.transferAddress(download("https://example.com/shisho"), inUse: root, listed: [away, root]),
                       .listed(away), "under the root's host, but at the address at its path")
        XCTAssertEqual(DownloadRules.transferAddress(download("https://example.com"), inUse: away, listed: [away, root]), .listed(root))
    }

    /// A transfer at another of the account's addresses moves to the one in
    /// use at once when another server answers there, and otherwise only
    /// when nothing came, even while its address was asked about, and the
    /// address didn't answer as the account's server: a slow answer never
    /// moves one getting through.
    func testWhenATransferLeavesItsAddress() {
        XCTAssertNotNil(DownloadRules.leaves(answer: .other, bytesCame: true), "another server, whatever came")
        XCTAssertNotNil(DownloadRules.leaves(answer: ServerAddresses.Answer.none, bytesCame: false), "silent, and nothing came")
        XCTAssertNil(DownloadRules.leaves(answer: ServerAddresses.Answer.none, bytesCame: true), "bytes came while it was asked")
        XCTAssertNil(DownloadRules.leaves(answer: .same, bytesCame: false), "the server's there, only slow")
        XCTAssertNil(DownloadRules.leaves(answer: nil, bytesCame: false), "not asked")
    }
}

final class DownloadWordsTests: XCTestCase {
    private func item(label: String = "Book", fileType: String = "m4b", status: String? = nil, progress: Double?) -> StoredDownload {
        StoredDownload(fileID: 1, book: BookSummary(id: 1, libraryID: 1, title: "Book", authors: "", coverVersion: "", coverAspectRatio: "book",
                                                    fileTypes: [fileType], status: status),
                       fileType: fileType, label: label, state: .done, sizeBytes: 1, error: nil, progress: progress)
    }

    /// A row names the File only when it isn't the Book's title, then its
    /// type and how far the user is, to help choose what to remove.
    func testARowSaysHowFarTheUserIs() {
        XCTAssertEqual(DownloadWords.facts(item(progress: nil)), "M4B · Not started")
        XCTAssertEqual(DownloadWords.facts(item(progress: 0.42)), "M4B · Listening \(0.42.formatted(.percent.precision(.fractionLength(0))))")
        XCTAssertEqual(DownloadWords.facts(item(label: "Unabridged", fileType: "epub", progress: 0.1)),
                       "Unabridged · EPUB · Reading \(0.1.formatted(.percent.precision(.fractionLength(0))))")
        XCTAssertEqual(DownloadWords.facts(item(progress: 0.999)), "M4B · Finished")
        XCTAssertEqual(DownloadWords.facts(item(status: "read", progress: nil)), "M4B · Finished", "marked read")
    }

    /// A Download underway says how big the File is after how far it's got.
    func testADownloadUnderwaySaysItsSize() {
        let percent = 0.42.formatted(.percent.precision(.fractionLength(0)))
        let size = NoBreak.spaces(FileFacts.size(180_000_000)) // on one line
        XCTAssertEqual(DownloadWords.status(.running(0.42), sizeBytes: 180_000_000), "Downloading · \(percent) of\u{00A0}\(size)")
        XCTAssertEqual(DownloadWords.status(.running(nil), sizeBytes: 180_000_000), "Downloading", "a size alone would read as what arrived")
        XCTAssertEqual(DownloadWords.status(.running(0.42), sizeBytes: 0), "Downloading · \(percent)", "a size the catalog doesn't know")
        XCTAssertEqual(DownloadWords.status(.running(0.42)), "Downloading · \(percent)")
        XCTAssertEqual(DownloadWords.status(.waiting(.wifi), sizeBytes: 180_000_000), "Waiting for Wi-Fi")
        XCTAssertEqual(DownloadWords.status(.paused(0.42), sizeBytes: 180_000_000), "Paused · \(percent) of\u{00A0}\(size)", "with how far it got")
        XCTAssertEqual(DownloadWords.status(.paused(0.42)), "Paused · \(percent)")
        XCTAssertEqual(DownloadWords.status(.paused(nil), sizeBytes: 180_000_000), "Paused")
    }

    /// The stop button says how far a Download has got, or why it waits.
    func testTheStopButtonsValue() {
        XCTAssertEqual(DownloadWords.progress(.running(0.42)), 0.42.formatted(.percent.precision(.fractionLength(0))))
        XCTAssertEqual(DownloadWords.progress(.waiting(.wifi)), "Waiting for Wi-Fi")
        XCTAssertEqual(DownloadWords.progress(.running(nil)), "Downloading")
    }
}

/// A Book finished before the update that keeps when it was first seen
/// finished still counts, so a Download left behind goes.
final class FinishedSeenMigrationTests: XCTestCase {
    func testAFinishAlreadyOnTheDeviceCounts() throws {
        let path = try temporaryDatabasePath()
        let queue = try DatabaseQueue(path: path)
        try CatalogStore.migrator.migrate(queue, upTo: "v7")
        try queue.write { db in
            for (id, outcome) in [(7, "finished"), (8, "abandoned")] {
                try db.execute(sql: """
                    INSERT INTO synced_read_throughs (id, book_id, end_day, outcome, paused, generation, ended_seen_at)
                    VALUES (?, 1, '2026-12-01', ?, 0, 0, 100)
                    """, arguments: [id, outcome])
            }
        }
        try queue.close()

        let updated = try temporaryStore(path: path)
        XCTAssertEqual(try updated.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM synced_read_throughs WHERE finished_seen_at = 100") }, [7])
    }
}

/// The manager's rules for Downloads already on the device: Remove when
/// finished, which the Maestro flow reaches only through the player, and a
/// File the server replaced.
@MainActor
final class DownloadManagerTests: XCTestCase {
    private var session: AccountSession!
    private var removeWhenFinished = false
    private var removeWhenFinishedSince = 0.0

    override func setUp() async throws {
        removeWhenFinished = DownloadSettings.removeWhenFinished
        removeWhenFinishedSince = DownloadSettings.removeWhenFinishedSince
        let missing = FileManager.default.temporaryDirectory.appendingPathComponent("no-server-\(UUID().uuidString)", isDirectory: true)
        let account = Account(id: "test-\(UUID().uuidString)", addresses: [missing], username: "u", userID: 1,
                              deviceID: "me", serverVersion: "dev", thumbnailRenderKey: "", capabilities: [], signedOut: false,
                              instanceID: "")
        session = try AccountSession(account: account, credential: "credential") { _ in }
        try session.store.startOverIfNeeded()
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}},
         {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"m4b","file_role":"main","size_bytes":3},{"id":11,"file_type":"epub","file_role":"main","size_bytes":3},
           {"id":12,"file_type":"epub","file_role":"supplement","size_bytes":3}]}}],
         "cursor":2}
        """.utf8)))
    }

    override func tearDown() async throws {
        DownloadSettings.removeWhenFinished = removeWhenFinished
        DownloadSettings.removeWhenFinishedSince = removeWhenFinishedSince
        session.downloads.stop()
        AccountData(accountID: session.account.id).remove()
    }

    /// A finished Download on the device, as a transfer leaves it.
    private func downloaded(_ fileID: Int, _ fileType: String) throws -> URL {
        try session.store.queueDownloads([fileID])
        XCTAssertNotNil(try session.downloads.copies.publish(fileID: fileID, from: transferred("abc")))
        return session.downloads.location(fileID: fileID, fileType: fileType)
    }

    /// What the feed brings as Book 1's Read-through begins or ends, here or
    /// anywhere else.
    private func readThrough(_ id: Int = 7, _ outcome: String = "finished", endDay: String = "2026-12-23") throws {
        let end = outcome == "underway" ? "" : "\"end_day\":\"\(endDay)\","
        try apply(#"{"kind":"read_through","id":\#(id),"read_through":{"id":\#(id),"book_id":1,\#(end)"outcome":"\#(outcome)","paused":false}}"#)
    }

    private func apply(_ entry: String) throws {
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[\(entry)],"cursor":\(try session.store.syncState().cursor + 1)}
        """.utf8)))
    }

    private func turnOnRemoveWhenFinished() {
        session.downloads.removeWhenFinished = false
        session.downloads.removeWhenFinished = true
    }

    private var onDevice: [Int] { [10, 11, 12].filter { session.downloads.localFile(fileID: $0) != nil } }

    /// Every File goes, the supplement too, whatever day it was finished.
    func testAFinishedBooksDownloadsAreRemoved() throws {
        turnOnRemoveWhenFinished()
        let audiobook = try downloaded(10, "m4b")
        _ = try downloaded(12, "epub")
        try session.store.queueDownloads([11])
        try readThrough(7, "underway")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10, 12], "still being read")

        try readThrough(7, endDay: "2026-01-02")
        XCTAssertEqual(onDevice, [10, 12], "until the sync that brings it is done")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [])
        XCTAssertFalse(FileManager.default.fileExists(atPath: audiobook.path))
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.downloads($0) }.map(\.fileID), [], "nor is one on its way wanted")
    }

    /// Turning the setting on removes nothing finished before then.
    func testFinishedDownloadsAreRemovedOnlyWithTheSettingOn() throws {
        _ = try downloaded(10, "m4b")
        session.downloads.removeWhenFinished = false
        try readThrough()
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10])

        turnOnRemoveWhenFinished()
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10])
        try readThrough(8)
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [], "finished again since")
    }

    /// Downloaded after it was finished, or not Read now: being read again,
    /// on To Read, a Reference, or given up on since.
    func testADownloadStillWantedIsKept() throws {
        turnOnRemoveWhenFinished()
        try readThrough()
        _ = try downloaded(10, "m4b")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10], "downloaded after it was finished")
        try readThrough(endDay: "2026-01-02")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10], "a new date for the same finish isn't a new one")

        try readThrough(8)
        for wanted in [#""to_read_position":1,"reference":false"#, #""to_read_position":null,"reference":true"#] {
            try apply(#"{"kind":"user_book","id":1,"user_book":{"book_id":1,\#(wanted)}}"#)
            session.downloads.removeFinished(reading: nil, playing: nil)
            XCTAssertEqual(onDevice, [10], wanted)
        }
        try apply(#"{"kind":"user_book","id":1,"deleted":true}"#)
        try readThrough(9, "abandoned")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10], "given up on since")
        try readThrough(9, "underway")
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10], "being read again")
    }

    /// The reader's pages read the File, and going back from the end undoes
    /// an automatic finish, so a Book open in it stays, whichever File is
    /// open, until a sync after the reader closes.
    func testABookOpenInTheReaderIsKeptUntilItCloses() throws {
        turnOnRemoveWhenFinished()
        _ = try downloaded(10, "m4b")
        _ = try downloaded(11, "epub")
        try readThrough()
        session.downloads.removeFinished(reading: 1, playing: nil)
        XCTAssertEqual(onDevice, [10, 11])
        XCTAssertTrue(session.downloads.waitingForReader)

        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [])
        XCTAssertFalse(session.downloads.waitingForReader)
    }

    /// A Book playing stays, whose later Tracks still open, until the sync
    /// pausing it asks for.
    func testABookPlayingIsKeptUntilItStops() throws {
        turnOnRemoveWhenFinished()
        _ = try downloaded(10, "m4b")
        try readThrough()
        session.downloads.removeFinished(reading: nil, playing: 1)
        XCTAssertEqual(onDevice, [10])
        XCTAssertFalse(session.downloads.waitingForReader)
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [])
    }

    /// A place still to send may undo the finish, as going back from the end
    /// just before closing the reader does.
    func testABookWithAPlaceToSendIsKept() throws {
        turnOnRemoveWhenFinished()
        _ = try downloaded(10, "m4b")
        try readThrough()
        try session.store.pool.write { db in
            try db.execute(sql: "INSERT INTO journal (event_id, type, at, payload, file_id) VALUES ('e', 'reading_position', 1, '{}', 11)")
        }
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10])
        try session.store.pool.write { try $0.execute(sql: "DELETE FROM journal") }
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [])
    }

    /// An account's first copy brings finishes from before this device,
    /// which can come after their Book was downloaded.
    func testAFinishTheFirstCopyBringsIsntNew() throws {
        turnOnRemoveWhenFinished()
        _ = try downloaded(10, "m4b")
        // Each page here is the feed's last, which ends the first copy.
        func copying() throws {
            try session.store.pool.write { try $0.execute(sql: "UPDATE sync_state SET starting_over = 1, first_copy = 1") }
        }
        try copying()
        try readThrough()
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [10])
        try readThrough(8, "underway")
        try copying()
        try readThrough(8)
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertEqual(onDevice, [], "one it saw underway is")
    }

    /// A File the server replaced downloads again, and the copy on the
    /// device still plays and opens until the new one arrives, offline too.
    func testAReplacedFilesCopyStaysUsableUntilTheNewOneArrives() throws {
        _ = try downloaded(10, "m4b")
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"m4b","file_role":"main","size_bytes":5000},{"id":11,"file_type":"epub","file_role":"main","size_bytes":3},
           {"id":12,"file_type":"epub","file_role":"supplement","size_bytes":3}]}}],"cursor":3}
        """.utf8)))
        XCTAssertEqual(try session.store.requeueReplaced(), [10])
        XCTAssertNotNil(session.downloads.localFile(fileID: 10))
        // Still on the device for the Library's filter and dimming.
        XCTAssertEqual(try session.store.pool.read(CatalogStore.downloadedBookIDs), [1])

        // Finished meanwhile, with Remove when finished on, it goes,
        // replacement and all.
        turnOnRemoveWhenFinished()
        try readThrough()
        session.downloads.removeFinished(reading: nil, playing: nil)
        XCTAssertNil(session.downloads.localFile(fileID: 10))
        XCTAssertNil(try session.store.pool.read { try CatalogStore.download($0, fileID: 10) })
    }

    /// A file a transfer, or an open's download, leaves, to put in a File's
    /// place.
    private func transferred(_ text: String) throws -> URL {
        let url = try temporaryFolder().appendingPathComponent("transferred")
        try Data(text.utf8).write(to: url)
        return url
    }

    /// The copy an open downloads with `fetchNow`.
    private func fetched(_ fileID: Int, _ text: String = "old") throws -> UUID {
        let fetched = try session.downloads.copies.publishFetched(fileID: fileID, from: transferred(text))
        guard case .published(_, let copy) = fetched else { return try XCTUnwrap(nil, "not put in place: \(fetched)") }
        return copy
    }

    /// A copy a background transfer put in place while an open downloaded
    /// the same File is the one it opens, and it isn't written over.
    func testAnOpenUsesACopyATransferPutThereFirst() throws {
        try session.store.queueDownloads([11])
        XCTAssertNotNil(try session.downloads.copies.publish(fileID: 11, from: transferred("transfer")))
        let url = session.downloads.location(fileID: 11, fileType: "epub")
        XCTAssertEqual(try session.downloads.copies.publishFetched(fileID: 11, from: transferred("fetched")), .found(url))
        XCTAssertEqual(try contents(11), "transfer")
    }

    /// An open's download is put in place over a background transfer the
    /// server refused meanwhile, and over a finished one whose file is gone.
    func testAnOpenPublishesOverAFailedOrMissingCopy() throws {
        try session.store.queueDownloads([10, 11])
        try session.store.markDownloadFailed(fileID: 11, message: "refused")
        guard case .published = try session.downloads.copies.publishFetched(fileID: 11, from: transferred("fetched")) else {
            return XCTFail("a failed Download takes the open's copy")
        }
        XCTAssertEqual(try contents(11), "fetched")

        XCTAssertNotNil(try session.store.markDownloaded(fileID: 10, sizeBytes: 3))
        guard case .published = try session.downloads.copies.publishFetched(fileID: 10, from: transferred("fetched")) else {
            return XCTFail("a finished Download whose file is gone takes the open's copy")
        }
        XCTAssertEqual(try contents(10), "fetched")
    }

    func testAnOpenOfAFileNotInTheCatalogKeepsNothing() throws {
        XCTAssertEqual(try session.downloads.copies.publishFetched(fileID: 99, from: transferred("fetched")), .unknown)
        XCTAssertNil(try session.store.pool.read { try CatalogStore.download($0, fileID: 99) })
    }

    /// Rolls back the next transaction as it commits, as a full disk would.
    private final class CommitVeto: TransactionObserver, Sendable {
        struct Vetoed: Error {}
        func observes(eventsOfKind eventKind: DatabaseEventKind) -> Bool { true }
        func databaseDidChange(with event: DatabaseEvent) {}
        func databaseWillCommit() throws { throw Vetoed() }
        func databaseDidCommit(_ db: Database) {}
        func databaseDidRollback(_ db: Database) {}
    }

    /// A copy put in place whose row then fails to save gives its place back
    /// to the copy before, which the row still names.
    func testACopyWhoseRowDoesntSaveGivesItsPlaceBack() throws {
        let copy = try fetched(11)
        try replaceTheEbook()
        let veto = CommitVeto()
        session.store.pool.writeWithoutTransaction { $0.add(transactionObserver: veto, extent: .nextTransaction) }
        XCTAssertThrowsError(try session.downloads.copies.publish(fileID: 11, from: transferred("new")))
        XCTAssertEqual(try contents(11), "old")
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.download($0, fileID: 11) }?.copy, copy)
    }

    /// An open finding a transfer's copy in place leaves its Download as it
    /// is, a replacement that failed included.
    func testAnOpenFindingACopyLeavesItsDownloadAsItIs() throws {
        _ = try fetched(11)
        try replaceTheEbook()
        try session.store.markDownloadFailed(fileID: 11, message: "refused")
        let url = session.downloads.location(fileID: 11, fileType: "epub")
        XCTAssertEqual(try session.downloads.copies.publishFetched(fileID: 11, from: transferred("fetched")), .found(url))
        let row = try XCTUnwrap(session.store.pool.read { try CatalogStore.download($0, fileID: 11) })
        XCTAssertEqual(row.state, .failed)
        XCTAssertEqual(row.error, "refused")
    }

    /// A File that left the catalog while an open downloaded it gets no
    /// copy, even with its Download's row not removed yet.
    func testAnOpenOfAFileThatLeftTheCatalogKeepsNothing() throws {
        try session.store.queueDownloads([11])
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"m4b","file_role":"main","size_bytes":3},
           {"id":12,"file_type":"epub","file_role":"supplement","size_bytes":3}]}}],"cursor":3}
        """.utf8)))
        XCTAssertEqual(try session.downloads.copies.publishFetched(fileID: 11, from: transferred("fetched")), .unknown)
        XCTAssertFalse(FileManager.default.fileExists(atPath: session.downloads.location(fileID: 11, fileType: "epub").path))
    }

    /// A copy that can't be put in place leaves the one there, and its row,
    /// as they were.
    func testACopyThatCantBePutInPlaceLeavesTheOldOne() throws {
        _ = try fetched(11)
        try replaceTheEbook()
        let missing = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        XCTAssertThrowsError(try session.downloads.copies.publish(fileID: 11, from: missing))
        XCTAssertEqual(try contents(11), "old")
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.download($0, fileID: 11) }?.replacing, true)
    }

    /// The server replaces the ebook, File 11, which queues its Download
    /// again with its copy still in place.
    private func replaceTheEbook() throws {
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"m4b","file_role":"main","size_bytes":3},{"id":11,"file_type":"epub","file_role":"main","size_bytes":5000},
           {"id":12,"file_type":"epub","file_role":"supplement","size_bytes":3}]}}],"cursor":3}
        """.utf8)))
        XCTAssertEqual(try session.store.requeueReplaced(), [11])
    }

    private func contents(_ fileID: Int) throws -> String? {
        try session.downloads.localFile(fileID: fileID).map { try String(contentsOf: $0, encoding: .utf8) }
    }

    /// A copy an open downloaded that won't open goes with its Download, so
    /// Try Again downloads it again.
    func testACopyAnOpenFetchedThatWontOpenGoes() throws {
        let copy = try fetched(11)
        XCTAssertEqual(try contents(11), "old")
        session.downloads.discard(fileID: 11, copy: copy)
        XCTAssertNil(session.downloads.localFile(fileID: 11))
        XCTAssertFalse(FileManager.default.fileExists(atPath: session.downloads.location(fileID: 11, fileType: "epub").path))
        XCTAssertNil(try session.store.pool.read { try CatalogStore.download($0, fileID: 11) })
    }

    /// A replacement a transfer put in the File's place after the open
    /// downloaded its copy, and before that copy failed to open, stays.
    func testANewerCopyPutThereMeanwhileStays() throws {
        let copy = try fetched(11)
        try replaceTheEbook()
        XCTAssertNotNil(try session.downloads.copies.publish(fileID: 11, from: transferred("new")))
        session.downloads.discard(fileID: 11, copy: copy)
        XCTAssertEqual(try contents(11), "new")
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.download($0, fileID: 11) }?.state, .done)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: session.downloads.folder.path).sorted(), ["11.epub"],
                       "the copy it replaced isn't kept once its row is saved")
    }

    /// A Download removed and made again since has a copy of its own, which
    /// an older open's failure leaves.
    func testACopyMadeAgainAfterARemovalStays() throws {
        let copy = try fetched(11)
        session.downloads.remove([11])
        _ = try fetched(11, "again")
        session.downloads.discard(fileID: 11, copy: copy)
        XCTAssertEqual(try contents(11), "again")
    }

    /// What a transfer carries on from holds the address it was made
    /// against, so at another address the File starts over (#1127), and
    /// what's left from before addresses were kept with it is not used.
    func testATransferCarriesOnOnlyAtTheAddressItStartedAt() throws {
        let folder = session.downloads.folder
        let home = URL(string: "http://192.168.1.20:8080/mobile/files/11/download")!
        let away = URL(string: "https://books.example.com/mobile/files/11/download")!
        DownloadResume.save(Data("resume".utf8), TransferKey(fileID: 11), madeAt: home, in: folder)
        XCTAssertNil(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: away))
        XCTAssertNil(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: home), "used once, even when it wasn't used")

        DownloadResume.save(Data("resume".utf8), TransferKey(fileID: 11), madeAt: home, in: folder)
        XCTAssertEqual(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: home), Data("resume".utf8))

        DownloadResume.save(Data("resume".utf8), TransferKey(fileID: 11), madeAt: nil, in: folder)
        XCTAssertNil(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: home))
    }

    /// What a transfer stopped with names the bytes it received, which iOS
    /// keeps in the app's temporary folder: data that goes unused takes
    /// them with it, so a Download moved to another address or removed
    /// leaves no partial copy behind.
    func testUnusedResumeDataTakesItsBytesWithIt() throws {
        let folder = session.downloads.folder
        let home = URL(string: "http://192.168.1.20:8080/mobile/files/11/download")!
        let away = URL(string: "https://books.example.com/mobile/files/11/download")!
        func resumeData() throws -> (Data, URL) {
            let partial = FileManager.default.temporaryDirectory.appendingPathComponent("CFNetworkDownload_\(UUID().uuidString).tmp")
            try Data("partial".utf8).write(to: partial)
            // Where iOS puts them, rather than a test folder; gone after,
            // whatever the test finds.
            addTeardownBlock { try? FileManager.default.removeItem(at: partial) }
            // As iOS archives it.
            let archiver = NSKeyedArchiver(requiringSecureCoding: false)
            archiver.encode(["NSURLSessionResumeInfoTempFileName": partial.lastPathComponent,
                             "NSURLSessionResumeBytesReceived": 7] as NSDictionary, forKey: "NSKeyedArchiveRootObjectKey")
            archiver.finishEncoding()
            return (archiver.encodedData, partial)
        }

        var (data, partial) = try resumeData()
        DownloadResume.save(data, TransferKey(fileID: 11), madeAt: home, in: folder)
        XCTAssertEqual(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: home), data)
        XCTAssertTrue(FileManager.default.fileExists(atPath: partial.path), "kept for the transfer to carry on from")
        try FileManager.default.removeItem(at: partial)

        (data, partial) = try resumeData()
        DownloadResume.save(data, TransferKey(fileID: 11), madeAt: home, in: folder)
        XCTAssertNil(DownloadResume.take(TransferKey(fileID: 11), in: folder, at: away))
        XCTAssertFalse(FileManager.default.fileExists(atPath: partial.path), "at another address")

        (data, partial) = try resumeData()
        DownloadResume.save(data, TransferKey(fileID: 11), madeAt: home, in: folder)
        DownloadResume.prune(fileID: 11, keeping: [], in: folder)
        XCTAssertFalse(FileManager.default.fileExists(atPath: partial.path), "with the Download removed")

        let removed = AccountData(accountID: UUID().uuidString)
        try FileManager.default.createDirectory(at: removed.downloadsFolder, withIntermediateDirectories: true)
        addTeardownBlock { removed.removeFolders() }
        (data, partial) = try resumeData()
        DownloadResume.save(data, TransferKey(fileID: 11), madeAt: home, in: removed.downloadsFolder)
        removed.removeFolders()
        XCTAssertFalse(FileManager.default.fileExists(atPath: partial.path), "with the account removed")

        let other = FileManager.default.temporaryDirectory.appendingPathComponent("shisho-\(UUID().uuidString).tmp")
        try Data("mine".utf8).write(to: other)
        defer { try? FileManager.default.removeItem(at: other) }
        let archiver = NSKeyedArchiver(requiringSecureCoding: false)
        archiver.encode(["NSURLSessionResumeInfoTempFileName": other.lastPathComponent] as NSDictionary, forKey: "NSKeyedArchiveRootObjectKey")
        archiver.finishEncoding()
        DownloadResume.discard(archiver.encodedData)
        XCTAssertTrue(FileManager.default.fileExists(atPath: other.path), "only a file iOS named for a transfer")
    }

    /// A transfer carried on from its data has the bytes iOS kept for it
    /// already, so a resumed Track's progress starts there rather than at
    /// none until its first report.
    func testResumeDataSaysHowMuchItCarriesOnFrom() throws {
        let partial = FileManager.default.temporaryDirectory.appendingPathComponent("CFNetworkDownload_\(UUID().uuidString).tmp")
        try Data("partial".utf8).write(to: partial)
        addTeardownBlock { try? FileManager.default.removeItem(at: partial) }
        let archiver = NSKeyedArchiver(requiringSecureCoding: false)
        archiver.encode(["NSURLSessionResumeInfoTempFileName": partial.lastPathComponent] as NSDictionary, forKey: "NSKeyedArchiveRootObjectKey")
        archiver.finishEncoding()
        XCTAssertEqual(DownloadResume.keptBytes(archiver.encodedData), 7)

        try FileManager.default.removeItem(at: partial)
        XCTAssertNil(DownloadResume.keptBytes(archiver.encodedData), "its bytes gone")
        XCTAssertNil(DownloadResume.keptBytes(Data("resume".utf8)), "data it can't read")
    }

    /// A Track waiting for a place, as when its File resumes beside another
    /// Download, counts the bytes kept for it without its data being used.
    func testAWaitingTracksKeptBytesCountWithoutTakingItsData() throws {
        let folder = try temporaryFolder()
        // Where iOS keeps a stopped transfer's bytes, named as it names them.
        let partial = FileManager.default.temporaryDirectory.appendingPathComponent("CFNetworkDownload_\(UUID().uuidString).tmp")
        try Data("partial".utf8).write(to: partial)
        addTeardownBlock { try? FileManager.default.removeItem(at: partial) }
        let archiver = NSKeyedArchiver(requiringSecureCoding: false)
        archiver.encode(["NSURLSessionResumeInfoTempFileName": partial.lastPathComponent] as NSDictionary, forKey: "NSKeyedArchiveRootObjectKey")
        archiver.finishEncoding()
        let key = TransferKey(fileID: 10, track: "01.mp3")
        DownloadResume.save(archiver.encodedData, key, madeAt: nil, in: folder)

        XCTAssertEqual(DownloadResume.keptBytes(key, in: folder), 7)
        XCTAssertTrue(DownloadResume.has(key, in: folder), "its data is still there to carry on from")
        XCTAssertNil(DownloadResume.keptBytes(TransferKey(fileID: 10, track: "02.mp3"), in: folder), "none kept")
    }

    /// A replacement still on its way when the copy fails to open keeps
    /// going: only the copy that won't open goes, and the new one is kept
    /// when it arrives.
    func testAReplacementOnItsWayKeepsGoing() throws {
        let copy = try fetched(11)
        try replaceTheEbook()
        // What the replacement's transfer carries on from, which stopping
        // the transfer drops.
        let request = URL(string: "https://shisho.test/mobile/files/11/download")!
        DownloadResume.save(Data("resume".utf8), TransferKey(fileID: 11), madeAt: request, in: session.downloads.folder)
        session.downloads.discard(fileID: 11, copy: copy)
        XCTAssertNotNil(DownloadResume.take(TransferKey(fileID: 11), in: session.downloads.folder, at: request), "its transfer isn't stopped")
        XCTAssertNil(session.downloads.localFile(fileID: 11))
        XCTAssertFalse(FileManager.default.fileExists(atPath: session.downloads.location(fileID: 11, fileType: "epub").path))
        let row = try XCTUnwrap(session.store.pool.read { try CatalogStore.download($0, fileID: 11) }, "still wanted")
        XCTAssertEqual(row.state, .queued)
        XCTAssertFalse(row.replacing, "with no copy on the device meanwhile")
        XCTAssertEqual(try session.store.pool.read(CatalogStore.downloadedBookIDs), [])

        XCTAssertNotNil(try session.downloads.copies.publish(fileID: 11, from: transferred("new")))
        XCTAssertEqual(try contents(11), "new")
    }

    /// A Download that was never finished has no copy to use, whatever is in
    /// its place on disk.
    func testAQueuedDownloadHasNoCopyYet() throws {
        try session.store.queueDownloads([11])
        let url = session.downloads.location(fileID: 11, fileType: "epub")
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data("abc".utf8).write(to: url)
        XCTAssertNil(session.downloads.localFile(fileID: 11))
    }
}
