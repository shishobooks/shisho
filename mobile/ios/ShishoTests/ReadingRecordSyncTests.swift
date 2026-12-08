import GRDB
import os
import ShishoAPI
import XCTest
@testable import Shisho

/// A server that takes in every journal event, and whose feed brings the
/// Read-through 11 of Book 1 once places of it arrive, and its deletion once
/// that does. It keeps the types of each batch it takes in. While failing,
/// every request fails with that error instead, or only the journal's,
/// and it keeps the types of each batch that failed too.
private final class StubReadThroughServer: URLProtocol {
    private struct State {
        var batches: [[String]] = []
        var made = false
        var deleted = false
        var cursor = 10
        var failing: URLError.Code?
        var journalOnly = false
        var failedBatches: [[String]] = []
        var underway = false
    }

    private static let state = OSAllocatedUnfairLock(initialState: State())

    static func reset() { state.withLock { $0 = State() } }
    static var batches: [[String]] { state.withLock { $0.batches } }
    static var failedBatches: [[String]] { state.withLock { $0.failedBatches } }
    /// Its feed brings Read-through 11 underway, as places that don't
    /// reach the end make it, and its deletion resets the Book's places.
    static func leaveUnderway() { state.withLock { $0.underway = true } }
    static func fail(_ code: URLError.Code?, journalOnly: Bool = false) {
        state.withLock { ($0.failing, $0.journalOnly) = (code, journalOnly) }
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let url = request.url!
        if let code = Self.state.withLock({ $0.journalOnly && url.path != "/mobile/journal" ? nil : $0.failing }) {
            if url.path == "/mobile/journal" {
                let sent = Self.body(of: request)
                let events = (try? JSONSerialization.jsonObject(with: sent) as? [String: Any])?["events"] as? [[String: Any]] ?? []
                let types = events.compactMap { $0["type"] as? String }
                Self.state.withLock { $0.failedBatches.append(types) }
            }
            client?.urlProtocol(self, didFailWithError: URLError(code))
            return
        }
        let (status, body): (Int, String)
        switch url.path {
        case "/mobile/journal":
            let sent = Self.body(of: request)
            let events = (try? JSONSerialization.jsonObject(with: sent) as? [String: Any])?["events"] as? [[String: Any]] ?? []
            let types = events.compactMap { $0["type"] as? String }
            let ids = events.compactMap { $0["id"] as? String }
            Self.state.withLock { state in
                state.batches.append(types)
                if types.contains("reading_position") { state.made = true }
                if types.contains("read_through_delete") { state.deleted = true }
            }
            let results = ids.map { "{\"id\":\"\($0)\",\"result\":\"accepted\"}" }.joined(separator: ",")
            (status, body) = (200, "{\"results\":[\(results)],\"clock_offset_seconds\":0}")
        case "/mobile/changes":
            let entries: String = Self.state.withLock { state in
                state.cursor += 1
                if state.deleted {
                    let reset = state.underway ? #",{"kind":"reading_position","id":10,"deleted":true}"# : ""
                    return #"{"kind":"read_through","id":11,"deleted":true}"# + reset
                }
                guard state.made else { return "" }
                let day = CatalogStore.day(Date(timeIntervalSince1970: 1_800_000_000))
                let end = state.underway ? "" : "\"end_day\":\"\(day)\","
                return """
                {"kind":"read_through","id":11,"read_through":{"id":11,"book_id":1,"begin_day":"\(day)",\(end)
                 "outcome":"\(state.underway ? "underway" : "finished")","paused":false}}
                """
            }
            let cursor = Self.state.withLock { $0.cursor }
            (status, body) = (200, "{\"entries\":[\(entries)],\"cursor\":\(cursor),\"has_more\":false,\"start_over\":false}")
        default:
            (status, body) = (404, #"{"error":{"code":"not_found","message":"no"}}"#)
        }
        let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}

    /// A request's body, which reaches a URLProtocol as a stream.
    private static func body(of request: URLRequest) -> Data {
        if let body = request.httpBody { return body }
        guard let stream = request.httpBodyStream else { return Data() }
        stream.open()
        defer { stream.close() }
        var data = Data()
        var buffer = [UInt8](repeating: 0, count: 4096)
        while stream.hasBytesAvailable {
            let read = stream.read(&buffer, maxLength: buffer.count)
            guard read > 0 else { break }
            data.append(buffer, count: read)
        }
        return data
    }
}

/// The reading record while the journal is being sent: deleting a
/// Read-through the server hasn't confirmed, whose making events were sent,
/// are being sent, or came from reading, and events the server takes in
/// whose journal row a later one replaced meanwhile.
final class ReadingRecordSyncTests: XCTestCase {
    private var path = ""
    private var store: CatalogStore!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private var cursor = 2

    override func setUpWithError() throws {
        path = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".sqlite").path
        store = try CatalogStore(path: path)
        try store.startOverIfNeeded()
        try bringCatalog()
    }

    /// The library and its three Books, a File each.
    private func bringCatalog() throws {
        let books = (1...3).map { id in
            """
            {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":\(id * 10),"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":600}]}}
            """
        }.joined(separator: ",")
        try bring("""
        {"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},\(books)
        """)
    }

    /// Opens the account's database again, as a relaunch does.
    private func relaunch() throws {
        store = try CatalogStore(path: path)
    }

    /// A feed page with entries.
    private func bring(_ entries: String) throws {
        cursor += 1
        let json = "{\"entries\":[\(entries)],\"cursor\":\(cursor)}"
        _ = try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8)))
    }

    private func readThrough(_ id: Int, book: Int = 1, begin: String?, end: String? = nil, outcome: String) -> String {
        let begin = begin.map { "\"begin_day\":\"\($0)\"," } ?? ""
        let end = end.map { "\"end_day\":\"\($0)\"," } ?? ""
        return """
        {"kind":"read_through","id":\(id),"read_through":{"id":\(id),"book_id":\(book),\(begin)\(end)"outcome":"\(outcome)","paused":false}}
        """
    }

    private func deleted(_ id: Int) -> String {
        "{\"kind\":\"read_through\",\"id\":\(id),\"deleted\":true}"
    }

    /// The server's answer to the batch sent.
    private func answer(_ sent: [JournalRow], _ result: Shishoapp.JournalResultKind) throws {
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: result, reason: "") }, sent: sent,
                                      capabilities: "")
    }

    /// Sends what the journal would send now, and the server takes it in.
    @discardableResult
    private func sync(_ result: Shishoapp.JournalResultKind = .accepted) throws -> [JournalRow] {
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        try answer(sent, result)
        return sent
    }

    /// The feed caught up after everything taken in so far.
    private func caughtUp() throws {
        try store.feedCaughtUp(since: Date().addingTimeInterval(1))
    }

    private func history() throws -> [HistoryEntry] {
        try store.pool.read { try CatalogStore.history($0) }
    }

    private func journalTypes() throws -> [String] {
        try store.pool.read { try String.fetchAll($0, sql: "SELECT type FROM journal ORDER BY seq") }
    }

    /// The Read-through deletes waiting in the journal, by what they name.
    private func deletes() throws -> [Shishoapp.JournalReadThroughDeletePayload] {
        try store.pool.read { db in
            try Data.fetchAll(db, sql: "SELECT payload FROM journal WHERE type = 'read_through_delete' ORDER BY seq").map {
                try makeShishoDecoder().decode(Shishoapp.JournalReadThroughDeletePayload.self, from: $0)
            }
        }
    }

    private func status(_ book: Int) throws -> String? {
        try store.pool.read { try CatalogStore.standing($0, bookID: book) }.status
    }

    /// Listens to Book 1 offline from its start: past the few seconds that
    /// start it, and on to its end, which finishes it, unless finish is
    /// false.
    private func listen(finish: Bool = true, from start: Date? = nil) throws {
        let start = start ?? now
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: start, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: start.addingTimeInterval(12), atEnd: false,
                                 sitting: sitting)
        if finish {
            try store.recordPosition(fileID: 10, seconds: 590, percentage: 0.98, at: start.addingTimeInterval(20), atEnd: true,
                                     sitting: sitting)
        }
    }

    private var today: String { CatalogStore.day(now) }

    // MARK: - A Read-through whose start is being sent

    func testDeletingAReadThroughWhileItsStartIsSentDeletesItOnceTheFeedBringsIt() throws {
        try store.record(.start(book: 1), at: now)
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)
        XCTAssertTrue(try history().isEmpty, "gone at once")
        XCTAssertNil(try status(1))

        try relaunch()
        try answer(sent, .accepted)
        XCTAssertTrue(try history().isEmpty)
        try bring(readThrough(7, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty, "the server's Read-through doesn't come back")
        XCTAssertEqual(try deletes().map(\.readThroughId), [7], "deleted by the id the feed brought")
        XCTAssertEqual(try deletes().map(\.bookId), [nil])

        try sync()
        try bring(deleted(7))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [])
    }

    func testDeletingAnOfflineMarkAsReadWhileItsSentDeletesItOnceTheFeedBringsIt() throws {
        try store.record(.finish(book: 1), at: now)
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)
        XCTAssertTrue(try history().isEmpty)

        try answer(sent, .accepted)
        try relaunch()
        try bring(readThrough(9, begin: nil, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [9])
    }

    func testDeletingAReadThroughWhoseStartsAnswerWasLostDeletesItWhenTheResendIsADuplicate() throws {
        try store.record(.start(book: 1), at: now)
        // Sent, and the server makes the Read-through, but its answer never
        // comes.
        _ = try store.pendingJournal(capabilities: "", limit: 500)
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)

        // The next sync pulls first, then sends the start again.
        try bring(readThrough(7, begin: today, outcome: "underway"))
        XCTAssertTrue(try history().isEmpty, "hidden while the start's answer is awaited")
        try sync(.duplicate)
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [7], "the server took the start in before the pull brought 7")
    }

    func testAnOlderReadThroughsPlacesTakenInDontLetAnotherDevicesStartBeDeleted() throws {
        // A listen the server took in, which the feed hasn't brought yet.
        try listen()
        try sync()
        try store.record(.start(book: 1), at: now.addingTimeInterval(60))
        // The start is sent, and its answer never comes.
        _ = try store.pendingJournal(capabilities: "", limit: 500)
        let id = try XCTUnwrap(history().first { $0.outcome == "underway" }?.id)
        try store.record(.deleteReadThrough(id: id), at: now.addingTimeInterval(70))

        // The web started the Book meanwhile, so the server starts none for
        // the start sent again, and takes it in.
        try bring(readThrough(11, begin: today, end: today, outcome: "finished") + "," + readThrough(30, begin: today, outcome: "underway"))
        try sync()
        try caughtUp()
        XCTAssertEqual(Set(try history().map(\.id)), [11, 30], "the web's start stays")
        XCTAssertEqual(try journalTypes(), [])
    }

    func testAStartRefusedAfterItsReadThroughWasDeletedLeavesNothing() throws {
        try store.record(.start(book: 1), at: now)
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)
        try answer(sent, .refused)
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [], "nothing left to delete")
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM pending_read_through_deletes") }, 0)
    }

    func testDeletingAReadThroughWhoseStartWasTakenInDeletesItOnceTheFeedBringsIt() throws {
        try store.record(.start(book: 1), at: now)
        try sync()
        let id = try XCTUnwrap(history().first?.id)
        XCTAssertLessThan(id, 0, "the feed hasn't brought it yet")
        try store.record(.deleteReadThrough(id: id), at: now)
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.bookId), [nil], "never by its Book")

        try bring(readThrough(7, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [7])
    }

    // MARK: - A Read-through reading made

    func testDeletingAnOfflineListenFinishedByItsPositionsDeletesItOnceTheFeedBringsIt() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        XCTAssertEqual(entry.outcome, "finished")
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        XCTAssertTrue(try history().isEmpty, "gone at once")
        XCTAssertNil(try status(1))

        try relaunch()
        XCTAssertTrue(try history().isEmpty, "and after a relaunch")
        // The places are sent; the delete waits for the id.
        let sent = try sync()
        XCTAssertEqual(sent.map(\.type), ["reading_position", "reading_position"])
        XCTAssertEqual(try journalTypes(), ["read_through_delete"])
        XCTAssertTrue(try history().isEmpty)

        try relaunch()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])

        try sync()
        try bring(deleted(11))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [])
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM journal_applied") }, 0)
    }

    func testDeletingAListenUnderwayDeletesItOnceTheFeedBringsIt() throws {
        try listen(finish: false)
        let entry = try XCTUnwrap(history().first)
        XCTAssertEqual(entry.outcome, "underway")
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        XCTAssertTrue(try history().isEmpty)
        XCTAssertNil(try status(1), "not underway any more")
        XCTAssertEqual(try deletes().map(\.bookId), [nil], "never by its Book")

        try sync()
        try bring(readThrough(12, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [12])
    }

    func testDeletingAListenWhosePositionsWereTakenInDeletesItOnceTheFeedBringsIt() throws {
        try listen()
        try sync()
        let entry = try XCTUnwrap(history().first)
        XCTAssertLessThan(entry.id, 0, "the feed hasn't brought it yet")
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        XCTAssertTrue(try history().isEmpty)

        try relaunch()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testADeleteWhoseEventsMadeNoReadThroughIsDropped() throws {
        // As when the Book was marked Reference on the web first, where
        // reading starts and finishes nothing (ADR 0028).
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [], "nothing to delete")
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM pending_read_through_deletes") }, 0)
    }

    func testAnotherDevicesReadThroughOfTheBookIsntTheOneDeleted() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        // The web started the Book on another day meanwhile.
        try bring(readThrough(30, begin: "2027-03-01", outcome: "underway") + "," + readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30])
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testTwoReadThroughsThatBothMatchAreLeftForTheUser() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        try bring(readThrough(30, begin: today, end: today, outcome: "finished") + "," + readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertEqual(Set(try history().map(\.id)), [11, 30], "neither is surely the one deleted")
        XCTAssertEqual(try journalTypes(), [])
    }

    func testTheOnlyReadThroughTheFeedBringsIsDeletedOnlyOnTheDeletedOnesDays() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        try bring(readThrough(11, begin: today, end: "2027-03-02", outcome: "finished"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [11], "it ended on another day, so it may not be the one deleted")
        XCTAssertEqual(try journalTypes(), [])
    }

    func testAWebFinishBeforeTheListenIsTakenInIsntDeleted() throws {
        // The web marks the Book read before the phone syncs, so the
        // server takes the places in without making a Read-through of them.
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        try bring(readThrough(30, begin: nil, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30], "the web's finish stays")
        XCTAssertEqual(try journalTypes(), [])
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM pending_read_through_deletes") }, 0)
    }

    func testAWebStartTheFeedBroughtBeforeTheListenIsTakenInIsntDeleted() throws {
        // The web starts the Book the same day; the sync pulls it before it
        // sends the places, which carry on the web's Read-through.
        try listen(finish: false)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try bring(readThrough(30, begin: today, outcome: "underway"))
        try sync()
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30], "the web's start stays")
        XCTAssertEqual(try journalTypes(), [])
    }

    func testAWebStartAfterTheListenIsTakenInLeavesTheListenToDelete() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        // The web starts the Book again the same day once the places made
        // their Read-through.
        try bring(readThrough(11, begin: today, end: today, outcome: "finished") + "," + readThrough(30, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30])
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testAReadThroughTheFeedBringsWhileItsDeleteWaitsForItsIDStaysHidden() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        // The sync's pull brings the Read-through, a page before the one that ends it.
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        XCTAssertTrue(try history().isEmpty, "hidden while the sync runs")
        XCTAssertNil(try status(1))
        try bring(readThrough(30, begin: "2027-03-01", outcome: "underway"))
        XCTAssertEqual(try history().map(\.id), [30], "one on other days can't be the one deleted")
        XCTAssertEqual(try status(1), "currently_reading")

        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30])
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testReadThroughsHiddenForADeleteShowAgainWhenItsDropped() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try sync()
        try bring(readThrough(30, begin: today, end: today, outcome: "finished"))
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        XCTAssertTrue(try history().isEmpty, "either could be the one deleted")

        try caughtUp()
        XCTAssertEqual(Set(try history().map(\.id)), [11, 30], "neither is surely the one deleted")
        XCTAssertEqual(try journalTypes(), [])
    }

    // MARK: - A phone in another time zone than the server's days

    // The phone is in Chicago because the scheme runs the tests with TZ set
    // to it (project.yml). Setting NSTimeZone.default here wouldn't do: the
    // app reads TimeZone.current, which doesn't follow it.

    /// 22:30 on 2027-01-14 in Chicago, which is 2027-01-15 in UTC.
    private let chicagoEvening = Date(timeIntervalSince1970: 1_799_987_400)

    func testDeletingAnEveningListenDeletesTheReadThroughTheServerDatedInUTC() throws {
        // A user with no time zone set, whose days the server keeps in UTC.
        XCTAssertEqual(CatalogStore.day(chicagoEvening), "2027-01-14")
        try listen(from: chicagoEvening)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: chicagoEvening.addingTimeInterval(30))
        try sync()
        try bring(readThrough(11, begin: "2027-01-15", end: "2027-01-15", outcome: "finished"))
        XCTAssertTrue(try history().isEmpty, "hidden while the sync runs")
        try caughtUp()
        XCTAssertTrue(try history().isEmpty, "it doesn't come back")
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testDeletingAListenDeletesTheReadThroughTheServerDatedInTheUsersTimeZone() throws {
        // The user's setting is Tokyo, where 10:00 in Chicago is the next day.
        try saveEmptyStats(zone: "Asia/Tokyo")
        let morning = Date(timeIntervalSince1970: 1_800_028_800)
        XCTAssertEqual(CatalogStore.day(morning), "2027-01-15")
        try listen(from: morning)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: morning.addingTimeInterval(30))
        try sync()
        try bring(readThrough(11, begin: "2027-01-16", end: "2027-01-16", outcome: "finished"))
        XCTAssertTrue(try history().isEmpty, "hidden while the sync runs")
        try caughtUp()
        XCTAssertTrue(try history().isEmpty, "it doesn't come back")
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testAWebFinishOnTheServersDayIsntDeletedForAnEveningListen() throws {
        XCTAssertEqual(CatalogStore.day(chicagoEvening), "2027-01-14")
        try listen(from: chicagoEvening)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: chicagoEvening.addingTimeInterval(30))
        try sync()
        try bring(readThrough(30, begin: nil, end: "2027-01-15", outcome: "finished"))
        XCTAssertEqual(try history().map(\.id), [30], "a finish with no begin day isn't the listen")
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30], "the web's finish stays")
        XCTAssertEqual(try journalTypes(), [])
    }

    /// 10:00 on 2027-01-15 in Chicago, which is 2027-01-16 in Tokyo.
    private let chicagoMorning = Date(timeIntervalSince1970: 1_800_028_800)

    /// The day each status event in the journal carries.
    private func eventDays() throws -> [String] {
        try store.pool.read { db in
            try Data.fetchAll(db, sql: "SELECT payload FROM journal WHERE type IN ('read_through_start', 'read_through_finish') ORDER BY seq")
                .map { try makeShishoDecoder().decode(Shishoapp.JournalBookPayload.self, from: $0).day }
        }
    }

    func testAStatusChangeNotSentYetShowsTheDayTheServerWillDateItInTheUsersZone() throws {
        try saveEmptyStats(zone: "Asia/Tokyo", set: true)
        XCTAssertEqual(CatalogStore.day(chicagoMorning), "2027-01-15")
        try store.record(.start(book: 1), at: chicagoMorning)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-16")
        try store.record(.finish(book: 1), at: chicagoMorning.addingTimeInterval(60))
        XCTAssertEqual(try history().first?.endDay, "2027-01-16")
        XCTAssertEqual(try eventDays(), ["2027-01-15", "2027-01-15"], "the events still carry the phone's own day")
    }

    func testWithNoZoneSetAStatusChangeNotSentYetShowsThePhonesDay() throws {
        try saveEmptyStats(zone: "UTC", set: false)
        XCTAssertEqual(CatalogStore.day(chicagoEvening), "2027-01-14")
        try store.record(.start(book: 1), at: chicagoEvening)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-14")
    }

    func testWithNoZoneSetAListenNotSentYetShowsTheServersUTCDay() throws {
        try saveEmptyStats(zone: "UTC", set: false)
        try listen(from: chicagoEvening)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-15")
        XCTAssertEqual(try history().first?.endDay, "2027-01-15")
    }

    func testAStatusChangeShowsItsNewDayOnceStatsBringTheUsersZone() throws {
        try store.record(.start(book: 1), at: chicagoMorning)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-15", "before any Stats, the phone's own day")
        try saveEmptyStats(zone: "Asia/Tokyo", set: true)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-16")
        try saveEmptyStats(zone: "Asia/Tokyo", set: false)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-15", "a zone no longer chosen")
    }

    func testAServerThatDoesntSayWhetherTheZoneWasChosenHadAnyZoneButUTCChosen() throws {
        try saveEmptyStats(zone: "Asia/Tokyo", set: nil)
        try store.record(.start(book: 1), at: chicagoMorning)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-16")
        try saveEmptyStats(zone: "UTC", set: nil)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-15", "such a server answered UTC when the user chose none")
    }

    func testAStatusChangeFollowsTheZoneTheNewestCopyOfStatsBrings() throws {
        try saveEmptyStats(zone: "UTC", set: false, fetchedAt: Date().addingTimeInterval(-120))
        try saveEmptyStats(zone: "Asia/Tokyo", set: true, year: 2027)
        try store.record(.start(book: 1), at: chicagoMorning)
        XCTAssertEqual(try history().first?.beginDay, "2027-01-16", "the user chose Tokyo between the two copies")
    }

    func testAStatusEventThatCarriesNoDayShowsTheDayTheServerGivesIt() throws {
        let days = CatalogStore.ServerDays(chosen: nil, reading: try XCTUnwrap(TimeZone(identifier: "UTC")))
        XCTAssertEqual(days.status(chicagoEvening, ""), "2027-01-15", "the server dates it in UTC")
        XCTAssertEqual(days.status(chicagoEvening, "2027-01-14"), "2027-01-14")
    }

    func testAFinishDatedBeforeListeningBeganShowsTheEarlierPassTheServerRecords() throws {
        try endBeforeListeningBegan(.finish(book: 1), outcome: "finished")
    }

    func testADidNotFinishDatedBeforeListeningBeganShowsTheEarlierPassTheServerRecords() throws {
        try endBeforeListeningBegan(.abandon(book: 1), outcome: "abandoned")
    }

    func testAnEndOfFilePlaceFromBeforeAStartThatDayFinishesNothing() throws {
        try store.record(.start(book: 1), at: now)
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now.addingTimeInterval(-60), percentage: 0.9)
        try store.recordPosition(fileID: 10, seconds: 590, percentage: 0.98, at: now.addingTimeInterval(-50), atEnd: true, sitting: sitting)
        XCTAssertEqual(try history().map(\.outcome), ["underway"], "the server's position update ends nothing begun since")
    }

    /// With no zone chosen, listening from a Chicago evening begins a
    /// Read-through on the next UTC day, so ending it minutes later on the
    /// phone's day ends an earlier pass, as the server's LateEnd does.
    private func endBeforeListeningBegan(_ change: ReadingChange, outcome: String) throws {
        try saveEmptyStats(zone: "UTC", set: false)
        try listen(finish: false, from: chicagoEvening)
        try store.record(change, at: chicagoEvening.addingTimeInterval(600))
        let entries = try history()
        XCTAssertEqual(entries.count, 2)
        let underway = try XCTUnwrap(entries.first { $0.outcome == "underway" }, "listening's stays underway")
        XCTAssertEqual(underway.beginDay, "2027-01-15")
        let ended = try XCTUnwrap(entries.first { $0.outcome == outcome })
        XCTAssertNil(ended.beginDay)
        XCTAssertEqual(ended.endDay, "2027-01-14")
    }

    // MARK: - A Read-through a status choice not sent yet made, which reading carried on

    func testDeletingAReadThroughAnUnsentStartBeganAndListeningFinishedStaysDeleted() throws {
        try store.record(.start(book: 1), at: now)
        try listen(from: now.addingTimeInterval(5))
        let entry = try XCTUnwrap(history().first)
        XCTAssertEqual(entry.outcome, "finished")
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(60))
        XCTAssertTrue(try history().isEmpty, "its places don't start it again")
        XCTAssertNil(try status(1))
        XCTAssertEqual(try journalTypes(), ["read_through_start", "reading_position", "reading_position", "read_through_delete"],
                       "the start goes, so the server makes the Read-through the delete then names")

        let sent = try sync()
        XCTAssertEqual(sent.map(\.type), ["read_through_start", "reading_position", "reading_position"])
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [11])
    }

    func testDeletingAnUnsentMarkAsReadListenedToAfterStaysDeleted() throws {
        try store.record(.finish(book: 1), at: now)
        try listen(from: now.addingTimeInterval(5))
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(60))
        XCTAssertTrue(try history().isEmpty, "its places don't start a Read-through of their own")
        XCTAssertEqual(try journalTypes(), ["read_through_finish", "reading_position", "reading_position", "read_through_delete"])

        try sync()
        try bring(readThrough(9, begin: nil, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try deletes().map(\.readThroughId), [9])
    }

    func testDeletingAnUnsentStartsReadThroughBeforeListeningStillDropsIt() throws {
        try store.record(.start(book: 1), at: now)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(1))
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [], "never sent, so nothing to delete")
    }

    // MARK: - Upgrading

    /// A Start sent before the update whose answer never came may have made
    /// its Read-through on the server, so deleting it waits for the feed.
    func testAnUpdateTreatsTheJournalAsSent() throws {
        let path = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".sqlite").path
        let queue = try DatabaseQueue(path: path)
        try CatalogStore.migrator.migrate(queue, upTo: "v3")
        try queue.write { db in
            try db.execute(sql: """
                INSERT INTO journal (event_id, type, at, payload, book_id) VALUES ('sent-before', 'read_through_start', ?, ?, 1)
                """, arguments: [now.timeIntervalSince1970, Data("{\"book_id\":1,\"day\":\"\(today)\"}".utf8)])
        }
        try queue.close()

        store = try CatalogStore(path: path)
        try store.pool.write { try CatalogStore.rebuildLayer($0) }
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now)
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), ["read_through_start", "read_through_delete"])
    }

    /// The Read-throughs made here before the update didn't keep when they
    /// began or ended, which a delete waiting for its id goes by in the
    /// user's time zone, so the update lays the record over again.
    func testAnUpdateKeepsWhenTheReadThroughsMadeHereBegan() throws {
        try openUpdated(killedAfterV4: false)
        let began = try store.pool.read { try Double.fetchOne($0, sql: "SELECT began_at FROM read_throughs") }
        XCTAssertEqual(began, now.timeIntervalSince1970)
    }

    func testAnUpdateKilledBeforeItsRebuildRebuildsOnTheNextLaunch() throws {
        try openUpdated(killedAfterV4: true)
        let began = try store.pool.read { try Double.fetchOne($0, sql: "SELECT began_at FROM read_throughs") }
        XCTAssertEqual(began, now.timeIntervalSince1970)
    }

    /// Opens a database made by a version before "v4", with a start made
    /// here, after the update; killedAfterV4 when the app was killed once
    /// "v4" ran, before anything after it.
    private func openUpdated(killedAfterV4: Bool) throws {
        let path = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".sqlite").path
        let queue = try DatabaseQueue(path: path)
        try CatalogStore.migrator.migrate(queue, upTo: "v3")
        try queue.write { db in
            try db.execute(sql: """
                INSERT INTO journal (event_id, type, at, payload, book_id) VALUES ('started-before', 'read_through_start', ?, ?, 1)
                """, arguments: [now.timeIntervalSince1970, Data("{\"book_id\":1,\"day\":\"\(today)\"}".utf8)])
            // As the layer held it then.
            try db.execute(sql: """
                INSERT INTO read_throughs (id, book_id, begin_day, outcome, paused, pending, ended_here, generation)
                VALUES (?, 1, ?, 'underway', FALSE, TRUE, FALSE, 0)
                """, arguments: [-db.lastInsertedRowID, today])
        }
        if killedAfterV4 {
            try CatalogStore.migrator.migrate(queue, upTo: "v4")
        }
        try queue.close()
        store = try CatalogStore(path: path)
    }

    func testReadingAgainAfterDeletingAListenUnderwayIsAReadThroughOfItsOwn() throws {
        try listen(finish: false)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try store.record(.start(book: 1), at: now.addingTimeInterval(40))
        XCTAssertEqual(try history().map(\.outcome), ["underway"])
        XCTAssertEqual(try status(1), "currently_reading")

        // Only the place goes first: the start waits behind the delete, so
        // the server doesn't take it for the Read-through it already has underway.
        let sent = try sync()
        XCTAssertEqual(sent.map(\.type), ["reading_position"])
        XCTAssertEqual(try journalTypes(), ["read_through_delete", "read_through_start"])
        try relaunch()
        try bring(readThrough(12, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.outcome), ["underway"])
        XCTAssertEqual(try deletes().map(\.readThroughId), [12])

        let next = try sync()
        XCTAssertEqual(next.map(\.type), ["read_through_delete", "read_through_start"])
        try bring(deleted(12) + "," + readThrough(13, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [13])
        XCTAssertEqual(try journalTypes(), [])
    }

    func testReadingAgainAfterDeletingAFinishedListenKeepsTheNewReadThrough() throws {
        try listen()
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        try store.record(.start(book: 1), at: now.addingTimeInterval(40))
        XCTAssertEqual(try history().map(\.outcome), ["underway"])
        try sync()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        try sync()
        try bring(deleted(11) + "," + readThrough(12, begin: today, outcome: "underway"))
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [12])
    }

    /// A copy of Reading Stats with nothing in it, fetched a minute ago,
    /// from a server that keeps the user's days in zone, and says whether
    /// the user chose it unless set is nil.
    private func saveEmptyStats(zone: String = "UTC", set: Bool? = false, year: Int? = nil,
                                fetchedAt: Date = Date().addingTimeInterval(-60)) throws {
        let chosen = set.map { "\"time_zone_set\":\($0)," } ?? ""
        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"year":\(year.map(String.init) ?? "null"),"years":[],"time_zone":"\(zone)",\(chosen)"totals":{"finished":0,"rereads":0,
          "did_not_finish":0,"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],
          "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]}
        """.utf8)), year: year, fetchedAt: fetchedAt)
    }

    private func stats() throws -> Shishoapp.StatsResponse {
        try XCTUnwrap(store.pool.read { try CatalogStore.stats($0, year: nil, ownDeviceID: "me") }).stats
    }

    /// The seconds of each unsynced Calendar session, by Book.
    private func calendarSeconds() throws -> [Int: Double] {
        var seconds: [Int: Double] = [:]
        for session in try store.pool.read({ try CatalogStore.unsyncedCalendarSessions($0, fetchedAt: nil) }) {
            seconds[session.book.bookId ?? 0, default: 0] += session.seconds
        }
        return seconds
    }

    func testADeletedListensReadingLeavesReadingStatsAndTheCalendar() throws {
        try saveEmptyStats()
        try listen()
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: now, endedAt: now.addingTimeInterval(20),
                                                              startPercentage: 0, endPercentage: 0.98, duration: 20))
        XCTAssertEqual(try stats().totals.listeningSeconds, 20)
        XCTAssertEqual(try stats().totals.finished, 1)

        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server deletes its sessions with it")
        XCTAssertEqual(try stats().totals.finished, 0)
        XCTAssertTrue(try store.pool.read { try CatalogStore.unsyncedCalendarSessions($0, fetchedAt: nil) }.isEmpty)

        // Still hidden once the session is taken in and the delete has its id.
        try relaunch()
        try sync()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try caughtUp()
        XCTAssertEqual(try stats().totals.listeningSeconds, 0)
        XCTAssertTrue(try store.pool.read { try CatalogStore.unsyncedCalendarSessions($0, fetchedAt: nil) }.isEmpty)
    }

    func testDeletingASyncedReadThroughLeavesItsUnsentListeningOutOfReadingStatsAndTheCalendar() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, outcome: "underway"))
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: now, endedAt: now.addingTimeInterval(20),
                                                              startPercentage: 0, endPercentage: 0.1, duration: 20))
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-2", fileID: 20, startedAt: now, endedAt: now.addingTimeInterval(15),
                                                              startPercentage: 0, endPercentage: 0.1, duration: 15))
        XCTAssertEqual(try stats().totals.listeningSeconds, 35)
        XCTAssertEqual(try calendarSeconds(), [1: 20, 2: 15])

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 15, "the server deletes its sessions with it")
        XCTAssertEqual(try calendarSeconds(), [2: 15])

        try relaunch()
        try sync()
        XCTAssertEqual(try stats().totals.listeningSeconds, 15, "taken in")
        XCTAssertEqual(try calendarSeconds(), [2: 15])
        try bring(deleted(11))
        try caughtUp()
        XCTAssertEqual(try stats().totals.listeningSeconds, 15, "and once the feed confirms it")
        XCTAssertEqual(try calendarSeconds(), [2: 15])
    }

    func testARefusedDeleteOfASyncedReadThroughLeavesItsListeningCounted() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, outcome: "underway"))
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: now, endedAt: now.addingTimeInterval(20),
                                                              startPercentage: 0, endPercentage: 0.1, duration: 20))
        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0)

        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        try store.applyJournalResults(sent.map {
            Shishoapp.JournalResult(id: $0.eventID, result: $0.type == "read_through_delete" ? .refused : .accepted, reason: "")
        }, sent: sent, capabilities: "")
        XCTAssertEqual(try stats().totals.listeningSeconds, 20)
        XCTAssertEqual(try calendarSeconds(), [1: 20])
    }

    // MARK: - A synced Read-through deleted here, in the counts the copies made

    /// A copy of Reading Stats for year, or all time, in UTC, with these
    /// counts and each period's finishes, fetched at fetchedAt, a minute ago
    /// unless given.
    private func saveStats(year: Int? = nil, finished: Int, rereads: Int = 0, didNotFinish: Int = 0,
                           periods: [(year: Int, month: Int?, finished: Int)], fetchedAt: Date? = nil,
                           feedCursor: Int? = nil) throws {
        let rows = periods.map {
            "{\"year\":\($0.year),\"month\":\($0.month.map(String.init) ?? "null"),\"finished\":\($0.finished),\"reading_seconds\":0,\"listening_seconds\":0}"
        }.joined(separator: ",")
        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"year":\(year.map(String.init) ?? "null"),"years":[],"time_zone":"UTC","totals":{"finished":\(finished),"rereads":\(rereads),
          "did_not_finish":\(didNotFinish),"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},
          "periods":[\(rows)],"genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]\(
            feedCursor.map { ",\"feed_cursor\":\($0)" } ?? "")}
        """.utf8)), year: year, fetchedAt: fetchedAt ?? Date().addingTimeInterval(-60))
    }

    private func stats(year: Int?) throws -> Shishoapp.StatsResponse {
        try XCTUnwrap(store.pool.read { try CatalogStore.stats($0, year: year, ownDeviceID: "me") }).stats
    }

    /// Copies of the Calendar's January 2027 and its 10th, with finished's
    /// Books, and detached's Read-throughs whose Books were deleted, finished
    /// on the 10th, fetched at fetchedAt, a minute ago unless given.
    private func saveCalendar(finished: [Int], detached: [Int] = [], fetchedAt: Date? = nil, feedCursor: Int? = nil) throws {
        let at = fetchedAt ?? Date().addingTimeInterval(-60)
        let keys = finished.map { "book-\($0)" } + detached.map { "read-through-\($0)" }
        let refs = (finished.map { "{\"key\":\"book-\($0)\",\"title\":\"Book \($0)\",\"removed\":false,\"book_id\":\($0)}" } +
                    detached.map { "{\"key\":\"read-through-\($0)\",\"title\":\"Gone \($0)\",\"removed\":true}" })
            .joined(separator: ",")
        let books = keys.map { "{\"key\":\"\($0)\",\"seconds\":0,\"finished\":true}" }.joined(separator: ",")
        let days = keys.isEmpty ? "" : "{\"day\":\"2027-01-10\",\"books\":[\(books)]}"
        try store.saveCalendar(makeShishoDecoder().decode(Shishoapp.StatsCalendarResponse.self, from: Data("""
        {"year":2027,"month":1,"books":[\(refs)],"days":[\(days)],"feed_cursor":\(feedCursor.map(String.init) ?? "null")}
        """.utf8)), key: .month(year: 2027, month: 1), fetchedAt: at, zone: "UTC")
        try store.saveCalendar(makeShishoDecoder().decode(Shishoapp.StatsDayResponse.self, from: Data("""
        {"day":"2027-01-10","time_zone":"UTC","sessions":[],"finished":[\(refs)],"feed_cursor":\(feedCursor.map(String.init) ?? "null")}
        """.utf8)), key: .day("2027-01-10"), fetchedAt: at, zone: "UTC")
    }

    /// The Books the Calendar shows finished on January 10, 2027: in the
    /// month, the Books the month names, and in the day's detail.
    private func calendarFinished() throws -> (month: [String], books: [String], day: [String]) {
        try store.pool.read { db in
            let month = try XCTUnwrap(CatalogStore.calendarMonth(db, year: 2027, month: 1)).value
            let day = try CatalogStore.calendarDay(db, day: "2027-01-10", ownDeviceID: "me", deviceName: nil).value
            return (month.days.filter { $0.day == "2027-01-10" }.flatMap(\.books).filter(\.finished).map(\.key),
                    month.books.map(\.key), day.response.finished.map(\.key))
        }
    }

    func testDeletingASyncedFinishTakesItOutOfReadingStatsAndTheCalendarAtOnce() throws {
        // Marked read on the web, and counted by every copy, fetched after it.
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"))
        try saveStats(finished: 6, periods: [(2026, nil, 5), (2027, nil, 1)], fetchedAt: Date())
        try saveStats(year: 2027, finished: 1, periods: [(2027, 1, 1)], fetchedAt: Date())
        try saveCalendar(finished: [2], fetchedAt: Date())
        func check(_ moment: String) throws {
            XCTAssertEqual(try stats().totals.finished, 5, moment)
            XCTAssertEqual(try stats().periods.map(\.finished), [5, 0], moment)
            XCTAssertEqual(try stats(year: 2027).totals.finished, 0, moment)
            XCTAssertEqual(try stats(year: 2027).periods.map(\.finished), [0], moment)
            let calendar = try calendarFinished()
            XCTAssertEqual(calendar.month, [], moment)
            XCTAssertEqual(calendar.books, [], moment)
            XCTAssertEqual(calendar.day, [], moment)
        }

        try store.record(.deleteReadThrough(id: 11), at: now)
        try check("at once")

        try relaunch()
        try sync()
        try check("taken in")
        try bring(deleted(11))
        try caughtUp()
        try check("once the feed brings the delete")

        // Fetched again, the copies leave it out themselves.
        let fetched = Date().addingTimeInterval(1)
        try saveStats(finished: 5, periods: [(2026, nil, 5), (2027, nil, 0)], fetchedAt: fetched)
        try saveStats(year: 2027, finished: 0, periods: [(2027, 1, 0)], fetchedAt: fetched)
        try saveCalendar(finished: [], fetchedAt: fetched)
        try check("fetched again")
        try store.statsCaughtUp()
        try check("caught up")
    }

    func testDeletingAFinishPulledAfterReadingStatsWereFetchedLeavesWhatTheyCount() throws {
        // The copy counts another Book's finish. Book 2 is then marked read
        // on the web, and a sync pulls it but fetches no Reading Stats.
        try saveStats(finished: 1, periods: [(2027, nil, 1)], fetchedAt: Date().addingTimeInterval(-60))
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"))
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 1, "the copy never counted it")
        XCTAssertEqual(try stats().periods.map(\.finished), [1])
    }

    func testDeletingASyncedFinishOutsideTheRangeChangesNothing() throws {
        try bring(readThrough(11, book: 2, begin: nil, end: "2026-06-10", outcome: "finished") + "," +
                  readThrough(12, book: 3, begin: nil, end: "2027-01-10", outcome: "finished"))
        try saveStats(year: 2027, finished: 1, periods: [(2027, 1, 1)])
        try saveCalendar(finished: [3])

        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats(year: 2027).totals.finished, 1)
        XCTAssertEqual(try stats(year: 2027).periods.map(\.finished), [1])
        XCTAssertEqual(try calendarFinished().month, ["book-3"])
        XCTAssertEqual(try calendarFinished().day, ["book-3"])
    }

    func testDeletingTheFirstOfTwoFinishesLeavesTheSecondNoReread() throws {
        try bring(readThrough(11, book: 2, begin: nil, end: "2026-06-10", outcome: "finished") + "," +
                  readThrough(12, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"))
        try saveStats(finished: 2, rereads: 1, periods: [(2026, nil, 1), (2027, nil, 1)], fetchedAt: Date())
        try saveStats(year: 2027, finished: 1, rereads: 1, periods: [(2027, 1, 1)], fetchedAt: Date())
        func check(_ moment: String) throws {
            XCTAssertEqual(try stats().totals.finished, 1, moment)
            XCTAssertEqual(try stats().totals.rereads, 0, moment)
            XCTAssertEqual(try stats().periods.map(\.finished), [0, 1], moment)
            XCTAssertEqual(try stats(year: 2027).totals.finished, 1, "the finish deleted is outside 2027: " + moment)
            XCTAssertEqual(try stats(year: 2027).totals.rereads, 0, "but 2027's is no longer a reread: " + moment)
        }

        try store.record(.deleteReadThrough(id: 11), at: now)
        try check("at once")
        try relaunch()
        try sync()
        try bring(deleted(11))
        try caughtUp()
        try check("once the feed brings the delete")
    }

    func testDeletingAFinishWhoseBookWasDeletedTakesItOutOfReadingStatsAndTheCalendar() throws {
        try bring("""
        {"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished","paused":false,\
        "book_title":"Gone 11"}}
        """)
        try saveStats(finished: 1, periods: [(2027, nil, 1)], fetchedAt: Date())
        try saveCalendar(finished: [], detached: [11], fetchedAt: Date())
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 0)
        XCTAssertEqual(try stats().periods.map(\.finished), [0])
        let shown = try calendarFinished()
        XCTAssertEqual(shown.month, [])
        XCTAssertEqual(shown.books, [])
        XCTAssertEqual(shown.day, [])
    }

    func testDeletingASyncedAbandonedReadThroughTakesItOutOfDidNotFinish() throws {
        try bring(readThrough(11, book: 2, begin: "2027-01-02", end: "2027-01-10", outcome: "abandoned"))
        try saveStats(finished: 0, didNotFinish: 1, periods: [], fetchedAt: Date())
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.didNotFinish, 0)
    }

    // MARK: - Which Read-through a deleted Read-through's sessions are, by the server's rule

    /// Listening in Book 1 today, not sent yet.
    private func sitting(at start: Date) throws {
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: start,
                                                              endedAt: start.addingTimeInterval(20), startPercentage: 0,
                                                              endPercentage: 0.1, duration: 20))
    }

    func testDeletingAMarkAsReadWithNoBeginDayLeavesThatDaysListeningOut() throws {
        try saveEmptyStats()
        // Marked read on the web, with nothing underway.
        try bring(readThrough(11, begin: nil, end: today, outcome: "finished"))
        try sitting(at: now)
        XCTAssertEqual(try stats().totals.listeningSeconds, 20)

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server puts the session in it, and deletes it with it")
        XCTAssertEqual(try calendarSeconds(), [:])
    }

    func testDeletingAnOlderReadThroughLeavesANewerSameDayReadThroughsListening() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished") + "," + readThrough(12, begin: today, outcome: "underway"))
        try sitting(at: now)

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 20, "the server puts the session in the newer Read-through")
        XCTAssertEqual(try calendarSeconds(), [1: 20])
    }

    func testDeletingTheReadThroughBeforeReadingAgainHereLeavesTheNewReadThroughsListening() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try store.record(.start(book: 1), at: now.addingTimeInterval(10))
        try sitting(at: now.addingTimeInterval(20))

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(60))
        XCTAssertEqual(try stats().totals.listeningSeconds, 20)
        XCTAssertEqual(try calendarSeconds(), [1: 20])
    }

    func testDeletingAnOfflineListenBeforeReadingAgainLeavesTheNewReadThroughsListening() throws {
        try saveEmptyStats()
        try listen()
        let first = try XCTUnwrap(history().first)
        try store.record(.start(book: 1), at: now.addingTimeInterval(40))
        try sitting(at: now.addingTimeInterval(50))

        try store.record(.deleteReadThrough(id: first.id), at: now.addingTimeInterval(100))
        XCTAssertEqual(try history().map(\.outcome), ["underway"])
        XCTAssertEqual(try stats().totals.listeningSeconds, 20)
        XCTAssertEqual(try calendarSeconds(), [1: 20])
    }

    func testStartingAgainTheDayADeletedReadThroughHadListeningLeavesThatListeningOut() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, outcome: "underway"))
        try sitting(at: now)
        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        try store.record(.start(book: 1), at: now.addingTimeInterval(40))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server puts the session in 11 before the new one exists")
        XCTAssertEqual(try calendarSeconds(), [:])

        try sync()
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "taken in")
        XCTAssertEqual(try calendarSeconds(), [:], "taken in")
    }

    func testListeningAgainTheDayADeletedReadThroughFinishedLeavesItsEarlierListeningOut() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: today, end: today, outcome: "finished"))
        try sitting(at: now)
        try store.record(.addToRead(book: 1), at: now.addingTimeInterval(30))
        // Enough listening to start the Book again.
        try listen(finish: false, from: now.addingTimeInterval(40))
        XCTAssertEqual(try history().map(\.outcome), ["underway", "finished"])

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(100))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server puts the session in 11, before the new one began")
        XCTAssertEqual(try calendarSeconds(), [:])
    }

    /// Listens on in the sitting that began at now, after a pause: its
    /// later snapshot, up to 80 seconds in.
    private func resumeSitting() throws {
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: now,
                                                              endedAt: now.addingTimeInterval(80), startPercentage: 0,
                                                              endPercentage: 0.2, duration: 80))
    }

    func testResumingASittingWhoseReadThroughWasDeletedLeavesItsListeningOut() throws {
        try saveEmptyStats()
        try bring(readThrough(11, begin: nil, end: today, outcome: "finished"))
        try sitting(at: now)
        try sync()
        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        try resumeSitting()
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server keeps the sitting in 11, deleted with it")
        XCTAssertEqual(try calendarSeconds(), [:])
    }

    func testResumingACountedSittingWhoseReadThroughWasDeletedLeavesItsListeningOut() throws {
        try bring(readThrough(11, begin: nil, end: today, outcome: "finished"))
        try sitting(at: now)
        try sync()
        try saveEmptyStats(fetchedAt: Date().addingTimeInterval(1))
        try store.statsCaughtUp()
        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        try resumeSitting()
        XCTAssertEqual(try stats().totals.listeningSeconds, 0, "the server keeps the sitting in 11, deleted with it")
        XCTAssertEqual(try calendarSeconds(), [:])
    }

    func testADeletedReadThroughTakesTheListeningOnItsDayInTheUsersTimeZone() throws {
        // 08:00 UTC is the evening before in Honolulu, the day the server
        // gives the session.
        try saveEmptyStats(zone: "Pacific/Honolulu")
        try bring(readThrough(11, begin: nil, end: "2027-01-14", outcome: "finished"))
        try sitting(at: now)

        try store.record(.deleteReadThrough(id: 11), at: now.addingTimeInterval(30))
        XCTAssertEqual(try stats().totals.listeningSeconds, 0)
        XCTAssertEqual(try calendarSeconds(), [:])
    }

    func testOneSyncSendsTheDeleteOnceTheFeedBringsItsID() async throws {
        try listen()
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(30))
        StubReadThroughServer.reset()
        let client = APIClient(baseURL: URL(string: "https://shisho.test")!, credential: "c", protocolClasses: [StubReadThroughServer.self])
        try await SyncEngine(client: client, store: store).run()
        XCTAssertEqual(StubReadThroughServer.batches, [["reading_position", "reading_position"], ["read_through_delete"]])
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [])
    }

    // MARK: - A batch that never reaches the server

    private func stubClient() -> APIClient {
        APIClient(baseURL: URL(string: "https://shisho.test")!, credential: "c", protocolClasses: [StubReadThroughServer.self])
    }

    func testAStartMadeAndDeletedWhileTheServerCantBeReachedNeverReachesIt() async throws {
        StubReadThroughServer.reset()
        StubReadThroughServer.fail(.cannotConnectToHost)
        try store.record(.start(book: 1), at: now)
        let offline = stubClient()
        do {
            try await SyncEngine(client: offline, store: store).run()
            XCTFail("the server can't be reached")
        } catch {}
        // Known unreachable now, so the next sync fails before trying.
        XCTAssertFalse(offline.reachability.allowsRequests)
        do {
            try await SyncEngine(client: offline, store: store).run()
            XCTFail("the server can't be reached")
        } catch {}
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [], "never sent, so nothing to delete")

        StubReadThroughServer.fail(nil)
        try await SyncEngine(client: stubClient(), store: store).run()
        XCTAssertEqual(StubReadThroughServer.batches, [], "the server never hears of it")
    }

    func testAStartWhoseBatchTimedOutIsDeletedByTheIDTheFeedBrings() async throws {
        // The server may have taken it in before the answer was lost.
        StubReadThroughServer.reset()
        StubReadThroughServer.fail(.timedOut, journalOnly: true)
        try store.record(.start(book: 1), at: now)
        do {
            try await SyncEngine(client: stubClient(), store: store).run()
            XCTFail("the answer never came")
        } catch {}
        XCTAssertEqual(StubReadThroughServer.failedBatches, [["read_through_start"]])
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), ["read_through_start", "read_through_delete"], "the delete waits for the id")
    }

    // MARK: - The place, when a Read-through underway is deleted

    private func listenSeconds() throws -> Double? {
        try store.pool.read { try CatalogStore.listenProgress($0, bookID: 1, ownDeviceID: "me") }?.seconds
    }

    func testDeletingAListenUnderwayOpensTheBookAtTheStartAtOnceAndOnceSynced() async throws {
        try listen(finish: false)
        XCTAssertEqual(try listenSeconds(), 12)
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(30))
        XCTAssertEqual(try listenSeconds(), 0, "at once, though the delete waits for the id")
        StubReadThroughServer.reset()
        StubReadThroughServer.leaveUnderway()
        try await SyncEngine(client: stubClient(), store: store).run()
        XCTAssertEqual(StubReadThroughServer.batches, [["reading_position"], ["read_through_delete"]])
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try listenSeconds(), 0, "the server reset the place")
    }

    // MARK: - Events taken in after a later one replaced their row

    func testASessionTakenInWhileALaterSnapshotReplacedItStaysCounted() throws {
        func snapshot(_ seconds: Int) throws {
            try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: now,
                                                                  endedAt: now.addingTimeInterval(TimeInterval(seconds)),
                                                                  startPercentage: 0, endPercentage: 0.1, duration: seconds))
        }
        try snapshot(60)
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        // Paused again before the server answered.
        try snapshot(90)
        try answer(sent, .accepted)

        // A copy fetched now counts the 60 seconds the server took in.
        let fetchedAt = Date().addingTimeInterval(1).timeIntervalSince1970
        let uncounted = try store.pool.read {
            UnsyncedReading.uncounted(try CatalogStore.sessionSnapshots($0), counted: try CatalogStore.countedSessions($0), fetchedAt: fetchedAt)
        }
        XCTAssertEqual(uncounted.map { $0.seconds - $0.counted }, [30])

        // The next batch fails; the 90 seconds wait to be sent again.
        try relaunch()
        let again = try store.pendingJournal(capabilities: "", limit: 500)
        XCTAssertEqual(again.count, 1)
    }

    func testAPlaceTakenInWhileALaterOneReplacedItIsKeptUntilTheFeedBringsIt() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        let sent = try store.pendingJournal(capabilities: "", limit: 500)
        try store.recordPosition(fileID: 10, seconds: 20, percentage: 0.03, at: now.addingTimeInterval(20), atEnd: false, sitting: sitting)
        try answer(sent, .accepted)
        let kept = try store.pool.read { try Int.fetchAll($0, sql: "SELECT seq FROM journal_applied WHERE type = 'reading_position'") }
        XCTAssertEqual(kept, sent.map(\.seq))
        XCTAssertEqual(try journalTypes(), ["reading_position"])
    }

    // MARK: - A server that keeps what each event made (ADR 0033)

    private let outcomes = "journal_outcomes"

    /// Sends what the journal would send now to a server listing outcomes,
    /// which takes it in, answering resets for the events in it that can
    /// reset places.
    @discardableResult
    private func syncWithOutcomes(_ result: Shishoapp.JournalResultKind = .accepted, reset: Bool? = nil) throws -> [JournalRow] {
        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        try store.applyJournalResults(sent.map {
            Shishoapp.JournalResult(id: $0.eventID, result: result, reason: "", resetPositions: reset)
        }, sent: sent, capabilities: outcomes)
        return sent
    }

    /// What a delete in rows says to the server.
    private func sentDeletes(_ rows: [JournalRow]) throws -> [Shishoapp.JournalReadThroughDeletePayload] {
        try rows.filter { $0.type == "read_through_delete" }.map {
            try makeShishoDecoder().decode(Shishoapp.JournalReadThroughDeletePayload.self, from: $0.wirePayload ?? $0.payload)
        }
    }

    func testWithOutcomesADeleteNamesTheStartThatMadeItAndGoesAtOnce() throws {
        try store.record(.start(book: 1), at: now)
        let start = try syncWithOutcomes()
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now.addingTimeInterval(10))
        try store.record(.addToRead(book: 2), at: now.addingTimeInterval(20))
        XCTAssertTrue(try history().isEmpty)

        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        XCTAssertEqual(sent.map(\.type), ["read_through_delete", "to_read_add"], "nothing waits for the feed")
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [start.first?.eventID])
        XCTAssertEqual(try sentDeletes(sent).map(\.readThroughId), [nil])
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted, reason: "") }, sent: sent,
                                      capabilities: outcomes)
        XCTAssertTrue(try history().isEmpty, "still hidden until the feed brings what the server did")
        try caughtUp()
        XCTAssertTrue(try history().isEmpty)
        XCTAssertEqual(try journalTypes(), [])
    }

    func testWithOutcomesAnotherDevicesStartIsntDeletedForAStartWhoseAnswerWasLost() throws {
        try store.record(.start(book: 1), at: now)
        // Sent, and its answer never comes.
        _ = try store.pendingJournal(capabilities: outcomes, limit: 500)
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now.addingTimeInterval(10))

        // The web started the Book first, so the server's Start made none.
        try bring(readThrough(30, begin: today, outcome: "underway"))
        let sent = try syncWithOutcomes(.accepted)
        XCTAssertEqual(sent.map(\.type), ["read_through_start", "read_through_delete"])
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [sent.first?.eventID])
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30], "the web's Read-through stays")
        XCTAssertEqual(try journalTypes(), [])
    }

    func testWithOutcomesAListenNotSentYetIsDeletedByItsFirstPlace() throws {
        try listen(finish: false)
        let entry = try XCTUnwrap(history().first)
        try store.record(.deleteReadThrough(id: entry.id), at: now.addingTimeInterval(30))
        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        XCTAssertEqual(sent.map(\.type), ["reading_position", "read_through_delete"])
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [sent.first?.eventID])
    }

    func testAStartSentToAServerWithoutOutcomesIsStillMatchedByTheFeed() throws {
        try store.record(.start(book: 1), at: now)
        try sync()
        let id = try XCTUnwrap(history().first?.id)
        try store.record(.deleteReadThrough(id: id), at: now.addingTimeInterval(10))
        // The server was upgraded since, but it took the Start in without
        // keeping what it made.
        XCTAssertEqual(try store.pendingJournal(capabilities: outcomes, limit: 500), [], "the delete waits for the id")
        try bring(readThrough(7, begin: today, outcome: "underway"))
        try caughtUp()
        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        XCTAssertEqual(try sentDeletes(sent).map(\.readThroughId), [7])
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [nil])
    }

    // MARK: - Changes behind a delete waiting for its id

    func testChangesBehindAWaitingDeleteWaitInTheJournalsOrder() throws {
        try store.record(.start(book: 1), at: now)
        try sync()
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        try store.record(.addToRead(book: 2), at: now.addingTimeInterval(20))
        try store.record(.addToRead(book: 3), at: now.addingTimeInterval(30))
        XCTAssertEqual(try store.pendingJournal(capabilities: "", limit: 500), [], "other Books' changes wait too")

        try bring(readThrough(7, begin: today, outcome: "underway"))
        try caughtUp()
        let sent = try sync()
        XCTAssertEqual(sent.map(\.type), ["read_through_delete", "to_read_add", "to_read_add"])
        XCTAssertEqual(sent.compactMap(\.bookID), [1, 2, 3])
    }

    // MARK: - Places a change reset, when the server didn't

    /// Book 1's File as the server last had it: two minutes in.
    private func bringPlace() throws {
        try bring("""
        {"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":120,"percentage":0.2,\
        "occurred_at":"2026-03-01T00:00:00Z","source":"web_reader"}}
        """)
    }

    func testDroppingAnUnsentStartPutsBackThePlacesItReset() throws {
        try bringPlace()
        XCTAssertEqual(try listenSeconds(), 120)
        try store.record(.start(book: 1), at: now)
        XCTAssertEqual(try listenSeconds(), 0, "starting opens the Book at the start")
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        XCTAssertEqual(try journalTypes(), [])
        XCTAssertEqual(try listenSeconds(), 120, "the server never reset it")
    }

    func testAStartTheServerDidntApplyPutsBackThePlacesItReset() throws {
        try bringPlace()
        try store.record(.start(book: 1), at: now)
        XCTAssertEqual(try listenSeconds(), 0)
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try listenSeconds(), 120, "another device had started it, so the server reset nothing")
    }

    func testAnAddToReadTheServerDidntApplyPutsBackThePlacesItReset() throws {
        try bringPlace()
        try store.record(.addToRead(book: 1), at: now)
        XCTAssertEqual(try listenSeconds(), 0)
        try relaunch()
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try listenSeconds(), 120)
    }

    func testAStartTheServerAppliedKeepsThePlacesReset() throws {
        try bringPlace()
        try store.record(.start(book: 1), at: now)
        try syncWithOutcomes(reset: true)
        XCTAssertEqual(try listenSeconds(), 0)
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        XCTAssertEqual(try listenSeconds(), 0)
        // An older server doesn't say, and the place stays reset as before.
        try store.record(.addToRead(book: 2), at: now)
        try sync()
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM reset_saves") }, 0)
    }

    // MARK: - Finishes the copies count, by the feed's cursor

    /// A feed page with entries at seq, as a server naming each entry's
    /// place in its log sends them.
    private func bring(_ entries: String, seq: Int) throws {
        cursor = max(cursor, seq)
        let json = "{\"entries\":[\(entries.replacingOccurrences(of: "{\"kind\"", with: "{\"seq\":\(seq),\"kind\""))],\"cursor\":\(seq)}"
        _ = try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8)))
    }

    func testAFeedWithoutEndSeqGivesTheEntrysPlaceToAReadThroughThatHadNone() throws {
        try bring(readThrough(11, begin: "2027-01-10", end: "2027-01-12", outcome: "finished"), seq: 30)
        // As one synced before the app kept the place.
        try store.pool.write { try $0.execute(sql: "UPDATE synced_read_throughs SET ended_seen_seq = NULL") }
        try bring(readThrough(11, begin: "2027-01-10", end: "2027-01-12", outcome: "finished"), seq: 40)
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT ended_seen_seq FROM synced_read_throughs WHERE id = 11") }, 40,
                       "as the server's own migration fills it")
    }

    /// A copy of all time's Reading Stats counting finished, fetched a
    /// minute ago at the feed's cursor.
    private func saveStats(finished: Int, feedCursor: Int) throws {
        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":\(finished),"rereads":0,"did_not_finish":0,
          "reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},
          "periods":[{"year":2027,"month":null,"finished":\(finished),"reading_seconds":0,"listening_seconds":0}],
          "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[],"feed_cursor":\(feedCursor)}
        """.utf8)), year: nil, fetchedAt: Date().addingTimeInterval(-60))
    }

    func testDeletingAFinishTheCopysCursorCountsTakesItOutThoughTheFeedBroughtItAfter() throws {
        // Finished on the web after the phone's last page, and counted by
        // Reading Stats fetched then; a later sync's page brings it.
        try saveStats(finished: 2, feedCursor: 40)
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"), seq: 35)
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 1)
        XCTAssertEqual(try stats().periods.map(\.finished), [1])
    }

    func testDeletingAFinishAfterTheCopysCursorLeavesWhatItCounts() throws {
        try saveStats(finished: 1, feedCursor: 40)
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"), seq: 45)
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 1, "the copy never counted it")
    }

    func testDeletingAFinishWhoseBookWasDeletedSinceTheCalendarWasFetchedTakesItOut() throws {
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"))
        try saveCalendar(finished: [2], fetchedAt: Date())
        // The Book is deleted on the server, which keeps its Read-throughs.
        try bring("""
        {"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished","paused":false,\
        "book_title":"Book 2"}}
        """)
        try store.record(.deleteReadThrough(id: 11), at: now)
        let shown = try calendarFinished()
        XCTAssertEqual(shown.month, [])
        XCTAssertEqual(shown.books, [])
        XCTAssertEqual(shown.day, [])
    }

    func testAFinishFirstSeenOnceItsBookWasDeletedCountsWhereItEnded() throws {
        // Finished on the web and counted by Reading Stats; its Book was
        // deleted before the phone's next page, which moved its entry past
        // the copy's cursor but not where it ended.
        try saveStats(finished: 1, feedCursor: 40)
        try bring("""
        {"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished",\
        "paused":false,"book_title":"Book 2","end_seq":38}}
        """, seq: 45)
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 0)
        XCTAssertEqual(try stats().periods.map(\.finished), [0])
    }

    func testAFinishTheCopyDoesntCountIsntTakenFromItsRereads() throws {
        try bring(readThrough(11, book: 2, begin: nil, end: "2026-06-10", outcome: "finished"), seq: 35)
        try saveStats(finished: 1, periods: [(2026, nil, 1)], feedCursor: 40)
        // Read again on the web after the copy.
        try bring(readThrough(12, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"), seq: 45)
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 0)
        XCTAssertEqual(try stats().totals.rereads, 0, "the copy counted no reread to take away")
    }

    func testARereadTheCopyCountsStopsBeingOneThoughAFinishItDoesntCountCameBetween() throws {
        try bring(readThrough(11, book: 2, begin: nil, end: "2026-06-10", outcome: "finished") + "," +
                  readThrough(13, book: 2, begin: nil, end: "2027-03-10", outcome: "finished"), seq: 35)
        try saveStats(finished: 2, rereads: 1, periods: [(2026, nil, 1), (2027, nil, 1)], feedCursor: 40)
        try bring(readThrough(12, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"), seq: 45)
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try stats().totals.finished, 1)
        XCTAssertEqual(try stats().totals.rereads, 0, "of what the copy counts, 13 is now the first finish")
    }

    // MARK: - The user's time zone, once Reading Stats bring it

    func testReadThroughsHiddenForAWaitingDeleteFollowTheTimeZoneReadingStatsBring() throws {
        // The user's setting is Tokyo, which the phone doesn't know yet.
        let morning = Date(timeIntervalSince1970: 1_800_028_800)
        try listen(from: morning)
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: morning.addingTimeInterval(30))
        try sync()
        try bring(readThrough(11, begin: "2027-01-16", end: "2027-01-16", outcome: "finished"))
        XCTAssertEqual(try history().map(\.id), [11], "not on the phone's days, nor UTC's")
        try saveEmptyStats(zone: "Asia/Tokyo")
        XCTAssertTrue(try history().isEmpty, "the Tokyo day it ended is the deleted one's")
    }

    // MARK: - Review follow-ups

    func testWithOutcomesTheFeedDoesntMatchAnotherDevicesStartBeforeTheDeleteIsSent() throws {
        try store.record(.start(book: 1), at: now)
        // The web started the Book first, so the server's Start made none.
        let start = try syncWithOutcomes(reset: false)
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        // The next sync pulls first.
        try bring(readThrough(30, begin: today, outcome: "underway"))
        try caughtUp()
        let sent = try syncWithOutcomes()
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [start.first?.eventID])
        XCTAssertEqual(try sentDeletes(sent).map(\.readThroughId), [nil], "not the web's")
        try caughtUp()
        XCTAssertEqual(try history().map(\.id), [30])
    }

    func testWithOutcomesAPlaceSentIsntReplacedSoTheDeleteNamesTheOneThatStartedIt() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        let first = try store.pendingJournal(capabilities: outcomes, limit: 500)
        // Read on before the answer comes, then deleted.
        try store.recordPosition(fileID: 10, seconds: 30, percentage: 0.05, at: now.addingTimeInterval(30), atEnd: false, sitting: sitting)
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(40))
        try store.applyJournalResults(first.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted, reason: "") }, sent: first,
                                      capabilities: outcomes)
        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        XCTAssertEqual(try sentDeletes(sent).map(\.madeBy), [first.first?.eventID])
    }

    func testAResetTheFeedBroughtIsntUndoneByAStartTheServerDidntApply() throws {
        try bringPlace()
        try store.record(.start(book: 1), at: now)
        // The web started the Book, resetting its places, before the sync.
        try bring("{\"kind\":\"reading_position\",\"id\":10,\"deleted\":true}")
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try listenSeconds() ?? 0, 0)
    }

    func testAPlacePutBackIsTheSameToTheLastDigit() throws {
        try bring("""
        {"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":120.12345678901234,"percentage":0.2,\
        "occurred_at":"2026-03-01T00:00:00Z","source":"web_reader"}}
        """)
        let seconds = { try self.store.pool.read { try Double.fetchOne($0, sql: "SELECT seconds FROM reading_positions WHERE file_id = 10") } }
        let before = try seconds()
        try store.record(.start(book: 1), at: now)
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try seconds(), before)
    }

    func testDroppingAWaitingDeleteLetsWhatWaitedBehindItGo() throws {
        try store.record(.start(book: 1), at: now)
        try sync()
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        try store.record(.addToRead(book: 2), at: now.addingTimeInterval(20))
        // The feed never brings what the Start made, as when the Book was
        // marked Reference elsewhere first.
        XCTAssertTrue(try store.feedCaughtUp(since: Date().addingTimeInterval(1)), "so the sync sends again")
        XCTAssertEqual(try store.pendingJournal(capabilities: "", limit: 500).map(\.type), ["to_read_add"])
    }

    func testAfterTheServerWentBackADeleteItDidntUnderstandWaitsForTheIdAgain() throws {
        try store.record(.start(book: 1), at: now)
        try syncWithOutcomes()
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        let sent = try store.pendingJournal(capabilities: outcomes, limit: 500)
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: .notUnderstood, reason: "") }, sent: sent,
                                      capabilities: outcomes)
        XCTAssertEqual(try store.pendingJournal(capabilities: "", limit: 500), [], "it waits for the id")
        try bring(readThrough(7, begin: today, outcome: "underway"))
        try caughtUp()
        let again = try store.pendingJournal(capabilities: "", limit: 500)
        XCTAssertEqual(try sentDeletes(again).map(\.readThroughId), [7])
        XCTAssertEqual(try sentDeletes(again).map(\.madeBy), [nil])
    }

    func testDeletingAFinishTheCalendarsCursorCountsTakesItOutThoughTheFeedBroughtItAfter() throws {
        try saveCalendar(finished: [2], feedCursor: 40)
        try bring(readThrough(11, book: 2, begin: nil, end: "2027-01-10", outcome: "finished"), seq: 35)
        try store.record(.deleteReadThrough(id: 11), at: now)
        let shown = try calendarFinished()
        XCTAssertEqual(shown.month, [])
        XCTAssertEqual(shown.day, [])
    }

    func testDeletingTheOneUnderwayTheServerHadFinishedPutsBackThePlaces() throws {
        try bringPlace()
        try bring(readThrough(11, begin: today, outcome: "underway"))
        try store.record(.deleteReadThrough(id: 11), at: now)
        XCTAssertEqual(try listenSeconds() ?? 0, 0)
        // The web finished it meanwhile, so the server's delete reset nothing.
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try listenSeconds(), 120)
    }

    func testAWaitingDeleteThatGoesPutsBackThePlacesItReset() throws {
        try bringPlace()
        try store.record(.start(book: 1), at: now)
        try sync()
        // A place for the Book from before the Start, brought again.
        try bringPlace()
        try store.record(.deleteReadThrough(id: XCTUnwrap(history().first).id), at: now.addingTimeInterval(10))
        XCTAssertEqual(try listenSeconds() ?? 0, 0)
        // The feed never brings what the Start made, so the delete goes.
        try caughtUp()
        XCTAssertEqual(try listenSeconds(), 120)
    }

    func testAFullCopyWithoutAPlaceKeepsItFromComingBack() throws {
        try bringPlace()
        try store.record(.start(book: 1), at: now)
        // The web reset the place, and its deletion expired: the server
        // sends everything again, without it.
        try store.startOverIfNeeded(serverSaidSo: true)
        try bringCatalog()
        try syncWithOutcomes(reset: false)
        XCTAssertEqual(try listenSeconds() ?? 0, 0)
    }
}
