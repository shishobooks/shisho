package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import java.time.Instant
import java.time.ZoneId

/**
 * One snapshot of a sitting's Reading Session made on this device: waiting
 * in the journal, or taken in by the server and kept in unstated_sessions
 * until every copy of Reading Stats and the Calendar counts it.
 */
data class SessionSnapshot(
    val eventId: String,
    val payload: JournalSessionPayload,
    /** When the server took it in, or null while it waits to be sent. */
    val acceptedAt: Double?,
    /** Its place in the journal, or null for one taken in before the server's order was kept. */
    val seq: Long? = null,
) {
    /** The sitting it belongs to: every snapshot of a sitting carries its id, and one without stands alone. */
    val key: String get() = payload.sessionId.ifEmpty { "event:$eventId" }
}

/**
 * A sitting a copy of the server's stats doesn't count all of: its latest
 * snapshot, and the seconds of it the copy already counts, which an earlier
 * snapshot the server took in before the copy was fetched holds.
 */
data class UncountedSession(val key: String, val payload: JournalSessionPayload, val counted: Double) {
    val seconds: Double get() = sessionSeconds(payload)
}

/** A stretch of a sitting on one day, YYYY-MM-DD. */
data class DayPart(val day: String, val seconds: Double)

/**
 * This device's reading that a copy of the server's stats doesn't count yet,
 * shared by Reading Stats' Overview and its Calendar so both drop a sitting
 * by the same rule once the server's copy counts it.
 */
object UnsyncedReading {
    /**
     * The sittings a copy fetched at fetchedAt doesn't count all of. A
     * snapshot the server took in before the fetch is counted by it, as is
     * what counted (counted_sessions) says of sittings taken in before every
     * copy was fetched; each sitting's latest snapshot adds only what it has
     * past that. Sorted by key.
     */
    fun uncounted(snapshots: List<SessionSnapshot>, counted: Map<String, Double>, fetchedAt: Double): List<UncountedSession> {
        val total = counted.toMutableMap()
        val latest = mutableMapOf<String, JournalSessionPayload>()
        for (snapshot in snapshots) {
            val key = snapshot.key
            val accepted = snapshot.acceptedAt
            if (accepted != null && accepted < fetchedAt) {
                total[key] = maxOf(total[key] ?: 0.0, sessionSeconds(snapshot.payload))
                continue
            }
            val kept = latest[key]
            if (kept != null && (timestamp(kept.endedAt) ?: 0.0) >= (timestamp(snapshot.payload.endedAt) ?: 0.0)) continue
            latest[key] = snapshot.payload
        }
        return latest.keys.sorted().map { UncountedSession(it, latest.getValue(it), total[it] ?: 0.0) }
    }

    /**
     * How a stretch of time from start to end, seconds long, falls on the
     * days of zone, split at local midnight in proportion to the time on each,
     * as the server's splitByDay does. A stretch that doesn't move forward is
     * all on its first day.
     */
    fun splitByDay(start: Double, end: Double, seconds: Double, zone: ZoneId): List<DayPart> {
        if (end <= start) return listOf(DayPart(day(start, zone), seconds))
        val span = end - start
        val parts = mutableListOf<DayPart>()
        var current = start
        while (current < end) {
            // The day's own end, not a day after its start: a day that begins
            // late, at 01:00 where clocks skip midnight, still ends at the
            // next midnight.
            val date = instant(current).atZone(zone).toLocalDate()
            var next = date.plusDays(1).atStartOfDay(zone).toInstant().toEpochMilli() / 1000.0
            if (next <= current) next = current + 3600
            if (next > end) next = end
            parts += DayPart(day(current, zone), seconds * (next - current) / span)
            current = next
        }
        return parts
    }

    /**
     * Where the time a copy doesn't count of a sitting begins: past the share
     * of it from start to end that counted seconds, of its total, already
     * brought.
     */
    fun uncountedStart(start: Double, end: Double, seconds: Double, counted: Double): Double {
        val span = end - start
        if (span <= 0 || seconds <= 0 || counted <= 0) return start
        return start + span * minOf(counted / seconds, 1.0)
    }

    /** The day an instant, in seconds since 1970, falls on in zone. */
    fun day(at: Double, zone: ZoneId): String = instant(at).atZone(zone).toLocalDate().toString()

    private fun instant(at: Double) = Instant.ofEpochMilli(Math.round(at * 1000))
}

/**
 * Every snapshot of this device's Reading Sessions the stats may not count
 * yet: those waiting in the journal, and those the server took in that some
 * copy may not count. A Read-through deleted here takes its sessions with it,
 * as the server's delete does, until the copies count the delete
 * ([PendingDelete.deletes]). A session's day is the one the Calendar places
 * it on, in the user's time zone. The server places a sitting once, by its
 * first snapshot, and its later snapshots only extend it, or change nothing
 * once it's deleted, so every snapshot goes where the first did.
 */
internal fun sessionSnapshots(db: Db): List<SessionSnapshot> {
    val snapshots = db.query(
        """
        SELECT event_id, payload, NULL AS accepted_at, seq FROM journal WHERE type = 'reading_session'
        UNION ALL SELECT event_id, payload, accepted_at, seq FROM unstated_sessions
        """,
    ) { row ->
        sessionPayload(row.string("payload"))?.let { SessionSnapshot(row.string("event_id"), it, row.doubleOrNull("accepted_at"), row.longOrNull("seq")) }
    }
        .filterNotNull()
    if (snapshots.isEmpty()) return snapshots
    val zone = calendarZone(db)
    val deleted = deletedReadThroughs(db, zone)
    if (deleted.isEmpty()) return snapshots
    // Each sitting's first place in the journal, unless one of its snapshots
    // was taken in before the places were kept.
    val first = mutableMapOf<String, Long>()
    val unplaced = mutableSetOf<String>()
    fun place(key: String, seq: Long?) {
        if (seq == null) unplaced += key else first[key] = minOf(first[key] ?: seq, seq)
    }
    db.query("SELECT session_id, seq FROM counted_sessions") { it.string(0) to it.longOrNull(1) }.forEach { (key, seq) -> place(key, seq) }
    snapshots.forEach { place(it.key, it.seq) }
    val files = snapshots.map { it.payload.fileId }.toSet()
    val books = db.query("SELECT id, book_id FROM book_files WHERE id IN (${idList(files)})") { it.long("id") to it.long("book_id") }.toMap()
    return snapshots.filter { snapshot ->
        val book = books[snapshot.payload.fileId]
        val started = timestamp(snapshot.payload.startedAt)
        if (book == null || started == null) return@filter true
        !PendingDelete.deletes(deleted, book, started, day(started, zone), if (snapshot.key in unplaced) null else first[snapshot.key])
    }
}

/** The seconds of each sitting every copy counts, by its id. */
internal fun countedSessions(db: Db): Map<String, Double> =
    db.query("SELECT session_id, seconds FROM counted_sessions") { it.string("session_id") to it.double("seconds") }.toMap()

/** Whether each File is listened to, an audiobook, by id. */
internal fun listenedFiles(db: Db, ids: Set<Long>): Map<Long, Boolean> {
    if (ids.isEmpty()) return emptyMap()
    return db.query("SELECT id, file_type FROM book_files WHERE id IN (${idList(ids)})") {
        it.long("id") to FileTypes.isAudiobook(it.string("file_type"))
    }.toMap()
}
