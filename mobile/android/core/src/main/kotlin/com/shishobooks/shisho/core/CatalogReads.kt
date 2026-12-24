package com.shishobooks.shisho.core

import java.text.Collator
import java.util.Locale

/**
 * The SQL for the user's Reading Status of the Book in bookColumn, as the
 * server derives it (`reading.StatusExpr`): a Read-through underway, else To
 * Read, else Reference, else the latest ended one.
 */
fun statusExpression(bookColumn: String): String = """
    (CASE
        WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.book_id = $bookColumn AND rts.outcome = 'underway' AND NOT rts.paused) THEN 'currently_reading'
        WHEN EXISTS (SELECT 1 FROM read_throughs rts WHERE rts.book_id = $bookColumn AND rts.outcome = 'underway' AND rts.paused) THEN 'paused'
        WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.book_id = $bookColumn AND ubs.to_read_position IS NOT NULL) THEN 'to_read'
        WHEN EXISTS (SELECT 1 FROM user_books ubs WHERE ubs.book_id = $bookColumn AND ubs.reference) THEN 'reference'
        ELSE (
            SELECT CASE rts.outcome WHEN 'finished' THEN 'read' WHEN 'abandoned' THEN 'did_not_finish' END
            FROM read_throughs rts
            WHERE rts.book_id = $bookColumn AND rts.outcome != 'underway'
            ORDER BY rts.end_day IS NULL, rts.end_day DESC, rts.id DESC
            LIMIT 1
        )
    END)
"""

/**
 * The columns a [BookSummary] reads, for `books b`, its own reading included:
 * the Reading Status as the server derives it, the Rating, and how far through
 * the Book a Read-through underway is, the furthest place in its main Files.
 * This device's place comes from local_progress, not local_positions: the
 * player saves its place every few seconds, and lists run again only when the
 * percent they show changes. It isn't this device's while another device's
 * newer place is where the File opens (dropOutdatedProgress).
 */
internal val summarySql = """
    SELECT b.id, b.library_id, b.title, b.authors, b.cover_version, COALESCE(l.cover_aspect_ratio, 'book') AS aspect,
        ${statusExpression("b.id")} AS status,
        (SELECT rating FROM user_books WHERE book_id = b.id) AS rating,
        CASE WHEN EXISTS (SELECT 1 FROM read_throughs WHERE book_id = b.id AND outcome = 'underway') THEN (
            SELECT MAX(COALESCE(lp.percentage, rp.percentage)) FROM book_files f
            LEFT JOIN local_progress lp ON lp.file_id = f.id
            LEFT JOIN reading_positions rp ON rp.file_id = f.id
            WHERE f.book_id = b.id AND f.file_role = 'main'
        ) END AS progress
    FROM books b
    LEFT JOIN libraries l ON l.id = b.library_id
"""

private fun summary(row: Row) = BookSummary(
    id = row.long("id"), libraryId = row.long("library_id"), title = row.string("title"), authors = row.string("authors"),
    coverVersion = row.string("cover_version"), coverAspectRatio = row.string("aspect"), fileTypes = emptyList(),
    status = row.stringOrNull("status"), rating = row.intOrNull("rating"), progress = row.doubleOrNull("progress"),
)

/** The Books a query built on [summarySql] finds. */
internal fun summaries(db: Db, suffix: String, vararg arguments: Any?): List<BookSummary> {
    val books = db.query(summarySql + suffix, *arguments) { summary(it) }
    if (books.isEmpty()) return books
    val types = fileTypes(db, "WHERE f.book_id IN (${idList(books.map { it.id })})")
    return books.map { it.copy(fileTypes = types[it.id].orEmpty()) }
}

private fun summariesById(db: Db, ids: Collection<Long>): Map<Long, BookSummary> =
    if (ids.isEmpty()) emptyMap() else summaries(db, " WHERE b.id IN (${idList(ids)})").associateBy { it.id }

/** Books by id, as a grid shows them. */
fun bookSummaries(db: Db, ids: Collection<Long>): Map<Long, BookSummary> = summariesById(db, ids)

/** The main File Types of Books, in order, each once. */
private fun fileTypes(db: Db, suffix: String, vararg arguments: Any?): Map<Long, List<String>> =
    db.query("SELECT f.book_id, f.file_type FROM book_files f $suffix AND f.file_role != 'supplement' ORDER BY f.book_id, f.position", *arguments) {
        it.long(0) to it.string(1)
    }.groupBy({ it.first }, { it.second }).mapValues { it.value.distinct() }

// The Library

/**
 * A Library's tag namespaces, in its order, or for every Library at once,
 * each namespace any of them lists, once ([TagNamespaces.merged]).
 */
fun tagNamespaces(db: Db, libraryId: Long?): List<String> =
    if (libraryId != null) {
        names(db.first("SELECT tag_namespaces FROM libraries WHERE id = ?", libraryId) { it.string(0) })
    } else {
        TagNamespaces.merged(db.query("SELECT tag_namespaces FROM libraries ORDER BY name COLLATE NOCASE, id") { names(it.string(0)) })
    }

/** Every Library's tag namespaces, by Library. */
private fun tagNamespacesByLibrary(db: Db): Map<Long, List<String>> =
    db.query("SELECT id, tag_namespaces FROM libraries") { it.long(0) to names(it.string(1)) }.toMap()

fun libraries(db: Db): List<LibrarySummary> =
    db.query("SELECT id, name FROM libraries ORDER BY name COLLATE NOCASE") { LibrarySummary(it.long(0), it.string(1)) }

/**
 * The sort the user saved on the web for libraryId, in the sort parameter
 * form; empty is newest first. All Libraries, a null libraryId, has the
 * default Library's, or one every Library shares.
 */
fun savedSort(db: Db, libraryId: Long?): String {
    val id = libraryId ?: defaultLibrary(db)
    if (id != null) return db.first("SELECT sort_spec FROM libraries WHERE id = ?", id) { it.string(0) } ?: ""
    return db.query("SELECT DISTINCT sort_spec FROM libraries") { it.string(0) }.singleOrNull() ?: ""
}

/**
 * The Books of libraryId, or of every Library, in the user's saved sort for
 * it, as the web app shows them. filter narrows them as the web gallery's
 * filters do, and sort, in the sort parameter form, replaces the saved sort
 * when it's set.
 */
fun books(db: Db, libraryId: Long?, filter: LibraryFilter = LibraryFilter(), sort: String? = null): List<BookSummary> {
    val (conditions, arguments) = conditions(libraryId, filter)
    val where = if (conditions.isEmpty()) "" else " WHERE " + conditions.joinToString(" AND ")
    val rows = db.query(summarySql + where + " ORDER BY " + LibrarySort.orderBy(sort ?: savedSort(db, libraryId)), *arguments.toTypedArray()) { summary(it) }
    val types = if (libraryId != null) {
        fileTypes(db, "JOIN books b ON b.id = f.book_id WHERE b.library_id = ?", libraryId)
    } else {
        fileTypes(db, "WHERE 1")
    }
    return rows.map { it.copy(fileTypes = types[it.id].orEmpty()) }
}

private fun conditions(libraryId: Long?, filter: LibraryFilter): Pair<List<String>, List<Any>> {
    val sql = mutableListOf<String>()
    val arguments = mutableListOf<Any>()
    fun marks(values: Set<String>) = values.joinToString(",") { "?" }
    if (libraryId != null) {
        sql += "b.library_id = ?"
        arguments += libraryId
    }
    if (filter.statuses.isNotEmpty()) {
        sql += "COALESCE(${statusExpression("b.id")}, 'none') IN (${marks(filter.statuses)})"
        arguments.addAll(filter.statuses.sorted())
    }
    filter.minRating?.let {
        sql += "(SELECT rating FROM user_books WHERE book_id = b.id) >= ?"
        arguments += it
    }
    filter.maxRating?.let {
        sql += "(SELECT rating FROM user_books WHERE book_id = b.id) <= ?"
        arguments += it
    }
    if (filter.fileTypes.isNotEmpty()) {
        sql += "EXISTS (SELECT 1 FROM book_files WHERE book_id = b.id AND file_type IN (${marks(filter.fileTypes)}))"
        arguments.addAll(filter.fileTypes.sorted())
    }
    if (filter.genres.isNotEmpty()) {
        sql += "EXISTS (SELECT 1 FROM book_genres WHERE book_id = b.id AND name COLLATE NOCASE IN (${marks(filter.genres)}))"
        arguments.addAll(filter.genres.sorted())
    }
    if (filter.tags.isNotEmpty()) {
        sql += "EXISTS (SELECT 1 FROM book_tags WHERE book_id = b.id AND name COLLATE NOCASE IN (${marks(filter.tags)}))"
        arguments.addAll(filter.tags.sorted())
    }
    filter.language?.let {
        // The tag or any variant of it ("en" takes in "en-US"), as the
        // server's filter matches.
        sql += "EXISTS (SELECT 1 FROM book_files WHERE book_id = b.id AND (language = ? OR language LIKE ?))"
        arguments += it
        arguments += "$it-%"
    }
    if (filter.downloaded) {
        sql += "EXISTS (SELECT 1 FROM downloads d JOIN book_files f ON f.id = d.file_id WHERE f.book_id = b.id AND (d.state = 'done' OR d.replacing))"
    }
    return sql to arguments
}

fun filterOptions(db: Db, libraryId: Long?): FilterOptions {
    val books = if (libraryId != null) "SELECT id FROM books WHERE library_id = $libraryId" else "SELECT id FROM books"
    return FilterOptions(
        fileTypes = db.query("SELECT DISTINCT file_type FROM book_files WHERE book_id IN ($books) ORDER BY file_type") { it.string(0) },
        genres = db.query(
            """
            SELECT name, COUNT(DISTINCT book_id) AS count FROM book_genres WHERE book_id IN ($books)
            GROUP BY name COLLATE NOCASE ORDER BY count DESC, name COLLATE NOCASE
            """,
        ) { FilterOption(it.string("name"), it.int("count")) },
        tags = tagOptions(db, books),
        languages = languageOptions(
            db.query("SELECT DISTINCT language FROM book_files WHERE language IS NOT NULL AND book_id IN ($books) ORDER BY language") { it.string(0) },
        ),
        tagNamespaces = tagNamespaces(db, libraryId),
    )
}

/**
 * The tags the Books have, each split by the namespaces of the Libraries that
 * have it, with how many Books have each, most first, as the web's pickers
 * list them.
 */
private fun tagOptions(db: Db, books: String): List<FilterOption> {
    class Tag(val libraryId: Long, val name: String, val count: Int)

    val namespaces = tagNamespacesByLibrary(db)
    val tags = db.query(
        """
        SELECT t.name, b.library_id, COUNT(DISTINCT t.book_id) AS count
        FROM book_tags t JOIN books b ON b.id = t.book_id WHERE t.book_id IN ($books)
        GROUP BY t.name COLLATE NOCASE, b.library_id ORDER BY t.name COLLATE NOCASE, b.library_id
        """,
    ) { Tag(it.long("library_id"), it.string("name"), it.int("count")) }
    return tags.groupBy { nocase(it.name) }.values.map { same ->
        val splits = same.map { TagNamespaces.split(it.name, namespaces[it.libraryId].orEmpty()) }
        FilterOption(
            name = same.first().name,
            // Each Book is in one Library, so the counts add up.
            count = same.sumOf { it.count },
            // A namespace one Library spells in other letters is the same.
            namespaces = splits.map { it.namespace }.distinctBy { it?.let(::nocase) },
            shownName = splits.firstOrNull { it.namespace != null }?.name,
        )
    }.sortedWith(compareByDescending<FilterOption> { it.count }.thenBy { nocase(it.name) })
}

/**
 * The languages to offer from the tags the Files have, as the web's filter
 * groups them: none for a single tag; a bare tag ("en") takes in its variants
 * ("en-US"), and without one each variant is its own; in order of their names.
 */
fun languageOptions(tags: List<String>): List<String> {
    if (tags.size < 2) return emptyList()
    val options = tags.groupBy { it.substringBefore('-') }.flatMap { (base, variants) -> if (base in variants) listOf(base) else variants }
    return options.sortedWith(compareBy(Collator.getInstance()) { languageName(it) })
}

/** A BCP 47 tag's name in the device's language, such as "French (Canada)". */
fun languageName(tag: String): String = Locale.forLanguageTag(tag).displayName.ifEmpty { tag }

// A Book

fun book(db: Db, id: Long): BookDetail? {
    val summary = summaries(db, " WHERE b.id = ?", id).firstOrNull() ?: return null
    val narrators = db.query("SELECT file_id, person_id, name FROM book_narrators WHERE book_id = ? ORDER BY file_id, position", id) {
        it.long(0) to BookDetail.Narrator(it.long(1), it.string(2))
    }.groupBy({ it.first }, { it.second })
    val files = db.query(
        """
        SELECT f.*,
            -- This device's place while it's where the File opens, as the
            -- covers show it (dropOutdatedProgress), but exactly, not to the
            -- whole percent.
            COALESCE(
                (SELECT l.percentage FROM local_positions l JOIN local_progress lp ON lp.file_id = l.file_id WHERE l.file_id = f.id),
                (SELECT percentage FROM reading_positions WHERE file_id = f.id)
            ) AS progress
        FROM book_files f WHERE f.book_id = ? ORDER BY f.position
        """,
        id,
    ) { file(it, narrators[it.long("id")].orEmpty()) }
    return db.first("SELECT subtitle, description FROM books WHERE id = ?", id) { it.stringOrNull(0) to it.stringOrNull(1) }?.let { (subtitle, description) ->
        BookDetail(
            summary = summary, subtitle = subtitle, description = description,
            authors = db.query("SELECT person_id, name, role FROM book_authors WHERE book_id = ? ORDER BY position", id) {
                BookDetail.Author(it.long("person_id"), it.string("name"), it.stringOrNull("role"))
            },
            series = db.query("SELECT series_id, name, number, number_end FROM book_series WHERE book_id = ? ORDER BY position", id) {
                BookDetail.Series(it.long("series_id"), it.string("name"), it.doubleOrNull("number"), it.doubleOrNull("number_end"))
            },
            files = files,
            genres = db.query("SELECT genre_id, name FROM book_genres WHERE book_id = ? ORDER BY position", id) { BookDetail.Named(it.long(0), it.string(1)) },
            tags = db.query("SELECT tag_id, name FROM book_tags WHERE book_id = ? ORDER BY position", id) { BookDetail.Named(it.long(0), it.string(1)) },
            publishedYear = files.filter { it.releaseDate != null }.maxByOrNull { it.id }?.releaseDate?.let(Format::year),
            tagNamespaces = tagNamespaces(db, summary.libraryId),
        )
    }
}

private fun file(row: Row, narrators: List<BookDetail.Narrator>) = BookDetail.File(
    id = row.long("id"), fileType = row.string("file_type"), fileRole = row.string("file_role"), sizeBytes = row.long("size_bytes"),
    displayName = row.string("display_name"), coverVersion = row.string("cover_version"), narrators = narrators,
    durationSeconds = row.doubleOrNull("duration_seconds"), publisherId = row.longOrNull("publisher_id"),
    publisher = row.stringOrNull("publisher"), identifiers = fromJson(row.string("identifiers"), BookDetail.Identifier.serializer()),
    pageCount = row.longOrNull("page_count"), wordCount = row.longOrNull("word_count"), releaseDate = row.stringOrNull("release_date"),
    codec = row.stringOrNull("codec"), bitrate = row.longOrNull("bitrate"), language = row.stringOrNull("language"),
    abridged = row.booleanOrNull("abridged"), url = row.stringOrNull("url"), readingDirection = row.stringOrNull("reading_direction"),
    filepath = row.string("filepath"), modifiedAt = row.doubleOrNull("file_modified_at"), addedAt = row.doubleOrNull("created_at"),
    progress = row.doubleOrNull("progress"), requires = names(row.stringOrNull("requires")), tracks = TrackList.decode(row.stringOrNull("tracks")),
)

/**
 * The File's chapters in the order of its table of contents, which is the
 * order the server sends them in, each with its depth.
 */
fun fileChapters(db: Db, fileId: Long): List<FileChapter> {
    val depths = mutableMapOf<Long, Int>()
    return db.query("SELECT chapter_id, parent_id, title, start_ms, start_page FROM book_file_chapters WHERE file_id = ? ORDER BY position", fileId) { row ->
        val depth = row.longOrNull("parent_id")?.let { depths[it] }?.let { it + 1 } ?: 0
        depths[row.long("chapter_id")] = depth
        FileChapter(row.long("chapter_id"), row.string("title"), depth, row.longOrNull("start_ms")?.let { it / 1000.0 }, row.longOrNull("start_page"))
    }
}

fun standing(db: Db, bookId: Long): BookStanding =
    db.first("WITH book(id) AS (SELECT ?) SELECT ${statusExpression("book.id")} AS status, (SELECT rating FROM user_books WHERE book_id = book.id) AS rating FROM book", bookId) {
        BookStanding(it.stringOrNull("status"), it.intOrNull("rating"))
    } ?: BookStanding(null, null)

// Series, Persons, Genres, Tags, and Publishers

/**
 * Each Publisher roots matches as rid, with itself and every Publisher under
 * it as id, and each of their Books as publisher_books, for a statement to
 * begin with. A Publisher names the Books it or its sub-publishers published a
 * File of, as the web counts it. Only the trees asked for are built, since
 * Search asks for a few. UNION stops at a Publisher already seen, so a loop in
 * the tree can't run forever.
 */
private fun publisherTrees(roots: String): String = """
    WITH RECURSIVE publisher_tree(rid, id) AS (
        SELECT id, id FROM publishers WHERE $roots
        UNION SELECT t.rid, p.id FROM publishers p JOIN publisher_tree t ON p.parent_id = t.id
    ),
    publisher_books(rid, book_id, ord) AS (
        SELECT DISTINCT t.rid, f.book_id, 0 FROM publisher_tree t JOIN book_files f ON f.publisher_id = t.id
    )
"""

/**
 * The Series, Persons, Genres, Tags, or Publishers of libraryId, or of every
 * Library, by sort name, each with how many Books name it. Those no Book names
 * are left out unless keepEmpty, as a Publisher's page lists every child.
 */
fun resources(db: Db, kind: ResourceKind, libraryId: Long? = null, ids: Collection<Long>? = null, keepEmpty: Boolean = false): List<ResourceSummary> {
    val conditions = listOfNotNull(libraryId?.let { "library_id = $it" }, ids?.let { "id IN (${idList(it)})" })
    val where = if (conditions.isEmpty()) "1" else conditions.joinToString(" AND ")
    val publisher = kind == ResourceKind.Publisher
    val person = kind == ResourceKind.Person
    val with = if (publisher) publisherTrees(where) else ""
    // Each kind's Books, in the order its covers show.
    val books = when (kind) {
        ResourceKind.Series -> "SELECT series_id AS rid, book_id, COALESCE(number, 1e9) AS ord FROM book_series"
        ResourceKind.Person -> "SELECT person_id AS rid, book_id, 0 AS ord FROM book_authors UNION SELECT person_id, book_id, 1 FROM book_narrators"
        ResourceKind.Genre -> "SELECT genre_id AS rid, book_id, 0 AS ord FROM book_genres"
        ResourceKind.Tag -> "SELECT tag_id AS rid, book_id, 0 AS ord FROM book_tags"
        ResourceKind.Publisher -> "SELECT rid, book_id, ord FROM publisher_books"
    }
    val namespaces = if (kind == ResourceKind.Tag) tagNamespacesByLibrary(db) else emptyMap()
    val items = db.query(
        """
        $with
        SELECT r.id, r.library_id, r.name, r.sort_name, r.aliases,
            (SELECT COUNT(DISTINCT j.book_id) FROM ($books) j WHERE j.rid = r.id) AS book_count,
            ${if (person) "(SELECT COUNT(DISTINCT book_id) FROM book_authors WHERE person_id = r.id)" else "0"} AS authored,
            ${if (person) "(SELECT COUNT(DISTINCT file_id) FROM book_narrators WHERE person_id = r.id)" else "0"} AS narrated,
            ${if (publisher) "(SELECT COUNT(*) FROM publisher_tree t WHERE t.rid = r.id AND t.id != r.id)" else "0"} AS sub_publishers,
            ${if (publisher) "(SELECT COUNT(*) FROM publisher_tree t JOIN book_files f ON f.publisher_id = t.id WHERE t.rid = r.id)" else "0"} AS file_count,
            ${if (publisher) "(SELECT COUNT(*) FROM book_files WHERE publisher_id = r.id)" else "0"} AS own_files,
            ${if (publisher) "(SELECT name FROM publishers WHERE id = r.parent_id)" else "NULL"} AS parent_name
        FROM ${kind.table} r WHERE $where ORDER BY r.sort_name COLLATE NOCASE, r.id
        """,
    ) { row ->
        val name = row.string("name")
        val sortName = row.string("sort_name")
        val split = TagNamespaces.split(name, namespaces[row.long("library_id")].orEmpty())
        ResourceSummary(
            id = row.long("id"), name = name, namespace = split.namespace, shownName = split.name, bookCount = row.int("book_count"),
            detail = (listOf(sortName).filter { person && it != name } + names(row.string("aliases"))).joinToString(", "),
            parentName = row.stringOrNull("parent_name"), authoredCount = row.int("authored"), narratedCount = row.int("narrated"),
            subPublisherCount = row.int("sub_publishers"), fileCount = row.int("file_count"),
            subPublisherFileCount = row.int("file_count") - row.int("own_files"),
        )
        // A resource no Book names yet, before its Books arrive, isn't worth a row.
    }.filter { keepEmpty || it.bookCount > 0 }
    if (items.isEmpty()) return items

    // Up to three covers each, in one query.
    val previews = db.query(
        """
        $with
        SELECT rid, book_id FROM (
            SELECT j.rid, j.book_id, ROW_NUMBER() OVER (PARTITION BY j.rid ORDER BY MIN(j.ord), j.book_id) AS n
            FROM ($books) j JOIN books b ON b.id = j.book_id
            WHERE j.rid IN (${idList(items.map { it.id })})
            GROUP BY j.rid, j.book_id
        ) WHERE n <= 3 ORDER BY rid, n
        """,
    ) { it.long(0) to it.long(1) }
    val byId = summariesById(db, previews.map { it.second }.toSet())
    val byResource = previews.groupBy({ it.first }, { byId[it.second] })
    return items.map { it.copy(previews = byResource[it.id].orEmpty().filterNotNull()) }
}

fun resource(db: Db, kind: ResourceKind, id: Long): ResourceDetail? {
    class Found(val libraryId: Long, val name: String, val description: String?, val aliases: List<String>)

    val found = db.first("SELECT library_id, name, description, aliases FROM ${kind.table} WHERE id = ?", id) {
        Found(it.long(0), it.string(1), it.stringOrNull(2), names(it.string(3)))
    } ?: return null
    val split = if (kind == ResourceKind.Tag) TagNamespaces.split(found.name, tagNamespaces(db, found.libraryId)) else SplitTag(null, found.name)
    val detail = ResourceDetail(kind, id, found.name, found.description, found.aliases, namespace = split.namespace, shownName = split.name)
    return when (kind) {
        ResourceKind.Person -> detail.copy(
            narratedFiles = db.first("SELECT COUNT(DISTINCT file_id) FROM book_narrators WHERE person_id = ?", id) { it.int(0) } ?: 0,
        )
        ResourceKind.Publisher -> {
            val own = resources(db, kind, ids = listOf(id), keepEmpty = true).firstOrNull()
            val children = db.longs("SELECT id FROM publishers WHERE parent_id = ? AND id != ?", id, id)
            detail.copy(
                // The server keeps the tree free of loops; the depth bound
                // keeps one sent anyway from running forever.
                ancestors = db.query(
                    """
                    WITH RECURSIVE up(id, depth) AS (
                        SELECT parent_id, 1 FROM publishers WHERE id = ? AND parent_id IS NOT NULL
                        UNION SELECT p.parent_id, u.depth + 1 FROM publishers p JOIN up u ON p.id = u.id
                        WHERE p.parent_id IS NOT NULL AND u.depth < 64
                    )
                    SELECT p.id, p.name FROM up u JOIN publishers p ON p.id = u.id WHERE p.id != ? GROUP BY p.id ORDER BY MAX(u.depth) DESC
                    """,
                    id, id,
                ) { ResourceLink(it.long(0), it.string(1)) },
                children = if (children.isEmpty()) emptyList() else resources(db, kind, ids = children, keepEmpty = true),
                fileCount = own?.fileCount ?: 0,
                subPublisherFileCount = own?.subPublisherFileCount ?: 0,
            )
        }
        else -> detail
    }
}

/**
 * The Books naming a resource: a Series' in its order, a Person's authored
 * ones (narrated is false) or narrated ones, and a Genre's or Tag's in the
 * Library's sort.
 */
fun resourceBooks(db: Db, kind: ResourceKind, id: Long, narrated: Boolean = false, limit: Int? = null): List<BookSummary> {
    var order = LibrarySort.orderBy("")
    val filter = when (kind) {
        ResourceKind.Series -> {
            fun membership(value: String) = "(SELECT $value FROM book_series WHERE book_id = b.id AND series_id = $id ORDER BY position LIMIT 1)"
            order = "${membership("number")} IS NULL, ${membership("number")}, ${membership("COALESCE(number_end, number)")}, b.sort_title COLLATE ${UintCollation.NAME}, b.id"
            "book_series WHERE series_id"
        }
        ResourceKind.Person -> if (narrated) "book_narrators WHERE person_id" else "book_authors WHERE person_id"
        ResourceKind.Genre -> "book_genres WHERE genre_id"
        ResourceKind.Tag -> "book_tags WHERE tag_id"
        // A Publisher's page lists its Files (publisherFiles), since a
        // publisher belongs to a File.
        ResourceKind.Publisher -> return emptyList()
    }
    return summaries(db, " WHERE b.id IN (SELECT book_id FROM $filter = ?) ORDER BY $order" + (limit?.let { " LIMIT $it" } ?: ""), id)
}

/**
 * The Files of a Publisher and its sub-publishers, by where they sit on disk,
 * as the web's Publisher page lists them.
 */
fun publisherFiles(db: Db, id: Long): List<ResourceFile> {
    val tree = publisherTrees("id = $id")
    val mine = "f.publisher_id IN (SELECT id FROM publisher_tree)"
    val books = summariesById(db, db.longs("$tree SELECT DISTINCT f.book_id FROM book_files f WHERE $mine"))
    return db.query("$tree SELECT f.* FROM book_files f WHERE $mine ORDER BY f.filepath, f.id") { row ->
        books[row.long("book_id")]?.let { book ->
            ResourceFile(
                id = row.long("id"), book = book, fileType = row.string("file_type"), displayName = row.string("display_name"),
                coverVersion = row.string("cover_version"), durationSeconds = row.doubleOrNull("duration_seconds"),
                pageCount = row.longOrNull("page_count"), wordCount = row.longOrNull("word_count"),
            )
        }
    }.filterNotNull()
}

/** The Series Number each Book has in seriesId, for the Series page's badges. */
fun seriesNumbers(db: Db, seriesId: Long): Map<Long, String> =
    db.query("SELECT book_id, number, number_end FROM book_series WHERE series_id = ? AND number IS NOT NULL", seriesId) {
        it.long("book_id") to Format.seriesRange(it.double("number"), it.doubleOrNull("number_end"))
    }.toMap()

// Lists

fun lists(db: Db): List<ListSummary> = db.query(
    """
    SELECT l.id, l.local_id, l.name, l.description, l.permission, l.owner_name, l.shares,
        (SELECT COUNT(*) FROM list_books lb JOIN books b ON b.id = lb.book_id WHERE lb.list_id = l.id) AS book_count
    FROM lists l ORDER BY l.permission != 'owner', l.name COLLATE NOCASE, l.id
    """,
) {
    ListSummary(
        id = it.long("id"), name = it.string("name"), localId = it.stringOrNull("local_id"), description = it.stringOrNull("description"),
        permission = it.string("permission"),
        ownerName = it.string("owner_name"), bookCount = it.int("book_count"), shares = fromJson(it.string("shares"), ListShare.serializer()),
    )
}

fun list(db: Db, id: Long): ListSummary? = lists(db).firstOrNull { it.id == id }

/**
 * A List's Books the device has, in the List's default sort, as the web app
 * shows them.
 */
fun listBooks(db: Db, listId: Long, limit: Int? = null): List<BookSummary> {
    val sort = db.first("SELECT default_sort FROM lists WHERE id = ?", listId) { it.string(0) } ?: ""
    val direction = if (sort.endsWith("asc")) "ASC" else "DESC"
    val order = when (sort) {
        "manual" -> listBookOrder("lb")
        "added_at_asc" -> "lb.added_at ASC"
        "title_asc", "title_desc" -> "b.sort_title COLLATE ${UintCollation.NAME} $direction"
        "author_asc", "author_desc" -> {
            val author = "(SELECT sort_name FROM book_authors WHERE book_id = b.id ORDER BY position LIMIT 1)"
            "$author IS NULL, $author COLLATE NOCASE $direction"
        }
        "rating_asc", "rating_desc" -> {
            val rating = "(SELECT rating FROM user_books WHERE book_id = b.id)"
            "$rating IS NULL, $rating $direction"
        }
        "date_finished_asc", "date_finished_desc" -> {
            val finished = "(SELECT MAX(end_day) FROM read_throughs WHERE book_id = b.id AND outcome = 'finished')"
            "$finished IS NULL, $finished $direction"
        }
        "reading_status_asc", "reading_status_desc" -> "${LibrarySort.statusRank("b.id")} $direction"
        else -> "lb.added_at DESC"
    }
    return listBooks(db, listId, order, limit)
}

/** Books the sort ties keep the List's order. */
private fun listBooks(db: Db, listId: Long, order: String, limit: Int?): List<BookSummary> {
    val tied = if (order == listBookOrder("lb")) order else "$order, ${listBookOrder("lb")}"
    return summaries(db, " JOIN list_books lb ON lb.book_id = b.id AND lb.list_id = ? ORDER BY $tied" + (limit?.let { " LIMIT $it" } ?: ""), listId)
}

// Related

fun related(db: Db, bookId: Long): BookRelated? {
    val libraryId = db.first("SELECT library_id FROM books WHERE id = ?", bookId) { it.long(0) } ?: return null
    // Each group lists at most this many and counts the rest, so a List or To
    // Read of thousands costs no more than it shows.
    val limit = BookRelated.MAX_BOOKS
    val series = db.query("SELECT series_id, name FROM book_series WHERE book_id = ? ORDER BY position", bookId) { it.long(0) to it.string(1) }.map { (id, name) ->
        val books = resourceBooks(db, ResourceKind.Series, id, limit = limit)
        val numbers = db.query(
            """
            SELECT bs.book_id, bs.number, bs.number_end, bs.unit,
                EXISTS (SELECT 1 FROM book_files f WHERE f.book_id = bs.book_id AND f.file_type = 'cbz') AS comic
            FROM book_series bs WHERE bs.series_id = ? AND bs.number IS NOT NULL AND bs.book_id IN (${idList(books.map { it.id })})
            """,
            id,
        ) {
            it.long("book_id") to BookRelated.Meta.Number(
                Format.seriesRange(it.double("number"), it.doubleOrNull("number_end")), it.stringOrNull("unit"), it.boolean("comic"),
            )
        }.toMap()
        BookRelated.Group(
            BookRelated.Source.Series(id, name),
            count(db, "SELECT COUNT(DISTINCT bs.book_id) FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE bs.series_id = ?", id),
            books.map { BookRelated.Line(it, numbers[it.id]) },
        )
    }
    return BookRelated(series, relatedAuthor(db, bookId, libraryId, limit), relatedLists(db, bookId, limit))
}

/**
 * The first author's Books in this Library, oldest first and undated last,
 * then in series order, then by title, so the list stays put as the reader
 * goes from Book to Book.
 */
private fun relatedAuthor(db: Db, bookId: Long, libraryId: Long, limit: Int): BookRelated.Group? {
    val (personId, name) = db.first("SELECT person_id, name FROM book_authors WHERE book_id = ? ORDER BY position LIMIT 1", bookId) {
        it.long(0) to it.string(1)
    } ?: return null
    val mine = "b.library_id = ? AND b.id IN (SELECT book_id FROM book_authors WHERE person_id = ?)"
    val total = count(db, "SELECT COUNT(*) FROM books b WHERE $mine", libraryId, personId)
    if (total < 2) return null
    val released = "(SELECT MAX(release_date) FROM book_files WHERE book_id = b.id)"
    val number = "(SELECT number FROM book_series WHERE book_id = b.id ORDER BY position LIMIT 1)"
    val books = summaries(
        db, " WHERE $mine ORDER BY $released IS NULL, $released, $number IS NULL, $number, b.title COLLATE ${UintCollation.NAME}, b.id LIMIT $limit", libraryId, personId,
    )
    val years = db.query(
        "SELECT book_id, MAX(release_date) FROM book_files WHERE book_id IN (${idList(books.map { it.id })}) AND release_date IS NOT NULL GROUP BY book_id",
    ) { it.long(0) to Format.year(it.string(1)) }.toMap()
    return BookRelated.Group(
        BookRelated.Source.Person(personId, name), total, books.map { book -> BookRelated.Line(book, years[book.id]?.let { BookRelated.Meta.Year(it) }) },
    )
}

private fun relatedLists(db: Db, bookId: Long, limit: Int): List<BookRelated.Group> {
    class Found(val id: Long, val localId: String?, val name: String, val ordered: Boolean)

    // To Read, numbered by place, when this Book is on it.
    val queued = " JOIN user_books tr ON tr.book_id = b.id WHERE tr.to_read_position IS NOT NULL"
    val toRead = if (db.first("SELECT to_read_position FROM user_books WHERE book_id = ?", bookId) { it.longOrNull("to_read_position") } != null) {
        val books = summaries(db, "$queued ORDER BY tr.to_read_position, b.id LIMIT $limit")
        listOf(
            BookRelated.Group(
                BookRelated.Source.ToRead, count(db, "SELECT COUNT(*) FROM books b$queued"),
                books.mapIndexed { index, book -> BookRelated.Line(book, BookRelated.Meta.Place(index + 1L)) },
            ),
        )
    } else {
        emptyList()
    }
    val lists = db.query(
        """
        SELECT l.id, l.local_id, l.name, l.is_ordered FROM lists l WHERE l.id IN (SELECT list_id FROM list_books WHERE book_id = ?)
        ORDER BY l.name COLLATE NOCASE, l.id
        """,
        bookId,
    ) { Found(it.long("id"), it.stringOrNull("local_id"), it.string("name"), it.boolean("is_ordered")) }
    return toRead + lists.map { list ->
        // An ordered List reads in its own order and numbers each Book by its
        // place, whatever its default sort, as on the web.
        val books = if (list.ordered) listBooks(db, list.id, listBookOrder("lb"), limit) else listBooks(db, list.id, limit)
        val places = if (list.ordered) {
            db.query("SELECT book_id, sort_order FROM list_books WHERE list_id = ? AND sort_order IS NOT NULL", list.id) { it.long(0) to it.long(1) }.toMap()
        } else {
            emptyMap()
        }
        BookRelated.Group(
            BookRelated.Source.List(list.id, list.name, list.localId),
            count(db, "SELECT COUNT(*) FROM list_books lb JOIN books b ON b.id = lb.book_id WHERE lb.list_id = ?", list.id),
            books.map { book -> BookRelated.Line(book, places[book.id]?.let { BookRelated.Meta.Place(it) }) },
        )
    }
}

private fun count(db: Db, sql: String, vararg arguments: Any?): Int = db.first(sql, *arguments) { it.int(0) } ?: 0

// Search

/**
 * The ids of kind in libraryId, or every Library, whose search index matches
 * text, as the web's lists search: none when there's nothing to search for.
 */
fun resourceMatches(db: Db, kind: ResourceKind, text: String, libraryId: Long?): Set<Long> {
    val query = searchQuery(text) ?: return emptySet()
    val library = libraryId?.let { " AND library_id = $it" } ?: ""
    return db.longs("SELECT ${kind.idColumn} FROM ${kind.index} WHERE ${kind.index} MATCH ?$library", query).toSet()
}

/**
 * The FTS5 query for what the user typed, made as the server makes it
 * (`search.BuildPrefixQuery`): the whole input as one phrase, so operators are
 * literal, matching words that start with its last word.
 */
fun searchQuery(input: String): String? {
    var text = input.trim().take(100)
    while (text.encodeToByteArray().size > 100) text = text.dropLast(1)
    if (text.isEmpty()) return null
    return "\"" + text.replace("\"", "\"\"") + "\"*"
}

/**
 * Searches the device's copy as the web's global search does: Books whose
 * identifier is exactly what was typed first, then the index in the server's
 * ranking, and Series, Persons, Genres, Tags, and Publishers.
 */
fun search(db: Db, text: String, libraryId: Long? = null, limit: Int = 50): SearchResults {
    val query = searchQuery(text) ?: return SearchResults()
    val library = libraryId?.let { " AND f.library_id = $it" } ?: ""

    // An identifier is one word, or an ISBN typed with spaces, so other
    // searches skip the scan of every File's identifiers.
    val value = text.trim().let { if (it.startsWith("ISBN", ignoreCase = true)) it.drop(4).removePrefix(":").trim() else it }
    val oneWord = !value.contains(' ') || value.all { it.isDigit() || it in " -xX" }
    val candidates = if (oneWord) identifierForms(text) else emptyList()
    val byIdentifier = if (candidates.isEmpty()) {
        emptyList()
    } else {
        db.longs(
            """
            SELECT DISTINCT f.book_id FROM book_files f, json_each(f.identifiers) j
            JOIN books b ON b.id = f.book_id
            WHERE json_extract(j.value, '$.value') IN (${candidates.joinToString(",") { "?" }})${libraryId?.let { " AND b.library_id = $it" } ?: ""}
            LIMIT $limit
            """,
            *candidates.toTypedArray(),
        )
    }
    val found = db.longs("SELECT f.book_id FROM books_fts f WHERE books_fts MATCH ?$library ORDER BY f.rank LIMIT $limit", query)
    val bookIds = (byIdentifier + found).distinct()
    val books = summariesById(db, bookIds)

    fun resource(kind: ResourceKind): List<ResourceSummary> {
        val ids = db.longs("SELECT f.${kind.idColumn} FROM ${kind.index} f WHERE ${kind.index} MATCH ?$library ORDER BY f.rank LIMIT 20", query)
        if (ids.isEmpty()) return emptyList()
        val all = resources(db, kind, libraryId, ids).associateBy { it.id }
        return ids.mapNotNull { all[it] }
    }
    return SearchResults(
        books = bookIds.mapNotNull { books[it] }, series = resource(ResourceKind.Series), persons = resource(ResourceKind.Person),
        genres = resource(ResourceKind.Genre), tags = resource(ResourceKind.Tag), publishers = resource(ResourceKind.Publisher),
    )
}

private val UUID_FORM = Regex("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")

/**
 * The forms an identifier is stored in that text could be, as the server's
 * `identifiers.CandidateForms` makes them: as typed, an ISBN without hyphens
 * or spaces, an ASIN in capitals, and a UUID without its urn prefix.
 */
fun identifierForms(text: String): List<String> {
    val value = text.trim()
    if (value.isEmpty()) return emptyList()
    val isbn = value.uppercase().removePrefix("ISBN:").removePrefix("ISBN").filter { it != '-' && it != ' ' }
    val upper = value.uppercase()
    val uuid = value.lowercase().removePrefix("urn:uuid:")
    return listOfNotNull(
        value,
        isbn.takeIf { (it.length == 10 || it.length == 13) && it.all { c -> c.isDigit() || c == 'X' } },
        upper.takeIf { it.length == 10 && it.all(Char::isLetterOrDigit) },
        uuid.takeIf { UUID_FORM.matches(it) },
    ).distinct()
}

// Covers

/**
 * Every cover the app shows, for downloading them all ahead of going offline:
 * each Book's, and each File's own, which its row and page show in place of
 * its Book's.
 */
fun coverKeys(db: Db): List<CoverKey> =
    db.query("SELECT id, cover_version FROM books WHERE cover_version != '' ORDER BY id") { CoverKey(CoverOwner.Book(it.long(0)), it.string(1)) } +
        db.query("SELECT id, cover_version FROM book_files WHERE cover_version != '' ORDER BY id") { CoverKey(CoverOwner.File(it.long(0)), it.string(1)) }

/**
 * The covers of every Download, the newest first, for keeping them with it:
 * each File's own, and its Book's. Failed ones count, since the Downloads tab
 * lists them.
 */
fun downloadCoverKeys(db: Db): List<CoverKey> = db.query(
    """
    SELECT f.id, f.cover_version, b.id, b.cover_version
    FROM downloads d JOIN book_files f ON f.id = d.file_id JOIN books b ON b.id = f.book_id
    ORDER BY d.requested_at DESC, d.file_id
    """,
) { listOf(CoverKey(CoverOwner.File(it.long(0)), it.string(1)), CoverKey(CoverOwner.Book(it.long(2)), it.string(3))) }
    .flatten().filter { it.version.isNotEmpty() }.distinct()
