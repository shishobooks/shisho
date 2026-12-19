package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDay
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeParseException

/**
 * The web's Reading Stats calendar helpers (`app/utils/readingCalendar.ts`),
 * ported so a Book takes the same color and the same lane in the app as on
 * the web. Days are YYYY-MM-DD strings, as the server sends them.
 */
object CalendarLayout {
    // Book colors

    /**
     * The colors a Book's bars take, in the web's order: twelve bright ones
     * that differ in lightness as well as hue. The light ones carry dark text
     * ([textOn]).
     */
    val bookColors = listOf(
        "#1f6fb2", // blue
        "#c2570c", // orange
        "#23822b", // green
        "#c22b2b", // red
        "#7445b0", // purple
        "#facc15", // yellow
        "#b8337f", // pink
        "#566570", // slate
        "#84cc16", // lime
        "#11808f", // teal
        "#3445a6", // indigo
        "#38bdf8", // sky
    )

    const val DARK_TEXT = "#1a1a1a"
    private val takesDarkText = setOf("#facc15", "#84cc16", "#38bdf8")

    /** The text color that reads on a Book's color: "white", or near-black on the light ones. */
    fun textOn(background: String): String = if (background in takesDarkText) DARK_TEXT else "white"

    /** FNV-1a over the key's UTF-16 code units, as the web's `charCodeAt` loop with `Math.imul`. */
    fun colorIndex(key: String): Int {
        var hash = 0x811C9DC5.toInt()
        for (unit in key) {
            hash = hash xor unit.code
            hash *= 0x01000193
        }
        return (hash.toUInt() % bookColors.size.toUInt()).toInt()
    }

    /** A Book's own color, from its calendar key. */
    fun bookColor(key: String): String = bookColors[colorIndex(key)]

    /** JavaScript's default sort order: by UTF-16 code units, which Kotlin's own string order is. */
    fun jsLess(a: String, b: String): Boolean = a < b

    /**
     * Colors for the Books shown together, by key: each keeps its own, except
     * that when two share one, all but the first by key take the next free
     * color. The result doesn't depend on the order of keys.
     */
    fun assignBookColors(keys: Collection<String>): Map<String, String> {
        val taken = mutableMapOf<Int, String>()
        val displaced = mutableListOf<String>()
        for (key in keys.toSet().sorted()) {
            val index = colorIndex(key)
            if (index in taken) displaced += key else taken[index] = key
        }
        val colors = taken.entries.associate { (index, key) -> key to bookColors[index] }.toMutableMap()
        for (key in displaced) {
            var index = colorIndex(key)
            var step = 0
            while (step < bookColors.size && index in taken) {
                index = (index + 1) % bookColors.size
                step++
            }
            taken[index] = key
            colors[key] = bookColors[index]
        }
        return colors
    }

    // Days and weeks

    /** The date of day, or null for something that isn't a real day, such as June 31. */
    fun date(day: String): LocalDate? = try {
        LocalDate.parse(day).takeIf { it.toString() == day }
    } catch (_: DateTimeParseException) {
        null
    }

    /** The calendar day by days after day. */
    fun shiftDay(day: String, by: Int): String = date(day)?.plusDays(by.toLong())?.toString() ?: day

    /** The year and month of a day. */
    fun yearMonth(day: String): YearMonth {
        val parts = day.split("-").mapNotNull { it.toIntOrNull() }
        return YearMonth(parts.firstOrNull() ?: 1970, parts.getOrNull(1) ?: 1)
    }

    private fun weeksBetween(first: LocalDate, last: LocalDate): List<List<String?>> {
        val weeks = mutableListOf<List<String?>>()
        // Sunday first: Java numbers Monday 1 to Sunday 7.
        var cursor = first.minusDays((first.dayOfWeek.value % 7).toLong())
        while (!cursor.isAfter(last)) {
            weeks += (0 until 7).map {
                val day = cursor
                cursor = cursor.plusDays(1)
                if (!day.isBefore(first) && !day.isAfter(last)) day.toString() else null
            }
        }
        return weeks
    }

    /** The weeks of a month, 1 to 12, Sunday first, with null for days outside it. */
    fun monthWeeks(year: Int, month: Int): List<List<String?>> {
        val first = try {
            LocalDate.of(year, month, 1)
        } catch (_: java.time.DateTimeException) {
            return emptyList()
        }
        return weeksBetween(first, first.plusMonths(1).minusDays(1))
    }

    /** The weeks from from to to, Sunday first, as the heatmap's columns. */
    fun heatmapWeeks(from: String, to: String): List<List<String?>> {
        val first = date(from) ?: return emptyList()
        val last = date(to) ?: return emptyList()
        return weeksBetween(first, last)
    }

    // A week's bars

    /** One bar, or a lone finish marker, in a week of the calendar. */
    data class WeekItem(
        val key: String,
        /** The first and last columns it covers, 0 (Sunday) to 6. */
        val start: Int,
        val end: Int,
        val lane: Int,
        /** The run of reading carries on from the week before, or into the next. */
        val continuesBefore: Boolean,
        val continuesAfter: Boolean,
        /** Columns where a Read-through of the Book finished. */
        val finishes: List<Int>,
        /** A finish with no reading that day, which shows only its marker. */
        val markerOnly: Boolean,
    )

    data class WeekLayout(val items: List<WeekItem>, val hidden: List<Int>)

    private fun readOn(days: Map<String, StatsCalendarDay>, day: String?, key: String): Boolean =
        day != null && days[day]?.books?.any { it.key == key && it.seconds > 0 } == true

    /**
     * Lays out a week of the calendar: a bar for each run of consecutive days
     * a Book was read, and a marker for a finish on a day it wasn't, each in
     * the lowest lane free across its days. Items past maxLanes are left out
     * and counted under each day they'd cover, in hidden; an item with a
     * finish is placed first.
     */
    fun layoutWeek(week: List<String?>, days: Map<String, StatsCalendarDay>, maxLanes: Int = Int.MAX_VALUE): WeekLayout {
        val keys = mutableListOf<String>()
        for (day in week) {
            if (day == null) continue
            for (book in days[day]?.books.orEmpty()) if (book.key !in keys) keys += book.key
        }

        val items = mutableListOf<WeekItem>()
        for (key in keys) {
            fun entry(col: Int) = week[col]?.let { day -> days[day]?.books?.firstOrNull { it.key == key } }
            var col = 0
            while (col < 7) {
                val book = entry(col)
                if (book == null) {
                    col++
                    continue
                }
                if (book.seconds == 0L) {
                    // Only a finish: a marker on its own.
                    if (book.finished) items += WeekItem(key, col, col, 0, false, false, listOf(col), markerOnly = true)
                    col++
                    continue
                }
                val start = col
                while (col + 1 < 7 && (entry(col + 1)?.seconds ?: 0) > 0) col++
                val end = col
                items += WeekItem(
                    key = key, start = start, end = end, lane = 0,
                    continuesBefore = start == 0 && week[0] != null && readOn(days, week[0]?.let { shiftDay(it, -1) }, key),
                    continuesAfter = end == 6 && week[6] != null && readOn(days, week[6]?.let { shiftDay(it, 1) }, key),
                    finishes = (start..end).filter { entry(it)?.finished == true }, markerOnly = false,
                )
                col++
            }
        }

        // Finishes first, so a marker is never what spills past the last lane;
        // then earliest, then longest, so long runs settle in the top lanes.
        items.sortWith(compareBy<WeekItem>({ it.finishes.isEmpty() }, { it.start }, { -it.end }, { it.key }))
        val lanes = mutableListOf<BooleanArray>()
        val placed = mutableListOf<WeekItem>()
        val hidden = IntArray(7)
        for (item in items) {
            val cols = item.start..item.end
            var lane = lanes.indexOfFirst { taken -> cols.all { !taken[it] } }
            if (lane == -1) {
                lanes += BooleanArray(7)
                lane = lanes.size - 1
            }
            for (c in cols) lanes[lane][c] = true
            if (lane < maxLanes) placed += item.copy(lane = lane) else for (c in cols) hidden[c]++
        }
        placed.sortWith(compareBy({ it.start }, { it.lane }))
        return WeekLayout(placed, hidden.toList())
    }

    // The heatmap

    /**
     * Sorts a day's time into one of five shades: 0 for none, 4 for the most,
     * and 1 to 3 by the quartiles of the days with any.
     */
    fun heatLevels(values: List<Long>): (Long) -> Int {
        val sorted = values.filter { it > 0 }.sorted()
        fun at(q: Double): Long = if (sorted.isEmpty()) 0 else sorted[maxOf(0, Math.ceil(q * sorted.size).toInt() - 1)]
        val q1 = at(0.25)
        val q2 = at(0.5)
        val q3 = at(0.75)
        val maximum = sorted.lastOrNull() ?: 0
        return { value ->
            when {
                value <= 0 -> 0
                value >= maximum -> 4
                value <= q1 -> 1
                value <= q2 -> 2
                value <= q3 -> 3
                else -> 4
            }
        }
    }

    /**
     * The heatmap's day at (x, y), measured from the grid's top left corner
     * with squares stride apart, or null past the grid or on a blank square.
     */
    fun heatmapDay(x: Float, y: Float, weeks: List<List<String?>>, stride: Float): String? {
        if (stride <= 0 || x < 0 || y < 0) return null
        val col = (x / stride).toInt()
        val row = (y / stride).toInt()
        if (col >= weeks.size || row >= 7) return null
        return weeks[col][row]
    }

    /** A rectangle, for placing a tooltip. */
    data class Box(val left: Float, val top: Float, val width: Float, val height: Float) {
        val right get() = left + width
        val bottom get() = top + height
        val centerX get() = left + width / 2
    }

    /**
     * Where a tooltip of width by height goes for the square at anchor: above
     * it, centered, when there's room, else beside it on the side with more
     * room, so the finger on the square doesn't cover it. It stays inside
     * bounds either way. Returns its top left corner.
     */
    fun tooltipOrigin(width: Float, height: Float, anchor: Box, bounds: Box, gap: Float): Pair<Float, Float> {
        fun clamp(value: Float, low: Float, high: Float) = minOf(maxOf(value, low), maxOf(high, low))
        if (anchor.top - gap - height >= bounds.top) {
            return clamp(anchor.centerX - width / 2, bounds.left, bounds.right - width) to anchor.top - gap - height
        }
        val roomAfter = bounds.right - anchor.right
        val roomBefore = anchor.left - bounds.left
        val x = if (roomAfter >= roomBefore) anchor.right + gap else anchor.left - gap - width
        return clamp(x, bounds.left, bounds.right - width) to clamp(anchor.top, bounds.top, bounds.bottom - height)
    }

    // A day's timeline

    const val MINUTES_IN_DAY = 24.0 * 60

    /** A Session placed on the day's timeline, in minutes from midnight. */
    data class TimelineSession(val session: StatsDaySession, val from: Double, val to: Double)

    /** One Book's line on a day's timeline, and its time that day. */
    data class DayLane(val book: StatsBookRef, val seconds: Long, val sessions: List<TimelineSession>)

    /** The instant day begins in zone, its local midnight, in seconds since 1970. */
    fun startOfDay(day: String, zone: ZoneId): Double? = date(day)?.atStartOfDay(zone)?.toEpochSecond()?.toDouble()

    /**
     * An instant's place on day's 24-hour strip in zone, in minutes: the time
     * since local midnight, scaled so a 23- or 25-hour day still fills the
     * strip, and held to the day's edges.
     */
    fun minutesInto(instant: Double, day: String, zone: ZoneId): Double {
        val start = startOfDay(day, zone) ?: return 0.0
        val next = startOfDay(shiftDay(day, 1), zone) ?: return 0.0
        val dayMinutes = (next - start) / 60
        val minutes = (instant - start) / 60
        return minutes.coerceIn(0.0, dayMinutes) * (MINUTES_IN_DAY / dayMinutes)
    }

    /** An RFC 3339 time as seconds since 1970. */
    fun instant(value: String): Double? = timestamp(value)

    /**
     * A day's Sessions as a line per Book, in the order each was first read,
     * each Session placed in minutes from local midnight in zone and cut at
     * the day's edges.
     */
    fun dayLanes(sessions: List<StatsDaySession>, day: String, zone: ZoneId): List<DayLane> {
        val sorted = sessions.sortedBy { instant(it.startedAt) ?: Double.NEGATIVE_INFINITY }
        val lanes = mutableListOf<DayLane>()
        val index = mutableMapOf<String, Int>()
        for (session in sorted) {
            val i = index.getOrPut(session.book.key) {
                lanes += DayLane(session.book, 0, emptyList())
                lanes.size - 1
            }
            val lane = lanes[i]
            lanes[i] = lane.copy(
                seconds = lane.seconds + session.seconds,
                sessions = lane.sessions + TimelineSession(
                    session, instant(session.startedAt)?.let { minutesInto(it, day, zone) } ?: 0.0,
                    instant(session.endedAt)?.let { minutesInto(it, day, zone) } ?: 0.0,
                ),
            )
        }
        return lanes
    }

    /**
     * Whether a Session knows only its day (ADR 0039), so its start and end
     * are placeholders. Every Audible Session does, which also covers a day
     * an app from before day_only saved without the field.
     */
    fun knowsOnlyItsDay(session: StatsDaySession): Boolean = session.dayOnly || session.source == ReadingSource.Audible

    /**
     * The lanes the day's strip draws: each Book's Sessions with a time of
     * day. A Session that knows only its day has no place on it, and a lane
     * left with none is dropped.
     */
    fun timedLanes(lanes: List<DayLane>): List<DayLane> =
        lanes.map { lane -> lane.copy(sessions = lane.sessions.filterNot { knowsOnlyItsDay(it.session) }) }.filter { it.sessions.isNotEmpty() }

    /**
     * A Session's line in the day's list, its parts joined with " · ": its
     * times, then rest. A Session that knows only its day leaves its times
     * out, as its start and end are placeholders and the day's heading
     * already says its day.
     */
    fun sessionLine(session: StatsDaySession, times: String, rest: List<String>): String =
        (if (knowsOnlyItsDay(session)) rest else listOf(times) + rest).joinToString(" · ")
}

/** A calendar month, 1 to 12. */
data class YearMonth(val year: Int, val month: Int) : Comparable<YearMonth> {
    val index: Int get() = year * 12 + month - 1

    override fun compareTo(other: YearMonth): Int = index.compareTo(other.index)

    companion object {
        fun of(index: Int): YearMonth {
            val year = Math.floorDiv(index, 12)
            return YearMonth(year, index - year * 12 + 1)
        }
    }
}
