import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

/// A feed page, and a change recorded here, rebuilds only the part of the
/// reading layer it names, and leaves exactly what rebuilding everything
/// would.
final class ReadingLayerScopeTests: XCTestCase {
    private var store: CatalogStore!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private var cursor = 1

    private func audiobook(_ id: Int, role: String = "main") -> String {
        """
        {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":\(id * 10),"file_type":"m4b","file_role":"\(role)",
         "size_bytes":10,"audiobook_duration_seconds":600}]}}
        """
    }

    private func json(_ value: Int?) -> String { value.map(String.init) ?? "null" }

    private func json(_ value: String?) -> String { value.map { "\"\($0)\"" } ?? "null" }

    private func userBook(_ id: Int, rating: Int? = nil, toRead: Int? = nil, reference: Bool = false) -> String {
        """
        {"kind":"user_book","id":\(id),"user_book":{"book_id":\(id),"rating":\(json(rating)),"to_read_position":\(json(toRead)),"reference":\(reference)}}
        """
    }

    private func readThrough(_ id: Int, book: Int?, outcome: String, begin: String? = "2026-05-01", end: String? = nil) -> String {
        """
        {"kind":"read_through","id":\(id),"read_through":{"id":\(id),"book_id":\(json(book)),"begin_day":\(json(begin)),
         "end_day":\(json(end)),"outcome":"\(outcome)","paused":false,"book_title":"Book","book_authors":[]}}
        """
    }

    private func list(_ id: Int, name: String, ordered: Bool, books: [Int], localID: String? = nil) -> String {
        let members = books.enumerated().map { index, book in
            """
            {"book_id":\(book),"sort_order":\(ordered ? String(index + 1) : "null"),"added_at":"2026-0\(index % 9 + 1)-01T00:00:00Z"}
            """
        }.joined(separator: ",")
        return """
        {"kind":"list","id":\(id),"list":{"id":\(id),"name":"\(name)","is_ordered":\(ordered),"default_sort":"\(ordered ? "manual" : "added_at_desc")",
         "owner":{"id":1,"username":"me"},"permission":"owner","books":[\(members)],"shares":[]\(localID.map { ",\"local_id\":\"\($0)\"" } ?? "")}}
        """
    }

    /// A List as the server sends it, in its order: each member is a Book
    /// and the hour after the start of 2026 it was added, given newest first
    /// for an unordered List, and in place order for an ordered one.
    private func feedList(_ id: Int, ordered: Bool, _ members: [(book: Int, hour: Int)], localID: String? = nil) -> String {
        let formatter = ISO8601DateFormatter()
        let books = members.enumerated().map { index, member -> String in
            let added = formatter.string(from: Date(timeIntervalSince1970: 1_767_225_600 + Double(member.hour) * 3600))
            return "{\"book_id\":\(member.book),\"sort_order\":\(ordered ? String(index + 1) : "null"),\"added_at\":\"\(added)\"}"
        }.joined(separator: ",")
        return """
        {"kind":"list","id":\(id),"list":{"id":\(id),"name":"List \(id)","is_ordered":\(ordered),"default_sort":"\(ordered ? "manual" : "added_at_desc")",
         "owner":{"id":1,"username":"me"},"permission":"owner","books":[\(books)],"shares":[]\(localID.map { ",\"local_id\":\"\($0)\"" } ?? "")}}
        """
    }

    /// The hour a Book was added at, as a date to record a change at.
    private func hour(_ hour: Int) -> Date { Date(timeIntervalSince1970: 1_767_225_600 + Double(hour) * 3600) }

    /// Records every row written to a List's Books from here on, as
    /// table:book, for written.
    private func watchListWrites() throws {
        try store.pool.write { db in
            try db.execute(sql: "CREATE TABLE written (row TEXT NOT NULL)")
            for table in ["list_books", "synced_list_books"] {
                for (event, row) in [("INSERT", "NEW"), ("UPDATE", "NEW"), ("DELETE", "OLD")] {
                    try db.execute(sql: """
                        CREATE TRIGGER \(table)_\(event.lowercased()) AFTER \(event) ON \(table)
                        BEGIN INSERT INTO written VALUES ('\(table):' || \(row).book_id); END
                        """)
                }
            }
        }
    }

    /// The rows written since the last call.
    private func written() throws -> [String] {
        try store.pool.write { db in
            let rows = try String.fetchAll(db, sql: "SELECT row FROM written ORDER BY row")
            try db.execute(sql: "DELETE FROM written")
            return rows
        }
    }

    private func page(_ entries: String...) throws {
        cursor += 1
        let json = "{\"entries\":[\(entries.joined(separator: ","))],\"cursor\":\(cursor)}"
        try store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8)))
    }

    override func setUpWithError() throws {
        store = try CatalogStore(path: FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".sqlite").path)
        try store.startOverIfNeeded()
        let books = (1...14).map { audiobook($0) }.joined(separator: ",")
        try page(
            #"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}"#, books,
            userBook(1, rating: 12, toRead: 1), userBook(2, toRead: 2), userBook(3, toRead: 3), userBook(4, rating: 20), userBook(6, rating: 8),
            readThrough(70, book: 4, outcome: "finished", end: "2026-05-09"), readThrough(71, book: 5, outcome: "underway"),
            readThrough(72, book: nil, outcome: "finished", end: "2026-01-02"),
            list(40, name: "Favorites", ordered: true, books: [1, 2, 3, 4]), list(41, name: "Someday", ordered: false, books: [5, 6])
        )
    }

    /// What screens read of the reading record, row by row.
    private func layer() throws -> [[String]] {
        try store.pool.read { db in
            try [
                "SELECT book_id, rating, to_read_position, reference, page_flow FROM user_books ORDER BY book_id",
                """
                SELECT id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title, book_authors, pending, ended_here
                FROM read_throughs ORDER BY id
                """,
                "SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending FROM lists ORDER BY id",
                "SELECT list_id, book_id, sort_order, added_at, tiebreak FROM list_books ORDER BY list_id, book_id",
            ].map { sql in
                try Row.fetchAll(db, sql: sql).map { row in
                    row.databaseValues.map { $0.isNull ? "∅" : $0.description }.joined(separator: "|")
                }
            }
        }
    }

    /// The layer matches what rebuilding everything leaves.
    private func assertWhole(_ step: String, line: UInt = #line) throws {
        let partial = try layer()
        try store.pool.write { try CatalogStore.rebuildLayer($0) }
        XCTAssertEqual(try layer(), partial, "after \(step)", line: line)
    }

    /// Records change and checks the layer against rebuilding everything.
    @discardableResult
    private func record(_ change: ReadingChange, at date: Date? = nil, line: UInt = #line) throws -> Int? {
        let made = try store.record(change, at: date ?? now)
        try assertWhole("recording \(change)", line: line)
        return made
    }

    private func localReadThrough(_ book: Int) throws -> Int {
        try XCTUnwrap(store.pool.read { try Int.fetchOne($0, sql: "SELECT id FROM read_throughs WHERE book_id = ? AND id < 0", arguments: [book]) })
    }

    private func acceptAll() throws {
        let rows = try store.pendingJournal(capabilities: "", limit: 500)
        try store.applyJournalResults(rows.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted, reason: "") },
                                      sent: rows, capabilities: "")
    }

    private func localID(_ list: Int) throws -> String {
        try XCTUnwrap(store.pool.read { try String.fetchOne($0, sql: "SELECT local_id FROM lists WHERE id = ?", arguments: [list]) })
    }

    func testAFeedPageRebuildsOnlyWhatItNames() throws {
        // Rows the page has no business with, left stale on purpose.
        try store.pool.write { db in
            try db.execute(sql: "UPDATE lists SET name = 'Stale' WHERE id = 41")
            try db.execute(sql: "UPDATE list_books SET added_at = 1 WHERE list_id = 41")
            try db.execute(sql: "UPDATE user_books SET rating = 1 WHERE book_id = 6")
            try db.execute(sql: "UPDATE read_throughs SET outcome = 'abandoned' WHERE id = 70")
        }
        try page(userBook(5, rating: 5), readThrough(73, book: 5, outcome: "finished", end: "2026-06-01"),
                 list(40, name: "Best", ordered: true, books: [1]))

        XCTAssertEqual(try store.pool.read { try CatalogStore.standing($0, bookID: 5) }.rating, 5)
        XCTAssertEqual(try store.pool.read { try CatalogStore.list($0, id: 40) }?.name, "Best")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM read_throughs WHERE book_id = 5 ORDER BY id") }, [71, 73])
        XCTAssertEqual(try store.pool.read { try CatalogStore.list($0, id: 41) }?.name, "Stale", "a List the page doesn't name")
        XCTAssertEqual(try store.pool.read { try Double.fetchAll($0, sql: "SELECT added_at FROM list_books WHERE list_id = 41") }, [1, 1])
        XCTAssertEqual(try store.pool.read { try CatalogStore.standing($0, bookID: 6) }.rating, 1, "a Book the page doesn't name")
        XCTAssertEqual(try store.pool.read { try String.fetchOne($0, sql: "SELECT outcome FROM read_throughs WHERE id = 70") }, "abandoned")
    }

    func testARecordedChangeRebuildsOnlyWhatItTouches() throws {
        try store.pool.write { db in
            try db.execute(sql: "UPDATE lists SET name = 'Stale' WHERE id = 41")
            try db.execute(sql: "UPDATE user_books SET rating = 1 WHERE book_id = 6")
            try db.execute(sql: "UPDATE read_throughs SET outcome = 'abandoned' WHERE id = 70")
        }
        try store.record(.rating(book: 7, units: 10), at: now)
        try store.record(.renameList(id: 40, name: "Best"), at: now)

        XCTAssertEqual(try store.pool.read { try CatalogStore.standing($0, bookID: 7) }.rating, 10)
        XCTAssertEqual(try store.pool.read { try CatalogStore.list($0, id: 40) }?.name, "Best")
        XCTAssertEqual(try store.pool.read { try CatalogStore.list($0, id: 41) }?.name, "Stale", "a List the changes don't name")
        XCTAssertEqual(try store.pool.read { try CatalogStore.standing($0, bookID: 6) }.rating, 1, "a Book the changes don't name")
        XCTAssertEqual(try store.pool.read { try String.fetchOne($0, sql: "SELECT outcome FROM read_throughs WHERE id = 70") }, "abandoned")
    }

    func testARefusedChangeLeavesWhatRebuildingEverythingWould() throws {
        try store.record(.moveToRead(book: 1, after: 3), at: now)
        try store.record(.start(book: 2), at: now)
        try store.record(.rating(book: 7, units: 10), at: now)
        try store.record(.addToList(id: 41, book: 8), at: now)
        let made = try XCTUnwrap(store.record(.createList(name: "Refused", description: nil, ordered: true), at: now))
        try store.record(.addToList(id: made, book: 3), at: now)
        try store.record(.deleteReadThrough(id: 70), at: now)
        try assertWhole("the changes")
        let rows = try store.pendingJournal(capabilities: "", limit: 500)
        let refused: Set<String> = ["to_read_move", "read_through_start", "list_add", "list_create", "read_through_delete"]
        try store.applyJournalResults(rows.map {
            Shishoapp.JournalResult(id: $0.eventID, result: refused.contains($0.type) ? .refused : .accepted, reason: "")
        }, sent: rows, capabilities: "")
        try assertWhole("the refusals")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT book_id FROM user_books WHERE to_read_position IS NOT NULL ORDER BY to_read_position") },
                       [1, 2, 3])
    }

    func testADeletedReadThroughTheFeedBringsWithoutItsBookStaysDeleted() throws {
        try store.record(.deleteReadThrough(id: 70), at: now)
        // Book 4 is deleted on the server, which keeps its Read-throughs
        // without it, and the feed brings 70 again after that.
        try page(readThrough(70, book: nil, outcome: "finished", end: "2026-05-09"))
        try page(readThrough(70, book: nil, outcome: "finished", end: "2026-05-09"))
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM read_throughs WHERE id = 70") }, [])
        try assertWhole("the feed bringing it")
    }

    func testADeleteGivenItsIDOnCatchingUpLeavesWhatRebuildingEverythingWould() throws {
        // A listen made offline and finished by its places, then deleted:
        // the delete waits for the id of the Read-through they make.
        let (sitting, _) = ListeningRules.play(nil, fileID: 10, at: now, percentage: 0)
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        try store.recordPosition(fileID: 10, seconds: 590, percentage: 0.98, at: now.addingTimeInterval(20), atEnd: true, sitting: sitting)
        let id = try XCTUnwrap(store.pool.read { try Int.fetchOne($0, sql: "SELECT id FROM read_throughs WHERE book_id = 1") })
        try store.record(.deleteReadThrough(id: id), at: now.addingTimeInterval(30))
        try assertWhole("the delete")
        let began = Date()
        try acceptAll()
        try assertWhole("its places taken in")
        let today = CatalogStore.day(now)
        try page(readThrough(400, book: 1, outcome: "finished", begin: today, end: today))
        try assertWhole("the feed bringing it")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM read_throughs WHERE book_id = 1") }, [],
                       "hidden while the delete waits for its id")
        try page(readThrough(401, book: 1, outcome: "abandoned", begin: "2026-05-01", end: "2026-05-02"))
        try assertWhole("the feed bringing another")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM read_throughs WHERE book_id = 1") }, [401])

        try store.feedCaughtUp(since: began.addingTimeInterval(1))
        try assertWhole("catching up")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT id FROM read_throughs WHERE book_id = 1") }, [401],
                       "the delete hides it")
    }

    func testAPageTakingOffAMovesAnchorLeavesWhatRebuildingEverythingWould() throws {
        // To Read is 1, 2, 3. Book 1 moves after 3, then 3 starts, which
        // takes it off To Read here: 2, 1.
        try store.record(.moveToRead(book: 1, after: 3), at: now)
        try store.record(.start(book: 3), at: now)
        try assertWhole("the changes")
        // The server takes 3 off To Read, so the move has no anchor.
        try page(userBook(3))
        try assertWhole("the anchor leaving To Read")
    }

    /// A Book with audiobook Files of its own, as a feed entry.
    private func book(_ id: Int, files: [Int]) -> String {
        let files = files.map { file in
            """
            {"id":\(file),"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600}
            """
        }.joined(separator: ",")
        return """
        {"kind":"book","id":\(id),"library_id":1,"book":{"id":\(id),"library_id":1,"title":"Book \(id)","sort_title":"Book \(id)",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[\(files)]}}
        """
    }

    func testASessionTakenInAfterItsFileMovedLeavesTheBookItMovedToConfirmed() throws {
        // A Reading Session in Book 11's File waits to be sent.
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 110, startedAt: now,
                                                              endedAt: now.addingTimeInterval(300), startPercentage: 0,
                                                              endPercentage: 0.5, duration: 300))
        // On the web the File moves to Book 5, whose Read-through 71 is
        // underway, so the session holds reading 71 hasn't sent.
        try page(book(5, files: [50, 110]))
        try page(book(11, files: []))
        func pending() throws -> Bool? {
            try store.pool.read { try Bool.fetchOne($0, sql: "SELECT pending FROM read_throughs WHERE id = 71") }
        }
        XCTAssertEqual(try pending(), true)
        try assertWhole("the File moving")
        let began = Date()
        try acceptAll()
        try store.feedCaughtUp(since: began.addingTimeInterval(1))
        XCTAssertEqual(try pending(), false, "the feed has what the session holds")
        try assertWhole("catching up")
    }

    func testASessionRefusedAfterItsFileMovedLeavesTheBookItMovedToConfirmed() throws {
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 110, startedAt: now,
                                                              endedAt: now.addingTimeInterval(300), startPercentage: 0,
                                                              endPercentage: 0.5, duration: 300))
        try page(book(5, files: [50, 110]))
        try page(book(11, files: []))
        let rows = try store.pendingJournal(capabilities: "", limit: 500)
        try store.applyJournalResults(rows.map { Shishoapp.JournalResult(id: $0.eventID, result: .refused, reason: "") },
                                      sent: rows, capabilities: "")
        XCTAssertEqual(try store.pool.read { try Bool.fetchOne($0, sql: "SELECT pending FROM read_throughs WHERE id = 71") }, false)
        try assertWhole("the refusal")
    }

    func testAFileMovedToAnotherBookLeavesWhatRebuildingEverythingWould() throws {
        try page(book(11, files: [110, 111]))
        // Listened to offline in Book 11's second File, which starts it.
        let (sitting, _) = ListeningRules.play(nil, fileID: 111, at: now, percentage: 0)
        try store.recordPosition(fileID: 111, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        try assertWhole("the place")
        // On the web the File moves to Book 12; each Book comes on a page of
        // its own.
        try page(book(11, files: [110]))
        try assertWhole("the File leaving its Book")
        try page(book(12, files: [120, 111]))
        try assertWhole("the File reaching another Book")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT book_id FROM read_throughs WHERE id < 0") }, [12],
                       "the place starts the Book its File is in now")
    }

    func testEachPageLeavesWhatRebuildingEverythingWould() throws {
        try assertWhole("the first page")

        // Changes the server took in, waiting for the feed to bring them back.
        try record(.rating(book: 7, units: 10), at: now)
        try record(.addToRead(book: 8), at: now)
        try record(.start(book: 9), at: now)
        let trip = try XCTUnwrap(record(.createList(name: "Trip", description: nil, ordered: true), at: now))
        let tripLocalID = try localID(trip)
        try record(.addToList(id: trip, book: 1), at: now)
        try record(.addToList(id: trip, book: 2), at: now)
        try record(.finish(book: 13), at: now)
        // Taken in, though the feed never brings them back.
        try record(.rating(book: 3, units: 6), at: now)
        try record(.renameList(id: 40, name: "Taken in"), at: now)
        let began = Date()
        try acceptAll()

        // Changes not sent yet, of every kind.
        try record(.moveToRead(book: 8, after: nil), at: now)
        try record(.moveToRead(book: 1, after: 3), at: now)
        try record(.removeFromToRead(book: 3), at: now)
        try record(.finish(book: 5), at: now)
        try record(.pause(book: 9), at: now)
        try record(.resume(book: 9), at: now)
        try record(.pause(book: 9), at: now)
        try record(.markReference(book: 6), at: now)
        try record(.removeReference(book: 6), at: now.addingTimeInterval(1))
        try record(.markReference(book: 14), at: now)
        try record(.rating(book: 1, units: nil), at: now)
        try record(.abandon(book: 9), at: now.addingTimeInterval(2))
        try record(.deleteReadThrough(id: 70), at: now)
        try record(.renameList(id: 40, name: "Renamed"), at: now)
        try record(.addToList(id: 40, book: 7), at: now)
        try record(.removeFromList(id: 40, book: 2), at: now)
        try record(.moveInList(id: 40, book: 4, after: nil), at: now)
        try record(.addToList(id: 41, book: 8), at: now)
        try record(.deleteList(id: 41), at: now)
        try record(.moveInList(id: trip, book: 2, after: nil), at: now)
        let offline = try XCTUnwrap(record(.createList(name: "Offline", description: "Made here", ordered: false), at: now))
        try record(.addToList(id: offline, book: 3), at: now)
        try record(.addToRead(book: 11), at: now)
        try record(.deleteReadThrough(id: 72), at: now)
        // A start not sent yet, deleted with its Read-through, puts Book 2 back on To
        // Read; another taken back with Mark as not started.
        try record(.start(book: 2), at: now)
        try record(.deleteReadThrough(id: localReadThrough(2)), at: now)
        try record(.start(book: 12), at: now)
        try record(.notStarted(book: 12), at: now)
        try record(.clearPosition(file: 40), at: now)
        // A List the server made from its create, whose answer never came.
        let unanswered = try XCTUnwrap(record(.createList(name: "Unanswered", description: nil, ordered: true), at: now))
        let unansweredLocalID = try localID(unanswered)
        try record(.addToList(id: unanswered, book: 5), at: now)
        // Places that start a Read-through, and finish one.
        let (sitting, _) = ListeningRules.play(nil, fileID: 100, at: now, percentage: 0)
        try store.recordPosition(fileID: 100, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: sitting)
        let (again, _) = ListeningRules.play(nil, fileID: 110, at: now, percentage: 0)
        try store.recordPosition(fileID: 110, seconds: 12, percentage: 0.02, at: now.addingTimeInterval(12), atEnd: false, sitting: again)
        try store.recordPosition(fileID: 110, seconds: 590, percentage: 0.98, at: now.addingTimeInterval(30), atEnd: true, sitting: again)
        try assertWhole("the places")
        // The listen's Read-through, deleted: the delete waits for its id.
        try record(.deleteReadThrough(id: localReadThrough(11)), at: now.addingTimeInterval(40))
        try assertWhole("the changes")

        // The server takes a Book off To Read, moving its neighbors up, and
        // brings a rating taken in.
        try page(userBook(2), userBook(7, rating: 10))
        try assertWhole("To Read losing a Book")
        // It brings the Read-through a start began, changes one whose Book is
        // gone, and moves another off its Book.
        try page(
            readThrough(300, book: 9, outcome: "underway", begin: "2026-06-01"),
            readThrough(72, book: nil, outcome: "finished", end: "2026-01-03"),
            readThrough(70, book: nil, outcome: "finished", end: "2026-05-09"),
            readThrough(301, book: 12, outcome: "finished", end: "2026-06-02")
        )
        try assertWhole("Read-throughs")
        // The List made offline arrives under the server's id.
        try page(list(50, name: "Trip", ordered: true, books: [1, 2], localID: tripLocalID))
        try assertWhole("the List made offline")
        // The server changes a List with changes laid over it, and deletes one.
        try page(list(40, name: "Favorites", ordered: true, books: [1, 2, 3, 4, 5]), #"{"kind":"list","id":41,"deleted":true}"#)
        try assertWhole("the Lists")
        try page(list(60, name: "Unanswered", ordered: true, books: [5], localID: unansweredLocalID))
        try assertWhole("the List whose create had no answer")
        try page(#"{"kind":"list","id":60,"deleted":true}"#)
        try assertWhole("that List deleted")
        // To Read gains the Book added here, and the finish taken in arrives.
        try page(userBook(8, toRead: 4), readThrough(302, book: 13, outcome: "finished", begin: nil, end: "2027-01-15"), userBook(13))
        try assertWhole("To Read gaining a Book")
        // A Book's own entry, whose File no longer starts it, and nothing else.
        try page(audiobook(10, role: "supplement"))
        try assertWhole("a Book")

        try store.feedCaughtUp(since: began.addingTimeInterval(1))
        try assertWhole("catching up")
    }

    func testAListChangeWritesOnlyTheBooksItMoves() throws {
        // Newest first, three Books at a time.
        let members = (101...140).map { (book: $0, hour: (140 - $0) / 3) }
        try page(feedList(42, ordered: false, members), feedList(43, ordered: true, members))
        try watchListWrites()

        try record(.addToList(id: 42, book: 7))
        XCTAssertEqual(try written(), ["list_books:7"], "the newest goes first")
        try record(.addToList(id: 42, book: 8), at: hour(6))
        XCTAssertEqual(try written(), ["list_books:8"], "added along with others, it goes after them")
        try record(.addToList(id: 43, book: 7))
        XCTAssertEqual(try written(), ["list_books:7"])
        try record(.moveInList(id: 43, book: 111, after: 112))
        XCTAssertEqual(try written(), ["list_books:111", "list_books:112"], "only the Books whose place changed")
        try record(.removeFromList(id: 42, book: 101))
        XCTAssertEqual(try written(), ["list_books:101"])
        try record(.removeFromList(id: 43, book: 101))
        XCTAssertEqual(try written(), ["list_books:101"])

        // The server adds a Book first, one along with others, and one last,
        // and takes one out.
        var brought = members.filter { $0.book != 119 }
        brought.insert((book: 151, hour: 20), at: 0)
        let along = try XCTUnwrap(brought.lastIndex { $0.hour == 5 })
        brought.insert((book: 150, hour: 5), at: along + 1)
        brought.append((book: 152, hour: -1))
        try page(feedList(42, ordered: false, brought))
        try assertWhole("the page")
        XCTAssertEqual(try written(), ["list_books:119", "list_books:150", "list_books:151", "list_books:152",
                                       "synced_list_books:119", "synced_list_books:150", "synced_list_books:151", "synced_list_books:152"])
    }

    func testLargeListsLeaveWhatRebuildingEverythingWould() throws {
        let ordered = (201...500).map { (book: $0, hour: $0 % 7) }
        let unordered = (501...800).map { (book: $0, hour: (800 - $0) / 3) }
        try page(feedList(44, ordered: true, ordered), feedList(45, ordered: false, unordered))
        try assertWhole("the Lists")

        // Unordered: first, among the others, along with others, and last.
        try record(.addToList(id: 45, book: 1))
        try record(.addToList(id: 45, book: 2), at: hour(50))
        try record(.addToList(id: 45, book: 3), at: hour(50))
        try record(.addToList(id: 45, book: 4), at: hour(-10))
        try record(.removeFromList(id: 45, book: 501))
        try record(.removeFromList(id: 45, book: 650))
        try record(.removeFromList(id: 45, book: 800))
        // Ordered: last, then moved first, last, and among the others.
        try record(.addToList(id: 44, book: 1))
        try record(.moveInList(id: 44, book: 1, after: nil))
        try record(.moveInList(id: 44, book: 201, after: 1))
        try record(.moveInList(id: 44, book: 300, after: 500))
        try record(.moveInList(id: 44, book: 499, after: 350))
        try record(.removeFromList(id: 44, book: 1))
        try record(.removeFromList(id: 44, book: 400))
        try record(.removeFromList(id: 44, book: 500))
        try record(.addToList(id: 44, book: 2))

        // The server brings both changed: a Book moved and one added.
        var renumbered = ordered.filter { $0.book != 250 }
        renumbered.insert((book: 250, hour: 0), at: 0)
        renumbered.append((book: 5, hour: 9))
        try page(feedList(44, ordered: true, renumbered))
        try assertWhole("the ordered List")
        var newer = unordered.filter { $0.book != 700 }
        newer.insert((book: 6, hour: 200), at: 0)
        newer.insert((book: 7, hour: 50), at: try XCTUnwrap(newer.lastIndex { $0.hour == 50 }) + 1)
        newer.append((book: 8, hour: -20))
        try page(feedList(45, ordered: false, newer))
        try assertWhole("the unordered List")

        // A large List made offline, which the feed brings under the
        // server's id.
        let made = try XCTUnwrap(record(.createList(name: "Made here", description: nil, ordered: true)))
        for book in 801...900 { try store.record(.addToList(id: made, book: book), at: now) }
        try record(.moveInList(id: made, book: 900, after: nil))
        let localID = try localID(made)
        try page(feedList(46, ordered: true, (801...900).map { (book: $0, hour: 0) }, localID: localID))
        try assertWhole("the List made offline")

        // One deleted, and one whose access is lost.
        try page(#"{"kind":"list","id":44,"deleted":true}"#)
        try assertWhole("a List deleted")
        try store.reconcileAccess(Shishoapp.FeedAccess(libraryIds: [1], listIds: [40, 41, 46]), force: true)
        try assertWhole("a List's access lost")
        XCTAssertEqual(try store.pool.read { try Int.fetchAll($0, sql: "SELECT DISTINCT list_id FROM list_books ORDER BY list_id") }, [40, 41, 46])
    }
}
