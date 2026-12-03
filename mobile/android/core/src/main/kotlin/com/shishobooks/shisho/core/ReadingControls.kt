package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalEventType

/** What the Book page's reading controls show, read from the device. */
data class ReadingControlsState(
    /** The server's name for the Reading Status, or null for none. */
    val status: String? = null,
    /** Quarter stars, 1 to 20, or null when unrated. */
    val rating: Int? = null,
    val underway: UnderwayReadThrough? = null,
    val readBefore: Boolean = false,
    /** The Book's place on To Read, from 1, or null when it isn't on it. */
    val toReadPlace: Int? = null,
    /** A change to the Book's status the server hasn't confirmed. */
    val pending: Boolean = false,
) {
    companion object {
        fun fetch(db: Db, bookId: Long): ReadingControlsState {
            val standing = standing(db, bookId)
            return ReadingControlsState(
                status = standing.status, rating = standing.rating, underway = underwayReadThrough(db, bookId),
                readBefore = readBefore(db, bookId), toReadPlace = toReadPlace(db, bookId), pending = pendingStatus(db, bookId),
            )
        }

        /**
         * The Book's status has a change the server hasn't confirmed: a
         * Read-through not confirmed, or a change to its status not sent or not
         * back in the feed yet. The second covers Mark as Reference and Mark as
         * not started, which delete the Read-through the first would find.
         */
        fun pendingStatus(db: Db, bookId: Long): Boolean {
            val types = statusTypes.joinToString(",") { "'${it.raw}'" }
            return db.first(
                """
                SELECT EXISTS (SELECT 1 FROM read_throughs WHERE book_id = ? AND pending)
                    OR EXISTS (SELECT 1 FROM journal WHERE book_id = ? AND type IN ($types))
                    OR EXISTS (SELECT 1 FROM journal_applied WHERE book_id = ? AND type IN ($types))
                """,
                bookId, bookId, bookId,
            ) { it.long(0) != 0L } ?: false
        }

        /** The changes that set a Book's Reading Status, To Read's among them. */
        private val statusTypes = listOf(
            JournalEventType.ReadThroughStart, JournalEventType.ReadThroughFinish, JournalEventType.ReadThroughAbandon,
            JournalEventType.ReadThroughPause, JournalEventType.ReadThroughResume, JournalEventType.ReadThroughDelete,
            JournalEventType.ReferenceMark, JournalEventType.ReferenceRemove, JournalEventType.ToReadAdd, JournalEventType.ToReadRemove,
        )
    }
}

/**
 * The transitions a Reading Status offers, as the web's status menu does
 * (`readingTransitions`): starting is "Read again" once the Book was read.
 */
object ReadingTransitions {
    enum class Transition { Start, Pause, Resume, Finish, Abandon }

    fun available(status: String?): List<Transition> = when (status) {
        "currently_reading" -> listOf(Transition.Pause, Transition.Finish, Transition.Abandon)
        "paused" -> listOf(Transition.Resume, Transition.Finish, Transition.Abandon)
        else -> listOf(Transition.Start, Transition.Finish)
    }

    /** A Book being read can't go on To Read: starting takes it off. */
    fun canQueue(status: String?): Boolean = status != "currently_reading" && status != "paused"

    /**
     * Whether Start is "Read again" rather than "Start reading": the Book was
     * read or not finished, or is a Reference Book read before.
     */
    fun startsAgain(status: String?, readBefore: Boolean): Boolean =
        status == "read" || status == "did_not_finish" || (status == "reference" && readBefore)

    fun change(transition: Transition, book: Long): ReadingChange = when (transition) {
        Transition.Start -> ReadingChange.Start(book)
        Transition.Pause -> ReadingChange.Pause(book)
        Transition.Resume -> ReadingChange.Resume(book)
        Transition.Finish -> ReadingChange.Finish(book)
        Transition.Abandon -> ReadingChange.Abandon(book)
    }
}

/** The rules of the Rating sheet's stars, in quarter-star units, 1 to 20, and 0 for none. */
object RatingRules {
    /**
     * The quarter star at fraction of the way across the stars: never none,
     * so a drag back past the first star doesn't unrate by accident.
     */
    fun units(fraction: Double): Int = Math.ceil(fraction.coerceIn(0.0, 1.0) * 20).toInt().coerceIn(1, 20)

    /** value moved by a quarter star at a time: below a quarter is none, and five stars is the most. */
    fun step(value: Int, by: Int): Int {
        val next = value + by
        return if (next < 1) 0 else minOf(20, next)
    }

    /** How much of the star at index, from 0, a Rating of units fills, from 0 to 1: to the quarter, as the web draws it. */
    fun fill(units: Int, index: Int): Double = (units / 4.0 - index).coerceIn(0.0, 1.0)

    /** The Rating the sheet's value saves: none for 0. */
    fun saved(value: Int): Int? = value.takeIf { it > 0 }

    /**
     * Whether Done changes the Rating: compared with the Rating as the sheet
     * opened, so a sync meanwhile isn't overwritten by what wasn't touched.
     */
    fun changed(value: Int, opened: Int?): Boolean = saved(value) != opened
}
