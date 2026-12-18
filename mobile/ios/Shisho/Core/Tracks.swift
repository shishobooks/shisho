import Foundation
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
    /// Where it sits in its Book folder, which the File's page lists: its
    /// file name, after its disc folder when it's in one.
    let relativePath: String
    /// Its own title tag, nil when it has none.
    let title: String?

    enum CodingKeys: String, CodingKey {
        case id
        case sortOrder = "sort_order"
        case duration
        case sizeBytes = "size_bytes"
        case relativePath = "relative_path"
        case title
    }

    init(id: Int, sortOrder: Int, duration: Double, sizeBytes: Int, relativePath: String = "", title: String? = nil) {
        self.id = id
        self.sortOrder = sortOrder
        self.duration = duration
        self.sizeBytes = sizeBytes
        self.relativePath = relativePath
        self.title = title
    }

    init(_ track: Shishoapp.FeedTrack) {
        self.init(id: track.id, sortOrder: track.sortOrder, duration: track.durationSeconds, sizeBytes: track.sizeBytes,
                  relativePath: track.relativePath, title: track.title)
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(id: try c.decode(Int.self, forKey: .id), sortOrder: try c.decode(Int.self, forKey: .sortOrder),
                  duration: try c.decode(Double.self, forKey: .duration), sizeBytes: try c.decode(Int.self, forKey: .sizeBytes),
                  // A catalog kept before the feed sent them has neither.
                  relativePath: try c.decodeIfPresent(String.self, forKey: .relativePath) ?? "",
                  title: try c.decodeIfPresent(String.self, forKey: .title))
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
        let order = String(track.sortOrder)
        let padded = String(repeating: "0", count: max(0, 4 - order.count)) + order
        return "\(padded)-\(track.sizeBytes)-\(Int((track.duration * 1000).rounded()))"
    }

    /// The Track a name stands for, with id 0; nil for anything else.
    static func parse(_ name: String) -> AudioTrack? {
        let parts = name.split(separator: "-")
        guard parts.count == 3, let order = Int(parts[0]), let size = Int(parts[1]), let ms = Int(parts[2]) else { return nil }
        return AudioTrack(id: 0, sortOrder: order, duration: Double(ms) / 1000, sizeBytes: size)
    }

    /// Which Track, counted from 0, a time in the File falls in, as the
    /// web's `locateTime`. Chapters are stored in whole milliseconds, so a
    /// time within one of a Track's start is in that Track.
    static func index(at seconds: Double, in tracks: [AudioTrack]) -> Int {
        let ordered = tracks.sorted { $0.sortOrder < $1.sortOrder }
        var end = 0.0
        for (index, track) in ordered.enumerated().dropLast() {
            end += track.duration
            if seconds < end - 0.001 { return index }
        }
        return max(0, ordered.count - 1)
    }

    /// What a stream of the Tracks is built from: their ids, which name
    /// their routes, and their order, sizes and lengths. A Track's path and
    /// title tag aren't part of it, so a rename leaves a stream as it is.
    static func stream(_ tracks: [AudioTrack]) -> String {
        tracks.sorted { $0.sortOrder < $1.sortOrder }
            .map { "\($0.id):\($0.sortOrder):\($0.sizeBytes):\($0.duration)" }.joined(separator: "|")
    }

    /// The folder a File is in, as the web's On disk section names it. A
    /// File of several Tracks is in its Book folder, above any disc folder:
    /// its path is its first Track's, which sits at that Track's relative
    /// path. A File of one is where its file is, which its File row names.
    static func folder(filepath: String, tracks: [AudioTrack]) -> String {
        let ordered = tracks.sorted { $0.sortOrder < $1.sortOrder }
        var folder = (filepath as NSString).deletingLastPathComponent
        if ordered.count > 1, let first = ordered.first, !first.relativePath.isEmpty, filepath.hasSuffix("/" + first.relativePath) {
            folder = String(filepath.dropLast(first.relativePath.count + 1))
        }
        return folder.isEmpty ? "/" : folder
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
            parse((name as NSString).deletingPathExtension).map { ($0, folder.appendingPathComponent(name)) }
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
