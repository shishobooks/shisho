package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import com.shishobooks.shisho.api.shishoapp.StatsPace
import com.shishobooks.shisho.api.shishoapp.StatsPeriod
import com.shishobooks.shisho.api.shishoapp.StatsPlace
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import java.time.ZoneId

/** One Read-through on Reading History. */
data class HistoryEntry(
    val id: Long,
    /** The Book when the device has it; null once it's deleted or out of reach, when the entry keeps its title. */
    val book: BookSummary?,
    /** The Book's title, or the one the Read-through kept; null when neither is known, for the screen to call it Unknown Book. */
    val title: String?,
    /** Its authors, joined with commas, or empty. */
    val authors: String,
    /** underway, finished, or abandoned. */
    val outcome: String,
    val paused: Boolean,
    /** YYYY-MM-DD, or null when unknown. */
    val beginDay: String?,
    val endDay: String?,
    /** Holds a change or reading the server hasn't confirmed. */
    val pending: Boolean,
    /** How fast it went, as the server last worked it out; null without a pace. */
    val pace: StatsPace? = null,
)

/**
 * A List as the Add to List sheet offers it for one Book. localId is the id it
 * was made under on this device, for changing it by as the feed replaces its id.
 */
data class ListChoice(val id: Long, val name: String, val contains: Boolean, val localId: String? = null)

/** Whether a List is ordered, and what the user may do with it: "owner", "manager", "editor", or "viewer". */
data class ListAbilities(val ordered: Boolean, val permission: String) {
    /** Add, remove, and in an ordered List, reorder its Books. */
    val canEditBooks: Boolean get() = permission in setOf("owner", "editor", "manager")
    val canRename: Boolean get() = permission in setOf("owner", "manager")

    /** Only its owner deletes it, for everyone it's shared with. */
    val canDelete: Boolean get() = permission == "owner"
}

/** A Book's Read-through underway: its id here, and whether a change the server hasn't confirmed made or changed it. */
data class UnderwayReadThrough(val id: Long, val pending: Boolean)

/**
 * Reading Stats as the server last sent them for one range, with this
 * device's reading not yet counted laid over them.
 */
data class ReadingStats(
    val stats: StatsResponse,
    /** When the copy was fetched, in seconds since 1970. */
    val fetchedAt: Double,
    /** Reading and listening time laid over the copy, in seconds. */
    val unsyncedSeconds: Long = 0,
)

/**
 * A Book Home opens straight into the player, or shows the progress of when
 * the app can't open it yet, with the File it goes on in:
 * the one read or listened to last, on any device, and how far through that
 * File the user is.
 */
data class ContinueItem(
    val book: BookSummary,
    val fileId: Long,
    val listens: Boolean,
    val progress: Double?,
    /** The app can go on in the File: false for a Book with nothing it opens yet, as a comic until it has a pager. */
    val opens: Boolean,
    /** The File's type and cover version, so a card shows the cover of the File it opens, square for an audiobook. */
    val fileType: String = "",
    val coverVersion: String = "",
) {
    /**
     * How far through, for its card: the Read-through's progress, or for a
     * Reference Book, which never has one underway, its place in the File.
     * Null under half a percent, so a Book just started doesn't say "0%"
     * beside its Download's percent.
     */
    val shownProgress: Double? get() = (book.progress ?: progress)?.takeIf { it >= 0.005 }
}

// Currently Reading and To Read

/**
 * The Books being read, the one read most recently first, as the web's
 * Currently Reading page lists them: a paused one waits until it's resumed,
 * and a Reference Book never has a Read-through underway.
 */
fun currentlyReading(db: Db): List<BookSummary> = summaries(
    db,
    """
     JOIN read_throughs rt ON rt.book_id = b.id AND rt.outcome = 'underway' AND NOT rt.paused
    ORDER BY MAX(COALESCE(rt.last_read_at, 0),
        COALESCE((SELECT MAX(lp.updated_at) FROM local_positions lp JOIN book_files f ON f.id = lp.file_id WHERE f.book_id = b.id), 0)) DESC,
        rt.begin_day DESC, b.id
    """,
)

/** The Books on To Read, in order. */
fun toReadBooks(db: Db): List<BookSummary> =
    summaries(db, " JOIN user_books ub ON ub.book_id = b.id AND ub.to_read_position IS NOT NULL ORDER BY ub.to_read_position, b.id")

/** The Book's Read-through underway, or null when none is. */
fun underwayReadThrough(db: Db, bookId: Long): UnderwayReadThrough? =
    db.first("SELECT id, pending FROM read_throughs WHERE book_id = ? AND outcome = 'underway'", bookId) {
        UnderwayReadThrough(it.long("id"), it.boolean("pending"))
    }

/** Whether the Book was read through before: a Read-through that ended. */
fun readBefore(db: Db, bookId: Long): Boolean =
    db.first("SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome != 'underway')", bookId) { it.long(0) != 0L } ?: false

/** The Book's place on To Read, from 1, or null when it isn't on it. */
fun toReadPlace(db: Db, bookId: Long): Int? {
    val queued = db.first("SELECT to_read_position IS NOT NULL FROM user_books WHERE book_id = ?", bookId) { it.long(0) != 0L } ?: false
    if (!queued) return null
    return db.first(
        """
        SELECT COUNT(*) + 1 FROM user_books o JOIN books b ON b.id = o.book_id, user_books t
        WHERE t.book_id = ? AND o.to_read_position IS NOT NULL
            AND (o.to_read_position < t.to_read_position OR (o.to_read_position = t.to_read_position AND o.book_id < t.book_id))
        """,
        bookId,
    ) { it.int(0) }
}

// Home

/**
 * Home's Continue cards: every Book being read, each with the File it goes
 * on in. One with nothing this version opens still has its card, for its
 * progress (ContinueItem.opens).
 */
fun continueItems(db: Db): List<ContinueItem> = resumeItems(db, currentlyReading(db))

/**
 * The File each Book on Currently Reading goes on in, as Home's cards open
 * them ([CurrentlyReadingDownloads]). A Book with more than one File the app
 * opens counts once one of them has a place, so starting it doesn't
 * download the first when the user goes on to open another.
 */
fun currentlyReadingFiles(db: Db): List<Long> {
    val types = FileTypes.openable.sorted().joinToString(",") { "'$it'" }
    return continueItems(db).filter { item ->
        item.opens && db.first(
            """
            SELECT EXISTS (SELECT 1 FROM local_positions WHERE file_id = ?) OR EXISTS (SELECT 1 FROM reading_positions WHERE file_id = ?)
                OR (SELECT COUNT(*) FROM book_files WHERE book_id = ? AND file_role = 'main' AND file_type IN ($types) AND ${openableFile("")}) = 1
            """,
            item.fileId, item.fileId, item.book.id,
        ) { it.long(0) != 0L } == true
    }.map { it.fileId }
}

/** The Recent Reference Books, each with the File it opens in. */
fun recentReferenceItems(db: Db, limit: Int? = null): List<ContinueItem> = resumeItems(db, recentReference(db, limit))

/**
 * books with the File each goes on in: the main File used last among those
 * the app opens (FileTypes.openable), or when it opens none, among the
 * others. A Book with no main File is left out.
 */
fun resumeItems(db: Db, books: List<BookSummary>): List<ContinueItem> {
    val types = FileTypes.openable.sorted().joinToString(",") { "'$it'" }
    return books.mapNotNull { book ->
        db.first(
            """
            SELECT f.id, f.file_type, f.cover_version, COALESCE(lp.percentage, p.percentage) AS percentage,
                f.file_type IN ($types) AND ${openableFile("f")} AS opens
            FROM book_files f
            LEFT JOIN local_positions l ON l.file_id = f.id
            LEFT JOIN local_progress lp ON lp.file_id = f.id
            LEFT JOIN reading_positions p ON p.file_id = f.id
            WHERE f.book_id = ? AND f.file_role = 'main'
            ORDER BY opens DESC, MAX(COALESCE(l.updated_at, 0), COALESCE(p.occurred_at, 0)) DESC, f.position
            LIMIT 1
            """,
            book.id,
        ) {
            ContinueItem(
                book = book, fileId = it.long("id"), listens = FileTypes.isAudiobook(it.string("file_type")),
                progress = it.doubleOrNull("percentage"), opens = it.boolean("opens"), fileType = it.string("file_type"),
                coverVersion = it.stringOrNull("cover_version") ?: "",
            )
        }
    }
}

/** Notes that a File's Book was opened now, for Recent Reference. */
suspend fun CatalogStore.noteOpened(fileId: Long, at: Double = nowSeconds()) = write { db ->
    db.execute(
        """
        INSERT INTO recent_opens (book_id, opened_at) SELECT book_id, ? FROM book_files WHERE id = ?
        ON CONFLICT (book_id) DO UPDATE SET opened_at = excluded.opened_at
        """,
        at, fileId,
    )
}

/**
 * The Reference Books opened on this device, the latest first: there's no
 * Read-through to say one is underway, so this keeps them handy.
 */
fun recentReference(db: Db, limit: Int? = null): List<BookSummary> = summaries(
    db,
    """
     JOIN recent_opens ro ON ro.book_id = b.id
    WHERE EXISTS (SELECT 1 FROM user_books ub WHERE ub.book_id = b.id AND ub.reference)
    ORDER BY ro.opened_at DESC, b.id
    """ + (limit?.let { " LIMIT $it" } ?: ""),
)

/** Takes Books off Recent Reference, or every one with null. */
suspend fun CatalogStore.clearRecent(bookIds: Collection<Long>?) = write { db ->
    if (bookIds != null) {
        db.execute("DELETE FROM recent_opens WHERE book_id IN (${idList(bookIds)})")
    } else {
        db.execute("DELETE FROM recent_opens WHERE book_id IN (SELECT book_id FROM user_books WHERE reference)")
    }
}

// Lists

/** The Lists the user can put Books in, with whether each holds the Book. */
fun listChoices(db: Db, bookId: Long): List<ListChoice> = db.query(
    """
    SELECT l.id, l.name, l.local_id, EXISTS (SELECT 1 FROM list_books lb WHERE lb.list_id = l.id AND lb.book_id = ?) AS contains
    FROM lists l WHERE l.permission IN ('owner', 'editor', 'manager')
    ORDER BY l.name COLLATE NOCASE, l.id
    """,
    bookId,
) { ListChoice(it.long("id"), it.string("name"), it.boolean("contains"), it.stringOrNull("local_id")) }

/** The ids of a List's Books in its manual order, for reordering. */
fun listOrder(db: Db, listId: Long): List<Long> = db.longs(
    """
    SELECT lb.book_id FROM list_books lb JOIN books b ON b.id = lb.book_id WHERE lb.list_id = ?
    ORDER BY ${listBookOrder("lb")}
    """,
    listId,
)

/** Whether the List is ordered, and what the user may do with it, or null when the device doesn't have it. */
fun listAbilities(db: Db, listId: Long): ListAbilities? =
    db.first("SELECT is_ordered, permission FROM lists WHERE id = ?", listId) { ListAbilities(it.boolean("is_ordered"), it.string("permission")) }

/**
 * The id a List goes by here now. A List made on this device is known by a
 * negative id until the feed brings the server's, so a screen showing it
 * follows it by the local id it was made under (listLocalId) to the new id;
 * null once it's gone, as when the server refused it.
 */
fun currentListId(db: Db, listId: Long, localId: String?): Long? {
    if (!localId.isNullOrEmpty()) {
        db.first("SELECT id FROM lists WHERE local_id = ? ORDER BY id DESC LIMIT 1", localId) { it.long(0) }?.let { return it }
    }
    return db.first("SELECT id FROM lists WHERE id = ?", listId) { it.long(0) }
}

/**
 * The local id a List made on this device was made under, for currentListId:
 * from the List, or from the change that made it, should the feed have
 * brought the server's already. Null for a List made elsewhere.
 */
fun listLocalId(db: Db, listId: Long): String? {
    db.first("SELECT local_id FROM lists WHERE id = ?", listId) { it.stringOrNull(0) }?.let { return it }
    if (listId >= 0) return null
    return db.first(
        """
        SELECT json_extract(payload, '$.local_id') FROM journal WHERE seq = ? AND type = 'list_create'
        UNION ALL
        SELECT json_extract(payload, '$.local_id') FROM journal_applied WHERE seq = ? AND type = 'list_create'
        """,
        -listId, -listId,
    ) { it.stringOrNull(0) }
}

// Reading History

/**
 * Every Read-through, the ones underway first, then by the day each ended,
 * as the web's Reading History lists them.
 */
fun history(db: Db): List<HistoryEntry> = historyEntries(
    db,
    """
    SELECT rt.id, rt.book_id, rt.outcome, rt.paused, rt.begin_day, rt.end_day, rt.book_title, rt.book_authors,
        rt.pending OR (rt.outcome = 'underway' AND EXISTS (
            SELECT 1 FROM journal j JOIN book_files f ON f.id = j.file_id
            WHERE j.type = 'reading_session' AND f.book_id = rt.book_id)) AS pending,
        b.id AS present
    FROM read_throughs rt LEFT JOIN books b ON b.id = rt.book_id
    ORDER BY rt.outcome = 'underway' DESC, rt.end_day IS NULL, rt.end_day DESC, rt.begin_day DESC, rt.id DESC
    """,
)

/**
 * Read-through rows as Reading History lists them, each with its Book when
 * the device has it, or the title and authors it kept. sql selects the
 * Read-through's columns and the Book's id as present, or null.
 */
internal fun historyEntries(db: Db, sql: String, vararg arguments: Any?): List<HistoryEntry> {
    data class Found(
        val id: Long, val present: Long?, val title: String?, val authors: String?, val outcome: String, val paused: Boolean,
        val beginDay: String?, val endDay: String?, val pending: Boolean,
    )
    val rows = db.query(sql, *arguments) {
        Found(
            it.long("id"), it.longOrNull("present"), it.stringOrNull("book_title"), it.stringOrNull("book_authors"), it.string("outcome"),
            it.boolean("paused"), it.stringOrNull("begin_day"), it.stringOrNull("end_day"), it.boolean("pending"),
        )
    }
    val books = bookSummaries(db, rows.mapNotNull { it.present }.toSet())
    val paces = if (rows.isEmpty()) emptyMap() else readThroughPaces(db)
    return rows.map { row ->
        val book = row.present?.let { books[it] }
        HistoryEntry(
            id = row.id, book = book, title = book?.title ?: row.title, authors = book?.authors ?: row.authors?.let { names(it).joinToString(", ") } ?: "",
            outcome = row.outcome, paused = row.paused, beginDay = row.beginDay, endDay = row.endDay, pending = row.pending, pace = paces[row.id],
        )
    }
}

/**
 * Each Read-through's pace, by its id. The server sends them with Reading
 * Stats for all time, which every sync fetches, so they come from that copy.
 * Empty before the first one, or from a server too old to send them.
 */
private fun readThroughPaces(db: Db): Map<Long, StatsPace> {
    val body = db.first("SELECT body FROM stats_cache WHERE range_key = 0") { it.string(0) } ?: return emptyMap()
    val stats = runCatching { ShishoJson.decodeFromString(StatsResponse.serializer(), body) }.getOrNull() ?: return emptyMap()
    return stats.readThroughPaces.associate { it.readThroughId to it.pace }
}

// Reading Stats

/**
 * Keeps the server's Reading Stats for a range, year or all time with null,
 * fetched at fetchedAt. A time zone the copies didn't say before, or one
 * chosen or no longer chosen, dates what this device made and hasn't sent anew
 * ([ServerDays]), and is one the server may have dated a Read-through made
 * here in, so a delete waiting for its id hides what it can be deleting by it
 * too ([hideAwaited]). The layer is rebuilt for both.
 */
suspend fun CatalogStore.saveStats(stats: StatsResponse, year: Long?, fetchedAt: Double) = write { db ->
    val days = serverDays(db)
    db.execute(
        "INSERT OR REPLACE INTO stats_cache (range_key, body, fetched_at) VALUES (?, ?, ?)",
        year ?: 0L, ShishoJson.encodeToString(StatsResponse.serializer(), stats), fetchedAt,
    )
    if (serverDays(db) != days) rebuildLayer(db)
}

/**
 * Folds the sessions every copy counts into counted_sessions: those the
 * server took in before the oldest copy of Reading Stats, and of the
 * Calendar, was fetched. The sync fetches every Calendar copy again after
 * sending what can change it (SyncEngine.refreshCalendar), and the device
 * keeps few, so a copy holds sessions back only until a sync reaches it.
 */
suspend fun CatalogStore.statsCaughtUp() = write { db ->
    val statsCutoff = db.first("SELECT MIN(fetched_at) FROM stats_cache") { it.doubleOrNull(0) } ?: return@write
    val calendarCutoff = db.first("SELECT MIN(fetched_at) FROM calendar_cache") { it.doubleOrNull(0) }
    val cutoff = minOf(statsCutoff, calendarCutoff ?: statsCutoff)
    val payloads = db.query("SELECT payload, seq FROM unstated_sessions WHERE accepted_at < ?", cutoff) { it.string(0) to it.longOrNull(1) }
    for ((payload, seq) in payloads) {
        val session = sessionPayload(payload)?.takeIf { it.sessionId.isNotEmpty() } ?: continue
        // The first seq stays, or none once one wasn't kept.
        db.execute(
            """
            INSERT INTO counted_sessions (session_id, seconds, counted_at, seq) VALUES (?, ?, ?, ?)
            ON CONFLICT (session_id) DO UPDATE SET seconds = MAX(seconds, excluded.seconds), counted_at = excluded.counted_at,
                seq = MIN(counted_sessions.seq, excluded.seq)
            """,
            session.sessionId, sessionSeconds(session), cutoff, seq,
        )
    }
    if (payloads.isNotEmpty()) db.execute("DELETE FROM unstated_sessions WHERE accepted_at < ?", cutoff)
    // Every copy has the Read-through deleted, with its sessions.
    if (db.first("SELECT EXISTS (SELECT 1 FROM pending_read_through_deletes WHERE accepted_at < ?)", cutoff) { it.long(0) != 0L } == true) {
        db.execute("DELETE FROM pending_read_through_deletes WHERE accepted_at < ?", cutoff)
    }
    // A sitting lasts at most a day, so an older one never sends another
    // snapshot.
    val old = cutoff - 3 * 86400
    if (db.first("SELECT EXISTS (SELECT 1 FROM counted_sessions WHERE counted_at < ?)", old) { it.long(0) != 0L } == true) {
        db.execute("DELETE FROM counted_sessions WHERE counted_at < ?", old)
    }
}

/** The ranges with a copy, null for all time, for fetching each again after a sync. */
suspend fun CatalogStore.statsRanges(): List<Long?> = read { db ->
    db.longs("SELECT range_key FROM stats_cache ORDER BY range_key").map { it.takeIf { key -> key != 0L } }
}

internal fun sessionPayload(json: String): JournalSessionPayload? = try {
    ShishoJson.decodeFromString(JournalSessionPayload.serializer(), json)
} catch (_: IllegalArgumentException) {
    null
}

/** How long a Reading Session lasted: its duration, or the time from its start to its end. */
fun sessionSeconds(session: JournalSessionPayload): Double {
    session.duration?.let { return it.toDouble() }
    val start = timestamp(session.startedAt) ?: return 0.0
    val end = timestamp(session.endedAt) ?: return 0.0
    return maxOf(0.0, end - start)
}

/**
 * Reading Stats for year, or all time with null, as last fetched, with this
 * device's reading and finishes the server hasn't counted laid over them:
 * time, periods, places, and Finished, Did Not Finish, and reread counts.
 * Breakdowns by Book, pace, words read, and the average Rating catch up at
 * the next sync. Null before the range was fetched.
 */
fun stats(db: Db, year: Long?, ownDeviceId: String): ReadingStats? {
    val (body, fetchedAt) = db.first("SELECT body, fetched_at FROM stats_cache WHERE range_key = ?", year ?: 0L) {
        it.string("body") to it.double("fetched_at")
    } ?: return null
    val cached = try {
        ShishoJson.decodeFromString(StatsResponse.serializer(), body)
    } catch (_: IllegalArgumentException) {
        return null
    }
    val zone = zoneOrNull(cached.timeZone) ?: ZoneId.systemDefault()
    var totals = cached.totals
    val periods = cached.periods.toMutableList()
    val places = cached.places.toMutableList()
    val years = cached.years.toMutableList()
    var unsynced = 0L

    fun addYear(y: Long) {
        if (y !in years) {
            years += y
            years.sortDescending()
        }
    }
    fun addToPeriod(y: Long, month: Long?, change: (StatsPeriod) -> StatsPeriod) {
        val index = periods.indexOfFirst { it.year == y && it.month == month }
        if (index >= 0) {
            periods[index] = change(periods[index])
            return
        }
        periods += change(StatsPeriod(year = y, month = month))
        periods.sortWith(compareBy({ it.year }, { it.month ?: 0 }))
    }

    // Sessions not yet counted: the latest snapshot of each sitting, less
    // what the copy already counts of it (UnsyncedReading).
    val uncounted = UnsyncedReading.uncounted(sessionSnapshots(db), countedSessions(db), fetchedAt)
    val listening = listenedFiles(db, uncounted.map { it.payload.fileId }.toSet())
    fun add(seconds: Long, session: JournalSessionPayload, sessionYear: Long, month: Long) {
        val listened = listening[session.fileId] ?: false
        unsynced += seconds
        totals = if (listened) totals.copy(listeningSeconds = totals.listeningSeconds + seconds) else totals.copy(readingSeconds = totals.readingSeconds + seconds)
        addToPeriod(sessionYear, if (year == null) null else month) {
            if (listened) it.copy(listeningSeconds = it.listeningSeconds + seconds) else it.copy(readingSeconds = it.readingSeconds + seconds)
        }
        val index = places.indexOfFirst { it.deviceId == ownDeviceId && ownDeviceId.isNotEmpty() }
        if (index >= 0) {
            val place = places[index]
            places[index] = if (listened) place.copy(listeningSeconds = place.listeningSeconds + seconds) else place.copy(readingSeconds = place.readingSeconds + seconds)
        } else {
            places += StatsPlace(
                source = ReadingSource.ShishoApp, deviceId = ownDeviceId, deviceName = null,
                readingSeconds = if (listened) 0 else seconds, listeningSeconds = if (listened) seconds else 0,
            )
        }
        addYear(sessionYear)
    }
    // Each sitting's time is split at midnight and every part counted on its
    // own day, as the server counts it, so one across New Year's Eve doesn't
    // move between years once it syncs.
    for (sitting in uncounted) {
        val session = sitting.payload
        val added = sitting.seconds - sitting.counted
        val started = timestamp(session.startedAt)
        if (added <= 0 || started == null) continue
        val end = timestamp(session.endedAt) ?: started
        val from = UnsyncedReading.uncountedStart(started, end, sitting.seconds, sitting.counted)
        for (part in UnsyncedReading.splitByDay(from, end, added, zone)) {
            val day = part.day.split("-").mapNotNull { it.toLongOrNull() }
            val seconds = Math.round(part.seconds)
            if (day.size != 3 || (year != null && year != day[0]) || seconds <= 0) continue
            add(seconds, session, day[0], day[1])
        }
    }
    places.sortByDescending { it.readingSeconds + it.listeningSeconds }

    // Read-throughs ended here and not yet confirmed, and finishes the copy
    // counts that are rereads now and weren't, or the other way round, as one
    // ended here comes first or one deleted here goes.
    // Both among the finishes the copy counts, and those ended here, so one
    // the feed brought after the copy doesn't move a reread it counts, or
    // take away one it doesn't.
    val rereads = countedRereadIds(db, fetchedAt, cached.feedCursor)
    val copiedRereads = copiedRereadIds(db, fetchedAt, cached.feedCursor)
    class Ended(val id: Long, val outcome: String, val endDay: String, val endedHere: Boolean)
    db.query(
        """
        SELECT id, outcome, end_day, ended_here FROM read_throughs
        WHERE end_day IS NOT NULL AND (ended_here OR outcome = 'finished')
        """,
    ) { Ended(it.long("id"), it.string("outcome"), it.string("end_day"), it.boolean("ended_here")) }.forEach { rt ->
        val parts = rt.endDay.split("-").mapNotNull { it.toLongOrNull() }
        if (parts.size != 3 || (year != null && year != parts[0])) return@forEach
        if (!rt.endedHere) {
            val reread = rt.id in rereads
            if (reread != rt.id in copiedRereads) totals = totals.copy(rereads = maxOf(0, totals.rereads + if (reread) 1 else -1))
            return@forEach
        }
        if (rt.outcome == "finished") {
            totals = totals.copy(finished = totals.finished + 1, rereads = totals.rereads + if (rt.id in rereads) 1 else 0)
            addToPeriod(parts[0], if (year == null) null else parts[1]) { it.copy(finished = it.finished + 1) }
        } else {
            totals = totals.copy(didNotFinish = totals.didNotFinish + 1)
        }
        addYear(parts[0])
    }
    // Read-throughs deleted here that the copy still counts.
    for (ended in deletedEnds(db, fetchedAt, cached.feedCursor)) {
        val parts = ended.endDay.split("-").mapNotNull { it.toLongOrNull() }
        if (parts.size != 3 || (year != null && year != parts[0])) continue
        if (ended.outcome == "finished") {
            totals = totals.copy(
                finished = maxOf(0, totals.finished - 1),
                rereads = if (ended.id in copiedRereads) maxOf(0, totals.rereads - 1) else totals.rereads,
            )
            val month = if (year == null) null else parts[1]
            val index = periods.indexOfFirst { it.year == parts[0] && it.month == month }
            if (index >= 0) periods[index] = periods[index].let { it.copy(finished = maxOf(0, it.finished - 1)) }
        } else {
            totals = totals.copy(didNotFinish = maxOf(0, totals.didNotFinish - 1))
        }
    }
    return ReadingStats(
        stats = cached.copy(totals = totals, periods = periods, places = places, years = years), fetchedAt = fetchedAt, unsyncedSeconds = unsynced,
    )
}

/**
 * The finished Read-throughs among those a query selects, with their id,
 * book_id, begin_day, end_day, and outcome, that are rereads as the server
 * counts them (rereadIDs in pkg/reading/stats.go): each Book's finishes after
 * its first, ordered by end day, else begin day, then id. A Read-through with
 * neither day was recorded before any made here, and one made here gets its
 * server id after every synced one, so its negative id comes after theirs.
 * Two made here on the same day count one reread whichever comes first. One
 * whose Book was deleted is never a reread.
 */
private fun rereadIdsAmong(db: Db, source: String, vararg arguments: Any?): Set<Long> = db.query(
    """
    SELECT id FROM (
        SELECT id, ROW_NUMBER() OVER (
            PARTITION BY book_id ORDER BY COALESCE(end_day, begin_day, ''), id < 0, abs(id)) AS place
        FROM ($source) WHERE book_id IS NOT NULL AND outcome = 'finished')
    WHERE place > 1
    """,
    *arguments,
) { it.long(0) }.toSet()

/**
 * A Read-through the synced copy had ended when it was deleted here, with its
 * days and outcome as the server has them, and no Book when the server
 * deleted it, but the one it had before then, when the feed brought that.
 */
data class DeletedEnd(val id: Long, val bookId: Long?, val endDay: String, val outcome: String, val formerBookId: Long? = null)

/**
 * The Read-throughs deleted here that a copy of Reading Stats or the Calendar
 * fetched at fetchedAt still counts as finished or not finished: deleted by
 * the server's id once the synced copy had ended them ([keepDeletedReadThrough]),
 * whose delete the server hadn't taken in before the copy was fetched. A copy
 * saying the feed's cursor it reflects counts a finish the feed brought at or
 * before it. Without the cursor, or the finish's place in the feed, one the
 * feed brought only after the copy was fetched most likely ended after it
 * too, so the copy leaves it out. The rows go once every copy counts the
 * delete ([statsCaughtUp]).
 */
internal fun deletedEnds(db: Db, fetchedAt: Double, cursor: Long?): List<DeletedEnd> = db.query(
    """
    SELECT read_through_id, book_id, former_book_id, end_day, outcome FROM pending_read_through_deletes
    WHERE read_through_id IS NOT NULL AND end_day IS NOT NULL AND outcome IN ('finished', 'abandoned')
        AND (accepted_at IS NULL OR accepted_at >= ?) AND $END_COUNTED
    ORDER BY seq
    """,
    fetchedAt, cursor, cursor, fetchedAt,
) {
    DeletedEnd(it.long("read_through_id"), it.longOrNull("book_id"), it.string("end_day"), it.string("outcome"), it.longOrNull("former_book_id"))
}

/**
 * SQL holding for a Read-through, synced or deleted here, whose end a copy of
 * Reading Stats or the Calendar counts: one the feed brought at or before the
 * cursor the copy reflects, by where its end last changed (ended_seen_seq).
 * Without the cursor, or that place, one the feed brought only after the copy
 * was fetched most likely ended after it too, so the copy leaves it out. It
 * takes the cursor twice, then when the copy was fetched.
 */
private const val END_COUNTED = """CASE WHEN ? IS NOT NULL AND ended_seen_seq IS NOT NULL THEN ended_seen_seq <= ?
    ELSE ended_seen_at IS NULL OR ended_seen_at <= ? END"""

/**
 * The rereads a copy fetched at fetchedAt at cursor counts ([rereadIdsAmong]):
 * among the synced finishes it counts ([END_COUNTED]), less those whose delete
 * it counts, and with those deleted here it still counts once the feed has
 * taken them away.
 */
internal fun copiedRereadIds(db: Db, fetchedAt: Double, cursor: Long?): Set<Long> = rereadIdsAmong(
    db,
    """
    SELECT id, book_id, begin_day, end_day, outcome FROM synced_read_throughs WHERE $END_COUNTED AND id NOT IN (
        SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL AND accepted_at < ?)
    UNION ALL
    SELECT read_through_id, book_id, begin_day, end_day, outcome FROM pending_read_through_deletes p
    WHERE read_through_id IS NOT NULL AND outcome IS NOT NULL AND (accepted_at IS NULL OR accepted_at >= ?)
        AND $END_COUNTED AND NOT EXISTS (SELECT 1 FROM synced_read_throughs s WHERE s.id = p.read_through_id)
    """,
    cursor, cursor, fetchedAt, fetchedAt, fetchedAt, cursor, cursor, fetchedAt,
)

/**
 * The rereads among the Read-throughs as this device has them, of those a copy
 * fetched at fetchedAt at cursor counts ([END_COUNTED]) and those ended here,
 * which the copy is shown with.
 */
internal fun countedRereadIds(db: Db, fetchedAt: Double, cursor: Long?): Set<Long> = rereadIdsAmong(
    db,
    """
    SELECT id, book_id, begin_day, end_day, outcome FROM read_throughs
    WHERE ended_here OR id NOT IN (SELECT id FROM synced_read_throughs WHERE NOT ($END_COUNTED))
    """,
    cursor, cursor, fetchedAt,
)

/** The zone a server named, or null when this device doesn't know it. */
internal fun zoneOrNull(id: String?): ZoneId? = try {
    id?.takeIf { it.isNotEmpty() }?.let(ZoneId::of)
} catch (_: java.time.DateTimeException) {
    null
}
