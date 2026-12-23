import Foundation
import GRDB

/// Where a Download stands on the device (ADR 0022). How far one that's
/// running has got is kept in memory by `DownloadManager`, not here.
enum DownloadState: String, Sendable {
    /// Wanted and not on the device yet: running, or waiting for a
    /// connection or for Wi-Fi, or paused by the user (`DownloadRow.paused`).
    case queued
    /// On the device, pinned until removed.
    case done
    /// Stopped by something trying again won't fix, such as the File being
    /// gone from the server. Download tries again.
    case failed
}

/// One Download's row.
struct DownloadRow: Equatable, Sendable {
    let fileID: Int
    let fileType: String
    let state: DownloadState
    /// The File's size in the catalog while queued, and the bytes on the
    /// device once done.
    let sizeBytes: Int
    let error: String?
    /// Queued again because the server replaced its File, with the old copy
    /// still on the device, used until the new one arrives.
    var replacing = false
    /// Which copy is in the File's place on the device, new each time one
    /// is put there (`DownloadCopies`).
    var copy: UUID?
    /// Queued, but paused by the user: what it has so far stays, and the
    /// queue passes it over until it's resumed.
    var paused = false
    /// How far a paused one had got when it was paused, from 0 to 1, or nil
    /// when that wasn't known.
    var pausedFraction: Double?
}

/// One Download, as the Downloads tab lists it.
struct StoredDownload: Equatable, Identifiable, Sendable {
    var id: Int { fileID }
    let fileID: Int
    let book: BookSummary
    let fileType: String
    /// The File's label among its Book's Files.
    let label: String
    let state: DownloadState
    let sizeBytes: Int
    let error: String?
    /// Keys the File's own cover, which shows its edition; empty when it
    /// has none and shows its Book's.
    var coverVersion = ""
    /// How far through the File the user is, from 0 to 1: this device's
    /// place, or the server's; nil when it hasn't been started.
    var progress: Double?
    /// Queued again because the server replaced its File, with the old copy
    /// still on the device (DownloadRow.replacing).
    var replacing = false
    /// The File's size in the catalog, which a queued Download counts
    /// against, though sizeBytes was taken when it was queued.
    var fileSizeBytes = 0
    /// Queued, but paused by the user (DownloadRow.paused).
    var paused = false
    /// How far a paused one had got (DownloadRow.pausedFraction).
    var pausedFraction: Double?
}

extension CatalogStore {
    /// The Downloads table: one row per File the user downloaded or asked
    /// to. It has no foreign key to `book_files`, whose rows a Book's update
    /// deletes and inserts again; a row whose File left the catalog is
    /// found by `orphanedDownloads` and removed with its file.
    static func createDownloads(_ db: Database) throws {
        try db.create(table: "downloads") { t in
            t.primaryKey("file_id", .integer)
            t.column("file_type", .text).notNull()
            t.column("state", .text).notNull()
            t.column("size_bytes", .integer).notNull()
            // The File's size in the catalog when it was queued. A File
            // replaced on the server shows as a new size there, and
            // downloads again. Kept apart from size_bytes, which becomes the
            // bytes on the device, so a catalog size that never matched the
            // bytes doesn't download it over and over.
            t.column("catalog_size", .integer).notNull().defaults(to: 0)
            t.column("error", .text)
            // Unused: Remove when finished once marked a Download here for
            // the reader to let go of (finishedDownloads).
            t.column("remove_pending", .boolean).notNull().defaults(to: false)
            // Queued again for a replaced File, its old copy still here.
            t.column("replacing", .boolean).notNull().defaults(to: false)
            // Which copy is in the File's place, a new one each time a copy
            // is put there, so an open removes only the copy it downloaded.
            // Random rather than counted, so a Download removed and made
            // again never reuses one.
            t.column("copy_id", .text)
            t.column("requested_at", .double).notNull()
        }
    }

    /// Queued, but paused by the user (`DownloadRow.paused`).
    static func addDownloadPause(_ db: Database) throws {
        try db.alter(table: "downloads") { t in
            t.add(column: "paused", .boolean).notNull().defaults(to: false)
            t.add(column: "paused_fraction", .double)
        }
    }

    /// When the feed first brought a Read-through as finished, for
    /// `finishedDownloads`. Unlike ended_seen_at, changing the day it was
    /// finished leaves it. Those already here take that, the closest known.
    static func addFinishedSeen(_ db: Database) throws {
        try db.alter(table: "synced_read_throughs") { t in
            t.add(column: "finished_seen_at", .double)
        }
        try db.execute(sql: "UPDATE synced_read_throughs SET finished_seen_at = ended_seen_at WHERE outcome = 'finished'")
    }

    /// The File Types a Download can be made of: the ones this version
    /// knows (ADR 0020).
    static var downloadableTypes: String {
        FileTypes.known.keys.sorted().map { "'\($0)'" }.joined(separator: ",")
    }

    // MARK: - Reading

    /// Whether fileID is a File in the catalog that a Download can be made
    /// of (`openableFile`).
    static func isDownloadable(_ db: Database, fileID: Int) throws -> Bool {
        try Bool.fetchOne(db, sql: "SELECT 1 FROM book_files WHERE id = ? AND \(openableFile(""))",
                          arguments: [fileID]) ?? false
    }

    static func downloads(_ db: Database) throws -> [DownloadRow] {
        try Row.fetchAll(db, sql: """
            SELECT file_id, file_type, state, size_bytes, error, replacing, copy_id, paused, paused_fraction FROM downloads
            ORDER BY requested_at, file_id
            """).map(downloadRow)
    }

    /// The Downloads on their way that a transfer can start, once any the
    /// user paused is resumed: not those of a File this version can't open
    /// now (ADR 0037), which the sync's cleanup removes.
    static func transferable(_ db: Database) throws -> [DownloadRow] {
        try Row.fetchAll(db, sql: """
            SELECT file_id, file_type, state, size_bytes, error, replacing, copy_id, paused, paused_fraction FROM downloads d
            WHERE state = 'queued' AND NOT EXISTS (SELECT 1 FROM book_files f WHERE f.id = d.file_id AND NOT \(openableFile("f")))
            ORDER BY requested_at, file_id
            """).map(downloadRow)
    }

    static func download(_ db: Database, fileID: Int) throws -> DownloadRow? {
        try Row.fetchOne(db, sql: """
            SELECT file_id, file_type, state, size_bytes, error, replacing, copy_id, paused, paused_fraction FROM downloads
            WHERE file_id = ?
            """, arguments: [fileID]).map(downloadRow)
    }

    private static func downloadRow(_ row: Row) -> DownloadRow {
        DownloadRow(fileID: row["file_id"], fileType: row["file_type"],
                    state: DownloadState(rawValue: row["state"]) ?? .failed, sizeBytes: row["size_bytes"], error: row["error"],
                    replacing: row["replacing"], copy: (row["copy_id"] as String?).flatMap(UUID.init(uuidString:)), paused: row["paused"],
                    pausedFraction: row["paused_fraction"])
    }

    /// Finished Downloads whose File was replaced on the server, which the
    /// catalog shows as a size other than the one they were queued at, or
    /// as Tracks that differ in order, size, or duration (`TrackList.key`).
    /// Tracks whose ids alone changed, as after their Book's folder was
    /// renamed, hold the same audio, so their Download stays.
    static func replacedDownloads(_ db: Database) throws -> [Int] {
        try Int.fetchAll(db, sql: """
            SELECT d.file_id FROM downloads d JOIN book_files f ON f.id = d.file_id
            WHERE d.state = 'done' AND (f.size_bytes != d.catalog_size OR f.track_key != d.catalog_tracks)
            ORDER BY d.file_id
            """)
    }

    /// The Books with a File on the device, which the Library shows as they
    /// are while the server can't be reached, and the rest dimmed.
    static func downloadedBookIDs(_ db: Database) throws -> Set<Int> {
        Set(try Int.fetchAll(db, sql: """
            SELECT DISTINCT f.book_id FROM downloads d JOIN book_files f ON f.id = d.file_id WHERE (d.state = 'done' OR d.replacing)
            """))
    }

    /// How many Downloads are on their way, for the Downloads tab's badge.
    static func downloadingCount(_ db: Database) throws -> Int {
        try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM downloads WHERE state = 'queued'") ?? 0
    }

    /// Downloads whose File isn't in the catalog copy anymore: deleted on
    /// the server, or in a Library the user lost. So is one whose File now
    /// requires something this version doesn't know (ADR 0037), which it
    /// can't open.
    static func orphanedDownloads(_ db: Database) throws -> [Int] {
        try Int.fetchAll(db, sql: """
            SELECT file_id FROM downloads WHERE file_id NOT IN (SELECT id FROM book_files WHERE \(FileRequirements.sql("")))
            """)
    }

    /// Of the `orphanedDownloads`, those whose File is still in the catalog
    /// copy but requires something this version doesn't know (ADR 0037), so
    /// the log can say they go for that rather than for leaving the library.
    static func unsupportedDownloads(_ db: Database) throws -> [Int] {
        try Int.fetchAll(db, sql: """
            SELECT file_id FROM downloads WHERE file_id IN (SELECT id FROM book_files WHERE NOT \(FileRequirements.sql(""))) ORDER BY file_id
            """)
    }

    /// Of the orphaned Downloads, those a server speaking an older protocol
    /// than `AppProtocol.tracks` leaves out of the catalog, as after it was
    /// rolled back: a Download of several Tracks, so the log can say they go
    /// for the protocol rather than for leaving the library. It still sends
    /// a File of one Track, an MP3 included.
    static func protocolHiddenDownloads(_ db: Database, speaks: Int) throws -> [Int] {
        guard speaks < AppProtocol.tracks else { return [] }
        return try Int.fetchAll(db, sql: """
            SELECT file_id FROM downloads WHERE file_id NOT IN (SELECT id FROM book_files) AND catalog_tracks != ''
                ORDER BY file_id
            """)
    }

    /// Every Download with its Book, the newest first, for the Downloads
    /// tab.
    static func storedDownloads(_ db: Database) throws -> [StoredDownload] {
        let rows = try Row.fetchAll(db, sql: """
            SELECT d.file_id, d.file_type, d.state, d.size_bytes, d.error, d.replacing, d.paused, d.paused_fraction, f.display_name, f.book_id, f.cover_version,
                f.size_bytes AS file_size,
                COALESCE((SELECT percentage FROM local_progress WHERE file_id = d.file_id),
                    (SELECT percentage FROM reading_positions WHERE file_id = d.file_id)) AS progress
            FROM downloads d JOIN book_files f ON f.id = d.file_id
            ORDER BY d.requested_at DESC, d.file_id
            """)
        guard !rows.isEmpty else { return [] }
        let bookIDs = Set(rows.map { $0["book_id"] as Int }).map(String.init).joined(separator: ",")
        let books = try summaries(db, rows: Row.fetchAll(db, sql: "\(summarySQL) WHERE b.id IN (\(bookIDs))"))
        let byID = Dictionary(books.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return rows.compactMap { row in
            guard let book = byID[row["book_id"]] else { return nil }
            let type: String = row["file_type"]
            let name: String = row["display_name"]
            return StoredDownload(fileID: row["file_id"], book: book, fileType: type,
                                  label: name.isEmpty ? FileTypes.label(type) : name,
                                  state: DownloadState(rawValue: row["state"]) ?? .failed, sizeBytes: row["size_bytes"],
                                  error: row["error"], coverVersion: row["cover_version"], progress: row["progress"],
                                  replacing: row["replacing"], fileSizeBytes: row["file_size"], paused: row["paused"],
                                  pausedFraction: row["paused_fraction"])
        }
    }

    /// Every File of a Series' Books, or a List's, that a Download can be
    /// made of, for downloading them all at once: supplements too, since
    /// they're usually small and go with their Book, each Book's main Files
    /// first.
    static func downloadableFiles(_ db: Database, seriesID: Int? = nil, listID: Int? = nil) throws -> [Int] {
        let books: String
        if let seriesID {
            books = "SELECT book_id FROM book_series WHERE series_id = \(seriesID)"
        } else if let listID {
            books = "SELECT book_id FROM list_books WHERE list_id = \(listID)"
        } else {
            return []
        }
        return try Int.fetchAll(db, sql: """
            SELECT id FROM book_files WHERE book_id IN (\(books)) AND \(openableFile(""))
            ORDER BY book_id, file_role = 'supplement', position
            """)
    }

    /// How many of fileIDs have no Download, or one that failed: what
    /// Download All would start.
    static func notDownloaded(_ db: Database, fileIDs: [Int]) throws -> Int {
        guard !fileIDs.isEmpty else { return 0 }
        let wanted = try Int.fetchOne(db, sql: """
            SELECT COUNT(*) FROM downloads WHERE file_id IN (\(fileIDs.map(String.init).joined(separator: ","))) AND state != 'failed'
            """) ?? 0
        return fileIDs.count - wanted
    }

    // MARK: - Writing

    /// Asks for Downloads of fileIDs, skipping Files of a type this version
    /// doesn't know, and ones already downloaded or on their way, paused
    /// ones included, so an automatic rule never starts one the user paused.
    /// A failed one is tried again from the start. Returns the Files newly
    /// queued.
    @discardableResult
    func queueDownloads(_ fileIDs: [Int], at: Date = Date()) throws -> [Int] {
        guard !fileIDs.isEmpty else { return [] }
        return try pool.write { try CatalogStore.queueDownloads($0, fileIDs, at: at) }
    }

    static func queueDownloads(_ db: Database, _ fileIDs: [Int], at: Date = Date()) throws -> [Int] {
        var queued: [Int] = []
        for (offset, fileID) in fileIDs.enumerated() {
            guard let row = try Row.fetchOne(db, sql: """
                SELECT file_type, size_bytes, track_key FROM book_files WHERE id = ? AND \(CatalogStore.openableFile(""))
                """, arguments: [fileID])
            else { continue }
            let existing = try String.fetchOne(db, sql: "SELECT state FROM downloads WHERE file_id = ?", arguments: [fileID])
            guard existing == nil || existing == DownloadState.failed.rawValue else { continue }
            // In the order asked for, so a Series downloads in order.
            try db.execute(sql: """
                INSERT INTO downloads (file_id, file_type, state, size_bytes, catalog_size, catalog_tracks, error, requested_at)
                VALUES (?, ?, 'queued', ?, ?, ?, NULL, ?)
                ON CONFLICT (file_id) DO UPDATE SET file_type = excluded.file_type, state = 'queued',
                    size_bytes = excluded.size_bytes, catalog_size = excluded.catalog_size, catalog_tracks = excluded.catalog_tracks,
                    error = NULL, paused = 0, paused_fraction = NULL, requested_at = excluded.requested_at
                """, arguments: [fileID, row["file_type"], row["size_bytes"], row["size_bytes"], row["track_key"],
                                 at.timeIntervalSince1970 + Double(offset) / 1000])
            queued.append(fileID)
        }
        return queued
    }

    /// Records a finished transfer as a new copy, and returns which copy it
    /// is. Nil when the Download was removed meanwhile, so its file isn't
    /// wanted. `DownloadCopies.publish` calls it as it puts the file there.
    static func markDownloaded(_ db: Database, fileID: Int, sizeBytes: Int) throws -> UUID? {
        let copy = UUID()
        try db.execute(sql: """
            UPDATE downloads SET state = 'done', size_bytes = ?, error = NULL, replacing = 0, paused = 0, paused_fraction = NULL, copy_id = ?
            WHERE file_id = ? AND state = 'queued'
            """, arguments: [sizeBytes, copy.uuidString, fileID])
        return db.changesCount > 0 ? copy : nil
    }

    func markDownloadFailed(fileID: Int, message: String) throws {
        try pool.write { db in
            try db.execute(sql: "UPDATE downloads SET state = 'failed', error = ?, paused = 0 WHERE file_id = ? AND state = 'queued'",
                           arguments: [message, fileID])
        }
    }

    /// Pauses the Downloads of fileIDs on their way and not paused already,
    /// and returns them. Each keeps what it has so far, and how far it got,
    /// from fractions, or as it was at its last pause when it isn't
    /// running, and the queue passes it over until `resumeDownloads`.
    @discardableResult
    func pauseDownloads(_ fileIDs: [Int], fractions: [Int: Double] = [:]) throws -> [Int] {
        try setPaused(fileIDs, true, fractions: fractions)
    }

    /// Resumes the paused Downloads of fileIDs, and returns them.
    @discardableResult
    func resumeDownloads(_ fileIDs: [Int]) throws -> [Int] {
        try setPaused(fileIDs, false)
    }

    private func setPaused(_ fileIDs: [Int], _ paused: Bool, fractions: [Int: Double] = [:]) throws -> [Int] {
        guard !fileIDs.isEmpty else { return [] }
        let ids = fileIDs.map(String.init).joined(separator: ",")
        return try pool.write { db in
            let changed = try Int.fetchAll(db, sql: """
                SELECT file_id FROM downloads WHERE file_id IN (\(ids)) AND state = 'queued' AND paused != ?
                ORDER BY requested_at, file_id
                """, arguments: [paused])
            guard !changed.isEmpty else { return [] }
            try db.execute(sql: "UPDATE downloads SET paused = ? WHERE file_id IN (\(changed.map(String.init).joined(separator: ",")))",
                           arguments: [paused])
            for fileID in changed {
                guard let fraction = fractions[fileID] else { continue }
                try db.execute(sql: "UPDATE downloads SET paused_fraction = ? WHERE file_id = ?", arguments: [fraction, fileID])
            }
            return changed
        }
    }

    /// Forgets how far fileID's Download had got, as its transfer starts
    /// over, so a pause before it gets anywhere doesn't show the old place.
    func forgetPausedFraction(fileID: Int) throws {
        try pool.write { db in
            try db.execute(sql: "UPDATE downloads SET paused_fraction = NULL WHERE file_id = ? AND paused_fraction IS NOT NULL",
                           arguments: [fileID])
        }
    }

    /// Finished Downloads whose files aren't on the device go back in the
    /// queue, as after restoring a backup, which leaves Downloads out.
    func requeueDownloads(_ fileIDs: [Int]) throws {
        guard !fileIDs.isEmpty else { return }
        try pool.write { try CatalogStore.requeueDownloads($0, fileIDs) }
    }

    static func requeueDownloads(_ db: Database, _ fileIDs: [Int]) throws {
        try db.execute(sql: """
            UPDATE downloads SET state = 'queued', error = NULL WHERE file_id IN (\(fileIDs.map(String.init).joined(separator: ",")))
            """)
    }

    /// Forgets the copy in a File's place: a finished Download goes with it,
    /// and one not finished, as a replacement queued or failed, stays as it
    /// is with no copy to use meanwhile.
    static func discardCopy(_ db: Database, fileID: Int, finished: Bool) throws {
        if finished {
            try db.execute(sql: "DELETE FROM downloads WHERE file_id = ?", arguments: [fileID])
        } else {
            try db.execute(sql: "UPDATE downloads SET copy_id = NULL, replacing = 0 WHERE file_id = ?", arguments: [fileID])
        }
    }

    /// Queues every replaced Download again at its File's new size and
    /// Tracks, and returns them. Each keeps its file until the new one arrives.
    func requeueReplaced() throws -> [Int] {
        try pool.write { db in
            let replaced = try CatalogStore.replacedDownloads(db)
            for fileID in replaced {
                try db.execute(sql: """
                    UPDATE downloads SET state = 'queued', error = NULL, replacing = 1,
                        size_bytes = (SELECT size_bytes FROM book_files WHERE id = downloads.file_id),
                        catalog_size = (SELECT size_bytes FROM book_files WHERE id = downloads.file_id),
                        catalog_tracks = (SELECT track_key FROM book_files WHERE id = downloads.file_id)
                    WHERE file_id = ?
                    """, arguments: [fileID])
            }
            return replaced
        }
    }

    /// The Downloads of Books finished since they were asked for, for Remove
    /// when finished: every File's, supplements included, whether the Book
    /// was read to its end or marked Read, here, on another Device, or on
    /// the web, and whatever day it was finished. Only a finish the feed has
    /// brought counts, after since, when the setting was turned on. A Book
    /// that isn't Read now, as one being read again, on To Read, or a
    /// Reference, keeps its Downloads, and so does one whose place still
    /// has to be sent, which may undo the finish, as going back from the end
    /// does.
    static func finishedDownloads(_ db: Database, since: Double) throws -> [(fileID: Int, bookID: Int)] {
        try Row.fetchAll(db, sql: """
            SELECT d.file_id, f.book_id FROM downloads d JOIN book_files f ON f.id = d.file_id
            WHERE EXISTS (SELECT 1 FROM synced_read_throughs s
                    WHERE s.book_id = f.book_id AND s.outcome = 'finished' AND s.finished_seen_at > MAX(d.requested_at, ?))
                AND \(statusExpression("f.book_id")) = 'read'
                AND NOT EXISTS (SELECT 1 FROM journal j JOIN book_files jf ON jf.id = j.file_id
                    WHERE jf.book_id = f.book_id AND j.type = 'reading_position' AND j.held_for IS NULL)
            ORDER BY d.file_id
            """, arguments: [since]).map { ($0["file_id"], $0["book_id"]) }
    }

    func deleteDownloads(_ fileIDs: [Int]) throws {
        guard !fileIDs.isEmpty else { return }
        try pool.write { db in
            try db.execute(sql: "DELETE FROM downloads WHERE file_id IN (\(fileIDs.map(String.init).joined(separator: ",")))")
        }
    }

    /// Deletes the Downloads of fileIDs still on their way, and returns
    /// them: one that arrived as it was stopped stays.
    @discardableResult
    func deleteQueuedDownloads(_ fileIDs: [Int]) throws -> [Int] {
        guard !fileIDs.isEmpty else { return [] }
        return try pool.write { db in
            let queued = try Int.fetchAll(db, sql: """
                SELECT file_id FROM downloads WHERE file_id IN (\(fileIDs.map(String.init).joined(separator: ","))) AND state = 'queued'
                """)
            if !queued.isEmpty {
                try db.execute(sql: "DELETE FROM downloads WHERE file_id IN (\(queued.map(String.init).joined(separator: ",")))")
            }
            return queued
        }
    }
}
