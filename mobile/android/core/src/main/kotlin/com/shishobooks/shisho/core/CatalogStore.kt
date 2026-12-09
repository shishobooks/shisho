package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import java.time.OffsetDateTime
import java.time.format.DateTimeParseException
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.launch
import kotlinx.serialization.KSerializer
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer

/**
 * One account's copy of the catalog: every screen reads from it, and the
 * network only updates it (ADR 0021, ADR 0023).
 *
 * Each read is a function of a [Db] (CatalogReads.kt), so a screen can
 * [observe] it and update whenever a sync changes what it read.
 */
class CatalogStore(path: String, eraseOnSchemaChange: Boolean = false) {
    private val database = Database(path, catalogMigrations, eraseOnSchemaChange)

    /** Runs the writes [writeQueued] makes, one after another. */
    private val queue = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val queueLock = Any()

    /** The last write queued, which every write queued before it has finished ahead of. */
    private var lastQueued: Job? = null

    /** Reads after the writes queued before it, so it sees them. */
    suspend fun <T> read(block: (Db) -> T): T {
        settleQueued()
        return database.read(block)
    }

    fun <T> observe(block: (Db) -> T): Flow<T> = database.observe(block)

    /** Writes after the writes queued before it, so they land in the order made. */
    internal suspend fun <T> write(block: (Db) -> T): T {
        settleQueued()
        return database.write(block)
    }

    /**
     * Writes without waiting, after every write queued before it, for saves
     * made while the reader moves, so a commit, and every screen it wakes,
     * never holds up a turn or a scroll. A [read] or [write] made after it
     * waits for it, so a sync after one sees it. A failure goes to
     * onFailure, as nothing waits to hear it.
     */
    fun writeQueued(onFailure: (Throwable) -> Unit, block: (Db) -> Unit) {
        synchronized(queueLock) {
            val before = lastQueued
            lastQueued = queue.launch {
                before?.join()
                try {
                    database.write(block)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    onFailure(error)
                }
            }
        }
    }

    /** Waits for every write queued so far to land. */
    suspend fun settleQueued() {
        synchronized(queueLock) { lastQueued }?.join()
    }

    suspend fun close() {
        settleQueued()
        queue.cancel()
        database.close()
    }

    // Sync state

    suspend fun syncState(): SyncState = read(::syncState)

    /**
     * Whether the account's first copy finished since this was last asked,
     * which a sync interrupted after the feed's last page keeps for the next.
     * Asking clears it.
     */
    suspend fun takeFirstCopyFinished(): Boolean = write { db ->
        val finished = db.first("SELECT first_copy_finished FROM sync_state WHERE id = 1") { it.boolean("first_copy_finished") } ?: false
        if (finished) db.execute("UPDATE sync_state SET first_copy_finished = 0 WHERE id = 1")
        finished
    }

    /**
     * Starts downloading the catalog again from the start when the server
     * says the cursor is too old, or this version understands more of the
     * feed than the copy was made with. The current copy stays on screen
     * until the download finishes.
     *
     * When the server said so, at is the cursor it said it about: if the copy
     * has moved on since, another sync already handled it.
     */
    suspend fun startOverIfNeeded(serverSaidSo: Boolean = false, at: Long? = null) = write { db ->
        val feedVersion = db.first("SELECT feed_version FROM sync_state WHERE id = 1") { it.int(0) } ?: 0
        val state = syncState(db)
        val needed = serverSaidSo || feedVersion < FEED_VERSION
        val handled = at != null && at != state.cursor
        // A copy made from the start that never got its first page is still
        // the one being made.
        val beginning = state.startingOver && state.cursor == 0L
        if (needed && !handled && !beginning) startOver(db)
    }

    /**
     * Applies one page of the feed in one transaction, and moves the cursor
     * past it. Kinds this version doesn't know are skipped (ADR 0023). The
     * last page of a download from the start drops whatever it didn't send.
     *
     * after is the cursor the page was asked for. A page that doesn't
     * continue the copy, from a sync that was stopped and answered late, is
     * dropped and apply returns false. Tests that apply pages in order may
     * leave it out.
     *
     * ownDeviceId is this installation's Device, so another device's place
     * that arrives while this one has moves to send is kept as an offer.
     *
     * access is what the page said the user can access, or null from a server
     * that doesn't say. The first page of a download from the start records
     * it, and every page's counts: a Library lost and gained again between
     * two pages had its records skipped meanwhile.
     */
    suspend fun apply(page: FeedResponse, after: Long? = null, access: FeedAccess? = null, ownDeviceId: String = ""): Boolean = write { db ->
        val state = syncState(db)
        if (after != null && after != state.cursor) return@write false
        // The first page of a download from the start records the access it
        // began with.
        if (state.cursor == 0L && access != null && !accessKnown(db)) setAccess(db, access)
        val touched = Touched()
        for (entry in page.entries) applyEntry(db, entry, state.generation, touched, ownDeviceId)
        dropOutdatedProgress(db, ownDeviceId)
        reindex(db, touched)
        rebuildLayer(db, touched)
        db.execute(
            "UPDATE sync_state SET cursor = ?, expired_through = ?, last_synced_at = ? WHERE id = 1",
            page.cursor, page.expiredThrough, System.currentTimeMillis(),
        )
        // Only when it changes: every Book shown depends on it.
        if (page.defaultLibraryId != db.longs("SELECT library_id FROM default_library").firstOrNull()) {
            db.execute("DELETE FROM default_library")
            page.defaultLibraryId?.let { db.execute("INSERT INTO default_library (library_id) VALUES (?)", it) }
        }
        if (!page.hasMore) dropBookmarksTheServerDeleted(db)
        if (!page.hasMore && state.startingOver) finishStartingOver(db, state.generation)
        if (access != null) reconcileAccess(db, access, fromFeed = true)
        true
    }

    private fun finishStartingOver(db: Db, generation: Long) {
        // The Series of Books going now keep their titles in their search
        // rows until written again.
        val dropped = Touched()
        dropped.series += db.longs(
            "SELECT DISTINCT bs.series_id FROM book_series bs JOIN books b ON b.id = bs.book_id WHERE b.generation < ?", generation,
        )
        for (table in listOf("books", "libraries", "reading_positions", "synced_read_throughs", "synced_lists", "synced_user_books") + ResourceKind.entries.map { it.table }) {
            db.execute("DELETE FROM $table WHERE generation < ?", generation)
        }
        dropGoneBookmarks(db, generation)
        // The server's places are all here now, so a saved one it doesn't
        // have doesn't come back ([restorePlaces]).
        db.execute(
            "DELETE FROM reset_saves WHERE place_table = 'reading_positions' OR file_id NOT IN (SELECT file_id FROM reading_positions)",
        )
        // A place the server reset while its deletion expired goes too,
        // unless this device has moves still to send.
        db.execute(
            """
            DELETE FROM local_positions
            WHERE file_id NOT IN (SELECT file_id FROM reading_positions)
                AND file_id NOT IN (SELECT file_id FROM journal WHERE type = 'reading_position' AND held_for IS NULL AND file_id IS NOT NULL)
            """,
        )
        dropLocalProgressWithoutPlace(db)
        db.execute("UPDATE sync_state SET starting_over = 0, first_copy_finished = first_copy WHERE id = 1")
        // Each page indexed what it brought, so only what went needs pruning.
        for ((index, table) in listOf("books_fts" to "books") + ResourceKind.entries.map { it.index to it.table }) {
            db.execute("DELETE FROM $index WHERE rowid NOT IN (SELECT id FROM $table)")
        }
        reindex(db, dropped)
        rebuildLayer(db)
    }

    companion object {
        /**
         * The kinds and fields of the feed this version understands. When an
         * app update understands more, raise it, and the catalog downloads
         * again from the start in the background.
         */
        const val FEED_VERSION = 2
    }
}

/**
 * Begins downloading the catalog from the start, noting whether it's the
 * first copy: one that begins with no Books on the device, or a first
 * copy started again partway.
 */
internal fun startOver(db: Db) = db.execute(
    """
    UPDATE sync_state SET cursor = 0, generation = generation + 1, starting_over = 1, access_known = 0, feed_version = ?,
        first_copy = (starting_over AND first_copy) OR NOT EXISTS (SELECT 1 FROM books) WHERE id = 1
    """,
    CatalogStore.FEED_VERSION,
)

fun syncState(db: Db): SyncState =
    db.first("SELECT cursor, generation, starting_over, last_synced_at, expired_through FROM sync_state WHERE id = 1") {
        SyncState(
            cursor = it.long("cursor"), generation = it.long("generation"), startingOver = it.boolean("starting_over"),
            lastSyncedAt = it.longOrNull("last_synced_at"), expiredThrough = it.long("expired_through"),
        )
    } ?: error("sync_state has no row")

/**
 * The account's first copy of the library is still downloading: a download
 * from the start that began with no Books on the device. Until it ends, a
 * screen has only part of the library, which shifts with each page, while a
 * download started over shows the copy before it.
 */
fun downloadingFirstCopy(db: Db): Boolean =
    db.first("SELECT starting_over AND first_copy FROM sync_state WHERE id = 1") { it.long(0) != 0L } ?: false

/** The user's default Library, when the copy has it. */
fun defaultLibrary(db: Db): Long? =
    db.longs("SELECT l.id FROM default_library d JOIN libraries l ON l.id = d.library_id").firstOrNull()

/** Names stored as a JSON array. */
internal fun namesJson(names: List<String>): String = ShishoJson.encodeToString(ListSerializer(String.serializer()), names)

internal fun names(json: String?): List<String> = fromJson(json, String.serializer())

internal fun <T> fromJson(json: String?, serializer: KSerializer<T>): List<T> = try {
    json?.let { ShishoJson.decodeFromString(ListSerializer(serializer), it) } ?: emptyList()
} catch (_: IllegalArgumentException) {
    emptyList()
}

/** Seconds since 1970 of an RFC 3339 time from the server; null when it can't be read. */
internal fun timestamp(value: String?): Double? = try {
    value?.let { OffsetDateTime.parse(it).let { time -> time.toEpochSecond() + time.nano / 1e9 } }
} catch (_: DateTimeParseException) {
    null
}

/** Ids as a list for an IN clause; ids are integers, so they go in as they are. */
internal fun idList(ids: Collection<Long>): String = if (ids.isEmpty()) "NULL" else ids.joinToString(",")
