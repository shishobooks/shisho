package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDay
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDayBook
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.core.CalendarLayout
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.YearMonth
import java.time.format.TextStyle

/** Lanes of bars a week shows; more Books than that on a day are counted. */
private const val MAX_LANES = 3

/** A Book's color, as the web writes it ("#1f6fb2", or "white"). */
internal fun calendarColor(hex: String): Color = when {
    hex == "white" -> Color.White
    hex.startsWith("#") && hex.length == 7 -> Color(0xFF000000 or hex.substring(1).toLong(16))
    else -> Color.Gray
}

/** A Book's color among those shown together, or its own. */
internal fun bookColor(colors: Map<String, String>, key: String): Color = calendarColor(colors[key] ?: CalendarLayout.bookColor(key))

/**
 * A month of reading: a bar on each day for every Book read that day, one
 * bar across consecutive days, in the Book's own color, and a check on the
 * day a Read-through finished.
 */
@Composable
internal fun MonthGrid(
    calendar: StatsCalendarResponse, month: YearMonth, today: String, selectedDay: String?, colors: Map<String, String>, onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val words = rememberCalendarText()
    val locale = LocalConfiguration.current.locales[0]
    val days = remember(calendar) { calendar.days.associateBy { it.day } }
    val refs = remember(calendar) { calendar.books.associateBy { it.key } }
    val weeks = remember(month) { CalendarLayout.monthWeeks(month.year, month.month) }
    Column(modifier, Arrangement.spacedBy(8.dp)) {
        Row(Modifier.clearAndSetSemantics {}) {
            for (col in 0 until 7) {
                Text(
                    weekday(col).getDisplayName(TextStyle.SHORT_STANDALONE, locale), Modifier.weight(1f),
                    Theme.mutedForeground, style = Type.geist(11.sp), maxLines = 1, textAlign = TextAlign.Center,
                )
            }
        }
        val shape = RoundedCornerShape(6.dp)
        Column(Modifier.testTag("calendar.month").clip(shape).border(1.dp, Theme.border, shape)) {
            for ((index, week) in weeks.withIndex()) {
                if (index > 0) Hairline()
                WeekRow(week, days, refs, today, selectedDay, colors, words, onSelect)
            }
        }
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(text(R.string.calendar_own_color), color = Theme.mutedForeground, style = Type.caption)
            Row(Modifier.semantics(mergeDescendants = true) {}, Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
                FinishMarker(CalendarColors.reading, Color.White, 14.dp)
                Text(text(R.string.calendar_finish_marker), color = Theme.mutedForeground, style = Type.caption)
            }
        }
    }
}

@Composable
private fun WeekRow(
    week: List<String?>, days: Map<String, StatsCalendarDay>, refs: Map<String, StatsBookRef>, today: String, selectedDay: String?,
    colors: Map<String, String>, words: CalendarText, onSelect: (String) -> Unit,
) {
    val density = LocalDensity.current
    // A bar's height: a thin line on a phone, with its title on a tablet, as
    // on the web.
    val titled = Theme.tablet
    val laneHeight = if (titled) 16.dp else 12.dp
    val barHeight = if (titled) 16.dp else 6.dp
    val dayRow = with(density) { 24.sp.toDp() }
    val moreRow = with(density) { 14.sp.toDp() }
    val layout = remember(week, days) { CalendarLayout.layoutWeek(week, days, MAX_LANES) }
    val height = dayRow + (laneHeight + 2.dp) * MAX_LANES + moreRow
    Box(Modifier.fillMaxWidth().height(height)) {
        Row(Modifier.fillMaxSize()) {
            for (col in 0 until 7) {
                if (col > 0) VerticalDivider(thickness = 1.dp, color = Theme.border)
                DayCell(week[col], days, refs, today, selectedDay, words, onSelect, Modifier.weight(1f).fillMaxHeight())
            }
        }
        BoxWithConstraints(Modifier.matchParentSize().clearAndSetSemantics {}) {
            val column = maxWidth / 7
            for (item in layout.items) Bar(item, column, dayRow, laneHeight, barHeight, titled, colors, refs, words)
            for (col in 0 until 7) {
                val hidden = layout.hidden[col]
                if (hidden > 0) {
                    Text(
                        "+$hidden", Modifier.offset(column * col + 4.dp, maxHeight - moreRow - 2.dp).width(column - 4.dp).height(moreRow),
                        Theme.mutedForeground, style = Type.geist(10.sp), maxLines = 1,
                    )
                }
            }
            val selected = selectedDay?.let(week::indexOf)?.takeIf { it >= 0 }
            if (selected != null) {
                Box(Modifier.offset(column * selected).size(column, maxHeight).border(2.dp, Theme.primary))
            }
        }
    }
}

@Composable
private fun Bar(
    item: CalendarLayout.WeekItem, column: Dp, dayRow: Dp, laneHeight: Dp, barHeight: Dp, titled: Boolean, colors: Map<String, String>,
    refs: Map<String, StatsBookRef>, words: CalendarText,
) {
    val hex = colors[item.key] ?: CalendarLayout.bookColor(item.key)
    val color = calendarColor(hex)
    val onColor = calendarColor(CalendarLayout.textOn(hex))
    val y = dayRow + (laneHeight + 2.dp) * item.lane
    val markerSize = if (titled) 16.dp else 12.dp
    if (!item.markerOnly) {
        val leading = if (item.continuesBefore) 0.dp else 4.dp
        val trailing = if (item.continuesAfter) 0.dp else 4.dp
        val width = column * (item.end - item.start + 1) - leading - trailing
        val before = if (item.continuesBefore) 0.dp else 2.dp
        val after = if (item.continuesAfter) 0.dp else 2.dp
        val shape = RoundedCornerShape(topStart = before, bottomStart = before, topEnd = after, bottomEnd = after)
        Box(
            Modifier
                .offset(column * item.start + leading, y + (laneHeight - barHeight) / 2)
                .size(width.coerceAtLeast(2.dp), barHeight)
                .background(color, shape),
            Alignment.CenterStart,
        ) {
            if (titled) {
                Text(
                    words.title(item.key, refs), Modifier.padding(horizontal = 4.dp), onColor,
                    style = Type.geist(fixed(10.dp)).copy(fontWeight = FontWeight.Medium), maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
    for (col in item.finishes) {
        FinishMarker(
            color, onColor, markerSize,
            Modifier.offset(column * (col + 1) - markerSize - (if (titled) 4.dp else 1.dp), y + (laneHeight - markerSize) / 2),
        )
    }
}

@Composable
private fun DayCell(
    day: String?, days: Map<String, StatsCalendarDay>, refs: Map<String, StatsBookRef>, today: String, selectedDay: String?, words: CalendarText,
    onSelect: (String) -> Unit, modifier: Modifier,
) {
    if (day == null) {
        Box(modifier.background(Theme.muted.copy(alpha = 0.3f)).clearAndSetSemantics {})
        return
    }
    val isToday = day == today
    val on = selectedDay == day
    val label = dayLabel(day, days[day]?.books.orEmpty(), refs, words)
    val number = day.takeLast(2).toIntOrNull()?.toString() ?: ""
    Box(
        modifier
            .testTag("calendar.day.$day")
            .background(if (on) Theme.secondary else Color.Transparent)
            .clickable { onSelect(day) }
            .clearAndSetSemantics {
                contentDescription = label
                selected = on
                role = Role.Button
                onClick {
                    onSelect(day)
                    true
                }
            },
        Alignment.TopStart,
    ) {
        Box(
            Modifier
                .padding(start = 2.dp, top = 2.dp)
                .then(if (isToday) Modifier.background(Theme.primary, CircleShape) else Modifier)
                .defaultMinSize(20.dp, 20.dp)
                .padding(horizontal = if (isToday) 2.dp else 0.dp),
            Alignment.Center,
        ) {
            Text(
                number, color = if (isToday) Theme.primaryForeground else Theme.mutedForeground,
                style = Type.geist(12.sp).tabular.copy(fontWeight = if (isToday) FontWeight.SemiBold else FontWeight.Normal), maxLines = 1,
            )
        }
    }
}

/** The day, its time, and each Book on it, marked when finished. */
@Composable
private fun dayLabel(day: String, books: List<StatsCalendarDayBook>, refs: Map<String, StatsBookRef>, words: CalendarText): String {
    if (books.isEmpty()) return text(R.string.calendar_day_no_reading, words.longDay(day))
    val resources = resources()
    val seconds = books.sumOf { it.seconds }
    val parts = mutableListOf(words.longDay(day))
    if (seconds > 0) parts += Format.duration(seconds.toDouble())
    for (book in books) {
        val title = words.title(book.key, refs)
        parts += if (book.finished) resources.getString(R.string.calendar_book_finished, title) else title
    }
    return parts.joinToString(". ")
}

/** A check in a Book's color on the day a Read-through of it finished. */
@Composable
internal fun FinishMarker(color: Color, check: Color, size: Dp, modifier: Modifier = Modifier) {
    val ring = Theme.card
    Box(
        modifier
            .size(size)
            .drawBehind {
                // A ring in the card's color sets it apart from the bar under it.
                drawCircle(ring, radius = this.size.minDimension / 2 + 1.dp.toPx())
                drawCircle(color)
            }
            .clearAndSetSemantics {},
        Alignment.Center,
    ) {
        FixedIcon(Lucide.Check, size * 0.65f, tint = check)
    }
}
