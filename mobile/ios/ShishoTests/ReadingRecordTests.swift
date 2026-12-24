import GRDB
import ShishoAPI
import UIKit
import XCTest
@testable import Shisho

/// The reading record offline (#918): changes made on the device show at
/// once over the feed's copy, until the server confirms or refuses them,
/// and Reading Stats count reading not yet synced exactly once.
final class ReadingRecordTests: XCTestCase {
    private var store: CatalogStore!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUpWithError() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        let books = (1...3).map { id in
            """
            {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":\(id * 10),"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":600}]}}
            """
        }.joined(separator: ",")
        try store.apply(page("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
         \(books)],"cursor":2}
        """))
    }

    private func page(_ json: String) throws -> Shishoapp.FeedResponse {
        try makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8))
    }

    private func status(_ bookID: Int) throws -> String? {
        try store.pool.read { try CatalogStore.standing($0, bookID: bookID) }.status
    }

    private func journalTypes() throws -> [String] {
        try store.pool.read { try String.fetchAll($0, sql: "SELECT type FROM journal ORDER BY seq") }
    }

    /// The server's answer to everything in the journal.
    private func answer(_ result: Shishoapp.JournalResultKind, reason: String = "") throws {
        let rows = try store.pendingJournal(capabilities: "", limit: 500)
        try store.applyJournalResults(rows.map { Shishoapp.JournalResult(id: $0.eventID, result: result, reason: reason) },
                                      sent: rows, capabilities: "")
    }

    func testAStartShowsAtOnceAndGivesWayToTheServersReadThrough() throws {
        try store.record(.start(book: 1), at: now)
        XCTAssertEqual(try status(1), "currently_reading")
        XCTAssertEqual(try journalTypes(), ["read_through_start"])
        let entry = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.first)
        XCTAssertTrue(entry.pending)
        XCTAssertLessThan(entry.id, 0)

        // Taken in: it shows until the feed brings the server's Read-through,
        // which it doesn't start a second one beside.
        let began = Date()
        try answer(.accepted)
        XCTAssertEqual(try status(1), "currently_reading")
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":7,"read_through":{"id":7,"book_id":1,"begin_day":"2027-01-15","outcome":"underway","paused":false}}],
         "cursor":3}
        """))
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.id).count, 1)
        try store.feedCaughtUp(since: began.addingTimeInterval(1))
        let confirmed = try store.pool.read { try CatalogStore.history($0) }
        XCTAssertEqual(confirmed.map(\.id), [7])
        XCTAssertFalse(confirmed[0].pending)
    }

    func testHistoryShowsThePacesReadingStatsLastSaid() throws {
        try store.apply(page("""
        {"entries":[
          {"kind":"read_through","id":7,"read_through":{"id":7,"book_id":1,"begin_day":"2027-01-01","end_day":"2027-01-09","outcome":"finished","paused":false}},
          {"kind":"read_through","id":8,"read_through":{"id":8,"book_id":2,"begin_day":"2027-01-10","outcome":"underway","paused":false}}],
         "cursor":3}
        """))
        func paces() throws -> [Int: Shishoapp.StatsPace?] {
            Dictionary(uniqueKeysWithValues: try store.pool.read { try CatalogStore.history($0) }.map { ($0.id, $0.pace) })
        }
        // A server too old to send paces leaves them out.
        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data(#"{"time_zone":"UTC"}"#.utf8)),
                            year: nil, fetchedAt: now)
        XCTAssertEqual(try paces(), [7: nil, 8: nil])

        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"time_zone":"UTC","read_through_paces":[{"read_through_id":7,"pace":{"listening_speed":1.35}}]}
        """.utf8)), year: nil, fetchedAt: now)
        // A year's copy has none, and hides none.
        try store.saveStats(makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data(#"{"time_zone":"UTC","read_through_paces":null}"#.utf8)),
                            year: 2027, fetchedAt: now)
        XCTAssertEqual(try paces(), [7: Shishoapp.StatsPace(listeningSpeed: 1.35), 8: nil])
    }

    func testDeletingAReadThroughNotYetSentDropsItsChoice() throws {
        try store.record(.finish(book: 1), at: now)
        let id = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)
        XCTAssertTrue(try store.pool.read { try CatalogStore.history($0) }.isEmpty)
        XCTAssertEqual(try journalTypes(), [])
    }

    func testARefusedChangeFallsAway() throws {
        try store.record(.rating(book: 2, units: 18), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.standing($0, bookID: 2) }.rating, 18)
        try answer(.refused, reason: "The Book doesn't exist, or you can no longer reach it.")
        XCTAssertNil(try store.pool.read { try CatalogStore.standing($0, bookID: 2) }.rating)
        XCTAssertEqual(try store.pool.read { try CatalogStore.journalNotes($0) }.count, 1)
    }

    func testTheTopOfToReadDownloadsInItsOrderWithItsFiles() throws {
        for id in [1, 2] { try store.record(.addToRead(book: id), at: now) }
        try store.record(.moveToRead(book: 2, after: nil), at: now)
        let entries = try store.pool.read { try CatalogStore.toReadDownloadables($0) }
        XCTAssertEqual(entries.map(\.bookID), [2, 1])
        XCTAssertEqual(entries.map(\.files), [1, 1], "each Book's audiobook can be downloaded")
    }

    func testCurrentlyReadingDownloadsTheFileEachBookIsReadIn() throws {
        try store.record(.start(book: 1), at: now)
        try store.record(.start(book: 3), at: now)
        try store.record(.pause(book: 3), at: now)
        try store.record(.addToRead(book: 2), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.currentlyReadingFiles($0) }, [10],
                       "a paused Book and one on To Read wait")
    }

    func testCurrentlyReadingWaitsToSeeWhichOfABooksFilesIsRead() throws {
        try store.apply(page("""
        {"entries":[{"kind":"book","id":4,"library_id":1,"book":{"id":4,"library_id":1,"title":"Book 4","sort_title":"Book 4",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[
          {"id":40,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600},
          {"id":41,"file_type":"epub","file_role":"main","size_bytes":10}]}}],"cursor":3}
        """))
        try store.record(.start(book: 4), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.currentlyReadingFiles($0) }, [],
                       "either File could be the one read")
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":41,"reading_position":{"file_id":41,"cfi":"epubcfi(/6/4!/4/2)","seconds":0,
         "percentage":0.1,"occurred_at":"2027-01-15T07:00:00Z","source":"web_reader"}}],"cursor":4}
        """))
        XCTAssertEqual(try store.pool.read { try CatalogStore.currentlyReadingFiles($0) }, [41])
    }

    func testToReadOrderFollowsMovesMadeOffline() throws {
        for id in [1, 2, 3] { try store.record(.addToRead(book: id), at: now) }
        try store.record(.moveToRead(book: 3, after: nil), at: now)
        try store.record(.moveToRead(book: 1, after: 2), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.toReadBooks($0) }.map(\.id), [3, 2, 1])
        XCTAssertEqual(try status(1), "to_read")

        // Starting a Book takes it off To Read.
        try store.record(.start(book: 2), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.toReadBooks($0) }.map(\.id), [3, 1])
    }

    func testAListMadeOfflineIsNamedByItsLocalIDUntilTheFeedBringsIt() throws {
        let id = try XCTUnwrap(try store.record(.createList(name: "Trip", description: nil, ordered: true), at: now))
        XCTAssertLessThan(id, 0)
        try store.record(.addToList(id: id, book: 2), at: now)
        try store.record(.addToList(id: id, book: 1), at: now)
        try store.record(.moveInList(id: id, book: 1, after: nil), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.listOrder($0, listID: id) }, [1, 2])
        let payloads = try store.pool.read { try Data.fetchAll($0, sql: "SELECT payload FROM journal WHERE type = 'list_add'") }
        let ref = try makeShishoDecoder().decode(Shishoapp.JournalListBookPayload.self, from: payloads[0])
        XCTAssertNil(ref.listId)
        let localID = try XCTUnwrap(ref.localId)

        let began = Date()
        try answer(.accepted)
        try store.apply(page("""
        {"entries":[{"kind":"list","id":40,"list":{"id":40,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":1,"username":"me"},
          "permission":"owner","books":[{"book_id":1,"sort_order":1,"added_at":"2027-01-01T00:00:00Z"},
          {"book_id":2,"sort_order":2,"added_at":"2027-01-01T00:00:00Z"}],"shares":[],"local_id":"\(localID)"}}],"cursor":3}
        """))
        try store.feedCaughtUp(since: began.addingTimeInterval(1))
        XCTAssertEqual(try store.pool.read { try CatalogStore.lists($0) }.map(\.id), [40])
    }

    /// The feed bringing the server's List 40 for the one made here as localID, holding books.
    private func feedBringsList(_ localID: String, books: [Int], since began: Date) throws {
        let entries = books.enumerated().map { place, book in
            #"{"book_id":\#(book),"sort_order":\#(place + 1),"added_at":"2027-01-01T00:00:00Z"}"#
        }.joined(separator: ",")
        try store.apply(page("""
        {"entries":[{"kind":"list","id":40,"list":{"id":40,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":1,"username":"me"},
          "permission":"owner","books":[\(entries)],"shares":[],"local_id":"\(localID)"}}],"cursor":3}
        """))
        try store.feedCaughtUp(since: began.addingTimeInterval(1))
    }

    func testAListOpenedByItsLocalIDIsFoundAfterTheFeedReplacesIt() throws {
        let localID = UUID().uuidString.lowercased()
        let id = try XCTUnwrap(try store.record(.createList(name: "Trip", description: nil, ordered: true, localID: localID), at: now))
        try store.record(.addToList(id: id, book: 1), at: now)
        // The row that opens the List, and the Book's related Lists, know the
        // local id it was made under, so the page needn't look it up.
        XCTAssertEqual(try store.pool.read { try CatalogStore.lists($0) }.map(\.localID), [localID])
        let related = try XCTUnwrap(store.pool.read { try CatalogStore.related($0, bookID: 1) })
        XCTAssertEqual(related.lists.map(\.link), [.list(id: id, name: "Trip", localID: localID)])
        // So does the Book page's Add to List sheet, which changes it by that id.
        XCTAssertEqual(try store.pool.read { try CatalogStore.listChoices($0, bookID: 1) }.map(\.localID), [localID])

        let began = Date()
        try answer(.accepted)
        try feedBringsList(localID, books: [1], since: began)
        // A page opened by the negative id only now couldn't look the local id up.
        XCTAssertNil(try store.pool.read { try CatalogStore.listLocalID($0, listID: id) })
        XCTAssertEqual(try store.pool.read { try CatalogStore.currentListID($0, listID: id, localID: localID) }, 40)
        XCTAssertEqual(try store.pool.read { try CatalogStore.list($0, id: 40) }?.name, "Trip")
    }

    func testAListChangeMadeAsTheFeedReplacesItsIDGoesToTheServersList() throws {
        let localID = UUID().uuidString.lowercased()
        let id = try XCTUnwrap(try store.record(.createList(name: "Trip", description: nil, ordered: true, localID: localID), at: now))
        try store.record(.addToList(id: id, book: 1), at: now)
        try store.record(.addToList(id: id, book: 2), at: now)
        let began = Date()
        try answer(.accepted)
        try feedBringsList(localID, books: [1, 2], since: began)

        // The page still holds the negative id the List had when it opened.
        try store.record(.moveInList(id: id, book: 2, after: nil, madeAs: localID), at: now)
        try store.record(.removeFromList(id: id, book: 1, madeAs: localID), at: now)
        try store.record(.addToList(id: id, book: 3, madeAs: localID), at: now)
        try store.record(.renameList(id: id, name: "Holiday", madeAs: localID), at: now)
        try store.record(.deleteList(id: id, madeAs: localID), at: now)
        let refs = try store.pool.read { db in
            try Row.fetchAll(db, sql: """
                SELECT json_extract(CAST(payload AS TEXT), '$.list_id') AS list_id, json_extract(CAST(payload AS TEXT), '$.local_id') AS local_id
                FROM journal ORDER BY seq
                """).map { "\(($0["list_id"] as Int?).map(String.init) ?? "nil") \(($0["local_id"] as String?) ?? "nil")" }
        }
        XCTAssertEqual(refs, Array(repeating: "40 nil", count: 5))
    }

    func testListeningOfflineStartsAndFinishesTheBook() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 3, percentage: 0.005, at: now.addingTimeInterval(3), atEnd: false, sitting: sitting)
        XCTAssertNil(try status(1), "a few seconds don't start a Book")
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        XCTAssertEqual(try status(1), "currently_reading")
        try store.recordPosition(fileID: 10, seconds: 560, percentage: 0.93, at: now.addingTimeInterval(20), atEnd: false, sitting: sitting)
        XCTAssertEqual(try status(1), "read", "the last minute is the end")

        // A Reference Book never starts.
        try store.record(.markReference(book: 2), at: now)
        let (other, _) = ListeningRules.play(nil, fileID: 20, at: now, percentage: 0)
        try store.recordPosition(fileID: 20, seconds: 30, percentage: 0.05, at: now.addingTimeInterval(30), atEnd: false, sitting: other)
        XCTAssertEqual(try status(2), "reference")
    }

    func testAPlaceIsAtTheEndByTheServersRule() {
        let audio = LayerFile(bookID: 1, supplement: false, duration: 120)
        XCTAssertTrue(ReadingLayer.reachesEnd(audio, seconds: 60, page: nil))
        XCTAssertFalse(ReadingLayer.reachesEnd(audio, seconds: 59.9, page: nil))
        XCTAssertFalse(ReadingLayer.reachesEnd(LayerFile(bookID: 1, supplement: false, duration: 60), seconds: 59, page: nil))
        let pages = LayerFile(bookID: 1, supplement: false, pageCount: 20)
        XCTAssertTrue(ReadingLayer.reachesEnd(pages, seconds: nil, page: 19))
        XCTAssertFalse(ReadingLayer.reachesEnd(pages, seconds: nil, page: 18))
        // A page is judged by the page count alone: without one, the source
        // says when it's at the end, whatever seconds come with it.
        XCTAssertFalse(ReadingLayer.reachesEnd(audio, seconds: 70, page: 0))
    }

    func testAStatusChangeThatDeletesTheReadThroughStillShowsItsNotSynced() throws {
        func pending(_ book: Int) throws -> Bool {
            try store.pool.read { try ReadingControlsState.pendingStatus($0, bookID: book) }
        }
        XCTAssertFalse(try pending(2))
        try store.record(.markReference(book: 2), at: now)
        XCTAssertTrue(try pending(2), "Mark as Reference, with no Read-through left to mark")
        try answer(.accepted)
        XCTAssertTrue(try pending(2), "until the feed brings it back")

        XCTAssertFalse(try pending(3))
        try store.record(.addToRead(book: 3), at: now)
        XCTAssertTrue(try pending(3), "To Read is a status too")
    }

    func testAReadThroughStartedByReadingKeepsItsIDSaveToSave() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        let first = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.first?.id)
        try store.recordPosition(fileID: 10, seconds: 20, percentage: 0.03, at: now.addingTimeInterval(20), atEnd: false, sitting: sitting)
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.id), [first])
    }

    func testAnOfflineRereadIsAPassOfItsOwn() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        try store.recordPosition(fileID: 10, seconds: 590, percentage: 0.98, at: now.addingTimeInterval(20), atEnd: true, sitting: sitting)
        try store.record(.addToRead(book: 1), at: now.addingTimeInterval(30))
        let (again, _) = ListeningRules.play(nil, fileID: 10, at: now.addingTimeInterval(40), percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(52), atEnd: false, sitting: again)
        let outcomes = try store.pool.read { try CatalogStore.history($0) }.map(\.outcome)
        XCTAssertEqual(outcomes, ["underway", "finished"])
    }

    func testDeletingAnOfflinePassLeavesTheNextOne() throws {
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        try store.record(.start(book: 1), at: now)
        let first = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.first { $0.outcome == "finished" }?.id)
        try store.record(.deleteReadThrough(id: first), at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.outcome), ["underway"])
        XCTAssertEqual(try journalTypes(), ["read_through_start"])
    }

    func testDeletingAnOfflineMarkAsReadLeavesTheOneMarkedAfterIt() throws {
        try store.record(.finish(book: 1), at: now)
        try store.record(.finish(book: 1), at: now.addingTimeInterval(60))
        let first = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.map(\.id).max(), "the first made")
        try store.record(.deleteReadThrough(id: first), at: now.addingTimeInterval(120))
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.outcome), ["finished"])
        XCTAssertEqual(try journalTypes(), ["read_through_finish"])
    }

    func testDeletingAnOfflineReadThroughLeavesAMarkAsReadAfterItsFinish() throws {
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        try store.record(.finish(book: 1), at: now.addingTimeInterval(60))
        let first = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.map(\.id).max(), "the one the start made")
        try store.record(.deleteReadThrough(id: first), at: now.addingTimeInterval(120))
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.outcome), ["finished"])
        XCTAssertEqual(try journalTypes(), ["read_through_finish"])
    }

    func testClearingAPlaceKeepsTheMovesNotSent() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        try store.record(.clearPosition(file: 10), at: now.addingTimeInterval(30))
        XCTAssertEqual(try journalTypes(), ["reading_position", "position_clear"])
        XCTAssertEqual(try status(1), "currently_reading")
        XCTAssertNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 10) })
    }

    // MARK: - The places deleting the Read-through underway takes back

    /// Book 4, with an audiobook and an EPUB to read and a supplement, and
    /// its Read-through 7 with outcome, as the feed brings them with the
    /// server's place in each File from before now; then this device
    /// listens to the audiobook.
    private func placesInBook4(outcome: String) throws {
        let end = outcome == "underway" ? "" : #""end_day":"2027-01-15","#
        let place = { (file: Int, cfi: String) in
            """
            {"kind":"reading_position","id":\(file),"reading_position":{"file_id":\(file),\(cfi)"seconds":60,"percentage":0.1,
             "occurred_at":"2027-01-15T07:00:00Z","source":"web_reader"}}
            """
        }
        try store.apply(page("""
        {"entries":[{"kind":"book","id":4,"library_id":1,"book":{"id":4,"library_id":1,"title":"Book 4","sort_title":"Book 4",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[
          {"id":40,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600},
          {"id":41,"file_type":"epub","file_role":"main","size_bytes":10},
          {"id":42,"file_type":"m4b","file_role":"supplement","size_bytes":10,"audiobook_duration_seconds":600}]}},
         {"kind":"read_through","id":7,"read_through":{"id":7,"book_id":4,"begin_day":"2027-01-14",\(end)"outcome":"\(outcome)",
          "paused":false}},
         \(place(40, "")),\(place(41, #""cfi":"epubcfi(/6/4!/4/2)","#)),\(place(42, ""))],"cursor":3}
        """))
        let (sitting, _) = ListeningRules.play(nil, fileID: 40, at: now, percentage: 0.1)
        try store.recordPosition(fileID: 40, seconds: 72, percentage: 0.12, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
    }

    /// The Files with a place, this device's own or the server's.
    private func placed() throws -> [Int] {
        try store.pool.read { db in
            try Int.fetchAll(db, sql: "SELECT file_id FROM local_positions UNION SELECT file_id FROM reading_positions ORDER BY file_id")
        }
    }

    /// Where Book 4's card and the player would start.
    private func book4Seconds() throws -> Double? {
        try store.pool.read { try CatalogStore.listenProgress($0, bookID: 4, ownDeviceID: "me") }?.seconds
    }

    /// The feed after the server took the delete in: the Read-through goes,
    /// and with it the places in the Book's main Files.
    private let book4Reset = """
        {"entries":[{"kind":"read_through","id":7,"deleted":true},{"kind":"reading_position","id":40,"deleted":true},
         {"kind":"reading_position","id":41,"deleted":true}],"cursor":4}
        """

    func testDeletingTheReadThroughUnderwayOpensTheBookAtTheStartAtOnce() throws {
        try placesInBook4(outcome: "underway")
        XCTAssertEqual(try book4Seconds(), 72)
        try store.record(.deleteReadThrough(id: 7), at: now.addingTimeInterval(30))
        XCTAssertEqual(try book4Seconds(), 0, "at once, as the server will")
        XCTAssertEqual(try placed(), [42], "the ebook's place goes too, and the supplement's stays")
        XCTAssertEqual(try journalTypes(), ["reading_position", "read_through_delete"], "the delete alone makes the server reset them")

        try answer(.accepted)
        try store.apply(page(book4Reset))
        XCTAssertEqual(try book4Seconds(), 0)
        XCTAssertEqual(try placed(), [42])
    }

    func testMarkingNotStartedOpensTheBookAtTheStartAtOnce() throws {
        try placesInBook4(outcome: "underway")
        try store.record(.notStarted(book: 4), at: now.addingTimeInterval(30))
        XCTAssertEqual(try book4Seconds(), 0)
        XCTAssertEqual(try placed(), [42])
    }

    func testDeletingAFinishedReadThroughLeavesThePlaces() throws {
        try placesInBook4(outcome: "finished")
        try store.record(.deleteReadThrough(id: 7), at: now.addingTimeInterval(30))
        XCTAssertEqual(try book4Seconds(), 72, "the server resets places only for the one underway")
        XCTAssertEqual(try placed(), [40, 41, 42])
    }

    func testAPlaceReachedAfterTheDeleteStays() throws {
        try placesInBook4(outcome: "underway")
        try store.record(.deleteReadThrough(id: 7), at: now.addingTimeInterval(30))
        XCTAssertEqual(try book4Seconds(), 0)
        // Read again, and listen.
        try store.record(.start(book: 4), at: now.addingTimeInterval(40))
        let (sitting, _) = ListeningRules.play(nil, fileID: 40, at: now.addingTimeInterval(40), percentage: 0)
        try store.recordPosition(fileID: 40, seconds: 30, percentage: 0.05, at: now.addingTimeInterval(70), atEnd: false, sitting: sitting)
        XCTAssertEqual(try book4Seconds(), 30)

        // The server resets the places reached by the delete, and keeps the
        // one reached since.
        try answer(.accepted)
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":7,"deleted":true},{"kind":"reading_position","id":41,"deleted":true},
         {"kind":"reading_position","id":40,"reading_position":{"file_id":40,"seconds":30,"percentage":0.05,
          "occurred_at":"2027-01-15T08:01:10Z","source":"shisho_app","device_id":"me"}}],"cursor":4}
        """))
        XCTAssertEqual(try book4Seconds(), 30)
        XCTAssertEqual(try placed(), [40, 42])
    }

    // MARK: - The places starting and adding to To Read take back

    func testReadingAgainOpensTheBookAtTheStartAtOnce() throws {
        try placesInBook4(outcome: "finished")
        let recorded = try store.recordChange(.start(book: 4), at: now.addingTimeInterval(30))
        XCTAssertEqual(recorded.resetFiles, [40, 41], "the player goes back with them")
        XCTAssertEqual(try book4Seconds(), 0, "at once, as the server's start will")
        XCTAssertEqual(try placed(), [42], "the ebook's place goes too, and the supplement's stays")
        XCTAssertEqual(try journalTypes(), ["reading_position", "read_through_start"], "the start alone makes the server reset them")
    }

    func testAPlaceReachedAfterReadingAgainStays() throws {
        try placesInBook4(outcome: "finished")
        try store.record(.start(book: 4), at: now.addingTimeInterval(30))
        let (sitting, _) = ListeningRules.play(nil, fileID: 40, at: now.addingTimeInterval(40), percentage: 0)
        try store.recordPosition(fileID: 40, seconds: 30, percentage: 0.05, at: now.addingTimeInterval(70), atEnd: false, sitting: sitting)
        XCTAssertEqual(try book4Seconds(), 30)
        XCTAssertEqual(try placed(), [40, 42])

        // The server starts the Read-through, resetting the places reached by then,
        // and keeps the one reached since.
        try answer(.accepted)
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":8,"read_through":{"id":8,"book_id":4,"begin_day":"2027-01-15","outcome":"underway",
          "paused":false}},{"kind":"reading_position","id":41,"deleted":true},
         {"kind":"reading_position","id":40,"reading_position":{"file_id":40,"seconds":30,"percentage":0.05,
          "occurred_at":"2027-01-15T08:01:10Z","source":"shisho_app","device_id":"me"}}],"cursor":4}
        """))
        XCTAssertEqual(try book4Seconds(), 30)
        XCTAssertEqual(try placed(), [40, 42])
    }

    func testAddingAReadBookToToReadOpensItAtTheStartAtOnce() throws {
        try placesInBook4(outcome: "finished")
        let recorded = try store.recordChange(.addToRead(book: 4), at: now.addingTimeInterval(30))
        XCTAssertEqual(recorded.resetFiles, [40, 41])
        XCTAssertEqual(try book4Seconds(), 0, "joining To Read plans a read from the start")
        XCTAssertEqual(try placed(), [42])
    }

    func testAddingToToReadWhileUnderwayLeavesThePlaces() throws {
        try placesInBook4(outcome: "underway")
        let recorded = try store.recordChange(.addToRead(book: 4), at: now.addingTimeInterval(30))
        XCTAssertEqual(recorded.resetFiles, [], "the server adds no Book with a Read-through underway")
        XCTAssertEqual(try book4Seconds(), 72)
        XCTAssertEqual(try placed(), [40, 41, 42])
    }

    func testMarkingReadLeavesThePlaces() throws {
        try placesInBook4(outcome: "underway")
        let recorded = try store.recordChange(.finish(book: 4), at: now.addingTimeInterval(30))
        XCTAssertEqual(recorded.resetFiles, [], "ending a Read-through resets nothing on the server")
        XCTAssertEqual(try book4Seconds(), 72)
        XCTAssertEqual(try placed(), [40, 41, 42])
    }

    func testDeletingAReadThroughMadeOfflineDropsEveryChoiceAboutIt() throws {
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        let id = try XCTUnwrap(store.pool.read { try CatalogStore.history($0) }.first?.id)
        try store.record(.deleteReadThrough(id: id), at: now)
        XCTAssertTrue(try store.pool.read { try CatalogStore.history($0) }.isEmpty)
        XCTAssertEqual(try journalTypes(), [])
    }

    func testAChangeIsConfirmedWhenTheFeedBringsItsBook() throws {
        try store.record(.finish(book: 1), at: now)
        try answer(.accepted)
        // The server's day differs from the phone's, as with a time zone set.
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"end_day":"2000-01-02","outcome":"finished","paused":false}}],
         "cursor":3}
        """))
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.id), [9])
        XCTAssertEqual(try store.pool.read { try Int.fetchOne($0, sql: "SELECT COUNT(*) FROM journal_applied") }, 0)
    }

    func testAFinishTheFeedBroughtBackIsntShownTwice() throws {
        try store.record(.finish(book: 1), at: now)
        let day = CatalogStore.day(now)
        try answer(.accepted)
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"end_day":"\(day)","outcome":"finished","paused":false}}],
         "cursor":3}
        """))
        XCTAssertEqual(try store.pool.read { try CatalogStore.history($0) }.map(\.id), [9])
    }

    func testMarkingReferenceDissolvesTheReadThroughUnderway() throws {
        try store.record(.start(book: 1), at: now)
        try store.record(.markReference(book: 1), at: now)
        XCTAssertEqual(try status(1), "reference")
        XCTAssertTrue(try store.pool.read { try CatalogStore.history($0) }.isEmpty)
        try store.record(.finish(book: 1), at: now)
        XCTAssertEqual(try status(1), "read")
    }

    // MARK: - Home

    func testRecentReferenceListsReferenceBooksOpenedHereLatestFirst() throws {
        try store.record(.markReference(book: 1), at: now)
        try store.record(.markReference(book: 2), at: now)
        try store.noteOpened(fileID: 10, at: now)
        try store.noteOpened(fileID: 20, at: now.addingTimeInterval(60))
        try store.noteOpened(fileID: 30, at: now.addingTimeInterval(120))
        XCTAssertEqual(try store.pool.read { try CatalogStore.recentReference($0) }.map(\.id), [2, 1], "only Reference Books")

        try store.noteOpened(fileID: 10, at: now.addingTimeInterval(180))
        XCTAssertEqual(try store.pool.read { try CatalogStore.recentReference($0) }.map(\.id), [1, 2])
        try store.clearRecent(bookIDs: [1])
        XCTAssertEqual(try store.pool.read { try CatalogStore.recentReference($0) }.map(\.id), [2])
        try store.record(.removeReference(book: 2), at: now)
        XCTAssertTrue(try store.pool.read { try CatalogStore.recentReference($0) }.isEmpty, "no longer Reference")
        try store.record(.markReference(book: 2), at: now)
        try store.clearRecent(bookIDs: nil)
        XCTAssertTrue(try store.pool.read { try CatalogStore.recentReference($0) }.isEmpty)
    }

    func testContinueCardsGoBackToTheFileUsedLast() throws {
        try store.record(.start(book: 1), at: now)
        let items = try store.pool.read { try CatalogStore.continueItems($0) }
        XCTAssertEqual(items.map(\.book.id), [1])
        XCTAssertEqual(items.first?.fileID, 10)
        XCTAssertEqual(items.first?.listens, true)

        try store.record(.markReference(book: 2), at: now)
        try store.noteOpened(fileID: 20, at: now)
        XCTAssertEqual(try store.pool.read { try CatalogStore.recentReferenceItems($0) }.map(\.fileID), [20])
    }

    // MARK: - Reading Stats

    private func cache(_ json: String, fetchedAt: Date) throws {
        let stats = try makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data(json.utf8))
        try store.saveStats(stats, year: nil, fetchedAt: fetchedAt)
    }

    private func allTime() throws -> ReadingStats {
        try XCTUnwrap(store.pool.read { try CatalogStore.stats($0, year: nil, ownDeviceID: "me") })
    }

    func testReadingStatsCountUnsyncedReadingOnce() throws {
        try cache("""
        {"year":null,"years":[2027],"time_zone":"UTC","totals":{"finished":1,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":600,"words_read":0,"average_rating":null},"pace":{},"periods":[{"year":2027,"month":null,"finished":1,
          "reading_seconds":0,"listening_seconds":600}],"genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],
          "places":[{"source":"shisho_app","device_id":"me","device_name":"iPhone","reading_seconds":0,"listening_seconds":600}]}
        """, fetchedAt: now)

        // Ten minutes listened offline, sent in two snapshots of one sitting.
        let start = Date(timeIntervalSince1970: 1_800_000_000)
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: start,
                                                              endedAt: start.addingTimeInterval(300), startPercentage: 0, endPercentage: 0.5,
                                                              duration: 300))
        XCTAssertEqual(try allTime().stats.totals.listeningSeconds, 900)
        XCTAssertEqual(try allTime().stats.places.first?.listeningSeconds, 900)

        // The first snapshot is taken in and Reading Stats fetched again,
        // counting it; the second adds only what's new.
        try answer(.accepted)
        let refetched = Date()
        try cache("""
        {"year":null,"years":[2027],"time_zone":"UTC","totals":{"finished":1,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":900,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
          "kinds":[],"ratings":[],"places":[]}
        """, fetchedAt: refetched)
        XCTAssertEqual(try allTime().stats.totals.listeningSeconds, 900, "not counted twice once the copy has it")
        try store.statsCaughtUp()
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 10, startedAt: start,
                                                              endedAt: start.addingTimeInterval(600), startPercentage: 0, endPercentage: 1,
                                                              duration: 600))
        XCTAssertEqual(try allTime().stats.totals.listeningSeconds, 1200)
        XCTAssertEqual(try allTime().unsyncedSeconds, 300)
    }

    func testReadingStatsSplitUnsyncedReadingAtMidnightAsTheServerDoes() throws {
        try cache("""
        {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
          "kinds":[],"ratings":[],"places":[]}
        """, fetchedAt: now)
        // An hour listened from 11:30pm on New Year's Eve, half in each year.
        let start = ISO8601DateFormatter().date(from: "2026-12-31T23:30:00Z")!
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "nye", fileID: 10, startedAt: start,
                                                              endedAt: start.addingTimeInterval(3600), startPercentage: 0, endPercentage: 0.5,
                                                              duration: 3600))
        let stats = try allTime().stats
        XCTAssertEqual(stats.totals.listeningSeconds, 3600)
        XCTAssertEqual(stats.periods.first { $0.year == 2026 }?.listeningSeconds, 1800)
        XCTAssertEqual(stats.periods.first { $0.year == 2027 }?.listeningSeconds, 1800)
        XCTAssertEqual(stats.years, [2027, 2026])
        XCTAssertEqual(try allTime().unsyncedSeconds, 3600)
    }

    func testReadingStatsCountFinishesMadeOffline() throws {
        try cache("""
        {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
          "kinds":[],"ratings":[],"places":[]}
        """, fetchedAt: now)
        try store.record(.finish(book: 1), at: now)
        try store.record(.start(book: 2), at: now)
        try store.record(.abandon(book: 2), at: now)
        let totals = try allTime().stats.totals
        XCTAssertEqual(totals.finished, 1)
        XCTAssertEqual(totals.didNotFinish, 1)
    }

    /// Reading Stats for year, or all time, fetched with finished Books
    /// finished and rereads of them.
    private func cacheStats(year: Int?, finished: Int = 0, rereads: Int = 0) throws {
        let stats = try makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: Data("""
        {"year":\(year.map(String.init) ?? "null"),"years":[],"time_zone":"UTC","totals":{"finished":\(finished),"rereads":\(rereads),
          "did_not_finish":0,"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],
          "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]}
        """.utf8))
        try store.saveStats(stats, year: year, fetchedAt: now)
    }

    private func totals(_ year: Int?) throws -> Shishoapp.StatsTotals {
        try XCTUnwrap(store.pool.read { try CatalogStore.stats($0, year: year, ownDeviceID: "me") }).stats.totals
    }

    func testReadingStatsCountARereadMadeEntirelyOffline() throws {
        try cacheStats(year: nil)
        try store.record(.finish(book: 1), at: now)
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        XCTAssertEqual(try totals(nil).finished, 2)
        XCTAssertEqual(try totals(nil).rereads, 1)
    }

    func testReadingStatsCountAnOfflineRereadOfAFinishSynced() throws {
        // Finished in June, as the copy counts.
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"begin_day":"2026-06-01","end_day":"2026-06-10",
          "outcome":"finished","paused":false}}],"cursor":3}
        """))
        try cacheStats(year: nil, finished: 1)
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        XCTAssertEqual(try totals(nil).finished, 2)
        XCTAssertEqual(try totals(nil).rereads, 1)
    }

    func testAFinishSyncedAfterAnOfflineOneIsTheReread() throws {
        // Another device finished Book 1 on a later day than this one, as
        // the feed brings it; once both reach the server, its is the reread.
        try store.record(.finish(book: 1), at: now)
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"begin_day":"2027-02-01","end_day":"2027-02-02",
          "outcome":"finished","paused":false}}],"cursor":3}
        """))
        try cacheStats(year: nil, finished: 1)
        XCTAssertEqual(try totals(nil).finished, 2)
        XCTAssertEqual(try totals(nil).rereads, 1)
    }

    func testAYearOnlyCountsTheRereadsFinishedInIt() throws {
        try cacheStats(year: 2026)
        try cacheStats(year: 2027)
        let december = Date(timeIntervalSince1970: try XCTUnwrap(CatalogStore.timestamp("2026-12-20T18:00:00Z")))
        try store.record(.finish(book: 1), at: december)
        try store.record(.start(book: 1), at: now)
        try store.record(.finish(book: 1), at: now)
        XCTAssertEqual(try totals(2026).finished, 1)
        XCTAssertEqual(try totals(2026).rereads, 0)
        XCTAssertEqual(try totals(2027).finished, 1)
        XCTAssertEqual(try totals(2027).rereads, 1)
    }
}

/// The status menu and Reading History word things as the web does.
final class ReadingWordingTests: XCTestCase {
    func testTheStatusMenuOffersTheWebsTransitions() {
        XCTAssertEqual(ReadingTransitions.available("currently_reading"), [.pause, .finish, .abandon])
        XCTAssertEqual(ReadingTransitions.available("paused"), [.resume, .finish, .abandon])
        XCTAssertEqual(ReadingTransitions.available(nil), [.start, .finish])
        XCTAssertEqual(ReadingTransitions.label(.start, status: "read", readBefore: true), "Read again")
        XCTAssertEqual(ReadingTransitions.label(.start, status: "reference", readBefore: false), "Start reading")
        XCTAssertEqual(ReadingTransitions.label(.start, status: "reference", readBefore: true), "Read again")
        XCTAssertFalse(ReadingTransitions.canQueue("paused"))
        XCTAssertTrue(ReadingTransitions.canQueue("read"))
    }

    func testHistoryDatesReadAsTheWebsDo() {
        func entry(_ outcome: String, _ begin: String?, _ end: String?) -> HistoryEntry {
            HistoryEntry(id: 1, book: nil, title: "", authors: "", outcome: outcome, paused: false, beginDay: begin, endDay: end, pending: false)
        }
        XCTAssertEqual(HistoryText.days(entry("underway", "2026-03-01", nil)), "Started Mar 1, 2026")
        XCTAssertEqual(HistoryText.days(entry("finished", "2026-03-01", "2026-03-09")), "Mar 1, 2026 to Mar 9, 2026")
        XCTAssertEqual(HistoryText.days(entry("finished", nil, "2026-03-09")), "Ended Mar 9, 2026, start date unknown")
        XCTAssertEqual(HistoryText.days(entry("abandoned", nil, nil)), "Dates unknown")
    }

    func testAPaceReadsAsTheWebsDoes() {
        XCTAssertNil(StatsText.paceLine(nil))
        XCTAssertNil(StatsText.paceLine(Shishoapp.StatsPace()))
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(listeningSpeed: 1.347)), "1.35×")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(listeningSpeed: 1.5)), "1.5×")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(listeningSpeed: 0.001)), "Under 0.01×")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(wordsPerMinute: 249.6, listeningSpeed: 1.35)), "250 words per minute · 1.35×")
        XCTAssertEqual(StatsText.pace(Shishoapp.StatsPace(listeningSpeed: 1.42)).map(\.value), ["1.42× real time"])
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(wordsPerMinute: 1.2)), "1 word per minute")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(comicPagesPerHour: 0.8)), "1 page per hour")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(pdfPagesPerHour: 1.6)), "2 pages per hour")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(wordsPerMinute: 0.3)), "Under 1 word per minute")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(comicPagesPerHour: 0.3)), "Under 1 page per hour")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(listeningSpeed: 1.125)), "1.13×", "halves up")
        XCTAssertEqual(StatsText.paceLine(Shishoapp.StatsPace(listeningSpeed: 0.005)), "0.01×")
    }

    func testADragIsAMoveAfterItsNewNeighbor() {
        XCTAssertNil(ReadingLayer.move(in: [1, 2, 3], from: 1, to: 1))
        XCTAssertEqual(ReadingLayer.move(in: [1, 2, 3], from: 2, to: 0).map { [$0.book, $0.after ?? 0] }, [3, 0])
        XCTAssertEqual(ReadingLayer.move(in: [1, 2, 3], from: 0, to: 2).map { [$0.book, $0.after ?? 0] }, [1, 3])
    }

    func testPlacesAreNamedAsTheWebNamesThem() {
        let places = StatsText.places([
            Shishoapp.StatsPlace(source: .webReader, readingSeconds: 600, listeningSeconds: 120),
            Shishoapp.StatsPlace(source: .shishoApp, deviceId: "me", deviceName: "iPhone", listeningSeconds: 900),
            Shishoapp.StatsPlace(source: .kobo, deviceId: "k", deviceName: "Kobo Libra", readingSeconds: 60),
        ], ownDeviceID: "me")
        XCTAssertEqual(places.map(\.label), ["iPhone (this device)", "Shisho web reader", "Shisho web player", "Kobo Libra"])
    }

    func testChartTicksMatchTheWebs() {
        XCTAssertEqual(ChartTicks.nice(18319), [0, 5000, 10000, 15000, 20000])
        XCTAssertEqual(ChartTicks.nice(0), [0, 1])
        let hours = ChartTicks.duration(7.2 * 3600)
        XCTAssertEqual(hours.ticks.map { $0 * hours.unit }, [0, 7200, 14400, 21600, 28800])
        XCTAssertEqual(hours.label(2), "2h")
        let minutes = ChartTicks.duration(25 * 60)
        XCTAssertEqual(minutes.unit, 60)
        XCTAssertEqual(minutes.label(10), "10m")
        XCTAssertEqual(minutes.label(0), "0")
        XCTAssertEqual(ChartTicks.roomy(1), [0, 1, 2], "a step more when the most is exactly the top tick")
        XCTAssertEqual(ChartTicks.roomy(5), [0, 2, 4, 6])
        XCTAssertEqual(ChartTicks.duration(4 * 3600, roomy: true).ticks, [0, 1, 2, 3, 4, 5])
    }

    func testOnlyADockedKeyboardOverTheTabBarCounts() {
        let screen = CGRect(x: 0, y: 0, width: 402, height: 874)
        func info(_ frame: CGRect, local: Bool = true) -> [AnyHashable: Any] {
            [UIResponder.keyboardFrameEndUserInfoKey: NSValue(cgRect: frame), UIResponder.keyboardIsLocalUserInfoKey: local]
        }
        let docked = CGRect(x: 0, y: 538, width: 402, height: 336)
        XCTAssertTrue(KeyboardRules.coversTabBar(info(docked), screen: screen, tabBar: 53))
        XCTAssertFalse(KeyboardRules.coversTabBar(info(docked, local: false), screen: screen, tabBar: 53), "another app's")
        XCTAssertFalse(KeyboardRules.coversTabBar(info(CGRect(x: 0, y: 830, width: 402, height: 44)), screen: screen, tabBar: 53),
                       "a hardware keyboard's bar of shortcuts")
        XCTAssertFalse(KeyboardRules.coversTabBar(info(CGRect(x: 40, y: 400, width: 320, height: 260)), screen: screen, tabBar: 53),
                       "a floating keyboard")
        XCTAssertFalse(KeyboardRules.coversTabBar(info(CGRect(x: 0, y: 874, width: 402, height: 336)), screen: screen, tabBar: 53),
                       "off the screen, going away")
    }

    func testTheRatingSheetsStarsSetQuarterStars() {
        XCTAssertEqual(RatingRules.units(at: 0), 1, "the start of the stars is a quarter star, never none")
        XCTAssertEqual(RatingRules.units(at: -0.2), 1, "nor is a drag back past them")
        XCTAssertEqual(RatingRules.units(at: 0.21), 5, "into the second star")
        XCTAssertEqual(RatingRules.units(at: 1.3), 20)
        XCTAssertEqual(RatingRules.step(0, by: 1), 1)
        XCTAssertEqual(RatingRules.step(1, by: -1), 0, "below a quarter is none")
        XCTAssertEqual(RatingRules.step(0, by: -1), 0)
        XCTAssertEqual(RatingRules.step(20, by: 1), 20, "five stars is the most")
    }

    func testDoneSavesOnlyAChangeToTheRating() {
        XCTAssertNil(RatingRules.saved(0))
        XCTAssertEqual(RatingRules.saved(14), 14)
        XCTAssertFalse(RatingRules.changed(14, opened: 14))
        XCTAssertTrue(RatingRules.changed(0, opened: 14), "clearing it is a change")
        XCTAssertFalse(RatingRules.changed(0, opened: nil))
        XCTAssertTrue(RatingRules.changed(1, opened: nil), "the first quarter star on an unrated Book")
    }

    func testABreakdownRowIsAShareOfTheBooksFinished() {
        let three = StatsText.BreakdownTotal(finished: 3, largest: 2)
        XCTAssertEqual(three.text(2), "2 books · 67%", "2 mysteries of 3 books")
        XCTAssertEqual(three.text(1), "1 book · 33%")
        XCTAssertEqual(three.share(2), 2.0 / 3)
        XCTAssertEqual(StatsText.BreakdownTotal(finished: 2, largest: 5).share(5), 1, "never past a whole")
        let older = StatsText.BreakdownTotal(finished: nil, largest: 4)
        XCTAssertEqual(older.text(2), "2 books", "no percent without the books to measure by")
        XCTAssertEqual(older.share(2), 0.5, "the bar against the largest row, as before")
        XCTAssertEqual(StatsText.share(0.004), "<1%")
        XCTAssertEqual(StatsText.share(0.256), "26%")
    }

    func testRereadsAreCountedInWords() {
        XCTAssertEqual(StatsText.rereads(1), "1 reread")
        XCTAssertEqual(StatsText.rereads(2), "2 rereads")
    }

    func testTotalsGoToDaysAsTheWebs() {
        XCTAssertEqual(StatsText.totalDuration(526_800), "6d 2h 20m")
        XCTAssertEqual(StatsText.totalHours(526_800), "146h 20m")
        XCTAssertEqual(StatsText.totalDuration(3661), "1h 1m")
        XCTAssertNil(StatsText.totalHours(3661))
    }

    func testMovesFollowTheWebsRule() {
        var order = [1, 2, 3, 4]
        ReadingLayer.move(4, after: nil, in: &order)
        XCTAssertEqual(order, [4, 1, 2, 3])
        ReadingLayer.move(4, after: 2, in: &order)
        XCTAssertEqual(order, [1, 2, 4, 3])
        ReadingLayer.move(1, after: 9, in: &order)
        XCTAssertEqual(order, [1, 2, 4, 3], "a Book whose neighbor is gone stays where it is")
    }
}
