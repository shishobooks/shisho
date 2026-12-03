package com.shishobooks.shisho.core

import java.math.BigDecimal
import java.math.RoundingMode
import java.time.OffsetDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeParseException
import java.util.Locale

/** Numbers as the web writes them, for the words around them (res/values) to hold. */
object Format {
    /** A number with at most two decimals, and none it doesn't need: "1", "1.5". */
    fun number(value: Double): String =
        BigDecimal.valueOf(value).setScale(2, RoundingMode.HALF_EVEN).stripTrailingZeros().toPlainString()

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
