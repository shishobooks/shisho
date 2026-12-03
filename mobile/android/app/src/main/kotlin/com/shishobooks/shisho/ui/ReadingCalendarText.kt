package com.shishobooks.shisho.ui

import android.content.res.Resources
import android.text.format.DateFormat
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.models.ReadingKind
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.core.CalendarLayout
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.YearMonth
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/**
 * How Reading Stats' Calendar words days and times, as the web's `format.ts`
 * and the iOS app's CalendarText: in the device's language, and its 12- or
 * 24-hour clock.
 */
class CalendarText(private val resources: Resources, private val locale: Locale, private val hours24: Boolean) {
    private fun pattern(skeleton: String): DateTimeFormatter =
        DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, skeleton), locale)

    private val long = DateTimeFormatter.ofLocalizedDate(FormatStyle.FULL).withLocale(locale)
    private val short = pattern("MMMd")
    private val monthShort = pattern("LLL")
    private val monthTitle = pattern("MMMMy")
    private val hour = pattern(if (hours24) "H" else "ha")
    private val clock = pattern(if (hours24) "Hm" else "hm")

    /** "Wednesday, November 25, 2026". */
    fun longDay(day: String): String = CalendarLayout.date(day)?.format(long) ?: day

    /** "Nov 25". */
    fun shortDay(day: String): String = CalendarLayout.date(day)?.format(short) ?: day

    /** "Nov". */
    fun shortMonth(month: YearMonth): String = first(month)?.format(monthShort) ?: ""

    /** "November 2026". */
    fun monthTitle(month: YearMonth): String = first(month)?.format(monthTitle) ?: ""

    private fun first(month: YearMonth): LocalDate? = runCatching { LocalDate.of(month.year, month.month, 1) }.getOrNull()

    /** A total that may run past a day: "6h 43m", or "2d 4h 10m (52h 10m)". */
    fun total(seconds: Long): String = Format.totalHours(seconds)?.let { "${Format.totalDuration(seconds)} ($it)" } ?: Format.duration(seconds.toDouble())

    /**
     * An instant's time in zone, with its date when it falls on another day
     * than day: "7:00 AM", or "Nov 24, 11:30 PM".
     */
    fun time(value: String, day: String, zone: ZoneId): String {
        val seconds = CalendarLayout.instant(value) ?: return ""
        val local = Instant.ofEpochMilli((seconds * 1000).toLong()).atZone(zone)
        val time = local.format(clock)
        val onDay = local.toLocalDate().toString()
        return if (onDay == day) time else resources.getString(R.string.calendar_day_and_time, shortDay(onDay), time)
    }

    /** The hour's label on the day's timeline: "12 AM", "6 AM". */
    fun hour(hour: Int): String = LocalTime.of(hour % 24, 0).format(this.hour)

    /** How far a Session took the reader, or where it stayed. */
    fun progress(session: StatsDaySession): String {
        val from = Format.percent(session.startPercentage)
        val to = Format.percent(session.endPercentage)
        return if (from == to) resources.getString(R.string.calendar_at, from) else resources.getString(R.string.calendar_span, from, to)
    }

    /**
     * Where a Session happened: its Device by name, or the reader or player
     * it came from, marked when its time was estimated.
     */
    fun source(session: StatsDaySession): String {
        val listening = session.kind == ReadingKind.Listening
        val device = session.deviceName?.takeIf { session.deviceId != null && it.isNotEmpty() }
        val name = device ?: when (val source = session.source) {
            ReadingSource.WebReader -> resources.getString(if (listening) R.string.calendar_web_player else R.string.calendar_web_reader)
            ReadingSource.ShishoApp -> resources.getString(if (listening) R.string.calendar_app_player else R.string.calendar_app_reader)
            ReadingSource.Kobo -> "Kobo"
            ReadingSource.Koreader -> "KOReader"
            is ReadingSource.Unknown -> source.raw
        }
        return if (session.measured) name else resources.getString(R.string.calendar_estimated, name)
    }

    fun title(ref: StatsBookRef): String = ref.title.ifEmpty { resources.getString(R.string.calendar_unknown_book) }

    /** A Book the calendar names only by key, as one no longer in the catalog. */
    fun title(key: String, refs: Map<String, StatsBookRef>): String = title(refs[key] ?: StatsBookRef(key = key, removed = true))
}

@Composable
fun rememberCalendarText(): CalendarText {
    val context = LocalContext.current
    val resources = resources()
    val locale = LocalConfiguration.current.locales[0]
    val hours24 = DateFormat.is24HourFormat(context)
    return remember(resources, locale, hours24) { CalendarText(resources, locale, hours24) }
}
