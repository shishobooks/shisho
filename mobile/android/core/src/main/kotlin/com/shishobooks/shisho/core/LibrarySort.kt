package com.shishobooks.shisho.core

/**
 * The order of a Library's Books from the user's saved sort for it, made of
 * the same expressions the server sorts with (`pkg/sortspec/sql.go`), so a
 * Library reads the same on the web and on the device. Change them together,
 * with the iOS app's (`LibrarySort.swift`).
 *
 * Levels on the reader's own reading data read the device's copy of it.
 * Fields this version doesn't know are skipped. With no level left, it's the
 * web app's default: newest first.
 */
object LibrarySort {
    /** The fields the sort sheet offers, in the web's order. */
    val fields = listOf(
        "title", "author", "series", "date_added", "date_released",
        "page_count", "word_count", "duration", "reading_status", "rating", "date_finished", "last_read",
    )

    /** As many levels as `pkg/sortspec` takes. */
    const val MAX_LEVELS = 10

    /** The order of a Library with no sort saved on the web. */
    val builtInDefault = listOf(SortLevel("date_added", descending = true))

    /**
     * An ORDER BY for `books b` in the device's copy, ending with the Book's
     * id so ties always come out the same.
     */
    fun orderBy(spec: String): String {
        val levels = parse(spec).flatMap { clauses(it.field, if (it.descending) "DESC" else "ASC") }
        val clauses = levels.ifEmpty { clauses("date_added", "DESC") }
        return (clauses + "b.id ASC").joinToString(", ")
    }

    private fun parse(spec: String): List<SortLevel> = spec.split(",").mapNotNull { level ->
        val parts = level.split(":")
        when {
            parts.size != 2 -> null
            parts[1] == "asc" -> SortLevel(parts[0], descending = false)
            parts[1] == "desc" -> SortLevel(parts[0], descending = true)
            else -> null
        }
    }

    private fun clauses(field: String, direction: String): List<String> = when (field) {
        "title" -> nullsLast("b.sort_title COLLATE ${UintCollation.NAME}", direction)
        "author" -> nullsLast("(SELECT sort_name FROM book_authors WHERE book_id = b.id ORDER BY position LIMIT 1)", direction)
        // The first Series: its name, then single numbers before ranges,
        // then the number, then a range's end.
        "series" -> nullsLast(firstSeries("sort_name"), direction) +
            nullsLast(firstSeries("(number_end IS NOT NULL)"), "ASC") +
            nullsLast(firstSeries("number"), "ASC") +
            nullsLast(firstSeries("COALESCE(number_end, number)"), "ASC")
        "date_added" -> nullsLast("b.created_at", direction)
        "date_released" -> nullsLast(newestFile("release_date"), direction)
        "page_count" -> nullsLast(newestFile("page_count"), direction)
        "word_count" -> nullsLast(newestFile("word_count"), direction)
        "duration" -> nullsLast(newestFile("duration_seconds"), direction)
        // The rank is never NULL.
        "reading_status" -> listOf("${statusRank("b.id")} $direction")
        "rating" -> nullsLast("(SELECT rating FROM user_books WHERE book_id = b.id)", direction)
        "date_finished" -> nullsLast("(SELECT MAX(end_day) FROM read_throughs WHERE book_id = b.id AND outcome = 'finished')", direction)
        // When the Read-through underway was last read, which the server
        // works out as its `LastReadExpr` does, since the device can't tell a
        // place a link opened from reading.
        "last_read" -> nullsLast("(SELECT MAX(last_read_at) FROM read_throughs WHERE book_id = b.id AND outcome = 'underway')", direction)
        else -> emptyList()
    }

    private fun firstSeries(value: String) = "(SELECT $value FROM book_series WHERE book_id = b.id ORDER BY position LIMIT 1)"

    /**
     * The Reading Status of the Book in bookColumn ranked for sorting, as
     * `reading.StatusRankExpr` ranks it: Currently Reading 1 through
     * Reference 6, and none 7.
     */
    fun statusRank(bookColumn: String): String = """
        (CASE ${statusExpression(bookColumn)} WHEN 'currently_reading' THEN 1 WHEN 'paused' THEN 2 WHEN 'to_read' THEN 3
            WHEN 'read' THEN 4 WHEN 'did_not_finish' THEN 5 WHEN 'reference' THEN 6 ELSE 7 END)
    """

    /** Missing values last in either direction. */
    private fun nullsLast(expression: String, direction: String) = listOf("$expression IS NULL", "$expression $direction")

    /**
     * The Book's newest File's value, or else the newest File's that has
     * one: newer editions are likelier to have the metadata.
     */
    private fun newestFile(column: String): String = """
        COALESCE(
            (SELECT $column FROM book_files WHERE book_id = b.id ORDER BY id DESC LIMIT 1),
            (SELECT $column FROM book_files WHERE book_id = b.id AND $column IS NOT NULL ORDER BY id DESC LIMIT 1))
    """

    /**
     * A newly added level puts the best rated and most recently finished or
     * read first, as on the web.
     */
    fun initiallyDescending(field: String): Boolean = field in setOf("rating", "date_finished", "last_read")

    /**
     * The levels of a spec in the sort parameter form, leaving out any it
     * can't use and any field already named.
     */
    fun levels(spec: String): List<SortLevel> = parse(spec).filter { it.field in fields }.distinctBy { it.field }.take(MAX_LEVELS)

    fun spec(levels: List<SortLevel>): String = levels.joinToString(",") { "${it.field}:${if (it.descending) "desc" else "asc"}" }
}

/** One field of a sort and its direction, as the web's sort sheet has them. */
data class SortLevel(val field: String, val descending: Boolean)

/**
 * The Library's sort as the web gallery works it out: the sort picked on this
 * device wins, then the one saved on the web, then newest first.
 */
data class GallerySort(
    /** The sort saved on the web, in the sort parameter form. */
    val saved: String,
    /** The sort picked on this device, or null for the saved one. */
    val device: String?,
) {
    val defaultLevels: List<SortLevel> get() = LibrarySort.levels(saved).ifEmpty { LibrarySort.builtInDefault }

    val levels: List<SortLevel> get() = device?.let(LibrarySort::levels).orEmpty().ifEmpty { defaultLevels }

    /** Whether the order differs from the saved one, as the web's dot says. */
    val isDirty: Boolean get() = levels != defaultLevels

    /**
     * What to keep as this device's pick for levels: null when they're the
     * saved sort, or empty, which goes back to it, as the web's URL does.
     */
    fun deviceSpec(levels: List<SortLevel>): String? =
        if (levels.isEmpty() || levels == defaultLevels) null else LibrarySort.spec(levels)
}
