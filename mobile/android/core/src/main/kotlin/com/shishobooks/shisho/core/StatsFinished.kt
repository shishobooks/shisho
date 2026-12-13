package com.shishobooks.shisho.core

import kotlin.math.roundToLong
import kotlinx.serialization.Serializable
import java.util.Locale

/**
 * A row of a Reading Stats breakdown, whose finished Books the Finished page
 * lists, as the web's Finished section filters them. Kind isn't one: the
 * server works a Read-through's kind out from its Sessions, which the device
 * doesn't keep. Serializable, since the page's route carries it.
 */
@Serializable
sealed interface StatsFinishedFilter {
    @Serializable
    data class Genre(val name: String) : StatsFinishedFilter

    @Serializable
    data class Tag(val name: String) : StatsFinishedFilter

    @Serializable
    data class Author(val name: String) : StatsFinishedFilter

    /** A Rating in stars, as the breakdown counts it. */
    @Serializable
    data class Rating(val stars: Double) : StatsFinishedFilter
}

/**
 * The finished Read-throughs that ended in year, or at any time for null,
 * whose Book matches filter, the latest finish first, as the server's
 * StatsFinished lists them. Names match ignoring case, as the breakdowns
 * group them across Libraries; an author is any of the Book's people,
 * whatever their role; a Rating is the Book's current one. An Unlinked
 * Read-through has no Book to match, so it's left out.
 */
fun statsFinished(db: Db, year: Int?, filter: StatsFinishedFilter): List<HistoryEntry> {
    val sql = StringBuilder(
        """
        SELECT rt.id, rt.outcome, rt.paused, rt.begin_day, rt.end_day, rt.book_title, rt.book_authors, rt.pending,
            b.id AS present
        FROM read_throughs rt LEFT JOIN books b ON b.id = rt.book_id
        WHERE rt.outcome = 'finished' AND rt.book_id IS NOT NULL
        """.trimIndent(),
    )
    val arguments = mutableListOf<Any?>()
    if (year != null) {
        sql.append(" AND rt.end_day >= ? AND rt.end_day <= ?")
        arguments += "%04d-01-01".format(Locale.ROOT, year)
        arguments += "%04d-12-31".format(Locale.ROOT, year)
    }
    when (filter) {
        is StatsFinishedFilter.Genre -> {
            sql.append(" AND EXISTS (SELECT 1 FROM book_genres g WHERE g.book_id = rt.book_id AND g.name = ? COLLATE NOCASE)")
            arguments += filter.name
        }
        is StatsFinishedFilter.Tag -> {
            sql.append(" AND EXISTS (SELECT 1 FROM book_tags t WHERE t.book_id = rt.book_id AND t.name = ? COLLATE NOCASE)")
            arguments += filter.name
        }
        is StatsFinishedFilter.Author -> {
            sql.append(" AND EXISTS (SELECT 1 FROM book_authors a WHERE a.book_id = rt.book_id AND a.name = ? COLLATE NOCASE)")
            arguments += filter.name
        }
        is StatsFinishedFilter.Rating -> {
            sql.append(" AND EXISTS (SELECT 1 FROM user_books ub WHERE ub.book_id = rt.book_id AND ub.rating = ?)")
            arguments += (filter.stars * 4).roundToLong()
        }
    }
    sql.append(" ORDER BY rt.end_day IS NULL, rt.end_day DESC, rt.begin_day IS NULL, rt.begin_day DESC, rt.id DESC")
    return historyEntries(db, sql.toString(), *arguments.toTypedArray())
}

/**
 * How many Books the Finished page lists, as the breakdown row counts them,
 * each once, and its finishes when some Book was finished more than once
 * (null otherwise), which the page words as "2 books · 3 finishes".
 */
data class StatsFinishedCount(val books: Int, val finishes: Int?) {
    companion object {
        fun of(entries: List<HistoryEntry>): StatsFinishedCount {
            // A Book that isn't on the device counts by its Read-through.
            val books = entries.map { entry -> entry.book?.let { "book-${it.id}" } ?: "read-through-${entry.id}" }.toSet().size
            return StatsFinishedCount(books, entries.size.takeIf { it > books })
        }
    }
}
