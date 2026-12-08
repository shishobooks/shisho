import Foundation
import GRDB
import ShishoAPI

/// A change to the user's reading record made on the device, sent through
/// the journal (ADR 0024).
enum ReadingChange: Equatable, Sendable {
    case start(book: Int)
    case finish(book: Int)
    case abandon(book: Int)
    case pause(book: Int)
    case resume(book: Int)
    /// Mark as not started: the Read-through underway goes.
    case notStarted(book: Int)
    /// A Read-through from Reading History, by its id here.
    case deleteReadThrough(id: Int)
    case markReference(book: Int)
    case removeReference(book: Int)
    /// Quarter stars, 1 to 20, or nil to clear.
    case rating(book: Int, units: Int?)
    case addToRead(book: Int)
    case removeFromToRead(book: Int)
    case moveToRead(book: Int, after: Int?)
    /// Returns the List's id here, through recordList. localID names it
    /// until the feed brings the server's.
    case createList(name: String, description: String?, ordered: Bool, localID: String = UUID().uuidString.lowercased())
    // A change to a List names it by its id here. A page opened on a List
    // made on this device also passes madeAs, the local id it was made
    // under, since the feed can replace the id between the page reading it
    // and the change being recorded: record looks the List up by it then.
    case renameList(id: Int, name: String, madeAs: String? = nil)
    case deleteList(id: Int, madeAs: String? = nil)
    case addToList(id: Int, book: Int, madeAs: String? = nil)
    case removeFromList(id: Int, book: Int, madeAs: String? = nil)
    case moveInList(id: Int, book: Int, after: Int?, madeAs: String? = nil)
    case clearPosition(file: Int)
}

/// What recording a change did besides showing it.
struct RecordedChange: Equatable, Sendable {
    /// The List a create made, by its id here.
    var made: Int?
    /// The Files whose place it took back to the start: a File cleared, or
    /// the Book's main Files when the Read-through underway is deleted, one
    /// is started, or the Book joins To Read (resetPlaces). The player goes
    /// back with them.
    var resetFiles = Set<Int>()
}

/// Part of the layer to rebuild: some Books' records and Read-throughs,
/// Read-throughs by id (one whose Book is gone names none), and Lists by id
/// or by the local id one made here has until the feed brings it. A feed
/// page fills one with what its entries name, and a change recorded here
/// with what it names, so each rebuilds only that.
struct LayerScope: Equatable, Sendable {
    var books = Set<Int>()
    var readThroughs = Set<Int>()
    var lists = Set<Int>()
    var localLists = Set<String>()

    var isEmpty: Bool { books.isEmpty && readThroughs.isEmpty && lists.isEmpty && localLists.isEmpty }

    /// Adds what change touches; book is the Book its journal row names,
    /// through its File for a place.
    mutating func add(_ change: LayerEvent.Change, book: Int?) {
        switch change {
        case .listCreate(let localID, _, _, _):
            localLists.insert(localID)
        case .listRename(let list, _), .listDelete(let list), .listAdd(let list, _), .listRemove(let list, _), .listMove(let list, _, _):
            add(list)
        case .deleteReadThrough(let id, let named):
            if let id { readThroughs.insert(id) }
            if let book = book ?? named { books.insert(book) }
        default:
            if let book { books.insert(book) }
        }
    }

    private mutating func add(_ list: ListRef) {
        switch list {
        case .id(let id): lists.insert(id)
        case .local(let localID): localLists.insert(localID)
        }
    }
}

/// A scope widened to what rebuilding it depends on. To Read's order spans
/// Books, as a move names the Book it follows, so a rebuild of a Book whose
/// To Read state can move the others takes in every such Book
/// (toReadMovers). A place's Book takes in the Book its File is in now, and
/// the reverse, since the layer goes by the File. A List takes in both its
/// ids.
private struct LayerPart {
    let books: Set<Int>
    let readThroughs: Set<Int>
    let lists: Set<Int>
    let localLists: Set<String>

    var bookFilter: String { " WHERE book_id IN (\(CatalogStore.idList(books)))" }
    var readThroughFilter: String { " WHERE book_id IN (\(CatalogStore.idList(books))) OR id IN (\(CatalogStore.idList(readThroughs)))" }

    func has(_ list: ListRef) -> Bool {
        switch list {
        case .id(let id): lists.contains(id)
        case .local(let localID): localLists.contains(localID)
        }
    }

    /// Whether the part takes in change, from a journal row naming book.
    func covers(_ change: LayerEvent.Change, book: Int?) -> Bool {
        switch change {
        case .listCreate(let localID, _, _, _):
            localLists.contains(localID)
        case .listRename(let list, _), .listDelete(let list), .listAdd(let list, _), .listRemove(let list, _), .listMove(let list, _, _):
            has(list)
        case .deleteReadThrough(let id, _):
            book != nil || id.map(readThroughs.contains) == true
        default:
            true
        }
    }
}

extension CatalogStore {
    // MARK: - Schema

    /// The user's reading record: each Book's record, Read-throughs, and
    /// Lists. The feed's copy is kept in the synced_ tables, apart from what
    /// screens read: user_books, read_throughs, lists, and list_books hold
    /// it with the changes the server hasn't confirmed laid over it, rebuilt
    /// whenever either changes. Accepted changes wait in journal_applied
    /// until the feed brings them back, so nothing flickers in between, and
    /// Reading Stats keeps a copy of each range it showed, with what it was
    /// fetched after.
    static func createReadingRecord(_ db: Database) throws {
        try db.create(table: "user_books") { t in
            t.primaryKey("book_id", .integer)
            t.column("rating", .integer)
            t.column("to_read_position", .integer)
            t.column("reference", .boolean).notNull()
            t.column("page_flow", .text)
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "read_throughs") { t in
            t.primaryKey("id", .integer)
            t.column("book_id", .integer).indexed()
            t.column("begin_day", .text)
            t.column("end_day", .text)
            t.column("outcome", .text).notNull()
            t.column("paused", .boolean).notNull()
            // When the Read-through was last read, as the server's Last read
            // sort counts it, for the same sort here.
            t.column("last_read_at", .double)
            // The Book's title and authors, kept for Reading History once
            // the Book is deleted.
            t.column("book_title", .text)
            t.column("book_authors", .text)
            // A change the server hasn't confirmed made or changed it, or
            // ended it (ReadingLayer).
            t.column("pending", .boolean).notNull().defaults(to: false)
            t.column("ended_here", .boolean).notNull().defaults(to: false)
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "lists") { t in
            t.primaryKey("id", .integer)
            // The id this installation made it under, for one made here.
            t.column("local_id", .text)
            t.column("name", .text).notNull()
            t.column("description", .text)
            t.column("is_ordered", .boolean).notNull()
            t.column("default_sort", .text).notNull()
            t.column("owner_id", .integer).notNull()
            t.column("owner_name", .text).notNull()
            t.column("permission", .text).notNull()
            // JSON: [{"user_id","username","permission"}], for its owner and
            // managers.
            t.column("shares", .text).notNull().defaults(to: "[]")
            t.column("pending", .boolean).notNull().defaults(to: false)
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "list_books") { t in
            t.column("list_id", .integer).notNull().references("lists", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("book_id", .integer).notNull().indexed()
            t.column("sort_order", .integer)
            t.column("added_at", .double).notNull()
            t.primaryKey(["list_id", "position"])
        }
        try db.create(table: "synced_user_books") { t in
            t.primaryKey("book_id", .integer)
            t.column("rating", .integer)
            t.column("to_read_position", .integer)
            t.column("reference", .boolean).notNull()
            t.column("page_flow", .text)
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "synced_read_throughs") { t in
            t.primaryKey("id", .integer)
            t.column("book_id", .integer).indexed()
            t.column("begin_day", .text)
            t.column("end_day", .text)
            t.column("outcome", .text).notNull()
            t.column("paused", .boolean).notNull()
            t.column("last_read_at", .double)
            t.column("book_title", .text)
            t.column("book_authors", .text)
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "synced_lists") { t in
            t.primaryKey("id", .integer)
            t.column("local_id", .text)
            t.column("name", .text).notNull()
            t.column("description", .text)
            t.column("is_ordered", .boolean).notNull()
            t.column("default_sort", .text).notNull()
            t.column("owner_id", .integer).notNull()
            t.column("owner_name", .text).notNull()
            t.column("permission", .text).notNull()
            t.column("shares", .text).notNull().defaults(to: "[]")
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "synced_list_books") { t in
            t.column("list_id", .integer).notNull().references("synced_lists", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("book_id", .integer).notNull()
            t.column("sort_order", .integer)
            t.column("added_at", .double).notNull()
            t.primaryKey(["list_id", "position"])
        }
        try db.create(table: "journal_applied") { t in
            t.primaryKey("seq", .integer)
            t.column("event_id", .text).notNull()
            t.column("type", .text).notNull()
            t.column("at", .double).notNull()
            t.column("payload", .blob).notNull()
            t.column("file_id", .integer)
            t.column("book_id", .integer)
            t.column("accepted_at", .double).notNull()
        }
        // Reading Stats as the server last sent each range: 0 for all time,
        // or the year.
        try db.create(table: "stats_cache") { t in
            t.primaryKey("range_key", .integer)
            t.column("body", .blob).notNull()
            t.column("fetched_at", .double).notNull()
        }
        // Reading Sessions the server took in that no copy of Reading Stats
        // counts yet, and how much of each sitting the copies do count, so
        // a sitting's later snapshot adds only what's new.
        try db.create(table: "unstated_sessions") { t in
            t.primaryKey("event_id", .text)
            t.column("payload", .blob).notNull()
            t.column("accepted_at", .double).notNull()
        }
        try db.create(table: "counted_sessions") { t in
            t.primaryKey("session_id", .text)
            t.column("seconds", .double).notNull()
            t.column("counted_at", .double).notNull()
        }
        // When each Book was last opened on this device, in the player or a
        // reader, for Home's Recent Reference. It's this device's own and
        // never synced; clearing a Book takes it off until it's opened again.
        try db.create(table: "recent_opens") { t in
            t.primaryKey("book_id", .integer)
            t.column("opened_at", .double).notNull()
        }
    }

    /// When each journal event was sent, and the Read-through deletes
    /// waiting for the id the feed brings (deleteOnceKnown), with when a
    /// Read-through made here began and ended.
    static func createPendingDeletes(_ db: Database) throws {
        // From then on the server may have the event, even when its answer
        // never came.
        try db.alter(table: "journal") { t in
            t.add(column: "sent_at", .double)
        }
        // Earlier versions didn't say, so what's already here may have been
        // sent: a start whose answer never came may have made its
        // Read-through on the server, and deleting it has to wait for that.
        try db.execute(sql: "UPDATE journal SET sent_at = ?", arguments: [Date().timeIntervalSince1970])
        // The moments a change not yet confirmed began or ended a
        // Read-through, which the server dates in the user's time zone, not
        // the phone's, and the event that made one made here.
        try db.alter(table: "read_throughs") { t in
            t.add(column: "began_at", .double)
            t.add(column: "ended_at", .double)
            t.add(column: "made_seq", .integer)
        }
        // When the feed brought a Read-through's finish or Did Not Finish,
        // the outcome and end day it has now: a copy of Reading Stats
        // fetched before then may not count it. Those already here have
        // none, so a copy counts them as it did before.
        try db.alter(table: "synced_read_throughs") { t in
            t.add(column: "ended_seen_at", .double)
        }
        // A session's place in the journal when it was sent: the server put
        // it in a Read-through among those its earlier events left. Those
        // taken in before have none.
        try db.alter(table: "unstated_sessions") { t in
            t.add(column: "seq", .integer)
        }
        // And a counted sitting's first, where the server put the whole
        // sitting.
        try db.alter(table: "counted_sessions") { t in
            t.add(column: "seq", .integer)
        }
        // seq and event_id are the delete's in the journal, which names
        // the Read-through by its id here until the feed brings the server's,
        // and made_seq the event's that made it: the Book's events before
        // that are about older Read-throughs, so they say nothing of it.
        // The deleted Read-through's days, and when it began and ended, and
        // the ids of the Book's
        // Read-throughs the feed had brought then, or by when the server
        // took in the first of its events, pick out the one its events made.
        // taken_in says the server took in one of them.
        // Kept once it has the id until Reading Stats count the delete, so
        // the Read-through's sessions stay out of them meanwhile. A delete
        // by the server's id has it from the start (keepDeletedReadThrough), and
        // its days and outcome are the synced copy's, so a finish the
        // copies count leaves them until they count the delete
        // (deletedEnds), with when the feed brought it, and has no Book
        // when the server deleted the Book; a delete waiting for its id
        // has no outcome.
        try db.create(table: "pending_read_through_deletes") { t in
            t.primaryKey("seq", .integer)
            t.column("event_id", .text).notNull()
            t.column("book_id", .integer)
            t.column("begin_day", .text)
            t.column("end_day", .text)
            t.column("began_at", .double)
            t.column("ended_at", .double)
            t.column("made_seq", .integer)
            t.column("known_ids", .text).notNull()
            t.column("taken_in", .boolean).notNull()
            t.column("deleted_at", .double).notNull()
            t.column("read_through_id", .integer)
            t.column("accepted_at", .double)
            t.column("outcome", .text)
            t.column("ended_seen_at", .double)
        }
    }

    /// What naming a Read-through by the event that made it takes (ADR
    /// 0033), with the places a change reset until the server says it reset
    /// them too, and which finishes a copy of Reading Stats counts.
    /// The capability of a server that keeps what each journal event made.
    static let journalOutcomes = "journal_outcomes"

    static func keepJournalOutcomes(_ db: Database) throws {
        // Whether a batch sent the event to a server that didn't list
        // journal_outcomes, which kept nothing of what it made. One sent
        // before this update may have gone to such a server.
        try db.alter(table: "journal") { t in
            t.add(column: "sent_unnamed", .boolean).notNull().defaults(to: false)
        }
        try db.execute(sql: "UPDATE journal SET sent_unnamed = TRUE WHERE sent_at IS NOT NULL")
        try db.alter(table: "journal_applied") { t in
            t.add(column: "sent_unnamed", .boolean).notNull().defaults(to: true)
        }
        // made_event_id is the event that made a Read-through made here, and
        // by_event says the delete names it by that event rather than
        // waiting for its id (pendingJournal).
        // ended_seen_seq is the feed's place for the finish, which a copy
        // of Reading Stats counts when it's at or before the copy's cursor,
        // and former_book_id the Book the Read-through had before the
        // server deleted it, which a copy of the Calendar fetched then keys
        // its finish by.
        try db.alter(table: "pending_read_through_deletes") { t in
            t.add(column: "made_event_id", .text)
            t.add(column: "by_event", .boolean).notNull().defaults(to: false)
            t.add(column: "ended_seen_seq", .integer)
            t.add(column: "former_book_id", .integer)
        }
        try db.alter(table: "synced_read_throughs") { t in
            t.add(column: "ended_seen_seq", .integer)
            t.add(column: "former_book_id", .integer)
        }
        // The places a Start or Add to To Read reset here, by the journal
        // event's seq, each row as JSON, until the server says whether it
        // reset them too (resetPlaces).
        try db.create(table: "reset_saves") { t in
            t.column("seq", .integer).notNull()
            t.column("place_table", .text).notNull()
            t.column("file_id", .integer).notNull()
            t.column("row", .text).notNull()
            t.primaryKey(["seq", "place_table", "file_id"])
        }
    }

    /// A List's Books kept by Book rather than by place in the List, so a
    /// Book added, removed, or moved writes only its own row and those of
    /// the Books whose place changes, never every row after it. Books are
    /// ordered by listBookOrder; tiebreak orders those with the same
    /// sort_order and added_at as the List has them. The rows on hand keep
    /// their order.
    static func keyListBooksByBook(_ db: Database) throws {
        for (table, lists) in [("synced_list_books", "synced_lists"), ("list_books", "lists")] {
            try db.create(table: "keyed_\(table)") { t in
                t.column("list_id", .integer).notNull().references(lists, onDelete: .cascade)
                t.column("book_id", .integer).notNull()
                t.column("sort_order", .integer)
                t.column("added_at", .double).notNull()
                t.column("tiebreak", .integer).notNull()
                t.primaryKey(["list_id", "book_id"])
            }
            try db.execute(sql: """
                INSERT OR IGNORE INTO keyed_\(table) (list_id, book_id, sort_order, added_at, tiebreak)
                SELECT list_id, book_id, sort_order, added_at,
                    ROW_NUMBER() OVER (PARTITION BY list_id, sort_order, added_at ORDER BY position) - 1
                FROM \(table)
                """)
            try db.drop(table: table)
            try db.rename(table: "keyed_\(table)", to: table)
        }
        try db.create(index: "list_books_on_book_id", on: "list_books", columns: ["book_id"])
    }

    /// How a List's Books are ordered, as the server orders them: by place
    /// in an ordered List, newest first in an unordered one, and those with
    /// the same sort_order and added_at as the List has them. table is the
    /// name or alias of list_books or synced_list_books in the query.
    static func listBookOrder(_ table: String) -> String {
        "\(table).sort_order IS NULL, \(table).sort_order, \(table).added_at DESC, \(table).tiebreak"
    }

    /// A List's Book as list_books and synced_list_books hold it.
    struct ListBookRow: Equatable {
        let sortOrder: Int?
        let addedAt: Double
        let tiebreak: Int
    }

    /// The rows a List's Books, in its order, are kept as. tiebreak numbers
    /// each Book among the earlier ones with the same sort_order and
    /// added_at, rarely more than a few, so a Book added or removed
    /// rewrites only those Books' rows besides its own.
    static func listBookRows(_ books: [ReadingRecord.ListBook]) -> [Int: ListBookRow] {
        struct Tie: Hashable {
            let sortOrder: Int?
            let addedAt: Double
        }
        var ties: [Tie: Int] = [:]
        var rows: [Int: ListBookRow] = [:]
        rows.reserveCapacity(books.count)
        for book in books {
            let tie = Tie(sortOrder: book.sortOrder, addedAt: book.addedAt)
            let tiebreak = ties[tie, default: 0]
            ties[tie] = tiebreak + 1
            rows[book.bookID] = ListBookRow(sortOrder: book.sortOrder, addedAt: book.addedAt, tiebreak: tiebreak)
        }
        return rows
    }

    /// The rows table holds for lists, or every List, by List and Book.
    static func listBookRows(_ db: Database, table: String, lists: Set<Int>?) throws -> [Int: [Int: ListBookRow]] {
        let only = lists.map { " WHERE list_id IN (\(idList($0)))" } ?? ""
        var rows: [Int: [Int: ListBookRow]] = [:]
        let cursor = try Row.fetchCursor(db, sql: "SELECT list_id, book_id, sort_order, added_at, tiebreak FROM \(table)\(only)")
        while let row = try cursor.next() {
            rows[row[0], default: [:]][row[1]] = ListBookRow(sortOrder: row[2], addedAt: row[3], tiebreak: row[4])
        }
        return rows
    }

    /// Writes a List's Books, in its order, into table, changing only the
    /// rows that differ from have.
    static func writeListBooks(_ books: [ReadingRecord.ListBook], list: Int, table: String, have: [Int: ListBookRow],
                               in db: Database) throws {
        let want = listBookRows(books)
        let delete = try db.cachedStatement(sql: "DELETE FROM \(table) WHERE list_id = ? AND book_id = ?")
        for book in have.keys where want[book] == nil {
            try delete.execute(arguments: [list, book])
        }
        let upsert = try db.cachedStatement(sql: """
            INSERT INTO \(table) (list_id, book_id, sort_order, added_at, tiebreak) VALUES (?, ?, ?, ?, ?)
            ON CONFLICT (list_id, book_id) DO UPDATE SET sort_order = excluded.sort_order, added_at = excluded.added_at,
                tiebreak = excluded.tiebreak
            """)
        for (book, row) in want where have[book] != row {
            try upsert.execute(arguments: [list, book, row.sortOrder, row.addedAt, row.tiebreak])
        }
    }

    // MARK: - Recording

    /// The event types the reading record lays over the synced copy.
    static let layerTypes: Set<String> = Set([
        Shishoapp.JournalEventType.readThroughStart, .readThroughFinish, .readThroughAbandon, .readThroughPause,
        .readThroughResume, .readThroughDelete, .referenceMark, .referenceRemove, .ratingSet, .ratingClear, .toReadAdd,
        .toReadRemove, .toReadMove, .listCreate, .listRename, .listDelete, .listAdd, .listRemove, .listMove,
        .readingPosition, .readingSession,
    ].map(\.rawValue))

    /// How the server will date a Read-through this device's events start
    /// or end, as Reading Stats' copy says (lateDay and userDay in
    /// pkg/reading), so one not sent yet shows the day it will have.
    struct ServerDays: Equatable {
        /// The zone the user chose, which dates status events, or nil when
        /// they chose none and the server keeps the phone's own day the event
        /// carries.
        var chosen: TimeZone?
        /// The zone that dates a Read-through reading starts or ends: the
        /// user's, or UTC without one; the phone's own before any copy says.
        var reading: TimeZone

        /// Before any copy of Reading Stats: the phone's own days, in the
        /// zone it's in now.
        static var phone: ServerDays { ServerDays(chosen: nil, reading: .current) }

        /// The day of a status event at date, which carries the phone's own
        /// day, empty from before events carried it, which the server dates
        /// as reading.
        func status(_ date: Date, _ carried: String) -> String {
            if let chosen { return CatalogStore.day(date, in: chosen) }
            return carried.isEmpty ? CatalogStore.day(date, in: reading) : carried
        }
    }

    /// ServerDays as the newest copy of Reading Stats says. A server that
    /// doesn't say whether the user chose the zone answered UTC when they
    /// chose none.
    static func serverDays(_ db: Database) throws -> ServerDays {
        guard let stats = try newestStats(db), let zone = TimeZone(identifier: stats.timeZone) else { return .phone }
        return ServerDays(chosen: stats.timeZoneSet ?? (stats.timeZone != "UTC") ? zone : nil, reading: zone)
    }

    /// The phone's own day at date, as the journal's events carry it.
    static func day(_ date: Date, in zone: TimeZone = .current) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = zone
        let parts = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", parts.year ?? 0, parts.month ?? 1, parts.day ?? 1)
    }

    /// Records change in the journal and shows it at once. A List it makes
    /// returns its id here.
    @discardableResult
    func record(_ change: ReadingChange, at date: Date = Date()) throws -> Int? {
        try recordChange(change, at: date).made
    }

    /// Records change as record does, and says what else it did.
    func recordChange(_ change: ReadingChange, at date: Date = Date()) throws -> RecordedChange {
        try pool.write { db in
            try CatalogStore.record(change, at: date, in: db)
        }
    }

    static func record(_ change: ReadingChange, at date: Date, in db: Database) throws -> RecordedChange {
        let day = day(date)
        let encoder = JSONEncoder()
        func book(_ id: Int) throws -> Data {
            try encoder.encode(Shishoapp.JournalBookPayload(bookId: id, day: day))
        }
        var recorded = RecordedChange()
        var bookID: Int?
        // A synced Read-through the change deletes by its id.
        var deleting: Int?
        // The Book whose places the server resets when it applies the
        // change (resetPositions in pkg/reading): deleting the Read-through
        // underway, starting one, or adding the Book to To Read.
        var resetting: Int?
        var fileID: Int?
        let type: Shishoapp.JournalEventType
        let payload: Data
        switch change {
        case .start(let id):
            (type, payload, bookID) = (.readThroughStart, try book(id), id)
            // The server starts none while one is underway.
            if try !underway(id, in: db) { resetting = id }
        case .finish(let id):
            (type, payload, bookID) = (.readThroughFinish, try book(id), id)
        case .abandon(let id):
            (type, payload, bookID) = (.readThroughAbandon, try book(id), id)
        case .pause(let id):
            (type, payload, bookID) = (.readThroughPause, try book(id), id)
        case .resume(let id):
            (type, payload, bookID) = (.readThroughResume, try book(id), id)
        case .notStarted(let id):
            bookID = id
            type = .readThroughDelete
            // One started here and not sent yet goes with its start.
            let underway = try Int.fetchOne(db, sql: "SELECT id FROM read_throughs WHERE book_id = ? AND outcome = 'underway'",
                                            arguments: [id])
            if underway != nil { resetting = id }
            if let underway, underway > 0 {
                deleting = underway
                payload = try encoder.encode(Shishoapp.JournalReadThroughDeletePayload(readThroughId: underway, day: day))
            } else {
                payload = try encoder.encode(Shishoapp.JournalReadThroughDeletePayload(bookId: id, day: day))
            }
        case .deleteReadThrough(let id):
            let row = try Row.fetchOne(db, sql: "SELECT book_id, outcome FROM read_throughs WHERE id = ?", arguments: [id])
            bookID = row.flatMap { $0["book_id"] as Int? }
            if row.flatMap({ $0["outcome"] as String? }) == "underway" { resetting = bookID }
            type = .readThroughDelete
            if id > 0 {
                deleting = id
                payload = try encoder.encode(Shishoapp.JournalReadThroughDeletePayload(readThroughId: id, day: day))
            } else {
                // Made here and not confirmed. One a status choice made that
                // hasn't been sent goes with it, as if never chosen, and so
                // do the later choices about it not sent either.
                guard let bookID else { return recorded }
                let made = [Shishoapp.JournalEventType.readThroughStart, .readThroughFinish].map(\.rawValue)
                let maker = try String.fetchOne(db, sql: "SELECT type FROM journal WHERE seq = ? AND held_for IS NULL AND sent_at IS NULL",
                                                arguments: [-id])
                func first(_ types: [Shishoapp.JournalEventType], after seq: Int) throws -> Int {
                    try Int.fetchOne(db, sql: """
                        SELECT MIN(seq) FROM journal WHERE seq > ? AND book_id = ? AND type IN (\(types.map { "'\($0.rawValue)'" }.joined(separator: ",")))
                        """, arguments: [seq, bookID]) ?? Int.max
                }
                // Its events run to the finish or abandon that ends it, the
                // maker itself for one Mark as read made, and never past the
                // next start, which begins another. A finish with nothing
                // underway makes one of its own too.
                let ended = min(try first([.readThroughFinish, .readThroughAbandon], after: -id - 1),
                                try first([.readThroughStart], after: -id) - 1)
                // A place after its maker stays, and without the maker it
                // would start or finish a Read-through of its own, up to the
                // next start or finish after its end, which makes or ends the
                // one such a place carries on whether the maker goes or not.
                let next = ended == Int.max - 1 ? Int.max : try first([.readThroughStart, .readThroughFinish], after: ended)
                let read = try Bool.fetchOne(db, sql: """
                    SELECT EXISTS (SELECT 1 FROM journal WHERE seq > ? AND seq < ? AND type = ? AND \(placeOf([bookID])))
                    """, arguments: [-id, next, Shishoapp.JournalEventType.readingPosition.rawValue]) ?? false
                if let maker, made.contains(maker), !read {
                    let later = [Shishoapp.JournalEventType.readThroughStart, .readThroughFinish, .readThroughAbandon,
                                 .readThroughPause, .readThroughResume].map { "'\($0.rawValue)'" }.joined(separator: ",")
                    let dropping = """
                        FROM journal WHERE seq >= ? AND seq <= ? AND book_id = ? AND type IN (\(later)) AND held_for IS NULL
                            AND sent_at IS NULL
                        """
                    let dropped = try Int.fetchAll(db, sql: "SELECT seq \(dropping)", arguments: [-id, ended, bookID])
                    try db.execute(sql: "DELETE \(dropping)", arguments: [-id, ended, bookID])
                    // Nothing goes to the server, whose places stay, so the
                    // ones a dropped Start took come back.
                    try restorePlaces(seqs: dropped, in: db)
                    try rebuildLayer(db, scope: LayerScope(books: [bookID]))
                    return recorded
                }
                // Otherwise the server has, or may have, what made it, or
                // reading made or carried it on, whose places can't be
                // dropped: its maker goes, so the server makes the one the
                // delete then names.
                let seq = try deleteOnceKnown(id, book: bookID, at: date, day: day, in: db)
                if let resetting {
                    recorded.resetFiles = try resetPlaces(book: resetting, at: date, saveFor: seq, in: db)
                }
                return recorded
            }
        case .markReference(let id):
            (type, payload, bookID) = (.referenceMark, try book(id), id)
        case .removeReference(let id):
            (type, payload, bookID) = (.referenceRemove, try book(id), id)
        case .rating(let id, let units):
            bookID = id
            if let units {
                (type, payload) = (.ratingSet, try encoder.encode(Shishoapp.JournalRatingPayload(bookId: id, rating: units)))
            } else {
                (type, payload) = (.ratingClear, try book(id))
            }
        case .addToRead(let id):
            (type, payload, bookID) = (.toReadAdd, try book(id), id)
            // The server adds no Book already on To Read or underway.
            let queued = try Bool.fetchOne(db, sql: """
                SELECT EXISTS (SELECT 1 FROM user_books WHERE book_id = ? AND to_read_position IS NOT NULL)
                """, arguments: [id]) ?? false
            if try !queued && !underway(id, in: db) { resetting = id }
        case .removeFromToRead(let id):
            (type, payload, bookID) = (.toReadRemove, try book(id), id)
        case .moveToRead(let id, let after):
            (type, payload, bookID) = (.toReadMove, try encoder.encode(Shishoapp.JournalToReadMovePayload(bookId: id, afterBookId: after)), id)
        case .createList(let name, let description, let ordered, let localID):
            type = .listCreate
            payload = try encoder.encode(Shishoapp.JournalListCreatePayload(localId: localID, name: name, description: description,
                                                                           isOrdered: ordered))
        case .renameList(let id, let name, let madeAs):
            let ref = try listRef(id, madeAs: madeAs, in: db)
            type = .listRename
            payload = try encoder.encode(Shishoapp.JournalListRenamePayload(listId: ref.listId, localId: ref.localId, name: name))
        case .deleteList(let id, let madeAs):
            type = .listDelete
            payload = try encoder.encode(try listRef(id, madeAs: madeAs, in: db))
        case .addToList(let id, let book, let madeAs), .removeFromList(let id, let book, let madeAs):
            let ref = try listRef(id, madeAs: madeAs, in: db)
            bookID = book
            if case .addToList = change { type = .listAdd } else { type = .listRemove }
            payload = try encoder.encode(Shishoapp.JournalListBookPayload(listId: ref.listId, localId: ref.localId, bookId: book))
        case .moveInList(let id, let book, let after, let madeAs):
            let ref = try listRef(id, madeAs: madeAs, in: db)
            bookID = book
            type = .listMove
            payload = try encoder.encode(Shishoapp.JournalListMovePayload(listId: ref.listId, localId: ref.localId, bookId: book,
                                                                         afterBookId: after))
        case .clearPosition(let file):
            fileID = file
            type = .positionClear
            payload = try encoder.encode(Shishoapp.JournalFilePayload(fileId: file))
            // This device's own place goes at once, as the web's does. Moves
            // not sent yet stay, since they can start or finish the Book;
            // the server clears the place they leave, being older.
            try db.execute(sql: "DELETE FROM local_positions WHERE file_id = ?", arguments: [file])
            try db.execute(sql: "DELETE FROM reader_places WHERE file_id = ?", arguments: [file])
            try db.execute(sql: "DELETE FROM reading_positions WHERE file_id = ?", arguments: [file])
            recorded.resetFiles = [file]
        }
        let seq = try append(db, type: type, at: date, payload: payload, fileID: fileID, coalesceKey: nil, bookID: bookID)
        if let deleting {
            try keepDeletedReadThrough(deleting, seq: seq, at: date, in: db)
        }
        if let resetting {
            recorded.resetFiles = try resetPlaces(book: resetting, at: date, saveFor: seq, in: db)
        }
        if case .createList = change {
            recorded.made = ReadingLayer.localID(seq)
        }
        return recorded
    }

    /// Whether the Book has a Read-through underway, as the screens show it.
    private static func underway(_ book: Int, in db: Database) throws -> Bool {
        try Bool.fetchOne(db, sql: "SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'underway')",
                          arguments: [book]) ?? false
    }

    /// Takes the Book's places back to the start, as the server does once
    /// it applies a change that resets them (resetPositions in pkg/reading):
    /// deleting the Read-through underway, starting one, or adding the Book
    /// to To Read. Each main File's place reached by date goes, this
    /// device's own and the synced copy, so the Book opens at the start at
    /// once rather than once a sync brings the server's reset. A
    /// supplement's place stays, as does one reached after date, as by
    /// reading again since. Moves not sent yet stay in the journal, as Clear
    /// position leaves them: the server takes them in before the change,
    /// which resets them too. It returns the Files whose place went.
    ///
    /// The server can apply the change without resetting anything, as a
    /// Start for a Book another device started first, or a delete of one
    /// another device finished, so what it takes is kept under its seq,
    /// saveFor, until the server says (restorePlaces).
    static func resetPlaces(book: Int, at date: Date, saveFor seq: Int? = nil, in db: Database) throws -> Set<Int> {
        let files = "SELECT id FROM book_files WHERE book_id = \(book) AND file_role = 'main'"
        let at = date.timeIntervalSince1970
        let local = try Int.fetchAll(db, sql: "SELECT file_id FROM local_positions WHERE file_id IN (\(files)) AND updated_at <= ?",
                                     arguments: [at])
        let synced = try Int.fetchAll(db, sql: "SELECT file_id FROM reading_positions WHERE file_id IN (\(files)) AND occurred_at <= ?",
                                      arguments: [at])
        let reset = Set(local).union(synced)
        guard !reset.isEmpty else { return [] }
        if let seq {
            try savePlaces(seq: seq, table: "local_positions", files: Set(local), in: db)
            try savePlaces(seq: seq, table: "reading_positions", files: Set(synced), in: db)
            try savePlaces(seq: seq, table: "reader_places", files: reset, in: db)
        }
        try db.execute(sql: "DELETE FROM local_positions WHERE file_id IN (\(idList(Set(local))))")
        try db.execute(sql: "DELETE FROM reading_positions WHERE file_id IN (\(idList(Set(synced))))")
        // What the reader showed of a place that went.
        try db.execute(sql: """
            DELETE FROM reader_places WHERE file_id IN (\(idList(reset))) AND file_id NOT IN (SELECT file_id FROM local_positions)
            """)
        return reset
    }

    /// Keeps the rows of table for files, as resetPlaces takes them for the
    /// journal's event seq.
    private static func savePlaces(seq: Int, table: String, files: Set<Int>, in db: Database) throws {
        guard !files.isEmpty else { return }
        // A double goes as text with every digit: JSON keeps only 15.
        let fields = try db.columns(in: table).map { column in
            let real = ["REAL", "DOUB", "FLOA"].contains { column.type.uppercased().contains($0) }
            return "'\(column.name)', " + (real ? "CASE WHEN \(column.name) IS NULL THEN NULL ELSE printf('%!.17g', \(column.name)) END" : column.name)
        }.joined(separator: ", ")
        try db.execute(sql: """
            INSERT OR IGNORE INTO reset_saves (seq, place_table, file_id, row)
            SELECT ?, ?, file_id, json_object(\(fields)) FROM \(table) WHERE file_id IN (\(idList(files)))
            """, arguments: [seq, table])
    }

    /// Puts back the places the events seqs reset here, the server having
    /// reset none of them, or never getting them, as for a delete waiting
    /// for its id that went. A File with a place since,
    /// as by reading again, keeps that one. It returns the Books whose
    /// places came back.
    @discardableResult
    static func restorePlaces(seqs: [Int], in db: Database) throws -> Set<Int> {
        guard !seqs.isEmpty else { return [] }
        let these = "seq IN (\(idList(Set(seqs))))"
        let files = try Int.fetchAll(db, sql: "SELECT DISTINCT file_id FROM reset_saves WHERE \(these)")
        guard !files.isEmpty else { return [] }
        for table in ["local_positions", "reading_positions", "reader_places"] {
            let names = try db.columns(in: table).map(\.name)
            try db.execute(sql: """
                INSERT OR IGNORE INTO \(table) (\(names.joined(separator: ", ")))
                SELECT \(names.map { "json_extract(row, '$.\($0)')" }.joined(separator: ", ")) FROM reset_saves
                WHERE \(these) AND place_table = ? ORDER BY seq
                """, arguments: [table])
        }
        try db.execute(sql: "DELETE FROM reset_saves WHERE \(these)")
        return Set(try Int.fetchAll(db, sql: "SELECT DISTINCT book_id FROM book_files WHERE id IN (\(idList(Set(files))))"))
    }

    /// How the journal names List id: by the server's id, or by the local
    /// id a List made here is known by until the feed brings it. madeAs,
    /// that local id when the page knows it, finds the List as it is now, in
    /// the same write as the change, so the feed replacing its id can't come
    /// between them.
    private static func listRef(_ id: Int, madeAs: String?, in db: Database) throws -> Shishoapp.JournalListRef {
        let current = try currentListID(db, listID: id, localID: madeAs) ?? id
        if current > 0 { return Shishoapp.JournalListRef(listId: current) }
        let localID = try String.fetchOne(db, sql: "SELECT local_id FROM lists WHERE id = ?", arguments: [current])
        return Shishoapp.JournalListRef(localId: localID ?? madeAs ?? "")
    }

    // MARK: - Laying changes over the record

    /// Rebuilds what screens read from the synced copy and the changes not
    /// yet confirmed: everything, or only the part scope names, which leaves
    /// exactly what rebuilding everything would. Only rows that differ are
    /// written, so screens observing them redraw only when the record
    /// really changed.
    static func rebuildLayer(_ db: Database, scope: LayerScope? = nil) throws {
        let part = try scope.map { try widen($0, in: db) }
        var record = try syncedRecord(db, part: part)
        try hideAwaited(&record, in: db)
        let events = try layerEvents(db, part: part)
        let files = try layerFiles(db, events: events)
        ReadingLayer.apply(events, to: &record, files: files)
        try write(record, part: part, in: db)
    }

    /// Rebuilds the part of the layer a feed page touched, if any.
    static func rebuildLayer(_ db: Database, touched: Touched) throws {
        var scope = touched.reading
        scope.books.formUnion(try booksWithPlaces(among: touched.books, in: db))
        if !scope.isEmpty {
            try rebuildLayer(db, scope: scope)
        }
    }

    fileprivate static func idList(_ ids: Set<Int>) -> String {
        ids.isEmpty ? "NULL" : ids.map(String.init).joined(separator: ",")
    }

    /// The Book a journal row names, through its File for a place or session.
    private static let bookOf = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"

    /// Whether a journal row is about one of books: by the Book it names,
    /// or for a place or session, also by the Book its File is in now,
    /// which the layer goes by, since a File can move to another Book.
    private static func placeOf(_ books: Set<Int>) -> String {
        let ids = idList(books)
        return "(\(bookOf) IN (\(ids)) OR file_id IN (SELECT id FROM book_files WHERE book_id IN (\(ids))))"
    }

    private static let placeTypes = [Shishoapp.JournalEventType.readingPosition, .readingSession].map { "'\($0.rawValue)'" }
        .joined(separator: ",")

    private static func widen(_ scope: LayerScope, in db: Database) throws -> LayerPart {
        var books = scope.books
        if !books.isEmpty {
            let toRead = try toReadMovers(db)
            var tookToRead = false
            while true {
                let had = books.count
                // A place's Book and its File's Book now, which the layer
                // moves it to.
                for table in ["journal", "journal_applied"] {
                    let ids = idList(books)
                    try books.formUnion(Int.fetchAll(db, sql: """
                        SELECT book_id FROM book_files WHERE id IN (SELECT file_id FROM \(table) WHERE type IN (\(placeTypes)) AND book_id IN (\(ids)))
                        UNION SELECT book_id FROM \(table) WHERE type IN (\(placeTypes)) AND book_id IS NOT NULL
                            AND file_id IN (SELECT id FROM book_files WHERE book_id IN (\(ids)))
                        """))
                }
                // Books never on To Read can't move the others there.
                if !tookToRead, !books.isDisjoint(with: toRead) {
                    books.formUnion(toRead)
                    tookToRead = true
                }
                if books.count == had { break }
            }
        }
        var localLists = scope.localLists
        if !scope.lists.isEmpty {
            let ids = idList(scope.lists)
            try localLists.formUnion(String.fetchAll(db, sql: """
                SELECT local_id FROM synced_lists WHERE id IN (\(ids)) AND local_id IS NOT NULL
                UNION SELECT local_id FROM lists WHERE id IN (\(ids)) AND local_id IS NOT NULL
                """))
        }
        var lists = scope.lists
        if !localLists.isEmpty {
            let marks = Array(repeating: "?", count: localLists.count).joined(separator: ",")
            let named = Array(localLists)
            try lists.formUnion(Int.fetchAll(db, sql: """
                SELECT id FROM synced_lists WHERE local_id IN (\(marks)) UNION SELECT id FROM lists WHERE local_id IN (\(marks))
                """, arguments: StatementArguments(named + named)))
        }
        return LayerPart(books: books, readThroughs: scope.readThroughs, lists: lists, localLists: localLists)
    }

    /// Every Book whose To Read state can move the others: those on To
    /// Read in the synced copy or the layer, and those a To Read change not
    /// yet confirmed names, moved, added, or removed, or as the Book a move
    /// follows. A page can take one off To Read in both copies, as when it
    /// started here, while a move still follows it.
    private static func toReadMovers(_ db: Database) throws -> Set<Int> {
        let types = [Shishoapp.JournalEventType.toReadAdd, .toReadRemove, .toReadMove].map { "'\($0.rawValue)'" }.joined(separator: ",")
        let move = Shishoapp.JournalEventType.toReadMove.rawValue
        return Set(try Int?.fetchAll(db, sql: """
            SELECT book_id FROM synced_user_books WHERE to_read_position IS NOT NULL
            UNION SELECT book_id FROM user_books WHERE to_read_position IS NOT NULL
            UNION SELECT book_id FROM journal_applied WHERE type IN (\(types)) AND book_id IS NOT NULL
            UNION SELECT book_id FROM journal WHERE type IN (\(types)) AND book_id IS NOT NULL
            UNION SELECT json_extract(CAST(payload AS TEXT), '$.after_book_id') FROM journal_applied WHERE type = ?
            UNION SELECT json_extract(CAST(payload AS TEXT), '$.after_book_id') FROM journal WHERE type = ?
            """, arguments: [move, move]).compactMap { $0 })
    }

    private static func syncedRecord(_ db: Database, part: LayerPart?) throws -> ReadingRecord {
        var record = ReadingRecord()
        let only = part?.bookFilter ?? ""
        for row in try Row.fetchAll(db, sql: "SELECT book_id, rating, to_read_position, reference, page_flow FROM synced_user_books\(only)") {
            record.userBooks[row["book_id"]] = .init(rating: row["rating"], reference: row["reference"], pageFlow: row["page_flow"])
        }
        record.toRead = try Int.fetchAll(db, sql: """
            SELECT book_id FROM synced_user_books\(only.isEmpty ? " WHERE" : only + " AND") to_read_position IS NOT NULL
            ORDER BY to_read_position, book_id
            """)
        for row in try Row.fetchAll(db, sql: """
            SELECT id, book_id, begin_day, end_day, NULL AS began_at, NULL AS ended_at, NULL AS made_seq, outcome, paused, last_read_at,
                book_title, book_authors, 0 AS pending, 0 AS ended_here FROM synced_read_throughs\(part?.readThroughFilter ?? "")
            """) {
            let rt = readThrough(row)
            record.readThroughs[rt.id] = rt
        }
        // A List made here has no id until its create is laid over.
        if let part, part.lists.isEmpty, part.localLists.isEmpty { return record }
        let listBooks = try listBooks(db, table: "synced_list_books", lists: part?.lists)
        for row in try Row.fetchAll(db, sql: """
            SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares,
                0 AS pending FROM synced_lists\(part.map { " WHERE id IN (\(idList($0.lists)))" } ?? "")
            """) {
            let list = list(row, books: listBooks)
            record.lists[list.id] = list
        }
        return record
    }

    /// Each List's Books in table, in the List's order.
    private static func listBooks(_ db: Database, table: String, lists: Set<Int>?) throws -> [Int: [ReadingRecord.ListBook]] {
        let only = lists.map { " WHERE list_id IN (\(idList($0)))" } ?? ""
        var books: [Int: [ReadingRecord.ListBook]] = [:]
        let cursor = try Row.fetchCursor(db, sql: """
            SELECT list_id, book_id, sort_order, added_at FROM \(table)\(only) ORDER BY list_id, \(listBookOrder(table))
            """)
        while let row = try cursor.next() {
            books[row[0], default: []].append(.init(bookID: row[1], sortOrder: row[2], addedAt: row[3]))
        }
        return books
    }

    private static func readThrough(_ row: Row) -> ReadingRecord.ReadThrough {
        let id: Int = row["id"]
        var rt = ReadingRecord.ReadThrough(id: id, outcome: row["outcome"])
        rt.bookID = row["book_id"]
        rt.beginDay = row["begin_day"]
        rt.endDay = row["end_day"]
        rt.beganAt = row["began_at"]
        rt.endedAt = row["ended_at"]
        rt.madeSeq = row["made_seq"]
        rt.paused = row["paused"]
        rt.lastReadAt = row["last_read_at"]
        rt.bookTitle = row["book_title"]
        rt.bookAuthors = row["book_authors"]
        rt.pending = row["pending"]
        rt.endedHere = row["ended_here"]
        return rt
    }

    private static func list(_ row: Row, books: [Int: [ReadingRecord.ListBook]]) -> ReadingRecord.List {
        let id: Int = row["id"]
        let name: String = row["name"]
        let ordered: Bool = row["is_ordered"]
        let sort: String = row["default_sort"]
        let ownerID: Int = row["owner_id"]
        let ownerName: String = row["owner_name"]
        let permission: String = row["permission"]
        let shares: String = row["shares"]
        var list = ReadingRecord.List(id: id, name: name, isOrdered: ordered, defaultSort: sort, ownerID: ownerID, ownerName: ownerName,
                                      permission: permission, shares: shares, books: books[id] ?? [])
        list.localID = row["local_id"]
        list.description = row["description"]
        list.pending = row["pending"]
        return list
    }

    /// The changes the server hasn't confirmed, oldest first: those it took
    /// in that the feed hasn't brought back yet, then those not yet sent.
    private static func layerEvents(_ db: Database, part: LayerPart?) throws -> [LayerEvent] {
        let types = layerTypes.map { "'\($0)'" }.joined(separator: ",")
        // The part's Books' changes; with Lists, every List's, and with
        // Read-throughs by id, every delete by id alone and those naming one
        // of them, whose Book the feed can have taken away since. Those
        // outside the part are left out below.
        let only = part.map { part in
            var any = ["(\(bookOf) IN (\(idList(part.books))) AND type NOT LIKE 'list_%')"]
            if !part.lists.isEmpty || !part.localLists.isEmpty {
                any.append("type LIKE 'list_%'")
            }
            if !part.readThroughs.isEmpty {
                any.append("""
                    (type = '\(Shishoapp.JournalEventType.readThroughDelete.rawValue)' AND (\(bookOf) IS NULL
                        OR json_extract(CAST(payload AS TEXT), '$.read_through_id') IN (\(idList(part.readThroughs)))))
                    """)
            }
            return " AND (\(any.joined(separator: " OR ")))"
        } ?? ""
        let rows = try Row.fetchAll(db, sql: """
            SELECT seq, type, at, payload, 1 AS accepted, \(bookOf) AS book FROM journal_applied WHERE type IN (\(types))\(only)
            UNION ALL
            SELECT seq, type, at, payload, 0 AS accepted, \(bookOf) AS book FROM journal WHERE type IN (\(types))\(only)
            ORDER BY seq
            """)
        let days = try serverDays(db)
        return rows.compactMap { row in
            guard var event = layerEvent(seq: row["seq"], type: row["type"], at: row["at"], payload: row["payload"], days: days)
            else { return nil }
            event.accepted = row["accepted"]
            if let part, !part.covers(event.change, book: row["book"]) { return nil }
            return event
        }
    }

    /// The event in the journal as the layer lays it over the synced copy,
    /// dated as days says the server will date it.
    static func layerEvent(seq: Int, type: String, at: Double, payload: Data, days: ServerDays = .phone) -> LayerEvent? {
        let decoder = makeShishoDecoder()
        func decode<T: Decodable>(_ kind: T.Type) -> T? { try? decoder.decode(kind, from: payload) }
        func ref(_ listID: Int?, _ localID: String?) -> ListRef? {
            if let listID { return .id(listID) }
            if let localID, !localID.isEmpty { return .local(localID) }
            return nil
        }
        let date = Date(timeIntervalSince1970: at)
        let change: LayerEvent.Change?
        switch Shishoapp.JournalEventType(rawValue: type) {
        case .readThroughStart:
            change = decode(Shishoapp.JournalBookPayload.self).map { .start(book: $0.bookId, day: days.status(date, $0.day)) }
        case .readThroughFinish:
            change = decode(Shishoapp.JournalBookPayload.self).map { .finish(book: $0.bookId, day: days.status(date, $0.day)) }
        case .readThroughAbandon:
            change = decode(Shishoapp.JournalBookPayload.self).map { .abandon(book: $0.bookId, day: days.status(date, $0.day)) }
        case .readThroughPause:
            change = decode(Shishoapp.JournalBookPayload.self).map { .pause(book: $0.bookId) }
        case .readThroughResume:
            change = decode(Shishoapp.JournalBookPayload.self).map { .resume(book: $0.bookId) }
        case .readThroughDelete:
            change = decode(Shishoapp.JournalReadThroughDeletePayload.self).map { .deleteReadThrough(id: $0.readThroughId, book: $0.bookId) }
        case .referenceMark:
            change = decode(Shishoapp.JournalBookPayload.self).map { .referenceMark(book: $0.bookId) }
        case .referenceRemove:
            change = decode(Shishoapp.JournalBookPayload.self).map { .referenceRemove(book: $0.bookId) }
        case .ratingSet:
            change = decode(Shishoapp.JournalRatingPayload.self).map { .rating(book: $0.bookId, units: $0.rating) }
        case .ratingClear:
            change = decode(Shishoapp.JournalBookPayload.self).map { .rating(book: $0.bookId, units: nil) }
        case .toReadAdd:
            change = decode(Shishoapp.JournalBookPayload.self).map { .toReadAdd(book: $0.bookId) }
        case .toReadRemove:
            change = decode(Shishoapp.JournalBookPayload.self).map { .toReadRemove(book: $0.bookId) }
        case .toReadMove:
            change = decode(Shishoapp.JournalToReadMovePayload.self).map { .toReadMove(book: $0.bookId, after: $0.afterBookId) }
        case .listCreate:
            change = decode(Shishoapp.JournalListCreatePayload.self).map {
                .listCreate(localID: $0.localId, name: $0.name, description: $0.description, ordered: $0.isOrdered)
            }
        case .listRename:
            change = decode(Shishoapp.JournalListRenamePayload.self).flatMap { p in
                ref(p.listId, p.localId).map { .listRename(list: $0, name: p.name) }
            }
        case .listDelete:
            change = decode(Shishoapp.JournalListRef.self).flatMap { p in ref(p.listId, p.localId).map { .listDelete(list: $0) } }
        case .listAdd:
            change = decode(Shishoapp.JournalListBookPayload.self).flatMap { p in
                ref(p.listId, p.localId).map { .listAdd(list: $0, book: p.bookId) }
            }
        case .listRemove:
            change = decode(Shishoapp.JournalListBookPayload.self).flatMap { p in
                ref(p.listId, p.localId).map { .listRemove(list: $0, book: p.bookId) }
            }
        case .listMove:
            change = decode(Shishoapp.JournalListMovePayload.self).flatMap { p in
                ref(p.listId, p.localId).map { .listMove(list: $0, book: p.bookId, after: p.afterBookId) }
            }
        case .readingPosition:
            change = decode(Shishoapp.JournalPositionPayload.self).map { p in
                let since = p.listeningSince.flatMap(CatalogStore.timestamp)
                return .position(file: p.fileId, seconds: p.seconds, page: p.page, percentage: p.percentage, atEnd: p.atEnd,
                                 listened: p.listenedSeconds ?? 0, day: day(date, in: days.reading),
                                 sinceDay: since.map { day(Date(timeIntervalSince1970: $0), in: days.reading) }, since: since)
            }
        case .readingSession:
            change = decode(Shishoapp.JournalSessionPayload.self).map { .session(file: $0.fileId) }
        default:
            change = nil
        }
        return change.map { LayerEvent(seq: seq, at: at, change: $0) }
    }

    private static func layerFiles(_ db: Database, events: [LayerEvent]) throws -> [Int: LayerFile] {
        var ids = Set<Int>()
        for event in events {
            switch event.change {
            case .position(let file, _, _, _, _, _, _, _, _), .session(let file):
                ids.insert(file)
            default:
                continue
            }
        }
        guard !ids.isEmpty else { return [:] }
        var files: [Int: LayerFile] = [:]
        for row in try Row.fetchAll(db, sql: """
            SELECT id, book_id, file_role, page_count, duration_seconds FROM book_files WHERE id IN (\(idList(ids)))
            """) {
            files[row["id"]] = LayerFile(bookID: row["book_id"], supplement: (row["file_role"] as String) == "supplement",
                                         pageCount: row["page_count"], duration: row["duration_seconds"])
        }
        return files
    }

    /// Writes record over what screens read, changing only rows that
    /// differ: everything, or only the part's Books, Read-throughs, and
    /// Lists. To Read is numbered whole either way: a part with a Book on To
    /// Read holds every Book on it.
    private static func write(_ record: ReadingRecord, part: LayerPart?, in db: Database) throws {
        let only = part?.bookFilter ?? ""

        // The user's record of each Book.
        var places: [Int: Int] = [:]
        for (index, id) in record.toRead.enumerated() { places[id] = index + 1 }
        let bookIDs = Set(record.userBooks.keys).union(record.toRead)
        var have: [Int: Row] = [:]
        for row in try Row.fetchAll(db, sql: "SELECT book_id, rating, to_read_position, reference, page_flow FROM user_books\(only)") {
            have[row["book_id"]] = row
        }
        for id in Set(have.keys).subtracting(bookIDs) {
            try db.execute(sql: "DELETE FROM user_books WHERE book_id = ?", arguments: [id])
        }
        for id in bookIDs {
            let want = record.userBooks[id] ?? .init()
            let place = places[id]
            if let row = have[id], row["rating"] as Int? == want.rating, row["to_read_position"] as Int? == place,
               row["reference"] as Bool == want.reference, row["page_flow"] as String? == want.pageFlow {
                continue
            }
            try db.execute(sql: """
                INSERT INTO user_books (book_id, rating, to_read_position, reference, page_flow, generation) VALUES (?, ?, ?, ?, ?, 0)
                ON CONFLICT (book_id) DO UPDATE SET rating = excluded.rating, to_read_position = excluded.to_read_position,
                    reference = excluded.reference, page_flow = excluded.page_flow
                """, arguments: [id, want.rating, place, want.reference, want.pageFlow])
        }

        // Read-throughs.
        var haveRTs: [Int: ReadingRecord.ReadThrough] = [:]
        for row in try Row.fetchAll(db, sql: """
            SELECT id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome, paused, last_read_at, book_title,
                book_authors, pending, ended_here
            FROM read_throughs\(part?.readThroughFilter ?? "")
            """) {
            let rt = readThrough(row)
            haveRTs[rt.id] = rt
        }
        for id in Set(haveRTs.keys).subtracting(record.readThroughs.keys) {
            try db.execute(sql: "DELETE FROM read_throughs WHERE id = ?", arguments: [id])
        }
        for (id, rt) in record.readThroughs where haveRTs[id] != rt {
            try db.execute(sql: """
                INSERT INTO read_throughs (id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome, paused, last_read_at,
                    book_title, book_authors, pending, ended_here, generation)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
                ON CONFLICT (id) DO UPDATE SET book_id = excluded.book_id, begin_day = excluded.begin_day, end_day = excluded.end_day,
                    began_at = excluded.began_at, ended_at = excluded.ended_at, made_seq = excluded.made_seq, outcome = excluded.outcome,
                    paused = excluded.paused, last_read_at = excluded.last_read_at,
                    book_title = excluded.book_title, book_authors = excluded.book_authors, pending = excluded.pending,
                    ended_here = excluded.ended_here
                """, arguments: [id, rt.bookID, rt.beginDay, rt.endDay, rt.beganAt, rt.endedAt, rt.madeSeq, rt.outcome, rt.paused,
                                 rt.lastReadAt, rt.bookTitle, rt.bookAuthors, rt.pending, rt.endedHere])
        }

        // Lists.
        if let part, part.lists.isEmpty, part.localLists.isEmpty { return }
        var haveLists: [Int: ReadingRecord.List] = [:]
        for row in try Row.fetchAll(db, sql: """
            SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending FROM lists\(
                part.map { " WHERE id IN (\(idList($0.lists)))" } ?? "")
            """) {
            let list = list(row, books: [:])
            haveLists[list.id] = list
        }
        let haveBooks = try listBookRows(db, table: "list_books", lists: part?.lists)
        for id in Set(haveLists.keys).subtracting(record.lists.keys) {
            try db.execute(sql: "DELETE FROM lists WHERE id = ?", arguments: [id])
        }
        for (id, list) in record.lists {
            var bare = list
            bare.books = []
            if haveLists[id] != bare {
                try db.execute(sql: """
                    INSERT INTO lists (id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares,
                        pending, generation)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
                    ON CONFLICT (id) DO UPDATE SET local_id = excluded.local_id, name = excluded.name, description = excluded.description,
                        is_ordered = excluded.is_ordered, default_sort = excluded.default_sort, owner_id = excluded.owner_id,
                        owner_name = excluded.owner_name, permission = excluded.permission, shares = excluded.shares,
                        pending = excluded.pending
                    """, arguments: [id, list.localID, list.name, list.description, list.isOrdered, list.defaultSort, list.ownerID,
                                     list.ownerName, list.permission, list.shares, list.pending])
            }
            try writeListBooks(list.books, list: id, table: "list_books", have: haveBooks[id] ?? [:], in: db)
        }
    }

    // MARK: - Confirming

    /// Keeps a reading change the server took in until the feed brings the
    /// record back, and a Reading Session until Reading Stats count it. It's
    /// kept as it was sent: a later place or snapshot can have replaced its
    /// row in the journal while it was on its way. A duplicate was taken in
    /// by an earlier send whose answer never came.
    static func keepAccepted(_ row: JournalRow, duplicate: Bool = false, in db: Database) throws {
        let now = Date().timeIntervalSince1970
        if layerTypes.contains(row.type) {
            try db.execute(sql: """
                INSERT OR REPLACE INTO journal_applied (seq, event_id, type, at, payload, file_id, book_id, accepted_at, sent_unnamed)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                """, arguments: [row.seq, row.eventID, row.type, row.at.timeIntervalSince1970, row.payload, row.fileID, row.bookID, now,
                                 row.sentUnnamed])
        }
        if row.type == Shishoapp.JournalEventType.readingSession.rawValue {
            try db.execute(sql: "INSERT OR REPLACE INTO unstated_sessions (event_id, payload, accepted_at, seq) VALUES (?, ?, ?, ?)",
                           arguments: [row.eventID, row.payload, now, row.seq])
        }
        if let book = row.bookID, readThroughTypes.map(\.rawValue).contains(row.type) {
            // The first of a delete's making events the server takes in: the
            // Read-throughs the feed brought by now were there before them,
            // so they can't be the one those events make. Later ones can't
            // say so: the feed may have brought what earlier ones made, and
            // neither can a duplicate, whose Read-through a pull since the
            // send it answers may have brought.
            let untaken = try Row.fetchAll(db, sql: """
                SELECT seq, known_ids FROM pending_read_through_deletes WHERE book_id = ? AND seq > ? AND made_seq <= ?
                    AND read_through_id IS NULL AND NOT taken_in
                """, arguments: [book, row.seq, row.seq])
            let synced = untaken.isEmpty || duplicate ? [] : try Int.fetchAll(db, sql: "SELECT id FROM synced_read_throughs WHERE book_id = ?",
                                                                              arguments: [book])
            for pending in untaken {
                let known = Set((try? JSONDecoder().decode([Int].self, from: Data((pending["known_ids"] as String).utf8))) ?? [])
                    .union(synced).sorted()
                try db.execute(sql: "UPDATE pending_read_through_deletes SET taken_in = TRUE, known_ids = ? WHERE seq = ?",
                               arguments: [String(decoding: try JSONEncoder().encode(known), as: UTF8.self), pending["seq"] as Int])
            }
        }
        try db.execute(sql: "UPDATE pending_read_through_deletes SET accepted_at = ? WHERE event_id = ?", arguments: [now, row.eventID])
    }

    /// The changes to a Book's Read-throughs, and to its own record,
    /// which the feed's entries of each kind bring back.
    static let readThroughTypes = [Shishoapp.JournalEventType.readThroughStart, .readThroughFinish, .readThroughAbandon,
                                   .readThroughPause, .readThroughResume, .readThroughDelete, .readingPosition, .readingSession]
    static let userBookTypes = [Shishoapp.JournalEventType.referenceMark, .referenceRemove, .ratingSet, .ratingClear, .toReadAdd,
                                .toReadRemove, .toReadMove]

    /// The feed brought a Book's Read-through or record: the changes of
    /// types to it the server took in are in the synced copy now, so they
    /// stop being laid over it. Syncs run one at a time, so what the feed
    /// brings after a change was taken in already holds it. Each kind
    /// confirms only its own changes: a Book's record can come a page before
    /// the Read-through a place started.
    static func confirmApplied(book: Int, types: [Shishoapp.JournalEventType], in db: Database) throws {
        let names = types.map { "'\($0.rawValue)'" }.joined(separator: ",")
        try db.execute(sql: """
            DELETE FROM journal_applied WHERE COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id)) = ?
                AND type IN (\(names))
            """, arguments: [book])
    }

    /// The feed brought a List: the changes to it the server took in, named
    /// by its id or the local id this installation made it under.
    static func confirmApplied(list: Int, localID: String?, in db: Database) throws {
        try db.execute(sql: """
            DELETE FROM journal_applied WHERE type LIKE 'list_%'
                AND (json_extract(CAST(payload AS TEXT), '$.list_id') = ? OR json_extract(CAST(payload AS TEXT), '$.local_id') = ?)
            """, arguments: [list, localID ?? ""])
    }

    /// The feed caught up after since: what the server took in before then
    /// is in the synced copy now, so what those changes touched is rebuilt,
    /// with any Read-through delete that got the id it waited for, or went.
    /// It returns whether one got its id or went, so it, or the changes
    /// behind it, can go.
    @discardableResult
    func feedCaughtUp(since: Date) throws -> Bool {
        try pool.write { db in
            var scope = LayerScope()
            // A place or session goes by the Book its File is in now too,
            // which nothing links to once its row goes.
            for row in try Row.fetchAll(db, sql: """
                SELECT seq, type, at, payload, \(CatalogStore.bookOf) AS book, (SELECT f.book_id FROM book_files f WHERE f.id = file_id) AS file_book
                FROM journal_applied WHERE accepted_at < ?
                """, arguments: [since.timeIntervalSince1970]) {
                if let event = CatalogStore.layerEvent(seq: row["seq"], type: row["type"], at: row["at"], payload: row["payload"]) {
                    scope.add(event.change, book: row["book"])
                    if let book = row["file_book"] as Int? { scope.books.insert(book) }
                }
            }
            try db.execute(sql: "DELETE FROM journal_applied WHERE accepted_at < ?", arguments: [since.timeIntervalSince1970])
            let named = try CatalogStore.settlePendingDeletes(db, scope: &scope)
            if !scope.isEmpty {
                try CatalogStore.rebuildLayer(db, scope: scope)
            }
            return named
        }
    }

    /// Of books, those with places or sessions laid over them, by the Book
    /// their journal rows name or the one their File is in now: what a place
    /// does depends on its File, which the Book's entry brings.
    static func booksWithPlaces(among books: Set<Int>, in db: Database) throws -> Set<Int> {
        guard !books.isEmpty else { return [] }
        let sql = ["journal", "journal_applied"].map { table in
            """
            SELECT \(bookOf) FROM \(table) WHERE type IN (\(placeTypes))
            UNION SELECT book_id FROM book_files WHERE id IN (SELECT file_id FROM \(table) WHERE type IN (\(placeTypes)))
            """
        }.joined(separator: " UNION ")
        return books.intersection(try Int.fetchAll(db, sql: sql))
    }

    /// Keeps the Read-through the journal's delete seq deletes by the
    /// server's id, as the synced copy has it, until Reading Stats count the
    /// delete, as one waiting for its id is kept: the server deletes its
    /// sessions with it, so those not sent yet, or not counted yet, stay
    /// out of Reading Stats and the Calendar (sessionSnapshots), and so does
    /// its finish, or its Did Not Finish, which the copies count
    /// (deletedEnds). Once the feed brings the delete, the synced copy
    /// can't say what the Read-through was.
    static func keepDeletedReadThrough(_ id: Int, seq: Int, at date: Date, in db: Database) throws {
        try db.execute(sql: """
            INSERT INTO pending_read_through_deletes (seq, event_id, book_id, begin_day, end_day, known_ids, taken_in, deleted_at,
                read_through_id, outcome, ended_seen_at, ended_seen_seq, former_book_id)
            SELECT j.seq, j.event_id, rt.book_id, rt.begin_day, rt.end_day, '[]', FALSE, ?, rt.id, rt.outcome, rt.ended_seen_at,
                rt.ended_seen_seq, rt.former_book_id
            FROM journal j JOIN synced_read_throughs rt ON rt.id = ? WHERE j.seq = ?
            """, arguments: [date.timeIntervalSince1970, id, seq])
    }

    /// The Read-throughs deleted here whose sessions the server deletes with
    /// them, until Reading Stats count the delete, with every other
    /// Read-through of their Books shown here, synced or made here
    /// (PendingDelete.deletes). Each is dated in zone, the user's: the day
    /// the server gives a moment a change not yet confirmed began or ended
    /// one, which can differ from the phone's. One whose Book the server
    /// deleted has no sessions left here to take, its Files gone with it.
    static func deletedReadThroughs(_ db: Database, zone: TimeZone) throws -> [PendingDelete.ReadThrough] {
        func days(_ row: Row) -> (begin: String?, end: String?) {
            let begin: String? = (row["began_at"] as Double?).map { day(Date(timeIntervalSince1970: $0), in: zone) } ?? row["begin_day"]
            let end: String? = (row["ended_at"] as Double?).map { day(Date(timeIntervalSince1970: $0), in: zone) } ?? row["end_day"]
            // A Read-through ends no earlier than it began, as the server
            // dates it.
            if let begin, let end, end < begin { return (begin, begin) }
            return (begin, end)
        }
        let deleted = try Row.fetchAll(db, sql: """
            SELECT seq, book_id, begin_day, end_day, began_at, ended_at, deleted_at, read_through_id, made_seq
            FROM pending_read_through_deletes WHERE book_id IS NOT NULL
            """).map { row in
            let (begin, end) = days(row)
            // Waiting for its id, it was made here; the delete's seq stands in.
            // With no end day, it was underway when deleted.
            return PendingDelete.ReadThrough(id: row["read_through_id"] ?? -(row["seq"] as Int), bookID: row["book_id"], beginDay: begin,
                                      endDay: end, underway: end == nil, madeAt: (row["began_at"] as Double?) ?? row["ended_at"],
                                      deletedAt: row["deleted_at"], madeSeq: row["made_seq"], deletedSeq: row["seq"])
        }
        guard !deleted.isEmpty else { return [] }
        let others = try Row.fetchAll(db, sql: """
            SELECT id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome FROM read_throughs
            WHERE book_id IN (\(idList(Set(deleted.map(\.bookID))))) AND id NOT IN (\(idList(Set(deleted.map(\.id)))))
            """).map { row in
            let (begin, end) = days(row)
            return PendingDelete.ReadThrough(id: row["id"], bookID: row["book_id"], beginDay: begin, endDay: end,
                                      underway: (row["outcome"] as String) == "underway",
                                      madeAt: (row["began_at"] as Double?) ?? row["ended_at"],
                                      madeSeq: row["made_seq"])
        }
        return deleted + others
    }

    /// A row of pending_read_through_deletes as the delete waiting for its id.
    private static func waitingDelete(_ row: Row) -> PendingDelete.Waiting {
        let known = (try? JSONDecoder().decode([Int].self, from: Data((row["known_ids"] as String).utf8))) ?? []
        return PendingDelete.Waiting(bookID: row["book_id"], beginDay: row["begin_day"], endDay: row["end_day"], beganAt: row["began_at"],
                                     endedAt: row["ended_at"], known: Set(known), takenIn: row["taken_in"])
    }

    /// The time zones the server can have dated a Read-through made here
    /// in: the user's setting, when Reading Stats said it, or UTC, its
    /// default for a user with none, as well as the phone's own.
    private static func serverZones(_ db: Database) throws -> [TimeZone] {
        [.current, try statsZone(db).flatMap(TimeZone.init(identifier:)), TimeZone(identifier: "UTC")].compactMap { $0 }
    }

    /// Takes out of record the synced Read-throughs a delete waiting for its
    /// id could be deleting, so the one it deleted stays hidden while the
    /// sync that brings it runs, until the feed has caught up and the delete
    /// gets its id (settlePendingDeletes). If the delete goes instead, they
    /// show again. A making event sent whose answer hasn't come may have
    /// been taken in, as when the answer was lost and the next sync pulls
    /// before it sends the event again, so it hides them too. It goes by
    /// each Read-through's own Book, so a rebuild of part of the layer hides
    /// what rebuilding everything would.
    private static func hideAwaited(_ record: inout ReadingRecord, in db: Database) throws {
        let names = readThroughTypes.map { "'\($0.rawValue)'" }.joined(separator: ",")
        let waiting = try Row.fetchAll(db, sql: """
            SELECT * FROM (
                SELECT book_id, begin_day, end_day, began_at, ended_at, known_ids,
                    taken_in OR by_event OR EXISTS (SELECT 1 FROM journal j WHERE j.book_id = p.book_id AND j.seq < p.seq
                        AND j.seq >= p.made_seq AND j.type IN (\(names)) AND j.sent_at IS NOT NULL) AS taken_in
                FROM pending_read_through_deletes p WHERE read_through_id IS NULL)
            WHERE taken_in
            """).map(waitingDelete)
        guard !waiting.isEmpty else { return }
        let zones = try serverZones(db)
        let claimed = Set(try Int.fetchAll(db, sql: "SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL"))
        for delete in waiting {
            let synced = record.readThroughs.values.filter { $0.bookID == delete.bookID }.map {
                PendingDelete.Candidate(id: $0.id, beginDay: $0.beginDay, endDay: $0.endDay)
            }
            for rt in delete.possible(synced, claimed: claimed, zones: zones) {
                record.readThroughs[rt.id] = nil
            }
        }
    }

    // MARK: - Deleting a Read-through before the feed brings it

    /// Deletes a Read-through made here that the server has, or may have,
    /// made too: its making events were sent or are being sent, or reading
    /// made it, whose places can't be dropped. The server deletes a finished
    /// Read-through only by its id, so the delete waits in the journal,
    /// naming it by its id here, which hides it at once, until the feed
    /// brings the one those events made (settlePendingDeletes). The Book's
    /// later changes wait behind it, so the server takes them after the
    /// delete, as they were made: a start isn't lost to the Read-through
    /// still underway there, and a place after it doesn't carry that one on.
    /// It returns the delete's seq.
    @discardableResult
    static func deleteOnceKnown(_ id: Int, book: Int, at date: Date, day: String, in db: Database) throws -> Int? {
        guard let row = try Row.fetchOne(db, sql: "SELECT begin_day, end_day, began_at, ended_at FROM read_throughs WHERE id = ?",
                                         arguments: [id]) else { return nil }
        let known = try Int.fetchAll(db, sql: "SELECT id FROM synced_read_throughs WHERE book_id = ? ORDER BY id", arguments: [book])
        let names = readThroughTypes.map { "'\($0.rawValue)'" }.joined(separator: ",")
        let made = try makingEvent(of: id, book: book, in: db) ?? 0
        let takenIn = try Bool.fetchOne(db, sql: """
            SELECT EXISTS (SELECT 1 FROM journal_applied
                WHERE COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id)) = ? AND type IN (\(names)) AND seq >= ?)
            """, arguments: [book, made]) ?? false
        // What made it goes as it is: a later place or snapshot of the same
        // sitting doesn't replace it from behind the delete.
        try db.execute(sql: "UPDATE journal SET coalesce_key = NULL WHERE book_id = ? AND coalesce_key IS NOT NULL", arguments: [book])
        let payload = try JSONEncoder().encode(Shishoapp.JournalReadThroughDeletePayload(readThroughId: id, day: day))
        let seq = try append(db, type: .readThroughDelete, at: date, payload: payload, fileID: nil, coalesceKey: nil, bookID: book)
        // The event that made it, which a server keeping what each event
        // made deletes it by (pendingJournal).
        // Named by it from the start when a server that keeps what events
        // made has it, so the feed can't match it to another device's
        // Read-through first.
        let maker = try Row.fetchOne(db, sql: """
            SELECT event_id, sent_at IS NOT NULL AND NOT sent_unnamed AS named FROM journal WHERE seq = ?
            UNION SELECT event_id, NOT sent_unnamed FROM journal_applied WHERE seq = ?
            """, arguments: [made, made])
        try db.execute(sql: """
            INSERT INTO pending_read_through_deletes (seq, event_id, book_id, begin_day, end_day, began_at, ended_at, made_seq,
                known_ids, taken_in, deleted_at, made_event_id, by_event)
            SELECT seq, event_id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM journal WHERE seq = ?
            """, arguments: [book, row["begin_day"] as String?, row["end_day"] as String?, row["began_at"] as Double?,
                             row["ended_at"] as Double?, made, String(decoding: try JSONEncoder().encode(known), as: UTF8.self), takenIn,
                             date.timeIntervalSince1970, maker?["event_id"] as String?, (maker?["named"] as Bool?) ?? false, seq])
        return seq
    }

    /// The seq of the event that made the Read-through id of book, laid
    /// over the record as a rebuild lays it: the latest that brought it in,
    /// since one started by reading can have the id of an older one gone.
    /// Nil when none did.
    private static func makingEvent(of id: Int, book: Int, in db: Database) throws -> Int? {
        let part = try widen(LayerScope(books: [book]), in: db)
        var record = try syncedRecord(db, part: part)
        try hideAwaited(&record, in: db)
        let events = try layerEvents(db, part: part)
        let files = try layerFiles(db, events: events)
        var made: Int?
        for event in events {
            let had = record.readThroughs[id] != nil
            ReadingLayer.apply(event, to: &record, files: files)
            if !had, record.readThroughs[id] != nil { made = event.seq }
        }
        return made
    }

    /// Gives each Read-through delete waiting for its id the id of the one
    /// its making events made, once nothing of the Book's before it waits to
    /// be sent or for the feed, and the feed has caught up, so every
    /// Read-through it could be is in the synced copy. A delete whose events
    /// the server took none of, or whose Read-through the feed never
    /// brought, as in a Book marked Reference elsewhere first, goes, as does
    /// one that can't tell which it is (PendingDelete.Waiting.match), leaving what
    /// the feed brought for the user. What each changes goes in scope, for
    /// the layer to be rebuilt. It returns whether any got its id or went,
    /// so what waited behind it can be sent.
    static func settlePendingDeletes(_ db: Database, scope: inout LayerScope) throws -> Bool {
        let names = readThroughTypes.map { "'\($0.rawValue)'" }.joined(separator: ",")
        let bookOf = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"
        var named = false
        // One naming the event that made its Read-through needs no id: once
        // the feed has caught up after the server took it in, the synced
        // copy holds what it did.
        let done = try Int.fetchAll(db, sql: """
            SELECT book_id FROM pending_read_through_deletes p WHERE by_event AND read_through_id IS NULL
                AND NOT EXISTS (SELECT 1 FROM journal j WHERE j.event_id = p.event_id)
                AND NOT EXISTS (SELECT 1 FROM journal_applied a WHERE a.event_id = p.event_id)
            """)
        if !done.isEmpty {
            scope.books.formUnion(done)
            try db.execute(sql: """
                DELETE FROM pending_read_through_deletes WHERE by_event AND read_through_id IS NULL
                    AND event_id NOT IN (SELECT event_id FROM journal) AND event_id NOT IN (SELECT event_id FROM journal_applied)
                """)
        }
        for row in try Row.fetchAll(db, sql: """
            SELECT seq, book_id, begin_day, end_day, began_at, ended_at, known_ids, taken_in FROM pending_read_through_deletes
            WHERE read_through_id IS NULL AND NOT by_event ORDER BY seq
            """) {
            let seq: Int = row["seq"]
            let book: Int = row["book_id"]
            let behind = try Bool.fetchOne(db, sql: """
                SELECT EXISTS (SELECT 1 FROM journal WHERE book_id = ? AND seq < ? AND type IN (\(names)) AND held_for IS NULL)
                    OR EXISTS (SELECT 1 FROM journal_applied WHERE \(bookOf) = ? AND seq < ? AND type IN (\(names)))
                """, arguments: [book, seq, book, seq]) ?? false
            guard !behind else { continue }
            scope.books.insert(book)
            let claimed = Set(try Int.fetchAll(db, sql: "SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL"))
            let synced = try Row.fetchAll(db, sql: "SELECT id, begin_day, end_day FROM synced_read_throughs WHERE book_id = ? ORDER BY id",
                                          arguments: [book]).map { PendingDelete.Candidate(id: $0["id"], beginDay: $0["begin_day"], endDay: $0["end_day"]) }
            let match = waitingDelete(row).match(synced, claimed: claimed, zones: try serverZones(db))
            if let match {
                let day = try Data.fetchOne(db, sql: "SELECT payload FROM journal WHERE seq = ?", arguments: [seq]).flatMap {
                    try? makeShishoDecoder().decode(Shishoapp.JournalReadThroughDeletePayload.self, from: $0).day
                } ?? ""
                let payload = try JSONEncoder().encode(Shishoapp.JournalReadThroughDeletePayload(readThroughId: match, day: day))
                try db.execute(sql: "UPDATE journal SET payload = ? WHERE seq = ?", arguments: [payload, seq])
                try db.execute(sql: "UPDATE pending_read_through_deletes SET read_through_id = ? WHERE seq = ?", arguments: [match, seq])
                scope.readThroughs.insert(match)
                named = true
            } else {
                try db.execute(sql: "DELETE FROM journal WHERE seq = ?", arguments: [seq])
                try db.execute(sql: "DELETE FROM pending_read_through_deletes WHERE seq = ?", arguments: [seq])
                try restorePlaces(seqs: [seq], in: db)
                named = true
            }
        }
        return named
    }
}

/// Which Read-through a delete waiting for its id deletes.
enum PendingDelete {
    struct Candidate: Equatable, Sendable {
        let id: Int
        var beginDay: String?
        var endDay: String?
    }

    /// A delete waiting for its id: the deleted Read-through's Book and
    /// days, the moments its making events began and ended it, the ids of
    /// the Book's Read-throughs the feed had brought before the server took
    /// in the first of its making events, and whether it took one in.
    struct Waiting: Equatable, Sendable {
        let bookID: Int
        var beginDay: String?
        var endDay: String?
        var beganAt: Double?
        var endedAt: Double?
        let known: Set<Int>
        let takenIn: Bool

        /// Of the Book's Read-throughs the feed brought, those its making
        /// events could have made: brought since, claimed by no other delete,
        /// and begun and ended on the days the deleted one did, since another
        /// device can make one meanwhile, as when the web marks the Book read
        /// and the server takes the places in without making one of them.
        /// The server dates a Read-through reading made in the user's time
        /// zone setting, or UTC without one, so a day counts in any of zones,
        /// the phone's among them. None until the server takes one in: the feed
        /// brought every one there before that.
        func possible(_ synced: [Candidate], claimed: Set<Int>, zones: [TimeZone]) -> [Candidate] {
            guard takenIn else { return [] }
            let begins = Self.days(beginDay, at: beganAt, in: zones)
            let ends = Self.days(endDay, at: endedAt, in: zones)
            return synced.filter {
                !known.contains($0.id) && !claimed.contains($0.id) && Self.matches($0.beginDay, begins) && Self.matches($0.endDay, ends)
            }
        }

        /// The one its making events made: the only possible one. Nil when
        /// there's none, or when more than one could be it, since deleting
        /// the wrong one loses another Read-through; the user can delete the
        /// right one by its id then.
        func match(_ synced: [Candidate], claimed: Set<Int>, zones: [TimeZone]) -> Int? {
            let possible = possible(synced, claimed: claimed, zones: zones)
            return possible.count == 1 ? possible[0].id : nil
        }

        /// The days a Read-through's begin or end can have, nil for one it
        /// doesn't have: the day the phone gave it, and at's day in each of
        /// zones.
        private static func days(_ day: String?, at: Double?, in zones: [TimeZone]) -> Set<String>? {
            guard day != nil || at != nil else { return nil }
            var days = Set([day].compactMap { $0 })
            if let at {
                days.formUnion(zones.map { CatalogStore.day(Date(timeIntervalSince1970: at), in: $0) })
            }
            return days
        }

        /// Whether a Read-through's day is one of days, or neither has one.
        private static func matches(_ day: String?, _ days: Set<String>?) -> Bool {
            guard let day, let days else { return day == nil && days == nil }
            return days.contains(day)
        }
    }

    /// One of the Read-throughs of a Book with a Read-through deleted here,
    /// as the server places Reading Sessions in them (readThroughAt in
    /// pkg/reading): its days, and whether it's underway, which leaves it
    /// open after its begin day. madeAt is when a change not yet confirmed
    /// made it, for one made here, and deletedAt when it was deleted here,
    /// for one whose sessions the server deletes with it. madeSeq and
    /// deletedSeq are those changes' places in the journal, when known.
    struct ReadThrough: Equatable, Sendable {
        let id: Int
        let bookID: Int
        var beginDay: String?
        var endDay: String?
        var underway: Bool
        var madeAt: Double?
        var deletedAt: Double?
        var madeSeq: Int?
        var deletedSeq: Int?

        /// Whether it was underway on day: from its begin day, or from
        /// before anything was recorded without one, to its end day, or on
        /// with none while underway. One that ended with no end day covers
        /// no day.
        func covers(_ day: String) -> Bool {
            if let beginDay, day < beginDay { return false }
            return underway || endDay.map { day <= $0 } ?? false
        }
    }

    /// Whether a session of book that started at startedAt, on day in the
    /// user's time zone, is in a Read-through deleted here, so the server
    /// deletes it with that Read-through: as the server places sessions, in
    /// the newest of the Book's Read-throughs that covers its day, and the
    /// deleted one only when it was deleted after the session started.
    /// A session with seq, its place in the journal, goes among those the
    /// events before it had made and not deleted, since the server takes
    /// them in that order and leaves a session where it first put it.
    /// Read-throughs made here are newer than those the feed brought, which
    /// the server numbers in the order it made them, and are in the order
    /// they were made.
    static func deletes(_ readThroughs: [ReadThrough], book: Int, startedAt: Double, day: String, seq: Int? = nil) -> Bool {
        func order(_ rt: ReadThrough) -> (Int, Double) {
            rt.id < 0 ? (1, rt.madeAt ?? 0) : (0, Double(rt.id))
        }
        func there(_ rt: ReadThrough) -> Bool {
            guard let seq else { return rt.deletedAt.map { startedAt < $0 } ?? true }
            return (rt.madeSeq.map { $0 < seq } ?? true) && (rt.deletedSeq.map { $0 > seq } ?? true)
        }
        let newest = readThroughs
            .filter { rt in rt.bookID == book && there(rt) && rt.covers(day) }
            .max { order($0) < order($1) }
        return newest?.deletedAt != nil
    }
}
