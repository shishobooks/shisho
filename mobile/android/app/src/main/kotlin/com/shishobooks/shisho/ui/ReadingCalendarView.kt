package com.shishobooks.shisho.ui

import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.CalendarFetch
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.core.CalendarCacheKey
import com.shishobooks.shisho.core.CalendarLayout
import com.shishobooks.shisho.core.CalendarRules
import com.shishobooks.shisho.core.CalendarShown
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.YearMonth
import com.shishobooks.shisho.core.calendarBooks
import com.shishobooks.shisho.core.calendarDay
import com.shishobooks.shisho.core.calendarHeatmap
import com.shishobooks.shisho.core.calendarMonth
import com.shishobooks.shisho.core.empty
import java.time.LocalDate

/**
 * Reading Stats' Calendar, as the web's Calendar tab: a heatmap of the last
 * 12 months or a year picked beside it, a month calendar that goes back to
 * the first month with any reading, and the day picked under it. Each part
 * shows the copy last fetched, fetched again whenever the server can be
 * reached, so the tab works offline once seen, with this device's reading
 * not synced yet laid over it (CalendarLayering). A part never fetched shows
 * that reading alone, and a Calendar never fetched with none of it shows
 * empty. It sits in the Reading Stats page's scrolling column.
 */
@Composable
fun ReadingCalendarView() {
    val model = LocalModel.current
    val deviceId = model.session?.account?.deviceId ?: ""
    val deviceName = model.installation.deviceName
    /** The heatmap's year, or null for the last 12 months. */
    var heatmapYear by rememberSaveable { mutableStateOf<Int?>(null) }
    /** The month shown, by its index, or null for this one. */
    var monthIndex by rememberSaveable { mutableStateOf<Int?>(null) }
    var selectedDay by rememberSaveable { mutableStateOf<String?>(null) }
    // The last heatmap shown, so a year picked with no copy, offline, still
    // offers the picker back and the month calendar, which has copies of its
    // own; and the earliest day a heatmap the server sent starts its years
    // at, so a year shown from this device's reading alone still offers
    // every year before it. Both outlast the screen being made again, as
    // when the phone turns: the last heatmap is kept by its key and read
    // again from its copy on the device. The heatmap itself is kept too,
    // for while the screen lasts, since one made from this device's reading
    // alone has no copy, and goes once a sync counts that reading.
    var lastShown by rememberSaveable { mutableStateOf<String?>(null) }
    var lastHeatmap by remember { mutableStateOf<CalendarShown<StatsHeatmapResponse>?>(null) }
    var firstDayKnown by rememberSaveable { mutableStateOf<String?>(null) }
    // Copies being fetched, each by the fetch's own token, and ones a fetch
    // was tried for, so a copy that can't come says so rather than spinning.
    var fetching by remember { mutableStateOf(mapOf<CalendarCacheKey, Any>()) }
    var tried by remember { mutableStateOf(setOf<CalendarCacheKey>()) }
    // How many times a day was opened, the one open too, which fetches the
    // heatmap, month, and day again (CalendarRules.fetches).
    var daysOpened by remember { mutableIntStateOf(0) }

    val heatmapRead by observed("calendar.heatmap", heatmapYear) { Read(calendarHeatmap(it, heatmapYear)) }
    val heatmap = heatmapRead?.value
    val lastRead by observed("calendar.lastHeatmap", lastShown) { db ->
        Read((lastShown?.let(CalendarCacheKey::of) as? CalendarCacheKey.Heatmap)?.let { calendarHeatmap(db, it.year) })
    }
    // Today as the server last said, or the device's.
    val today = heatmap?.value?.today?.ifEmpty { null } ?: LocalDate.now().toString()
    val shownMonth = monthIndex?.let(YearMonth::of) ?: CalendarLayout.yearMonth(today)
    val heatmapKey = CalendarCacheKey.Heatmap(heatmapYear)
    val monthKey = CalendarCacheKey.Month(shownMonth.year, shownMonth.month)
    val calendarRead by observed("calendar.month", shownMonth) { Read(calendarMonth(it, shownMonth.year, shownMonth.month)) }
    val detailRead by observed("calendar.day", selectedDay, deviceId) { db -> Read(selectedDay?.let { calendarDay(db, it, deviceId, deviceName) }) }
    val calendar = calendarRead?.value
    val detail = detailRead?.value
    // The Books the month and the day name, to find in the catalog.
    val bookIds = buildSet {
        calendar?.value?.books?.forEach { ref -> ref.bookId?.let(::add) }
        detail?.value?.response?.let { day ->
            day.finished.forEach { ref -> ref.bookId?.let(::add) }
            day.sessions.forEach { session -> session.book.bookId?.let(::add) }
        }
    }.sorted()
    val books by observed("calendar.books", bookIds) { calendarBooks(it, bookIds) }

    LaunchedEffect(heatmap) {
        val shown = heatmap?.takeUnless { it.empty } ?: return@LaunchedEffect
        lastShown = heatmapKey.raw
        lastHeatmap = shown
        val first = shown.value.firstDay
        if (!shown.deviceOnly && first != null && firstDayKnown.let { it == null || first < it }) firstDayKnown = first
    }

    // Each copy shown is fetched again when the server can be reached again,
    // after each sync, which may have sent reading it should count, and each
    // time a day is opened (CalendarRules.fetches).
    val online = model.connection == Connection.Online
    val syncing = model.isSyncing
    suspend fun fetch(key: CalendarCacheKey) {
        val token = Any()
        fetching = fetching + (key to token)
        var asked: CalendarFetch? = null
        try {
            asked = model.fetchCalendar(key)
        } finally {
            if (fetching[key] === token) fetching = fetching - key
            // A sync may be sending reading the copy should count, so the
            // fetch waits for it to end, which runs this again.
            if (asked != CalendarFetch.AfterSync) tried = tried + key
        }
    }
    val fetches = CalendarRules.fetches(heatmapKey, monthKey, selectedDay?.let(CalendarCacheKey::Day), online, syncing, daysOpened)
    LaunchedEffect(fetches.heatmap) { fetch(fetches.heatmap.key) }
    LaunchedEffect(fetches.month) { fetch(fetches.month.key) }
    LaunchedEffect(fetches.day) { fetches.day?.let { fetch(it.key) } }

    fun waiting(key: CalendarCacheKey): Boolean = key in fetching || (online && key !in tried)

    // Opens day, from the heatmap or the calendar, moving the calendar to its
    // month. A day the heatmap doesn't show brings up its year.
    fun select(day: String?, shown: StatsHeatmapResponse) {
        if (day == null) {
            selectedDay = null
            return
        }
        val pick = CalendarRules.pick(day, shown.today, shown.from, shown.to)
        monthIndex = pick.month?.index
        selectedDay = day
        daysOpened++
        if (pick.heatmapYear != null) heatmapYear = pick.heatmapYear
    }

    // deviceOnly says shown is this device's reading alone, never fetched,
    // when a month never fetched with none of it shows empty.
    @Composable
    fun sections(shown: StatsHeatmapResponse, state: HeatmapState, deviceOnly: Boolean) {
        HeatmapSection(
            shown, state, heatmapYear, CalendarRules.years(shown.today, listOf(shown.firstDay, firstDayKnown), heatmapYear),
            onYear = { heatmapYear = it }, selectedDay = selectedDay, onSelect = { select(it, shown) },
        )
        val months = CalendarRules.months(shown.today, shown.from, shown.firstDay)
        val current = months.clamp(shownMonth)
        val month = calendar ?: if (CalendarRules.showsEmptyMonth(deviceOnly, waiting(monthKey))) {
            CalendarShown(StatsCalendarResponse(year = current.year.toLong(), month = current.month.toLong()), deviceOnly = true)
        } else {
            null
        }
        MonthSection(
            current, months, shown.today, month, waiting(monthKey),
            onMove = { by ->
                monthIndex = CalendarRules.move(current, by, months.last)?.index
                selectedDay = null
            },
            selectedDay = selectedDay, onSelect = { day -> select(if (selectedDay == day) null else day, shown) },
        ) { colors ->
            val day = selectedDay ?: return@MonthSection
            val dayKey = CalendarCacheKey.Day(day)
            // A day never fetched with nothing of this device's on it shows
            // empty under a month of this device's own, as the month shows
            // it, once no fetch is under way.
            val shownDay = detail?.takeIf { CalendarRules.showsDay(it.empty, waiting(dayKey), monthDeviceOnly = month?.deviceOnly == true) }
            // The month's note covers a day it shows alone too.
            DayDetail(
                day, shownDay?.value, waiting(dayKey), deviceOnly = shownDay?.deviceOnly == true && month?.deviceOnly != true,
                colors = colors, books = books.orEmpty(), onClose = { selectedDay = null },
            )
        }
    }

    Column(Modifier.fillMaxWidth()) {
        val last = lastRead?.value?.takeUnless { it.empty } ?: lastHeatmap
        when {
            heatmap == null -> {}
            // Nothing to show yet while the copy is fetched.
            CalendarRules.waitsOnEmpty(heatmap.empty, waiting(heatmapKey)) -> if (last != null) {
                sections(last.value, HeatmapState.Waiting, last.deviceOnly)
            } else {
                Box(Modifier.fillMaxWidth().padding(top = 80.dp), Alignment.Center) { CircularProgressIndicator(color = Theme.primary) }
            }
            else -> sections(heatmap.value, HeatmapState.Shown(heatmap.deviceOnly), heatmap.deviceOnly)
        }
    }
}

/**
 * What the heatmap's card holds: the heatmap, or, for a year whose copy is
 * being fetched, a wait under the picker, which stays to pick another.
 */
internal sealed interface HeatmapState {
    data class Shown(val deviceOnly: Boolean) : HeatmapState
    data object Waiting : HeatmapState
}

/** The calendar's cards, as the web's Reading Stats cards. */
internal val CalendarCardShape = RoundedCornerShape(10.dp)

/**
 * The heatmap for shown, or, unless state is Shown, a card in its place, with
 * the picker beside it offering years.
 */
@Composable
private fun HeatmapSection(
    shown: StatsHeatmapResponse, state: HeatmapState, heatmapYear: Int?, years: List<Int>, onYear: (Int?) -> Unit, selectedDay: String?,
    onSelect: (String) -> Unit,
) {
    Column(Modifier.padding(top = 16.dp), Arrangement.spacedBy(10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(text(R.string.calendar_reading_by_day), Modifier.weight(1f).padding(end = 8.dp).semantics { heading() }, style = Type.headline.semibold)
            HeatmapPicker(heatmapYear, years, onYear)
        }
        when (state) {
            is HeatmapState.Shown -> {
                Card(Modifier.fillMaxWidth(), CalendarCardShape) {
                    Heatmap(shown, heatmapYear, selectedDay, onSelect, Modifier.padding(14.dp))
                }
                if (state.deviceOnly) DeviceOnlyNote()
            }
            HeatmapState.Waiting -> Card(Modifier.fillMaxWidth(), CalendarCardShape) { CalendarSpinner(120.dp) }
        }
    }
}

/** Picks the heatmap's year, or the last 12 months. */
@Composable
private fun HeatmapPicker(heatmapYear: Int?, years: List<Int>, onYear: (Int?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val period = heatmapYear?.toString() ?: text(R.string.calendar_last_12_months)
    val label = text(R.string.calendar_heatmap_year)
    Box {
        Row(
            Modifier
                .testTag("calendar.heatmapYear")
                .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null) { open = true }
                .clearAndSetSemantics {
                    contentDescription = label
                    stateDescription = period
                    role = Role.DropdownList
                    onClick {
                        open = true
                        true
                    }
                }
                .heightIn(min = 44.dp)
                .padding(horizontal = 4.dp),
            Arrangement.spacedBy(4.dp), Alignment.CenterVertically,
        ) {
            Text(period, style = Type.subheadline.medium)
            Icon(Lucide.ChevronDown, 12.dp)
        }
        ChoiceMenu(open, { open = false }) {
            Choice(text(R.string.calendar_last_12_months), heatmapYear == null) {
                open = false
                onYear(null)
            }
            for (year in years) {
                Choice(year.toString(), heatmapYear == year) {
                    open = false
                    onYear(year)
                }
            }
        }
    }
}

/**
 * The month calendar's card: its title and arrows, the month, and the day
 * picked under it (day).
 */
@Composable
private fun MonthSection(
    current: YearMonth, months: CalendarRules.Months, today: String,
    calendar: CalendarShown<StatsCalendarResponse>?, waiting: Boolean,
    onMove: (Int) -> Unit, selectedDay: String?, onSelect: (String) -> Unit, day: @Composable (colors: Map<String, String>) -> Unit,
) {
    val words = rememberCalendarText()
    val copy = calendar?.value
    val colors = remember(copy) { CalendarLayout.assignBookColors(copy?.books?.map { it.key }.orEmpty()) }
    Card(Modifier.padding(top = 24.dp).fillMaxWidth(), CalendarCardShape) {
        Column(Modifier.padding(14.dp), Arrangement.spacedBy(12.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                Text(words.monthTitle(current), Modifier.weight(1f).padding(end = 8.dp).semantics { heading() }, style = Type.headline.semibold)
                MonthButton(Lucide.ChevronLeft, text(R.string.calendar_previous_month), "calendar.previous", current > months.first) { onMove(-1) }
                MonthButton(Lucide.ChevronRight, text(R.string.calendar_next_month), "calendar.next", current < months.last) { onMove(1) }
            }
            when {
                copy != null -> {
                    // The last month's bars stay, dimmed, until the next one's come.
                    val same = copy.year.toInt() == current.year && copy.month.toInt() == current.month
                    MonthGrid(copy, current, today, selectedDay, colors, onSelect, Modifier.alpha(if (same) 1f else 0.6f))
                    if (calendar.deviceOnly) DeviceOnlyNote()
                }
                waiting -> CalendarSpinner(120.dp)
                else -> Box(Modifier.fillMaxWidth().heightIn(min = 80.dp).testTag("calendar.monthUnavailable"), Alignment.Center) {
                    Text(text(R.string.calendar_month_unavailable), color = Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
                }
            }
            if (selectedDay != null) {
                Hairline()
                day(colors)
            }
        }
    }
}

@Composable
private fun MonthButton(icon: Lucide, label: String, tag: String, enabled: Boolean, onClick: () -> Unit) {
    IconButton(onClick, Modifier.testTag(tag), enabled = enabled) {
        Box(Modifier.semantics { contentDescription = label }) {
            Icon(icon, 18.dp, tint = if (enabled) Theme.foreground else Theme.mutedForeground.copy(alpha = 0.5f))
        }
    }
}

/** Says a part of the calendar the app never fetched shows only this device's reading not synced yet, until the app syncs. */
@Composable
internal fun DeviceOnlyNote() {
    Row(Modifier.testTag("calendar.deviceOnly").semantics(mergeDescendants = true) {}, Arrangement.spacedBy(6.dp)) {
        PendingMark(Modifier.padding(top = 1.dp))
        Text(text(R.string.calendar_device_only), color = Theme.mutedForeground, style = Type.caption)
    }
}

/** A wait for part of a card. */
@Composable
internal fun CalendarSpinner(minHeight: Dp) {
    Box(Modifier.fillMaxWidth().heightIn(min = minHeight), Alignment.Center) { CircularProgressIndicator(Modifier.size(28.dp), color = Theme.primary) }
}
