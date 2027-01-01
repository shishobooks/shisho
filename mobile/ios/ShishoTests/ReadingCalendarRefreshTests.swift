import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

/// What makes a sync fetch the calendar's copies again, and how a session
/// splits across days.
final class ReadingCalendarStaleTests: XCTestCase {
    private func row(_ type: Shishoapp.JournalEventType, _ payload: some Encodable, at: Date = Date()) throws -> JournalRow {
        JournalRow(seq: 1, eventID: UUID().uuidString, type: type.rawValue, at: at, payload: try JSONEncoder().encode(payload))
    }

    func testReadingChangesCanChangeTheCalendar() throws {
        let session = try row(.readingSession, Shishoapp.JournalSessionPayload(sessionId: "sit", fileId: 10, startedAt: "2026-11-11T05:40:00Z",
                                                                               endedAt: "2026-11-11T06:20:00Z", startPercentage: 0, endPercentage: 0.5))
        XCTAssertTrue(CatalogStore.changesCalendar(session, files: [:]))
        XCTAssertTrue(CatalogStore.changesCalendar(try row(.readThroughFinish, Shishoapp.JournalBookPayload(bookId: 2, day: "2026-11-12")), files: [:]))
        XCTAssertTrue(CatalogStore.changesCalendar(try row(.readThroughDelete, Shishoapp.JournalReadThroughDeletePayload(readThroughId: 7)), files: [:]))
        XCTAssertTrue(CatalogStore.changesCalendar(try row(.referenceMark, Shishoapp.JournalBookPayload(bookId: 2)), files: [:]))
        XCTAssertFalse(CatalogStore.changesCalendar(try row(.ratingSet, Shishoapp.JournalRatingPayload(bookId: 2, rating: 4)), files: [:]))
    }

    private func position(_ file: Int, seconds: Double? = nil, page: Int? = nil, percentage: Double, atEnd: Bool = false) throws -> JournalRow {
        try row(.readingPosition, Shishoapp.JournalPositionPayload(fileId: file, page: page, seconds: seconds, percentage: percentage, atEnd: atEnd))
    }

    func testAPositionChangesTheCalendarWhereTheServerWouldCallItTheEnd() throws {
        let files: [Int: CalendarFile] = [
            10: CalendarFile(file: LayerFile(bookID: 1, supplement: false, duration: 120), finished: false),
            20: CalendarFile(file: LayerFile(bookID: 2, supplement: false, duration: 600), finished: false),
            30: CalendarFile(file: LayerFile(bookID: 3, supplement: false), finished: false),
            40: CalendarFile(file: LayerFile(bookID: 4, supplement: false, pageCount: 20), finished: false),
            50: CalendarFile(file: LayerFile(bookID: 5, supplement: false, duration: 60), finished: false),
            60: CalendarFile(file: LayerFile(bookID: 6, supplement: true, duration: 600), finished: false),
            70: CalendarFile(file: LayerFile(bookID: 7, supplement: false), finished: true),
        ]
        func changes(_ row: JournalRow) -> Bool { CatalogStore.changesCalendar(row, files: files) }

        // A source reporting the end can finish a Read-through.
        XCTAssertTrue(changes(try position(30, percentage: 0.4, atEnd: true)))
        // The last minute of a two-minute audiobook is its end, 58% in.
        XCTAssertTrue(changes(try position(10, seconds: 70, percentage: 0.58)))
        XCTAssertTrue(changes(try position(10, seconds: 60, percentage: 0.5)))
        XCTAssertFalse(changes(try position(10, seconds: 59.5, percentage: 0.49)))
        // And of a ten-minute one, from 9:00.
        XCTAssertTrue(changes(try position(20, seconds: 540, percentage: 0.9)))
        XCTAssertFalse(changes(try position(20, seconds: 539, percentage: 0.89)))
        XCTAssertFalse(changes(try position(20, seconds: 500, percentage: 0.83)))
        // An audiobook no longer than that minute ends only when playback does.
        XCTAssertFalse(changes(try position(50, seconds: 59, percentage: 0.98)))
        // A Page-based File's last page.
        XCTAssertTrue(changes(try position(40, page: 19, percentage: 0.95)))
        XCTAssertFalse(changes(try position(40, page: 18, percentage: 0.9)))
        // An ebook's place says nothing of its end; only its reader can.
        XCTAssertFalse(changes(try position(30, percentage: 0.99)))
        // A supplement isn't the Book.
        XCTAssertFalse(changes(try position(60, seconds: 590, percentage: 0.98, atEnd: true)))
        // Any place in a Book finished with nothing underway can take back an
        // automatic finish.
        XCTAssertTrue(changes(try position(70, percentage: 0.5)))
        // A File the catalog doesn't have can't be told.
        XCTAssertTrue(changes(try position(99, percentage: 0.1)))
    }

    func testAKeyReadsBackFromItsRaw() {
        for key in [CalendarCacheKey.heatmap(year: nil), .heatmap(year: 2026), .month(year: 2026, month: 3), .day("2026-03-04")] {
            XCTAssertEqual(CalendarCacheKey(raw: key.raw), key)
        }
        XCTAssertNil(CalendarCacheKey(raw: "nonsense"))
    }

    func testASessionAcrossADayThatBeginsAtOneSplitsAtTheNextMidnight() throws {
        // In Santiago, September 6, 2026 begins at 01:00: clocks skip
        // midnight. 11:30 PM that day to 12:30 AM on the 7th is half on
        // each, as the server splits it.
        let santiago = try XCTUnwrap(TimeZone(identifier: "America/Santiago"))
        let start = Date(timeIntervalSince1970: try XCTUnwrap(CatalogStore.timestamp("2026-09-07T02:30:00Z")))
        let parts = UnsyncedReading.splitByDay(start: start, end: start.addingTimeInterval(3600), seconds: 3600, zone: santiago)
        XCTAssertEqual(parts.map(\.day), ["2026-09-06", "2026-09-07"])
        XCTAssertEqual(parts[0].seconds, 1800, accuracy: 0.001)
        XCTAssertEqual(parts[1].seconds, 1800, accuracy: 0.001)

        // And across the skipped midnight itself, 11:30 PM on the 5th to
        // 1:30 AM on the 6th, an hour long.
        let before = Date(timeIntervalSince1970: try XCTUnwrap(CatalogStore.timestamp("2026-09-06T03:30:00Z")))
        let across = UnsyncedReading.splitByDay(start: before, end: before.addingTimeInterval(3600), seconds: 3600, zone: santiago)
        XCTAssertEqual(across.map(\.day), ["2026-09-05", "2026-09-06"])
        XCTAssertEqual(across[0].seconds, 1800, accuracy: 0.001)
        XCTAssertEqual(across[1].seconds, 1800, accuracy: 0.001)
    }
}

/// The calendar's copies a sync fetches again, read from the account's
/// database.
final class ReadingCalendarRefreshStoreTests: XCTestCase {
    private var store: CatalogStore!
    private let start = Date(timeIntervalSince1970: 1_800_000_000) // 2027-01-15T08:00:00Z

    override func setUpWithError() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        let books = (1...2).map { id in
            """
            {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":\(id * 10),"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":\(id == 1 ? 120 : 600)}]}}
            """
        }.joined(separator: ",")
        try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
         \(books)],"cursor":2}
        """.utf8)))
        try store.saveStats(stats(zone: "UTC"), year: nil, fetchedAt: start)
    }

    private func stats(zone: String) throws -> Shishoapp.StatsResponse {
        try makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"year":null,"years":[],"time_zone":"\(zone)","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
          "kinds":[],"ratings":[],"places":[]}
        """.utf8))
    }

    private func listen(_ sitting: String, seconds: Int, from: Date) throws {
        try store.saveSitting(nil, recording: FinishedSession(sittingID: sitting, fileID: 10, startedAt: from,
                                                              endedAt: from.addingTimeInterval(Double(seconds)), startPercentage: 0,
                                                              endPercentage: 0.5, duration: seconds))
    }

    private func pending() throws -> [JournalRow] {
        try store.pendingJournal(capabilities: "", limit: 500)
    }

    private func count(_ table: String) throws -> Int {
        try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM \(table)") ?? 0 }
    }

    func testEveryCopyIsFetchedAgainOnceAChangeThatCanAlterItWasSent() throws {
        try store.saveCalendar(Shishoapp.StatsHeatmapResponse(), key: .heatmap(year: nil), fetchedAt: start)
        try store.saveCalendar(Shishoapp.StatsCalendarResponse(year: 2026, month: 12), key: .month(year: 2026, month: 12), fetchedAt: start)
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2020-01-01", timeZone: "UTC"), key: .day("2020-01-01"), fetchedAt: start)
        XCTAssertEqual(try store.calendarCopiesToRefresh(), [], "nothing sent, nothing stale")

        // The server decides which days a change lands on, so every copy
        // goes stale, a day years before the session included.
        try listen("sit-1", seconds: 600, from: start)
        try store.markCalendarStale(pending())
        XCTAssertEqual(Set(try store.calendarCopiesToRefresh()), [.heatmap(year: nil), .month(year: 2026, month: 12), .day("2020-01-01")])

        try store.calendarRefreshed(before: Date().addingTimeInterval(1))
        XCTAssertEqual(try store.calendarCopiesToRefresh(), [])
        XCTAssertEqual(try count("calendar_cache"), 3, "fetching again doesn't drop copies")
    }

    func testAPlaceInAShortAudiobooksLastMinuteMarksTheCalendarStale() throws {
        try store.saveCalendar(Shishoapp.StatsHeatmapResponse(), key: .heatmap(year: nil), fetchedAt: start)
        // Book 1's audiobook is two minutes long, and Book 2's ten.
        func marks(file: Int, seconds: Double) throws -> Bool {
            try store.calendarRefreshed(before: Date().addingTimeInterval(1))
            XCTAssertEqual(try store.calendarCopiesToRefresh(), [])
            let payload = Shishoapp.JournalPositionPayload(fileId: file, seconds: seconds, percentage: seconds / (file == 10 ? 120 : 600))
            try store.markCalendarStale([JournalRow(seq: 1, eventID: UUID().uuidString, type: Shishoapp.JournalEventType.readingPosition.rawValue,
                                                    at: Date(), payload: try JSONEncoder().encode(payload))])
            return try !store.calendarCopiesToRefresh().isEmpty
        }
        XCTAssertTrue(try marks(file: 10, seconds: 70), "1:10 of 2:00 is the server's end, though 58% in")
        XCTAssertFalse(try marks(file: 20, seconds: 70))
        XCTAssertTrue(try marks(file: 20, seconds: 540))

        // Once Book 2 is finished, any place in it can take the finish back.
        try store.record(.finish(book: 2))
        XCTAssertTrue(try marks(file: 20, seconds: 70))
    }

    func testTheDeviceKeepsTheCopiesTheCalendarShowedLast() throws {
        for day in 1...12 {
            let key = String(format: "2026-03-%02d", day)
            try store.saveCalendar(Shishoapp.StatsDayResponse(day: key, timeZone: "UTC"), key: .day(key), fetchedAt: start)
        }
        let kept = try store.pool.read { try String.fetchAll($0, sql: "SELECT cache_key FROM calendar_cache ORDER BY cache_key") }
        XCTAssertEqual(kept, (3...12).map { String(format: "day:2026-03-%02d", $0) })

        // A sync's copy doesn't count as shown, nor replace a newer one.
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2026-03-03", timeZone: "UTC", sessions: []), key: .day("2026-03-03"),
                               fetchedAt: start.addingTimeInterval(-60), viewed: false)
        let fetched = try store.pool.read { try Double.fetchOne($0, sql: "SELECT fetched_at FROM calendar_cache WHERE cache_key = 'day:2026-03-03'") }
        XCTAssertEqual(fetched, start.timeIntervalSince1970)
    }

    func testADayCopyLaysThisDevicesReadingInItsOwnTimeZone() throws {
        // 11:40 PM in Chicago, the 14th, though 5:40 AM on the 15th in UTC,
        // which Reading Stats still say.
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2027-01-14", timeZone: "America/Chicago"), key: .day("2027-01-14"),
                               fetchedAt: start, zone: "America/Chicago")
        try listen("sit-1", seconds: 600, from: Date(timeIntervalSince1970: try XCTUnwrap(CatalogStore.timestamp("2027-01-15T05:40:00Z"))))
        let shown = try store.pool.read {
            try CatalogStore.calendarDay($0, day: "2027-01-14", ownDeviceID: "me", deviceName: "iPhone")
        }
        XCTAssertEqual(shown.value.response.sessions.count, 1)
    }

    func testADayCopyKeepsWhichSessionsKnowOnlyTheirDay() throws {
        // A Session imported from Audible knows only its day (ADR 0039), and
        // the day saved for offline use still says so.
        let imported = Shishoapp.StatsDaySession(id: 1, book: Shishoapp.StatsBookRef(key: "book-1", title: "Dune"),
                                                 startedAt: "2027-01-14T18:00:00Z", endedAt: "2027-01-14T18:21:00Z",
                                                 dayOnly: true, seconds: 1260, kind: .listening, source: .audible, measured: true)
        let timed = Shishoapp.StatsDaySession(id: 2, book: Shishoapp.StatsBookRef(key: "book-1", title: "Dune"),
                                              startedAt: "2027-01-14T14:00:00Z", endedAt: "2027-01-14T14:30:00Z",
                                              seconds: 1800, kind: .listening, source: .webReader, measured: true)
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2027-01-14", timeZone: "UTC", sessions: [imported, timed]),
                               key: .day("2027-01-14"), fetchedAt: start)
        let shown = try store.pool.read {
            try CatalogStore.calendarDay($0, day: "2027-01-14", ownDeviceID: "me", deviceName: "iPhone")
        }
        XCTAssertEqual(shown.value.response.sessions.map(\.id), [1, 2])
        XCTAssertEqual(shown.value.response.sessions.map(\.dayOnly), [true, false])
    }

    func testADayAnOlderAppSavedStillShowsAudiblesSessionsWithNoTime() throws {
        // An app from before day_only saved the day without the field, but
        // kept Audible as the source, and every Audible Session knows only
        // its day (ADR 0039).
        let body = Data("""
            {"day":"2027-01-14","time_zone":"UTC","finished":[],"sessions":[
              {"id":1,"book":{"key":"book-1","title":"Dune"},"started_at":"2027-01-14T12:00:00Z",
               "ended_at":"2027-01-14T12:21:00Z","seconds":1260,"start_percentage":0.07,"end_percentage":0.12,
               "kind":"listening","source":"audible","measured":true},
              {"id":2,"book":{"key":"book-1","title":"Dune"},"started_at":"2027-01-14T14:00:00Z",
               "ended_at":"2027-01-14T14:30:00Z","seconds":1800,"start_percentage":0.12,"end_percentage":0.2,
               "kind":"listening","source":"web_reader","measured":true}]}
            """.utf8)
        let saved = try makeShishoDecoder().decode(Shishoapp.StatsDayResponse.self, from: body)
        try store.saveCalendar(saved, key: .day("2027-01-14"), fetchedAt: start)
        let shown = try store.pool.read {
            try CatalogStore.calendarDay($0, day: "2027-01-14", ownDeviceID: "me", deviceName: "iPhone")
        }
        let sessions = shown.value.response.sessions
        XCTAssertEqual(sessions.map(CalendarLayout.knowsOnlyItsDay), [true, false])
        let lanes = CalendarLayout.dayLanes(sessions, day: "2027-01-14", zone: .gmt)
        XCTAssertEqual(CalendarLayout.timedLanes(lanes).flatMap(\.sessions).map(\.id), [2])
        XCTAssertEqual(CalendarLayout.sessionLine(sessions[0], times: "12:00 PM to 12:21 PM", rest: ["21m"]), "21m")
    }

    /// Reading Stats open on this year in the server's zone, where this
    /// device's reading counts: 9:30 PM on New Year's Eve in the scheme's
    /// zone, Chicago, is already 2027 in UTC.
    func testThisYearIsTheServersYear() throws {
        let eve = try XCTUnwrap(ISO8601DateFormatter().date(from: "2027-01-01T03:30:00Z"))
        XCTAssertEqual(try store.pool.read { try CatalogStore.thisYear($0, now: eve) }, 2027, "the copy names UTC")
        try store.saveStats(stats(zone: "America/Chicago"), year: nil, fetchedAt: Date())
        XCTAssertEqual(try store.pool.read { try CatalogStore.thisYear($0, now: eve) }, 2026)
    }

    func testReadingStatsInAnotherTimeZoneDropEveryCopy() throws {
        try store.saveCalendar(Shishoapp.StatsCalendarResponse(year: 2027, month: 1), key: .month(year: 2027, month: 1), fetchedAt: start)
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2027-01-15", timeZone: "UTC"), key: .day("2027-01-15"), fetchedAt: start)
        _ = try store.calendarCopiesToRefresh()
        XCTAssertEqual(try count("calendar_cache"), 2, "the same zone keeps them")

        try store.saveStats(stats(zone: "America/Chicago"), year: nil, fetchedAt: Date())
        _ = try store.calendarCopiesToRefresh()
        XCTAssertEqual(try count("calendar_cache"), 0)

        // A copy fetched in the new zone stays.
        try store.saveCalendar(Shishoapp.StatsCalendarResponse(year: 2027, month: 1), key: .month(year: 2027, month: 1), fetchedAt: Date())
        _ = try store.calendarCopiesToRefresh()
        XCTAssertEqual(try count("calendar_cache"), 1)
    }

    func testACalendarCopyHoldsBackWhatItDoesntCount() throws {
        try store.saveCalendar(Shishoapp.StatsDayResponse(day: "2026-01-01", timeZone: "UTC"), key: .day("2026-01-01"),
                               fetchedAt: Date().addingTimeInterval(-90 * 86400))
        try listen("sit-1", seconds: 600, from: start)
        let rows = try pending()
        try store.applyJournalResults(rows.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted, reason: "") },
                                      sent: rows, capabilities: "")
        XCTAssertEqual(try count("unstated_sessions"), 1)
        try store.saveStats(stats(zone: "UTC"), year: nil, fetchedAt: Date())
        try store.statsCaughtUp()
        XCTAssertEqual(try count("unstated_sessions"), 1, "the copy, not fetched again, doesn't count it")
    }
}
