package com.shishobooks.shisho.core

/**
 * The user's reading record for some Books and Lists: as the feed last sent
 * it, or with the changes the server hasn't confirmed laid over it. Screens
 * read the second, so a change made offline shows at once and a change the
 * server refuses falls away (ADR 0024).
 */
class ReadingRecord {
    data class UserBook(
        /** Quarter stars, 1 to 20, or null when unrated. */
        val rating: Long? = null,
        val reference: Boolean = false,
        val pageFlow: String? = null,
    )

    data class ReadThrough(
        val id: Long,
        val bookId: Long? = null,
        val beginDay: String? = null,
        val endDay: String? = null,
        /**
         * When a change not yet confirmed began or ended it, for one made or
         * ended here: the server can date the Read-through in another time
         * zone than the phone's ([PendingDelete.Waiting]).
         */
        val beganAt: Double? = null,
        val endedAt: Double? = null,
        /**
         * The seq of the event that made it, for one made here: the server
         * puts a session sent before then in an older Read-through
         * ([PendingDelete.deletes]).
         */
        val madeSeq: Long? = null,
        val outcome: String,
        val paused: Boolean = false,
        val lastReadAt: Double? = null,
        val bookTitle: String? = null,
        val bookAuthors: String? = null,
        /** A change the server hasn't confirmed made or changed it. */
        val pending: Boolean = false,
        /**
         * A change the server hasn't confirmed ended it, so Reading Stats
         * counts it before the next sync does.
         */
        val endedHere: Boolean = false,
    )

    data class ListBook(val bookId: Long, val sortOrder: Long? = null, val addedAt: Double)

    data class List(
        val id: Long,
        /** The id this installation made it under, for one it made. */
        val localId: String? = null,
        val name: String,
        val description: String? = null,
        val isOrdered: Boolean,
        val defaultSort: String,
        val ownerId: Long,
        val ownerName: String,
        val permission: String,
        val shares: String,
        /** In the List's order. */
        val books: kotlin.collections.List<ListBook>,
        val pending: Boolean = false,
    )

    val userBooks = LinkedHashMap<Long, UserBook>()

    /** The Books on To Read, in order. */
    val toRead = mutableListOf<Long>()
    val readThroughs = LinkedHashMap<Long, ReadThrough>()
    val lists = LinkedHashMap<Long, List>()

    internal fun userBook(book: Long, change: (UserBook) -> UserBook) {
        userBooks[book] = change(userBooks[book] ?: UserBook())
    }
}

/** What a File is, for working out what a place in it starts or finishes. */
data class LayerFile(val bookId: Long, val supplement: Boolean, val pageCount: Long? = null, val duration: Double? = null)

/** Names a List by the server's id or this installation's local id. */
sealed interface ListRef {
    data class Id(val id: Long) : ListRef
    data class Local(val localId: String) : ListRef
}

/** One change not yet confirmed, in the order the user made it. */
data class LayerEvent(
    /**
     * The journal's order, which also names what an event makes, such as a
     * Read-through started offline.
     */
    val seq: Long,
    val at: Double,
    val change: Change,
    /** The server took it in, and it waits for the feed to bring the record it changed. */
    val accepted: Boolean = false,
) {
    sealed interface Change {
        data class Start(val book: Long, val day: String) : Change
        data class Finish(val book: Long, val day: String) : Change
        data class Abandon(val book: Long, val day: String) : Change
        data class Pause(val book: Long) : Change
        data class Resume(val book: Long) : Change

        /** A Read-through by id, or the one underway in book. */
        data class DeleteReadThrough(val id: Long?, val book: Long?) : Change
        data class ReferenceMark(val book: Long) : Change
        data class ReferenceRemove(val book: Long) : Change
        data class Rating(val book: Long, val units: Long?) : Change
        data class ToReadAdd(val book: Long) : Change
        data class ToReadRemove(val book: Long) : Change
        data class ToReadMove(val book: Long, val after: Long?) : Change
        data class ListCreate(val localId: String, val name: String, val description: String?, val ordered: Boolean) : Change
        data class ListRename(val list: ListRef, val name: String) : Change
        data class ListDelete(val list: ListRef) : Change
        data class ListAdd(val list: ListRef, val book: Long) : Change
        data class ListRemove(val list: ListRef, val book: Long) : Change
        data class ListMove(val list: ListRef, val book: Long, val after: Long?) : Change

        /**
         * A place in a File, which may start, resume, or finish its Book as
         * the server's position update does.
         */
        data class Position(
            val file: Long,
            val seconds: Double?,
            val page: Long?,
            val percentage: Double,
            val atEnd: Boolean,
            val listened: Double,
            val day: String,
            val sinceDay: String?,
            val since: Double?,
        ) : Change

        /** Reading time in a File, which marks the Read-through underway as holding reading not yet sent. */
        data class Session(val file: Long) : Change
    }
}

/**
 * Lays changes not yet confirmed over the reading record, by the rules the
 * server applies them with: the web's status menu, Rating, To Read, and
 * Lists, and the position update's automatic starts and finishes ("Starting
 * and Finishing Automatically" in the docs, ADR 0028).
 */
object ReadingLayer {
    /** Seconds of listening in one sitting that start a Book. */
    const val AUDIO_START_SECONDS = 5.0

    /** How close to an audiobook's end counts as its end. */
    const val AUDIO_END_SECONDS = 60.0

    /**
     * The id a Read-through or List made by the event seq gets until the
     * feed brings the server's: negative, so it never meets one.
     */
    fun localId(seq: Long): Long = -seq

    /**
     * The id a Read-through started by reading gets until the feed brings
     * the server's. A place's events replace each other while reading, so
     * it's the Book's and the pass's rather than an event's, and stays put
     * save to save.
     */
    fun readingStartId(book: Long, pass: Int): Long = -1_000_000_000L - book * 100 - minOf(pass, 99)

    fun apply(events: List<LayerEvent>, record: ReadingRecord, files: Map<Long, LayerFile>) {
        for (event in events) apply(event, record, files)
    }

    fun apply(event: LayerEvent, record: ReadingRecord, files: Map<Long, LayerFile>) {
        when (val change = event.change) {
            is LayerEvent.Change.Start -> {
                if (underway(change.book, record) != null) return
                start(change.book, change.day, event.at, localId(event.seq), event.seq, record)
                record.userBook(change.book) { it.copy(reference = false) }
            }
            is LayerEvent.Change.Finish -> end(change.book, "finished", change.day, event.at, event.seq, event.accepted, record)
            is LayerEvent.Change.Abandon -> end(change.book, "abandoned", change.day, event.at, event.seq, event.accepted, record)
            is LayerEvent.Change.Pause -> setPaused(change.book, true, record)
            is LayerEvent.Change.Resume -> setPaused(change.book, false, record)
            is LayerEvent.Change.DeleteReadThrough -> {
                if (change.id != null) {
                    record.readThroughs.remove(change.id)
                } else if (change.book != null) {
                    underway(change.book, record)?.let { record.readThroughs.remove(it.id) }
                }
            }
            is LayerEvent.Change.ReferenceMark -> {
                underway(change.book, record)?.let { record.readThroughs.remove(it.id) }
                record.toRead.removeAll { it == change.book }
                record.userBook(change.book) { it.copy(reference = true) }
            }
            is LayerEvent.Change.ReferenceRemove -> record.userBook(change.book) { it.copy(reference = false) }
            is LayerEvent.Change.Rating -> record.userBook(change.book) { it.copy(rating = change.units) }
            is LayerEvent.Change.ToReadAdd -> {
                if (underway(change.book, record) != null || change.book in record.toRead) return
                record.toRead += change.book
                record.userBook(change.book) { it.copy(reference = false) }
            }
            is LayerEvent.Change.ToReadRemove -> record.toRead.removeAll { it == change.book }
            is LayerEvent.Change.ToReadMove -> move(change.book, change.after, record.toRead)
            is LayerEvent.Change.ListCreate -> {
                if (record.lists.values.any { it.localId == change.localId }) return
                val id = localId(event.seq)
                record.lists[id] = ReadingRecord.List(
                    id = id, localId = change.localId, name = change.name, description = change.description, isOrdered = change.ordered,
                    defaultSort = if (change.ordered) "manual" else "added_at_desc", ownerId = 0, ownerName = "", permission = "owner",
                    shares = "[]", books = emptyList(), pending = true,
                )
            }
            is LayerEvent.Change.ListRename -> {
                val id = listId(change.list, record) ?: return
                record.lists[id] = record.lists.getValue(id).copy(name = change.name, pending = true)
            }
            is LayerEvent.Change.ListDelete -> {
                val id = listId(change.list, record) ?: return
                record.lists.remove(id)
            }
            is LayerEvent.Change.ListAdd -> {
                val id = listId(change.list, record) ?: return
                val list = record.lists.getValue(id)
                if (list.books.any { it.bookId == change.book }) return
                val last = list.books.mapNotNull { it.sortOrder }.maxOrNull() ?: 0
                var books = list.books + ReadingRecord.ListBook(change.book, if (list.isOrdered) last + 1 else null, event.at)
                // Unordered Lists show the newest first.
                if (!list.isOrdered) books = books.sortedByDescending { it.addedAt }
                record.lists[id] = list.copy(books = books, pending = true)
            }
            is LayerEvent.Change.ListRemove -> {
                val id = listId(change.list, record) ?: return
                val list = record.lists.getValue(id)
                record.lists[id] = list.copy(books = list.books.filter { it.bookId != change.book }, pending = true)
            }
            is LayerEvent.Change.ListMove -> {
                val id = listId(change.list, record) ?: return
                val list = record.lists.getValue(id)
                if (!list.isOrdered) return
                val order = list.books.map { it.bookId }.toMutableList()
                move(change.book, change.after, order)
                val byBook = list.books.associateBy { it.bookId }
                val books = order.mapIndexedNotNull { index, book ->
                    byBook[book]?.let { ReadingRecord.ListBook(book, (index + 1).toLong(), it.addedAt) }
                }
                record.lists[id] = list.copy(books = books, pending = true)
            }
            is LayerEvent.Change.Position -> {
                val file = files[change.file]?.takeIf { !it.supplement } ?: return
                position(file, change, event.at, event.seq, record)
            }
            is LayerEvent.Change.Session -> {
                val file = files[change.file] ?: return
                val rt = underway(file.bookId, record) ?: return
                record.readThroughs[rt.id] = rt.copy(pending = true)
            }
        }
    }

    // Read-throughs

    fun underway(book: Long, record: ReadingRecord): ReadingRecord.ReadThrough? =
        record.readThroughs.values.firstOrNull { it.bookId == book && it.outcome == "underway" }

    private fun start(book: Long, day: String, at: Double, id: Long, seq: Long, record: ReadingRecord) {
        record.readThroughs[id] = ReadingRecord.ReadThrough(
            id = id, bookId = book, beginDay = day, beganAt = at, madeSeq = seq, outcome = "underway", pending = true,
        )
        record.toRead.removeAll { it == book }
    }

    /**
     * Ends the Read-through underway, or for a finish with nothing underway,
     * records one with no begin day, as Mark as read does. One underway since
     * a later day or moment, as reading starts one dated by the server's day,
     * stays: this ended an earlier pass, which gets one with no begin day too,
     * as the server's LateEnd records it.
     */
    private fun end(book: Long, outcome: String, day: String, at: Double, seq: Long, accepted: Boolean, record: ReadingRecord) {
        val current = underway(book, record)
        val rt = current?.takeUnless { (it.beginDay != null && day < it.beginDay) || (it.beganAt != null && it.beganAt > at) }
        if (rt != null) {
            record.readThroughs[rt.id] = rt.copy(
                outcome = outcome, endDay = day, endedAt = at, paused = false, pending = true, endedHere = true,
            )
        } else if (current != null || outcome == "finished") {
            // Taken in, and the feed already brought it, while its page still
            // lays the change over: once is enough.
            if (accepted && record.readThroughs.values.any { it.id > 0 && it.bookId == book && it.outcome == outcome && it.endDay == day }) {
                return
            }
            val id = localId(seq)
            record.readThroughs[id] = ReadingRecord.ReadThrough(
                id = id, bookId = book, endDay = day, endedAt = at, madeSeq = seq, outcome = outcome, pending = true, endedHere = true,
            )
        } else {
            return
        }
        record.toRead.removeAll { it == book }
        record.userBook(book) { it.copy(reference = false) }
    }

    private fun setPaused(book: Long, paused: Boolean, record: ReadingRecord) {
        val rt = underway(book, record) ?: return
        if (rt.paused == paused) return
        record.readThroughs[rt.id] = rt.copy(paused = paused, pending = true)
    }

    /**
     * What a place in a File does to its Book, as the server's position
     * update does: real progress starts a Book never read or on To Read, and
     * resumes a paused one; reaching the end finishes it. A Reference Book
     * never starts or finishes.
     */
    private fun position(file: LayerFile, place: LayerEvent.Change.Position, at: Double, seq: Long, record: ReadingRecord) {
        val book = file.bookId
        if (record.userBooks[book]?.reference == true) return
        var current = underway(book, record)
        val atEnd = place.atEnd || reachesEnd(file, place.seconds, place.page)
        val realProgress = when {
            place.seconds != null -> (current?.let { !it.paused } ?: false) || place.listened >= AUDIO_START_SECONDS
            place.page != null -> place.page > 0
            else -> place.percentage > 0
        }
        if (!atEnd && !realProgress) return
        if (current == null) {
            val readBefore = record.readThroughs.values.any { it.bookId == book }
            if (readBefore && book !in record.toRead) return
            val passes = record.readThroughs.keys.count { it <= readingStartId(book, 0) && it > readingStartId(book, 99) - 1 }
            start(book, place.sinceDay ?: place.day, place.since ?: at, readingStartId(book, passes), seq, record)
            current = underway(book, record)
        } else if (current.paused && !atEnd) {
            record.readThroughs[current.id] = current.copy(paused = false, pending = true)
        }
        if (atEnd && current != null) {
            // A place from before the read underway began ends nothing.
            val begin = current.beginDay
            if (begin != null && place.day < begin) return
            val began = current.beganAt
            if (began != null && at < began) return
            end(book, "finished", place.day, at, seq, false, record)
        }
    }

    /**
     * Whether a place is at the end of the File by its own length: the last
     * page, or an audiobook's last minute, as the server's locatorAtEnd judges
     * it. A length the catalog doesn't have leaves it to the source, as does
     * audio no longer than that minute, and a page is judged by the page count
     * alone.
     */
    fun reachesEnd(file: LayerFile, seconds: Double?, page: Long?): Boolean {
        val count = file.pageCount
        if (page != null) return count != null && count > 0 && page >= count - 1
        val duration = file.duration
        if (seconds != null && duration != null && duration > AUDIO_END_SECONDS) return seconds >= duration - AUDIO_END_SECONDS
        return false
    }

    // Order

    /**
     * Moves id to just after after, or to the top with null. An id whose
     * neighbor is gone stays where it is, as the server leaves it.
     */
    fun move(id: Long, after: Long?, order: MutableList<Long>) {
        val from = order.indexOf(id).takeIf { it >= 0 } ?: return
        val rest = order.toMutableList()
        rest.removeAt(from)
        var to = 0
        if (after != null) {
            val index = rest.indexOf(after).takeIf { it >= 0 } ?: return
            to = index + 1
        }
        rest.add(to, id)
        order.clear()
        order += rest
    }

    /**
     * A drag of the Book at from to to in order, as the journal records it:
     * the Book, and the one it now follows, or null for the top. Null when
     * nothing moved.
     */
    fun move(order: List<Long>, from: Int, to: Int): Move? {
        if (from !in order.indices || from == to) return null
        val rest = order.toMutableList()
        val id = rest.removeAt(from)
        val target = to.coerceIn(0, rest.size)
        rest.add(target, id)
        return Move(id, if (target == 0) null else rest[target - 1])
    }

    data class Move(val book: Long, val after: Long?)

    fun listId(ref: ListRef, record: ReadingRecord): Long? = when (ref) {
        is ListRef.Id -> ref.id.takeIf { it in record.lists }
        is ListRef.Local -> record.lists.values.firstOrNull { it.localId == ref.localId }?.id
    }
}
