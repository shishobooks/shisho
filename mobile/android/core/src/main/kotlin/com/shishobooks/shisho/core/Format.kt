package com.shishobooks.shisho.core

import java.math.BigDecimal
import java.math.RoundingMode
import java.text.NumberFormat
import java.time.OffsetDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeParseException
import java.util.Locale

/** Numbers as the web writes them, for the words around them (res/values) to hold. Fractions follow the device's locale. */
object Format {
    /**
     * A number with at most two decimals, and none it doesn't need, as the
     * device's locale writes it, as the iOS app does: "1", "1.5", or "1,5"
     * in German.
     */
    fun number(value: Double): String = NumberFormat.getNumberInstance(Locale.getDefault()).apply {
        maximumFractionDigits = 2
        roundingMode = RoundingMode.HALF_EVEN
    }.format(BigDecimal.valueOf(value))

    /** Stars from quarter-star units, as "4.25". */
    fun rating(units: Int): String = number(units / 4.0)

    /** A fraction as the web's `formatProgress` writes it: "37%". */
    fun percent(value: Double): String = "${Math.round(value.coerceIn(0.0, 1.0) * 100)}%"

    /** A length as the web shows it: "6h 43m", "12m", or "<1m". */
    fun duration(seconds: Double): String {
        if (seconds > 0 && seconds < 60) return "<1m"
        val hours = seconds.toInt() / 3600
        val minutes = seconds.toInt() % 3600 / 60
        return if (hours > 0) "${hours}h ${minutes}m" else "${minutes}m"
    }

    /** A share of a whole, as "26%", or "<1%" for a sliver, as the web's. */
    fun share(fraction: Double): String {
        val percent = fraction * 100
        return if (percent > 0 && percent < 1) "<1%" else "${Math.round(percent)}%"
    }

    /**
     * A headline total of time, in days once it reaches one, as the web's
     * `formatTotalDuration`: "6d 2h 20m". A day here is 24 hours spent, so
     * totalHours gives the hours to show beside it.
     */
    fun totalDuration(seconds: Long): String {
        if (seconds < 86400) return duration(seconds.toDouble())
        return "${seconds / 86400}d ${seconds % 86400 / 3600}h ${seconds % 3600 / 60}m"
    }

    /** A total of a day or more in hours, "146h 20m", or null under a day. */
    fun totalHours(seconds: Long): String? = if (seconds >= 86400) duration(seconds.toDouble()) else null

    /** A length as a clock: "1:02:03", or "2:03" under an hour. */
    fun clock(seconds: Double): String {
        val whole = maxOf(0L, seconds.toLong())
        val (h, m, s) = Triple(whole / 3600, whole % 3600 / 60, whole % 60)
        return if (h > 0) String.format(Locale.ROOT, "%d:%02d:%02d", h, m, s) else String.format(Locale.ROOT, "%d:%02d", m, s)
    }

    fun bitrate(bitsPerSecond: Long): String = "${Math.round(bitsPerSecond / 1000.0)} kbps"

    /** The year a date falls in, read in UTC as the web does, or null when it isn't one. */
    fun year(date: String): String? = try {
        OffsetDateTime.parse(date).withOffsetSameInstant(ZoneOffset.UTC).year.toString()
    } catch (_: DateTimeParseException) {
        date.take(4).takeIf { it.length == 4 && it.all(Char::isDigit) }
    }

    /**
     * A word count in the ballpark, as the web's `formatWordCount`: exact
     * under a thousand, then rounded to thousands, millions, or billions.
     */
    fun compact(count: Long): String {
        if (count < 1000) return count.toString()
        var value = BigDecimal.valueOf(count)
        var unit = 0
        while (true) {
            // Two digits, or whole numbers above them: 1.5K, 29K, 140K.
            val rounded = if (value < BigDecimal.TEN) value.setScale(1, RoundingMode.HALF_EVEN) else value.setScale(0, RoundingMode.HALF_EVEN)
            if (rounded < THOUSAND || unit == UNITS.lastIndex) {
                return rounded.stripTrailingZeros().toPlainString() + UNITS[unit]
            }
            value = value.divide(THOUSAND)
            unit++
        }
    }

    /** A Series Number, or a range of them: "5", "5-7". */
    fun seriesRange(number: Double, end: Double?): String = number(number) + (end?.let { "-" + number(it) } ?: "")

    private val THOUSAND = BigDecimal.valueOf(1000)
    private val UNITS = listOf("", "K", "M", "B")
}
