package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedReadingPosition
import com.shishobooks.shisho.api.shishoapp.JournalEventType
import com.shishobooks.shisho.api.shishoapp.JournalPositionPayload
import com.shishobooks.shisho.api.shishoapp.JournalReadThroughDeletePayload
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import java.time.Instant
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import java.util.UUID
import kotlinx.serialization.json.Json

/** An audiobook File as the player needs it, from the device's copy of the catalog. */
data class ListeningFile(
    val fileId: Long,
    val book: BookSummary,
    /** Keys the File's own cover, which can differ from its Book's; empty when it has none. */
    val coverVersion: String,
    /** The File's label among its Book's Files. */
    val displayName: String,
    val narrators: List<String>,
    /** The narrators' Persons, in the same order, so each name links to its page. */
    val narratorIds: List<Long>,
    val authors: List<BookDetail.Author>,
    /** The Book's first Series and its place in it, which Now Playing's header names. */
    val series: BookDetail.Series?,
    /** The real length, which speed doesn't change. */
    val duration: Double,
    /** Shisho's chapters, top level only, in order (ADR 0022). */
    val chapters: List<AudioChapter>,
    /**
     * An audiobook type ([FileTypes.audiobooks]), which its cover is keyed
     * by.
     */
    val fileType: String,
    /**
     * Its Tracks in play order (ADR 0035), from a server speaking app
     * protocol 2. Empty from one speaking protocol 1, whose audiobook is one
     * Track at the File's own routes.
     */
    val tracks: List<AudioTrack> = emptyList(),
) {
    /** Plays as several Tracks on one timeline ([TrackTimeline]), rather than the File's one file. */
    val isMultiTrack: Boolean get() = tracks.size > 1
}

/** How far through a Book's audiobook the user is, for its Book page. */
data class ListenProgress(
    val fileId: Long,
    val seconds: Double,
    val duration: Double,
    /** A Read-through of the Book is underway. */
    val underway: Boolean,
    /** The File's label, which says which one plays when the Book has more than one audiobook. */
    val fileName: String,
    val audiobookCount: Int,
    /** How big the File is, said before it's been listened to. */
    val sizeBytes: Long,
    /** Who narrates it, which also says which one plays. */
    val narrators: List<String> = emptyList(),
    /** Its chapters, to name the one the user is in. */
    val chapters: List<AudioChapter> = emptyList(),
) {
    val fraction: Double get() = if (duration > 0) (seconds / duration).coerceIn(0.0, 1.0) else 0.0
}

/** Where the player is in the File it has. */
data class PlayerPlace(val fileId: Long, val seconds: Double, val duration: Double)

/**
 * How far through a File its row on the Book page says the user is, so it
 * says what the Listen card does, as on iOS: for an audiobook, the
 * player's place, live while it has the File, then the Listen card's when
 * it's about the File; otherwise the place saved with its percentage.
 */
object FileProgress {
    fun shown(fileId: Long, audiobook: Boolean, saved: Double?, listen: ListenProgress?, player: PlayerPlace?, read: ReadProgress? = null): Double? {
        // The Read card's place when it's about this File, so both say the same.
        if (read != null && read.fileId == fileId) return if (read.percentage > 0.001 || saved != null) read.percentage else null
        if (!audiobook) return saved
        if (player != null && player.fileId == fileId && player.duration > 0) return (player.seconds / player.duration).coerceIn(0.0, 1.0)
        if (listen != null && listen.fileId == fileId) return if (listen.seconds > 1) listen.fraction else saved
        return saved
    }

    /**
     * Whether the File page offers to clear the File's saved place, as the
     * iOS app's does: a place saved, or listened to past its first second. A
     * File loaded into the player and not played has none, though its place
     * shows.
     */
    fun hasSavedPlace(fileId: Long, saved: Double?, listen: ListenProgress?): Boolean =
        saved != null || (listen != null && listen.fileId == fileId && listen.seconds > 1)
}

/** A change the server refused, for the user to read. */
data class JournalNote(val id: Long, val at: Double, val eventType: String, val reason: String)

/** A journal event waiting to be sent. */
data class JournalRow(
    val seq: Long, val eventId: String, val type: String, val at: Double, val payload: String,
    val fileId: Long? = null, val bookId: Long? = null,
    /** An earlier batch sent it, so the server may have it whatever becomes of this one. */
    val sentBefore: Boolean = false,
    /** A batch sent it to a server that didn't keep what it made, so no delete can name it (ADR 0033). */
    val sentUnnamed: Boolean = false,
    /**
     * What's sent for it instead of payload, which the journal keeps as the
     * change is laid over the record: a Read-through delete named by the
     * event that made the Read-through (ADR 0033).
     */
    val wirePayload: String? = null,
)

/** Times as the journal sends them: RFC 3339 with milliseconds. */
object JournalTime {
    private val format = DateTimeFormatter.ISO_INSTANT

    fun string(seconds: Double): String =
        format.format(Instant.ofEpochMilli(Math.round(seconds * 1000)).truncatedTo(ChronoUnit.MILLIS)).let { text ->
            // ISO_INSTANT leaves out a zero fraction; the journal always has one.
            if (text.contains('.')) text else text.removeSuffix("Z") + ".000Z"
        }
}

/**
 * Payloads as the journal sends them: every field, so a zero is said rather
 * than left to the server's default, and no nulls.
 */
internal val journalJson = Json(ShishoJson) {
    encodeDefaults = true
    explicitNulls = false
}

private const val POSITION = "reading_position"

// Reading

/**
 * The audiobook File of bookId the Listen button plays: the one listened to
 * most recently on any device, or else the first, or null when the Book has
 * none.
 */
fun audiobookFileId(db: Db, bookId: Long): Long? = db.first(
    """
    SELECT f.id FROM book_files f
    LEFT JOIN local_positions l ON l.file_id = f.id
    LEFT JOIN reading_positions p ON p.file_id = f.id
    WHERE f.book_id = ? AND f.file_type IN (${FileTypes.audiobookSql}) AND f.file_role != 'supplement' AND ${openableFile("f")}
    ORDER BY MAX(COALESCE(l.updated_at, 0), COALESCE(p.occurred_at, 0)) DESC, f.position
    LIMIT 1
    """,
    bookId,
) { it.long(0) }

fun listeningFile(db: Db, fileId: Long): ListeningFile? {
    // Only an audiobook this version can open is listened to, whichever
    // File was asked for.
    val file = book(db, db.first("SELECT book_id FROM book_files WHERE id = ? AND ${openableFile("")}", fileId) { it.long(0) } ?: return null)
        ?.let { book -> book.files.firstOrNull { it.id == fileId }?.let { book to it } }
        ?.takeIf { FileTypes.isAudiobook(it.second.fileType) } ?: return null
    val (book, row) = file
    return ListeningFile(
        fileId = fileId, book = book.summary, coverVersion = row.coverVersion, displayName = row.displayName,
        narrators = row.narrators.map { it.name }, narratorIds = row.narrators.map { it.personId }, authors = book.authors, series = book.series.firstOrNull(),
        duration = row.durationSeconds ?: 0.0, chapters = audioChapters(db, fileId), fileType = row.fileType, tracks = row.tracks,
    )
}

/** The File's top-level chapters with a start time. */
fun audioChapters(db: Db, fileId: Long): List<AudioChapter> = db.query(
    "SELECT title, start_ms FROM book_file_chapters WHERE file_id = ? AND parent_id IS NULL AND start_ms IS NOT NULL ORDER BY position",
    fileId,
) { AudioChapter(it.string("title"), it.long("start_ms") / 1000.0) }

/**
 * The server's place in a File, in seconds. A place another reader left
 * only as a percentage is placed by the File's length.
 */
fun serverPlace(db: Db, fileId: Long): ServerPlace? = db.first(
    """
    SELECT p.seconds, p.cfi, p.page, p.percentage, p.occurred_at, p.device_id, p.device_name, p.source, f.duration_seconds
    FROM reading_positions p LEFT JOIN book_files f ON f.id = p.file_id
    WHERE p.file_id = ?
    """,
    fileId,
) {
    val percentage = it.double("percentage")
    ServerPlace(
        seconds = it.doubleOrNull("seconds") ?: (percentage * (it.doubleOrNull("duration_seconds") ?: 0.0)),
        occurredAt = it.double("occurred_at"), deviceId = it.stringOrNull("device_id"), source = it.string("source"),
        cfi = it.stringOrNull("cfi"), percentage = percentage, page = it.longOrNull("page"), deviceName = it.stringOrNull("device_name"),
    )
}

fun localPlace(db: Db, fileId: Long): LocalPlace? {
    val pending = hasPendingMoves(db, fileId)
    return db.first(
        """
        SELECT seconds, cfi, page, percentage, updated_at, base_occurred_at, offer_seconds, offer_cfi, offer_page, offer_percentage,
            offer_occurred_at, offer_source, offer_device_id, offer_device_name
        FROM local_positions WHERE file_id = ?
        """,
        fileId,
    ) {
        val offerSeconds = it.doubleOrNull("offer_seconds")
        val offerAt = it.doubleOrNull("offer_occurred_at")
        val offer = if (offerSeconds != null && offerAt != null) {
            ServerPlace(
                seconds = offerSeconds, occurredAt = offerAt, deviceId = it.stringOrNull("offer_device_id"),
                source = it.stringOrNull("offer_source") ?: "", cfi = it.stringOrNull("offer_cfi"),
                percentage = it.doubleOrNull("offer_percentage") ?: 0.0, page = it.longOrNull("offer_page"),
                deviceName = it.stringOrNull("offer_device_name"),
            )
        } else {
            null
        }
        LocalPlace(
            seconds = it.double("seconds"), updatedAt = it.double("updated_at"), pending = pending,
            base = it.doubleOrNull("base_occurred_at"), offer = offer, cfi = it.stringOrNull("cfi"), percentage = it.double("percentage"),
            page = it.longOrNull("page"),
        )
    }
}

fun hasPendingMoves(db: Db, fileId: Long): Boolean =
    db.first("SELECT EXISTS (SELECT 1 FROM journal WHERE type = ? AND file_id = ? AND held_for IS NULL)", POSITION, fileId) {
        it.long(0) != 0L
    } ?: false

/**
 * The Book's audiobook progress, or null when it has no audiobook. With
 * fileId, the progress of that audiobook File, for its own page, which
 * needn't say which File it is.
 */
fun listenProgress(db: Db, bookId: Long, fileId: Long? = null, ownDeviceId: String): ListenProgress? {
    val id = fileId ?: audiobookFileId(db, bookId) ?: return null
    val file = listeningFile(db, id) ?: return null
    val choice = PlaceRules.open(localPlace(db, id), serverPlace(db, id), ownDeviceId)
    val underway = db.first("SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'underway')", bookId) {
        it.long(0) != 0L
    } ?: false
    val audiobooks = db.first(
        "SELECT COUNT(*) FROM book_files WHERE book_id = ? AND file_type IN (${FileTypes.audiobookSql}) AND file_role != 'supplement'", bookId,
    ) { it.int(0) } ?: 1
    val size = db.first("SELECT size_bytes FROM book_files WHERE id = ?", id) { it.long(0) } ?: 0
    return ListenProgress(
        fileId = id, seconds = choice.start, duration = file.duration, underway = underway, fileName = file.displayName,
        audiobookCount = if (fileId == null) audiobooks else 1, sizeBytes = size, narrators = file.narrators, chapters = file.chapters,
    )
}

fun journalNotes(db: Db): List<JournalNote> = db.query("SELECT id, at, event_type, reason FROM journal_notes ORDER BY id") {
    JournalNote(it.long("id"), it.double("at"), it.string("event_type"), it.string("reason"))
}

/** How many changes wait to be sent. */
fun pendingCount(db: Db): Int = db.first("SELECT COUNT(*) FROM journal") { it.int(0) } ?: 0

/**
 * How many changes a sync would send now: those the server didn't
 * understand wait for its capabilities to change, which a sync finds.
 */
fun sendableCount(db: Db): Int = db.first("SELECT COUNT(*) FROM journal WHERE held_for IS NULL") { it.int(0) } ?: 0

/** The sitting being timed, kept across launches. */
fun openSitting(db: Db): ListeningSitting? = db.first("SELECT sitting FROM open_sitting WHERE id = 1") { it.string(0) }?.let {
    try {
        ShishoJson.decodeFromString(ListeningSitting.serializer(), it)
    } catch (_: IllegalArgumentException) {
        null
    }
}

/**
 * The File most recently listened to on this device, for the mini player to
 * show paused when the app starts.
 */
fun lastListenedFile(db: Db): Long? = db.first(
    """
    SELECT l.file_id FROM local_positions l JOIN book_files f ON f.id = l.file_id
    WHERE f.file_type IN (${FileTypes.audiobookSql}) AND ${openableFile("f")} ORDER BY l.updated_at DESC LIMIT 1
    """,
) { it.long(0) }

// Recording

/**
 * Keeps another device's place as an offer when it arrives while this
 * device has moves of its own to send, since sending them may replace it on
 * the server. A newer one replaces an offer kept already, and the same move
 * sent again, as when its Device is renamed or deleted, brings the Device's
 * name up to date, and a CFI the server gives a KOReader or Kobo place it
 * once sent without one.
 */
internal fun keepOffer(db: Db, position: FeedReadingPosition, ownDeviceId: String) {
    if (ownDeviceId.isEmpty() || position.deviceId == ownDeviceId) return
    val occurredAt = timestamp(position.occurredAt) ?: return
    val place = serverPlace(db, position.fileId) ?: return
    val offered = db.first("SELECT offer_seconds IS NOT NULL FROM local_positions WHERE file_id = ?", position.fileId) {
        it.long(0) != 0L
    } ?: false
    if (!offered && !hasPendingMoves(db, position.fileId)) return
    val source = position.source.raw
    db.execute(
        """
        UPDATE local_positions SET offer_seconds = ?, offer_cfi = ?, offer_page = ?, offer_percentage = ?, offer_occurred_at = ?,
            offer_source = ?, offer_device_id = ?, offer_device_name = ?
        WHERE file_id = ? AND ? > COALESCE(base_occurred_at, 0) AND ? > COALESCE(offer_occurred_at, 0)
        """,
        place.seconds, place.cfi, place.page, place.percentage, occurredAt, source, position.deviceId, position.deviceName,
        position.fileId, occurredAt, occurredAt,
    )
    // The same move by ServerPlace.isSameMove: another Device's move at the
    // same moment is a different one.
    db.execute(
        """
        UPDATE local_positions SET offer_device_id = ?, offer_device_name = ?, offer_cfi = COALESCE(offer_cfi, ?)
        WHERE file_id = ? AND offer_occurred_at = ? AND offer_source = ? AND offer_seconds = ?
            AND (offer_cfi IS ? OR offer_cfi IS NULL) AND offer_page IS ? AND offer_percentage = ?
        """,
        position.deviceId, position.deviceName, place.cfi, position.fileId, occurredAt, source, place.seconds, place.cfi, place.page,
        place.percentage,
    )
}

/**
 * The user went to the offered place, or chose to stay. Either way the
 * server's place now is one they've seen, so it isn't offered or gone to
 * again until another device moves.
 */
suspend fun CatalogStore.resolveOffer(fileId: Long) = write { db -> resolveOffer(db, fileId) }

internal fun resolveOffer(db: Db, fileId: Long) {
    db.execute(
        """
        UPDATE local_positions SET offer_seconds = NULL, offer_cfi = NULL, offer_page = NULL, offer_percentage = NULL,
            offer_occurred_at = NULL, offer_source = NULL, offer_device_id = NULL, offer_device_name = NULL,
            base_occurred_at = MAX(COALESCE(base_occurred_at, 0), COALESCE((SELECT occurred_at FROM reading_positions WHERE file_id = ?), 0))
        WHERE file_id = ?
        """,
        fileId, fileId,
    )
    // This device's place is the one shown again (dropOutdatedProgress).
    restoreLocalProgress(db, fileId)
}

private fun positionPayload(fileId: Long, seconds: Double, percentage: Double, at: Double, atEnd: Boolean, sitting: ListeningSitting?): String {
    val listening = sitting?.takeIf { it.fileId == fileId }
    return journalJson.encodeToString(
        JournalPositionPayload.serializer(),
        JournalPositionPayload(
            fileId = fileId, seconds = seconds, percentage = percentage.coerceIn(0.0, 1.0), atEnd = atEnd,
            listenedSeconds = listening?.played(at), listeningSince = listening?.let { JournalTime.string(it.startedAt) },
        ),
    )
}

private fun positionKey(fileId: Long, sitting: ListeningSitting?) = "position:$fileId:${sitting?.startedAt ?: "idle"}"

/**
 * The periodic save while playing: the place, and the sitting being timed,
 * in one write. Moves of one sitting replace each other until sent.
 */
suspend fun CatalogStore.recordListening(fileId: Long, seconds: Double, percentage: Double, at: Double, sitting: ListeningSitting) = write { db ->
    val share = audioShare(db, fileId, seconds, percentage)
    writePosition(
        db, fileId, seconds, cfi = null, page = null, share, at, positionPayload(fileId, seconds, share, at, false, sitting),
        positionKey(fileId, sitting),
    )
    keepSitting(db, sitting)
}

/**
 * Saves the user's place in fileId locally and queues it for the server, in
 * one transaction. Moves of one sitting replace each other until sent, but
 * reaching the end is always sent.
 */
suspend fun CatalogStore.recordPosition(
    fileId: Long, seconds: Double, percentage: Double, at: Double, atEnd: Boolean, sitting: ListeningSitting?,
) = write { db ->
    // A place at the end is at the end, however near it its seconds are.
    val share = if (atEnd) percentage else audioShare(db, fileId, seconds, percentage)
    writePosition(
        db, fileId, seconds, cfi = null, page = null, share, at, positionPayload(fileId, seconds, share, at, atEnd, sitting),
        if (atEnd) null else positionKey(fileId, sitting),
    )
}

/**
 * How far through its File a place seconds in is, by the File's length in
 * the catalog, or given where none is known. A player still holding the
 * length it opened with, which a Scan has just changed, would give the
 * share of the old one.
 */
private fun audioShare(db: Db, fileId: Long, seconds: Double, given: Double): Double =
    db.first("SELECT duration_seconds FROM book_files WHERE id = ? AND duration_seconds > 0", fileId) { it.double(0) }
        ?.let { (seconds / it).coerceIn(0.0, 1.0) } ?: given

/**
 * Saves a place locally and queues its event, in the caller's transaction:
 * seconds in an audiobook, a CFI or a 0-based page in an ebook.
 * coalesceKey names moves that replace each other until sent; null is
 * always sent. One sent stays until answered, as it may be what started a
 * Read-through on the server, which a delete names by its event
 * ([deleteOnceKnown]).
 */
internal fun writePosition(
    db: Db, fileId: Long, seconds: Double, cfi: String?, page: Long?, percentage: Double, at: Double, payload: String, coalesceKey: String?,
) {
    val pending = hasPendingMoves(db, fileId)
    val serverAt = db.first("SELECT occurred_at FROM reading_positions WHERE file_id = ?", fileId) { it.double(0) }
    db.execute(
        """
        INSERT INTO local_positions (file_id, seconds, cfi, page, percentage, updated_at, base_occurred_at) VALUES (?, ?, ?, ?, ?, ?, ?)
        ON CONFLICT (file_id) DO UPDATE SET seconds = excluded.seconds, cfi = excluded.cfi, page = excluded.page,
            percentage = excluded.percentage, updated_at = excluded.updated_at,
            base_occurred_at = CASE WHEN ? THEN local_positions.base_occurred_at ELSE excluded.base_occurred_at END
        """,
        fileId, seconds, cfi, page, percentage, at, serverAt, pending,
    )
    keepLocalProgress(db, fileId)
    if (coalesceKey != null) db.execute("DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL AND sent_at IS NULL", coalesceKey)
    append(db, JournalEventType.ReadingPosition, at, payload, fileId, coalesceKey)
}

/**
 * Keeps the sitting being timed, or forgets it with null, and queues a
 * snapshot of a sitting's Reading Session, in one transaction: a kill in
 * between can't lose the session or record it apart from its sitting.
 */
suspend fun CatalogStore.saveSitting(sitting: ListeningSitting?, recording: FinishedSession? = null) = write { db ->
    recording?.let { appendSession(db, it) }
    if (sitting != null) keepSitting(db, sitting) else db.execute("DELETE FROM open_sitting")
}

private fun keepSitting(db: Db, sitting: ListeningSitting) = db.execute(
    "INSERT INTO open_sitting (id, sitting) VALUES (1, ?) ON CONFLICT (id) DO UPDATE SET sitting = excluded.sitting",
    ShishoJson.encodeToString(ListeningSitting.serializer(), sitting),
)

/**
 * Queues a snapshot of a Reading Session, in the caller's transaction. A
 * later snapshot of a session replaces one not yet sent; the server keeps
 * the latest anyway.
 */
internal fun appendSession(db: Db, session: FinishedSession) {
    val payload = journalJson.encodeToString(
        JournalSessionPayload.serializer(),
        JournalSessionPayload(
            sessionId = session.sittingId, fileId = session.fileId, startedAt = JournalTime.string(session.startedAt),
            endedAt = JournalTime.string(session.endedAt), startPercentage = session.startPercentage.coerceIn(0.0, 1.0),
            endPercentage = session.endPercentage.coerceIn(0.0, 1.0), duration = session.duration,
        ),
    )
    val key = "session:${session.sittingId}"
    db.execute("DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL", key)
    append(db, JournalEventType.ReadingSession, session.endedAt, payload, session.fileId, key)
}

/**
 * Queues an event, in the caller's transaction, and lays a change to the
 * reading record over what screens show, rebuilding only what it touches
 * ([LayerScope]): places and sessions come many times a minute while reading,
 * and a whole rebuild of a large library takes a noticeable moment. It
 * returns the event's place in the journal.
 */
internal fun append(
    db: Db, type: JournalEventType, at: Double, payload: String, fileId: Long?, coalesceKey: String?, bookId: Long? = null,
    bookmarkId: String? = null,
): Long {
    val book = bookId ?: fileId?.let { db.first("SELECT book_id FROM book_files WHERE id = ?", it) { row -> row.long(0) } }
    db.execute(
        "INSERT INTO journal (event_id, type, at, payload, file_id, coalesce_key, book_id, bookmark_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
        UUID.randomUUID().toString(), type.raw, at, payload, fileId, coalesceKey, book, bookmarkId,
    )
    val seq = db.first("SELECT last_insert_rowid()") { it.long(0) } ?: 0
    if (type.raw !in layerTypes) return seq
    val event = layerEvent(seq, type.raw, at, payload)
    if (event == null) {
        rebuildLayer(db)
        return seq
    }
    val scope = LayerScope().apply { add(event.change, book) }
    // A place in a File not in the catalog does nothing.
    if (!scope.isEmpty()) rebuildLayer(db, scope)
    return seq
}

// The journal

/**
 * The oldest events to send, leaving out those a server didn't understand
 * while it listed capabilities, until the list changes, and everything from a
 * Read-through delete still waiting for its id on ([deleteOnceKnown]), so the
 * server takes them in the order they were made. Each is marked sent: from
 * now on the server may have it, even when its answer never comes.
 *
 * A server that keeps what each event made (ADR 0033) lets a delete name the
 * event that made its Read-through instead of waiting for the id (by_event):
 * one such a server took in, as [deleteOnceKnown] marks, or one still to be
 * sent, which goes first. A delete the server hasn't taken in goes back to
 * waiting for the id when the server no longer lists the capability, as after
 * going back to an older version.
 */
suspend fun CatalogStore.pendingJournal(capabilities: String, limit: Int, now: Double = nowSeconds()): List<JournalRow> = write { db ->
    val listed = JOURNAL_OUTCOMES in capabilities.split(",")
    val untaken = "seq IN (SELECT seq FROM journal WHERE sent_at IS NULL OR held_for IS NOT NULL)"
    if (listed) {
        db.execute(
            """
            UPDATE pending_read_through_deletes SET by_event = 1
            WHERE read_through_id IS NULL AND NOT by_event AND $untaken AND (
                EXISTS (SELECT 1 FROM journal j WHERE j.event_id = made_event_id AND NOT j.sent_unnamed AND j.held_for IS NULL)
                OR EXISTS (SELECT 1 FROM journal_applied a WHERE a.event_id = made_event_id AND NOT a.sent_unnamed))
            """,
        )
    } else {
        db.execute("UPDATE pending_read_through_deletes SET by_event = 0 WHERE by_event AND read_through_id IS NULL AND $untaken")
    }
    val rows = db.query(
        """
        SELECT seq, event_id, type, at, payload, file_id, book_id, sent_at IS NOT NULL AS sent_before, sent_unnamed,
            (SELECT p.made_event_id FROM pending_read_through_deletes p WHERE p.seq = j.seq AND p.by_event) AS made_by
        FROM journal j
        WHERE (held_for IS NULL OR held_for != ?)
            AND NOT EXISTS (SELECT 1 FROM pending_read_through_deletes p
                WHERE p.read_through_id IS NULL AND NOT p.by_event AND p.seq <= j.seq)
        ORDER BY seq LIMIT ?
        """,
        capabilities, limit,
    ) {
        val payload = it.string("payload")
        val wire = it.stringOrNull("made_by")?.let { madeBy ->
            val day = runCatching { journalJson.decodeFromString(JournalReadThroughDeletePayload.serializer(), payload).day }.getOrNull() ?: ""
            journalJson.encodeToString(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(madeBy = madeBy, day = day))
        }
        JournalRow(
            it.long("seq"), it.string("event_id"), it.string("type"), it.double("at"), payload, it.longOrNull("file_id"),
            it.longOrNull("book_id"), it.boolean("sent_before"), it.boolean("sent_unnamed") || !listed, wire,
        )
    }
    if (rows.isNotEmpty()) {
        db.execute("UPDATE journal SET sent_at = ?, sent_unnamed = sent_unnamed OR ? WHERE seq IN (${idList(rows.map { it.seq })})", now, !listed)
    }
    rows
}

/**
 * Marks rows not sent again, none of which reached the server, so a change
 * made from now on treats each as [pendingJournal] found it: one no batch
 * sent before goes back to never sent.
 */
suspend fun CatalogStore.unsend(rows: List<JournalRow>) {
    val fresh = rows.filter { !it.sentBefore }.map { it.seq }
    if (fresh.isEmpty()) return
    write { db -> db.execute("UPDATE journal SET sent_at = NULL, sent_unnamed = 0 WHERE seq IN (${idList(fresh)})") }
}

/**
 * Applies the server's answer to a batch: taken-in and duplicate events are
 * done, not-understood ones wait for the capability list to change, and
 * refused ones are dropped with a note for the user. The places a Start or an
 * Add to To Read took here come back when the server says it reset none (ADR
 * 0033), or refused it.
 */
suspend fun CatalogStore.applyJournalResults(results: List<JournalResult>, sent: List<JournalRow>, capabilities: String, now: Double = nowSeconds()) =
    write { db ->
        val rows = sent.associateBy { it.eventId }
        // Books whose event a later one replaced while it was sent, as the one
        // taken in joins what's laid over the record, and what refused
        // changes touched, as they fall away from it.
        val scope = LayerScope()
        var whole = false
        for (result in results) {
            val row = rows[result.id] ?: continue
            val type = row.type
            when (result.result) {
                JournalResultKind.Accepted, JournalResultKind.Duplicate -> {
                    if (result.resetPositions == false) {
                        scope.books += restorePlaces(db, listOf(row.seq))
                    } else {
                        db.execute("DELETE FROM reset_saves WHERE seq = ?", row.seq)
                    }
                    finishBookmarkChange(db, result.id, duplicate = result.result == JournalResultKind.Duplicate)
                    keepAccepted(db, row, now, duplicate = result.result == JournalResultKind.Duplicate)
                    // Kept until the feed brings the Book's flow as the server kept it.
                    db.execute("UPDATE chosen_page_flows SET accepted = 1 WHERE event_id = ?", result.id)
                    val there = db.first("SELECT EXISTS (SELECT 1 FROM journal WHERE event_id = ?)", result.id) { it.long(0) != 0L } ?: false
                    if (there) {
                        db.execute("DELETE FROM journal WHERE event_id = ?", result.id)
                    } else if (type in layerTypes) {
                        row.bookId?.let { scope.books += it }
                    }
                }
                JournalResultKind.Refused -> {
                    scope.books += restorePlaces(db, listOf(row.seq))
                    undoRefusedBookmarkChange(db, result.id)
                    db.execute("DELETE FROM chosen_page_flows WHERE event_id = ?", result.id)
                    db.execute("DELETE FROM pending_read_through_deletes WHERE event_id = ?", result.id)
                    db.execute("DELETE FROM journal WHERE event_id = ?", result.id)
                    db.execute("INSERT INTO journal_notes (at, event_type, reason) VALUES (?, ?, ?)", now, type, result.reason)
                    if (type in layerTypes) {
                        val event = layerEvent(row.seq, type, row.at, row.payload)
                        if (event != null) scope.add(event.change, row.bookId) else whole = true
                        // And the Book its File is in now, which nothing links
                        // to with the row gone.
                        row.fileId?.let { file -> db.first("SELECT book_id FROM book_files WHERE id = ?", file) { it.long(0) } }?.let { scope.books += it }
                    }
                }
                else -> db.execute(
                    "UPDATE journal SET held_for = ?, held_reason = ? WHERE event_id = ?", capabilities, result.reason, result.id,
                )
            }
        }
        if (whole) {
            rebuildLayer(db)
        } else if (!scope.isEmpty()) {
            rebuildLayer(db, scope)
        }
    }

suspend fun CatalogStore.dismissJournalNotes() = write { db -> db.execute("DELETE FROM journal_notes") }

/** The capability of a server that keeps what each journal event made. */
const val JOURNAL_OUTCOMES = "journal_outcomes"

/** Now, in seconds since 1970. */
fun nowSeconds(): Double = System.currentTimeMillis() / 1000.0

/**
 * A File's length changed to now, as when a Scan adds or takes away a
 * Track: its places here and the server's place copied here show their
 * seconds as a share of the new length, so covers and lists agree with the
 * Listen card, which works from seconds. The server rescales its own when a
 * Scan changes a File's Tracks (MergeAudioFiles in pkg/reading) and sends
 * it too, which may come first: a share of seconds comes out the same
 * either way, so a place given only as a percentage waits for the server's.
 * When a length changes any other way, the server keeps its place's share
 * until a place sent from here, which it works out from the seconds.
 */
internal fun rescalePlaces(db: Db, fileId: Long, now: Double) {
    db.execute(
        """
        UPDATE local_positions SET
            percentage = MIN(1, seconds / ?),
            offer_percentage = CASE WHEN offer_seconds IS NOT NULL THEN MIN(1, offer_seconds / ?) ELSE offer_percentage END
        WHERE file_id = ?
        """,
        now, now, fileId,
    )
    db.execute("UPDATE reading_positions SET percentage = MIN(1, seconds / ?) WHERE file_id = ? AND seconds IS NOT NULL", now, fileId)
    keepLocalProgress(db, fileId)
}
