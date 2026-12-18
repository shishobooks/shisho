package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalPositionPayload
import kotlin.math.abs

/** An entry in the reader's table of contents. */
data class ReaderChapter(
    val title: String,
    /** Where it starts, as the book's navigation document wrote it, or null for a heading with nowhere to go. */
    val href: String?,
    val depth: Int,
    /** The 0-based page it starts on in a Page-based File. */
    val startPage: Long? = null,
)

/**
 * An ebook File as the reader needs it, from the device's copy of the
 * catalog: a Reflowable one, or a Page-based one (CBZ or PDF).
 */
data class ReadingFile(
    val fileId: Long,
    val book: BookSummary,
    val fileType: String,
    val displayName: String,
    val sizeBytes: Long,
    /** Shisho's chapters, nested under their parents, in order (ADR 0022). */
    val chapters: List<ReaderChapter>,
    /** The File's language as Shisho normalized it, which a book's own metadata may give in a form the reader can't use. */
    val language: String? = null,
    /** The File's Reading Direction, "rtl" or "ltr", or null for left to right. */
    val readingDirection: String? = null,
    /**
     * A CBZ's pages, as the names of its archive entries in the order the
     * server sent them (ADR 0025), never sorted here: its list fetched for
     * the copy the catalog has, or the ones the feed sent.
     */
    val pages: List<String> = emptyList(),
) {
    /** Read in the image pager (ADR 0025) rather than with foliate. */
    val isPageBased: Boolean get() = fileType in ReaderTypes.pageBased

    /** The File runs right to left, as manga does. */
    val rightToLeft: Boolean get() = readingDirection == "rtl"

    /**
     * Shisho's chapters are the table of contents for an EPUB. MOBI and AZW3
     * use the table of contents inside the file until Shisho's stored
     * chapter locations are mapped to places the reader can go to.
     */
    val usesShishoChapters: Boolean get() = fileType in ReaderTypes.navigableChapters
}

/** How far through a Book's ebook the user is, for its Book page. */
data class ReadProgress(
    val fileId: Long,
    val percentage: Double,
    /** A Read-through of the Book is underway. */
    val underway: Boolean,
    val fileName: String = "",
    val ebookCount: Int = 1,
    /** The chapter and pages left in the book the reader last showed here, while that's still the place shown. */
    val chapter: String? = null,
    val pagesLeft: Int? = null,
    /** How long and how big the File is, said before it's been read. */
    val wordCount: Long? = null,
    val sizeBytes: Long = 0,
    /** A Page-based File's pages, said before it's been read, and what pages left counts from. */
    val pageCount: Int? = null,
    /** Which File Type it is, as [ReaderTypes] sorts them. */
    val fileType: String = "",
) {
    /**
     * Past the first page. A Page-based File counts by its pages, which in a
     * long one can each be under a tenth of a percent.
     */
    val started: Boolean
        get() = if (pageCount != null && pagesLeft != null) pagesLeft < pageCount - 1 else percentage > 0.001

    /** On the last page, or as near the end as a percentage says. */
    val finished: Boolean
        get() = if (pageCount != null && pagesLeft != null) pagesLeft == 0 else percentage >= 0.999
}

/** The File Types the reader opens, and how. */
object ReaderTypes {
    /** Laid out with foliate (ADR 0026). */
    val reflowable = setOf("epub", "kepub", "mobi", "azw3")

    /** Shown in the image pager (ADR 0025). */
    val pageBased = setOf("cbz", "pdf")

    val readable: Set<String> = reflowable + pageBased

    /** The Reflowable File Types whose Shisho chapters the reader can go to. */
    val navigableChapters = setOf("epub", "kepub")

    internal val sqlList: String = sql(readable)

    /** types as a SQL list; they're constants, never input. */
    internal fun sql(types: Set<String>): String = types.sorted().joinToString(", ") { "'$it'" }
}

/**
 * What the reader keeps for a File's Book page: the chapter and pages left
 * the reader last showed in a File, which the Book's page can't work out
 * without the book; and the Page flow the user chose for a Book here.
 */
internal fun createReaderState(db: Db) {
    db.run(
        """
        CREATE TABLE reader_places (
            file_id INTEGER PRIMARY KEY,
            chapter TEXT,
            pages_left INTEGER,
            percentage REAL NOT NULL
        )
        """,
    )
    // The Page flow the user chose for a Book comes with their record of
    // it, and one chosen here shows until the feed brings it back.
    db.run(
        """
        CREATE TABLE chosen_page_flows (
            book_id INTEGER PRIMARY KEY,
            page_flow TEXT NOT NULL,
            -- The journal event sending it.
            event_id TEXT,
            -- The server took it in: it goes once the feed brings the Book's
            -- record back, so the choice never flickers back to the old one
            -- in between.
            accepted INTEGER NOT NULL DEFAULT 0
        )
        """,
    )
}

// Reading

fun readingFile(db: Db, fileId: Long): ReadingFile? {
    val bookId = db.first("SELECT book_id FROM book_files WHERE id = ? AND file_type IN (${ReaderTypes.sqlList}) AND ${openableFile("")}", fileId) { it.long(0) }
        ?: return null
    val book = book(db, bookId) ?: return null
    val chapters = readerChapters(db, fileId)
    return db.first("SELECT file_type, display_name, size_bytes, language, reading_direction, $PAGES_COLUMN AS pages FROM book_files WHERE id = ?", fileId) {
        ReadingFile(
            fileId = fileId, book = book.summary, fileType = it.string("file_type"), displayName = it.string("display_name"),
            sizeBytes = it.long("size_bytes"), chapters = chapters, language = it.stringOrNull("language"),
            readingDirection = it.stringOrNull("reading_direction"), pages = names(it.stringOrNull("pages")),
        )
    }
}

/** The File's chapters, each nested one deeper than its parent. The feed sends each after its parent. */
fun readerChapters(db: Db, fileId: Long): List<ReaderChapter> {
    val depths = mutableMapOf<Long, Int>()
    return db.query(
        "SELECT chapter_id, parent_id, title, href, start_page FROM book_file_chapters WHERE file_id = ? ORDER BY position",
        fileId,
    ) {
        val depth = it.longOrNull("parent_id")?.let { parent -> depths[parent]?.plus(1) } ?: 0
        depths[it.long("chapter_id")] = depth
        ReaderChapter(it.string("title"), it.stringOrNull("href")?.ifEmpty { null }, depth, it.longOrNull("start_page"))
    }
}

/** Where an ebook opens across devices ([PlaceRules.openEbook]). */
fun ebookOpening(db: Db, fileId: Long, ownDeviceId: String): PlaceRules.EbookChoice =
    PlaceRules.openEbook(localPlace(db, fileId), serverPlace(db, fileId), ownDeviceId)

/**
 * The ebook File of bookId the Read button opens: the one read most recently
 * on any device, or else the first, or null when the Book has none.
 */
fun ebookFileId(db: Db, bookId: Long): Long? = db.first(
    """
    SELECT f.id FROM book_files f
    LEFT JOIN local_positions l ON l.file_id = f.id
    LEFT JOIN reading_positions p ON p.file_id = f.id
    WHERE f.book_id = ? AND f.file_type IN (${ReaderTypes.sql(ReaderTypes.readable)}) AND f.file_role != 'supplement' AND ${openableFile("f")}
    ORDER BY MAX(COALESCE(l.updated_at, 0), COALESCE(p.occurred_at, 0)) DESC, f.position
    LIMIT 1
    """,
    bookId,
) { it.long(0) }

/** The Book's ebook progress, or null when it has no ebook. */
fun readProgress(db: Db, bookId: Long, ownDeviceId: String): ReadProgress? {
    val fileId = ebookFileId(db, bookId) ?: return null
    val choice = ebookOpening(db, fileId, ownDeviceId)
    val percentage = choice.percentage
    val underway = db.first("SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'underway')", bookId) {
        it.long(0) != 0L
    } ?: false
    val ebooks = db.first(
        "SELECT COUNT(*) FROM book_files WHERE book_id = ? AND file_type IN (${ReaderTypes.sql(ReaderTypes.readable)}) AND file_role != 'supplement' AND ${openableFile("")}",
        bookId,
    ) { it.int(0) } ?: 1
    data class File(val name: String, val words: Long?, val size: Long, val type: String, val pages: Long?)
    val file = db.first("SELECT display_name, word_count, size_bytes, file_type, page_count, $PAGES_COLUMN AS pages FROM book_files WHERE id = ?", fileId) {
        // A CBZ's own page list is the count the reader pages through.
        val listed = names(it.stringOrNull("pages")).size
        File(
            it.string("display_name"), it.longOrNull("word_count"), it.long("size_bytes"), it.string("file_type"),
            if (listed > 0) listed.toLong() else it.longOrNull("page_count"),
        )
    }
    val progress = ReadProgress(
        fileId = fileId, percentage = percentage.coerceIn(0.0, 1.0), underway = underway, fileName = file?.name ?: "", ebookCount = ebooks,
        wordCount = file?.words, sizeBytes = file?.size ?: 0, fileType = file?.type ?: "",
    )
    if (file != null && file.type in ReaderTypes.pageBased) {
        val count = file.pages?.toInt()?.takeIf { it > 0 } ?: return progress
        // Pages left, exactly, from the place it opens at, wherever it was read.
        val start = choice.start
        val page = if (start is PlaceRules.EbookStart.Page) start.page.toInt().coerceIn(0, count - 1) else pageAt(percentage, count)
        return progress.copy(
            pageCount = count, pagesLeft = count - 1 - page,
            chapter = readerChapters(db, fileId).lastOrNull { (it.startPage ?: Long.MAX_VALUE) <= page }?.title,
        )
    }
    return db.first("SELECT chapter, pages_left, percentage FROM reader_places WHERE file_id = ?", fileId) {
        if (abs(it.double("percentage") - progress.percentage) < 0.005) {
            progress.copy(chapter = it.stringOrNull("chapter"), pagesLeft = it.intOrNull("pages_left"))
        } else {
            progress
        }
    } ?: progress
}

/** The 0-based page fraction of the way through a Page-based File lands on, the first page being 0 and the last 1. */
private fun pageAt(fraction: Double, pageCount: Int): Int {
    if (pageCount <= 1 || !fraction.isFinite()) return 0
    return Math.round(fraction * (pageCount - 1)).toInt().coerceIn(0, pageCount - 1)
}

// Recording

/**
 * Saves the reader's place in fileId locally and queues it for the server,
 * with the Reading Session so far, in one transaction: a kill right after a
 * turn keeps both. Turns of one session replace each other until sent, but
 * reaching the end is always sent. Each carries when the session began, so a
 * Read-through it starts begins that day even when only a later turn is sent.
 * The place is a CFI in a Reflowable File, or a 0-based page in a Page-based
 * one.
 */
suspend fun CatalogStore.recordReading(
    fileId: Long, cfi: String?, page: Long? = null, percentage: Double, atEnd: Boolean, at: Double, sessionId: String,
    sessionStartedAt: Double, session: FinishedSession?,
) = write(readingSave(fileId, cfi, page, percentage, atEnd, at, sessionId, sessionStartedAt, session))

/**
 * The same, saved with [CatalogStore.writeQueued] without waiting, for saves
 * made while the reader moves, so a turn or a scroll never waits on the
 * commit. A read or a sync after it sees it.
 */
fun CatalogStore.recordReadingQueued(
    fileId: Long, cfi: String?, page: Long? = null, percentage: Double, atEnd: Boolean, at: Double, sessionId: String,
    sessionStartedAt: Double, session: FinishedSession?, onFailure: (Throwable) -> Unit,
) = writeQueued(onFailure, readingSave(fileId, cfi, page, percentage, atEnd, at, sessionId, sessionStartedAt, session))

private fun readingSave(
    fileId: Long, cfi: String?, page: Long?, percentage: Double, atEnd: Boolean, at: Double, sessionId: String, sessionStartedAt: Double,
    session: FinishedSession?,
): (Db) -> Unit {
    val payload = journalJson.encodeToString(
        JournalPositionPayload.serializer(),
        JournalPositionPayload(
            fileId = fileId, cfi = cfi, page = page, percentage = percentage.coerceIn(0.0, 1.0), atEnd = atEnd,
            listeningSince = JournalTime.string(minOf(sessionStartedAt, at)),
        ),
    )
    // Reaching the end is never replaced, not even by a later end: the
    // server finishes the Read-through at the first one, and undoes it only
    // for a move back soon after it.
    val key = if (atEnd) null else "position:$fileId:$sessionId"
    return { db ->
        writePosition(db, fileId, 0.0, cfi, page, percentage, at, payload, key)
        session?.let { appendSession(db, it) }
    }
}

/** Queues a Reading Session on its own, as when it ends with no move. */
suspend fun CatalogStore.recordReading(session: FinishedSession) = write { db -> appendSession(db, session) }

/** The same, without waiting ([CatalogStore.writeQueued]). */
fun CatalogStore.recordReadingQueued(session: FinishedSession, onFailure: (Throwable) -> Unit) =
    writeQueued(onFailure) { db -> appendSession(db, session) }

/**
 * Keeps the place the reader shows as this device's, without sending it,
 * when the user chose it over another device's, and marks the server's place
 * seen: the next open stays here rather than going to the place they turned
 * down, or to an older place of this device's.
 */
suspend fun CatalogStore.stayHere(fileId: Long, cfi: String?, page: Long? = null, percentage: Double, at: Double) = write { db ->
    keepHere(db, fileId, cfi, page, percentage, at)
}

/** The same, without waiting ([CatalogStore.writeQueued]), so a reader closed and opened again straight after reads it. */
fun CatalogStore.stayHereQueued(fileId: Long, cfi: String?, page: Long?, percentage: Double, at: Double, onFailure: (Throwable) -> Unit) =
    writeQueued(onFailure) { db -> keepHere(db, fileId, cfi, page, percentage, at) }

private fun keepHere(db: Db, fileId: Long, cfi: String?, page: Long?, percentage: Double, at: Double) {
    val serverAt = db.first("SELECT occurred_at FROM reading_positions WHERE file_id = ?", fileId) { it.double(0) }
    db.execute(
        """
        INSERT INTO local_positions (file_id, seconds, cfi, page, percentage, updated_at, base_occurred_at) VALUES (?, 0, ?, ?, ?, ?, ?)
        ON CONFLICT (file_id) DO UPDATE SET cfi = excluded.cfi, page = excluded.page, percentage = excluded.percentage,
            updated_at = excluded.updated_at
        """,
        fileId, cfi, page, percentage, at, serverAt,
    )
    resolveOffer(db, fileId)
}

/** Keeps the chapter and pages left in the book the reader shows at percentage through fileId, for its Book's page. */
suspend fun CatalogStore.noteReaderPlace(fileId: Long, chapter: String?, pagesLeft: Int?, percentage: Double) = write { db ->
    db.execute(
        """
        INSERT INTO reader_places (file_id, chapter, pages_left, percentage) VALUES (?, ?, ?, ?)
        ON CONFLICT (file_id) DO UPDATE SET chapter = excluded.chapter, pages_left = excluded.pages_left, percentage = excluded.percentage
        """,
        fileId, chapter, pagesLeft, percentage,
    )
}

/**
 * Whether moves of fileId wait in the journal, asked after the writes still
 * queued ([CatalogStore.writeQueued]), which a read made before they land
 * would miss.
 */
suspend fun CatalogStore.hasUnsentMoves(fileId: Long): Boolean = read { db -> hasPendingMoves(db, fileId) }
