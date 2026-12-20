package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.StatsDay

/**
 * What Reading Stats' Calendar offers and opens: the heatmap's years and
 * figures, the months the calendar reaches, and where picking a day takes
 * it, as the iOS app's ReadingCalendarView decides them. Days are
 * YYYY-MM-DD strings, as the server sends them.
 */
object CalendarRules {
    // The heatmap's years

    /**
     * Every year from today's back to the first with any reading, the
     * earliest of firstDays (a heatmap's own, and the earliest one the server
     * sent before), then picked when it isn't among them.
     */
    fun years(today: String, firstDays: List<String?>, picked: Int?): List<Int> {
        val thisYear = CalendarLayout.yearMonth(today).year
        val firstYear = firstDays.filterNotNull().minOrNull()?.let { CalendarLayout.yearMonth(it).year } ?: thisYear
        val years = (thisYear downTo minOf(firstYear, thisYear)).toMutableList()
        if (picked != null && picked !in years) years += picked
        return years
    }

    // The months

    /** The months the calendar reaches, first to last. */
    data class Months(val first: YearMonth, val last: YearMonth) {
        fun clamp(month: YearMonth): YearMonth = minOf(maxOf(month, first), last)
    }

    /**
     * Back to the first month with any reading, and at least as far as the
     * heatmap shows (from), so every square it shows opens its day, up to
     * today's.
     */
    fun months(today: String, from: String, firstDay: String?): Months {
        val last = CalendarLayout.yearMonth(today)
        var first = minOf(last, CalendarLayout.yearMonth(from))
        if (firstDay != null) first = minOf(first, CalendarLayout.yearMonth(firstDay))
        return Months(first, last)
    }

    /** The month by months from current, or null for the last, which follows this one. */
    fun move(current: YearMonth, by: Int, last: YearMonth): YearMonth? = YearMonth.of(current.index + by).takeIf { it != last }

    // Picking a day

    /**
     * Where opening a day takes the calendar: its month, or null for today's,
     * which follows this one; and, for a day the heatmap (from to to)
     * doesn't show, the heatmap's year to bring up, or null to keep it.
     */
    data class Pick(val month: YearMonth?, val heatmapYear: Int?)

    fun pick(day: String, today: String, from: String, to: String): Pick {
        val target = CalendarLayout.yearMonth(day)
        return Pick(
            month = target.takeIf { it != CalendarLayout.yearMonth(today) },
            heatmapYear = target.year.takeIf { day < from || day > to },
        )
    }

    // The heatmap's figures

    /** Each day's time, reading and listening together. */
    fun byDay(days: List<StatsDay>): Map<String, Long> {
        val totals = mutableMapOf<String, Long>()
        for (day in days) totals[day.day] = (totals[day.day] ?: 0) + day.readingSeconds + day.listeningSeconds
        return totals
    }

    /** A day's reading and listening, apart. */
    data class DayTime(val reading: Long, val listening: Long) {
        val total: Long get() = reading + listening
    }

    fun dayTime(days: List<StatsDay>, day: String): DayTime {
        val on = days.filter { it.day == day }
        return DayTime(on.sumOf { it.readingSeconds }, on.sumOf { it.listeningSeconds })
    }

    /** The day with the most time, the earliest of any tied, or null with none. */
    fun busiest(byDay: Map<String, Long>): Pair<String, Long>? =
        byDay.entries.maxWithOrNull(compareBy<Map.Entry<String, Long>> { it.value }.thenByDescending { it.key })?.toPair()

    /**
     * The heatmap's month labels, by week column: each on the week its month
     * starts in, at least gap weeks after the one before, and none in the
     * last week, where it would run past the grid.
     */
    fun monthLabels(weeks: List<List<String?>>, gap: Int = 3): List<Pair<Int, YearMonth>> {
        val labels = mutableListOf<Pair<Int, YearMonth>>()
        for ((index, week) in weeks.withIndex()) {
            val first = week.firstOrNull { it?.endsWith("-01") == true } ?: continue
            if (index == weeks.lastIndex) continue
            if (labels.isNotEmpty() && index - labels.last().first < gap) continue
            labels += index to CalendarLayout.yearMonth(first)
        }
        return labels
    }

    /**
     * The week the heatmap scrolls to as it opens: the selected day's when it
     * shows it, or the latest so far, so a phone opens on the latest weeks.
     */
    fun focusWeek(weeks: List<List<String?>>, today: String, from: String, to: String, selected: String?): Int? {
        val focus = start(today, from, to, selected)
        return weeks.indexOfFirst { focus in it }.takeIf { it >= 0 }
    }

    /**
     * Whether an empty copy waits, with the last one or a spinner showing,
     * for the fetch under way: one with reading shows while it's fetched
     * again, and an empty one shows empty once no fetch is under way.
     */
    fun waitsOnEmpty(empty: Boolean, waiting: Boolean): Boolean = empty && waiting

    /**
     * Whether a month never fetched shows empty: under a heatmap of this
     * device's own, which has nothing of the device's in it, once no fetch
     * is under way. Under the server's heatmap it waits for the server's.
     */
    fun showsEmptyMonth(deviceOnly: Boolean, waiting: Boolean): Boolean = deviceOnly && !waiting

    // Fetching

    /** What a copy's fetch runs again on: any change to it fetches the copy again. */
    data class FetchTrigger(val key: CalendarCacheKey, val online: Boolean, val syncing: Boolean, val daysOpened: Int)

    /** The fetch triggers of the copies the calendar shows: the heatmap, the month, and the day open, if any. */
    data class Fetches(val heatmap: FetchTrigger, val month: FetchTrigger, val day: FetchTrigger?)

    /**
     * When each copy is fetched again: when its key changes, when the server
     * can be reached again, after each sync, which may have sent reading, and
     * each time a day is opened, the one already open too. Opening a day
     * fetches the heatmap and month with it, so reading another device synced
     * since they were fetched shows on all three alike.
     */
    fun fetches(
        heatmap: CalendarCacheKey, month: CalendarCacheKey, day: CalendarCacheKey?, online: Boolean, syncing: Boolean, daysOpened: Int,
    ): Fetches = Fetches(
        FetchTrigger(heatmap, online, syncing, daysOpened),
        FetchTrigger(month, online, syncing, daysOpened),
        day?.let { FetchTrigger(it, online, syncing, daysOpened) },
    )

    /**
     * Whether a day's copy shows: one with reading always, and an empty one
     * never fetched only under a month of this device's own, as the month
     * shows it, once no fetch is under way.
     */
    fun showsDay(empty: Boolean, waiting: Boolean, monthDeviceOnly: Boolean): Boolean =
        !empty || (!waiting && monthDeviceOnly)

    /**
     * The day browsing the heatmap without a finger moves to, by days from
     * current: from the selected day, or the latest so far, at first, and
     * never past either end of the heatmap.
     */
    fun browse(current: String?, by: Int, today: String, from: String, to: String, selected: String?): String {
        if (current == null) return start(today, from, to, selected)
        val moved = CalendarLayout.shiftDay(current, by)
        return when {
            moved < from -> from
            moved > to -> to
            else -> moved
        }
    }

    private fun start(today: String, from: String, to: String, selected: String?): String =
        selected?.takeIf { it in from..to } ?: minOf(today, to)
}
