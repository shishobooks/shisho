package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.StatsRatingCount

/** How Reading Stats lays out its range picker, charts, and breakdowns, as iOS's does. */
object StatsLayout {
    /** Rows a breakdown shows before its Show all. */
    const val BREAKDOWN_ROWS = 5

    /**
     * The range picker's years, newest first, as the web's lists them: each
     * with reading, this year, and the one showing, which a copy fetched
     * before it was picked may not name. All time follows them.
     */
    fun years(years: List<Long>, current: Int, shown: Int?): List<Int> =
        (years.map(Long::toInt) + current + listOfNotNull(shown)).distinct().sortedDescending()

    /** The rows whose label holds needle, ignoring case and the spaces around it, or every row for none. */
    fun <T> matching(rows: List<T>, needle: String, label: (T) -> String): List<T> {
        val trimmed = needle.trim()
        return if (trimmed.isEmpty()) rows else rows.filter { label(it).contains(trimmed, ignoreCase = true) }
    }

    /** Whether a breakdown has more rows than it shows, so it offers them all. */
    fun showsAll(rows: Int): Boolean = rows > BREAKDOWN_ROWS

    /** All rows use the same layout, including matches outside the scroll window. */
    fun stackFigures(
        rows: Sequence<Pair<String, String>>,
        width: Int,
        gap: Int,
        trailing: Int,
        measure: (String, String) -> Int,
    ): Boolean = rows.any { (label, value) ->
        label.any { it == '\n' || it == '\r' } || measure(label, value) > width - gap - trailing
    }

    /** The Ratings breakdown, the highest first. */
    fun ratings(ratings: List<StatsRatingCount>): List<StatsRatingCount> = ratings.sortedByDescending { it.rating }

    /** Whether the axis names period index: all twelve months, or every few years when years crowd it. */
    fun labelsPeriod(index: Int, count: Int): Boolean = count <= 12 || index % maxOf(1, count / 6) == 0

    /** The period under x, across a plot width wide of count periods, the nearest one past either end. */
    fun periodAt(x: Float, width: Float, count: Int): Int? {
        if (count <= 0 || width <= 0f) return null
        return (x / (width / count)).toInt().coerceIn(0, count - 1)
    }

    /** Whether a held period's tooltip goes after its column, on the side with more room, as the web's. */
    fun tooltipAfter(index: Int, count: Int): Boolean = index * 2 < count

    /**
     * Where a tooltip width wide starts, gap from period index's column in a
     * plot of count columns, kept inside a chart chartWidth wide.
     */
    fun tooltipX(index: Int, count: Int, plotStart: Float, plotWidth: Float, width: Float, chartWidth: Float, gap: Float): Float {
        val band = plotWidth / maxOf(1, count)
        val start = plotStart + band * index
        val x = if (tooltipAfter(index, count)) start + band + gap else start - gap - width
        return x.coerceIn(0f, maxOf(0f, chartWidth - width))
    }

    /**
     * The period a TalkBack action moves to, by periods on from the one
     * shown (by back from the end when none is), staying at either end.
     */
    fun step(selected: Int?, by: Int, count: Int): Int? {
        if (count <= 0) return null
        val from = selected ?: if (by > 0) -1 else count
        return (from + by).coerceIn(0, count - 1)
    }

    /** Whether the Words read tile shortens its count ("29K"), so the exact count shows under it. */
    fun wordsShortened(count: Long): Boolean = count >= 1000
}
