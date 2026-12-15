import Foundation
import GRDB

extension CatalogStore {
    /// App protocol 2's Files (ADR 0037): an audiobook File's Tracks, as
    /// JSON in play order, with their key (`TrackList.key`), and what each
    /// File requires an app to understand. A Download keeps the key its
    /// File had when it was queued, so a File whose Tracks change on the
    /// server downloads again (`replacedDownloads`).
    static func addTracks(_ db: Database) throws {
        try db.alter(table: "book_files") { t in
            t.add(column: "tracks", .text).notNull().defaults(to: "[]")
            t.add(column: "track_key", .text).notNull().defaults(to: "")
            t.add(column: "requires", .text).notNull().defaults(to: "[]")
        }
        try db.alter(table: "downloads") { t in
            t.add(column: "catalog_tracks", .text).notNull().defaults(to: "")
        }
    }

    static func tracksJSON(_ tracks: [AudioTrack]) -> String {
        (try? String(data: JSONEncoder().encode(tracks.sorted { $0.sortOrder < $1.sortOrder }), encoding: .utf8)) ?? "[]"
    }

    static func tracks(_ json: String?) -> [AudioTrack] {
        guard let data = json?.data(using: .utf8) else { return [] }
        return (try? JSONDecoder().decode([AudioTrack].self, from: data)) ?? []
    }

    /// A File's Tracks in play order, from a server speaking app protocol 2.
    /// Empty for any other File, and for every File from a server speaking
    /// protocol 1, whose audiobook is one Track at the File's own routes.
    static func fileTracks(_ db: Database, fileID: Int) throws -> [AudioTrack] {
        tracks(try String.fetchOne(db, sql: "SELECT tracks FROM book_files WHERE id = ?", arguments: [fileID]))
    }

    /// A SQL condition on a `book_files` row, aliased alias, that holds when
    /// this version can open its File: it knows the File Type, and
    /// everything the File requires (ADR 0037). A Download can be made of
    /// only these, and one of any other File is removed.
    static func openableFile(_ alias: String) -> String {
        let column = alias.isEmpty ? "file_type" : "\(alias).file_type"
        return "(\(column) IN (\(downloadableTypes)) AND \(FileRequirements.sql(alias)))"
    }
}

extension CatalogStore {
    /// Which protocol the catalog copy was fetched under. A protocol 1 feed
    /// leaves Files of several Tracks out of their Books (ADR 0037), so
    /// once the account speaks another protocol, the copy downloads again
    /// from the start, keeping the copy on screen until it's done. Downloads,
    /// places, and the journal stay as they are.
    static func addFeedProtocol(_ db: Database) throws {
        try db.alter(table: "sync_state") { t in
            t.add(column: "feed_protocol", .integer).notNull().defaults(to: AppProtocol.first)
        }
    }

    /// Notes that the feed is now asked for under appProtocol, and downloads
    /// the copy again from the start when it was fetched under another.
    /// Returns whether it starts over. A copy with nothing fetched yet has
    /// nothing to fetch again.
    @discardableResult
    func useFeedProtocol(_ appProtocol: Int) throws -> Bool {
        try pool.write { db in
            let was = try Int.fetchOne(db, sql: "SELECT feed_protocol FROM sync_state WHERE id = 1") ?? AppProtocol.first
            guard was != appProtocol else { return false }
            let state = try CatalogStore.syncState(db)
            if state.cursor > 0 {
                try CatalogStore.startOver(db)
            }
            try db.execute(sql: "UPDATE sync_state SET feed_protocol = ? WHERE id = 1", arguments: [appProtocol])
            return state.cursor > 0
        }
    }
}
