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
import kotlinx.serialization.KSerializer
import java.time.Instant
import java.time.ZoneId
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

/** The phone's own day at at, as the journal's events carry it: YYYY-MM-DD. */
fun day(at: Double, zone: ZoneId = ZoneId.systemDefault()): String =
    Instant.ofEpochMilli(Math.round(at * 1000)).atZone(zone).toLocalDate().toString()

// Recording

/** Records change in the journal and shows it at once. A List it makes returns its id here. */
suspend fun CatalogStore.record(change: ReadingChange, at: Double = nowSeconds(), zone: ZoneId = ZoneId.systemDefault()): Long? =
    write { db -> record(db, change, at, zone) }

internal fun record(db: Db, change: ReadingChange, at: Double, zone: ZoneId = ZoneId.systemDefault()): Long? {
    val day = day(at, zone)
    fun <T> encode(serializer: KSerializer<T>, value: T) = journalJson.encodeToString(serializer, value)
    fun book(id: Long) = encode(JournalBookPayload.serializer(), JournalBookPayload(bookId = id, day = day))
    var bookId: Long? = null
    var fileId: Long? = null
    val type: JournalEventType
    val payload: String
    when (change) {
        is ReadingChange.Start -> { type = JournalEventType.ReadThroughStart; payload = book(change.book); bookId = change.book }
        is ReadingChange.Finish -> { type = JournalEventType.ReadThroughFinish; payload = book(change.book); bookId = change.book }
        is ReadingChange.Abandon -> { type = JournalEventType.ReadThroughAbandon; payload = book(change.book); bookId = change.book }
        is ReadingChange.Pause -> { type = JournalEventType.ReadThroughPause; payload = book(change.book); bookId = change.book }
        is ReadingChange.Resume -> { type = JournalEventType.ReadThroughResume; payload = book(change.book); bookId = change.book }
        is ReadingChange.NotStarted -> {
            bookId = change.book
            type = JournalEventType.ReadThroughDelete
            // One started here and not sent yet goes with its start.
            val underway = db.first("SELECT id FROM read_throughs WHERE book_id = ? AND outcome = 'underway'", change.book) { it.long(0) }
            payload = if (underway != null && underway > 0) {
                encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = underway, day = day))
            } else {
                encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(bookId = change.book, day = day))
            }
        }
        is ReadingChange.DeleteReadThrough -> {
            val id = change.id
            bookId = db.first("SELECT book_id FROM read_throughs WHERE id = ?", id) { it.longOrNull(0) }
            type = JournalEventType.ReadThroughDelete
            if (id > 0) {
                payload = encode(JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = id, day = day))
            } else {
                // Made here and not confirmed. One a status choice made that
                // hasn't been sent goes with it, as if never chosen, and so do
                // the later choices about it not sent either.
                if (bookId == null) return null
                val makers = setOf(JournalEventType.ReadThroughStart.raw, JournalEventType.ReadThroughFinish.raw)
                val maker = db.first("SELECT type FROM journal WHERE seq = ? AND held_for IS NULL AND sent_at IS NULL", -id) { it.string(0) }
                if (maker != null && maker in makers) {
                    // Up to the next pass, which a later start begins.
                    val next = db.first(
                        "SELECT MIN(seq) FROM journal WHERE seq > ? AND book_id = ? AND type = ?",
                        -id, bookId, JournalEventType.ReadThroughStart.raw,
                    ) { it.longOrNull(0) } ?: Long.MAX_VALUE
                    val later = listOf(
                        JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon,
                        JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume,
                    ).joinToString(",") { "'${it.raw}'" }
                    db.execute(
                        "DELETE FROM journal WHERE seq >= ? AND seq < ? AND book_id = ? AND type IN ($later) AND held_for IS NULL AND sent_at IS NULL",
                        -id, next, bookId,
                    )
                    rebuildLayer(db)
                    return null
                }
                // Otherwise the server has, or may have, what made it, or
                // reading made it, whose places can't be dropped.
                deleteOnceKnown(db, id, bookId, at, day)
                return null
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
        is ReadingChange.AddToRead -> { type = JournalEventType.ToReadAdd; payload = book(change.book); bookId = change.book }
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
        }
    }
    val seq = append(db, type, at, payload, fileId, coalesceKey = null, bookId = bookId)
    return if (change is ReadingChange.CreateList) ReadingLayer.localId(seq) else null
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
 * Rebuilds what screens read from the synced copy and the changes not yet
 * confirmed: everything, or only books' Read-throughs and records, as a
 * place or session saved while reading needs. Only rows that differ are
 * written, so screens observing them redraw only when the record really
 * changed.
 */
internal fun rebuildLayer(db: Db, books: Set<Long>? = null) {
    val record = syncedRecord(db, books)
    val events = layerEvents(db, books)
    ReadingLayer.apply(events, record, layerFiles(db, events))
    write(db, record, books)
}

private fun syncedRecord(db: Db, books: Set<Long>?): ReadingRecord {
    val record = ReadingRecord()
    val only = books?.let { " WHERE book_id IN (${idList(it)})" } ?: ""
    db.query("SELECT book_id, rating, to_read_position, reference, page_flow FROM synced_user_books$only") {
        record.userBooks[it.long("book_id")] = ReadingRecord.UserBook(it.longOrNull("rating"), it.boolean("reference"), it.stringOrNull("page_flow"))
    }
    record.toRead += db.longs(
        "SELECT book_id FROM synced_user_books${if (only.isEmpty()) " WHERE" else "$only AND"} to_read_position IS NOT NULL ORDER BY to_read_position, book_id",
    )
    db.query(
        """
        SELECT id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title, book_authors, 0 AS pending, 0 AS ended_here
        FROM synced_read_throughs$only
        """,
    ) { readThrough(it).let { rt -> record.readThroughs[rt.id] = rt } }
    if (books != null) return record
    val listBooks = listBooks(db, "synced_list_books")
    db.query(
        """
        SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, 0 AS pending
        FROM synced_lists ORDER BY id
        """,
    ) { list(it, listBooks).let { list -> record.lists[list.id] = list } }
    return record
}

private fun listBooks(db: Db, table: String): Map<Long, List<ReadingRecord.ListBook>> =
    db.query("SELECT list_id, book_id, sort_order, added_at FROM $table ORDER BY list_id, position") {
        it.long("list_id") to ReadingRecord.ListBook(it.long("book_id"), it.longOrNull("sort_order"), it.double("added_at"))
    }.groupBy({ it.first }, { it.second })

private fun readThrough(row: Row) = ReadingRecord.ReadThrough(
    id = row.long("id"), bookId = row.longOrNull("book_id"), beginDay = row.stringOrNull("begin_day"), endDay = row.stringOrNull("end_day"),
    outcome = row.string("outcome"), paused = row.boolean("paused"), lastReadAt = row.doubleOrNull("last_read_at"),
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
internal fun layerEvents(db: Db, books: Set<Long>? = null): List<LayerEvent> {
    val types = layerTypes.joinToString(",") { "'$it'" }
    val book = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"
    val only = books?.let { " AND $book IN (${idList(it)})" } ?: ""
    return db.query(
        """
        SELECT seq, type, at, payload, 1 AS accepted FROM journal_applied WHERE type IN ($types)$only
        UNION ALL
        SELECT seq, type, at, payload, 0 AS accepted FROM journal WHERE type IN ($types)$only
        ORDER BY seq
        """,
    ) { row ->
        layerEvent(row.long("seq"), row.string("type"), row.double("at"), row.string("payload"))?.copy(accepted = row.boolean("accepted"))
    }.filterNotNull()
}

internal fun layerEvent(seq: Long, type: String, at: Double, payload: String): LayerEvent? {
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
    fun JournalBookPayload.eventDay() = day.ifEmpty { day(at) }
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
                listened = p.listenedSeconds ?: 0.0, day = day(at), sinceDay = timestamp(p.listeningSince)?.let { day(it) },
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
 * Writes record over what screens read, changing only rows that differ.
 * With books, only those Books' records are written, and a Book on To Read
 * keeps its place there.
 */
private fun write(db: Db, record: ReadingRecord, books: Set<Long>?) {
    val only = books?.let { " WHERE book_id IN (${idList(it)})" } ?: ""

    // The user's record of each Book.
    val places = mutableMapOf<Long, Long>()
    if (books == null) {
        record.toRead.forEachIndexed { index, id -> places[id] = (index + 1).toLong() }
    } else {
        val current = db.query("SELECT book_id, to_read_position FROM user_books$only") {
            it.longOrNull("to_read_position")?.let { place -> it.long("book_id") to place }
        }.filterNotNull().toMap()
        var next = (db.first("SELECT MAX(to_read_position) FROM user_books") { it.longOrNull(0) } ?: 0) + 1
        for (id in record.toRead) {
            places[id] = current[id] ?: next++
        }
    }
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
        SELECT id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title, book_authors, pending, ended_here
        FROM read_throughs$only
        """,
    ) { readThrough(it) }.associateBy { it.id }
    for (id in haveReadThroughs.keys - record.readThroughs.keys) db.execute("DELETE FROM read_throughs WHERE id = ?", id)
    for ((id, rt) in record.readThroughs) {
        if (haveReadThroughs[id] == rt) continue
        db.execute(
            """
            INSERT INTO read_throughs (id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title, book_authors, pending,
                ended_here, generation)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
            ON CONFLICT (id) DO UPDATE SET book_id = excluded.book_id, begin_day = excluded.begin_day, end_day = excluded.end_day,
                outcome = excluded.outcome, paused = excluded.paused, last_read_at = excluded.last_read_at,
                book_title = excluded.book_title, book_authors = excluded.book_authors, pending = excluded.pending,
                ended_here = excluded.ended_here
            """,
            id, rt.bookId, rt.beginDay, rt.endDay, rt.outcome, rt.paused, rt.lastReadAt, rt.bookTitle, rt.bookAuthors, rt.pending, rt.endedHere,
        )
    }

    // Lists, only when everything is rebuilt.
    if (books != null) return
    val haveBooks = listBooks(db, "list_books")
    val haveLists = db.query(
        "SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending FROM lists",
    ) { list(it, haveBooks) }.associateBy { it.id }
    for (id in haveLists.keys - record.lists.keys) db.execute("DELETE FROM lists WHERE id = ?", id)
    for ((id, list) in record.lists) {
        val had = haveLists[id]
        if (had == list) continue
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
        if (had?.books != list.books) {
            db.execute("DELETE FROM list_books WHERE list_id = ?", id)
            list.books.forEachIndexed { position, book ->
                db.execute(
                    "INSERT INTO list_books (list_id, position, book_id, sort_order, added_at) VALUES (?, ?, ?, ?, ?)",
                    id, position, book.bookId, book.sortOrder, book.addedAt,
                )
            }
        }
    }
}

// Confirming

/**
 * Keeps a reading change the server took in until the feed brings the
 * record back, and a Reading Session until Reading Stats count it.
 */
internal fun keepAccepted(db: Db, row: JournalRow, now: Double = nowSeconds()) {
    if (row.type in layerTypes) {
        db.execute(
            """
            INSERT OR REPLACE INTO journal_applied (seq, event_id, type, at, payload, file_id, book_id, accepted_at)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?)
            """,
            row.seq, row.eventId, row.type, row.at, row.payload, row.fileId, row.bookId, now,
        )
    }
    if (row.type == JournalEventType.ReadingSession.raw) {
        db.execute("INSERT OR REPLACE INTO unstated_sessions (event_id, payload, accepted_at) VALUES (?, ?, ?)", row.eventId, row.payload, now)
    }
    val book = row.bookId
    val pending = db.first("SELECT EXISTS (SELECT 1 FROM pending_read_through_deletes)") { it.long(0) != 0L } ?: false
    if (!pending) return
    if (book != null && readThroughTypes.any { it.raw == row.type }) {
        db.execute(
            "UPDATE pending_read_through_deletes SET taken_in = 1 WHERE book_id = ? AND seq > ? AND read_through_id IS NULL",
            book, row.seq,
        )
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
 * the synced copy now. It returns whether a Read-through delete got the id it
 * waited for, so it and the changes behind it can go.
 */
suspend fun CatalogStore.feedCaughtUp(since: Double): Boolean = write { db ->
    db.execute("DELETE FROM journal_applied WHERE accepted_at < ?", since)
    val named = settlePendingDeletes(db)
    rebuildLayer(db)
    named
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
 * lost to the pass still underway there, and a place after it doesn't carry
 * that pass on.
 */
internal fun deleteOnceKnown(db: Db, id: Long, book: Long, at: Double, day: String) {
    val (beginDay, endDay) = db.first("SELECT begin_day, end_day FROM read_throughs WHERE id = ?", id) {
        it.stringOrNull("begin_day") to it.stringOrNull("end_day")
    } ?: return
    val known = db.longs("SELECT id FROM synced_read_throughs WHERE book_id = ? ORDER BY id", book)
    val names = readThroughTypes.joinToString(",") { "'${it.raw}'" }
    val takenIn = db.first(
        """
        SELECT EXISTS (SELECT 1 FROM journal_applied
            WHERE COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id)) = ? AND type IN ($names))
        """,
        book,
    ) { it.long(0) != 0L } ?: false
    // What made it goes as it is: a later place or snapshot of the same
    // sitting doesn't replace it from behind the delete.
    db.execute("UPDATE journal SET coalesce_key = NULL WHERE book_id = ? AND coalesce_key IS NOT NULL", book)
    val payload = journalJson.encodeToString(
        JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = id, day = day),
    )
    val seq = append(db, JournalEventType.ReadThroughDelete, at, payload, fileId = null, coalesceKey = null, bookId = book)
    db.execute(
        """
        INSERT INTO pending_read_through_deletes (seq, event_id, book_id, begin_day, end_day, known_ids, taken_in, deleted_at)
        SELECT seq, event_id, ?, ?, ?, ?, ?, ? FROM journal WHERE seq = ?
        """,
        book, beginDay, endDay, known.joinToString(",", "[", "]"), takenIn, at, seq,
    )
}

/**
 * Gives each Read-through delete waiting for its id the id of the one its
 * making events made, once nothing of the Book's before it waits to be sent
 * or for the feed, and the feed has caught up, so every Read-through it could
 * be is in the synced copy. A delete whose events the server took none of,
 * or whose Read-through the feed never brought, as in a Book marked Reference
 * elsewhere first, goes, as does one that can't tell which it is
 * ([PendingDelete.match]), leaving what the feed brought for the user. It
 * returns whether any got its id.
 */
internal fun settlePendingDeletes(db: Db): Boolean {
    val names = readThroughTypes.joinToString(",") { "'${it.raw}'" }
    val bookOf = "COALESCE(book_id, (SELECT f.book_id FROM book_files f WHERE f.id = file_id))"
    var named = false
    val pending = db.query(
        "SELECT seq, book_id, begin_day, end_day, known_ids, taken_in FROM pending_read_through_deletes WHERE read_through_id IS NULL ORDER BY seq",
    ) { row ->
        PendingRow(
            row.long("seq"), row.long("book_id"), row.stringOrNull("begin_day"), row.stringOrNull("end_day"), row.string("known_ids"),
            row.boolean("taken_in"),
        )
    }
    for (row in pending) {
        val waiting = db.first(
            """
            SELECT EXISTS (SELECT 1 FROM journal WHERE book_id = ? AND seq < ? AND type IN ($names) AND held_for IS NULL)
                OR EXISTS (SELECT 1 FROM journal_applied WHERE $bookOf = ? AND seq < ? AND type IN ($names))
            """,
            row.book, row.seq, row.book, row.seq,
        ) { it.long(0) != 0L } ?: false
        if (waiting) continue
        val known = row.knownIds.removeSurrounding("[", "]").split(",").mapNotNull { it.trim().toLongOrNull() }.toSet()
        val claimed = db.longs("SELECT read_through_id FROM pending_read_through_deletes WHERE read_through_id IS NOT NULL").toSet()
        val candidates = db.query("SELECT id, begin_day, end_day FROM synced_read_throughs WHERE book_id = ? ORDER BY id", row.book) {
            PendingDelete.Candidate(it.long("id"), it.stringOrNull("begin_day"), it.stringOrNull("end_day"))
        }.filter { it.id !in known && it.id !in claimed }
        val match = if (row.takenIn) PendingDelete.match(candidates, row.beginDay, row.endDay) else null
        if (match != null) {
            val day = db.first("SELECT payload FROM journal WHERE seq = ?", row.seq) { it.string(0) }?.let {
                runCatching { journalJson.decodeFromString(JournalReadThroughDeletePayload.serializer(), it).day }.getOrNull()
            } ?: ""
            val payload = journalJson.encodeToString(
                JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = match, day = day),
            )
            db.execute("UPDATE journal SET payload = ? WHERE seq = ?", payload, row.seq)
            db.execute("UPDATE pending_read_through_deletes SET read_through_id = ? WHERE seq = ?", match, row.seq)
            named = true
        } else {
            db.execute("DELETE FROM journal WHERE seq = ?", row.seq)
            db.execute("DELETE FROM pending_read_through_deletes WHERE seq = ?", row.seq)
        }
    }
    return named
}

private data class PendingRow(
    val seq: Long, val book: Long, val beginDay: String?, val endDay: String?, val knownIds: String, val takenIn: Boolean,
)

/** Which Read-through a delete waiting for its id deletes. */
object PendingDelete {
    data class Candidate(val id: Long, val beginDay: String?, val endDay: String?)

    /**
     * Of the Read-throughs of the Book the feed brought since the delete, the
     * one its making events made: the only one, or else the only one that
     * began and ended on the days the deleted one did, as when the user read
     * the Book again after it, or another device made one meanwhile. Null
     * when there's none, or when more than one could be it, since deleting
     * the wrong one loses another pass; the user can delete the right one by
     * its id then.
     */
    fun match(candidates: List<Candidate>, beginDay: String?, endDay: String?): Long? {
        if (candidates.size == 1) return candidates[0].id
        val same = candidates.filter { it.beginDay == beginDay && it.endDay == endDay }
        return same.singleOrNull()?.id
    }

    /** A Read-through deleted before the feed brought it, whose sessions the server deletes with it. */
    data class Pass(val bookId: Long, val beginDay: String?, val endDay: String?, val deletedAt: Double) {
        /**
         * Whether a session of book that started at startedAt, on the
         * device's day, is the pass's, as the server places sessions: in a
         * Read-through from the day it began to the day it ended, and before
         * it was deleted. One with no begin day takes none.
         */
        fun holds(book: Long, startedAt: Double, day: String): Boolean {
            if (book != bookId || beginDay == null || startedAt >= deletedAt || day < beginDay) return false
            return endDay == null || day <= endDay
        }
    }
}
