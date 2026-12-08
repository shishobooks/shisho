package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalBookPayload
import com.shishobooks.shisho.api.shishoapp.JournalEventType
import com.shishobooks.shisho.api.shishoapp.JournalFilePayload
import com.shishobooks.shisho.api.shishoapp.JournalListBookPayload
import com.shishobooks.shisho.api.shishoapp.JournalListCreatePayload
import com.shishobooks.shisho.api.shishoapp.JournalListMovePayload
import com.shishobooks.shisho.api.shishoapp.JournalListRef
import com.shishobooks.shisho.api.shishoapp.JournalListRenamePayload
import com.shishobooks.shisho.api.shishoapp.JournalPositionPayload
import com.shishobooks.shisho.api.shishoapp.JournalRatingPayload
import com.shishobooks.shisho.api.shishoapp.JournalReadThroughDeletePayload
import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import com.shishobooks.shisho.api.shishoapp.JournalToReadMovePayload
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.serialization.KSerializer
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.UUID

/** A change to the user's reading record made on the device, sent through the journal (ADR 0024). */
sealed interface ReadingChange {
    data class Start(val book: Long) : ReadingChange
    data class Finish(val book: Long) : ReadingChange
    data class Abandon(val book: Long) : ReadingChange
    data class Pause(val book: Long) : ReadingChange
    data class Resume(val book: Long) : ReadingChange

    /** Mark as not started: the Read-through underway goes. */
    data class NotStarted(val book: Long) : ReadingChange

    /** A Read-through from Reading History, by its id here. */
    data class DeleteReadThrough(val id: Long) : ReadingChange
    data class MarkReference(val book: Long) : ReadingChange
    data class RemoveReference(val book: Long) : ReadingChange

    /** Quarter stars, 1 to 20, or null to clear. */
    data class Rating(val book: Long, val units: Long?) : ReadingChange
    data class AddToRead(val book: Long) : ReadingChange
    data class RemoveFromToRead(val book: Long) : ReadingChange
    data class MoveToRead(val book: Long, val after: Long?) : ReadingChange

    /**
     * record returns the List's id here. localId names it until the feed
     * brings the server's id, so the page opened on it can follow it there.
     */
    data class CreateList(
        val name: String, val description: String?, val ordered: Boolean, val localId: String = UUID.randomUUID().toString().lowercase(),
    ) : ReadingChange

    // A change to a List names it by its id here. A page opened on a List
    // made on this device also passes madeAs, the local id it was made under,
    // since the feed can replace the id between the page reading it and the
    // change being recorded: record looks the List up by it then.
    data class RenameList(val id: Long, val name: String, val madeAs: String? = null) : ReadingChange
    data class DeleteList(val id: Long, val madeAs: String? = null) : ReadingChange
    data class AddToList(val id: Long, val book: Long, val madeAs: String? = null) : ReadingChange
    data class RemoveFromList(val id: Long, val book: Long, val madeAs: String? = null) : ReadingChange
    data class MoveInList(val id: Long, val book: Long, val after: Long?, val madeAs: String? = null) : ReadingChange
    data class ClearPosition(val file: Long) : ReadingChange
}

/** What recording a change did besides showing it. */
data class RecordedChange(
    /** The List a create made, by its id here. */
    val made: Long? = null,
    /**
     * The Files whose place it took back to the start: a File cleared, or the
     * Book's main Files when the Read-through underway is deleted, one is
     * started, or the Book joins To Read ([resetPlaces]). The player goes
     * back with them.
     */
    val resetFiles: Set<Long> = emptySet(),
)

/** The event types the reading record lays over the synced copy. */
internal val layerTypes: Set<String> = listOf(
    JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon,
    JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume, JournalEventType.ReadThroughDelete,
    JournalEventType.ReferenceMark, JournalEventType.ReferenceRemove, JournalEventType.RatingSet, JournalEventType.RatingClear,
    JournalEventType.ToReadAdd, JournalEventType.ToReadRemove, JournalEventType.ToReadMove, JournalEventType.ListCreate,
    JournalEventType.ListRename, JournalEventType.ListDelete, JournalEventType.ListAdd, JournalEventType.ListRemove,
    JournalEventType.ListMove, JournalEventType.ReadingPosition, JournalEventType.ReadingSession,
).map { it.raw }.toSet()

/**
 * The changes to a Book's Read-throughs, and to its own record, which the
 * feed's entries of each kind bring back.
 */
internal val readThroughTypes = listOf(
    JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon,
    JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume, JournalEventType.ReadThroughDelete,
    JournalEventType.ReadingPosition, JournalEventType.ReadingSession,
)
internal val userBookTypes = listOf(
    JournalEventType.ReferenceMark, JournalEventType.ReferenceRemove, JournalEventType.RatingSet, JournalEventType.RatingClear,
    JournalEventType.ToReadAdd, JournalEventType.ToReadRemove, JournalEventType.ToReadMove,
)

/**
 * How the server will date a Read-through this device's events start or end,
 * as Reading Stats' copy says (lateDay and userDay in pkg/reading), so one not
 * sent yet shows the day it will have.
 */
data class ServerDays(
    /**
     * The zone the user chose, which dates status events, or null when they
     * chose none and the server keeps the phone's own day the event carries.
     */
    val chosen: ZoneId?,
    /** The zone that dates a Read-through reading starts or ends: the user's, or UTC without one; the phone's own before any copy says. */
    val reading: ZoneId,
) {
    /** The day of a status event at at, which carries the phone's own day, empty from before events carried it. */
    fun status(at: Double, carried: String): String = chosen?.let { day(at, it) } ?: carried.ifEmpty { day(at) }

    companion object {
        /** Before any copy of Reading Stats: the phone's own days. */
        fun phone() = ServerDays(null, ZoneId.systemDefault())
    }
}

/** [ServerDays] as the copy of Reading Stats says. */
internal fun serverDays(db: Db): ServerDays {
    val body = db.first("SELECT body FROM stats_cache ORDER BY range_key LIMIT 1") { it.string(0) } ?: return ServerDays.phone()
    val stats = try {
        ShishoJson.decodeFromString(StatsResponse.serializer(), body)
    } catch (_: IllegalArgumentException) {
        return ServerDays.phone()
    }
    val zone = zoneOrNull(stats.timeZone) ?: return ServerDays.phone()
    return ServerDays(if (stats.timeZoneSet) zone else null, zone)
}

/** The phone's own day at at, as the journal's events carry it: YYYY-MM-DD. */
fun day(at: Double, zone: ZoneId = ZoneId.systemDefault()): String =
    Instant.ofEpochMilli(Math.round(at * 1000)).atZone(zone).toLocalDate().toString()

// Recording

/** Records change in the journal and shows it at once. A List it makes returns its id here. */
suspend fun CatalogStore.record(change: ReadingChange, at: Double = nowSeconds(), zone: ZoneId = ZoneId.systemDefault()): Long? =
    recordChange(change, at, zone).made

/** Records change as [record] does, and says what else it did. */
suspend fun CatalogStore.recordChange(change: ReadingChange, at: Double = nowSeconds(), zone: ZoneId = ZoneId.systemDefault()): RecordedChange =
    write { db -> record(db, change, at, zone) }

internal fun record(db: Db, change: ReadingChange, at: Double, zone: ZoneId = ZoneId.systemDefault()): RecordedChange {
    val day = day(at, zone)
    fun <T> encode(serializer: KSerializer<T>, value: T) = journalJson.encodeToString(serializer, value)
    fun book(id: Long) = encode(JournalBookPayload.serializer(), JournalBookPayload(bookId = id, day = day))
    var bookId: Long? = null
    var fileId: Long? = null
    // A synced Read-through the change deletes by its id.
    var deleting: Long? = null
    // The Book whose places the server resets when it applies the change
    // (resetPositions in pkg/reading): deleting the Read-through underway,
    // starting one, or adding the Book to To Read.
    var resetting: Long? = null
    var resetFiles = emptySet<Long>()
    val type: JournalEventType
    val payload: String
    when (change) {
        is ReadingChange.Start -> {
            type = JournalEventType.ReadThroughStart
            payload = book(change.book)
            bookId = change.book
            // The server starts none while one is underway.
            if (!underway(db, change.book)) resetting = change.book
        }
        is ReadingChange.Finish -> { type = JournalEventType.ReadThroughFinish; payload = book(change.book); bookId = change.book }
        is ReadingChange.Abandon -> { type = JournalEventType.ReadThroughAbandon; payload = book(change.book); bookId = change.book }
        is ReadingChange.Pause -> { type = JournalEventType.ReadThroughPause; payload = book(change.book); bookId = change.book }
        is ReadingChange.Resume -> { type = JournalEventType.ReadThroughResume; payload = book(change.book); bookId = change.book }
        is ReadingChange.NotStarted -> {
            bookId = change.book
            type = JournalEventType.ReadThroughDelete
            // One started here and not sent yet goes with its start.
            val underway = db.first("SELECT id FROM read_throughs WHERE book_id = ? AND outcome = 'underway'", change.book) { it.long(0) }
            if (underway != null) resetting = change.book
            payload = if (underway != null && underway > 0) {
                deleting = underway
                encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = underway, day = day))
            } else {
                encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(bookId = change.book, day = day))
            }
        }
        is ReadingChange.DeleteReadThrough -> {
            val id = change.id
            val row = db.first("SELECT book_id, outcome FROM read_throughs WHERE id = ?", id) { it.longOrNull(0) to it.string(1) }
            bookId = row?.first
            if (row?.second == "underway") resetting = bookId
            type = JournalEventType.ReadThroughDelete
            if (id > 0) {
                deleting = id
                payload = encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = id, day = day))
            } else {
                // Made here and not confirmed. One a status choice made that
                // hasn't been sent goes with it, as if never chosen, and so do
                // the later choices about it not sent either.
                if (bookId == null) return RecordedChange()
                val makers = setOf(JournalEventType.ReadThroughStart.raw, JournalEventType.ReadThroughFinish.raw)
                val maker = db.first("SELECT type FROM journal WHERE seq = ? AND held_for IS NULL AND sent_at IS NULL", -id) { it.string(0) }
                fun first(types: List<JournalEventType>, after: Long): Long = db.first(
                    "SELECT MIN(seq) FROM journal WHERE seq > ? AND book_id = ? AND type IN (${types.joinToString(",") { "'${it.raw}'" }})",
                    after, bookId,
                ) { it.longOrNull(0) } ?: Long.MAX_VALUE
                // Its events run to the finish or abandon that ends it, the
                // maker itself for one Mark as read made, and never past the
                // next start, which begins another. A finish with nothing
                // underway makes one of its own too.
                val ended = minOf(
                    first(listOf(JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon), -id - 1),
                    first(listOf(JournalEventType.ReadThroughStart), -id) - 1,
                )
                // A place after its maker stays, and without the maker it
                // would start or finish a Read-through of its own, up to the
                // next start or finish after its end, which makes or ends the
                // one such a place carries on whether the maker goes or not.
                val next = if (ended == Long.MAX_VALUE - 1) {
                    Long.MAX_VALUE
                } else {
                    first(listOf(JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish), ended)
                }
                val read = db.first(
                    "SELECT EXISTS (SELECT 1 FROM journal WHERE seq > ? AND seq < ? AND type = ? AND ${placeOf(setOf(bookId))})",
                    -id, next, JournalEventType.ReadingPosition.raw,
                ) { it.long(0) != 0L } ?: false
                if (maker != null && maker in makers && !read) {
                    val later = listOf(
                        JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon,
                        JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume,
                    ).joinToString(",") { "'${it.raw}'" }
                    val dropping = "FROM journal WHERE seq >= ? AND seq <= ? AND book_id = ? AND type IN ($later) AND held_for IS NULL AND sent_at IS NULL"
                    val dropped = db.longs("SELECT seq $dropping", -id, ended, bookId)
                    db.execute("DELETE $dropping", -id, ended, bookId)
                    // Nothing goes to the server, whose places stay, so the
                    // ones a dropped Start took come back.
                    restorePlaces(db, dropped)
                    rebuildLayer(db, LayerScope(books = mutableSetOf(bookId)))
                    return RecordedChange()
                }
                // Otherwise the server has, or may have, what made it, or
                // reading made or carried it on, whose places can't be
                // dropped: its maker goes, so the server makes the one the
                // delete then names.
                val seq = deleteOnceKnown(db, id, bookId, at, day)
                return RecordedChange(resetFiles = resetting?.let { resetPlaces(db, it, at, seq) } ?: emptySet())
            }
        }
        is ReadingChange.MarkReference -> { type = JournalEventType.ReferenceMark; payload = book(change.book); bookId = change.book }
        is ReadingChange.RemoveReference -> { type = JournalEventType.ReferenceRemove; payload = book(change.book); bookId = change.book }
        is ReadingChange.Rating -> {
            bookId = change.book
            val units = change.units
            if (units != null) {
                type = JournalEventType.RatingSet
                payload = encode(JournalRatingPayload.serializer(), JournalRatingPayload(bookId = change.book, rating = units))
            } else {
                type = JournalEventType.RatingClear
                payload = book(change.book)
            }
        }
        is ReadingChange.AddToRead -> {
            type = JournalEventType.ToReadAdd
            payload = book(change.book)
            bookId = change.book
            // The server adds no Book already on To Read or underway.
            val queued = db.first("SELECT 1 FROM user_books WHERE book_id = ? AND to_read_position IS NOT NULL", change.book) { true } ?: false
            if (!queued && !underway(db, change.book)) resetting = change.book
        }
        is ReadingChange.RemoveFromToRead -> { type = JournalEventType.ToReadRemove; payload = book(change.book); bookId = change.book }
        is ReadingChange.MoveToRead -> {
            type = JournalEventType.ToReadMove
            payload = encode(JournalToReadMovePayload.serializer(), JournalToReadMovePayload(bookId = change.book, afterBookId = change.after))
            bookId = change.book
        }
        is ReadingChange.CreateList -> {
            type = JournalEventType.ListCreate
            payload = encode(
                JournalListCreatePayload.serializer(),
                JournalListCreatePayload(
                    localId = change.localId, name = change.name, description = change.description,
                    isOrdered = change.ordered,
                ),
            )
        }
        is ReadingChange.RenameList -> {
            val ref = listRef(db, change.id, change.madeAs)
            type = JournalEventType.ListRename
            payload = encode(JournalListRenamePayload.serializer(), JournalListRenamePayload(listId = ref.listId, localId = ref.localId, name = change.name))
        }
        is ReadingChange.DeleteList -> {
            type = JournalEventType.ListDelete
            payload = encode(JournalListRef.serializer(), listRef(db, change.id, change.madeAs))
        }
        is ReadingChange.AddToList, is ReadingChange.RemoveFromList -> {
            val (id, book, madeAs) = when (change) {
                is ReadingChange.AddToList -> Triple(change.id, change.book, change.madeAs)
                is ReadingChange.RemoveFromList -> Triple(change.id, change.book, change.madeAs)
                else -> error("unreachable")
            }
            val ref = listRef(db, id, madeAs)
            bookId = book
            type = if (change is ReadingChange.AddToList) JournalEventType.ListAdd else JournalEventType.ListRemove
            payload = encode(JournalListBookPayload.serializer(), JournalListBookPayload(listId = ref.listId, localId = ref.localId, bookId = book))
        }
        is ReadingChange.MoveInList -> {
            val ref = listRef(db, change.id, change.madeAs)
            bookId = change.book
            type = JournalEventType.ListMove
            payload = encode(
                JournalListMovePayload.serializer(),
                JournalListMovePayload(listId = ref.listId, localId = ref.localId, bookId = change.book, afterBookId = change.after),
            )
        }
        is ReadingChange.ClearPosition -> {
            fileId = change.file
            type = JournalEventType.PositionClear
            payload = encode(JournalFilePayload.serializer(), JournalFilePayload(fileId = change.file))
            // This device's own place goes at once, as the web's does. Moves
            // not sent yet stay, since they can start or finish the Book; the
            // server clears the place they leave, being older.
            db.execute("DELETE FROM local_positions WHERE file_id = ?", change.file)
            dropLocalProgressWithoutPlace(db, change.file)
            db.execute("DELETE FROM reading_positions WHERE file_id = ?", change.file)
            resetFiles = setOf(change.file)
        }
    }
    val seq = append(db, type, at, payload, fileId, coalesceKey = null, bookId = bookId)
    deleting?.let { keepDeletedReadThrough(db, it, seq, at) }
    resetting?.let { resetFiles = resetPlaces(db, it, at, seq) }
    return RecordedChange(if (change is ReadingChange.CreateList) ReadingLayer.localId(seq) else null, resetFiles)
}

/** Whether the Book has a Read-through underway, as the screens show it. */
private fun underway(db: Db, book: Long): Boolean =
    db.first("SELECT 1 FROM read_throughs WHERE book_id = ? AND outcome = 'underway'", book) { true } ?: false

/**
 * Takes the Book's places back to the start, as the server does once it
 * applies a change that resets them (resetPositions in pkg/reading): deleting
 * the Read-through underway, starting one, or adding the Book to To Read.
 * Each main File's place reached by at goes, this device's own and the synced
 * copy, so the Book opens at the start at once rather than once a sync brings
 * the server's reset. A supplement's place stays, as does one reached after
 * at, as by reading again since. Moves not sent yet stay in the journal, as
 * Clear position leaves them: the server takes them in before the change,
 * which resets them too. It returns the Files whose place went.
 *
 * The server can apply the change without resetting anything, as a Start for
 * a Book another device started first, or a delete of one another device
 * finished, so what it takes is kept under its seq, saveFor, until the server
 * says ([restorePlaces]).
 */
internal fun resetPlaces(db: Db, book: Long, at: Double, saveFor: Long? = null): Set<Long> {
    val files = "SELECT id FROM book_files WHERE book_id = $book AND file_role = 'main'"
    val local = db.longs("SELECT file_id FROM local_positions WHERE file_id IN ($files) AND updated_at <= ?", at)
    val synced = db.longs("SELECT file_id FROM reading_positions WHERE file_id IN ($files) AND occurred_at <= ?", at)
    if (local.isEmpty() && synced.isEmpty()) return emptySet()
    if (saveFor != null) {
        savePlaces(db, saveFor, "local_positions", local)
        savePlaces(db, saveFor, "reading_positions", synced)
    }
    db.execute("DELETE FROM local_positions WHERE file_id IN (${idList(local)})")
    local.forEach { dropLocalProgressWithoutPlace(db, it) }
    db.execute("DELETE FROM reading_positions WHERE file_id IN (${idList(synced)})")
    return (local + synced).toSet()
}

/** The places tables resetPlaces takes rows from, which restorePlaces puts back. */
private val placeTables = listOf("local_positions", "reading_positions")

private fun columns(db: Db, table: String) = db.query("SELECT name, type FROM pragma_table_info('$table')") { it.string(0) to it.string(1) }

/** Keeps the rows of table for files, as resetPlaces takes them for the journal's event seq. */
private fun savePlaces(db: Db, seq: Long, table: String, files: List<Long>) {
    if (files.isEmpty()) return
    // A double goes as text with every digit: JSON keeps only 15.
    val fields = columns(db, table).joinToString(", ") { (name, type) ->
        val real = listOf("REAL", "DOUB", "FLOA").any { type.uppercase().contains(it) }
        "'$name', " + if (real) "CASE WHEN $name IS NULL THEN NULL ELSE printf('%!.17g', $name) END" else name
    }
    db.execute(
        """
        INSERT OR IGNORE INTO reset_saves (seq, place_table, file_id, row)
        SELECT ?, ?, file_id, json_object($fields) FROM $table WHERE file_id IN (${idList(files)})
        """,
        seq, table,
    )
}

/**
 * Puts back the places the events seqs reset here, the server having reset
 * none of them, or never getting them, as for a delete waiting for its id
 * that went. A File with a place since, as by
 * reading again, keeps that one. It returns the Books whose places came back.
 */
internal fun restorePlaces(db: Db, seqs: Collection<Long>): Set<Long> {
    if (seqs.isEmpty()) return emptySet()
    val these = "seq IN (${idList(seqs)})"
    val files = db.longs("SELECT DISTINCT file_id FROM reset_saves WHERE $these")
    if (files.isEmpty()) return emptySet()
    for (table in placeTables) {
        val names = columns(db, table).map { it.first }
        db.execute(
            """
            INSERT OR IGNORE INTO $table (${names.joinToString(", ")})
            SELECT ${names.joinToString(", ") { "json_extract(row, '$.$it')" }} FROM reset_saves WHERE $these AND place_table = ? ORDER BY seq
            """,
            table,
        )
    }
    db.execute("DELETE FROM reset_saves WHERE $these")
    files.forEach { keepLocalProgress(db, it) }
    return db.longs("SELECT DISTINCT book_id FROM book_files WHERE id IN (${idList(files)})").toSet()
}

/**
 * How the journal names List id: by the server's id, or by the local id a
 * List made here is known by until the feed brings it. madeAs, that local
 * id when the page knows it, finds the List as it is now, in the same write
 * as the change, so the feed replacing its id can't come between them.
 */
private fun listRef(db: Db, id: Long, madeAs: String?): JournalListRef {
    val current = currentListId(db, id, madeAs) ?: id
    if (current > 0) return JournalListRef(listId = current)
    val localId = db.first("SELECT local_id FROM lists WHERE id = ?", current) { it.stringOrNull(0) }
    return JournalListRef(localId = localId ?: madeAs ?: "")
}

// Laying changes over the record

/**
 * Part of the layer to rebuild: some Books' records and Read-throughs,
 * Read-throughs by id (one whose Book is gone names none), and Lists by id
 * or by the local id one made here has until the feed brings it. A feed page
 * fills one with what its entries name, and a change recorded here with what
 * it names, so each rebuilds only that.
 */
internal class LayerScope(
    val books: MutableSet<Long> = mutableSetOf(),
    val readThroughs: MutableSet<Long> = mutableSetOf(),
    val lists: MutableSet<Long> = mutableSetOf(),
    val localLists: MutableSet<String> = mutableSetOf(),
) {
    fun isEmpty() = books.isEmpty() && readThroughs.isEmpty() && lists.isEmpty() && localLists.isEmpty()

    /** Adds what change touches; book is the Book its journal row names, through its File for a place. */
    fun add(change: LayerEvent.Change, book: Long?) {
        when (change) {
            is LayerEvent.Change.ListCreate -> localLists += change.localId
            is LayerEvent.Change.ListRename -> add(change.list)
            is LayerEvent.Change.ListDelete -> add(change.list)
            is LayerEvent.Change.ListAdd -> add(change.list)
            is LayerEvent.Change.ListRemove -> add(change.list)
            is LayerEvent.Change.ListMove -> add(change.list)
            is LayerEvent.Change.DeleteReadThrough -> {
                change.id?.let { readThroughs += it }
                (book ?: change.book)?.let { books += it }
            }
            else -> book?.let { books += it }
        }
    }

    private fun add(list: ListRef) {
        when (list) {
            is ListRef.Id -> lists += list.id
            is ListRef.Local -> localLists += list.localId
        }
    }
}

/**
 * A scope widened to what rebuilding it depends on. To Read's order spans
 * Books, as a move names the Book it follows, so a rebuild of a Book whose To
 * Read state can move the others takes in every such Book ([toReadMovers]). A
 * place's Book takes in the Book its File is in now, and the reverse, since
 * the layer goes by the File. A List takes in both its ids.
 */
private class LayerPart(val books: Set<Long>, val readThroughs: Set<Long>, val lists: Set<Long>, val localLists: Set<String>) {
    val bookFilter get() = " WHERE book_id IN (${idList(books)})"
    val readThroughFilter get() = " WHERE book_id IN (${idList(books)}) OR id IN (${idList(readThroughs)})"

    fun has(list: ListRef) = when (list) {
        is ListRef.Id -> list.id in lists
        is ListRef.Local -> list.localId in localLists
    }
}

private fun widen(db: Db, scope: LayerScope): LayerPart {
    val books = scope.books.toMutableSet()
    if (books.isNotEmpty()) {
        val toRead = toReadMovers(db)
        var tookToRead = false
        while (true) {
            val had = books.size
            // A place's Book and its File's Book now, which the layer moves
            // it to.
            for (table in listOf("journal", "journal_applied")) {
                val ids = idList(books)
                books += db.longs(
                    """
                    SELECT book_id FROM book_files WHERE id IN (SELECT file_id FROM $table WHERE type IN ($PLACE_TYPES) AND book_id IN ($ids))
                    UNION SELECT book_id FROM $table WHERE type IN ($PLACE_TYPES) AND book_id IS NOT NULL
                        AND file_id IN (SELECT id FROM book_files WHERE book_id IN ($ids))
                    """,
                )
            }
            // Books never on To Read can't move the others there.
            if (!tookToRead && books.any { it in toRead }) {
                books += toRead
                tookToRead = true
            }
            if (books.size == had) break
        }
    }
    val localLists = scope.localLists.toMutableSet()
    if (scope.lists.isNotEmpty()) {
        val ids = idList(scope.lists)
        localLists += db.query(
            "SELECT local_id FROM synced_lists WHERE id IN ($ids) AND local_id IS NOT NULL UNION SELECT local_id FROM lists WHERE id IN ($ids) AND local_id IS NOT NULL",
        ) { it.string(0) }
    }
    val lists = scope.lists.toMutableSet()
    if (localLists.isNotEmpty()) {
        val marks = localLists.joinToString(",") { "?" }
        lists += db.longs(
            "SELECT id FROM synced_lists WHERE local_id IN ($marks) UNION SELECT id FROM lists WHERE local_id IN ($marks)",
            *(localLists.toList() + localLists.toList()).toTypedArray(),
        )
    }
    return LayerPart(books, scope.readThroughs.toSet(), lists, localLists)
}

/**
 * Every Book whose To Read state can move the others: those on To Read in the
 * synced copy or the layer, and those a To Read change not yet confirmed
 * names, moved, added, or removed, or as the Book a move follows. A page can
 * take one off To Read in both copies, as when it started here, while a move
 * still follows it.
 */
private fun toReadMovers(db: Db): Set<Long> {
    val types = listOf(JournalEventType.ToReadAdd, JournalEventType.ToReadRemove, JournalEventType.ToReadMove).joinToString(",") { "'${it.raw}'" }
    val move = JournalEventType.ToReadMove.raw
    return db.query(
        """
        SELECT book_id FROM synced_user_books WHERE to_read_position IS NOT NULL
        UNION SELECT book_id FROM user_books WHERE to_read_position IS NOT NULL
        UNION SELECT book_id FROM journal_applied WHERE type IN ($types) AND book_id IS NOT NULL
        UNION SELECT book_id FROM journal WHERE type IN ($types) AND book_id IS NOT NULL
        UNION SELECT json_extract(payload, '$.after_book_id') FROM journal_applied WHERE type = ?
        UNION SELECT json_extract(payload, '$.after_book_id') FROM journal WHERE type = ?
        """,
        move, move,
    ) { it.longOrNull(0) }.filterNotNull().toSet()
}

/**
 * Rebuilds what screens read from the synced copy and the changes not yet
 * confirmed: everything, or only the part scope names, which leaves exactly
 * what rebuilding everything would. Only rows that differ are written, so
 * screens observing them redraw only when the record really changed.
 */
internal fun rebuildLayer(db: Db, scope: LayerScope? = null) {
    val part = scope?.let { widen(db, it) }
    val record = syncedRecord(db, part)
    hideAwaited(db, record)
    val events = layerEvents(db, part)
    ReadingLayer.apply(events, record, layerFiles(db, events))
    write(db, record, part)
}

private fun syncedRecord(db: Db, part: LayerPart?): ReadingRecord {
    val record = ReadingRecord()
    val only = part?.bookFilter ?: ""
    db.query("SELECT book_id, rating, to_read_position, reference, page_flow FROM synced_user_books$only") {
        record.userBooks[it.long("book_id")] = ReadingRecord.UserBook(it.longOrNull("rating"), it.boolean("reference"), it.stringOrNull("page_flow"))
    }
    record.toRead += db.longs(
        "SELECT book_id FROM synced_user_books${if (only.isEmpty()) " WHERE" else "$only AND"} to_read_position IS NOT NULL ORDER BY to_read_position, book_id",
    )
    db.query(
        """
        SELECT id, book_id, begin_day, end_day, NULL AS began_at, NULL AS ended_at, NULL AS made_seq, outcome, paused, last_read_at,
            book_title, book_authors, 0 AS pending, 0 AS ended_here
        FROM synced_read_throughs${part?.readThroughFilter ?: ""}
        """,
    ) { readThrough(it).let { rt -> record.readThroughs[rt.id] = rt } }
    // A List made here has no id until its create is laid over.
    if (part != null && part.lists.isEmpty() && part.localLists.isEmpty()) return record
    val onlyLists = part?.let { " WHERE id IN (${idList(it.lists)})" } ?: ""
    val listBooks = listBooks(db, "synced_list_books", part?.lists)
    db.query(
        """
        SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, 0 AS pending
        FROM synced_lists$onlyLists ORDER BY id
        """,
    ) { list(it, listBooks).let { list -> record.lists[list.id] = list } }
    return record
}

/** Each List's Books in table, in the List's order. */
private fun listBooks(db: Db, table: String, lists: Set<Long>?): Map<Long, List<ReadingRecord.ListBook>> {
    val only = lists?.let { " WHERE list_id IN (${idList(it)})" } ?: ""
    return db.query("SELECT list_id, book_id, sort_order, added_at FROM $table$only ORDER BY list_id, ${listBookOrder(table)}") {
        it.long(0) to ReadingRecord.ListBook(it.long(1), it.longOrNull(2), it.double(3))
    }.groupBy({ it.first }, { it.second })
}

/**
 * How a List's Books are ordered, as the server orders them: by place in an
 * ordered List, newest first in an unordered one, and those with the same
 * sort_order and added_at as the List has them. table is the name or alias
 * of list_books or synced_list_books in the query.
 */
internal fun listBookOrder(table: String) = "$table.sort_order IS NULL, $table.sort_order, $table.added_at DESC, $table.tiebreak"

/** A List's Book as list_books and synced_list_books hold it. */
internal data class ListBookRow(val sortOrder: Long?, val addedAt: Double, val tiebreak: Long)

/**
 * The rows a List's Books, in its order, are kept as. tiebreak numbers each
 * Book among the earlier ones with the same sort_order and added_at, rarely
 * more than a few, so a Book added or removed rewrites only those Books' rows
 * besides its own.
 */
internal fun listBookRows(books: List<ReadingRecord.ListBook>): Map<Long, ListBookRow> {
    val ties = HashMap<Pair<Long?, Double>, Long>()
    val rows = HashMap<Long, ListBookRow>(books.size * 2)
    for (book in books) {
        val tie = book.sortOrder to book.addedAt
        val tiebreak = ties[tie] ?: 0L
        ties[tie] = tiebreak + 1
        rows[book.bookId] = ListBookRow(book.sortOrder, book.addedAt, tiebreak)
    }
    return rows
}

/** The rows table holds for lists, or every List, by List and Book. */
internal fun listBookRows(db: Db, table: String, lists: Set<Long>?): Map<Long, Map<Long, ListBookRow>> {
    val only = lists?.let { " WHERE list_id IN (${idList(it)})" } ?: ""
    val rows = HashMap<Long, HashMap<Long, ListBookRow>>()
    db.query("SELECT list_id, book_id, sort_order, added_at, tiebreak FROM $table$only") {
        rows.getOrPut(it.long(0)) { HashMap() }[it.long(1)] = ListBookRow(it.longOrNull(2), it.double(3), it.long(4))
    }
    return rows
}

/** Writes a List's Books, in its order, into table, changing only the rows that differ from have. */
internal fun writeListBooks(db: Db, books: List<ReadingRecord.ListBook>, list: Long, table: String, have: Map<Long, ListBookRow>) {
    val want = listBookRows(books)
    for (book in have.keys) {
        if (book !in want) db.execute("DELETE FROM $table WHERE list_id = ? AND book_id = ?", list, book)
    }
    for ((book, row) in want) {
        if (have[book] == row) continue
        db.execute(
            """
            INSERT INTO $table (list_id, book_id, sort_order, added_at, tiebreak) VALUES (?, ?, ?, ?, ?)
            ON CONFLICT (list_id, book_id) DO UPDATE SET sort_order = excluded.sort_order, added_at = excluded.added_at,
                tiebreak = excluded.tiebreak
            """,
            list, book, row.sortOrder, row.addedAt, row.tiebreak,
        )
    }
}

private fun readThrough(row: Row) = ReadingRecord.ReadThrough(
    id = row.long("id"), bookId = row.longOrNull("book_id"), beginDay = row.stringOrNull("begin_day"), endDay = row.stringOrNull("end_day"),
    beganAt = row.doubleOrNull("began_at"), endedAt = row.doubleOrNull("ended_at"), madeSeq = row.longOrNull("made_seq"), outcome = row.string("outcome"), paused = row.boolean("paused"), lastReadAt = row.doubleOrNull("last_read_at"),
    bookTitle = row.stringOrNull("book_title"), bookAuthors = row.stringOrNull("book_authors"), pending = row.boolean("pending"),
    endedHere = row.boolean("ended_here"),
)

private fun list(row: Row, books: Map<Long, List<ReadingRecord.ListBook>>): ReadingRecord.List {
    val id = row.long("id")
    return ReadingRecord.List(
        id = id, localId = row.stringOrNull("local_id"), name = row.string("name"), description = row.stringOrNull("description"),
        isOrdered = row.boolean("is_ordered"), defaultSort = row.string("default_sort"), ownerId = row.long("owner_id"),
        ownerName = row.string("owner_name"), permission = row.string("permission"), shares = row.string("shares"),
        books = books[id].orEmpty(), pending = row.boolean("pending"),
    )
}

/**
 * The changes the server hasn't confirmed, oldest first: those it took in
 * that the feed hasn't brought back yet, then those not yet sent.
 */
private fun layerEvents(db: Db, part: LayerPart?): List<LayerEvent> {
    val types = layerTypes.joinToString(",") { "'$it'" }
    val days = serverDays(db)
    // The part's Books' changes; with Lists, every List's, and with
    // Read-throughs by id, every delete by id alone and those naming one of
    // them, whose Book the feed can have taken away since. Those outside the
    // part are left out below.
    val only = part?.let {
        val any = mutableListOf("($BOOK_OF IN (${idList(it.books)}) AND type NOT LIKE 'list_%')")
        if (it.lists.isNotEmpty() || it.localLists.isNotEmpty()) any += "type LIKE 'list_%'"
        if (it.readThroughs.isNotEmpty()) {
            any += "(type = '${JournalEventType.ReadThroughDelete.raw}' AND ($BOOK_OF IS NULL " +
                "OR json_extract(payload, '$.read_through_id') IN (${idList(it.readThroughs)})))"
        }
        " AND (${any.joinToString(" OR ")})"
    } ?: ""
    return db.query(
        """
        SELECT seq, type, at, payload, 1 AS accepted, $BOOK_OF AS book FROM journal_applied WHERE type IN ($types)$only
        UNION ALL
        SELECT seq, type, at, payload, 0 AS accepted, $BOOK_OF AS book FROM journal WHERE type IN ($types)$only
        ORDER BY seq
        """,
    ) { row ->
        val event = layerEvent(row.long("seq"), row.string("type"), row.double("at"), row.string("payload"), days)?.copy(accepted = row.boolean("accepted"))
        event?.takeIf { part == null || part.covers(it.change, row.longOrNull("book")) }
    }.filterNotNull()
}

/** The Book a journal row names, through its File for a place or session. */
private const val BOOK_OF = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"

/**
 * Whether a journal row is about one of books: by the Book it names, or for
 * a place or session, also by the Book its File is in now, which the layer
 * goes by, since a File can move to another Book.
 */
private fun placeOf(books: Set<Long>): String {
    val ids = idList(books)
    return "($BOOK_OF IN ($ids) OR file_id IN (SELECT id FROM book_files WHERE book_id IN ($ids)))"
}

private val PLACE_TYPES = listOf(JournalEventType.ReadingPosition, JournalEventType.ReadingSession).joinToString(",") { "'${it.raw}'" }

private fun LayerPart.covers(change: LayerEvent.Change, book: Long?): Boolean = when (change) {
    is LayerEvent.Change.ListCreate -> change.localId in localLists
    is LayerEvent.Change.ListRename -> has(change.list)
    is LayerEvent.Change.ListDelete -> has(change.list)
    is LayerEvent.Change.ListAdd -> has(change.list)
    is LayerEvent.Change.ListRemove -> has(change.list)
    is LayerEvent.Change.ListMove -> has(change.list)
    is LayerEvent.Change.DeleteReadThrough -> book != null || change.id in readThroughs
    else -> true
}

/** The event in the journal as the layer lays it over the synced copy, dated as days says the server will date it. */
internal fun layerEvent(seq: Long, type: String, at: Double, payload: String, days: ServerDays = ServerDays.phone()): LayerEvent? {
    fun <T> decode(serializer: KSerializer<T>): T? = try {
        ShishoJson.decodeFromString(serializer, payload)
    } catch (_: IllegalArgumentException) {
        null
    }
    fun ref(listId: Long?, localId: String?): ListRef? = when {
        listId != null -> ListRef.Id(listId)
        !localId.isNullOrEmpty() -> ListRef.Local(localId)
        else -> null
    }
    fun JournalBookPayload.eventDay() = days.status(at, day)
    val change: LayerEvent.Change? = when (JournalEventType.of(type)) {
        JournalEventType.ReadThroughStart -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Start(it.bookId, it.eventDay()) }
        JournalEventType.ReadThroughFinish -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Finish(it.bookId, it.eventDay()) }
        JournalEventType.ReadThroughAbandon -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Abandon(it.bookId, it.eventDay()) }
        JournalEventType.ReadThroughPause -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Pause(it.bookId) }
        JournalEventType.ReadThroughResume -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Resume(it.bookId) }
        JournalEventType.ReadThroughDelete ->
            decode(JournalReadThroughDeletePayload.serializer())?.let { LayerEvent.Change.DeleteReadThrough(it.readThroughId, it.bookId) }
        JournalEventType.ReferenceMark -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.ReferenceMark(it.bookId) }
        JournalEventType.ReferenceRemove -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.ReferenceRemove(it.bookId) }
        JournalEventType.RatingSet -> decode(JournalRatingPayload.serializer())?.let { LayerEvent.Change.Rating(it.bookId, it.rating) }
        JournalEventType.RatingClear -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.Rating(it.bookId, null) }
        JournalEventType.ToReadAdd -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.ToReadAdd(it.bookId) }
        JournalEventType.ToReadRemove -> decode(JournalBookPayload.serializer())?.let { LayerEvent.Change.ToReadRemove(it.bookId) }
        JournalEventType.ToReadMove -> decode(JournalToReadMovePayload.serializer())?.let { LayerEvent.Change.ToReadMove(it.bookId, it.afterBookId) }
        JournalEventType.ListCreate -> decode(JournalListCreatePayload.serializer())?.let {
            LayerEvent.Change.ListCreate(it.localId, it.name, it.description, it.isOrdered)
        }
        JournalEventType.ListRename -> decode(JournalListRenamePayload.serializer())?.let { p ->
            ref(p.listId, p.localId)?.let { LayerEvent.Change.ListRename(it, p.name) }
        }
        JournalEventType.ListDelete -> decode(JournalListRef.serializer())?.let { p -> ref(p.listId, p.localId)?.let { LayerEvent.Change.ListDelete(it) } }
        JournalEventType.ListAdd -> decode(JournalListBookPayload.serializer())?.let { p ->
            ref(p.listId, p.localId)?.let { LayerEvent.Change.ListAdd(it, p.bookId) }
        }
        JournalEventType.ListRemove -> decode(JournalListBookPayload.serializer())?.let { p ->
            ref(p.listId, p.localId)?.let { LayerEvent.Change.ListRemove(it, p.bookId) }
        }
        JournalEventType.ListMove -> decode(JournalListMovePayload.serializer())?.let { p ->
            ref(p.listId, p.localId)?.let { LayerEvent.Change.ListMove(it, p.bookId, p.afterBookId) }
        }
        JournalEventType.ReadingPosition -> decode(JournalPositionPayload.serializer())?.let { p ->
            LayerEvent.Change.Position(
                file = p.fileId, seconds = p.seconds, page = p.page, percentage = p.percentage, atEnd = p.atEnd,
                listened = p.listenedSeconds ?: 0.0, day = day(at, days.reading),
                sinceDay = timestamp(p.listeningSince)?.let { day(it, days.reading) },
                since = timestamp(p.listeningSince),
            )
        }
        JournalEventType.ReadingSession -> decode(JournalSessionPayload.serializer())?.let { LayerEvent.Change.Session(it.fileId) }
        else -> null
    }
    return change?.let { LayerEvent(seq, at, it) }
}

private fun layerFiles(db: Db, events: List<LayerEvent>): Map<Long, LayerFile> {
    val ids = events.mapNotNull {
        when (val change = it.change) {
            is LayerEvent.Change.Position -> change.file
            is LayerEvent.Change.Session -> change.file
            else -> null
        }
    }.toSet()
    if (ids.isEmpty()) return emptyMap()
    return db.query("SELECT id, book_id, file_role, page_count, duration_seconds FROM book_files WHERE id IN (${idList(ids)})") {
        it.long("id") to LayerFile(
            bookId = it.long("book_id"), supplement = it.string("file_role") == "supplement", pageCount = it.longOrNull("page_count"),
            duration = it.doubleOrNull("duration_seconds"),
        )
    }.toMap()
}

/**
 * Writes record over what screens read, changing only rows that differ:
 * everything, or only the part's Books, Read-throughs, and Lists. To Read is
 * numbered whole either way: a part with a Book on To Read holds every Book
 * on it.
 */
private fun write(db: Db, record: ReadingRecord, part: LayerPart?) {
    val only = part?.bookFilter ?: ""

    // The user's record of each Book.
    val places = record.toRead.withIndex().associate { (index, id) -> id to (index + 1).toLong() }
    data class Have(val rating: Long?, val place: Long?, val reference: Boolean, val pageFlow: String?)
    val have = db.query("SELECT book_id, rating, to_read_position, reference, page_flow FROM user_books$only") {
        it.long("book_id") to Have(it.longOrNull("rating"), it.longOrNull("to_read_position"), it.boolean("reference"), it.stringOrNull("page_flow"))
    }.toMap()
    val bookIds = record.userBooks.keys + record.toRead
    for (id in have.keys - bookIds) db.execute("DELETE FROM user_books WHERE book_id = ?", id)
    for (id in bookIds) {
        val want = record.userBooks[id] ?: ReadingRecord.UserBook()
        val place = places[id]
        if (have[id] == Have(want.rating, place, want.reference, want.pageFlow)) continue
        db.execute(
            """
            INSERT INTO user_books (book_id, rating, to_read_position, reference, page_flow, generation) VALUES (?, ?, ?, ?, ?, 0)
            ON CONFLICT (book_id) DO UPDATE SET rating = excluded.rating, to_read_position = excluded.to_read_position,
                reference = excluded.reference, page_flow = excluded.page_flow
            """,
            id, want.rating, place, want.reference, want.pageFlow,
        )
    }

    // Read-throughs.
    val haveReadThroughs = db.query(
        """
        SELECT id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome, paused, last_read_at, book_title, book_authors,
            pending, ended_here
        FROM read_throughs${part?.readThroughFilter ?: ""}
        """,
    ) { readThrough(it) }.associateBy { it.id }
    for (id in haveReadThroughs.keys - record.readThroughs.keys) db.execute("DELETE FROM read_throughs WHERE id = ?", id)
    for ((id, rt) in record.readThroughs) {
        if (haveReadThroughs[id] == rt) continue
        db.execute(
            """
            INSERT INTO read_throughs (id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome, paused, last_read_at,
                book_title, book_authors, pending, ended_here, generation)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
            ON CONFLICT (id) DO UPDATE SET book_id = excluded.book_id, begin_day = excluded.begin_day, end_day = excluded.end_day,
                began_at = excluded.began_at, ended_at = excluded.ended_at, made_seq = excluded.made_seq, outcome = excluded.outcome,
                paused = excluded.paused, last_read_at = excluded.last_read_at,
                book_title = excluded.book_title, book_authors = excluded.book_authors, pending = excluded.pending,
                ended_here = excluded.ended_here
            """,
            id, rt.bookId, rt.beginDay, rt.endDay, rt.beganAt, rt.endedAt, rt.madeSeq, rt.outcome, rt.paused, rt.lastReadAt, rt.bookTitle,
            rt.bookAuthors, rt.pending, rt.endedHere,
        )
    }

    // Lists.
    if (part != null && part.lists.isEmpty() && part.localLists.isEmpty()) return
    val haveLists = db.query(
        "SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending FROM lists" +
            (part?.let { " WHERE id IN (${idList(it.lists)})" } ?: ""),
    ) { list(it, emptyMap()) }.associateBy { it.id }
    val haveBooks = listBookRows(db, "list_books", part?.lists)
    for (id in haveLists.keys - record.lists.keys) db.execute("DELETE FROM lists WHERE id = ?", id)
    for ((id, list) in record.lists) {
        if (haveLists[id] != list.copy(books = emptyList())) {
            db.execute(
                """
                INSERT INTO lists (id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending,
                    generation)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
                ON CONFLICT (id) DO UPDATE SET local_id = excluded.local_id, name = excluded.name, description = excluded.description,
                    is_ordered = excluded.is_ordered, default_sort = excluded.default_sort, owner_id = excluded.owner_id,
                    owner_name = excluded.owner_name, permission = excluded.permission, shares = excluded.shares, pending = excluded.pending
                """,
                id, list.localId, list.name, list.description, list.isOrdered, list.defaultSort, list.ownerId, list.ownerName, list.permission,
                list.shares, list.pending,
            )
        }
        writeListBooks(db, list.books, id, "list_books", haveBooks[id].orEmpty())
    }
}

// Confirming

/**
 * Keeps a reading change the server took in until the feed brings the
 * record back, and a Reading Session until Reading Stats count it. A
 * duplicate was taken in by an earlier send whose answer never came.
 */
internal fun keepAccepted(db: Db, row: JournalRow, now: Double = nowSeconds(), duplicate: Boolean = false) {
    if (row.type in layerTypes) {
        db.execute(
            """
            INSERT OR REPLACE INTO journal_applied (seq, event_id, type, at, payload, file_id, book_id, accepted_at, sent_unnamed)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            row.seq, row.eventId, row.type, row.at, row.payload, row.fileId, row.bookId, now, row.sentUnnamed,
        )
    }
    if (row.type == JournalEventType.ReadingSession.raw) {
        db.execute(
            "INSERT OR REPLACE INTO unstated_sessions (event_id, payload, accepted_at, seq) VALUES (?, ?, ?, ?)", row.eventId, row.payload, now,
            row.seq,
        )
    }
    val book = row.bookId
    val pending = db.first("SELECT EXISTS (SELECT 1 FROM pending_read_through_deletes)") { it.long(0) != 0L } ?: false
    if (!pending) return
    if (book != null && readThroughTypes.any { it.raw == row.type }) {
        // The first of a delete's making events the server takes in: the
        // Read-throughs the feed brought by now were there before them, so
        // they can't be the one those events make. Later ones can't say so:
        // the feed may have brought what earlier ones made, and neither can a
        // duplicate, whose Read-through a pull since the send it answers may
        // have brought.
        val untaken = db.query(
            """
            SELECT seq, known_ids FROM pending_read_through_deletes WHERE book_id = ? AND seq > ? AND made_seq <= ? AND read_through_id IS NULL
                AND NOT taken_in
            """,
            book, row.seq, row.seq,
        ) { it.long("seq") to knownIds(it.string("known_ids")) }
        val synced = if (untaken.isEmpty() || duplicate) emptyList() else db.longs("SELECT id FROM synced_read_throughs WHERE book_id = ?", book)
        for ((seq, known) in untaken) {
            db.execute(
                "UPDATE pending_read_through_deletes SET taken_in = 1, known_ids = ? WHERE seq = ?",
                (known + synced).sorted().joinToString(",", "[", "]"), seq,
            )
        }
    }
    db.execute("UPDATE pending_read_through_deletes SET accepted_at = ? WHERE event_id = ?", now, row.eventId)
}

/**
 * The feed brought a Book's Read-through or record: the changes of types to
 * it the server took in are in the synced copy now, so they stop being laid
 * over it. Syncs run one at a time, so what the feed brings after a change
 * was taken in already holds it. Each kind confirms only its own changes: a
 * Book's record can come a page before the Read-through a place started.
 */
internal fun confirmApplied(db: Db, book: Long, types: List<JournalEventType>) {
    val names = types.joinToString(",") { "'${it.raw}'" }
    val bookOf = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"
    // Checked first: a delete run counts as a change to what observes it.
    val any = db.first("SELECT EXISTS (SELECT 1 FROM journal_applied WHERE $bookOf = ? AND type IN ($names))", book) { it.long(0) != 0L } ?: false
    if (any) db.execute("DELETE FROM journal_applied WHERE $bookOf = ? AND type IN ($names)", book)
}

/**
 * The feed brought a List: the changes to it the server took in, named by
 * its id or the local id this installation made it under.
 */
internal fun confirmApplied(db: Db, list: Long, localId: String?) {
    val match = "type LIKE 'list_%' AND (json_extract(payload, '$.list_id') = ? OR json_extract(payload, '$.local_id') = ?)"
    val any = db.first("SELECT EXISTS (SELECT 1 FROM journal_applied WHERE $match)", list, localId ?: "") { it.long(0) != 0L } ?: false
    if (any) db.execute("DELETE FROM journal_applied WHERE $match", list, localId ?: "")
}

/**
 * The feed caught up after since: what the server took in before then is in
 * the synced copy now, so what those changes touched is rebuilt, with any
 * Read-through delete that got the id it waited for, or went. It returns
 * whether one got its id or went, so it, or the changes behind it, can go.
 */
suspend fun CatalogStore.feedCaughtUp(since: Double): Boolean = write { db ->
    val scope = LayerScope()
    // A place or session goes by the Book its File is in now too, which
    // nothing links to once its row goes.
    db.query(
        "SELECT seq, type, at, payload, $BOOK_OF AS book, (SELECT f.book_id FROM book_files f WHERE f.id = file_id) AS file_book FROM journal_applied WHERE accepted_at < ?",
        since,
    ) { row ->
        layerEvent(row.long("seq"), row.string("type"), row.double("at"), row.string("payload"))?.let {
            scope.add(it.change, row.longOrNull("book"))
            row.longOrNull("file_book")?.let { book -> scope.books += book }
        }
    }
    db.execute("DELETE FROM journal_applied WHERE accepted_at < ?", since)
    val named = settlePendingDeletes(db, scope)
    if (!scope.isEmpty()) rebuildLayer(db, scope)
    named
}

/**
 * The page's Books with places or sessions laid over them, by the Book their
 * journal rows name or the one their File is in now: what a place does
 * depends on its File, which the Book's entry brings.
 */
internal fun booksWithPlaces(db: Db, books: Set<Long>): Set<Long> {
    if (books.isEmpty()) return emptySet()
    val sql = listOf("journal", "journal_applied").joinToString(" UNION ") { table ->
        """
        SELECT $BOOK_OF FROM $table WHERE type IN ($PLACE_TYPES)
        UNION SELECT book_id FROM book_files WHERE id IN (SELECT file_id FROM $table WHERE type IN ($PLACE_TYPES))
        """
    }
    return books intersect db.longs(sql).toSet()
}

// Deleting a Read-through before the feed brings it

/**
 * Deletes a Read-through made here that the server has, or may have, made
 * too: its making events were sent or are being sent, or reading made it,
 * whose places can't be dropped. The server deletes a finished Read-through
 * only by its id, so the delete waits in the journal, naming it by its id
 * here, which hides it at once, until the feed brings the one those events
 * made ([settlePendingDeletes]). The Book's later changes wait behind it, so
 * the server takes them after the delete, as they were made: a start isn't
 * lost to the Read-through still underway there, and a place after it
 * doesn't carry that one on. It returns the delete's seq.
 */
internal fun deleteOnceKnown(db: Db, id: Long, book: Long, at: Double, day: String): Long? {
    val deleted = db.first("SELECT begin_day, end_day, began_at, ended_at FROM read_throughs WHERE id = ?", id) {
        listOf(it.stringOrNull("begin_day"), it.stringOrNull("end_day"), it.doubleOrNull("began_at"), it.doubleOrNull("ended_at"))
    } ?: return null
    val known = db.longs("SELECT id FROM synced_read_throughs WHERE book_id = ? ORDER BY id", book)
    val names = readThroughTypes.joinToString(",") { "'${it.raw}'" }
    val made = makingEvent(db, id, book) ?: 0L
    val takenIn = db.first(
        """
        SELECT EXISTS (SELECT 1 FROM journal_applied
            WHERE COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id)) = ? AND type IN ($names) AND seq >= ?)
        """,
        book, made,
    ) { it.long(0) != 0L } ?: false
    // What made it goes as it is: a later place or snapshot of the same
    // sitting doesn't replace it from behind the delete.
    db.execute("UPDATE journal SET coalesce_key = NULL WHERE book_id = ? AND coalesce_key IS NOT NULL", book)
    val payload = journalJson.encodeToString(
        JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = id, day = day),
    )
    val seq = append(db, JournalEventType.ReadThroughDelete, at, payload, fileId = null, coalesceKey = null, bookId = book)
    // The event that made it, which a server keeping what each event made
    // deletes it by ([pendingJournal]).
    // Named by it from the start when a server that keeps what events made
    // has it, so the feed can't match it to another device's Read-through
    // first.
    val maker = db.first(
        """
        SELECT event_id, sent_at IS NOT NULL AND NOT sent_unnamed FROM journal WHERE seq = ?
        UNION SELECT event_id, NOT sent_unnamed FROM journal_applied WHERE seq = ?
        """,
        made, made,
    ) { it.string(0) to (it.long(1) != 0L) }
    db.execute(
        """
        INSERT INTO pending_read_through_deletes (seq, event_id, book_id, begin_day, end_day, began_at, ended_at, made_seq, known_ids,
            taken_in, deleted_at, made_event_id, by_event)
        SELECT seq, event_id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM journal WHERE seq = ?
        """,
        book, deleted[0], deleted[1], deleted[2], deleted[3], made, known.joinToString(",", "[", "]"), takenIn, at, maker?.first,
        maker?.second ?: false, seq,
    )
    return seq
}

/**
 * The seq of the event that made the Read-through id of book, laid over the
 * record as a rebuild lays it: the latest that brought it in, since one
 * started by reading can have the id of an older one gone. Null when none did.
 */
private fun makingEvent(db: Db, id: Long, book: Long): Long? {
    val part = widen(db, LayerScope(books = mutableSetOf(book)))
    val record = syncedRecord(db, part)
    hideAwaited(db, record)
    val events = layerEvents(db, part)
    val files = layerFiles(db, events)
    var made: Long? = null
    for (event in events) {
        val had = id in record.readThroughs
        ReadingLayer.apply(event, record, files)
        if (!had && id in record.readThroughs) made = event.seq
    }
    return made
}

/**
 * Gives each Read-through delete waiting for its id the id of the one its
 * making events made, once nothing of the Book's before it waits to be sent
 * or for the feed, and the feed has caught up, so every Read-through it could
 * be is in the synced copy. A delete whose events the server took none of,
 * or whose Read-through the feed never brought, as in a Book marked Reference
 * elsewhere first, goes, as does one that can't tell which it is
 * ([PendingDelete.Waiting.match]), leaving what the feed brought for the user. What
 * each changes goes in scope, for the layer to be rebuilt. It returns whether
 * any got its id or went, so what waited behind it can be sent.
 */
internal fun settlePendingDeletes(db: Db, scope: LayerScope): Boolean {
    val names = readThroughTypes.joinToString(",") { "'${it.raw}'" }
    val bookOf = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"
    var named = false
    // One naming the event that made its Read-through needs no id: once the
    // feed has caught up after the server took it in, the synced copy holds
    // what it did.
    val done = """
        FROM pending_read_through_deletes WHERE by_event AND read_through_id IS NULL
            AND event_id NOT IN (SELECT event_id FROM journal) AND event_id NOT IN (SELECT event_id FROM journal_applied)
        """
    val doneBooks = db.longs("SELECT book_id $done")
    if (doneBooks.isNotEmpty()) {
        scope.books += doneBooks
        db.execute("DELETE $done")
    }
    val pending = db.query(
        """
        SELECT seq, book_id, begin_day, end_day, began_at, ended_at, known_ids, taken_in FROM pending_read_through_deletes
        WHERE read_through_id IS NULL AND NOT by_event ORDER BY seq
        """,
    ) { PendingRow(it.long("seq"), waitingDelete(it)) }
    for (row in pending) {
        val behind = db.first(
            """
            SELECT EXISTS (SELECT 1 FROM journal WHERE book_id = ? AND seq < ? AND type IN ($names) AND held_for IS NULL)
                OR EXISTS (SELECT 1 FROM journal_applied WHERE $bookOf = ? AND seq < ? AND type IN ($names))
            """,
            row.book, row.seq, row.book, row.seq,
        ) { it.long(0) != 0L } ?: false
        if (behind) continue
        scope.books += row.book
        val claimed = db.longs("SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL").toSet()
        val synced = db.query("SELECT id, begin_day, end_day FROM synced_read_throughs WHERE book_id = ? ORDER BY id", row.book) {
            PendingDelete.Candidate(it.long("id"), it.stringOrNull("begin_day"), it.stringOrNull("end_day"))
        }
        val match = row.waiting.match(synced, claimed, serverZones(db))
        if (match != null) {
            val day = db.first("SELECT payload FROM journal WHERE seq = ?", row.seq) { it.string(0) }?.let {
                runCatching { journalJson.decodeFromString(JournalReadThroughDeletePayload.serializer(), it).day }.getOrNull()
            } ?: ""
            val payload = journalJson.encodeToString(
                JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = match, day = day),
            )
            db.execute("UPDATE journal SET payload = ? WHERE seq = ?", payload, row.seq)
            db.execute("UPDATE pending_read_through_deletes SET read_through_id = ? WHERE seq = ?", match, row.seq)
            scope.readThroughs += match
            named = true
        } else {
            db.execute("DELETE FROM journal WHERE seq = ?", row.seq)
            db.execute("DELETE FROM pending_read_through_deletes WHERE seq = ?", row.seq)
            restorePlaces(db, listOf(row.seq))
            named = true
        }
    }
    return named
}

/** A pending delete's known_ids, a JSON array of ids. */
private fun knownIds(json: String): Set<Long> = json.removeSurrounding("[", "]").split(",").mapNotNull { it.trim().toLongOrNull() }.toSet()

private data class PendingRow(val seq: Long, val waiting: PendingDelete.Waiting) {
    val book get() = waiting.bookId
}

/**
 * Keeps the Read-through the journal's delete seq deletes by the server's id,
 * as the synced copy has it, until Reading Stats count the delete, as one
 * waiting for its id is kept: the server deletes its sessions with it, so those
 * not sent yet, or not counted yet, stay out of Reading Stats and the Calendar
 * ([sessionSnapshots]), and so does its finish, or its Did Not Finish, which
 * the copies count ([deletedEnds]). Once the feed brings the delete, the
 * synced copy can't say what the Read-through was.
 */
internal fun keepDeletedReadThrough(db: Db, id: Long, seq: Long, at: Double) {
    db.execute(
        """
        INSERT INTO pending_read_through_deletes (seq, event_id, book_id, begin_day, end_day, known_ids, taken_in, deleted_at, read_through_id,
            outcome, ended_seen_at, ended_seen_seq, former_book_id)
        SELECT j.seq, j.event_id, rt.book_id, rt.begin_day, rt.end_day, '[]', 0, ?, rt.id, rt.outcome, rt.ended_seen_at, rt.ended_seen_seq,
            rt.former_book_id
        FROM journal j JOIN synced_read_throughs rt ON rt.id = ? WHERE j.seq = ?
        """,
        at, id, seq,
    )
}

/**
 * The Read-throughs deleted here whose sessions the server deletes with
 * them, until Reading Stats count the delete, with every other Read-through
 * of their Books shown here, synced or made here ([PendingDelete.deletes]).
 * Each is dated in zone, the user's: the day the server gives a moment a
 * change not yet confirmed began or ended one, which can differ from the
 * phone's. One whose Book the server deleted has no sessions left here to
 * take, its Files gone with it.
 */
internal fun deletedReadThroughs(db: Db, zone: ZoneId): List<PendingDelete.ReadThrough> {
    fun days(beginDay: String?, endDay: String?, beganAt: Double?, endedAt: Double?): Pair<String?, String?> {
        val begin = beganAt?.let { day(it, zone) } ?: beginDay
        val end = endedAt?.let { day(it, zone) } ?: endDay
        // A Read-through ends no earlier than it began, as the server dates it.
        return begin to if (begin != null && end != null && end < begin) begin else end
    }
    val deleted = db.query(
        """
        SELECT seq, book_id, begin_day, end_day, began_at, ended_at, deleted_at, read_through_id, made_seq FROM pending_read_through_deletes
        WHERE book_id IS NOT NULL
        """,
    ) {
        val beganAt = it.doubleOrNull("began_at")
        val endedAt = it.doubleOrNull("ended_at")
        val (begin, end) = days(it.stringOrNull("begin_day"), it.stringOrNull("end_day"), beganAt, endedAt)
        // Waiting for its id, it was made here; the delete's seq stands in.
        // With no end day, it was underway when deleted.
        PendingDelete.ReadThrough(
            it.longOrNull("read_through_id") ?: -it.long("seq"), it.long("book_id"), begin, end, underway = end == null,
            madeAt = beganAt ?: endedAt, deletedAt = it.double("deleted_at"), madeSeq = it.longOrNull("made_seq"), deletedSeq = it.long("seq"),
        )
    }
    if (deleted.isEmpty()) return deleted
    val others = db.query(
        """
        SELECT id, book_id, begin_day, end_day, began_at, ended_at, made_seq, outcome FROM read_throughs
        WHERE book_id IN (${idList(deleted.map { it.bookId }.toSet())}) AND id NOT IN (${idList(deleted.map { it.id }.toSet())})
        """,
    ) {
        val beganAt = it.doubleOrNull("began_at")
        val endedAt = it.doubleOrNull("ended_at")
        val (begin, end) = days(it.stringOrNull("begin_day"), it.stringOrNull("end_day"), beganAt, endedAt)
        PendingDelete.ReadThrough(
            it.long("id"), it.long("book_id"), begin, end, it.string("outcome") == "underway", beganAt ?: endedAt,
            madeSeq = it.longOrNull("made_seq"),
        )
    }
    return deleted + others
}

/** A row of pending_read_through_deletes as the delete waiting for its id. */
private fun waitingDelete(row: Row) = PendingDelete.Waiting(
    row.long("book_id"), row.stringOrNull("begin_day"), row.stringOrNull("end_day"), row.doubleOrNull("began_at"),
    row.doubleOrNull("ended_at"), knownIds(row.string("known_ids")), row.boolean("taken_in"),
)

/**
 * The time zones the server can have dated a Read-through made here in: the
 * user's setting, when Reading Stats said it, or UTC, its default for a user
 * with none, as well as the phone's own.
 */
private fun serverZones(db: Db): List<ZoneId> = listOfNotNull(ZoneId.systemDefault(), zoneOrNull(statsZone(db)), ZoneOffset.UTC)

/**
 * Takes out of record the synced Read-throughs a delete waiting for its id
 * could be deleting, so the one it deleted stays hidden while the sync that
 * brings it runs, until the feed has caught up and the delete gets its id
 * ([settlePendingDeletes]). If the delete goes instead, they show again. A
 * making event sent whose answer hasn't come may have been taken in, as when
 * the answer was lost and the next sync pulls before it sends the event again,
 * so it hides them too. It goes by each Read-through's own Book, so a rebuild
 * of part of the layer hides what rebuilding everything would.
 */
private fun hideAwaited(db: Db, record: ReadingRecord) {
    val names = readThroughTypes.joinToString(",") { "'${it.raw}'" }
    val waiting = db.query(
        """
        SELECT * FROM (
            SELECT book_id, begin_day, end_day, began_at, ended_at, known_ids,
                taken_in OR by_event OR EXISTS (SELECT 1 FROM journal j WHERE j.book_id = p.book_id AND j.seq < p.seq
                    AND j.seq >= p.made_seq AND j.type IN ($names) AND j.sent_at IS NOT NULL) AS taken_in
            FROM pending_read_through_deletes p WHERE read_through_id IS NULL)
        WHERE taken_in
        """,
    ) { waitingDelete(it) }
    if (waiting.isEmpty()) return
    val zones = serverZones(db)
    val claimed = db.longs("SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL").toSet()
    for (delete in waiting) {
        val synced = record.readThroughs.values.filter { it.bookId == delete.bookId }.map { PendingDelete.Candidate(it.id, it.beginDay, it.endDay) }
        for (rt in delete.possible(synced, claimed, zones)) record.readThroughs.remove(rt.id)
    }
}

/** Which Read-through a delete waiting for its id deletes. */
object PendingDelete {
    data class Candidate(val id: Long, val beginDay: String?, val endDay: String?)

    /**
     * A delete waiting for its id: the deleted Read-through's Book and days,
     * the moments its making events began and ended it, the ids of the Book's
     * Read-throughs the feed had brought before the server took in the first
     * of its making events, and whether it took one in.
     */
    data class Waiting(
        val bookId: Long,
        val beginDay: String?,
        val endDay: String?,
        val beganAt: Double?,
        val endedAt: Double?,
        val known: Set<Long>,
        val takenIn: Boolean,
    ) {
        /**
         * Of the Book's Read-throughs the feed brought, those its making events
         * could have made: brought since, claimed by no other delete, and begun
         * and ended on the days the deleted one did, since another device can
         * make one meanwhile, as when the web marks the Book read and the
         * server takes the places in without making one of them. The server
         * dates a Read-through reading made in the user's time zone setting,
         * or UTC without one, so a day counts in any of zones, the phone's
         * among them. None until the server takes one in: the feed brought every one
         * there before that.
         */
        fun possible(synced: List<Candidate>, claimed: Set<Long>, zones: List<ZoneId>): List<Candidate> {
            if (!takenIn) return emptyList()
            val begins = days(beginDay, beganAt, zones)
            val ends = days(endDay, endedAt, zones)
            return synced.filter { it.id !in known && it.id !in claimed && matches(it.beginDay, begins) && matches(it.endDay, ends) }
        }

        /**
         * The one its making events made: the only possible one. Null when
         * there's none, or when more than one could be it, since deleting the
         * wrong one loses another Read-through; the user can delete the right
         * one by its id then.
         */
        fun match(synced: List<Candidate>, claimed: Set<Long>, zones: List<ZoneId>): Long? =
            possible(synced, claimed, zones).singleOrNull()?.id

        /**
         * The days a Read-through's begin or end can have, null for one it
         * doesn't have: the day the phone gave it, and at's day in each of
         * zones.
         */
        private fun days(given: String?, at: Double?, zones: List<ZoneId>): Set<String>? {
            if (given == null && at == null) return null
            return setOfNotNull(given) + (at?.let { zones.map { zone -> day(it, zone) } } ?: emptyList())
        }

        /** Whether a Read-through's day is one of days, or neither has one. */
        private fun matches(day: String?, days: Set<String>?): Boolean =
            if (day == null || days == null) day == null && days == null else day in days
    }

    /**
     * One of the Read-throughs of a Book with a Read-through deleted here, as
     * the server places Reading Sessions in them (readThroughAt in
     * pkg/reading): its days, and whether it's underway, which leaves it open
     * after its begin day. madeAt is when a change not yet confirmed made it,
     * for one made here, and deletedAt when it was deleted here, for one whose
     * sessions the server deletes with it. madeSeq and deletedSeq are those
     * changes' places in the journal, when known.
     */
    data class ReadThrough(
        val id: Long,
        val bookId: Long,
        val beginDay: String?,
        val endDay: String?,
        val underway: Boolean,
        val madeAt: Double? = null,
        val deletedAt: Double? = null,
        val madeSeq: Long? = null,
        val deletedSeq: Long? = null,
    ) {
        /**
         * Whether it was underway on day: from its begin day, or from before
         * anything was recorded without one, to its end day, or on with none
         * while underway. One that ended with no end day covers no day.
         */
        fun covers(day: String): Boolean = (beginDay == null || beginDay <= day) && (underway || endDay != null && endDay >= day)
    }

    /**
     * Whether a session of book that started at startedAt, on day in the
     * user's time zone, is in a Read-through deleted here, so the server
     * deletes it with that Read-through: as the server places sessions, in the
     * newest of the Book's Read-throughs that covers its day, and the deleted
     * one only when it was deleted after the session started. A session with
     * seq, its place in the journal, goes among those the events before it
     * had made and not deleted, since the server takes them in that order and
     * leaves a session where it first put it. Read-throughs made here are
     * newer than those the feed brought, which the server numbers in the
     * order it made them, and are in the order they were made.
     */
    fun deletes(readThroughs: List<ReadThrough>, book: Long, startedAt: Double, day: String, seq: Long? = null): Boolean {
        fun there(rt: ReadThrough): Boolean = if (seq == null) {
            rt.deletedAt == null || startedAt < rt.deletedAt
        } else {
            (rt.madeSeq == null || rt.madeSeq < seq) && (rt.deletedSeq == null || rt.deletedSeq > seq)
        }
        val newest = readThroughs
            .filter { it.bookId == book && there(it) && it.covers(day) }
            .maxWithOrNull(compareBy<ReadThrough>({ it.id < 0 }, { if (it.id < 0) it.madeAt ?: 0.0 else it.id.toDouble() }))
        return newest?.deletedAt != null
    }
}
