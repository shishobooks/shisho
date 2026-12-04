package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.models.ReadingKind
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDay
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDayBook
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDay
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/**
 * A sitting of this device's reading that a copy of the calendar doesn't
 * count all of (UnsyncedReading.uncounted), with its Book as the calendar
 * names it. Times are seconds since 1970.
 */
data class UnsyncedCalendarSession(
    val book: StatsBookRef,
    val listening: Boolean,
    val startedAt: Double,
    val endedAt: Double,
    /** Its time: the duration recorded, or the time between its ends. */
    val seconds: Double,
    /** The seconds of it the copy already counts, from its start. */
    val counted: Double = 0.0,
    val startPercentage: Double = 0.0,
    val endPercentage: Double = 0.0,
) {
    /** The time the copy doesn't count. */
    val uncountedSeconds: Double get() = maxOf(0.0, seconds - counted)

    /**
     * How far through the File the time the copy doesn't count begins, in
     * proportion, as uncountedStart places it in time, so its row in the day
     * doesn't overlap the copy's.
     */
    val uncountedStartPercentage: Double
        get() = if (seconds <= 0 || counted <= 0) startPercentage else startPercentage + (endPercentage - startPercentage) * minOf(counted / seconds, 1.0)

    /** Where the time the copy doesn't count begins: past the share of the sitting an earlier snapshot already brought. */
    val uncountedStart: Double get() = UnsyncedReading.uncountedStart(startedAt, endedAt, seconds, counted)
}

/** A Read-through finished on this device that the server hasn't confirmed. */
data class UnsyncedFinish(val book: StatsBookRef, val day: String)

/** One day of the calendar as shown, with which of its Sessions and finishes are this device's, not synced yet. */
data class CalendarDayDetail(
    val response: StatsDayResponse,
    /** Ids of the Sessions laid over the copy; they're negative, so they never meet a server's. */
    val pendingSessions: Set<Long> = emptySet(),
    /** Keys of the Books whose finish was laid over the copy. */
    val pendingFinished: Set<String> = emptySet(),
)

/**
 * A part of the calendar as shown: the copy last fetched with this device's
 * reading not synced yet laid over it, or, for a part never fetched, that
 * reading alone (deviceOnly).
 */
data class CalendarShown<T>(val value: T, val deviceOnly: Boolean)

/**
 * A heatmap never fetched with nothing of this device's to show, as on a phone
 * that never reached the server: the Calendar shows it empty once no fetch is
 * under way.
 */
val CalendarShown<StatsHeatmapResponse>.empty: Boolean get() = deviceOnly && value.days.isEmpty() && value.firstDay == null

/**
 * A day never fetched with nothing of this device's on it: the Calendar shows
 * it empty under a month of this device's own, as on a phone that never
 * reached the server, once no fetch is under way.
 */
@get:JvmName("dayEmpty")
val CalendarShown<CalendarDayDetail>.empty: Boolean
    get() = deviceOnly && value.response.sessions.isEmpty() && value.response.finished.isEmpty()

/**
 * Lays this device's reading the server hasn't counted over the copies of
 * Reading Stats' Calendar, as the Overview lays it over Reading Stats:
 * Session time on the days of zone it fell on, split at midnight as the
 * server splits it, and finishes on their days.
 */
object CalendarLayering {
    /** The days the uncounted time of session falls on in zone. */
    fun days(session: UnsyncedCalendarSession, zone: ZoneId): List<DayPart> {
        val added = session.uncountedSeconds
        if (added <= 0) return emptyList()
        return UnsyncedReading.splitByDay(session.uncountedStart, session.endedAt, added, zone)
    }

    /** The heatmap's days for year, or for the 12 months to today when null, as the server picks them. */
    fun window(year: Int?, today: String): Pair<String, String> {
        if (year != null) return "%04d-01-01".format(Locale.ROOT, year) to "%04d-12-31".format(Locale.ROOT, year)
        // A year back from tomorrow, and from March 1 when that would be
        // February 29 of a year without one, as Go's AddDate does.
        val parts = CalendarLayout.shiftDay(today, 1).split("-").mapNotNull { it.toIntOrNull() }
        if (parts.size != 3) return today to today
        val from = "%04d-%02d-%02d".format(Locale.ROOT, parts[0] - 1, parts[1], parts[2])
        return (if (CalendarLayout.date(from) == null) "%04d-03-01".format(Locale.ROOT, parts[0] - 1) else from) to today
    }

    // The heatmap

    /**
     * The heatmap for year (null for the last 12 months) with sessions laid
     * over copy, reading and listening apart. today is the day it is now in
     * zone: a copy fetched on an earlier day moves on to it, the last 12
     * months sliding with it. Without a copy, the heatmap holds sessions
     * alone, and is empty when there's nothing unsynced to show.
     */
    fun heatmap(
        copy: StatsHeatmapResponse?, year: Int?, today: String, sessions: List<UnsyncedCalendarSession>, finishes: List<UnsyncedFinish>,
        zone: ZoneId,
    ): StatsHeatmapResponse {
        val placed = sessions.map { days(it, zone) }
        var shown: StatsHeatmapResponse
        if (copy != null) {
            shown = copy
            if (today > copy.today) {
                shown = shown.copy(today = today)
                if (year == null) {
                    val (from, to) = window(null, today)
                    shown = shown.copy(from = from, to = to, days = shown.days.filter { it.day in from..to })
                }
            }
        } else {
            val (from, to) = window(year, today)
            shown = StatsHeatmapResponse(today = today, from = from, to = to, firstDay = null, days = emptyList())
        }

        val reading = mutableMapOf<String, Double>()
        val listening = mutableMapOf<String, Double>()
        var first = shown.firstDay
        for ((session, parts) in sessions.zip(placed)) {
            for (part in parts) {
                if (first == null || part.day < first) first = part.day
                if (part.day < shown.from || part.day > shown.to) continue
                val into = if (session.listening) listening else reading
                into[part.day] = (into[part.day] ?: 0.0) + part.seconds
            }
        }
        for (finish in finishes) if (first == null || finish.day < first) first = finish.day

        val byDay = shown.days.associateBy { it.day }.toMutableMap()
        for (day in reading.keys + listening.keys) {
            val addReading = Math.round(reading[day] ?: 0.0)
            val addListening = Math.round(listening[day] ?: 0.0)
            if (addReading + addListening <= 0) continue
            val row = byDay[day] ?: StatsDay(day = day)
            byDay[day] = row.copy(readingSeconds = row.readingSeconds + addReading, listeningSeconds = row.listeningSeconds + addListening)
        }
        return shown.copy(firstDay = first, days = byDay.values.sortedBy { it.day })
    }

    // The month

    /**
     * The month's calendar with sessions laid over copy: each Book's time on
     * each day it fell on, and finishes on their days, less the copy's
     * finishes deleted here. Without a copy, the month holds them alone, or
     * is null when none falls in it.
     */
    fun month(
        copy: StatsCalendarResponse?, year: Int, month: Int, sessions: List<UnsyncedCalendarSession>, finishes: List<UnsyncedFinish>,
        zone: ZoneId, deleted: List<UnsyncedFinish> = emptyList(),
    ): StatsCalendarResponse? {
        val prefix = "%04d-%02d-".format(Locale.ROOT, year, month)
        val added = linkedMapOf<String, LinkedHashMap<String, Double>>()
        val refs = mutableMapOf<String, StatsBookRef>()
        for (session in sessions) {
            for (part in days(session, zone)) {
                if (!part.day.startsWith(prefix)) continue
                val books = added.getOrPut(part.day) { linkedMapOf() }
                books[session.book.key] = (books[session.book.key] ?: 0.0) + part.seconds
                refs.putIfAbsent(session.book.key, session.book)
            }
        }
        val finished = finishes.filter { it.day.startsWith(prefix) }
        if (copy == null && added.isEmpty() && finished.isEmpty()) return null

        val shown = copy ?: StatsCalendarResponse(year = year.toLong(), month = month.toLong(), books = emptyList(), days = emptyList())
        for (ref in shown.books) refs[ref.key] = ref
        val byDay = shown.days.associateBy { it.day }.toMutableMap()
        val books = shown.books.toMutableList()
        // A finish deleted here leaves its day, and the Book goes from a day,
        // and the month, with nothing else on them.
        for (gone in deleted) {
            if (!gone.day.startsWith(prefix)) continue
            val row = byDay[gone.day] ?: continue
            val index = row.books.indexOfFirst { it.key == gone.book.key && it.finished }
            if (index < 0) continue
            val left = row.books.toMutableList()
            if (left[index].seconds <= 0) left.removeAt(index) else left[index] = left[index].copy(finished = false)
            if (left.isEmpty()) byDay.remove(gone.day) else byDay[gone.day] = row.copy(books = left)
            if (byDay.values.none { day -> day.books.any { it.key == gone.book.key } }) books.removeAll { it.key == gone.book.key }
        }
        val shownKeys = books.map { it.key }.toMutableSet()
        fun change(day: String, key: String, update: (StatsCalendarDayBook) -> StatsCalendarDayBook) {
            val row = byDay[day] ?: StatsCalendarDay(day = day)
            val index = row.books.indexOfFirst { it.key == key }
            byDay[day] = row.copy(
                books = if (index >= 0) {
                    row.books.toMutableList().also { it[index] = update(it[index]) }
                } else {
                    row.books + update(StatsCalendarDayBook(key = key))
                },
            )
            if (key !in shownKeys) {
                refs[key]?.let {
                    books += it
                    shownKeys += key
                }
            }
        }
        for ((day, dayBooks) in added) {
            for ((key, seconds) in dayBooks) {
                val rounded = Math.round(seconds)
                if (rounded <= 0) continue
                change(day, key) { it.copy(seconds = it.seconds + rounded) }
            }
        }
        for (finish in finished) {
            refs.putIfAbsent(finish.book.key, finish.book)
            change(finish.day, finish.book.key) { it.copy(finished = true) }
        }

        val order = Comparator<String> { a, b ->
            val at = refs[a]?.title.orEmpty().lowercase()
            val bt = refs[b]?.title.orEmpty().lowercase()
            if (at != bt) at.compareTo(bt) else a.compareTo(b)
        }
        return shown.copy(
            days = byDay.values.map { day -> day.copy(books = day.books.sortedWith(compareBy(order) { it.key })) }.sortedBy { it.day },
            books = books.sortedWith(compareBy(order) { it.key }),
        )
    }

    // The day

    /** An instant as the server writes a Session's ends, to the second. */
    private fun wholeSeconds(at: Double): String = DateTimeFormatter.ISO_INSTANT.format(Instant.ofEpochSecond(Math.floor(at).toLong()))

    /**
     * The day's detail with sessions laid over copy, each listed with its
     * time on the day as this device's (deviceId, deviceName), and finishes
     * the copy doesn't list, less the copy's finishes deleted here. A copy's
     * own time zone places them; zone does without one. Without a copy, the
     * day holds them alone, and is empty when nothing unsynced falls on it.
     */
    fun day(
        copy: StatsDayResponse?, day: String, sessions: List<UnsyncedCalendarSession>, finishes: List<UnsyncedFinish>, zone: ZoneId,
        deviceId: String, deviceName: String?, deleted: List<UnsyncedFinish> = emptyList(),
    ): CalendarDayDetail {
        val placeIn = zoneOrNull(copy?.timeZone) ?: zone
        var response = copy ?: StatsDayResponse(day = day, timeZone = placeIn.id)
        val gone = deleted.filter { it.day == day }.map { it.book.key }.toSet()
        if (gone.isNotEmpty()) response = response.copy(finished = response.finished.filter { it.key !in gone })
        val pendingSessions = mutableSetOf<Long>()
        val pendingFinished = mutableSetOf<String>()
        for (session in sessions) {
            val part = days(session, placeIn).firstOrNull { it.day == day } ?: continue
            val id = -(pendingSessions.size + 1).toLong()
            response = response.copy(
                sessions = response.sessions + StatsDaySession(
                    id = id, book = session.book, startedAt = wholeSeconds(session.uncountedStart),
                    endedAt = wholeSeconds(session.endedAt), seconds = Math.round(part.seconds),
                    startPercentage = session.uncountedStartPercentage, endPercentage = session.endPercentage,
                    kind = if (session.listening) ReadingKind.Listening else ReadingKind.Reading, source = ReadingSource.ShishoApp,
                    measured = true, deviceId = deviceId.ifEmpty { null }, deviceName = deviceName,
                ),
            )
            pendingSessions += id
        }
        for (finish in finishes) {
            if (finish.day != day || response.finished.any { it.key == finish.book.key }) continue
            response = response.copy(finished = response.finished + finish.book)
            pendingFinished += finish.book.key
        }
        if (pendingSessions.isNotEmpty()) {
            response = response.copy(sessions = response.sessions.sortedBy { CalendarLayout.instant(it.startedAt) ?: Double.NEGATIVE_INFINITY })
        }
        return CalendarDayDetail(response, pendingSessions, pendingFinished)
    }
}
