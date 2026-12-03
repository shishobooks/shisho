package com.shishobooks.shisho.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.core.CalendarLayout
import com.shishobooks.shisho.core.CalendarRules
import com.shishobooks.shisho.core.Format
import kotlinx.coroutines.flow.first
import java.time.DayOfWeek
import java.time.format.TextStyle
import kotlin.math.roundToInt

/**
 * The heatmap's days, one square each, darker for more reading and
 * listening. A tap opens a day; a press and hold shows each day's time under
 * the finger as it moves, as hovering does on the web. TalkBack reads its
 * total and busiest day, and its actions step through the days, showing each
 * one's time, and open the one reached; the calendar below reaches every day
 * too.
 */
@Composable
internal fun Heatmap(shown: StatsHeatmapResponse, heatmapYear: Int?, selectedDay: String?, onSelect: (String) -> Unit, modifier: Modifier = Modifier) {
    val words = rememberCalendarText()
    val density = LocalDensity.current
    val haptics = LocalHapticFeedback.current
    val byDay = remember(shown) { CalendarRules.byDay(shown.days) }
    val level = remember(byDay) { CalendarLayout.heatLevels(byDay.values.toList()) }
    val weeks = remember(shown.from, shown.to) { CalendarLayout.heatmapWeeks(shown.from, shown.to) }
    val total = byDay.values.sum()
    val period = heatmapYear?.toString() ?: text(R.string.calendar_the_last_12_months)

    // Squares grow with the text size, as iOS's scaled metric does.
    val cell = with(density) { 16.sp.toDp() }
    val gap = 3.dp
    val step = cell + gap
    val labelHeight = with(density) { 14.sp.toDp() }
    val stepPx = with(density) { step.toPx() }
    val cellPx = with(density) { cell.toPx() }

    /** The day under a held finger. */
    var held by remember { mutableStateOf<String?>(null) }
    /** The day TalkBack's actions have stepped to. */
    var browsed by remember(shown.from, shown.to) { mutableStateOf<String?>(null) }
    // Where the grid sits in the heatmap as it scrolls, kept out of state so
    // scrolling doesn't recompose it.
    val frame = remember { GridFrame() }
    val scroll = rememberScrollState()

    // Opens on the selected day, or the latest weeks.
    LaunchedEffect(shown.from, weeks) {
        val index = CalendarRules.focusWeek(weeks, shown.today, shown.from, shown.to, selectedDay) ?: return@LaunchedEffect
        val viewport = snapshotFlow { scroll.viewportSize }.first { it > 0 }
        val target = if (index == weeks.lastIndex) scroll.maxValue else (index * stepPx + cellPx / 2 - viewport / 2f).roundToInt()
        scroll.scrollTo(target.coerceIn(0, scroll.maxValue))
    }
    // A day stepped to off screen comes into view.
    LaunchedEffect(browsed) {
        val day = browsed ?: return@LaunchedEffect
        val index = weeks.indexOfFirst { day in it }.takeIf { it >= 0 } ?: return@LaunchedEffect
        val left = (index * stepPx).roundToInt()
        val right = (index * stepPx + cellPx).roundToInt()
        if (left < scroll.value) {
            scroll.animateScrollTo(left)
        } else if (right > scroll.value + scroll.viewportSize) {
            scroll.animateScrollTo((right - scroll.viewportSize).coerceAtMost(scroll.maxValue))
        }
    }

    val reading = CalendarColors.reading
    val shades = listOf(Theme.secondary, reading.copy(alpha = 0.25f), reading.copy(alpha = 0.5f), reading.copy(alpha = 0.75f), reading)
    val outline = Theme.foreground

    val summary = CalendarRules.busiest(byDay)?.takeIf { total > 0 }?.let { (day, seconds) ->
        text(R.string.calendar_summary, words.total(total), period, Format.duration(seconds.toDouble()), words.longDay(day))
    } ?: text(R.string.calendar_none_in, period)
    val noReading = text(R.string.calendar_no_reading)
    val browsedWords = browsed?.let { day ->
        val time = byDay[day] ?: 0
        when {
            day > shown.today -> words.longDay(day)
            time > 0 -> words.longDay(day) + ". " + Format.duration(time.toDouble())
            else -> words.longDay(day) + ". " + noReading
        }
    }
    fun step(by: Int) {
        browsed = CalendarRules.browse(browsed, by, shown.today, shown.from, shown.to, selectedDay)
    }
    val actions = listOf(
        text(R.string.calendar_day_before) to -1, text(R.string.calendar_day_after) to 1,
        text(R.string.calendar_week_before) to -7, text(R.string.calendar_week_after) to 7,
    ).map { (label, by) ->
        CustomAccessibilityAction(label) {
            step(by)
            true
        }
    }
    val label = text(R.string.calendar_reading_by_day)
    val openLabel = text(R.string.calendar_open_day)
    val select by rememberUpdatedState(onSelect)

    Box(
        modifier
            .testTag("calendar.heatmap")
            .onGloballyPositioned { frame.heatmap = it }
            .clearAndSetSemantics {
                contentDescription = label
                stateDescription = browsedWords ?: summary
                customActions = actions
                val day = browsed
                if (day != null && day <= shown.today) {
                    onClick(openLabel) {
                        select(day)
                        true
                    }
                }
            },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                if (total > 0) text(R.string.calendar_total_in, words.total(total), period) else text(R.string.calendar_none_in, period),
                color = Theme.mutedForeground, style = Type.caption,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                WeekdayLabels(cell, gap, labelHeight)
                Column(Modifier.horizontalScroll(scroll).padding(end = 1.dp), Arrangement.spacedBy(gap)) {
                    MonthLabels(weeks, words, step, gap, labelHeight)
                    val width = step * weeks.size - gap
                    Canvas(
                        Modifier
                            .size(width.coerceAtLeast(0.dp), step * 7 - gap)
                            .onGloballyPositioned { frame.grid = it }
                            .pointerInput(weeks, stepPx, shown.today) {
                                scrub(
                                    tapped = { point ->
                                        CalendarLayout.heatmapDay(point.x, point.y, weeks, stepPx)?.takeIf { it <= shown.today }?.let { select(it) }
                                    },
                                    held = { point ->
                                        if (point == null) {
                                            held = null
                                        } else {
                                            // On a blank square, or past the grid, the last day stays.
                                            val day = CalendarLayout.heatmapDay(point.x, point.y, weeks, stepPx)
                                            if (day != null && day != held) {
                                                haptics.performHapticFeedback(if (held == null) HapticFeedbackType.LongPress else HapticFeedbackType.SegmentFrequentTick)
                                                held = day
                                            }
                                        }
                                    },
                                )
                            },
                    ) {
                        val radius = CornerRadius(2.dp.toPx())
                        val stroke = 1.5.dp.toPx()
                        for ((col, week) in weeks.withIndex()) {
                            for (row in 0 until 7) {
                                val day = week[row] ?: continue
                                val origin = Offset(col * stepPx, row * stepPx)
                                val alpha = if (day > shown.today) 0.5f else 1f
                                drawRoundRect(shades[level(byDay[day] ?: 0)], origin, Size(cellPx, cellPx), radius, alpha = alpha)
                                if (day == selectedDay || day == held || day == browsed) {
                                    val inset = stroke / 2
                                    drawRoundRect(
                                        outline, Offset(origin.x + inset, origin.y + inset), Size(cellPx - stroke, cellPx - stroke), radius,
                                        Stroke(stroke), alpha = alpha,
                                    )
                                }
                            }
                        }
                    }
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                Spacer(Modifier.weight(1f))
                Text(text(R.string.calendar_less), color = Theme.mutedForeground, style = Type.caption)
                for (shade in shades) Box(Modifier.size(10.dp).background(shade, RoundedCornerShape(2.dp)))
                Text(text(R.string.calendar_more), color = Theme.mutedForeground, style = Type.caption)
            }
        }
        // Over everything, so the tooltip covers the squares around the one held.
        val tipDay = held ?: browsed
        if (tipDay != null) {
            val col = weeks.indexOfFirst { tipDay in it }
            if (col >= 0) {
                val row = weeks[col].indexOf(tipDay)
                val time = CalendarRules.dayTime(shown.days, tipDay)
                TooltipPlacement(frame, col * stepPx, row * stepPx, cellPx, with(density) { 6.dp.toPx() }, Modifier.matchParentSize()) {
                    HeatmapTooltip(tipDay, future = tipDay > shown.today, time, words)
                }
            }
        }
    }
}

/**
 * A tap, and a press and hold that reports where the finger is until it
 * lifts (null). While held, the pointer's moves are consumed, so the
 * heatmap's own scroll and the page's stay put; a swipe before the hold
 * begins scrolls them as usual.
 */
private suspend fun PointerInputScope.scrub(tapped: (Offset) -> Unit, held: (Offset?) -> Unit) {
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false)
        var tap: Offset? = null
        val ended = withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
            while (true) {
                val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                // A scroll took it, or the finger moved before the hold.
                if (change.isConsumed || (change.position - down.position).getDistance() > viewConfiguration.touchSlop) break
                if (!change.pressed) {
                    tap = change.position
                    break
                }
            }
            true
        }
        tap?.let(tapped)
        if (ended != null) return@awaitEachGesture
        // Held past the timeout without moving.
        try {
            held(down.position)
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                val change = event.changes.firstOrNull { it.id == down.id } ?: break
                change.consume()
                if (!change.pressed) break
                held(change.position)
            }
        } finally {
            held(null)
        }
    }
}

/** Where the heatmap and its grid sit, read as a tooltip is placed. */
private class GridFrame {
    var heatmap: LayoutCoordinates? = null
    var grid: LayoutCoordinates? = null
}

/**
 * Places its content, a tooltip, by the square at (x, y) in the grid, inside
 * the heatmap (CalendarLayout.tooltipOrigin).
 */
@Composable
private fun TooltipPlacement(frame: GridFrame, x: Float, y: Float, cell: Float, gap: Float, modifier: Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier) { measurables, constraints ->
        val placeable = measurables.first().measure(Constraints())
        layout(constraints.maxWidth, constraints.maxHeight) {
            val heatmap = frame.heatmap
            val grid = frame.grid
            val origin = if (heatmap != null && grid != null && heatmap.isAttached && grid.isAttached) heatmap.localPositionOf(grid, Offset.Zero) else Offset.Zero
            val anchor = CalendarLayout.Box(origin.x + x, origin.y + y, cell, cell)
            val bounds = CalendarLayout.Box(0f, 0f, constraints.maxWidth.toFloat(), constraints.maxHeight.toFloat())
            val (left, top) = CalendarLayout.tooltipOrigin(placeable.width.toFloat(), placeable.height.toFloat(), anchor, bounds, gap)
            placeable.place(left.roundToInt(), top.roundToInt())
        }
    }
}

/**
 * A day's tooltip on the heatmap, in the look of Reading Stats' chart
 * tooltips: its time in bold, the day, and its reading and listening.
 */
@Composable
private fun HeatmapTooltip(day: String, future: Boolean, time: CalendarRules.DayTime, words: CalendarText) {
    val shape = RoundedCornerShape(8.dp)
    Column(
        Modifier
            .shadow(6.dp, shape, ambientColor = Color.Black.copy(alpha = 0.12f), spotColor = Color.Black.copy(alpha = 0.12f))
            .background(Theme.card, shape)
            .border(1.dp, Theme.border, shape)
            .padding(horizontal = 10.dp, vertical = 8.dp)
            .width(IntrinsicSize.Max),
        Arrangement.spacedBy(2.dp),
    ) {
        val heading = Type.subheadline.semibold.tabular
        if (future) {
            Text(words.longDay(day), color = Theme.foreground, style = heading)
        } else {
            Text(if (time.total > 0) Format.duration(time.total.toDouble()) else text(R.string.calendar_no_reading), color = Theme.foreground, style = heading)
            Text(words.longDay(day), color = Theme.mutedForeground, style = Type.caption)
            if (time.reading > 0 && time.listening > 0) {
                Column(Modifier.padding(top = 4.dp), Arrangement.spacedBy(2.dp)) {
                    TooltipSeries(CalendarColors.reading, text(R.string.calendar_reading), time.reading)
                    TooltipSeries(CalendarColors.listening, text(R.string.listening), time.listening)
                }
            }
        }
    }
}

@Composable
private fun TooltipSeries(color: Color, label: String, seconds: Long) {
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(8.dp).background(color, RoundedCornerShape(2.dp)))
        Text(label, Modifier.weight(1f).padding(end = 12.dp), Theme.mutedForeground, style = Type.caption, maxLines = 1)
        Text(Format.duration(seconds.toDouble()), color = Theme.mutedForeground, style = Type.caption.tabular, maxLines = 1)
    }
}

/** Mon, Wed, and Fri beside the grid's rows, Sunday first. */
@Composable
private fun WeekdayLabels(cell: Dp, gap: Dp, labelHeight: Dp) {
    val locale = LocalConfiguration.current.locales[0]
    Column(verticalArrangement = Arrangement.spacedBy(gap)) {
        // The month labels' row.
        Spacer(Modifier.height(labelHeight))
        for (row in 0 until 7) {
            Box(Modifier.height(cell), Alignment.CenterStart) {
                if (row % 2 == 1) {
                    Text(weekday(row).getDisplayName(TextStyle.SHORT_STANDALONE, locale), color = Theme.mutedForeground, style = Type.geist(10.sp), maxLines = 1, softWrap = false)
                }
            }
        }
    }
}

/** The weekday of a row or column, Sunday first. */
internal fun weekday(index: Int): DayOfWeek = DayOfWeek.SUNDAY.plus(index.toLong())

/** Each month's short name over the week it starts in. */
@Composable
private fun MonthLabels(weeks: List<List<String?>>, words: CalendarText, step: Dp, gap: Dp, labelHeight: Dp) {
    val labels = remember(weeks) { CalendarRules.monthLabels(weeks) }
    Box(Modifier.width((step * weeks.size - gap).coerceAtLeast(0.dp)).height(labelHeight)) {
        for ((col, month) in labels) {
            Text(
                words.shortMonth(month), Modifier.offset(x = step * col).wrapContentWidth(Alignment.Start, unbounded = true),
                color = Theme.mutedForeground, style = Type.geist(10.sp), maxLines = 1, softWrap = false,
            )
        }
    }
}
