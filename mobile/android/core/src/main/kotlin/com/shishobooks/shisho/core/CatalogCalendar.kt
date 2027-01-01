package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalEventType
import com.shishobooks.shisho.api.shishoapp.JournalPositionPayload
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.serialization.KSerializer
import java.time.Instant
import java.time.ZoneId
import java.util.Locale

/** What of Reading Stats' Calendar the device keeps a copy of, so the tab shows the last one offline. */
sealed interface CalendarCacheKey {
    /** The heatmap for a year, or the last 12 months when null. */
    data class Heatmap(val year: Int?) : CalendarCacheKey

    /** A month, 1 to 12, of the calendar. */
    data class Month(val year: Int, val month: Int) : CalendarCacheKey

    /** A day's detail, as YYYY-MM-DD. */
    data class Day(val day: String) : CalendarCacheKey

    val raw: String
        get() = when (this) {
            is Heatmap -> "heatmap:" + (year?.toString() ?: "last")
            is Month -> "calendar:" + "%04d-%02d".format(Locale.ROOT, year, month)
            is Day -> "day:$day"
        }

    /** The kind of copy this is, as its raw starts. */
    val kind: String get() = raw.substringBefore(':')

    companion object {
        /** The key whose raw is raw, or null for one it can't be. */
        fun of(raw: String): CalendarCacheKey? {
            val parts = raw.split(":", limit = 2)
            if (parts.size != 2) return null
            return when (parts[0]) {
                "heatmap" -> if (parts[1] == "last") Heatmap(null) else parts[1].toIntOrNull()?.let { Heatmap(it) }
                "calendar" -> parts[1].split("-").mapNotNull { it.toIntOrNull() }.takeIf { it.size == 2 }?.let { Month(it[0], it[1]) }
                "day" -> Day(parts[1])
                else -> null
            }
        }
    }
}

/** A response of the calendar's as last fetched, and the time zone its days are in, which the device lays its own reading over it in. */
data class CalendarCopy<T>(val value: T, val fetchedAt: Double, val zone: ZoneId?)

/**
 * How many copies of each kind the device keeps, the ones the Calendar
 * showed last, since a sync fetches every copy again (SyncEngine
 * refreshCalendar).
 */
internal val calendarKept = mapOf("heatmap" to 3, "calendar" to 6, "day" to 10)

/**
 * Keeps a response of the calendar's, fetched at fetchedAt, in zone, or in
 * the time zone Reading Stats last said without one. viewed is false for a
 * copy a sync fetched again, which leaves when the Calendar last showed it
 * alone, and which a copy the Calendar fetched since, newer, isn't replaced
 * by.
 */
suspend fun CatalogStore.saveCalendar(
    value: StatsHeatmapResponse, key: CalendarCacheKey.Heatmap, fetchedAt: Double, zone: String? = null, viewed: Boolean = true,
    now: Double = nowSeconds(),
) = saveCalendar(ShishoJson.encodeToString(StatsHeatmapResponse.serializer(), value), key, fetchedAt, zone, viewed, now)

suspend fun CatalogStore.saveCalendar(
    value: StatsCalendarResponse, key: CalendarCacheKey.Month, fetchedAt: Double, zone: String? = null, viewed: Boolean = true,
    now: Double = nowSeconds(),
) = saveCalendar(ShishoJson.encodeToString(StatsCalendarResponse.serializer(), value), key, fetchedAt, zone, viewed, now)

/** A day's detail keeps the time zone it names, or Reading Stats' without one. */
suspend fun CatalogStore.saveCalendar(
    value: StatsDayResponse, key: CalendarCacheKey.Day, fetchedAt: Double, zone: String? = value.timeZone.ifEmpty { null },
    viewed: Boolean = true, now: Double = nowSeconds(),
) = saveCalendar(ShishoJson.encodeToString(StatsDayResponse.serializer(), value), key, fetchedAt, zone, viewed, now)

private suspend fun CatalogStore.saveCalendar(
    body: String, key: CalendarCacheKey, fetchedAt: Double, zone: String?, viewed: Boolean, now: Double,
) = write { db ->
    val timeZone = zone ?: statsZone(db) ?: ""
    if (viewed) {
        db.execute(
            "INSERT OR REPLACE INTO calendar_cache (cache_key, body, fetched_at, time_zone, viewed_at) VALUES (?, ?, ?, ?, ?)",
            key.raw, body, fetchedAt, timeZone, now,
        )
        // The kind's oldest-shown copies past what's kept go.
        val pattern = key.kind + ":%"
        val old = db.query(
            """
            SELECT cache_key FROM calendar_cache WHERE cache_key LIKE ? AND cache_key NOT IN (
              SELECT cache_key FROM calendar_cache WHERE cache_key LIKE ? ORDER BY viewed_at DESC LIMIT ?)
            """,
            pattern, pattern, calendarKept[key.kind] ?: 6,
        ) { it.string(0) }
        if (old.isNotEmpty()) db.execute("DELETE FROM calendar_cache WHERE cache_key IN (${old.joinToString(",") { "?" }})", *old.toTypedArray())
    } else {
        db.execute(
            "UPDATE calendar_cache SET body = ?, fetched_at = ?, time_zone = ? WHERE cache_key = ? AND fetched_at < ?",
            body, fetchedAt, timeZone, key.raw, fetchedAt,
        )
    }
}

suspend fun CatalogStore.deleteCalendar(key: CalendarCacheKey) = write { db -> db.execute("DELETE FROM calendar_cache WHERE cache_key = ?", key.raw) }

// Keeping copies current

/**
 * What the calendar's rule for a position needs of its File (changesCalendar).
 * finished is its Book having a finished Read-through and none underway, so a
 * place in it can take back an automatic finish.
 */
data class CalendarFile(val file: LayerFile, val finished: Boolean)

/**
 * Whether row can change what the calendar shows, with files, the Files of
 * the positions in it (calendarFiles). A position at the end, by the server's
 * rule (ReadingLayer.reachesEnd), can finish a Read-through. And the server
 * takes back an automatic finish when the reader that made it moves back from
 * the end soon after, which the device can't tell apart from other places, so
 * any place in a Book finished with nothing underway counts. A supplement's
 * place is never the Book's, and one in a File the device doesn't have counts.
 */
internal fun changesCalendar(row: JournalRow, files: Map<Long, CalendarFile>): Boolean = when (JournalEventType.of(row.type)) {
    JournalEventType.ReadingSession, JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish,
    JournalEventType.ReadThroughAbandon, JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume,
    JournalEventType.ReadThroughDelete, JournalEventType.ReferenceMark, JournalEventType.ReferenceRemove,
    -> true
    JournalEventType.ReadingPosition -> {
        val position = positionOf(row)
        val file = position?.let { files[it.fileId] }
        when {
            position == null || file == null -> true
            file.file.supplement -> false
            else -> position.atEnd || file.finished || ReadingLayer.reachesEnd(file.file, position.seconds, position.page)
        }
    }
    else -> false
}

private fun positionOf(row: JournalRow): JournalPositionPayload? = try {
    ShishoJson.decodeFromString(JournalPositionPayload.serializer(), row.payload)
} catch (_: IllegalArgumentException) {
    null
}

/** The Files of the positions in rows, for changesCalendar. */
internal fun calendarFiles(db: Db, rows: List<JournalRow>): Map<Long, CalendarFile> {
    val ids = rows.filter { it.type == JournalEventType.ReadingPosition.raw }.mapNotNull { positionOf(it)?.fileId }.toSet()
    if (ids.isEmpty()) return emptyMap()
    return db.query(
        """
        SELECT f.id, f.book_id, f.file_role, f.page_count, f.duration_seconds,
            EXISTS (SELECT 1 FROM read_throughs WHERE book_id = f.book_id AND outcome = 'finished')
                AND NOT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = f.book_id AND outcome = 'underway') AS finished
        FROM book_files f WHERE f.id IN (${idList(ids)})
        """,
    ) {
        val file = LayerFile(
            bookId = it.long("book_id"), supplement = it.string("file_role") == "supplement", pageCount = it.longOrNull("page_count"),
            duration = it.doubleOrNull("duration_seconds"),
        )
        it.long("id") to CalendarFile(file, it.boolean("finished"))
    }.toMap()
}

/**
 * Notes that rows, about to be sent, can change what the calendar shows, so
 * the next sync that reaches the Calendar's routes fetches every copy again
 * (calendarCopiesToRefresh). The server decides which days they land on, by
 * its clock and rules, so the device doesn't guess. It's noted before
 * sending, whatever the server lists, so a sync that stops once the server
 * took them in still leaves it for later.
 */
suspend fun CatalogStore.markCalendarStale(rows: List<JournalRow>, at: Double = nowSeconds()) = write { db ->
    val files = calendarFiles(db, rows)
    if (rows.any { changesCalendar(it, files) }) db.execute("INSERT INTO calendar_stale (marked_at) VALUES (?)", at)
}

/**
 * The calendar copies a sync fetches again: every one, once changes were
 * noted by markCalendarStale, and none otherwise. First, when Reading Stats
 * now say another time zone than a copy was kept in, the copy goes, since
 * its days are another zone's.
 */
suspend fun CatalogStore.calendarCopiesToRefresh(): List<CalendarCacheKey> = write { db ->
    statsZone(db)?.let { zone ->
        if (db.first("SELECT EXISTS (SELECT 1 FROM calendar_cache WHERE time_zone != ?)", zone) { it.long(0) != 0L } == true) {
            db.execute("DELETE FROM calendar_cache WHERE time_zone != ?", zone)
        }
    }
    val stale = db.first("SELECT EXISTS (SELECT 1 FROM calendar_stale)") { it.long(0) != 0L } ?: false
    if (!stale) return@write emptyList()
    db.query("SELECT cache_key FROM calendar_cache ORDER BY cache_key") { it.string(0) }.mapNotNull(CalendarCacheKey::of)
}

/** Forgets the changes noted before at, once a sync has fetched every copy again or dropped it. */
suspend fun CatalogStore.calendarRefreshed(before: Double) = write { db -> db.execute("DELETE FROM calendar_stale WHERE marked_at < ?", before) }

/** The copy kept for key, or null before it was fetched. */
fun <T> calendarCopy(db: Db, key: CalendarCacheKey, serializer: KSerializer<T>): CalendarCopy<T>? {
    val (body, fetchedAt, zone) = db.first("SELECT body, fetched_at, time_zone FROM calendar_cache WHERE cache_key = ?", key.raw) {
        Triple(it.string("body"), it.double("fetched_at"), it.string("time_zone"))
    } ?: return null
    val value = try {
        ShishoJson.decodeFromString(serializer, body)
    } catch (_: IllegalArgumentException) {
        return null
    }
    return CalendarCopy(value, fetchedAt, zoneOrNull(zone))
}

/** The Books in the catalog among ids, by id, for the calendar's links. */
fun calendarBooks(db: Db, ids: Collection<Long>): Map<Long, BookSummary> = bookSummaries(db, ids.toSet())

// This device's reading not synced yet

/**
 * The time zone the server groups days in, from Reading Stats' copy, as the
 * Overview places this device's reading; the device's own before any copy.
 */
fun calendarZone(db: Db): ZoneId = zoneOrNull(statsZone(db)) ?: ZoneId.systemDefault()

/**
 * This year in the time zone the server dates reading in (calendarZone),
 * which is the year Reading Stats open on, as the web picks it. The phone's
 * own year can be another near New Year, and this device's reading would
 * then count in a year the Overview doesn't show.
 */
fun thisYear(db: Db, now: Instant = Instant.now()): Int = now.atZone(calendarZone(db)).year

/** The time zone the newest copy of Reading Stats names, as the server wrote it, or null before any copy. */
internal fun statsZone(db: Db): String? = newestStats(db)?.timeZone?.ifEmpty { null }

/** The copy of Reading Stats fetched last, which says the user's time zone as it is now, or null before any copy. */
internal fun newestStats(db: Db): StatsResponse? {
    val body = db.first("SELECT body FROM stats_cache ORDER BY fetched_at DESC, range_key LIMIT 1") { it.string(0) } ?: return null
    return try {
        ShishoJson.decodeFromString(StatsResponse.serializer(), body)
    } catch (_: IllegalArgumentException) {
        null
    }
}

/** This device's name as the server last said it, in Reading Stats' places, or null before it has. */
internal fun ownDeviceName(db: Db, deviceId: String): String? {
    if (deviceId.isEmpty()) return null
    for (body in db.query("SELECT body FROM stats_cache ORDER BY range_key") { it.string(0) }) {
        val stats = try {
            ShishoJson.decodeFromString(StatsResponse.serializer(), body)
        } catch (_: IllegalArgumentException) {
            continue
        }
        stats.places.firstOrNull { it.deviceId == deviceId }?.deviceName?.takeIf { it.isNotEmpty() }?.let { return it }
    }
    return null
}

/**
 * The sittings of this device's reading a calendar copy fetched at fetchedAt
 * doesn't count all of, by the Overview's rule (UnsyncedReading.uncounted),
 * each with its Book named from the catalog. Without a copy (null), none of
 * it is counted but what every copy of Reading Stats counts.
 */
internal fun unsyncedCalendarSessions(db: Db, fetchedAt: Double?): List<UnsyncedCalendarSession> {
    val uncounted = UnsyncedReading.uncounted(sessionSnapshots(db), countedSessions(db), fetchedAt ?: 0.0).filter { it.seconds - it.counted > 0 }
    if (uncounted.isEmpty()) return emptyList()
    data class FileRow(val fileType: String, val bookId: Long, val title: String)
    val files = db.query(
        "SELECT f.id, f.file_type, f.book_id, b.title FROM book_files f JOIN books b ON b.id = f.book_id WHERE f.id IN (${idList(uncounted.map { it.payload.fileId }.toSet())})",
    ) { it.long("id") to FileRow(it.string("file_type"), it.long("book_id"), it.string("title")) }.toMap()
    return uncounted.mapNotNull { sitting ->
        val session = sitting.payload
        val started = timestamp(session.startedAt) ?: return@mapNotNull null
        val ended = timestamp(session.endedAt) ?: return@mapNotNull null
        val file = files[session.fileId]
        // A File no longer in the catalog still counts, under a Book the
        // calendar can't name.
        val book = file?.let { StatsBookRef(key = "book-${it.bookId}", title = it.title, bookId = it.bookId) }
            ?: StatsBookRef(key = "file-${session.fileId}", removed = true)
        UnsyncedCalendarSession(
            book = book, listening = file?.let { FileTypes.isAudiobook(it.fileType) } ?: false, startedAt = started, endedAt = ended,
            seconds = sitting.seconds, counted = sitting.counted, startPercentage = session.startPercentage, endPercentage = session.endPercentage,
        )
    }
}

/** The Read-throughs finished on this device that the server hasn't confirmed, as the Overview counts them, each on its end day. */
internal fun unsyncedFinishes(db: Db): List<UnsyncedFinish> = db.query(
    """
    SELECT rt.id, rt.book_id, rt.end_day, rt.book_title, b.id AS present, b.title FROM read_throughs rt
    LEFT JOIN books b ON b.id = rt.book_id
    WHERE rt.ended_here AND rt.outcome = 'finished' AND rt.end_day IS NOT NULL
    ORDER BY rt.end_day, rt.id
    """,
) { row ->
    val bookId = row.longOrNull("book_id")
    val book = if (bookId != null) {
        val present = row.longOrNull("present")
        StatsBookRef(
            key = "book-$bookId", title = row.stringOrNull("title") ?: row.stringOrNull("book_title") ?: "", removed = present == null,
            bookId = present,
        )
    } else {
        StatsBookRef(key = "read-through-${row.long("id")}", title = row.stringOrNull("book_title") ?: "", removed = true)
    }
    UnsyncedFinish(book, row.string("end_day"))
}

/**
 * The finishes a calendar copy fetched at fetchedAt, at the feed's cursor,
 * shows that were deleted here ([deletedEnds]), each on the day the server
 * ended it, unless the Book still has a finish on that day. One whose Book was
 * deleted goes by the Read-through's own key, as the server lists it, and by
 * its Book's too, as a copy fetched before the Book was deleted lists it.
 */
internal fun deletedFinishes(db: Db, fetchedAt: Double?, cursor: Long?): List<UnsyncedFinish> {
    if (fetchedAt == null) return emptyList()
    return deletedEnds(db, fetchedAt, cursor).filter { ended ->
        val book = ended.bookId ?: return@filter ended.outcome == "finished"
        ended.outcome == "finished" && db.first(
            "SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'finished' AND end_day = ?)", book, ended.endDay,
        ) { it.long(0) != 0L } != true
    }.flatMap { ended ->
        val book = ended.bookId ?: return@flatMap listOfNotNull(
            UnsyncedFinish(StatsBookRef(key = "read-through-${ended.id}", removed = true), ended.endDay),
            ended.formerBookId?.let { UnsyncedFinish(StatsBookRef(key = "book-$it", removed = true), ended.endDay) },
        )
        listOf(UnsyncedFinish(StatsBookRef(key = "book-$book", bookId = book), ended.endDay))
    }
}

/**
 * The heatmap for year, or the last 12 months, as Reading Stats' Calendar
 * shows it: the copy with this device's reading not synced yet laid over it,
 * or that reading alone, maybe none, before any copy.
 */
fun calendarHeatmap(db: Db, year: Int?, now: Double = nowSeconds()): CalendarShown<StatsHeatmapResponse> {
    val copy = calendarCopy(db, CalendarCacheKey.Heatmap(year), StatsHeatmapResponse.serializer())
    val zone = copy?.zone ?: calendarZone(db)
    val shown = CalendarLayering.heatmap(
        copy?.value, year, UnsyncedReading.day(now, zone), unsyncedCalendarSessions(db, copy?.fetchedAt), unsyncedFinishes(db), zone,
    )
    return CalendarShown(shown, deviceOnly = copy == null)
}

/** A month of the calendar as shown, as calendarHeatmap. */
fun calendarMonth(db: Db, year: Int, month: Int): CalendarShown<StatsCalendarResponse>? {
    val copy = calendarCopy(db, CalendarCacheKey.Month(year, month), StatsCalendarResponse.serializer())
    val shown = CalendarLayering.month(
        copy?.value, year, month, unsyncedCalendarSessions(db, copy?.fetchedAt), unsyncedFinishes(db), copy?.zone ?: calendarZone(db),
        deletedFinishes(db, copy?.fetchedAt, copy?.value?.feedCursor),
    ) ?: return null
    return CalendarShown(shown, deviceOnly = copy == null)
}

/**
 * A day's detail as shown, as calendarHeatmap, its Sessions not synced yet
 * named for this device: by the server's name for it, or deviceName before
 * the server has said.
 */
fun calendarDay(db: Db, day: String, ownDeviceId: String, deviceName: String?): CalendarShown<CalendarDayDetail> {
    val copy = calendarCopy(db, CalendarCacheKey.Day(day), StatsDayResponse.serializer())
    val shown = CalendarLayering.day(
        copy?.value, day, unsyncedCalendarSessions(db, copy?.fetchedAt), unsyncedFinishes(db), copy?.zone ?: calendarZone(db), ownDeviceId,
        ownDeviceName(db, ownDeviceId) ?: deviceName, deletedFinishes(db, copy?.fetchedAt, copy?.value?.feedCursor),
    )
    return CalendarShown(shown, deviceOnly = copy == null)
}
