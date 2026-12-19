import Foundation
import GRDB

/// A Book's Downloads taken together, for its page's Download button, its
/// cell's mark, and its press-and-hold menu. A whole Book downloads every
/// File of a type this version knows, its supplements too, since they're
/// usually small and go with it, as a Series' Download All does.
struct BookDownloads: Equatable, Sendable {
    struct File: Equatable, Sendable {
        let fileID: Int
        /// The File's size in the catalog, or the bytes on the device once
        /// it's downloaded.
        let sizeBytes: Int
        /// Nil without a Download.
        let state: DownloadState?
        let supplement: Bool
        /// Queued again because the server replaced it, with the old copy
        /// still on the device.
        var replacing = false
        /// Queued, and paused by the user.
        var paused = false
        /// How far it had got when paused (`DownloadRow.pausedFraction`).
        var pausedFraction: Double?
    }

    /// Where the Book's Downloads stand, as its Download button shows it.
    enum Phase: Equatable, Sendable {
        /// Nothing it could download.
        case unavailable
        /// Nothing downloaded or on its way: Download, with how many Files
        /// and how many bytes.
        case notDownloaded(files: Int, bytes: Int)
        /// Something on its way, with how far all of it has got from 0 to
        /// 1, or nil before anything is known, how many bytes that comes to
        /// (what's here and what's on its way, 0 when no size is known),
        /// and why it isn't moving, as when it waits for Wi-Fi, or nil while
        /// it may.
        case downloading(Double?, bytes: Int = 0, waiting: DownloadRules.Wait? = nil)
        /// Everything on its way is paused, with how far all of it has got,
        /// or nil before anything is known, and its bytes, as downloading's.
        case paused(Double?, bytes: Int = 0)
        /// Some downloaded and the rest not: Download the rest.
        case partlyDownloaded(files: Int, bytes: Int)
        /// Everything downloaded, with how many Files and bytes.
        case downloaded(files: Int, bytes: Int)
    }

    let bookID: Int
    var files: [File]

    static func empty(_ bookID: Int) -> BookDownloads { BookDownloads(bookID: bookID, files: []) }

    /// Something is on its way.
    var isDownloading: Bool { files.contains { $0.state == .queued } }

    /// A File is on the device, as `downloadedBookIDs` counts one: done, or
    /// queued again with its old copy still here.
    var hasDownloaded: Bool { files.contains { $0.state == .done || $0.replacing } }

    /// Files with no Download, or one that failed, supplements included:
    /// what Download starts.
    var missing: [File] { files.filter { $0.state == nil || $0.state == .failed } }

    /// What Stop Download stops: everything on its way except a replaced
    /// File's new copy, whose old one stays usable until it arrives.
    var cancellable: [Int] { files.filter { $0.state == .queued && !$0.replacing }.map(\.fileID) }

    /// What Pause Download pauses: everything on its way and not paused.
    var pausable: [Int] { files.filter { $0.state == .queued && !$0.paused }.map(\.fileID) }

    /// What Resume Download resumes: everything paused.
    var resumable: [Int] { files.filter { $0.state == .queued && $0.paused }.map(\.fileID) }

    /// Something is on its way and all of it is paused.
    var isPaused: Bool { isDownloading && !files.contains { $0.state == .queued && !$0.paused } }

    /// Every File with a Download of any kind, for removing them all.
    var removable: [Int] { files.filter { $0.state != nil }.map(\.fileID) }

    /// A Download item in a press-and-hold menu, for a Book or one of its
    /// Files.
    enum MenuItem: Hashable, Sendable {
        case download, pause, resume, cancel, remove
    }

    /// The Download items a press-and-hold menu offers, from a Book's or a
    /// File's entry in `CatalogStore.booksDownloads`, nil when nothing of it
    /// is on the device, in which case canDownload says whether it has
    /// anything this version can download. Pause while something is on its
    /// way and Resume while something is paused, as each File's menu does,
    /// then Cancel while it's on its way, otherwise Download while some is
    /// missing, and Remove once something is here. A replaced File's new
    /// copy alone on its way can't be cancelled, since that would leave it
    /// going, so it offers Remove.
    static func menu(_ downloads: BookDownloads?, canDownload: Bool) -> [MenuItem] {
        guard let downloads else { return canDownload ? [.download] : [] }
        var items: [MenuItem] = []
        if !downloads.pausable.isEmpty { items.append(.pause) }
        if !downloads.resumable.isEmpty { items.append(.resume) }
        if !downloads.cancellable.isEmpty {
            items.append(.cancel)
        } else if !downloads.missing.isEmpty {
            items.append(.download)
        }
        if downloads.hasDownloaded { items.append(.remove) }
        return items
    }

    /// Just one File's Download, for a resume card, which is about the File
    /// it opens rather than its whole Book. Nil when it isn't one this
    /// version can download.
    func only(fileID: Int) -> BookDownloads? {
        let file = files.filter { $0.fileID == fileID }
        return file.isEmpty ? nil : BookDownloads(bookID: bookID, files: file)
    }

    /// Where the Book's Downloads stand, given how far each has got and why
    /// queued Downloads wait (`DownloadManager.wait`).
    func phase(progress: [Int: Double], wait: DownloadRules.Wait? = nil) -> Phase {
        if isDownloading {
            let bytes = files.filter { $0.state == .queued || $0.state == .done }.reduce(0) { $0 + max(0, $1.sizeBytes) }
            // Paused by the user, it says so whatever the network.
            if isPaused { return .paused(fraction(progress: progress), bytes: bytes) }
            return .downloading(fraction(progress: progress), bytes: bytes, waiting: wait)
        }
        let missing = missing
        if missing.isEmpty {
            let onDevice = files.filter { $0.state == .done }
            return onDevice.isEmpty ? .unavailable : .downloaded(files: onDevice.count, bytes: onDevice.reduce(0) { $0 + $1.sizeBytes })
        }
        let bytes = missing.reduce(0) { $0 + $1.sizeBytes }
        return hasDownloaded ? .partlyDownloaded(files: missing.count, bytes: bytes) : .notDownloaded(files: missing.count, bytes: bytes)
    }

    /// How far the Book's Downloads have got, from 0 to 1, by bytes: the
    /// Files downloaded count whole, and each on its way by how far it has
    /// got, so a Book of several Files fills one ring as they arrive. Nil
    /// while nothing is known yet, as before the first transfer reports.
    func fraction(progress: [Int: Double]) -> Double? {
        let counted = files.filter { $0.state == .queued || $0.state == .done }
        guard !counted.isEmpty else { return nil }
        // Sizes can be missing from the catalog, so each File counts the
        // same when none is known.
        let bySize = counted.contains { $0.sizeBytes > 0 }
        var known = false
        var got = 0.0
        var total = 0.0
        for file in counted {
            let weight = bySize ? Double(max(0, file.sizeBytes)) : 1
            total += weight
            if file.state == .done {
                got += weight
                known = true
            } else if let fraction = progress[file.fileID] ?? (file.paused ? file.pausedFraction : nil) {
                got += weight * min(1, max(0, fraction))
                known = true
            }
        }
        guard known, total > 0 else { return nil }
        return min(1, got / total)
    }

    /// What a Book's cell says to VoiceOver about its Downloads, or nil
    /// with none.
    func words(progress: [Int: Double]) -> String? {
        if isDownloading {
            let fraction = fraction(progress: progress)
            if isPaused {
                return fraction.map { String(localized: "Paused, \(DownloadWords.percent($0))") } ?? String(localized: "Paused")
            }
            return fraction.map { String(localized: "Downloading, \(DownloadWords.percent($0))") } ?? String(localized: "Downloading")
        }
        return hasDownloaded ? String(localized: "Downloaded") : nil
    }
}

extension CatalogStore {
    /// The Files a Book's Downloads are about: its main Files a Download can
    /// be made of, and any other File of it with a Download.
    private static let bookDownloadsSQL = """
        SELECT f.book_id, f.id, COALESCE(d.size_bytes, f.size_bytes) AS size_bytes, f.file_role, d.state, d.replacing, d.paused,
            d.paused_fraction
        FROM book_files f LEFT JOIN downloads d ON d.file_id = f.id
        """

    private static var bookDownloadsFilter: String {
        "(d.file_id IS NOT NULL OR \(openableFile("f")))"
    }

    static func bookDownloads(_ db: Database, bookID: Int) throws -> BookDownloads {
        let rows = try Row.fetchAll(db, sql: """
            \(bookDownloadsSQL) WHERE f.book_id = ? AND \(bookDownloadsFilter) ORDER BY f.position
            """, arguments: [bookID])
        return BookDownloads(bookID: bookID, files: rows.map(bookDownloadFile))
    }

    /// Every Book with a Download of any of its Files, by Book, for a grid's
    /// marks and menus: one read for the whole grid, rather than one per
    /// cell. A Book missing from it has nothing downloaded or on its way.
    static func booksDownloads(_ db: Database) throws -> [Int: BookDownloads] {
        let rows = try Row.fetchAll(db, sql: """
            \(bookDownloadsSQL)
            WHERE f.book_id IN (SELECT b.book_id FROM downloads x JOIN book_files b ON b.id = x.file_id) AND \(bookDownloadsFilter)
            ORDER BY f.book_id, f.position
            """)
        var books: [Int: BookDownloads] = [:]
        for row in rows {
            let bookID: Int = row["book_id"]
            books[bookID, default: .empty(bookID)].files.append(bookDownloadFile(row))
        }
        return books
    }

    private static func bookDownloadFile(_ row: Row) -> BookDownloads.File {
        BookDownloads.File(fileID: row["id"], sizeBytes: row["size_bytes"],
                           state: (row["state"] as String?).map { DownloadState(rawValue: $0) ?? .failed },
                           supplement: (row["file_role"] as String) == "supplement",
                           replacing: (row["replacing"] as Bool?) ?? false, paused: (row["paused"] as Bool?) ?? false,
                           pausedFraction: row["paused_fraction"])
    }
}
