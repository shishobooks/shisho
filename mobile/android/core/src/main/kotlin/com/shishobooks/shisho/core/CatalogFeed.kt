package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.FeedBook
import com.shishobooks.shisho.api.shishoapp.FeedEntry
import com.shishobooks.shisho.api.shishoapp.FeedKind
import com.shishobooks.shisho.api.shishoapp.FeedList
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import kotlin.math.abs
import kotlinx.serialization.builtins.ListSerializer

/** What applying feed entries touched, so the search index follows. */
internal class Touched {
    val books = mutableSetOf<Long>()
    val series = mutableSetOf<Long>()
    val persons = mutableSetOf<Long>()
    val genres = mutableSetOf<Long>()
    val tags = mutableSetOf<Long>()
    val publishers = mutableSetOf<Long>()

    /** What of the reading record's synced copy changed, so the layer over it is rebuilt. */
    val reading = LayerScope()
}

// Applying

/**
 * Applies one feed entry of any kind this version knows, noting what it
 * touched for the search index. Kinds it doesn't know are skipped (ADR 0023).
 */
internal fun applyEntry(db: Db, entry: FeedEntry, generation: Long, touched: Touched, ownDeviceId: String = "") {
    when (entry.kind) {
        FeedKind.Book -> {
            touched.books += entry.id
            // The Series it leaves keep its title in their search rows until
            // they're written again.
            touched.series += db.longs("SELECT series_id FROM book_series WHERE book_id = ?", entry.id)
            val book = entry.book
            if (entry.deleted) {
                db.execute("DELETE FROM books WHERE id = ?", entry.id)
            } else if (book != null) {
                upsertBook(db, book, generation)
            }
        }
        FeedKind.Library -> {
            val library = entry.library
            if (entry.deleted) {
                dropLibrary(db, entry.id)
            } else if (library != null) {
                db.execute(
                    """
                    INSERT INTO libraries (id, name, cover_aspect_ratio, sort_spec, tag_namespaces, generation) VALUES (?, ?, ?, ?, ?, ?)
                    ON CONFLICT (id) DO UPDATE SET name = excluded.name, cover_aspect_ratio = excluded.cover_aspect_ratio,
                        sort_spec = excluded.sort_spec, tag_namespaces = excluded.tag_namespaces, generation = excluded.generation
                    """,
                    library.id, library.name, library.coverAspectRatio.raw, library.sortSpec, namesJson(library.tagNamespaces), generation,
                )
            }
        }
        FeedKind.Series -> {
            applyResource(db, ResourceKind.Series, entry, generation, entry.series?.let { Resource(it.libraryId, it.name, it.sortName, it.description, null, it.aliases) })
            touched.series += entry.id
            // A Series' Books carry its aliases in their search row.
            touched.books += db.longs("SELECT book_id FROM book_series WHERE series_id = ?", entry.id)
        }
        FeedKind.Person -> {
            applyResource(db, ResourceKind.Person, entry, generation, entry.person?.let { Resource(it.libraryId, it.name, it.sortName, null, null, it.aliases) })
            touched.persons += entry.id
            touched.books += db.longs(
                "SELECT book_id FROM book_authors WHERE person_id = ? UNION SELECT book_id FROM book_narrators WHERE person_id = ?", entry.id, entry.id,
            )
        }
        FeedKind.Genre -> {
            applyResource(db, ResourceKind.Genre, entry, generation, entry.genre?.let { Resource(it.libraryId, it.name, it.name, null, null, it.aliases) })
            touched.genres += entry.id
        }
        FeedKind.Tag -> {
            applyResource(db, ResourceKind.Tag, entry, generation, entry.tag?.let { Resource(it.libraryId, it.name, it.name, null, null, it.aliases) })
            touched.tags += entry.id
        }
        FeedKind.Publisher -> {
            applyResource(db, ResourceKind.Publisher, entry, generation, entry.publisher?.let { Resource(it.libraryId, it.name, it.name, null, it.parentId, it.aliases) })
            touched.publishers += entry.id
        }
        FeedKind.BookLeft -> {
            // The Book moved out of this Library; one that has since arrived
            // in another Library stays.
            touched.books += entry.id
            touched.series += db.longs(
                "SELECT series_id FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE b.id = ? AND b.library_id = ?", entry.id, entry.libraryId,
            )
            db.execute("DELETE FROM books WHERE id = ? AND library_id = ?", entry.id, entry.libraryId)
        }
        FeedKind.ReadingPosition -> {
            // The server's place is known now, so what a Start or Add to To
            // Read reset here no longer comes back ([restorePlaces]).
            db.execute("DELETE FROM reset_saves WHERE file_id = ?", entry.id)
            val position = entry.readingPosition
            if (entry.deleted) {
                db.execute("DELETE FROM reading_positions WHERE file_id = ?", entry.id)
                // The server's place was reset, as by reading again on the
                // web: this device's synced place goes too, unless it has
                // moves still to send.
                db.execute(
                    """
                    DELETE FROM local_positions WHERE file_id = ? AND NOT EXISTS (
                        SELECT 1 FROM journal WHERE type = 'reading_position' AND file_id = ? AND held_for IS NULL)
                    """,
                    entry.id, entry.id,
                )
                dropLocalProgressWithoutPlace(db, entry.id)
                // An offer kept from the server's place is gone with it.
                resolveOffer(db, entry.id)
            } else if (position != null) {
                db.execute(
                    """
                    INSERT OR REPLACE INTO reading_positions
                        (file_id, seconds, cfi, page, percentage, occurred_at, device_id, device_name, source, generation)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
                    """,
                    position.fileId, position.seconds, position.cfi, position.page, position.percentage,
                    timestamp(position.occurredAt) ?: 0.0, position.deviceId, position.deviceName, position.source.raw, generation,
                )
                keepOffer(db, position, ownDeviceId)
            }
        }
        FeedKind.ReadThrough -> {
            val readThrough = entry.readThrough
            // The Read-through, and its Book before and after: a Book deleted
            // leaves its Read-throughs with none, and a deletion names none.
            touched.reading.readThroughs += entry.id
            db.first("SELECT book_id FROM synced_read_throughs WHERE id = ?", entry.id) { it.longOrNull(0) }?.let { touched.reading.books += it }
            readThrough?.bookId?.let {
                touched.reading.books += it
                confirmApplied(db, book = it, types = readThroughTypes)
            }
            if (entry.deleted) {
                db.execute("DELETE FROM synced_read_throughs WHERE id = ?", entry.id)
            } else if (readThrough != null) {
                db.execute(
                    """
                    INSERT INTO synced_read_throughs (id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title,
                        book_authors, generation, ended_seen_at, ended_seen_seq, finished_seen_at)
                    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CASE WHEN ? IN ('finished', 'abandoned') THEN ? END,
                        CASE WHEN ? IN ('finished', 'abandoned') THEN ? END, CASE WHEN ? = 'finished'
                            -- The first copy brings finishes from before this device.
                            AND NOT (SELECT starting_over AND first_copy FROM sync_state WHERE id = 1) THEN ? END)
                    ON CONFLICT (id) DO UPDATE SET book_id = excluded.book_id, begin_day = excluded.begin_day, end_day = excluded.end_day,
                        outcome = excluded.outcome, paused = excluded.paused, last_read_at = excluded.last_read_at,
                        book_title = excluded.book_title, book_authors = excluded.book_authors, generation = excluded.generation,
                        ended_seen_at = CASE WHEN synced_read_throughs.outcome = excluded.outcome
                            AND synced_read_throughs.end_day IS excluded.end_day THEN synced_read_throughs.ended_seen_at
                            ELSE excluded.ended_seen_at END,
                        ended_seen_seq = CASE WHEN ? THEN excluded.ended_seen_seq
                            WHEN synced_read_throughs.ended_seen_seq IS NOT NULL AND synced_read_throughs.outcome = excluded.outcome
                            AND synced_read_throughs.end_day IS excluded.end_day THEN synced_read_throughs.ended_seen_seq
                            ELSE excluded.ended_seen_seq END,
                        finished_seen_at = CASE WHEN synced_read_throughs.outcome = excluded.outcome
                            THEN synced_read_throughs.finished_seen_at
                            WHEN excluded.outcome = 'finished' THEN excluded.ended_seen_at END,
                        former_book_id = CASE WHEN excluded.book_id IS NULL
                            THEN COALESCE(synced_read_throughs.book_id, synced_read_throughs.former_book_id) END
                    """,
                    readThrough.id, readThrough.bookId, readThrough.beginDay, readThrough.endDay, readThrough.outcome.raw, readThrough.paused,
                    timestamp(readThrough.lastReadAt), readThrough.bookTitle,
                    readThrough.bookAuthors.takeIf { it.isNotEmpty() }?.let(::namesJson), generation,
                    // Where the feed last changed its end, or, from a server
                    // before it said so, the entry's place: its end changed
                    // there or before. A server before ADR 0033 sends no
                    // seq; the log never uses 0.
                    readThrough.outcome.raw, nowSeconds(), readThrough.outcome.raw, readThrough.endSeq ?: entry.seq.takeIf { it != 0L },
                    readThrough.outcome.raw, nowSeconds(), readThrough.endSeq != null,
                )
            }
        }
        FeedKind.UserBook -> {
            touched.reading.books += entry.id
            confirmApplied(db, book = entry.id, types = userBookTypes)
            val record = entry.userBook
            if (entry.deleted) {
                db.execute("DELETE FROM synced_user_books WHERE book_id = ?", entry.id)
            } else if (record != null) {
                db.execute(
                    """
                    INSERT INTO synced_user_books (book_id, rating, to_read_position, reference, page_flow, generation)
                    VALUES (?, ?, ?, ?, ?, ?)
                    ON CONFLICT (book_id) DO UPDATE SET rating = excluded.rating, to_read_position = excluded.to_read_position,
                        reference = excluded.reference, page_flow = excluded.page_flow, generation = excluded.generation
                    """,
                    record.bookId, record.rating, record.toReadPosition, record.reference, record.pageFlow?.raw, generation,
                )
                // The server's answer to a flow chosen here has arrived.
                db.execute("DELETE FROM chosen_page_flows WHERE book_id = ? AND accepted", record.bookId)
            }
        }
        FeedKind.List -> {
            val list = entry.list
            touched.reading.lists += entry.id
            list?.localId?.let { touched.reading.localLists += it }
            confirmApplied(db, list = entry.id, localId = list?.localId)
            if (entry.deleted) dropList(db, entry.id) else if (list != null) upsertList(db, list, generation)
        }
        FeedKind.Bookmark -> {
            val bookmark = entry.bookmark
            if (entry.deleted) db.execute("DELETE FROM bookmarks WHERE server_id = ?", entry.id) else if (bookmark != null) upsertBookmark(db, bookmark, generation)
        }
        else -> {}
    }
}

/** A Series, Person, Genre, Tag, or Publisher as the feed sends it. */
private class Resource(
    val libraryId: Long, val name: String, val sortName: String, val description: String?, val parentId: Long?, val aliases: List<String>,
)

private fun applyResource(db: Db, kind: ResourceKind, entry: FeedEntry, generation: Long, resource: Resource?) {
    if (entry.deleted) {
        db.execute("DELETE FROM ${kind.table} WHERE id = ?", entry.id)
    } else if (resource != null) {
        db.execute(
            """
            INSERT OR REPLACE INTO ${kind.table} (id, library_id, name, sort_name, description, parent_id, aliases, generation)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?)
            """,
            entry.id, resource.libraryId, resource.name, resource.sortName, resource.description, resource.parentId,
            namesJson(resource.aliases), generation,
        )
    }
}

private fun upsertList(db: Db, list: FeedList, generation: Long) {
    val shares = list.shares.map { ListShare(it.user.id, it.user.username, it.permission.raw) }
    db.execute(
        """
        INSERT INTO synced_lists (id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares,
            generation)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT (id) DO UPDATE SET local_id = excluded.local_id, name = excluded.name, description = excluded.description,
            is_ordered = excluded.is_ordered, default_sort = excluded.default_sort, owner_id = excluded.owner_id,
            owner_name = excluded.owner_name, permission = excluded.permission, shares = excluded.shares, generation = excluded.generation
        """,
        list.id, list.localId, list.name, list.description, list.isOrdered, list.defaultSort.raw, list.owner.id, list.owner.username,
        list.permission.raw, ShishoJson.encodeToString(ListSerializer(ListShare.serializer()), shares), generation,
    )
    // Only the Books that changed, as a long List brought again for one Book
    // added or moved would otherwise rewrite every row.
    val books = list.books.map { ReadingRecord.ListBook(it.bookId, it.sortOrder, timestamp(it.addedAt) ?: 0.0) }
    writeListBooks(db, books, list.id, "synced_list_books", listBookRows(db, "synced_list_books", setOf(list.id))[list.id].orEmpty())
}

/**
 * The creators the grid names under a Book, as the web gallery does: each
 * person once, in order, and for a comic only its writers and pencillers, as
 * a comic credits many people.
 */
internal fun galleryAuthors(book: FeedBook): String {
    val comic = book.files.any { it.fileType.raw == "cbz" }
    return book.authors
        .filter { author -> !comic || author.role?.raw.let { it == null || it == "writer" || it == "penciller" } }
        .map { it.name }.distinct().joinToString(", ")
}

private fun upsertBook(db: Db, book: FeedBook, generation: Long) {
    db.execute(
        """
        INSERT INTO books (id, library_id, title, subtitle, sort_title, authors, cover_version, created_at, description, filepath, generation)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT (id) DO UPDATE SET library_id = excluded.library_id, title = excluded.title, subtitle = excluded.subtitle,
            sort_title = excluded.sort_title, authors = excluded.authors, cover_version = excluded.cover_version,
            created_at = excluded.created_at, description = excluded.description, filepath = excluded.filepath,
            generation = excluded.generation
        """,
        book.id, book.libraryId, book.title, book.subtitle, book.sortTitle, galleryAuthors(book), book.coverVersion,
        timestamp(book.createdAt) ?: 0.0, book.description, book.filepath, generation,
    )
    // The lengths the Files had, which a Scan that adds or takes away a
    // Track changes: 0 where none was known, and for a File not in the
    // catalog with places kept here, as one coming back after the
    // protocol left it out, or arriving from another Book whose entry
    // came first without it.
    val lengths = if (book.files.none { (it.audiobookDurationSeconds ?: 0.0) > 0 }) {
        emptyMap()
    } else {
        val ids = idList(book.files.map { it.id })
        db.longs("SELECT file_id FROM local_positions WHERE file_id IN ($ids) AND file_id NOT IN (SELECT id FROM book_files)")
            .associateWith { 0.0 } +
            db.query("SELECT id, COALESCE(duration_seconds, 0) FROM book_files WHERE id IN ($ids)") { it.long(0) to it.double(1) }
    }
    for (table in listOf("book_authors", "book_series", "book_genres", "book_tags", "book_files")) {
        db.execute("DELETE FROM $table WHERE book_id = ?", book.id)
    }
    book.authors.forEachIndexed { position, author ->
        db.execute(
            "INSERT INTO book_authors (book_id, position, person_id, name, sort_name, role) VALUES (?, ?, ?, ?, ?, ?)",
            book.id, position, author.personId, author.name, author.sortName, author.role?.raw,
        )
    }
    book.series.forEachIndexed { position, series ->
        db.execute(
            "INSERT INTO book_series (book_id, position, series_id, name, sort_name, number, number_end, unit) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
            book.id, position, series.seriesId, series.name, series.sortName, series.number, series.numberEnd, series.unit?.raw,
        )
    }
    book.genres.forEachIndexed { position, genre ->
        db.execute("INSERT INTO book_genres (book_id, position, genre_id, name) VALUES (?, ?, ?, ?)", book.id, position, genre.genreId, genre.name)
    }
    book.tags.forEachIndexed { position, tag ->
        db.execute("INSERT INTO book_tags (book_id, position, tag_id, name) VALUES (?, ?, ?, ?)", book.id, position, tag.tagId, tag.name)
    }
    book.files.forEachIndexed { position, file ->
        val tracks = file.tracks.map(AudioTrack::of)
        val identifiers = file.identifiers.map { BookDetail.Identifier(it.type, it.value) }
        // A File moved between Books can arrive in its new Book before its
        // old Book's entry, which still lists it, so it moves here.
        db.execute(
            """
            INSERT OR REPLACE INTO book_files (id, book_id, position, file_type, file_role, size_bytes, display_name, release_date,
                page_count, word_count, duration_seconds, cover_version, publisher_id, publisher, identifiers, codec, bitrate,
                language, abridged, url, reading_direction, filepath, file_modified_at, created_at, pages, tracks, track_key, requires)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            file.id, book.id, position, file.fileType.raw, file.fileRole.raw, file.sizeBytes, file.displayName, file.releaseDate,
            file.pageCount, file.wordCount, file.audiobookDurationSeconds, file.coverVersion, file.publisher?.publisherId,
            file.publisher?.name, ShishoJson.encodeToString(ListSerializer(BookDetail.Identifier.serializer()), identifiers),
            file.audiobookCodec, file.audiobookBitrateBps, file.language, file.abridged, file.url, file.readingDirection?.raw,
            file.filepath, timestamp(file.fileModifiedAt), timestamp(file.createdAt), namesJson(file.pages),
            TrackList.encode(tracks), TrackList.key(tracks), namesJson(file.requires),
        )
        val was = lengths[file.id]
        val now = file.audiobookDurationSeconds
        if (was != null && now != null && now > 0 && abs(was - now) > 1e-6) rescalePlaces(db, file.id, now)
        file.chapters.forEachIndexed { index, chapter ->
            db.execute(
                "INSERT INTO book_file_chapters (file_id, position, chapter_id, parent_id, title, start_ms, start_page, href) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                file.id, index, chapter.id, chapter.parentId, chapter.title, chapter.startTimestampMs, chapter.startPage, chapter.href,
            )
        }
        file.narrators.forEachIndexed { index, narrator ->
            db.execute(
                "INSERT INTO book_narrators (file_id, position, book_id, person_id, name) VALUES (?, ?, ?, ?, ?)",
                file.id, index, book.id, narrator.personId, narrator.name,
            )
        }
    }
}

// Search index

/**
 * Rewrites the search rows of what entries touched, as the server's own index
 * holds them (`pkg/search/service.go`): a Book's path, every one of its
 * Files' paths, and its authors, narrators, and Series with their aliases; a
 * Series' name with its aliases, its Books' titles and authors; a Person's
 * name with aliases.
 */
internal fun reindex(db: Db, touched: Touched) {
    val series = touched.series.toMutableSet()
    if (touched.books.isNotEmpty()) {
        // A Book's title and authors are in its Series' rows.
        series += db.longs("SELECT series_id FROM book_series WHERE book_id IN (${idList(touched.books)})")
    }
    rewrite(
        db, "books_fts", "rowid, book_id, library_id, title, filepath, subtitle, authors, filenames, narrators, series_names", touched.books,
        """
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
        """,
    )
    rewrite(
        db, "series_fts", "rowid, series_id, library_id, name, description, book_titles, book_authors", series,
        """
        SELECT s.id, s.id, s.library_id,
            s.name || COALESCE(' ' || (SELECT GROUP_CONCAT(j.value, ' ') FROM json_each(s.aliases) j), ''),
            COALESCE(s.description, ''),
            COALESCE((SELECT GROUP_CONCAT(b.title, ' ') FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE bs.series_id = s.id), ''),
            COALESCE((SELECT GROUP_CONCAT(name, ' ') FROM (SELECT DISTINCT a.name FROM book_series bs JOIN book_authors a ON a.book_id = bs.book_id WHERE bs.series_id = s.id)), '')
        FROM series s WHERE s.id IN
        """,
    )
    val named = "r.name || COALESCE(' ' || (SELECT GROUP_CONCAT(j.value, ' ') FROM json_each(r.aliases) j), '')"
    rewrite(
        db, "persons_fts", "rowid, person_id, library_id, name, sort_name", touched.persons,
        "SELECT r.id, r.id, r.library_id, $named, r.sort_name FROM persons r WHERE r.id IN",
    )
    for ((kind, ids) in listOf(ResourceKind.Genre to touched.genres, ResourceKind.Tag to touched.tags, ResourceKind.Publisher to touched.publishers)) {
        rewrite(
            db, kind.index, "rowid, ${kind.idColumn}, library_id, name", ids,
            "SELECT r.id, r.id, r.library_id, $named FROM ${kind.table} r WHERE r.id IN",
        )
    }
}

/**
 * Deletes the rows of ids from an index, then inserts them again from select,
 * which gives columns in order and ends with "WHERE <id> IN".
 */
private fun rewrite(db: Db, table: String, columns: String, ids: Set<Long>, select: String) {
    if (ids.isEmpty()) return
    db.execute("DELETE FROM $table WHERE rowid IN (${idList(ids)})")
    db.execute("INSERT INTO $table ($columns) $select (${idList(ids)})")
}

// Access

internal fun accessKnown(db: Db): Boolean = db.first("SELECT access_known FROM sync_state WHERE id = 1") { it.boolean("access_known") } ?: false

/**
 * Brings what's on the device in line with what the user can access now (ADR
 * 0023): a Library or List they lost goes, and one they gained is marked to
 * fetch whole. A Library gained or lost changes which of its Books each List
 * holds for the user, so every List is fetched again too. Until a download
 * from the start has recorded the access it began with, there's nothing to
 * compare against. force applies it even then, as when the server refuses the
 * user every Book.
 *
 * fromFeed says access came with a feed page, whose behind list names the
 * Libraries with records before its cursor: a gained Library not listed, such
 * as one just made, arrives in the feed and isn't fetched again. Access from
 * a whole fetch says nothing about that.
 */
suspend fun CatalogStore.reconcileAccess(access: FeedAccess, fromFeed: Boolean = false, force: Boolean = false) =
    write { db -> reconcileAccess(db, access, fromFeed, force) }

/** [reconcileAccess] within the write that applies what access came with. */
internal fun reconcileAccess(db: Db, access: FeedAccess, fromFeed: Boolean = false, force: Boolean = false) {
    if (!accessKnown(db) && !force) return
    if (force && access.libraryIds.isEmpty() && access.listIds.isEmpty()) {
        // Nothing is the user's to see: everything from the catalog goes,
        // even rows whose Library hasn't arrived yet.
        dropCatalog(db)
        return
    }
    // A gain is measured against the access recorded, never the rows on hand:
    // a Library renamed just after it was granted arrives in the feed with
    // its Books still behind the cursor. Rows on hand only say what else a
    // loss has to drop.
    val libraries = access.libraryIds.toSet()
    val recorded = db.longs("SELECT library_id FROM library_access").toSet()
    val lost = recorded + db.longs("SELECT id FROM libraries") - libraries
    for (id in lost) dropLibrary(db, id)
    var dropped = lost.isNotEmpty()
    val gained = libraries - recorded
    val behind = access.behindLibraryIds.toSet()
    for (id in gained) {
        db.execute("INSERT OR REPLACE INTO library_access (library_id, cursor, complete) VALUES (?, 0, ?)", id, fromFeed && id !in behind)
    }
    val lists = access.listIds.toSet()
    val recordedLists = db.longs("SELECT list_id FROM list_access").toSet()
    for (id in recordedLists + db.longs("SELECT id FROM synced_lists") - lists) {
        dropList(db, id)
        dropped = true
    }
    if (gained.isNotEmpty() || lost.isNotEmpty()) db.execute("UPDATE list_access SET complete = 0")
    for (id in lists - recordedLists) db.execute("INSERT OR REPLACE INTO list_access (list_id, complete) VALUES (?, 0)", id)
    if (dropped) rebuildLayer(db)
}

/**
 * Records the access a download from the start began with, on its first page:
 * it brings every Library and List listed. One gained or lost while it runs is
 * answered when it ends ([reconcileAccess]), since a Library gained midway has
 * records behind the cursor.
 */
internal fun setAccess(db: Db, access: FeedAccess) {
    db.execute("DELETE FROM library_access")
    db.execute("DELETE FROM list_access")
    for (id in access.libraryIds) db.execute("INSERT INTO library_access (library_id, cursor, complete) VALUES (?, 0, 1)", id)
    for (id in access.listIds) db.execute("INSERT INTO list_access (list_id, complete) VALUES (?, 1)", id)
    // What the copy holds that the user can't access goes now.
    for (id in db.longs("SELECT id FROM libraries UNION SELECT library_id FROM books") - access.libraryIds.toSet()) dropLibrary(db, id)
    for (id in db.longs("SELECT id FROM synced_lists") - access.listIds.toSet()) dropList(db, id)
    rebuildLayer(db)
    db.execute("UPDATE sync_state SET access_known = 1 WHERE id = 1")
}

/** The Libraries and Lists gained since, still to fetch whole, with the cursor each Library's fetch has reached. */
data class PendingAccess(val libraries: List<PendingLibrary>, val lists: List<Long>) {
    data class PendingLibrary(val id: Long, val cursor: Long)
}

suspend fun CatalogStore.pendingAccess(): PendingAccess = read { db ->
    PendingAccess(
        libraries = db.query("SELECT library_id, cursor FROM library_access WHERE NOT complete ORDER BY library_id") {
            PendingAccess.PendingLibrary(it.long("library_id"), it.long("cursor"))
        },
        lists = db.longs("SELECT list_id FROM list_access WHERE NOT complete ORDER BY list_id"),
    )
}

/**
 * Applies one page of a Library's or List's whole fetch, without moving the
 * feed's cursor, and records how far it got. access is what the page said the
 * user can access, as for [CatalogStore.apply].
 */
suspend fun CatalogStore.applyScoped(
    page: FeedResponse, libraryId: Long? = null, listId: Long? = null, access: FeedAccess? = null, ownDeviceId: String = "",
) = write { db ->
    val generation = syncState(db).generation
    val touched = Touched()
    for (entry in page.entries) if (!entry.deleted) applyEntry(db, entry, generation, touched, ownDeviceId)
    reindex(db, touched)
    rebuildLayer(db, touched)
    if (libraryId != null) {
        db.execute("UPDATE library_access SET cursor = ?, complete = ? WHERE library_id = ?", page.cursor, !page.hasMore, libraryId)
    }
    if (listId != null) db.execute("UPDATE list_access SET complete = ? WHERE list_id = ?", !page.hasMore, listId)
    if (access != null) reconcileAccess(db, access)
}

/** Rebuilds the part of the reading layer a page touched, if any. */
internal fun rebuildLayer(db: Db, touched: Touched) {
    touched.reading.books += booksWithPlaces(db, touched.books)
    if (!touched.reading.isEmpty()) rebuildLayer(db, touched.reading)
}

/** Forgets a Library the user can't access anymore and everything in it. */
internal fun dropLibrary(db: Db, id: Long) {
    db.execute("DELETE FROM books_fts WHERE rowid IN (SELECT id FROM books WHERE library_id = ?)", id)
    db.execute("DELETE FROM books WHERE library_id = ?", id)
    for (kind in ResourceKind.entries) {
        db.execute("DELETE FROM ${kind.index} WHERE rowid IN (SELECT id FROM ${kind.table} WHERE library_id = ?)", id)
        db.execute("DELETE FROM ${kind.table} WHERE library_id = ?", id)
    }
    db.execute("DELETE FROM libraries WHERE id = ?", id)
    db.execute("DELETE FROM library_access WHERE library_id = ?", id)
}

/**
 * Forgets the whole catalog, keeping the journal and this device's own
 * places, for when the user can't read Books at all. It downloads from the
 * start once they can: what the user recorded for Books isn't in a Library's
 * whole fetch.
 */
private fun dropCatalog(db: Db) {
    for (table in listOf("books", "libraries", "synced_lists", "synced_user_books", "library_access", "list_access", "books_fts") +
        ResourceKind.entries.flatMap { listOf(it.table, it.index) }) {
        db.execute("DELETE FROM $table")
    }
    rebuildLayer(db)
    val state = syncState(db)
    if (!state.startingOver || state.cursor != 0L) startOver(db)
}

/** Forgets a List deleted, or no longer shared with the user. */
internal fun dropList(db: Db, id: Long) {
    db.execute("DELETE FROM synced_lists WHERE id = ?", id)
    db.execute("DELETE FROM list_access WHERE list_id = ?", id)
}
