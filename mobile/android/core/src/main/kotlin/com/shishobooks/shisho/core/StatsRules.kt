package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsPace
import com.shishobooks.shisho.api.shishoapp.StatsPlace
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import java.math.BigDecimal
import java.math.RoundingMode

/**
 * What a place on Reading Stats is called, for the app to word: a Device by
 * its name, this device before the server names it, or the reader or player
 * of a source no Device is named for.
 */
sealed interface PlaceName {
    /** thisDevice adds "(this device)" after the name. */
    data class Device(val name: String, val thisDevice: Boolean) : PlaceName

    data object ThisDevice : PlaceName

    /** The source's reader: "Shisho web reader", "Kobo", or the source's own raw name for one the app doesn't know. */
    data class Reader(val source: ReadingSource) : PlaceName

    /** The source's player, for the web and the app, whose listening is apart from their reading. */
    data class Player(val source: ReadingSource) : PlaceName
}

/** A place on Reading Stats with its time. */
data class Place(val name: PlaceName, val readingSeconds: Long, val listeningSeconds: Long) {
    val seconds: Long get() = readingSeconds + listeningSeconds
}

/** A kind's pace, rounded as the web shows it. */
sealed interface PaceRow {
    data class WordsPerMinute(val words: Long) : PaceRow
    data class ComicPagesPerHour(val pages: Long) : PaceRow
    data class PdfPagesPerHour(val pages: Long) : PaceRow

    /** Times real time, shown to two decimals at most. */
    data class ListeningSpeed(val speed: Double) : PaceRow {
        /** Rounds to 0, which isn't none, so it's said to be under [SMALLEST_SPEED]. */
        val underSmallest: Boolean get() = speed < SMALLEST_SPEED / 2
    }

    companion object {
        const val SMALLEST_SPEED = 0.01
    }
}

/**
 * What a breakdown's rows are shares of: the distinct finished books, so 2
 * mysteries of 3 books fill two thirds, never less than a row's own count,
 * so no bar overflows. A server that doesn't say how many books leaves only
 * the largest row to measure against, which says nothing as a percent, so
 * the rows give their counts alone (showsShare is false).
 */
data class BreakdownTotal(val finished: Long?, val largest: Long) {
    /** A row's share of the books, 0 to 1, for its bar, and Format.share for its percent. */
    fun share(books: Long): Double = books.toDouble() / maxOf(1L, finished ?: 0L, largest)

    /** "2 books · 67%" rather than "2 books". */
    val showsShare: Boolean get() = finished != null
}

/** Reading Stats' rules, as the web's (`placeRows`, `paceRows`, `hasActivity`). */
object StatsRules {
    /** Whether the range has anything to chart, as the web's `hasActivity`. */
    fun hasActivity(stats: StatsResponse): Boolean {
        val totals = stats.totals
        return totals.finished > 0 || totals.didNotFinish > 0 || totals.readingSeconds > 0 || totals.listeningSeconds > 0 || totals.wordsRead > 0
    }

    /**
     * Where reading happened, most time first: each Device by its name, and
     * the web's or the app's reader and player apart, for time no Device is
     * named for.
     */
    fun places(places: List<StatsPlace>, ownDeviceId: String): List<Place> = places.flatMap { place ->
        val name = place.deviceName
        when {
            !name.isNullOrEmpty() -> listOf(Place(PlaceName.Device(name, place.deviceId == ownDeviceId), place.readingSeconds, place.listeningSeconds))
            ownDeviceId.isNotEmpty() && place.deviceId == ownDeviceId -> listOf(Place(PlaceName.ThisDevice, place.readingSeconds, place.listeningSeconds))
            place.source == ReadingSource.WebReader || place.source == ReadingSource.ShishoApp -> listOf(
                Place(PlaceName.Reader(place.source), place.readingSeconds, 0),
                Place(PlaceName.Player(place.source), 0, place.listeningSeconds),
            ).filter { it.seconds > 0 }
            else -> listOf(Place(PlaceName.Reader(place.source), place.readingSeconds, place.listeningSeconds))
        }
    }.sortedByDescending { it.seconds }

    /** Each kind's pace, only those with one. */
    fun pace(pace: StatsPace): List<PaceRow> = listOfNotNull(
        pace.wordsPerMinute?.let { PaceRow.WordsPerMinute(Math.round(it)) },
        pace.comicPagesPerHour?.let { PaceRow.ComicPagesPerHour(Math.round(it)) },
        pace.pdfPagesPerHour?.let { PaceRow.PdfPagesPerHour(Math.round(it)) },
        pace.listeningSpeed?.let { PaceRow.ListeningSpeed(hundredths(it)) },
    )

    /** value to the hundredth, halves up as the web's. */
    private fun hundredths(value: Double): Double = BigDecimal.valueOf(value).setScale(2, RoundingMode.HALF_UP).toDouble()
}

/** Chart axes as the web's (`niceTicks`, `roomyTicks`, `durationTicks`). */
object ChartTicks {
    /** Ticks from 0 past max, in steps of 1, 2, or 5 times a power of ten, four steps at most. */
    fun nice(max: Double): List<Double> {
        if (max <= 0) return listOf(0.0, 1.0)
        var magnitude = 1.0
        val step: Double
        while (true) {
            val fit = listOf(1.0, 2.0, 5.0).firstOrNull { Math.ceil(max / (it * magnitude)) <= 4 }
            if (fit != null) {
                step = fit * magnitude
                break
            }
            magnitude *= 10
        }
        val ticks = mutableListOf<Double>()
        var value = 0.0
        while (value < max + step) {
            ticks += value
            if (value >= max) break
            value += step
        }
        return ticks
    }

    /** nice, with one step more when max lands exactly on the top tick, so the tallest bar never reaches the top. */
    fun roomy(max: Double): List<Double> {
        val ticks = nice(max)
        val top = ticks.last()
        if (max <= 0 || top != max || ticks.size < 2) return ticks
        return ticks + (top + (ticks[1] - ticks[0]))
    }

    /**
     * A time axis in hours from an hour up, and in minutes below it: its
     * ticks are in that unit (seconds in one), labeled "2h" or "30m".
     */
    data class DurationAxis(val unit: Double, val ticks: List<Double>) {
        fun label(value: Double): String = if (value == 0.0) "0" else Format.number(value) + if (unit == 3600.0) "h" else "m"
    }

    fun duration(maxSeconds: Double, roomy: Boolean = false): DurationAxis {
        val unit = if (maxSeconds >= 3600) 3600.0 else 60.0
        return DurationAxis(unit, if (roomy) roomy(maxSeconds / unit) else nice(maxSeconds / unit))
    }
}
