import GRDB

/// A CBZ the device downloads, or is downloading, with no list of its pages
/// for the copy the catalog has.
struct PageListWant: Equatable, Sendable {
    let fileID: Int
    let sizeBytes: Int
}

/// The pages of the CBZs the user downloads, fetched apart from the feed
/// from a server that lists them on their own (`page_lists`), so a sync
/// never has the server open every archive in a library of comics. The
/// reader opens a CBZ's copy by these names, in the server's order (ADR
/// 0025).
extension CatalogStore {
    static func createPageLists(_ db: Database) throws {
        try db.create(table: "page_lists") { t in
            t.primaryKey("file_id", .integer)
            // The File's size in the catalog when its list was fetched: one
            // replaced with another copy has another size, and needs its
            // list again.
            t.column("size_bytes", .integer).notNull()
            t.column("pages", .text).notNull()
        }
    }

    /// A File's pages, as `book_files` is read: its list fetched for the
    /// copy the catalog has, or the ones the feed sent.
    static let pagesColumn = """
        COALESCE((SELECT pl.pages FROM page_lists pl WHERE pl.file_id = book_files.id AND pl.size_bytes = book_files.size_bytes),
                 book_files.pages)
        """

    /// The CBZs downloaded or on their way with no list for the copy the
    /// catalog has.
    static func filesNeedingPageLists(_ db: Database) throws -> [PageListWant] {
        try Row.fetchAll(db, sql: """
            SELECT bf.id, bf.size_bytes FROM book_files bf JOIN downloads d ON d.file_id = bf.id
            WHERE bf.file_type = 'cbz' AND d.state != 'failed'
                AND NOT EXISTS (SELECT 1 FROM page_lists pl WHERE pl.file_id = bf.id AND pl.size_bytes = bf.size_bytes)
            ORDER BY bf.id
            """).map { PageListWant(fileID: $0["id"], sizeBytes: $0["size_bytes"]) }
    }

    /// Keeps a CBZ's pages fetched for the copy of sizeBytes, dropping the
    /// lists of Files gone from the catalog.
    func savePageList(fileID: Int, sizeBytes: Int, pages: [String]) throws {
        try pool.write { db in
            try db.execute(sql: "INSERT OR REPLACE INTO page_lists (file_id, size_bytes, pages) VALUES (?, ?, ?)",
                           arguments: [fileID, sizeBytes, CatalogStore.namesJSON(pages)])
            try db.execute(sql: "DELETE FROM page_lists WHERE file_id NOT IN (SELECT id FROM book_files)")
        }
    }
}
