import Foundation
import GRDB
import ShishoAPI

/// A Series, Person, Genre, Tag, or Publisher as a browsing list shows it.
struct ResourceSummary: Identifiable, Hashable, Sendable {
    let id: Int
    let name: String
    /// A Tag's namespace in its Library (`TagNamespaces`), or nil.
    var namespace: String?
    /// The name to show: a namespaced Tag's without its prefix.
    var shownName: String { shownNameOverride ?? name }
    var shownNameOverride: String?
    /// How many of the device's Books name it.
    let bookCount: Int
    /// The line under the name, as the web app's lists show it: a Person's
    /// sort name, and other names it's found by.
    var detail = ""
    /// A Publisher's parent, which its line names first where the screen
    /// isn't the parent's own page.
    var parentName: String?
    /// A Person's Books they wrote, and Files they narrated.
    var authoredCount = 0
    var narratedCount = 0
    /// Every Publisher under a Publisher, at any depth.
    var subPublisherCount = 0
    /// A Publisher's Files and its sub-publishers', which the web counts
    /// rather than Books, since a publisher belongs to a File, and how many
    /// of those are its sub-publishers'.
    var fileCount = 0
    var subPublisherFileCount = 0
    /// Its first Books, for the covers its row shows.
    var previews: [BookSummary] = []
}

/// Which kind of resource a browsing screen lists.
enum ResourceKind: String, CaseIterable, Hashable, Sendable {
    case series, person, genre, tag, publisher

    /// The device's table of this kind, and its join to Books.
    fileprivate var table: String {
        switch self {
        case .series: "series"
        case .person: "persons"
        case .genre: "genres"
        case .tag: "tags"
        case .publisher: "publishers"
        }
    }

    /// The kind's search index, made as the server's, and its id column.
    fileprivate var searchIndex: (table: String, id: String) {
        switch self {
        case .series: ("series_fts", "series_id")
        case .person: ("persons_fts", "person_id")
        case .genre: ("genres_fts", "genre_id")
        case .tag: ("tags_fts", "tag_id")
        case .publisher: ("publishers_fts", "publisher_id")
        }
    }
}

/// A resource another one's page links to by name.
struct ResourceLink: Hashable, Sendable {
    let id: Int
    let name: String
}

/// A Series, Person, Genre, Tag, or Publisher's own page.
struct ResourceDetail: Hashable, Sendable {
    let kind: ResourceKind
    let id: Int
    let name: String
    let description: String?
    let aliases: [String]
    /// A Person's narrated Files, which the web counts rather than Books.
    var narratedFiles = 0
    /// A Tag's namespace in its Library (`TagNamespaces`), or nil.
    var namespace: String?
    /// The name to show: a namespaced Tag's without its prefix.
    var shownName: String { shownNameOverride ?? name }
    var shownNameOverride: String?
    /// A Publisher's parents, from the top of its tree down to its own.
    var ancestors: [ResourceLink] = []
    /// A Publisher's own children, by name, as the web's page lists them:
    /// each one, even one no File names, so every sub-publisher it counts
    /// can be reached.
    var children: [ResourceSummary] = []
    /// A Publisher's Files with its sub-publishers', and how many of those
    /// are its sub-publishers', as the web's page badges them.
    var fileCount = 0
    var subPublisherFileCount = 0
}

/// A File in a resource's list of Files, as the web's lists them: a
/// Publisher's page lists its Files rather than Books.
struct ResourceFile: Identifiable, Hashable, Sendable {
    let id: Int
    /// The Book it's in, for its cover and the line under its name.
    let book: BookSummary
    let fileType: String
    let displayName: String
    let coverVersion: String
    var durationSeconds: Double?
    var pageCount: Int?
    var wordCount: Int?
}

/// A List as the Lists tab shows it.
struct ListSummary: Identifiable, Hashable, Sendable {
    let id: Int
    /// The id this installation made it under, for one made here.
    var localID: String?
    let name: String
    let description: String?
    /// "owner", or what the List Share allows.
    let permission: String
    let ownerName: String
    let bookCount: Int
    /// Who it's shared with, for its owner and managers.
    var shares: [ListShare] = []
}

/// Someone a List is shared with.
struct ListShare: Hashable, Codable, Sendable {
    let userID: Int
    let username: String
    let permission: String
}

/// The user's own standing with a Book: their Reading Status and Rating.
struct BookStanding: Hashable, Sendable {
    /// The server's name for the Reading Status, or nil for none.
    let status: String?
    /// Quarter stars, 1 to 20, or nil when unrated.
    let rating: Int?
}

/// What a search found on the device.
struct SearchResults: Hashable, Sendable {
    var books: [BookSummary] = []
    var series: [ResourceSummary] = []
    var persons: [ResourceSummary] = []
    var genres: [ResourceSummary] = []
    var tags: [ResourceSummary] = []
    var publishers: [ResourceSummary] = []

    var isEmpty: Bool {
        books.isEmpty && series.isEmpty && persons.isEmpty && genres.isEmpty && tags.isEmpty && publishers.isEmpty
    }
}

/// What applying feed entries touched, so the search index follows.
struct Touched {
    var books = Set<Int>()
    var series = Set<Int>()
    var persons = Set<Int>()
    var genres = Set<Int>()
    var tags = Set<Int>()
    var publishers = Set<Int>()
    /// What of the user's reading record changed, so what screens read of
    /// it is rebuilt.
    var reading = LayerScope()
}

extension CatalogStore {
    // MARK: - Schema

    /// What the sync keeps since the first release: the Library the user
    /// opens on, as each feed page says, which a new account opens on too
    /// and whose saved sort All Libraries takes; whether the download from
    /// the start under way is the account's first copy, and whether one
    /// finished that the Library tab hasn't opened for yet
    /// (`takeFirstCopyFinished`); and whether the feed was asked to leave
    /// CBZs' pages out (`feedPagesLeftOut`).
    static func extendSyncState(_ db: Database) throws {
        try db.alter(table: "sync_state") { t in
            t.add(column: "default_library_id", .integer)
            t.add(column: "first_copy", .boolean).notNull().defaults(to: false)
            t.add(column: "first_copy_finished", .boolean).notNull().defaults(to: false)
            t.add(column: "pages_left_out", .boolean).notNull().defaults(to: false)
        }
        // A first copy still downloading from before, the account's first
        // generation, goes on as one.
        try db.execute(sql: "UPDATE sync_state SET first_copy = 1 WHERE starting_over = 1 AND generation <= 1")
    }

    /// The user's default Library, when the copy has it.
    static func defaultLibrary(_ db: Database) throws -> Int? {
        try Int.fetchOne(db, sql: """
            SELECT l.id FROM sync_state s JOIN libraries l ON l.id = s.default_library_id WHERE s.id = 1
            """)
    }

    /// The catalog as the feed sends it: where the sync is, Libraries,
    /// Books and their Files, chapters, and people, Series, Persons, Genres,
    /// Tags, and Publishers, the server's place in each File, what the user
    /// can access, and the search index.
    static func createCatalog(_ db: Database) throws {
        try db.create(table: "sync_state") { t in
            t.primaryKey("id", .integer).check { $0 == 1 }
            t.column("cursor", .integer).notNull().defaults(to: 0)
            t.column("generation", .integer).notNull().defaults(to: 0)
            t.column("starting_over", .boolean).notNull().defaults(to: false)
            t.column("feed_version", .integer).notNull().defaults(to: 0)
            t.column("last_synced_at", .datetime)
            t.column("expired_through", .integer).notNull().defaults(to: 0)
            // False until a download from the start records what the user
            // could access when it began; access changes after are answered
            // from then.
            t.column("access_known", .boolean).notNull().defaults(to: false)
        }
        try db.execute(sql: "INSERT INTO sync_state (id) VALUES (1)")
        try db.create(table: "libraries") { t in
            t.primaryKey("id", .integer)
            t.column("name", .text).notNull()
            t.column("cover_aspect_ratio", .text).notNull()
            t.column("sort_spec", .text).notNull().defaults(to: "")
            // The tag name prefixes it groups tags by, as JSON.
            t.column("tag_namespaces", .text).notNull().defaults(to: "[]")
            t.column("generation", .integer).notNull()
        }
        try db.create(table: "books") { t in
            t.primaryKey("id", .integer)
            t.column("library_id", .integer).notNull().indexed()
            t.column("title", .text).notNull()
            t.column("subtitle", .text)
            t.column("sort_title", .text).notNull()
            t.column("authors", .text).notNull()
            t.column("description", .text)
            // Where the server keeps the Book, which search finds it by.
            t.column("filepath", .text).notNull().defaults(to: "")
            t.column("cover_version", .text).notNull()
            t.column("created_at", .double).notNull()
            t.column("generation", .integer).notNull()
        }
        try db.create(index: "books_by_date_added", on: "books", columns: ["created_at", "id"])
        try db.create(table: "book_authors") { t in
            t.column("book_id", .integer).notNull().references("books", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("person_id", .integer).notNull()
            t.column("name", .text).notNull()
            t.column("sort_name", .text).notNull()
            t.column("role", .text)
            t.primaryKey(["book_id", "position"])
        }
        try db.create(index: "book_authors_by_person", on: "book_authors", columns: ["person_id"])
        try db.create(table: "book_series") { t in
            t.column("book_id", .integer).notNull().references("books", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("series_id", .integer).notNull()
            t.column("name", .text).notNull()
            t.column("sort_name", .text).notNull()
            t.column("number", .double)
            t.column("number_end", .double)
            t.column("unit", .text)
            t.primaryKey(["book_id", "position"])
        }
        try db.create(index: "book_series_by_series", on: "book_series", columns: ["series_id"])
        try db.create(table: "book_files") { t in
            t.primaryKey("id", .integer)
            t.column("book_id", .integer).notNull().references("books", onDelete: .cascade).indexed()
            t.column("position", .integer).notNull()
            t.column("file_type", .text).notNull()
            t.column("file_role", .text).notNull()
            t.column("size_bytes", .integer).notNull()
            t.column("display_name", .text).notNull()
            // Each File's own cover and narrators, which can differ from
            // its Book's other Files.
            t.column("cover_version", .text).notNull().defaults(to: "")
            t.column("narrators", .text).notNull().defaults(to: "[]")
            t.column("release_date", .double)
            t.column("page_count", .integer)
            // A reflowable ebook's, shown beside its pages.
            t.column("word_count", .integer)
            t.column("duration_seconds", .double)
            t.column("publisher_id", .integer)
            t.column("publisher", .text)
            // JSON arrays: [{"type","value"}], and a CBZ's page names.
            t.column("identifiers", .text).notNull().defaults(to: "[]")
            t.column("pages", .text).notNull().defaults(to: "[]")
            // What the File's page shows, as the web's does.
            t.column("codec", .text)
            t.column("bitrate", .integer)
            t.column("language", .text)
            t.column("abridged", .boolean)
            t.column("url", .text)
            t.column("reading_direction", .text)
            t.column("filepath", .text).notNull().defaults(to: "")
            t.column("file_modified_at", .double)
            t.column("created_at", .double)
        }
        try db.create(table: "book_file_chapters") { t in
            t.column("file_id", .integer).notNull().references("book_files", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("chapter_id", .integer).notNull()
            t.column("parent_id", .integer)
            t.column("title", .text).notNull()
            t.column("start_ms", .integer)
            t.column("start_page", .integer)
            t.column("href", .text)
            t.primaryKey(["file_id", "position"])
        }
        for (table, column) in [("book_genres", "genre_id"), ("book_tags", "tag_id")] {
            try db.create(table: table) { t in
                t.column("book_id", .integer).notNull().references("books", onDelete: .cascade)
                t.column("position", .integer).notNull()
                t.column(column, .integer).notNull().indexed()
                t.column("name", .text).notNull()
                t.primaryKey(["book_id", "position"])
            }
        }
        // Each File's narrators by Person, for a Person's page and search.
        try db.create(table: "book_narrators") { t in
            t.column("file_id", .integer).notNull().references("book_files", onDelete: .cascade)
            t.column("position", .integer).notNull()
            t.column("book_id", .integer).notNull().indexed()
            t.column("person_id", .integer).notNull().indexed()
            t.column("name", .text).notNull()
            t.primaryKey(["file_id", "position"])
        }
        for table in ["series", "persons", "genres", "tags", "publishers"] {
            try db.create(table: table) { t in
                t.primaryKey("id", .integer)
                t.column("library_id", .integer).notNull().indexed()
                t.column("name", .text).notNull()
                t.column("sort_name", .text).notNull()
                t.column("description", .text)
                t.column("parent_id", .integer)
                t.column("aliases", .text).notNull().defaults(to: "[]")
                t.column("generation", .integer).notNull()
            }
        }
        // The server's place in each File, with the name of the Device it
        // came from, so an offer can say where it's from.
        try db.create(table: "reading_positions") { t in
            t.primaryKey("file_id", .integer)
            t.column("cfi", .text)
            t.column("page", .integer)
            t.column("seconds", .double)
            t.column("percentage", .double).notNull()
            t.column("occurred_at", .double).notNull()
            t.column("source", .text).notNull()
            t.column("device_id", .text)
            t.column("device_name", .text)
            t.column("generation", .integer).notNull()
        }
        // What the user can access, and how far a Library or List gained
        // since has been fetched whole (ADR 0023).
        try db.create(table: "library_access") { t in
            t.primaryKey("library_id", .integer)
            t.column("cursor", .integer).notNull().defaults(to: 0)
            t.column("complete", .boolean).notNull()
        }
        try db.create(table: "list_access") { t in
            t.primaryKey("list_id", .integer)
            t.column("complete", .boolean).notNull()
        }
        // The search index, made as the server makes its own (the same
        // columns in the same order, unicode61, with prefix indexes), so a
        // search finds what the web finds, in the same ranking. Rows are
        // keyed by rowid equal to the record's id.
        let fts = [
            ("books_fts", "book_id UNINDEXED, library_id UNINDEXED, title, filepath, subtitle, authors, filenames, narrators, series_names"),
            ("series_fts", "series_id UNINDEXED, library_id UNINDEXED, name, description, book_titles, book_authors"),
            ("persons_fts", "person_id UNINDEXED, library_id UNINDEXED, name, sort_name"),
            ("genres_fts", "genre_id UNINDEXED, library_id UNINDEXED, name"),
            ("tags_fts", "tag_id UNINDEXED, library_id UNINDEXED, name"),
        ]
        for (table, columns) in fts {
            try createSearchIndex(table, columns: columns, in: db)
        }
    }

    /// One search index, made as the server makes its own.
    private static func createSearchIndex(_ table: String, columns: String, in db: Database) throws {
        try db.execute(sql: "CREATE VIRTUAL TABLE \(table) USING fts5(\(columns), tokenize='unicode61', prefix='2,3')")
    }

    /// The Publishers' search index, as the server's publishers_fts, which
    /// the first release left out: made, and filled from the Publishers the
    /// device already has, so Search finds them without a download from the
    /// start.
    static func createPublisherSearch(_ db: Database) throws {
        // The Publishers list counts each one's Files and walks its tree, so
        // without these a large library's list takes seconds.
        try db.create(index: "book_files_by_publisher", on: "book_files", columns: ["publisher_id"])
        try db.create(index: "publishers_by_parent", on: "publishers", columns: ["parent_id"])
        try createSearchIndex("publishers_fts", columns: "publisher_id UNINDEXED, library_id UNINDEXED, name", in: db)
        try reindex(Touched(publishers: Set(Int.fetchAll(db, sql: "SELECT id FROM publishers"))), in: db)
    }

    // MARK: - Applying

    /// Applies one entry of the kinds this file adds; others are skipped.
    static func applyCatalogEntry(_ entry: Shishoapp.FeedEntry, generation: Int, touched: inout Touched, in db: Database) throws {
        switch entry.kind {
        case .series:
            try applyResource("series", entry: entry, generation: generation, in: db,
                              values: entry.series.map { [$0.id, $0.libraryId, $0.name, $0.sortName, $0.description, nil, namesJSON($0.aliases)] })
            touched.series.insert(entry.id)
            // A Series' Books carry its aliases in their search row.
            try touched.books.formUnion(Int.fetchAll(db, sql: "SELECT book_id FROM book_series WHERE series_id = ?", arguments: [entry.id]))
        case .person:
            try applyResource("persons", entry: entry, generation: generation, in: db,
                              values: entry.person.map { [$0.id, $0.libraryId, $0.name, $0.sortName, nil, nil, namesJSON($0.aliases)] })
            touched.persons.insert(entry.id)
            try touched.books.formUnion(Int.fetchAll(db, sql: """
                SELECT book_id FROM book_authors WHERE person_id = ? UNION SELECT book_id FROM book_narrators WHERE person_id = ?
                """, arguments: [entry.id, entry.id]))
        case .genre:
            try applyResource("genres", entry: entry, generation: generation, in: db,
                              values: entry.genre.map { [$0.id, $0.libraryId, $0.name, $0.name, nil, nil, namesJSON($0.aliases)] })
            touched.genres.insert(entry.id)
        case .tag:
            try applyResource("tags", entry: entry, generation: generation, in: db,
                              values: entry.tag.map { [$0.id, $0.libraryId, $0.name, $0.name, nil, nil, namesJSON($0.aliases)] })
            touched.tags.insert(entry.id)
        case .publisher:
            try applyResource("publishers", entry: entry, generation: generation, in: db,
                              values: entry.publisher.map { [$0.id, $0.libraryId, $0.name, $0.name, nil, $0.parentId, namesJSON($0.aliases)] })
            touched.publishers.insert(entry.id)
        case .bookLeft:
            // The Book moved out of this Library; one that has since arrived
            // in another Library stays.
            touched.books.insert(entry.id)
            try touched.series.formUnion(Int.fetchAll(db, sql: """
                SELECT series_id FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE b.id = ? AND b.library_id = ?
                """, arguments: [entry.id, entry.libraryId]))
            try db.execute(sql: "DELETE FROM books WHERE id = ? AND library_id = ?", arguments: [entry.id, entry.libraryId])
        case .userBook:
            touched.reading.books.insert(entry.id)
            try confirmApplied(book: entry.id, types: userBookTypes, in: db)
            if entry.deleted {
                try db.execute(sql: "DELETE FROM synced_user_books WHERE book_id = ?", arguments: [entry.id])
            } else if let record = entry.userBook {
                try db.execute(sql: """
                    INSERT INTO synced_user_books (book_id, rating, to_read_position, reference, page_flow, generation)
                    VALUES (?, ?, ?, ?, ?, ?)
                    ON CONFLICT (book_id) DO UPDATE SET rating = excluded.rating, to_read_position = excluded.to_read_position,
                        reference = excluded.reference, page_flow = excluded.page_flow, generation = excluded.generation
                    """, arguments: [record.bookId, record.rating, record.toReadPosition, record.reference,
                                     record.pageFlow.flatMap { PageFlow(rawValue: $0.rawValue) }?.rawValue, generation])
                // The server's answer to a flow chosen here has arrived.
                try db.execute(sql: "DELETE FROM chosen_page_flows WHERE book_id = ? AND accepted", arguments: [record.bookId])
            }
        case .list:
            touched.reading.lists.insert(entry.id)
            if let localID = entry.list?.localId {
                touched.reading.localLists.insert(localID)
            }
            try confirmApplied(list: entry.id, localID: entry.list?.localId, in: db)
            if entry.deleted {
                try dropList(entry.id, in: db)
            } else if let list = entry.list {
                try upsert(list, generation: generation, in: db)
            }
        default:
            return
        }
    }

    /// Upserts or deletes one resource row; values are id, library_id, name,
    /// sort_name, description, parent_id, aliases.
    private static func applyResource(_ table: String, entry: Shishoapp.FeedEntry, generation: Int, in db: Database,
                                      values: [(any DatabaseValueConvertible)?]?) throws {
        if entry.deleted {
            try db.execute(sql: "DELETE FROM \(table) WHERE id = ?", arguments: [entry.id])
            return
        }
        guard let values else { return }
        try db.execute(sql: """
            INSERT INTO \(table) (id, library_id, name, sort_name, description, parent_id, aliases, generation)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT (id) DO UPDATE SET library_id = excluded.library_id, name = excluded.name, sort_name = excluded.sort_name,
                description = excluded.description, parent_id = excluded.parent_id, aliases = excluded.aliases,
                generation = excluded.generation
            """, arguments: StatementArguments(values + [generation]))
    }

    private static func upsert(_ list: Shishoapp.FeedList, generation: Int, in db: Database) throws {
        let shares = list.shares.map { ListShare(userID: $0.user.id, username: $0.user.username, permission: $0.permission.rawValue) }
        let sharesJSON = (try? String(data: JSONEncoder().encode(shares), encoding: .utf8)) ?? "[]"
        try db.execute(sql: """
            INSERT INTO synced_lists (id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission,
                shares, generation)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            ON CONFLICT (id) DO UPDATE SET local_id = excluded.local_id, name = excluded.name, description = excluded.description,
                is_ordered = excluded.is_ordered, default_sort = excluded.default_sort, owner_id = excluded.owner_id,
                owner_name = excluded.owner_name, permission = excluded.permission, shares = excluded.shares,
                generation = excluded.generation
            """, arguments: [list.id, list.localId, list.name, list.description, list.isOrdered, list.defaultSort.rawValue, list.owner.id,
                             list.owner.username, list.permission.rawValue, sharesJSON, generation])
        // Only the Books that changed, as a long List brought again for one
        // Book added or moved would otherwise rewrite every row.
        let books = list.books.map { ReadingRecord.ListBook(bookID: $0.bookId, sortOrder: $0.sortOrder, addedAt: timestamp($0.addedAt) ?? 0) }
        let have = try listBookRows(db, table: "synced_list_books", lists: [list.id])[list.id] ?? [:]
        try writeListBooks(books, list: list.id, table: "synced_list_books", have: have, in: db)
    }

    /// The Book's parts this file adds: its description is set with the
    /// Book, and here are its genres, tags, narrators, and Files' details.
    static func upsertCatalogParts(_ book: Shishoapp.FeedBook, in db: Database) throws {
        for table in ["book_genres", "book_tags"] {
            try db.execute(sql: "DELETE FROM \(table) WHERE book_id = ?", arguments: [book.id])
        }
        for (position, genre) in book.genres.enumerated() {
            try db.execute(sql: "INSERT INTO book_genres (book_id, position, genre_id, name) VALUES (?, ?, ?, ?)",
                           arguments: [book.id, position, genre.genreId, genre.name])
        }
        for (position, tag) in book.tags.enumerated() {
            try db.execute(sql: "INSERT INTO book_tags (book_id, position, tag_id, name) VALUES (?, ?, ?, ?)",
                           arguments: [book.id, position, tag.tagId, tag.name])
        }
        for file in book.files {
            let identifiers = file.identifiers.map { ["type": $0.type, "value": $0.value] }
            let identifiersJSON = (try? String(data: JSONEncoder().encode(identifiers), encoding: .utf8)) ?? "[]"
            try db.execute(sql: """
                UPDATE book_files SET publisher_id = ?, publisher = ?, identifiers = ?, pages = ?, codec = ?, bitrate = ?,
                    language = ?, abridged = ?, url = ?, reading_direction = ?, filepath = ?, file_modified_at = ?, created_at = ?
                WHERE id = ?
                """, arguments: [file.publisher?.publisherId, file.publisher?.name, identifiersJSON, namesJSON(file.pages),
                                 file.audiobookCodec, file.audiobookBitrateBps, file.language, file.abridged, file.url,
                                 file.readingDirection?.rawValue, file.filepath, file.fileModifiedAt.flatMap(timestamp),
                                 timestamp(file.createdAt), file.id])
            try db.execute(sql: "DELETE FROM book_narrators WHERE file_id = ?", arguments: [file.id])
            for (position, narrator) in file.narrators.enumerated() {
                try db.execute(sql: "INSERT INTO book_narrators (file_id, position, book_id, person_id, name) VALUES (?, ?, ?, ?, ?)",
                               arguments: [file.id, position, book.id, narrator.personId, narrator.name])
            }
        }
    }

    /// Drops the rows a finished download from the start didn't send.
    static func dropOlderCatalog(before generation: Int, in db: Database) throws {
        for table in ["series", "persons", "genres", "tags", "publishers", "synced_lists", "synced_user_books"] {
            try db.execute(sql: "DELETE FROM \(table) WHERE generation < ?", arguments: [generation])
        }
    }

    // MARK: - Search index

    /// Rewrites the search rows of what entries touched, as the server's
    /// own index holds them (`pkg/search/service.go`): a Book's path, every
    /// one of its Files' paths, and its authors, narrators, and Series with
    /// their aliases; a Series' name with its aliases, its Books' titles and
    /// authors; a Person's name with aliases.
    static func reindex(_ touched: Touched, in db: Database) throws {
        var touched = touched
        if !touched.books.isEmpty {
            // A Book's title and authors are in its Series' rows.
            let books = touched.books.map(String.init).joined(separator: ",")
            try touched.series.formUnion(Int.fetchAll(db, sql: "SELECT series_id FROM book_series WHERE book_id IN (\(books))"))
        }
        try rewrite("books_fts", "rowid, book_id, library_id, title, filepath, subtitle, authors, filenames, narrators, series_names",
                    ids: touched.books, in: db, select: """
            SELECT b.id, b.id, b.library_id, b.title, b.filepath, COALESCE(b.subtitle, ''),
                COALESCE((SELECT GROUP_CONCAT(name, ' ') FROM (
                    SELECT DISTINCT a.name FROM book_authors a WHERE a.book_id = b.id
                    UNION SELECT DISTINCT j.value FROM book_authors a JOIN persons p ON p.id = a.person_id, json_each(p.aliases) j WHERE a.book_id = b.id
                )), ''),
                COALESCE((SELECT GROUP_CONCAT(f.filepath, ' ') FROM book_files f WHERE f.book_id = b.id), ''),
                COALESCE((SELECT GROUP_CONCAT(name, ' ') FROM (
                    SELECT DISTINCT n.name FROM book_narrators n WHERE n.book_id = b.id
                    UNION SELECT DISTINCT j.value FROM book_narrators n JOIN persons p ON p.id = n.person_id, json_each(p.aliases) j WHERE n.book_id = b.id
                )), ''),
                COALESCE((SELECT GROUP_CONCAT(name, ' ') FROM (
                    SELECT bs.name FROM book_series bs WHERE bs.book_id = b.id
                    UNION SELECT j.value FROM book_series bs JOIN series s ON s.id = bs.series_id, json_each(s.aliases) j WHERE bs.book_id = b.id
                )), '')
            FROM books b WHERE b.id IN
            """)
        try rewrite("series_fts", "rowid, series_id, library_id, name, description, book_titles, book_authors", ids: touched.series, in: db, select: """
            SELECT s.id, s.id, s.library_id,
                s.name || COALESCE(' ' || (SELECT GROUP_CONCAT(j.value, ' ') FROM json_each(s.aliases) j), ''),
                COALESCE(s.description, ''),
                COALESCE((SELECT GROUP_CONCAT(b.title, ' ') FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE bs.series_id = s.id), ''),
                COALESCE((SELECT GROUP_CONCAT(name, ' ') FROM (SELECT DISTINCT a.name FROM book_series bs JOIN book_authors a ON a.book_id = bs.book_id WHERE bs.series_id = s.id)), '')
            FROM series s WHERE s.id IN
            """)
        try rewrite("persons_fts", "rowid, person_id, library_id, name, sort_name", ids: touched.persons, in: db, select: """
            SELECT p.id, p.id, p.library_id,
                p.name || COALESCE(' ' || (SELECT GROUP_CONCAT(j.value, ' ') FROM json_each(p.aliases) j), ''), p.sort_name
            FROM persons p WHERE p.id IN
            """)
        for (table, idColumn, ids) in [("genres", "genre_id", touched.genres), ("tags", "tag_id", touched.tags),
                                       ("publishers", "publisher_id", touched.publishers)] {
            try rewrite("\(table)_fts", "rowid, \(idColumn), library_id, name", ids: ids, in: db, select: """
                SELECT r.id, r.id, r.library_id,
                    r.name || COALESCE(' ' || (SELECT GROUP_CONCAT(j.value, ' ') FROM json_each(r.aliases) j), '')
                FROM \(table) r WHERE r.id IN
                """)
        }
    }

    /// Drops the search rows of records a download from the start dropped.
    /// Each page indexed what it brought, so nothing else needs writing.
    static func pruneSearch(in db: Database) throws {
        for (index, table) in [("books_fts", "books"), ("series_fts", "series"), ("persons_fts", "persons"),
                               ("genres_fts", "genres"), ("tags_fts", "tags"), ("publishers_fts", "publishers")] {
            try db.execute(sql: "DELETE FROM \(index) WHERE rowid NOT IN (SELECT id FROM \(table))")
        }
    }

    /// Deletes the rows of ids from an index, then inserts them again from
    /// select, which gives columns in order and ends with "WHERE <id> IN".
    private static func rewrite(_ table: String, _ columns: String, ids: Set<Int>, in db: Database, select: String) throws {
        guard !ids.isEmpty else { return }
        let list = ids.map(String.init).joined(separator: ",")
        try db.execute(sql: "DELETE FROM \(table) WHERE rowid IN (\(list))")
        try db.execute(sql: "INSERT INTO \(table) (\(columns)) \(select) (\(list))")
    }

    // MARK: - Access

    /// Brings what's on the device in line with what the user can access
    /// now (ADR 0023): a Library or List they lost goes, and one they gained
    /// is marked to fetch whole. A Library gained or lost changes which of
    /// its Books each List holds for the user, so every List is fetched
    /// again too. Until a download from the start has recorded the access
    /// it began with, there's nothing to compare against. force applies it
    /// even then, as when the server refuses the user every Book.
    ///
    /// fromFeed says access came with a feed page, whose behind list names
    /// the Libraries with records before its cursor: a gained Library not
    /// listed, such as one just made, arrives in the feed and isn't fetched
    /// again. Access from a whole fetch says nothing about that.
    func reconcileAccess(_ access: Shishoapp.FeedAccess, fromFeed: Bool = false, force: Bool = false) throws {
        try pool.write { db in
            let known = try Bool.fetchOne(db, sql: "SELECT access_known FROM sync_state WHERE id = 1") ?? false
            guard known || force else { return }
            if force, access.libraryIds.isEmpty, access.listIds.isEmpty {
                // Nothing is the user's to see: everything from the catalog
                // goes, even rows whose Library hasn't arrived yet.
                try CatalogStore.dropCatalog(in: db)
                return
            }
            // A gain is measured against the access recorded, never the rows
            // on hand: a Library renamed just after it was granted arrives in
            // the feed with its Books still behind the cursor. Rows on hand
            // only say what else a loss has to drop.
            let libraries = Set(access.libraryIds)
            let recorded = Set(try Int.fetchAll(db, sql: "SELECT library_id FROM library_access"))
            let had = recorded.union(try Int.fetchAll(db, sql: "SELECT id FROM libraries"))
            let lostLibraries = had.subtracting(libraries)
            var lost = !lostLibraries.isEmpty
            for library in lostLibraries {
                try CatalogStore.dropLibrary(library, in: db)
            }
            let gained = libraries.subtracting(recorded)
            let behind = Set(access.behindLibraryIds)
            for id in gained {
                let complete = fromFeed && !behind.contains(id)
                try db.execute(sql: "INSERT OR REPLACE INTO library_access (library_id, cursor, complete) VALUES (?, 0, ?)",
                               arguments: [id, complete])
            }
            let lists = Set(access.listIds)
            let recordedLists = Set(try Int.fetchAll(db, sql: "SELECT list_id FROM list_access"))
            let hadLists = recordedLists.union(try Int.fetchAll(db, sql: "SELECT id FROM synced_lists"))
            for gone in hadLists.subtracting(lists) {
                try CatalogStore.dropList(gone, in: db)
                lost = true
            }
            if !gained.isEmpty || !lostLibraries.isEmpty {
                try db.execute(sql: "UPDATE list_access SET complete = 0")
            }
            for id in lists.subtracting(recordedLists) {
                try db.execute(sql: "INSERT OR REPLACE INTO list_access (list_id, complete) VALUES (?, 0)", arguments: [id])
            }
            if lost {
                try CatalogStore.rebuildLayer(db)
            }
        }
    }

    /// Records the access a download from the start began with, on its first
    /// page: it brings every Library and List listed. One gained or lost
    /// while it runs is answered when it ends (reconcileAccess), since a
    /// Library gained midway has records behind the cursor.
    static func setAccess(_ access: Shishoapp.FeedAccess, in db: Database) throws {
        try db.execute(sql: "DELETE FROM library_access")
        try db.execute(sql: "DELETE FROM list_access")
        for id in access.libraryIds {
            try db.execute(sql: "INSERT INTO library_access (library_id, cursor, complete) VALUES (?, 0, 1)", arguments: [id])
        }
        for id in access.listIds {
            try db.execute(sql: "INSERT INTO list_access (list_id, complete) VALUES (?, 1)", arguments: [id])
        }
        // What the copy holds that the user can't access goes now.
        let keep = Set(access.libraryIds)
        for id in try Int.fetchAll(db, sql: "SELECT id FROM libraries") where !keep.contains(id) {
            try dropLibrary(id, in: db)
        }
        let keepLists = Set(access.listIds)
        for id in try Int.fetchAll(db, sql: "SELECT id FROM synced_lists") where !keepLists.contains(id) {
            try dropList(id, in: db)
        }
        try rebuildLayer(db)
        try db.execute(sql: "UPDATE sync_state SET access_known = 1 WHERE id = 1")
    }

    /// The Libraries and Lists gained since, still to fetch whole, with the
    /// cursor each Library's fetch has reached.
    func pendingAccess() throws -> (libraries: [(id: Int, cursor: Int)], lists: [Int]) {
        try pool.read { db in
            let libraries = try Row.fetchAll(db, sql: "SELECT library_id, cursor FROM library_access WHERE NOT complete ORDER BY library_id")
                .map { (id: $0["library_id"] as Int, cursor: $0["cursor"] as Int) }
            let lists = try Int.fetchAll(db, sql: "SELECT list_id FROM list_access WHERE NOT complete ORDER BY list_id")
            return (libraries, lists)
        }
    }

    /// Applies one page of a Library's or List's whole fetch, without
    /// moving the feed's cursor, and records how far it got.
    func applyScoped(_ page: Shishoapp.FeedResponse, libraryID: Int? = nil, listID: Int? = nil, ownDeviceID: String = "") throws {
        try pool.write { db in
            let generation = try CatalogStore.syncState(db).generation
            var touched = Touched()
            for entry in page.entries where !entry.deleted {
                try CatalogStore.applyEntry(entry, generation: generation, ownDeviceID: ownDeviceID, touched: &touched, in: db)
            }
            try CatalogStore.reindex(touched, in: db)
            try CatalogStore.rebuildLayer(db, touched: touched)
            if let libraryID {
                try db.execute(sql: "UPDATE library_access SET cursor = ?, complete = ? WHERE library_id = ?",
                               arguments: [page.cursor, !page.hasMore, libraryID])
            }
            if let listID {
                try db.execute(sql: "UPDATE list_access SET complete = ? WHERE list_id = ?", arguments: [!page.hasMore, listID])
            }
        }
    }

    /// Forgets a Library the user can't access anymore and everything in it.
    static func dropLibrary(_ id: Int, in db: Database) throws {
        let books = try Int.fetchAll(db, sql: "SELECT id FROM books WHERE library_id = ?", arguments: [id])
        try db.execute(sql: "DELETE FROM books WHERE library_id = ?", arguments: [id])
        for table in ["series", "persons", "genres", "tags", "publishers"] {
            try db.execute(sql: "DELETE FROM \(table) WHERE library_id = ?", arguments: [id])
        }
        for index in ["series_fts", "persons_fts", "genres_fts", "tags_fts", "publishers_fts"] {
            try db.execute(sql: "DELETE FROM \(index) WHERE library_id = ?", arguments: [id])
        }
        if !books.isEmpty {
            try db.execute(sql: "DELETE FROM books_fts WHERE rowid IN (\(books.map(String.init).joined(separator: ",")))")
        }
        try db.execute(sql: "DELETE FROM libraries WHERE id = ?", arguments: [id])
        try db.execute(sql: "DELETE FROM library_access WHERE library_id = ?", arguments: [id])
    }

    /// Forgets the whole catalog, keeping the journal and this device's own
    /// places, for when the user can't read Books at all. It downloads from
    /// the start once they can: what the user recorded for Books isn't in a
    /// Library's whole fetch.
    static func dropCatalog(in db: Database) throws {
        for table in ["books", "libraries", "series", "persons", "genres", "tags", "publishers", "synced_lists", "synced_user_books",
                      "library_access", "list_access", "books_fts", "series_fts", "persons_fts", "genres_fts", "tags_fts",
                      "publishers_fts"] {
            try db.execute(sql: "DELETE FROM \(table)")
        }
        try rebuildLayer(db)
        let state = try syncState(db)
        if !state.startingOver || state.cursor != 0 {
            try startOver(db)
        }
    }

    /// Forgets a List deleted, or no longer shared with the user.
    static func dropList(_ id: Int, in db: Database) throws {
        try db.execute(sql: "DELETE FROM synced_lists WHERE id = ?", arguments: [id])
        try db.execute(sql: "DELETE FROM list_access WHERE list_id = ?", arguments: [id])
    }

    // MARK: - Reading

    /// The SQL for the user's Reading Status of the Book in bookColumn, as
    /// the server derives it (`reading.StatusExpr`): a Read-through
    /// underway, else To Read, else Reference, else the latest ended one.
    static func statusExpression(_ bookColumn: String) -> String {
        """
        (CASE
            WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.book_id = \(bookColumn) AND rts.outcome = 'underway' AND NOT rts.paused) THEN 'currently_reading'
            WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.book_id = \(bookColumn) AND rts.outcome = 'underway' AND rts.paused) THEN 'paused'
            WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.book_id = \(bookColumn) AND ubs.to_read_position IS NOT NULL) THEN 'to_read'
            WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.book_id = \(bookColumn) AND ubs.reference) THEN 'reference'
            ELSE (
                SELECT CASE rts.outcome WHEN 'finished' THEN 'read' WHEN 'abandoned' THEN 'did_not_finish' END
                FROM read_throughs rts
                WHERE rts.book_id = \(bookColumn) AND rts.outcome != 'underway'
                ORDER BY rts.end_day IS NULL, rts.end_day DESC, rts.id DESC
                LIMIT 1
            )
        END)
        """
    }

    static func standing(_ db: Database, bookID: Int) throws -> BookStanding {
        let row = try Row.fetchOne(db, sql: """
            WITH book(id) AS (SELECT ?)
            SELECT \(statusExpression("book.id")) AS status, (SELECT rating FROM user_books WHERE book_id = book.id) AS rating FROM book
            """, arguments: [bookID])
        return BookStanding(status: row?["status"], rating: row?["rating"])
    }

    /// Each Publisher roots matches as rid, with itself and every Publisher
    /// under it as id, and each of their Books as publisher_books, for a
    /// statement to begin with. A Publisher names the Books it or its
    /// sub-publishers published a File of, as the web counts it. Only the
    /// trees asked for are built, since Search asks for a few. UNION stops
    /// at a Publisher already seen, so a loop in the tree can't run forever.
    private static func publisherTrees(roots: String) -> String {
        """
        WITH RECURSIVE publisher_tree(rid, id) AS (
            SELECT id, id FROM publishers WHERE \(roots)
            UNION SELECT t.rid, p.id FROM publishers p JOIN publisher_tree t ON p.parent_id = t.id
        ),
        publisher_books(rid, book_id, ord) AS (
            SELECT DISTINCT t.rid, f.book_id, 0 FROM publisher_tree t JOIN book_files f ON f.publisher_id = t.id
        )

        """
    }

    /// The Series, Persons, Genres, Tags, or Publishers of libraryID, or of
    /// every Library, by sort name, each with how many Books name it. Those
    /// no Book names are left out unless keepEmpty, as a Publisher's page
    /// lists every child.
    static func resources(_ db: Database, kind: ResourceKind, libraryID: Int?, ids: [Int]? = nil,
                          keepEmpty: Bool = false) throws -> [ResourceSummary] {
        let idList = ids.map { $0.isEmpty ? "NULL" : $0.map(String.init).joined(separator: ",") }
        // Each kind's Books, in the order its covers show, as rid, book_id.
        let books: String
        // What the statements reading books begin with: the trees of the
        // Publishers this lists.
        let with = kind == .publisher
            ? publisherTrees(roots: ([libraryID.map { "library_id = \($0)" }, idList.map { "id IN (\($0))" }].compactMap { $0 } + ["1"])
                .joined(separator: " AND "))
            : ""
        switch kind {
        case .series:
            books = "SELECT series_id AS rid, book_id, COALESCE(number, 1e9) AS ord FROM book_series"
        case .person:
            books = "SELECT person_id AS rid, book_id, 0 AS ord FROM book_authors UNION SELECT person_id, book_id, 1 FROM book_narrators"
        case .genre:
            books = "SELECT genre_id AS rid, book_id, 0 AS ord FROM book_genres"
        case .tag:
            books = "SELECT tag_id AS rid, book_id, 0 AS ord FROM book_tags"
        case .publisher:
            books = "SELECT rid, book_id, ord FROM publisher_books"
        }
        let publisher = kind == .publisher
        var sql = with + """
            SELECT r.id, r.library_id, r.name, r.sort_name, r.aliases,
                (SELECT COUNT(DISTINCT j.book_id) FROM (\(books)) j WHERE j.rid = r.id) AS book_count,
                \(kind == .person ? "(SELECT COUNT(DISTINCT book_id) FROM book_authors WHERE person_id = r.id)" : "0") AS authored,
                \(kind == .person ? "(SELECT COUNT(DISTINCT file_id) FROM book_narrators WHERE person_id = r.id)" : "0") AS narrated,
                \(publisher ? "(SELECT COUNT(*) FROM publisher_tree t WHERE t.rid = r.id AND t.id != r.id)" : "0") AS sub_publishers,
                \(publisher ? "(SELECT COUNT(*) FROM publisher_tree t JOIN book_files f ON f.publisher_id = t.id WHERE t.rid = r.id)" : "0") AS file_count,
                \(publisher ? "(SELECT COUNT(*) FROM book_files WHERE publisher_id = r.id)" : "0") AS own_files,
                \(publisher ? "(SELECT name FROM publishers WHERE id = r.parent_id)" : "NULL") AS parent_name
            FROM \(kind.table) r
            """
        var arguments: StatementArguments = []
        var conditions: [String] = []
        if let libraryID {
            conditions.append("r.library_id = ?")
            arguments = [libraryID]
        }
        if let idList {
            conditions.append("r.id IN (\(idList))")
        }
        if !conditions.isEmpty {
            sql += " WHERE " + conditions.joined(separator: " AND ")
        }
        sql += " ORDER BY r.sort_name COLLATE NOCASE, r.id"
        let namespaces = kind == .tag ? try tagNamespacesByLibrary(db) : [:]
        var items = try Row.fetchAll(db, sql: sql, arguments: arguments).map { row -> ResourceSummary in
            let name: String = row["name"]
            let sortName: String = row["sort_name"]
            var parts = kind == .person && sortName != name ? [sortName] : []
            parts += names(row["aliases"])
            var item = ResourceSummary(id: row["id"], name: name, bookCount: row["book_count"], detail: parts.joined(separator: ", "),
                                       parentName: row["parent_name"], authoredCount: row["authored"], narratedCount: row["narrated"],
                                       subPublisherCount: row["sub_publishers"], fileCount: row["file_count"],
                                       subPublisherFileCount: (row["file_count"] as Int) - (row["own_files"] as Int))
            if kind == .tag {
                let split = TagNamespaces.split(name, namespaces[row["library_id"]] ?? [])
                item.namespace = split.namespace
                item.shownNameOverride = split.namespace == nil ? nil : split.name
            }
            return item
        }
        // A resource no Book names yet, before its Books arrive, isn't
        // worth a row.
        .filter { keepEmpty || $0.bookCount > 0 }

        // Up to three covers each, in one query.
        guard !items.isEmpty else { return items }
        let listed = items.map { String($0.id) }.joined(separator: ",")
        let previewRows = try Row.fetchAll(db, sql: with + """
            SELECT rid, book_id FROM (
                SELECT j.rid, j.book_id, ROW_NUMBER() OVER (PARTITION BY j.rid ORDER BY MIN(j.ord), j.book_id) AS n
                FROM (\(books)) j JOIN books b ON b.id = j.book_id
                WHERE j.rid IN (\(listed))
                GROUP BY j.rid, j.book_id
            ) WHERE n <= 3 ORDER BY rid, n
            """)
        let bookIDs = Set(previewRows.map { $0["book_id"] as Int })
        let summaries = try summaries(db, rows: Row.fetchAll(db, sql: summarySQL + " WHERE b.id IN (\(bookIDs.map(String.init).joined(separator: ",")))"))
        let byID = Dictionary(uniqueKeysWithValues: summaries.map { ($0.id, $0) })
        var previews: [Int: [BookSummary]] = [:]
        for row in previewRows {
            if let book = byID[row["book_id"]] {
                previews[row["rid"], default: []].append(book)
            }
        }
        for index in items.indices {
            items[index].previews = previews[items[index].id] ?? []
        }
        return items
    }

    static func resource(_ db: Database, kind: ResourceKind, id: Int) throws -> ResourceDetail? {
        guard let row = try Row.fetchOne(db, sql: "SELECT library_id, name, description, aliases FROM \(kind.table) WHERE id = ?",
                                         arguments: [id]) else {
            return nil
        }
        let narrated = kind == .person
            ? try Int.fetchOne(db, sql: "SELECT COUNT(DISTINCT file_id) FROM book_narrators WHERE person_id = ?", arguments: [id]) ?? 0
            : 0
        var detail = ResourceDetail(kind: kind, id: id, name: row["name"], description: row["description"], aliases: names(row["aliases"]),
                                    narratedFiles: narrated)
        if kind == .tag {
            let split = TagNamespaces.split(detail.name, try tagNamespaces(db, libraryID: row["library_id"]))
            detail.namespace = split.namespace
            detail.shownNameOverride = split.namespace == nil ? nil : split.name
        }
        if kind == .publisher {
            // The server keeps the tree free of loops; the depth bound keeps
            // one sent anyway from running forever.
            detail.ancestors = try Row.fetchAll(db, sql: """
                WITH RECURSIVE up(id, depth) AS (
                    SELECT parent_id, 1 FROM publishers WHERE id = ? AND parent_id IS NOT NULL
                    UNION SELECT p.parent_id, u.depth + 1 FROM publishers p JOIN up u ON p.id = u.id
                    WHERE p.parent_id IS NOT NULL AND u.depth < 64
                )
                SELECT p.id, p.name FROM up u JOIN publishers p ON p.id = u.id WHERE p.id != ? GROUP BY p.id ORDER BY MAX(u.depth) DESC
                """, arguments: [id, id]).map { ResourceLink(id: $0["id"], name: $0["name"]) }
            let children = try Int.fetchAll(db, sql: "SELECT id FROM publishers WHERE parent_id = ? AND id != ?", arguments: [id, id])
            detail.children = children.isEmpty ? [] : try resources(db, kind: .publisher, libraryID: nil, ids: children, keepEmpty: true)
            let own = try resources(db, kind: .publisher, libraryID: nil, ids: [id], keepEmpty: true).first
            detail.fileCount = own?.fileCount ?? 0
            detail.subPublisherFileCount = own?.subPublisherFileCount ?? 0
        }
        return detail
    }

    /// The Books naming a resource: a Series' in its order, a Person's
    /// authored ones (narrated is false) or narrated ones, and a Genre's or
    /// Tag's in the Library's sort.
    static func books(_ db: Database, kind: ResourceKind, id: Int, narrated: Bool = false, limit: Int? = nil) throws -> [BookSummary] {
        let filter: String
        var order = LibrarySort.orderBy("")
        switch kind {
        case .series:
            filter = "b.id IN (SELECT book_id FROM book_series WHERE series_id = ?)"
            let membership = { (value: String) in
                "(SELECT \(value) FROM book_series WHERE book_id = b.id AND series_id = \(id) ORDER BY position LIMIT 1)"
            }
            order = "\(membership("number")) IS NULL, \(membership("number")), \(membership("COALESCE(number_end, number)")), b.sort_title COLLATE \(UintCollation.name), b.id"
        case .person:
            filter = narrated
                ? "b.id IN (SELECT book_id FROM book_narrators WHERE person_id = ?)"
                : "b.id IN (SELECT book_id FROM book_authors WHERE person_id = ?)"
        case .genre:
            filter = "b.id IN (SELECT book_id FROM book_genres WHERE genre_id = ?)"
        case .tag:
            filter = "b.id IN (SELECT book_id FROM book_tags WHERE tag_id = ?)"
        case .publisher:
            // A Publisher's page lists its Files (publisherFiles), since a
            // publisher belongs to a File.
            return []
        }
        let rows = try Row.fetchAll(db, sql: summarySQL + " WHERE \(filter) ORDER BY \(order)" + (limit.map { " LIMIT \($0)" } ?? ""),
                                    arguments: [id])
        return try summaries(db, rows: rows)
    }

    /// The Files of a Publisher and its sub-publishers, by where they sit on
    /// disk, as the web's Publisher page lists them.
    static func publisherFiles(_ db: Database, id: Int) throws -> [ResourceFile] {
        let rows = try Row.fetchAll(db, sql: """
            \(publisherTrees(roots: "id = \(id)"))
            SELECT f.id, f.book_id, f.file_type, f.display_name, f.cover_version, f.duration_seconds, f.page_count, f.word_count
            FROM book_files f WHERE f.publisher_id IN (SELECT id FROM publisher_tree)
            ORDER BY f.filepath, f.id
            """)
        guard !rows.isEmpty else { return [] }
        let bookIDs = Set(rows.map { $0["book_id"] as Int })
        let books = Dictionary(uniqueKeysWithValues: try summaries(db, rows: Row.fetchAll(db, sql: summarySQL + " WHERE b.id IN (\(bookIDs.map(String.init).joined(separator: ",")))"))
            .map { ($0.id, $0) })
        return rows.compactMap { row in
            books[row["book_id"]].map {
                ResourceFile(id: row["id"], book: $0, fileType: row["file_type"], displayName: row["display_name"],
                             coverVersion: row["cover_version"], durationSeconds: row["duration_seconds"],
                             pageCount: row["page_count"], wordCount: row["word_count"])
            }
        }
    }

    /// The Series Number each Book has in seriesID, for the Series page's
    /// badges.
    static func seriesNumbers(_ db: Database, seriesID: Int) throws -> [Int: (Double, Double?)] {
        var out: [Int: (Double, Double?)] = [:]
        for row in try Row.fetchAll(db, sql: "SELECT book_id, number, number_end FROM book_series WHERE series_id = ? AND number IS NOT NULL", arguments: [seriesID]) {
            out[row["book_id"]] = (row["number"], row["number_end"])
        }
        return out
    }

    static func lists(_ db: Database) throws -> [ListSummary] {
        try Row.fetchAll(db, sql: """
            SELECT l.id, l.local_id, l.name, l.description, l.permission, l.owner_name, l.shares,
                (SELECT COUNT(*) FROM list_books lb JOIN books b ON b.id = lb.book_id WHERE lb.list_id = l.id) AS book_count
            FROM lists l ORDER BY l.permission != 'owner', l.name COLLATE NOCASE, l.id
            """).map { row in
            let id: Int = row["id"]
            let shares = ((row["shares"] as String?)?.data(using: .utf8))
                .flatMap { try? JSONDecoder().decode([ListShare].self, from: $0) } ?? []
            return ListSummary(id: id, localID: row["local_id"], name: row["name"], description: row["description"], permission: row["permission"],
                               ownerName: row["owner_name"], bookCount: row["book_count"], shares: shares)
        }
    }

    static func list(_ db: Database, id: Int) throws -> ListSummary? {
        try lists(db).first { $0.id == id }
    }

    /// A List's Books the device has, in the List's default sort, as the
    /// web app shows them.
    static func listBooks(_ db: Database, listID: Int, limit: Int? = nil) throws -> [BookSummary] {
        let sort = try String.fetchOne(db, sql: "SELECT default_sort FROM lists WHERE id = ?", arguments: [listID]) ?? ""
        let order: String
        switch sort {
        case "manual": order = listBookOrder("lb")
        case "added_at_asc": order = "lb.added_at ASC"
        // Numbers by value, as the server's List sort reads them.
        case "title_asc": order = "b.sort_title COLLATE \(UintCollation.name) ASC"
        case "title_desc": order = "b.sort_title COLLATE \(UintCollation.name) DESC"
        case "author_asc", "author_desc":
            let author = "(SELECT sort_name FROM book_authors WHERE book_id = b.id ORDER BY position LIMIT 1)"
            order = "\(author) IS NULL, \(author) COLLATE NOCASE \(sort.hasSuffix("asc") ? "ASC" : "DESC")"
        case "rating_asc", "rating_desc":
            let rating = "(SELECT rating FROM user_books WHERE book_id = b.id)"
            order = "\(rating) IS NULL, \(rating) \(sort.hasSuffix("asc") ? "ASC" : "DESC")"
        case "date_finished_asc", "date_finished_desc":
            let finished = "(SELECT MAX(end_day) FROM read_throughs WHERE book_id = b.id AND outcome = 'finished')"
            order = "\(finished) IS NULL, \(finished) \(sort.hasSuffix("asc") ? "ASC" : "DESC")"
        case "reading_status_asc", "reading_status_desc":
            order = "\(LibrarySort.statusRank("b.id")) \(sort.hasSuffix("asc") ? "ASC" : "DESC")"
        default: order = "lb.added_at DESC"
        }
        // Books the sort ties keep the List's order.
        var sql = summarySQL + " JOIN list_books lb ON lb.book_id = b.id AND lb.list_id = ? ORDER BY \(order)"
        if sort != "manual" {
            sql += ", " + listBookOrder("lb")
        }
        if let limit {
            sql += " LIMIT \(limit)"
        }
        return try summaries(db, rows: Row.fetchAll(db, sql: sql, arguments: [listID]))
    }

    // MARK: - Search

    /// The ids of kind in libraryID, or every Library, whose search index
    /// matches text, as the web's lists search: none when there's nothing to
    /// search for.
    static func resourceMatches(_ db: Database, kind: ResourceKind, text: String, libraryID: Int?) throws -> Set<Int> {
        guard let query = searchQuery(text) else { return [] }
        let index = kind.searchIndex
        let library = libraryID.map { " AND library_id = \($0)" } ?? ""
        return Set(try Int.fetchAll(db, sql: "SELECT \(index.id) FROM \(index.table) WHERE \(index.table) MATCH ?\(library)",
                                    arguments: [query]))
    }

    /// The FTS5 query for what the user typed, made as the server makes it
    /// (`search.BuildPrefixQuery`): the whole input as one phrase, so
    /// operators are literal, matching words that start with its last word.
    static func searchQuery(_ input: String) -> String? {
        var text = input.trimmingCharacters(in: .whitespacesAndNewlines)
        if text.utf8.count > 100 {
            text = String(decoding: text.utf8.prefix(100), as: UTF8.self)
        }
        guard !text.isEmpty else { return nil }
        return "\"" + text.replacingOccurrences(of: "\"", with: "\"\"") + "\"*"
    }

    /// Searches the device's copy as the web's global search does: Books
    /// whose identifier is exactly what was typed first, then the index in
    /// the server's ranking, and Series, Persons, Genres, Tags, and
    /// Publishers.
    static func search(_ db: Database, text: String, libraryID: Int?, limit: Int = 50) throws -> SearchResults {
        guard let query = searchQuery(text) else { return SearchResults() }
        var results = SearchResults()
        let library = libraryID.map { " AND f.library_id = \($0)" } ?? ""

        var bookIDs: [Int] = []
        // An identifier is one word, or an ISBN typed with spaces, so other
        // searches skip the scan of every File's identifiers.
        var trimmed = text.trimmingCharacters(in: .whitespaces)
        for prefix in ["ISBN:", "ISBN"] where trimmed.uppercased().hasPrefix(prefix) {
            trimmed = String(trimmed.dropFirst(prefix.count)).trimmingCharacters(in: .whitespaces)
        }
        let oneWord = !trimmed.contains(" ") || trimmed.allSatisfy { $0.isNumber || " -xX".contains($0) }
        let candidates = oneWord ? identifierForms(text) : []
        if !candidates.isEmpty {
            let marks = candidates.map { _ in "?" }.joined(separator: ",")
            bookIDs = try Int.fetchAll(db, sql: """
                SELECT DISTINCT f.book_id FROM book_files f, json_each(f.identifiers) j
                JOIN books b ON b.id = f.book_id
                WHERE json_extract(j.value, '$.value') IN (\(marks))\(libraryID.map { " AND b.library_id = \($0)" } ?? "")
                LIMIT \(limit)
                """, arguments: StatementArguments(candidates))
        }
        for id in try Int.fetchAll(db, sql: "SELECT f.book_id FROM books_fts f WHERE books_fts MATCH ?\(library) ORDER BY f.rank LIMIT \(limit)",
                                   arguments: [query]) where !bookIDs.contains(id) {
            bookIDs.append(id)
        }
        if !bookIDs.isEmpty {
            let rows = try Row.fetchAll(db, sql: summarySQL + " WHERE b.id IN (\(bookIDs.map(String.init).joined(separator: ",")))")
            let byID = Dictionary(uniqueKeysWithValues: try summaries(db, rows: rows).map { ($0.id, $0) })
            results.books = bookIDs.compactMap { byID[$0] }
        }

        let resource = { (kind: ResourceKind) throws -> [ResourceSummary] in
            let (fts, idColumn) = kind.searchIndex
            let ids = try Int.fetchAll(db, sql: "SELECT f.\(idColumn) FROM \(fts) f WHERE \(fts) MATCH ?\(library) ORDER BY f.rank LIMIT 20",
                                       arguments: [query])
            guard !ids.isEmpty else { return [] }
            let all = Dictionary(uniqueKeysWithValues: try resources(db, kind: kind, libraryID: libraryID, ids: ids).map { ($0.id, $0) })
            return ids.compactMap { all[$0] }
        }
        results.series = try resource(.series)
        results.persons = try resource(.person)
        results.genres = try resource(.genre)
        results.tags = try resource(.tag)
        results.publishers = try resource(.publisher)
        return results
    }

    /// The forms an identifier is stored in that text could be, as the
    /// server's `identifiers.CandidateForms` makes them: as typed, an ISBN
    /// without hyphens or spaces, an ASIN in capitals, and a UUID without
    /// its urn prefix.
    static func identifierForms(_ text: String) -> [String] {
        let value = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !value.isEmpty else { return [] }
        var forms = [value]
        func add(_ form: String) {
            if !form.isEmpty, !forms.contains(form) { forms.append(form) }
        }
        var isbn = value.uppercased()
        for prefix in ["ISBN:", "ISBN"] where isbn.hasPrefix(prefix) {
            isbn = String(isbn.dropFirst(prefix.count))
        }
        isbn = isbn.filter { $0 != "-" && $0 != " " }
        if (isbn.count == 10 || isbn.count == 13), isbn.allSatisfy({ $0.isNumber || $0 == "X" }) {
            add(isbn)
        }
        let upper = value.uppercased()
        if upper.count == 10, upper.allSatisfy({ $0.isLetter || $0.isNumber }) {
            add(upper)
        }
        var lower = value.lowercased()
        if lower.hasPrefix("urn:uuid:") {
            lower = String(lower.dropFirst("urn:uuid:".count))
        }
        if UUID(uuidString: lower) != nil {
            add(lower)
        }
        return forms
    }

    // MARK: - Summaries

    /// The columns a BookSummary reads, for `books b`.
    static let summarySQL = """
        SELECT b.id, b.library_id, b.title, b.authors, b.cover_version,
            COALESCE(l.cover_aspect_ratio, 'book') AS aspect, \(readingColumns)
        FROM books b
        LEFT JOIN libraries l ON l.id = b.library_id
        """

    static func summaries(_ db: Database, rows: [Row]) throws -> [BookSummary] {
        guard !rows.isEmpty else { return [] }
        let ids = rows.map { String($0["id"] as Int) }.joined(separator: ",")
        var fileTypes: [Int: [String]] = [:]
        for row in try Row.fetchAll(db, sql: """
            SELECT book_id, file_type FROM book_files WHERE book_id IN (\(ids)) AND file_role != 'supplement' ORDER BY book_id, position
            """) {
            let bookID: Int = row["book_id"]
            let fileType: String = row["file_type"]
            if !(fileTypes[bookID] ?? []).contains(fileType) {
                fileTypes[bookID, default: []].append(fileType)
            }
        }
        return rows.map {
            BookSummary(id: $0["id"], libraryID: $0["library_id"], title: $0["title"], authors: $0["authors"],
                        coverVersion: $0["cover_version"], coverAspectRatio: $0["aspect"], fileTypes: fileTypes[$0["id"]] ?? [],
                        status: $0["status"], rating: $0["rating"], progress: $0["progress"])
        }
    }

    // MARK: - Covers

    /// Every cover the Library grid shows, for downloading them all ahead
    /// of going offline.
    func coverVersions() throws -> [(owner: CoverCache.Owner, version: String)] {
        try pool.read { db in
            let books = try Row.fetchAll(db, sql: "SELECT id, cover_version FROM books WHERE cover_version != '' ORDER BY id")
                .map { (owner: CoverCache.Owner.book($0["id"]), version: $0["cover_version"] as String) }
            // A File's own cover, which its row, its page, and Now Playing
            // show in place of its Book's.
            let files = try Row.fetchAll(db, sql: "SELECT id, cover_version FROM book_files WHERE cover_version != '' ORDER BY id")
                .map { (owner: CoverCache.Owner.file($0["id"]), version: $0["cover_version"] as String) }
            return books + files
        }
    }

    /// The covers of every Download, the newest first, for keeping them with
    /// it: each File's own, and its Book's. Failed ones count, since the
    /// Downloads tab lists them.
    static func downloadCovers(_ db: Database) throws -> [(owner: CoverCache.Owner, version: String)] {
        let rows = try Row.fetchAll(db, sql: """
            SELECT f.id AS file_id, f.cover_version AS file_cover, b.id AS book_id, b.cover_version AS book_cover
            FROM downloads d JOIN book_files f ON f.id = d.file_id JOIN books b ON b.id = f.book_id
            ORDER BY d.requested_at DESC, d.file_id
            """)
        var seen: Set<CoverCache.Owner> = []
        return rows.flatMap { row -> [(owner: CoverCache.Owner, version: String)] in
            [(.file(row["file_id"]), row["file_cover"]), (.book(row["book_id"]), row["book_cover"])]
        }.filter { !$0.version.isEmpty && seen.insert($0.owner).inserted }
    }
}

/// One of a File's chapters, as its page lists them.
struct FileChapter: Equatable, Sendable, Identifiable {
    let id: Int
    let title: String
    /// How far under a top-level chapter it sits, for an EPUB's contents.
    let depth: Int
    let startSeconds: Double?
    /// 0-based, as the server keeps it.
    let startPage: Int?
}

extension CatalogStore {
    /// The File's chapters in the order of its table of contents, which is
    /// the order the server sends them in, each with its depth.
    static func fileChapters(_ db: Database, fileID: Int) throws -> [FileChapter] {
        var depths: [Int: Int] = [:]
        return try Row.fetchAll(db, sql: """
            SELECT chapter_id, parent_id, title, start_ms, start_page FROM book_file_chapters WHERE file_id = ? ORDER BY position
            """, arguments: [fileID]).map { row in
            let id: Int = row["chapter_id"]
            let depth = (row["parent_id"] as Int?).flatMap { depths[$0] }.map { $0 + 1 } ?? 0
            depths[id] = depth
            return FileChapter(id: id, title: row["title"], depth: depth,
                               startSeconds: (row["start_ms"] as Int64?).map { Double($0) / 1000 }, startPage: row["start_page"])
        }
    }
}

/// The Books near a Book, as the web Book page's Related panel groups them:
/// the rest of each of its Series, its first author's Books, and the Lists
/// it's on, led by To Read when it's queued.
struct BookRelated: Equatable, Sendable {
    /// Where a group's heading goes.
    enum Link: Equatable, Sendable {
        case series(id: Int, name: String)
        case person(id: Int, name: String)
        /// localID is the one a List made here was made under, for its page.
        case list(id: Int, name: String, localID: String?)
        case none

        /// Names the link in a group's id. Spelled out rather than
        /// interpolated: interpolating an enum reflects on it, which is
        /// slow enough to show on every redraw of the Book page.
        var key: String {
            switch self {
            case .series(let id, _): "series:\(id)"
            case .person(let id, _): "person:\(id)"
            case .list(let id, _, _): "list:\(id)"
            case .none: "none"
            }
        }
    }

    struct Line: Equatable, Sendable, Identifiable {
        let book: BookSummary
        /// A Series Number, a year, or a place in a List.
        let meta: String?
        var id: Int { book.id }
    }

    struct Group: Equatable, Sendable, Identifiable {
        let title: String
        let link: Link
        /// Every Book in it, which can be more than it lists.
        let total: Int
        let lines: [Line]
        var id: String { "\(link.key)-\(title)" }
    }

    var series: [Group] = []
    /// Only when the author has another Book.
    var author: Group?
    var lists: [Group] = []

    var isEmpty: Bool { series.isEmpty && author == nil && lists.isEmpty }

    /// The most Books a group lists, as on the web; its page has the rest.
    static let maxBooks = 100
}

extension CatalogStore {
    static func related(_ db: Database, bookID: Int) throws -> BookRelated? {
        guard let libraryID = try Int.fetchOne(db, sql: "SELECT library_id FROM books WHERE id = ?", arguments: [bookID]) else { return nil }
        var related = BookRelated()
        // Each group lists at most this many and counts the rest, so a List
        // or To Read of thousands costs no more than it shows.
        let limit = BookRelated.maxBooks

        for row in try Row.fetchAll(db, sql: "SELECT series_id, name FROM book_series WHERE book_id = ? ORDER BY position", arguments: [bookID]) {
            let seriesID: Int = row["series_id"]
            let books = try books(db, kind: .series, id: seriesID, limit: limit)
            let total = try Int.fetchOne(db, sql: """
                SELECT COUNT(DISTINCT bs.book_id) FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE bs.series_id = ?
                """, arguments: [seriesID]) ?? books.count
            // A comic's number reads "Vol. 5" or "Ch. 42", as the web's
            // `seriesNumberLabel` writes it.
            var labels: [Int: String] = [:]
            for number in try Row.fetchAll(db, sql: """
                SELECT bs.book_id, bs.number, bs.number_end, bs.unit,
                    EXISTS (SELECT 1 FROM book_files f WHERE f.book_id = bs.book_id AND f.file_type = 'cbz') AS comic
                FROM book_series bs WHERE bs.series_id = ? AND bs.number IS NOT NULL AND bs.book_id IN (\(idList(books)))
                """, arguments: [seriesID]) {
                labels[number["book_id"]] = SeriesNumbers.label(number["number"], end: number["number_end"],
                                                                unit: number["unit"], comic: number["comic"])
            }
            related.series.append(BookRelated.Group(
                title: row["name"], link: .series(id: seriesID, name: row["name"]), total: total,
                lines: books.map { BookRelated.Line(book: $0, meta: labels[$0.id]) }
            ))
        }

        // The first author's Books in this Library, oldest first and undated
        // last, then in series order, then by title, so the list stays put
        // as the reader goes from Book to Book.
        if let author = try Row.fetchOne(db, sql: "SELECT person_id, name FROM book_authors WHERE book_id = ? ORDER BY position LIMIT 1",
                                          arguments: [bookID]) {
            let personID: Int = author["person_id"]
            let mine = "b.library_id = ? AND b.id IN (SELECT book_id FROM book_authors WHERE person_id = ?)"
            let total = try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM books b WHERE \(mine)", arguments: [libraryID, personID]) ?? 0
            if total > 1 {
                let released = "(SELECT MAX(release_date) FROM book_files WHERE book_id = b.id)"
                let firstNumber = "(SELECT number FROM book_series WHERE book_id = b.id ORDER BY position LIMIT 1)"
                let books = try summaries(db, rows: Row.fetchAll(db, sql: summarySQL + """
                     WHERE \(mine)
                     ORDER BY \(released) IS NULL, \(released), \(firstNumber) IS NULL, \(firstNumber), b.title COLLATE \(UintCollation.name), b.id
                     LIMIT \(limit)
                    """, arguments: [libraryID, personID]))
                var years: [Int: String] = [:]
                for row in try Row.fetchAll(db, sql: """
                    SELECT book_id, MAX(release_date) AS released FROM book_files
                    WHERE book_id IN (\(idList(books))) AND release_date IS NOT NULL GROUP BY book_id
                    """) {
                    years[row["book_id"]] = FileFacts.year(Date(timeIntervalSince1970: row["released"]))
                }
                related.author = BookRelated.Group(title: author["name"], link: .person(id: personID, name: author["name"]),
                                                   total: total, lines: books.map { BookRelated.Line(book: $0, meta: years[$0.id]) })
            }
        }

        // To Read, numbered by place, when this Book is on it.
        if try Bool.fetchOne(db, sql: "SELECT to_read_position IS NOT NULL FROM user_books WHERE book_id = ?", arguments: [bookID]) == true {
            let queued = " JOIN user_books tr ON tr.book_id = b.id WHERE tr.to_read_position IS NOT NULL"
            let total = try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM books b" + queued) ?? 0
            let books = try summaries(db, rows: Row.fetchAll(db, sql: summarySQL + queued + " ORDER BY tr.to_read_position, b.id LIMIT \(limit)"))
            related.lists.append(BookRelated.Group(
                title: String(localized: "To Read"), link: .none, total: total,
                lines: books.enumerated().map { BookRelated.Line(book: $1, meta: "#\($0 + 1)") }
            ))
        }
        for row in try Row.fetchAll(db, sql: """
            SELECT l.id, l.local_id, l.name, l.is_ordered FROM lists l WHERE l.id IN (SELECT list_id FROM list_books WHERE book_id = ?)
            ORDER BY l.name COLLATE NOCASE, l.id
            """, arguments: [bookID]) {
            let listID: Int = row["id"]
            let ordered: Bool = row["is_ordered"]
            let total = try Int.fetchOne(db, sql: "SELECT COUNT(*) FROM list_books lb JOIN books b ON b.id = lb.book_id WHERE lb.list_id = ?",
                                         arguments: [listID]) ?? 0
            // An ordered List reads in its own order and numbers each Book
            // by its place, whatever its default sort, as on the web.
            let books: [BookSummary]
            var places: [Int: String] = [:]
            if ordered {
                books = try summaries(db, rows: Row.fetchAll(db, sql: summarySQL + """
                     JOIN list_books lb ON lb.book_id = b.id AND lb.list_id = ?
                     ORDER BY \(listBookOrder("lb"))
                     LIMIT \(limit)
                    """, arguments: [listID]))
                for place in try Row.fetchAll(db, sql: """
                    SELECT book_id, sort_order FROM list_books WHERE list_id = ? AND sort_order IS NOT NULL AND book_id IN (\(idList(books)))
                    """, arguments: [listID]) {
                    places[place["book_id"]] = "#\(place["sort_order"] as Int)"
                }
            } else {
                books = try listBooks(db, listID: listID, limit: limit)
            }
            related.lists.append(BookRelated.Group(title: row["name"], link: .list(id: listID, name: row["name"], localID: row["local_id"]), total: total,
                                                   lines: books.map { BookRelated.Line(book: $0, meta: places[$0.id]) }))
        }
        return related
    }

    /// The ids of books as a list for an IN clause; ids are integers, so
    /// they go in as they are.
    private static func idList(_ books: [BookSummary]) -> String {
        books.isEmpty ? "NULL" : books.map { String($0.id) }.joined(separator: ", ")
    }
}
