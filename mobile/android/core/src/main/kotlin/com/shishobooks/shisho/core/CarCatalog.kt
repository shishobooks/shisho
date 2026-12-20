package com.shishobooks.shisho.core

/**
 * An audiobook File as Android Auto lists it. A Book with several
 * audiobooks, such as an abridged and an unabridged edition, is listed once
 * for each.
 */
data class CarAudiobook(
    val fileId: Long,
    val bookId: Long,
    val title: String,
    val authors: String,
    /** The File's label, when its row needs one to be told apart: a Book with more than one audiobook, or a supplement. */
    val label: String?,
    /** Keys the File's own cover, the audiobook's, never its Book's, which can be an ebook's; empty when it has none. */
    val coverVersion: String,
    /** How far through the File the user is, from 0 to 1, to the whole percent; null for none. */
    val progress: Double?,
)

/** A row in one of Android Auto's lists: an audiobook to play, or a Library to open. */
sealed interface CarRow {
    data class Audiobook(val audiobook: CarAudiobook) : CarRow
    data class Library(val library: LibrarySummary) : CarRow
}

/**
 * What Android Auto's browse tree lists, read from the account's database
 * so it works offline and with no screen open, as CarPlay's does on iOS.
 */
object CarCatalog {
    /**
     * Each main audiobook File, with its Book, its label, how many main
     * audiobooks its Book has, and when it was last listened to on any
     * device, 0 for never: the CTE `listened`, for a WITH clause. Ordered by
     * `touched DESC, position`, a Book's first is the one its Listen button
     * plays.
     */
    private val LISTENED = """
        listened AS (
            SELECT f.id AS file_id, f.book_id, f.position, f.cover_version, f.duration_seconds, f.display_name, f.file_role,
                (SELECT COUNT(*) FROM book_files g
                 WHERE g.book_id = f.book_id AND g.file_type IN (${FileTypes.audiobookSql}) AND g.file_role != 'supplement') AS audiobooks,
                (l.file_id IS NOT NULL OR p.file_id IS NOT NULL) AS started,
                MAX(COALESCE(l.updated_at, 0), COALESCE(p.occurred_at, 0)) AS touched
            FROM book_files f
            LEFT JOIN local_positions l ON l.file_id = f.id
            LEFT JOIN reading_positions p ON p.file_id = f.id
            WHERE f.file_type IN (${FileTypes.audiobookSql}) AND ${openableFile("f")} AND f.file_role != 'supplement'
        )
    """

    /** This device's place in the File in column, or else the server's, as the Downloads tab shows it. */
    private fun progressSql(column: String) = """
        COALESCE((SELECT percentage FROM local_positions WHERE file_id = $column),
            (SELECT percentage FROM reading_positions WHERE file_id = $column)) AS progress
    """

    /** The Statuses whose Books aren't being listened to: finished, given up on, or set aside. */
    private const val NOT_LISTENING = "'read', 'did_not_finish', 'paused'"

    private fun audiobook(row: Row, title: String, authors: String, progress: Double?): CarAudiobook {
        val name = row.string("display_name")
        val needsLabel = (row.intOrNull("audiobooks") ?: 1) > 1 || row.stringOrNull("file_role") == "supplement"
        return CarAudiobook(
            fileId = row.long("file_id"), bookId = row.long("book_id"), title = title, authors = authors,
            label = name.takeIf { needsLabel && it.isNotEmpty() }, coverVersion = row.string("cover_version"),
            // To the whole percent, so a list doesn't change with each save
            // of the place as it plays.
            progress = progress?.let { Math.round(it.coerceIn(0.0, 1.0) * 100) / 100.0 },
        )
    }

    /**
     * The audiobooks the user is partway through, the one listened to last
     * first, at most limit: each audiobook File started, of a Book being
     * listened to, unless it opens at its end. Each is where the player
     * would open it (`PlaceRules.open`).
     */
    fun continueListening(db: Db, limit: Int, ownDeviceId: String): List<CarAudiobook> {
        if (limit <= 0) return emptyList()
        val rows = db.query(
            """
            WITH $LISTENED
            SELECT l.file_id, l.duration_seconds FROM listened l JOIN books b ON b.id = l.book_id
            WHERE l.started AND COALESCE(${statusExpression("b.id")}, '') NOT IN ($NOT_LISTENING)
            ORDER BY l.touched DESC, l.file_id
            """,
        ) { it.long("file_id") to (it.doubleOrNull("duration_seconds") ?: 0.0) }
        val listed = mutableListOf<CarAudiobook>()
        for ((fileId, duration) in rows) {
            val start = PlaceRules.open(localPlace(db, fileId), serverPlace(db, fileId), ownDeviceId).start
            if (ListeningRules.isAtEnd(start, duration)) continue
            listed += db.first(
                "WITH $LISTENED SELECT l.*, b.title, b.authors FROM listened l JOIN books b ON b.id = l.book_id WHERE l.file_id = ?", fileId,
            ) { audiobook(it, it.string("title"), it.string("authors"), if (duration > 0) start / duration else null) } ?: continue
            if (listed.size == limit) break
        }
        return listed
    }

    /** The audiobook Files on the phone, supplements too, the newest Download first. A Download being replaced still plays the copy it has. */
    fun downloadedAudiobooks(db: Db): List<CarAudiobook> = db.query(
        """
        SELECT f.id AS file_id, f.book_id, f.cover_version, f.display_name, f.file_role, b.title, b.authors,
            (SELECT COUNT(*) FROM book_files g
             WHERE g.book_id = f.book_id AND g.file_type IN (${FileTypes.audiobookSql}) AND g.file_role != 'supplement') AS audiobooks,
            ${progressSql("f.id")}
        FROM downloads d
        JOIN book_files f ON f.id = d.file_id
        JOIN books b ON b.id = f.book_id
        WHERE (d.state = 'done' OR d.replacing) AND f.file_type IN (${FileTypes.audiobookSql})
        ORDER BY d.requested_at DESC, d.file_id
        """,
    ) { audiobook(it, it.string("title"), it.string("authors"), it.doubleOrNull("progress")) }

    /** The Libraries with an audiobook, by name. */
    fun audiobookLibraries(db: Db): List<LibrarySummary> = db.query(
        """
        SELECT l.id, l.name FROM libraries l
        WHERE EXISTS (
            SELECT 1 FROM books b JOIN book_files f ON f.book_id = b.id
            WHERE b.library_id = l.id AND f.file_type IN (${FileTypes.audiobookSql}) AND f.file_role != 'supplement'
        )
        ORDER BY l.name COLLATE NOCASE
        """,
    ) { LibrarySummary(it.long("id"), it.string("name")) }

    /**
     * A Library's audiobooks: its Books in the order the Library shows them
     * (sort, the one picked on this device, or else the user's saved one),
     * and each Book's audiobooks in its order of Files. A Book without one
     * isn't listed.
     */
    fun audiobooks(db: Db, libraryId: Long, sort: String? = null): List<CarAudiobook> {
        val books = books(db, libraryId, LibraryFilter(fileTypes = FileTypes.audiobooks), sort)
        if (books.isEmpty()) return emptyList()
        val files = db.query(
            """
            WITH $LISTENED
            SELECT l.*, ${progressSql("l.file_id")} FROM listened l JOIN books b ON b.id = l.book_id
            WHERE b.library_id = ?
            ORDER BY l.book_id, l.position
            """,
            libraryId,
        ) { audiobook(it, "", "", it.doubleOrNull("progress")) }
        val byBook = files.groupBy { it.bookId }
        return books.flatMap { book -> byBook[book.id].orEmpty().map { it.copy(title = book.title, authors = book.authors) } }
    }

    /**
     * What the Libraries item lists: the Libraries with audiobooks, or, with
     * only one, its audiobooks. sort gives a Library's order picked on this
     * device.
     */
    fun libraries(db: Db, sort: (Long) -> String?): List<CarRow> {
        val libraries = audiobookLibraries(db)
        val only = libraries.singleOrNull() ?: return libraries.map(CarRow::Library)
        return audiobooks(db, only.id, sort(only.id)).map(CarRow::Audiobook)
    }

    /** The audiobook File fileId, supplements too, as its rows list it; null for one that isn't an audiobook here. */
    fun audiobook(db: Db, fileId: Long): CarAudiobook? = db.first(
        """
        SELECT f.id AS file_id, f.book_id, f.cover_version, f.display_name, f.file_role, b.title, b.authors,
            (SELECT COUNT(*) FROM book_files g
             WHERE g.book_id = f.book_id AND g.file_type IN (${FileTypes.audiobookSql}) AND g.file_role != 'supplement') AS audiobooks,
            ${progressSql("f.id")}
        FROM book_files f JOIN books b ON b.id = f.book_id
        WHERE f.id = ? AND f.file_type IN (${FileTypes.audiobookSql}) AND ${openableFile("f")}
        """,
        fileId,
    ) { audiobook(it, it.string("title"), it.string("authors"), it.doubleOrNull("progress")) }

    /** The Library libraryId, when it has an audiobook. */
    fun library(db: Db, libraryId: Long): LibrarySummary? = audiobookLibraries(db).firstOrNull { it.id == libraryId }

    /**
     * The audiobook a spoken title names, as "play Hyperion" by voice in the
     * car: the first Book search finds with an audiobook, and of its
     * audiobooks the one its Listen button plays. Null for none.
     */
    fun spoken(db: Db, query: String): CarAudiobook? {
        for (book in search(db, query).books) {
            val found = db.first(
                """
                WITH $LISTENED
                SELECT l.*, b.title, b.authors FROM listened l JOIN books b ON b.id = l.book_id
                WHERE l.book_id = ? ORDER BY l.touched DESC, l.position LIMIT 1
                """,
                book.id,
            ) { audiobook(it, it.string("title"), it.string("authors"), null) }
            if (found != null) return found
        }
        return null
    }
}
