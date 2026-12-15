import Foundation
import GRDB
import ShishoAPI

/// One of an audiobook File's Tracks (ADR 0035): one audio file on the
/// server, played in order with the others as one audiobook. A time in the
/// File counts from the start of its first Track. A server speaking app
/// protocol 1 sends none, and its audiobook File is one Track at the File's
/// own routes (ADR 0037).
struct AudioTrack: Codable, Hashable, Sendable {
    /// The server's id for the Track, which names its routes. It changes
    /// when a Scan finds the Track at a new path, even with the same audio,
    /// so nothing kept on the device is keyed by it (`TrackList`).
    let id: Int
    /// Its place in its File, from 1.
    let sortOrder: Int
    let duration: Double
    let sizeBytes: Int

    enum CodingKeys: String, CodingKey {
        case id
        case sortOrder = "sort_order"
        case duration
        case sizeBytes = "size_bytes"
    }

    init(id: Int, sortOrder: Int, duration: Double, sizeBytes: Int) {
        self.id = id
        self.sortOrder = sortOrder
        self.duration = duration
        self.sizeBytes = sizeBytes
    }

    init(_ track: Shishoapp.FeedTrack) {
        self.init(id: track.id, sortOrder: track.sortOrder, duration: track.durationSeconds, sizeBytes: track.sizeBytes)
    }
}

/// An audiobook File's Tracks on one timeline: where each starts in the
/// File, and which Track and how far into it a time in the File is. Each
/// Track lasts as long as the server says, so a time means the same place
/// here as on the web and in the server's Reading Positions, Bookmarks,
/// and chapters.
struct TrackTimeline: Equatable, Sendable {
    /// In play order.
    let tracks: [AudioTrack]
    /// Where each Track starts in the File, in seconds.
    let starts: [Double]
    /// The whole File's length.
    let duration: Double

    init(_ tracks: [AudioTrack]) {
        self.tracks = tracks.sorted { $0.sortOrder < $1.sortOrder }
        var starts: [Double] = []
        var at = 0.0
        for track in self.tracks {
            starts.append(at)
            at += max(0, track.duration)
        }
        self.starts = starts
        duration = at
    }

    /// The Track a time in the File falls in, and how far into it. A time
    /// on a boundary is the start of the later Track; one before the start
    /// is the first Track's start, and one past the end is the last Track's
    /// end. Nil for a File with no Tracks.
    func locate(_ seconds: Double) -> (index: Int, offset: Double)? {
        guard !tracks.isEmpty else { return nil }
        let time = min(max(0, seconds), duration)
        // The last Track that starts at or before the time, skipping any
        // empty ones there.
        var index = 0
        for (i, start) in starts.enumerated() where start <= time && (tracks[i].duration > 0 || i == tracks.count - 1) {
            index = i
        }
        return (index, min(time - starts[index], max(0, tracks[index].duration)))
    }

    /// The time in the File of offset seconds into the Track at index.
    func fileTime(track index: Int, offset: Double) -> Double {
        guard starts.indices.contains(index) else { return 0 }
        return starts[index] + min(max(0, offset), max(0, tracks[index].duration))
    }
}

/// What a multi-Track Download is checked against and named by: each
/// Track's order, size, and duration, never its id, which a Scan changes
/// when a Book's folder or a Track is renamed. A Download whose Tracks
/// still match is kept, whatever their ids became.
enum TrackList {
    /// The key of a File's Tracks: empty for a File of one Track or none,
    /// which downloads as one file at the File's own route, as it always
    /// has. Two Track lists with the same key hold the same audio.
    static func key(_ tracks: [AudioTrack]) -> String {
        let ordered = tracks.sorted { $0.sortOrder < $1.sortOrder }
        guard ordered.count > 1 else { return "" }
        return ordered.map(name).joined(separator: "|")
    }

    /// A Track's file name in its File's Download, without its extension:
    /// its order, size, and duration in milliseconds, so it sorts in play
    /// order and a Track that changed on the server doesn't match its old
    /// copy.
    static func name(_ track: AudioTrack) -> String {
        String(format: "%04d-%d-%d", track.sortOrder, track.sizeBytes, Int((track.duration * 1000).rounded()))
    }

    /// A Track's file name in its File's Download.
    static func fileName(_ track: AudioTrack, fileType: String) -> String {
        "\(name(track)).\(fileType)"
    }

    /// The Tracks a Download folder holds, read back from their names, in
    /// play order. Ids aren't kept, so each is 0.
    static func stored(in folder: URL) -> [(track: AudioTrack, url: URL)] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? []
        return names.compactMap { name -> (AudioTrack, URL)? in
            let parts = (name as NSString).deletingPathExtension.split(separator: "-")
            guard parts.count == 3, let order = Int(parts[0]), let size = Int(parts[1]), let ms = Int(parts[2]) else { return nil }
            return (AudioTrack(id: 0, sortOrder: order, duration: Double(ms) / 1000, sizeBytes: size), folder.appendingPathComponent(name))
        }.sorted { $0.0.sortOrder < $1.0.sortOrder }
    }
}

/// What a File's `requires` may name for this version to open it (ADR
/// 0037). A File that names anything else is shown as not supported, never
/// downloaded or played, and any Download of it is removed.
enum FileRequirements {
    /// None yet: app protocol 2's baseline covers Tracks.
    static let known: Set<String> = []

    static func supported(_ requires: [String]) -> Bool {
        requires.allSatisfy(known.contains)
    }

    /// A SQL condition on a `book_files` row, aliased alias, that holds
    /// when this version knows everything its File requires.
    static func sql(_ alias: String) -> String {
        let column = alias.isEmpty ? "requires" : "\(alias).requires"
        let allowed = known.isEmpty ? "" : " WHERE value NOT IN (\(known.sorted().map { "'\($0)'" }.joined(separator: ",")))"
        return "NOT EXISTS (SELECT 1 FROM json_each(\(column))\(allowed))"
    }
}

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
