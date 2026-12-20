import Foundation
import GRDB
import ShishoAPI

/// An audiobook File as the player needs it, from the device's copy of the
/// catalog.
struct ListeningFile: Equatable, Sendable {
    let fileID: Int
    let book: BookSummary
    /// Keys the File's own cover, which can differ from its Book's; empty
    /// when it has none.
    var coverVersion = ""
    /// The File's label among its Book's Files.
    var displayName = ""
    var narrators: [String] = []
    /// The narrators' Persons, in the same order, so their names link to
    /// their pages.
    var narratorIDs: [Int] = []
    /// The Book's authors, with their Persons, as its page lists them.
    var authors: [BookDetail.Author] = []
    /// The Book's first Series and its place in it, which Now Playing's
    /// header names.
    var series: ListeningSeries?
    /// The real length, which speed doesn't change.
    let duration: Double
    /// Shisho's chapters, top level only, in order (ADR 0022).
    let chapters: [AudioChapter]
    /// Its Tracks in play order (ADR 0035), from a server speaking app
    /// protocol 2. Empty from one speaking protocol 1, whose audiobook is one
    /// Track at the File's own routes.
    var tracks: [AudioTrack] = []
    /// An audiobook type (`FileTypes.audiobooks`), which its cover is keyed
    /// by.
    let fileType: String

    /// Plays as several Tracks on one timeline (`TrackComposition`), rather
    /// than the File's one file.
    var isMultiTrack: Bool { tracks.count > 1 }
}

/// A Book's place in a Series.
struct ListeningSeries: Equatable, Sendable {
    let name: String
    let number: Double?
    var numberEnd: Double?
}

/// How far through a Book's audiobook the user is, for its Book page.
struct ListenProgress: Equatable, Sendable {
    let fileID: Int
    let seconds: Double
    let duration: Double
    let chapters: [AudioChapter]
    /// A Read-through of the Book is underway.
    let underway: Bool
    /// The File's label, which says which one plays when the Book has more
    /// than one audiobook.
    var fileName = ""
    var narrators: [String] = []
    var audiobookCount = 1
    /// How big the File is, said before it's been listened to.
    var sizeBytes = 0

    var fraction: Double { duration > 0 ? min(1, max(0, seconds / duration)) : 0 }
}

/// A change the server refused, for the user to read.
struct JournalNote: Equatable, Identifiable, Sendable {
    let id: Int
    let at: Date
    let eventType: String
    let reason: String
}

/// A journal event waiting to be sent.
struct JournalRow: Equatable, Sendable {
    let seq: Int
    let eventID: String
    let type: String
    let at: Date
    let payload: Data
    var fileID: Int?
    var bookID: Int?
    /// An earlier batch sent it, so the server may have it whatever
    /// becomes of this one.
    var sentBefore = false
    /// A batch sent it to a server that didn't keep what it made, so no
    /// delete can name it (ADR 0033).
    var sentUnnamed = false
    /// What's sent for it instead of payload, which the journal keeps as
    /// the change is laid over the record: a Read-through delete named by
    /// the event that made the Read-through (ADR 0033).
    var wirePayload: Data?
}

extension CatalogStore {
    /// A File's length changed to now, as when a Scan adds or takes away a
    /// Track: its places here and the server's place copied here show their
    /// seconds as a share of the new length, so covers and lists agree with
    /// the Listen card, which works from seconds. The server rescales its
    /// own when a Scan changes a File's Tracks (MergeAudioFiles in
    /// pkg/reading) and sends it too, which may come first: a share of
    /// seconds comes out the same either way, so a place given only as a
    /// percentage waits for the server's. When a length changes any other
    /// way, the server keeps its place's share until a place sent from
    /// here, which it works out from the seconds. The triggers keep
    /// local_progress.
    static func rescalePlaces(fileID: Int, to now: Double, in db: Database) throws {
        try db.execute(
            sql: """
            UPDATE local_positions SET
                percentage = MIN(1, seconds / ?),
                offer_percentage = CASE WHEN offer_seconds IS NOT NULL THEN MIN(1, offer_seconds / ?) ELSE offer_percentage END
            WHERE file_id = ?
            """,
            arguments: [now, now, fileID]
        )
        try db.execute(
            sql: "UPDATE reading_positions SET percentage = MIN(1, seconds / ?) WHERE file_id = ? AND seconds IS NOT NULL",
            arguments: [now, fileID]
        )
    }

    // MARK: - Schema

    /// This installation's own place in each File, and the journal of
    /// changes made on the device (ADR 0024), which can't be downloaded
    /// again.
    static func createJournal(_ db: Database) throws {
        // This installation's own place in each File it played or read: an
        // audiobook's in seconds, an ebook's as a CFI (seconds 0), and a
        // Page-based File's as a 0-based page.
        try db.create(table: "local_positions") { t in
            t.primaryKey("file_id", .integer)
            t.column("seconds", .double).notNull()
            t.column("cfi", .text)
            t.column("page", .integer)
            t.column("percentage", .double).notNull()
            t.column("updated_at", .double).notNull()
            // When the server's place was from when this device first
            // moved since its last sync.
            t.column("base_occurred_at", .double)
            // Another device's place that arrived while this one had
            // moves of its own to send, offered until the user picks, with
            // the name of the Device it's from.
            t.column("offer_seconds", .double)
            t.column("offer_cfi", .text)
            t.column("offer_page", .integer)
            t.column("offer_percentage", .double)
            t.column("offer_occurred_at", .double)
            t.column("offer_source", .text)
            t.column("offer_device_id", .text)
            t.column("offer_device_name", .text)
        }
        // Changes made on the device, oldest first, until the server
        // takes them in. held_for is the capability list a server that
        // didn't understand one listed then: it waits until that changes.
        try db.create(table: "journal") { t in
            t.autoIncrementedPrimaryKey("seq")
            t.column("event_id", .text).notNull().unique()
            t.column("type", .text).notNull()
            t.column("at", .double).notNull()
            t.column("payload", .blob).notNull()
            t.column("file_id", .integer)
            // The Book an event is about, so a Book's changes are found
            // without reading every payload.
            t.column("book_id", .integer).indexed()
            // The Bookmark an event is about, so deleting one not yet sent
            // drops its events.
            t.column("bookmark_id", .text).indexed()
            // Position events of one sitting replace each other until
            // sent; the end of a File never is replaced.
            t.column("coalesce_key", .text).indexed()
            t.column("held_for", .text)
            t.column("held_reason", .text)
        }
        // The sitting being timed, at most one.
        try db.create(table: "open_sitting") { t in
            t.primaryKey("id", .integer).check { $0 == 1 }
            t.column("sitting", .blob).notNull()
        }
        // Changes the server refused, for the user to read.
        try db.create(table: "journal_notes") { t in
            t.autoIncrementedPrimaryKey("id")
            t.column("at", .double).notNull()
            t.column("event_type", .text).notNull()
            t.column("reason", .text).notNull()
        }
    }

    // MARK: - Reading

    /// The audiobook File of bookID the Listen button plays: the one
    /// listened to most recently on any device, or else the first, or nil
    /// when the Book has none.
    static func audiobookFileID(_ db: Database, bookID: Int) throws -> Int? {
        try Int.fetchOne(db, sql: """
            WITH \(listenedSQL)
            SELECT file_id FROM listened WHERE book_id = ? ORDER BY touched DESC, position LIMIT 1
            """, arguments: [bookID])
    }

    static func listeningFile(_ db: Database, fileID: Int) throws -> ListeningFile? {
        guard let row = try Row.fetchOne(db, sql: """
                SELECT book_id, duration_seconds, cover_version, display_name, narrators, tracks, file_type FROM book_files
                WHERE id = ? AND \(openableFile(""))
                """, arguments: [fileID]),
              let book = try CatalogStore.book(db, id: row["book_id"])
        else { return nil }
        return ListeningFile(fileID: fileID, book: book.summary, coverVersion: row["cover_version"], displayName: row["display_name"],
                             // Names and their Persons from one row, so they pair.
                             narrators: book.files.first { $0.id == fileID }?.narrators ?? names(row["narrators"]),
                             narratorIDs: book.files.first { $0.id == fileID }?.narratorIDs ?? [],
                             authors: book.authors,
                             series: book.series.first.map { ListeningSeries(name: $0.name, number: $0.number, numberEnd: $0.numberEnd) },
                             duration: row["duration_seconds"] ?? 0, chapters: try chapters(db, fileID: fileID),
                             tracks: tracks(row["tracks"]), fileType: row["file_type"])
    }

    /// The File's top-level chapters with a start time.
    static func chapters(_ db: Database, fileID: Int) throws -> [AudioChapter] {
        try Row.fetchAll(db, sql: """
            SELECT title, start_ms FROM book_file_chapters
            WHERE file_id = ? AND parent_id IS NULL AND start_ms IS NOT NULL
            ORDER BY position
            """, arguments: [fileID]).map {
            AudioChapter(title: $0["title"], start: Double($0["start_ms"] as Int64) / 1000)
        }
    }

    /// The server's place in an audiobook File, in seconds. A place another
    /// reader left only as a percentage is placed by the File's length.
    static func serverPlace(_ db: Database, fileID: Int) throws -> ServerPlace? {
        guard let row = try Row.fetchOne(db, sql: """
            SELECT p.seconds, p.cfi, p.page, p.percentage, p.occurred_at, p.device_id, p.device_name, p.source, f.duration_seconds
            FROM reading_positions p LEFT JOIN book_files f ON f.id = p.file_id
            WHERE p.file_id = ?
            """, arguments: [fileID])
        else { return nil }
        let duration: Double = row["duration_seconds"] ?? 0
        let percentage: Double = row["percentage"]
        let seconds: Double = row["seconds"] ?? percentage * duration
        return ServerPlace(seconds: seconds, occurredAt: Date(timeIntervalSince1970: row["occurred_at"]),
                           deviceID: row["device_id"], source: row["source"], cfi: row["cfi"], percentage: percentage,
                           page: row["page"], deviceName: row["device_name"])
    }

    static func localPlace(_ db: Database, fileID: Int) throws -> LocalPlace? {
        guard let row = try Row.fetchOne(db, sql: """
            SELECT seconds, cfi, page, percentage, updated_at, base_occurred_at, offer_seconds, offer_cfi, offer_page, offer_percentage,
                offer_occurred_at, offer_source, offer_device_id, offer_device_name
            FROM local_positions WHERE file_id = ?
            """, arguments: [fileID])
        else { return nil }
        var offer: ServerPlace?
        if let seconds: Double = row["offer_seconds"], let at: Double = row["offer_occurred_at"] {
            offer = ServerPlace(seconds: seconds, occurredAt: Date(timeIntervalSince1970: at),
                                deviceID: row["offer_device_id"], source: row["offer_source"] ?? "",
                                cfi: row["offer_cfi"], percentage: row["offer_percentage"] ?? 0,
                                page: row["offer_page"], deviceName: row["offer_device_name"])
        }
        return LocalPlace(seconds: row["seconds"], updatedAt: Date(timeIntervalSince1970: row["updated_at"]),
                          pending: try hasPendingMoves(db, fileID: fileID),
                          base: (row["base_occurred_at"] as Double?).map(Date.init(timeIntervalSince1970:)), offer: offer,
                          cfi: row["cfi"], percentage: row["percentage"], page: row["page"])
    }

    /// Keeps another device's place as an offer when it arrives while this
    /// device has moves of its own to send, since sending them may replace
    /// it on the server. A newer one replaces an offer kept already, and the
    /// same move sent again, as when its Device is renamed or deleted,
    /// brings the Device's name up to date, and a CFI the server gives a
    /// KOReader or Kobo place it once sent without one.
    static func keepOffer(_ position: Shishoapp.FeedReadingPosition, ownDeviceID: String, in db: Database) throws {
        guard !ownDeviceID.isEmpty, position.deviceId != ownDeviceID,
              let occurredAt = timestamp(position.occurredAt),
              let place = try serverPlace(db, fileID: position.fileId)
        else { return }
        let offered = try Bool.fetchOne(db, sql: "SELECT offer_seconds IS NOT NULL FROM local_positions WHERE file_id = ?",
                                        arguments: [position.fileId]) ?? false
        guard try offered || hasPendingMoves(db, fileID: position.fileId) else { return }
        try db.execute(sql: """
            UPDATE local_positions SET offer_seconds = ?, offer_cfi = ?, offer_page = ?, offer_percentage = ?, offer_occurred_at = ?,
                offer_source = ?, offer_device_id = ?, offer_device_name = ?
            WHERE file_id = ? AND ? > COALESCE(base_occurred_at, 0) AND ? > COALESCE(offer_occurred_at, 0)
            """, arguments: [place.seconds, place.cfi, place.page, place.percentage, occurredAt, position.source.rawValue,
                             position.deviceId, position.deviceName, position.fileId, occurredAt, occurredAt])
        // The same move by ServerPlace.isSameMove: another Device's move at
        // the same moment is a different one.
        try db.execute(sql: """
            UPDATE local_positions SET offer_device_id = ?, offer_device_name = ?, offer_cfi = COALESCE(offer_cfi, ?)
            WHERE file_id = ? AND offer_occurred_at = ? AND offer_source = ? AND offer_seconds = ?
                AND (offer_cfi IS ? OR offer_cfi IS NULL) AND offer_page IS ? AND offer_percentage = ?
            """, arguments: [position.deviceId, position.deviceName, place.cfi, position.fileId, occurredAt, position.source.rawValue,
                             place.seconds, place.cfi, place.page, place.percentage])
    }

    /// Another device's place, newer than the one this device last moved
    /// from, is where a File opens when nothing here is waiting to be sent
    /// or offered instead (`PlaceRules`). This device's place then stops
    /// being the one covers and lists show, so they show the server's, as
    /// the Book page's cards do; reading here again, or staying here when
    /// it's offered, shows this device's again. Run after each feed page for
    /// every File, so a place a device already had when it updated catches
    /// up too.
    static func dropOutdatedProgress(ownDeviceID: String, in db: Database) throws {
        guard !ownDeviceID.isEmpty else { return }
        try db.execute(sql: """
            DELETE FROM local_progress WHERE file_id IN (
                SELECT l.file_id FROM local_positions l JOIN reading_positions p ON p.file_id = l.file_id
                WHERE l.offer_seconds IS NULL AND p.device_id IS NOT ?
                    AND p.occurred_at > COALESCE(l.base_occurred_at, 0)
                    AND NOT EXISTS (
                        SELECT 1 FROM journal j WHERE j.type = ? AND j.file_id = l.file_id AND j.held_for IS NULL))
            """, arguments: [ownDeviceID, Shishoapp.JournalEventType.readingPosition.rawValue])
    }

    /// The user went to the offered place, or chose to stay. Either way the
    /// server's place now is one they've seen, so it isn't offered or gone
    /// to again until another device moves.
    func resolveOffer(fileID: Int) throws {
        try pool.write { db in
            try CatalogStore.resolveOffer(db, fileID: fileID)
        }
    }

    static func resolveOffer(_ db: Database, fileID: Int) throws {
        try db.execute(sql: """
            UPDATE local_positions SET offer_seconds = NULL, offer_cfi = NULL, offer_page = NULL, offer_percentage = NULL,
                offer_occurred_at = NULL,
                offer_source = NULL, offer_device_id = NULL, offer_device_name = NULL,
                base_occurred_at = MAX(COALESCE(base_occurred_at, 0),
                    COALESCE((SELECT occurred_at FROM reading_positions WHERE file_id = ?), 0))
            WHERE file_id = ?
            """, arguments: [fileID, fileID])
        // This device's place is the one shown again (`dropOutdatedProgress`).
        try db.execute(sql: """
            INSERT INTO local_progress (file_id, percentage)
            SELECT file_id, ROUND(percentage, 2) FROM local_positions
            WHERE file_id = ? AND NOT EXISTS (SELECT 1 FROM local_progress WHERE file_id = ?)
            """, arguments: [fileID, fileID])
    }

    static func hasPendingMoves(_ db: Database, fileID: Int) throws -> Bool {
        try Bool.fetchOne(db, sql: "SELECT EXISTS (SELECT 1 FROM journal WHERE type = ? AND file_id = ? AND held_for IS NULL)",
                          arguments: [Shishoapp.JournalEventType.readingPosition.rawValue, fileID]) ?? false
    }

    /// The Book's audiobook progress, or nil when it has no audiobook. With
    /// fileID, the progress of that audiobook File, for its own page, which
    /// needn't say which File it is.
    static func listenProgress(_ db: Database, bookID: Int, fileID asked: Int? = nil, ownDeviceID: String) throws -> ListenProgress? {
        guard let fileID = try asked ?? audiobookFileID(db, bookID: bookID),
              let file = try listeningFile(db, fileID: fileID)
        else { return nil }
        let choice = PlaceRules.open(local: try localPlace(db, fileID: fileID), server: try serverPlace(db, fileID: fileID),
                                     ownDeviceID: ownDeviceID)
        let underway = try Bool.fetchOne(db, sql: "SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'underway')",
                                         arguments: [bookID]) ?? false
        let audiobooks = try Int.fetchOne(db, sql: """
            SELECT COUNT(*) FROM book_files WHERE book_id = ? AND file_type IN (\(FileTypes.audiobookSQL)) AND file_role != 'supplement'
            """, arguments: [bookID]) ?? 1
        let size = try Int.fetchOne(db, sql: "SELECT size_bytes FROM book_files WHERE id = ?", arguments: [fileID]) ?? 0
        return ListenProgress(fileID: fileID, seconds: choice.start, duration: file.duration, chapters: file.chapters, underway: underway,
                              fileName: file.displayName, narrators: file.narrators, audiobookCount: asked == nil ? audiobooks : 1,
                              sizeBytes: size)
    }

    /// Titles for the Books and Files a diagnostics log names by id, keyed as
    /// the log names them ("book 3", "file 12").
    static func titles(_ db: Database, books: Set<Int>, files: Set<Int>) throws -> [String: String] {
        var titles: [String: String] = [:]
        for id in books {
            if let title = try String.fetchOne(db, sql: "SELECT title FROM books WHERE id = ?", arguments: [id]) {
                titles["book \(id)"] = title
            }
        }
        for id in files {
            if let row = try Row.fetchOne(db, sql: """
                SELECT b.title, f.display_name FROM book_files f JOIN books b ON b.id = f.book_id WHERE f.id = ?
                """, arguments: [id]) {
                let title: String = row["title"]
                let name: String = row["display_name"]
                titles["file \(id)"] = name.isEmpty ? title : "\(title) (\(name))"
            }
        }
        return titles
    }

    static func journalNotes(_ db: Database) throws -> [JournalNote] {
        try Row.fetchAll(db, sql: "SELECT id, at, event_type, reason FROM journal_notes ORDER BY id").map {
            JournalNote(id: $0["id"], at: Date(timeIntervalSince1970: $0["at"]), eventType: $0["event_type"], reason: $0["reason"])
        }
    }

    /// How many changes wait to be sent.
    static func pendingCount(_ db: Database) throws -> Int {
        try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM journal") ?? 0
    }

    /// How many changes the database at path holds that never reached the
    /// server: 0 when there's none there, which this doesn't make.
    static func unsentChanges(atPath path: String) async throws -> Int {
        guard FileManager.default.fileExists(atPath: path) else { return 0 }
        return try await CatalogStore(path: path).pool.read(pendingCount)
    }

    // MARK: - Recording

    /// The periodic save while playing: the place, and the sitting being
    /// timed, in one write that doesn't wait, so the main thread never
    /// waits behind a sync's write. It lands before any write made after it.
    func recordListening(fileID: Int, seconds: Double, percentage: Double, at: Date, sitting: ListeningSitting) throws {
        var payload = Shishoapp.JournalPositionPayload(fileId: fileID, seconds: seconds, percentage: min(1, max(0, percentage)),
                                                       atEnd: false)
        if sitting.fileID == fileID {
            payload.listenedSeconds = sitting.played(at: at)
            payload.listeningSince = JournalTime.string(sitting.startedAt)
        }
        let kept = try JSONEncoder().encode(sitting)
        let key = "position:\(fileID):\(String(sitting.startedAt.timeIntervalSince1970))"
        writeQueued("file \(fileID): couldn't save the place", category: .player) { [payload] db in
            var payload = payload
            payload.percentage = try CatalogStore.audioShare(db, fileID: fileID, seconds: seconds, given: payload.percentage)
            try CatalogStore.writePosition(db, fileID: fileID, seconds: seconds, cfi: nil, percentage: payload.percentage, at: at,
                                           payload: JSONEncoder().encode(payload), coalesceKey: key)
            try db.execute(sql: "INSERT INTO open_sitting (id, sitting) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET sitting = excluded.sitting",
                           arguments: [kept])
        }
    }

    /// Saves the user's place in fileID locally and queues it for the server,
    /// in one transaction. Moves of one sitting replace each other until
    /// sent, but reaching the end is always sent.
    func recordPosition(fileID: Int, seconds: Double, percentage: Double, at: Date, atEnd: Bool,
                        sitting: ListeningSitting?) throws {
        var payload = Shishoapp.JournalPositionPayload(fileId: fileID, seconds: seconds, percentage: min(1, max(0, percentage)),
                                                       atEnd: atEnd)
        if let sitting, sitting.fileID == fileID {
            payload.listenedSeconds = sitting.played(at: at)
            payload.listeningSince = JournalTime.string(sitting.startedAt)
        }
        let key = atEnd ? nil : "position:\(fileID):\(sitting.map { String($0.startedAt.timeIntervalSince1970) } ?? "idle")"
        try pool.write { [payload] db in
            var payload = payload
            // A place at the end is at the end, however near it its seconds
            // are.
            if !atEnd {
                payload.percentage = try CatalogStore.audioShare(db, fileID: fileID, seconds: seconds, given: payload.percentage)
            }
            try CatalogStore.writePosition(db, fileID: fileID, seconds: seconds, cfi: nil, percentage: payload.percentage, at: at,
                                           payload: JSONEncoder().encode(payload), coalesceKey: key)
        }
    }

    /// How far through its File a place seconds in is, by the File's length
    /// in the catalog, or given where none is known. A player still holding
    /// the length it opened with, which a Scan has just changed, would give
    /// the share of the old one.
    static func audioShare(_ db: Database, fileID: Int, seconds: Double, given: Double) throws -> Double {
        guard let length = try Double.fetchOne(db, sql: "SELECT duration_seconds FROM book_files WHERE id = ? AND duration_seconds > 0",
                                               arguments: [fileID]) else { return given }
        return min(1, max(0, seconds / length))
    }

    /// Saves a place locally and queues its event, in the caller's
    /// transaction. coalesceKey names moves that replace each other until
    /// sent; nil is always sent. One sent stays until answered, as it may
    /// be what started a Read-through on the server, which a delete names
    /// by its event (deleteOnceKnown).
    static func writePosition(_ db: Database, fileID: Int, seconds: Double, cfi: String?, page: Int? = nil, percentage: Double,
                              at: Date, payload: Data, coalesceKey key: String?) throws {
        let pending = try hasPendingMoves(db, fileID: fileID)
        let serverAt = try Double.fetchOne(db, sql: "SELECT occurred_at FROM reading_positions WHERE file_id = ?", arguments: [fileID])
        try db.execute(sql: """
            INSERT INTO local_positions (file_id, seconds, cfi, page, percentage, updated_at, base_occurred_at)
            VALUES (?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT (file_id) DO UPDATE SET seconds = excluded.seconds, cfi = excluded.cfi, page = excluded.page,
                percentage = excluded.percentage, updated_at = excluded.updated_at,
                base_occurred_at = CASE WHEN ? THEN local_positions.base_occurred_at ELSE excluded.base_occurred_at END
            """, arguments: [fileID, seconds, cfi, page, percentage, at.timeIntervalSince1970, serverAt, pending])
        if let key {
            try db.execute(sql: "DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL AND sent_at IS NULL", arguments: [key])
        }
        try append(db, type: .readingPosition, at: at, payload: payload, fileID: fileID, coalesceKey: key)
    }

    /// Keeps the sitting being timed, or forgets it with nil, and queues a
    /// snapshot of a sitting's Reading Session, in one transaction: a kill in
    /// between can't lose the session or record it apart from its sitting.
    func saveSitting(_ sitting: ListeningSitting?, recording session: FinishedSession? = nil) throws {
        let kept = try sitting.map { try JSONEncoder().encode($0) }
        try pool.write { db in
            if let session {
                try CatalogStore.appendSession(db, session)
            }
            if let kept {
                try db.execute(sql: "INSERT INTO open_sitting (id, sitting) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET sitting = excluded.sitting",
                               arguments: [kept])
            } else {
                try db.execute(sql: "DELETE FROM open_sitting")
            }
        }
    }

    /// Queues a snapshot of a Reading Session, in the caller's transaction.
    /// A later snapshot of a session replaces one not yet sent; the server
    /// keeps the latest anyway.
    static func appendSession(_ db: Database, _ session: FinishedSession) throws {
        let data = try JSONEncoder().encode(Shishoapp.JournalSessionPayload(
            sessionId: session.sittingID, fileId: session.fileID, startedAt: JournalTime.string(session.startedAt),
            endedAt: JournalTime.string(session.endedAt), startPercentage: min(1, max(0, session.startPercentage)),
            endPercentage: min(1, max(0, session.endPercentage)), duration: session.duration
        ))
        let key = session.sittingID.isEmpty ? nil : "session:\(session.sittingID)"
        if let key {
            try db.execute(sql: "DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL", arguments: [key])
        }
        try append(db, type: .readingSession, at: session.endedAt, payload: data, fileID: session.fileID, coalesceKey: key)
    }

    /// Queues an event, in the caller's transaction, and lays a change to
    /// the reading record over what screens show, rebuilding only what it
    /// touches (LayerScope): places and sessions come many times a minute
    /// while reading, and a whole rebuild of a large library takes a
    /// noticeable moment. It returns the event's place in the journal.
    @discardableResult
    static func append(_ db: Database, type: Shishoapp.JournalEventType, at: Date, payload: Data, fileID: Int?,
                       coalesceKey: String?, bookmarkID: String? = nil, bookID: Int? = nil) throws -> Int {
        let book = try bookID ?? fileID.flatMap { try Int.fetchOne(db, sql: "SELECT book_id FROM book_files WHERE id = ?", arguments: [$0]) }
        try db.execute(sql: """
            INSERT INTO journal (event_id, type, at, payload, file_id, coalesce_key, bookmark_id, book_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
            """, arguments: [UUID().uuidString.lowercased(), type.rawValue, at.timeIntervalSince1970, payload, fileID, coalesceKey,
                             bookmarkID, book])
        let seq = Int(db.lastInsertedRowID)
        guard layerTypes.contains(type.rawValue) else { return seq }
        guard let event = layerEvent(seq: seq, type: type.rawValue, at: at.timeIntervalSince1970, payload: payload) else {
            try rebuildLayer(db)
            return seq
        }
        var scope = LayerScope()
        scope.add(event.change, book: book)
        // A place in a File not in the catalog does nothing.
        if !scope.isEmpty {
            try rebuildLayer(db, scope: scope)
        }
        return seq
    }

    /// The sitting being timed, kept across launches.
    func openSitting() throws -> ListeningSitting? {
        try pool.read { db in
            guard let data = try Data.fetchOne(db, sql: "SELECT sitting FROM open_sitting WHERE id = 1") else { return nil }
            return try? JSONDecoder().decode(ListeningSitting.self, from: data)
        }
    }


    // MARK: - The journal

    /// The oldest events to send, leaving out those a server didn't
    /// understand while it listed capabilities, until the list changes, and
    /// everything from a Read-through delete still waiting for its id on
    /// (deleteOnceKnown), so the server takes them in the order they were
    /// made. Each is marked sent: from now on the server may have it, even
    /// when its answer never comes.
    ///
    /// A server that keeps what each event made (ADR 0033) lets a delete
    /// name the event that made its Read-through instead of waiting for the
    /// id (by_event): one such a server took in, as deleteOnceKnown marks,
    /// or one still to be sent, which goes first. A delete the server hasn't
    /// taken in goes back to waiting for the id when the server no longer
    /// lists the capability, as after going back to an older version.
    func pendingJournal(capabilities: String, limit: Int) throws -> [JournalRow] {
        let listed = capabilities.split(separator: ",").contains { $0 == CatalogStore.journalOutcomes }
        return try pool.write { db in
            let untaken = "seq IN (SELECT seq FROM journal WHERE sent_at IS NULL OR held_for IS NOT NULL)"
            if listed {
                try db.execute(sql: """
                    UPDATE pending_read_through_deletes SET by_event = TRUE
                    WHERE read_through_id IS NULL AND NOT by_event AND \(untaken) AND (
                        EXISTS (SELECT 1 FROM journal j WHERE j.event_id = made_event_id AND NOT j.sent_unnamed AND j.held_for IS NULL)
                        OR EXISTS (SELECT 1 FROM journal_applied a WHERE a.event_id = made_event_id AND NOT a.sent_unnamed))
                    """)
            } else {
                try db.execute(sql: "UPDATE pending_read_through_deletes SET by_event = FALSE WHERE by_event AND read_through_id IS NULL AND \(untaken)")
            }
            let rows = try Row.fetchAll(db, sql: """
                SELECT seq, event_id, type, at, payload, file_id, book_id, sent_at IS NOT NULL AS sent_before, sent_unnamed,
                    (SELECT p.made_event_id FROM pending_read_through_deletes p WHERE p.seq = j.seq AND p.by_event) AS made_by
                FROM journal j
                WHERE (held_for IS NULL OR held_for != ?)
                    AND NOT EXISTS (SELECT 1 FROM pending_read_through_deletes p
                        WHERE p.read_through_id IS NULL AND NOT p.by_event AND p.seq <= j.seq)
                ORDER BY seq LIMIT ?
                """, arguments: [capabilities, limit]).map { row in
                var sent = JournalRow(seq: row["seq"], eventID: row["event_id"], type: row["type"],
                                      at: Date(timeIntervalSince1970: row["at"]), payload: row["payload"], fileID: row["file_id"],
                                      bookID: row["book_id"], sentBefore: row["sent_before"], sentUnnamed: row["sent_unnamed"] || !listed)
                if let madeBy = row["made_by"] as String? {
                    let day = (try? makeShishoDecoder().decode(Shishoapp.JournalReadThroughDeletePayload.self, from: sent.payload))?.day ?? ""
                    sent.wirePayload = try JSONEncoder().encode(Shishoapp.JournalReadThroughDeletePayload(madeBy: madeBy, day: day))
                }
                return sent
            }
            if !rows.isEmpty {
                try db.execute(sql: """
                    UPDATE journal SET sent_at = ?, sent_unnamed = sent_unnamed OR ? WHERE seq IN (\(rows.map { String($0.seq) }.joined(separator: ",")))
                    """, arguments: [Date().timeIntervalSince1970, !listed])
            }
            return rows
        }
    }

    /// Marks rows not sent again, none of which reached the server, so a
    /// change made from now on treats each as pendingJournal found it: one
    /// no batch sent before goes back to never sent.
    func unsend(_ rows: [JournalRow]) throws {
        let fresh = rows.filter { !$0.sentBefore }.map { String($0.seq) }
        guard !fresh.isEmpty else { return }
        try pool.write { db in
            try db.execute(sql: "UPDATE journal SET sent_at = NULL, sent_unnamed = FALSE WHERE seq IN (\(fresh.joined(separator: ",")))")
        }
    }

    /// Applies the server's answer to a batch: taken-in and duplicate events
    /// are done, not-understood ones wait for the capability list to change,
    /// and refused ones are dropped with a note for the user. The places a
    /// Start or an Add to To Read took here come back when the server says
    /// it reset none (ADR 0033), or refused it.
    func applyJournalResults(_ results: [Shishoapp.JournalResult], sent: [JournalRow], capabilities: String) throws {
        let rows = Dictionary(sent.map { ($0.eventID, $0) }, uniquingKeysWith: { first, _ in first })
        let types = rows.mapValues(\.type)
        try pool.write { db in
            // Books whose event a later one replaced while it was sent, as
            // the one taken in joins what's laid over the record, and what
            // refused changes touched, as they fall away from it.
            var scope = LayerScope()
            var whole = false
            for result in results {
                guard let row = rows[result.id] else { continue }
                switch result.result {
                case .accepted, .duplicate:
                    if result.resetPositions == false {
                        scope.books.formUnion(try CatalogStore.restorePlaces(seqs: [row.seq], in: db))
                    } else {
                        try db.execute(sql: "DELETE FROM reset_saves WHERE seq = ?", arguments: [row.seq])
                    }
                    try CatalogStore.keepAccepted(row, duplicate: result.result == .duplicate, in: db)
                    try CatalogStore.finishBookmarkChange(eventID: result.id, duplicate: result.result == .duplicate, in: db)
                    // Kept until the feed brings the Book's flow as the
                    // server kept it.
                    try db.execute(sql: "UPDATE chosen_page_flows SET accepted = TRUE WHERE event_id = ?", arguments: [result.id])
                    try db.execute(sql: "DELETE FROM journal WHERE event_id = ?", arguments: [result.id])
                    if db.changesCount == 0, CatalogStore.layerTypes.contains(row.type), let book = row.bookID {
                        scope.books.insert(book)
                    }
                case .refused:
                    scope.books.formUnion(try CatalogStore.restorePlaces(seqs: [row.seq], in: db))
                    try CatalogStore.undoRefusedBookmarkChange(eventID: result.id, in: db)
                    try db.execute(sql: "DELETE FROM chosen_page_flows WHERE event_id = ?", arguments: [result.id])
                    try db.execute(sql: "DELETE FROM pending_read_through_deletes WHERE event_id = ?", arguments: [result.id])
                    try db.execute(sql: "DELETE FROM journal WHERE event_id = ?", arguments: [result.id])
                    try db.execute(sql: "INSERT INTO journal_notes (at, event_type, reason) VALUES (?, ?, ?)",
                                   arguments: [Date().timeIntervalSince1970, types[result.id] ?? "", result.reason])
                    if CatalogStore.layerTypes.contains(row.type) {
                        if let event = CatalogStore.layerEvent(seq: row.seq, type: row.type, at: row.at.timeIntervalSince1970,
                                                               payload: row.payload) {
                            scope.add(event.change, book: row.bookID)
                            // And the Book its File is in now, which
                            // nothing links to with the row gone.
                            if let file = row.fileID,
                               let book = try Int.fetchOne(db, sql: "SELECT book_id FROM book_files WHERE id = ?", arguments: [file]) {
                                scope.books.insert(book)
                            }
                        } else {
                            whole = true
                        }
                    }
                case .notUnderstood, .unknown:
                    try db.execute(sql: "UPDATE journal SET held_for = ?, held_reason = ? WHERE event_id = ?",
                                   arguments: [capabilities, result.reason, result.id])
                }
            }
            if whole {
                try CatalogStore.rebuildLayer(db)
            } else if !scope.isEmpty {
                try CatalogStore.rebuildLayer(db, scope: scope)
            }
        }
    }

    func dismissJournalNotes() throws {
        try pool.write { db in
            try db.execute(sql: "DELETE FROM journal_notes")
        }
    }
}

/// Times as the journal sends them: RFC 3339 with milliseconds.
enum JournalTime {
    static func string(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    }
}
