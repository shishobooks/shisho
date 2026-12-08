package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsPeriod
import com.shishobooks.shisho.core.ChartTicks
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.StatsLayout
import java.text.NumberFormat
import java.time.Month
import java.time.format.TextStyle as DateStyle
import java.util.Locale

// The web draws these charts too, in app/components/library/ReadingStatsSections.tsx,
// and the iOS app in ReadingStatsView.swift, with the same titles, notes,
// and colors.

/**
 * The colors every chart and bar is drawn in, the web's `--chart-series-1`
 * to `-3` in `app/index.css`: reading in the first, purple, and listening in
 * the second, magenta. `app/utils/appParity.test.ts` checks Theme's copies
 * match the web's.
 */
object StatsColors {
    val reading: Color @Composable get() = Theme.chartSeries1
    val listening: Color @Composable get() = Theme.chartSeries2
}

/** Books finished in each month or year. */
@Composable
fun FinishedChart(periods: List<StatsPeriod>) {
    val resources = resources()
    // A step more when the busiest period is exactly a tick, so its bar
    // never reaches the top, as the web's chart has it.
    val ticks = ChartTicks.roomy((periods.maxOfOrNull { it.finished } ?: 0L).toDouble())
    val reading = StatsColors.reading
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        ChartTotal(booksCount(periods.sumOf { it.finished }.toInt()), chartHint(periods))
        BarChart(
            periods, listOf(reading), ticks, { grouped(it.toLong()) },
            spoken = text(R.string.stats_books_finished), corner = 3.dp,
            values = { listOf(it.finished.toDouble()) },
            describe = { resources.getString(R.string.stats_period_value, resources.periodTitle(it), resources.books(it.finished)) },
        ) { period ->
            ChartTooltip(resources.books(period.finished), resources.periodTitle(period))
        }
    }
}

/**
 * Reading and listening time in each month or year, listening stacked on
 * reading, on an axis of round hours, or minutes when no period reaches an
 * hour, as the web's.
 */
@Composable
fun TimeChart(periods: List<StatsPeriod>) {
    val resources = resources()
    val axis = ChartTicks.duration((periods.maxOfOrNull { it.readingSeconds + it.listeningSeconds } ?: 0L).toDouble(), roomy = true)
    val colors = listOf(StatsColors.reading, StatsColors.listening)
    val reading = periods.sumOf { it.readingSeconds }
    val listening = periods.sumOf { it.listeningSeconds }
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        // The range's total, with its reading and listening, which double
        // as the chart's legend.
        ChartTotal(Format.duration((reading + listening).toDouble()), chartHint(periods)) {
            Row(Modifier.padding(vertical = 2.dp), Arrangement.spacedBy(12.dp)) {
                SeriesTotal(colors[0], "${text(R.string.stats_reading)} ${Format.duration(reading.toDouble())}")
                SeriesTotal(colors[1], "${text(R.string.listening)} ${Format.duration(listening.toDouble())}")
            }
        }
        BarChart(
            periods, colors, axis.ticks, axis::label,
            spoken = text(R.string.stats_time_chart_spoken),
            values = { listOf(it.readingSeconds / axis.unit, it.listeningSeconds / axis.unit) },
            describe = {
                resources.getString(
                    R.string.stats_period_time, resources.periodTitle(it),
                    Format.duration(it.readingSeconds.toDouble()), Format.duration(it.listeningSeconds.toDouble()),
                )
            },
        ) { period ->
            ChartTooltip(Format.duration((period.readingSeconds + period.listeningSeconds).toDouble()), resources.periodTitle(period)) {
                TooltipSeries(colors[0], text(R.string.stats_reading), Format.duration(period.readingSeconds.toDouble()))
                TooltipSeries(colors[1], text(R.string.listening), Format.duration(period.listeningSeconds.toDouble()))
            }
        }
    }
}

@Composable
private fun SeriesTotal(color: Color, label: String) {
    Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
        Swatch(color)
        Text(label, color = Theme.mutedForeground, style = Type.caption.tabular)
    }
}

/** A series' small square, as the web's legends draw it. */
@Composable
fun Swatch(color: Color) {
    Box(Modifier.size(8.dp).background(color, RoundedCornerShape(2.dp)))
}

/** How a chart's total says it can be scrubbed. */
@Composable
private fun chartHint(periods: List<StatsPeriod>): String =
    text(if (periods.firstOrNull()?.month != null) R.string.stats_hint_month else R.string.stats_hint_year)

/**
 * The range's total above a chart. It stays put while the chart is
 * scrubbed; each period's own figures show in a tooltip over the chart.
 */
@Composable
private fun ChartTotal(heading: String, hint: String, detail: @Composable () -> Unit = {}) {
    Column(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, Arrangement.spacedBy(2.dp)) {
        Text(heading, style = Type.title3.semibold.tabular)
        detail()
        Text(hint, color = Theme.mutedForeground, style = Type.caption)
    }
}

/**
 * A tooltip over a chart or the Calendar's heatmap, as the web's: the
 * figure in bold, what it's of, and its breakdown into [TooltipSeries], at
 * its own size.
 */
@Composable
fun ChartTooltip(heading: String, title: String?, series: (@Composable ColumnScope.() -> Unit)? = null) {
    val shadow = Color.Black.copy(alpha = 0.12f)
    Column(
        Modifier
            .width(IntrinsicSize.Max)
            .shadow(6.dp, Theme.shape, ambientColor = shadow, spotColor = shadow)
            .background(Theme.card, Theme.shape)
            .border(1.dp, Theme.border, Theme.shape)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        Arrangement.spacedBy(2.dp),
    ) {
        Text(heading, color = Theme.foreground, style = Type.subheadline.semibold.tabular)
        if (title != null) Text(title, color = Theme.mutedForeground, style = Type.caption)
        if (series != null) Column(Modifier.padding(top = 2.dp), Arrangement.spacedBy(2.dp)) { series() }
    }
}

/** One row of a tooltip's breakdown, as the web's `TooltipSeries`. */
@Composable
fun TooltipSeries(color: Color, label: String, value: String) {
    Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
        Swatch(color)
        Text(label, color = Theme.mutedForeground, style = Type.caption, maxLines = 1)
        Spacer(Modifier.weight(1f).widthIn(min = 12.dp))
        Text(value, color = Theme.mutedForeground, style = Type.caption.tabular, maxLines = 1)
    }
}

/**
 * A bar for each period, its values stacked from the bottom in colors' order,
 * on ticks from 0, labeled by tickLabel. Pressing and holding picks the
 * period under the finger, with its tooltip beside the column, until the
 * finger lifts, as hovering does on the web; a swipe that doesn't hold first
 * still scrolls the page. TalkBack reads every period, and its actions step
 * through them, tooltip and all.
 */
@Composable
private fun BarChart(
    periods: List<StatsPeriod>, colors: List<Color>, ticks: List<Double>, tickLabel: (Double) -> String,
    spoken: String, values: (StatsPeriod) -> List<Double>, describe: (StatsPeriod) -> String,
    corner: androidx.compose.ui.unit.Dp = 0.dp, tooltip: @Composable (StatsPeriod) -> Unit,
) {
    val resources = resources()
    val density = LocalDensity.current
    val haptics = LocalHapticFeedback.current
    var selected by remember(periods) { mutableStateOf<Int?>(null) }
    val measurer = rememberTextMeasurer()
    // Twelve names share the chart's width, so they stop growing before
    // they run into each other.
    val scale = density.fontScale.coerceAtMost(1.3f)
    val axisStyle = Type.caption2.copy(fontSize = fixed(10.dp * scale), color = Theme.mutedForeground)
    val tickLabels = remember(ticks, axisStyle) { ticks.map { measurer.measure(tickLabel(it), axisStyle) } }
    val periodLabels = remember(periods, axisStyle) { periods.map { measurer.measure(resources.periodLabel(it), axisStyle) } }
    val gap = with(density) { 6.dp.toPx() }
    val labelHeight = tickLabels.maxOf { it.size.height }.toFloat()
    // The plot: right of the ticks' labels, above the periods' names.
    val plotStart = tickLabels.maxOf { it.size.width } + gap
    val plotTop = labelHeight / 2
    val top = ticks.last()
    val highlight = Theme.secondary
    val grid = Theme.border
    val byMonth = periods.firstOrNull()?.month != null
    val step = { by: Int ->
        selected = StatsLayout.step(selected, by, periods.size)
        true
    }
    Layout(
        content = {
            Canvas(Modifier) {
                val plotBottom = size.height - labelHeight - gap
                val plotWidth = size.width - plotStart
                val band = plotWidth / periods.size
                fun y(value: Double) = plotBottom - ((value / top) * (plotBottom - plotTop)).toFloat()
                // Behind the bars, so the bars show through it.
                selected?.let { drawRect(highlight, Offset(plotStart + band * it, plotTop), Size(band, plotBottom - plotTop)) }
                ticks.forEachIndexed { index, tick ->
                    val at = y(tick)
                    drawLine(grid, Offset(plotStart, at), Offset(size.width, at), 1.dp.toPx())
                    val label = tickLabels[index]
                    drawText(label, topLeft = Offset(plotStart - gap - label.size.width, at - label.size.height / 2))
                }
                val barWidth = band * 0.62f
                periods.forEachIndexed { index, period ->
                    val left = plotStart + band * index + (band - barWidth) / 2
                    var base = 0.0
                    values(period).forEachIndexed { part, value ->
                        if (value > 0) {
                            val from = y(base)
                            val to = y(base + value)
                            if (corner > 0.dp) {
                                drawRoundRect(colors[part], Offset(left, to), Size(barWidth, from - to), CornerRadius(corner.toPx()))
                            } else {
                                drawRect(colors[part], Offset(left, to), Size(barWidth, from - to))
                            }
                        }
                        base += value
                    }
                    if (StatsLayout.labelsPeriod(index, periods.size)) {
                        val label = periodLabels[index]
                        drawText(label, topLeft = Offset(plotStart + band * index + (band - label.size.width) / 2, plotBottom + gap))
                    }
                }
            }
            selected?.let { periods.getOrNull(it) }?.let { tooltip(it) }
        },
        modifier = Modifier
            .fillMaxWidth()
            .height(180.dp)
            .clearAndSetSemantics {
                contentDescription = spoken
                stateDescription = selected?.let { periods.getOrNull(it) }?.let(describe) ?: periods.joinToString(", ") { describe(it) }
                customActions = listOf(
                    CustomAccessibilityAction(resources.getString(if (byMonth) R.string.stats_next_month else R.string.stats_next_year)) { step(1) },
                    CustomAccessibilityAction(resources.getString(if (byMonth) R.string.stats_previous_month else R.string.stats_previous_year)) { step(-1) },
                )
            }
            .pointerInput(periods, plotStart) {
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    // A hold, not a tap or the start of a scroll.
                    var letGo = false
                    withTimeoutOrNull(HOLD_MILLIS) {
                        while (!letGo) {
                            val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id }
                            letGo = change == null || !change.pressed || change.isConsumed ||
                                (change.position - down.position).getDistance() > viewConfiguration.touchSlop
                        }
                    }
                    if (letGo) return@awaitEachGesture
                    fun pick(x: Float) {
                        val index = StatsLayout.periodAt(x - plotStart, size.width - plotStart, periods.size)
                        if (index != selected) {
                            // A firm buzz as the hold takes, then a tick at each
                            // period, which every phone plays: many leave out
                            // Android 14's segment ticks.
                            haptics.performHapticFeedback(if (selected == null) HapticFeedbackType.LongPress else HapticFeedbackType.TextHandleMove)
                            selected = index
                        }
                    }
                    // Cleared however the hold ends, even when the chart
                    // changes under it, so the next hold starts afresh.
                    try {
                        pick(down.position.x)
                        // The page stays put while the finger scrubs.
                        while (true) {
                            val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                            if (!change.pressed) break
                            change.consume()
                            pick(change.position.x)
                        }
                    } finally {
                        selected = null
                    }
                }
            },
    ) { measurables, constraints ->
        val width = constraints.maxWidth
        val height = constraints.maxHeight
        val canvas = measurables[0].measure(Constraints.fixed(width, height))
        val tip = measurables.getOrNull(1)?.measure(Constraints(maxWidth = width))
        layout(width, height) {
            canvas.place(0, 0)
            val index = selected
            if (tip != null && index != null) {
                val x = StatsLayout.tooltipX(index, periods.size, plotStart, width - plotStart, tip.width.toFloat(), width.toFloat(), 2.dp.toPx())
                tip.place(x.toInt(), plotTop.toInt())
            }
        }
    }
}

/** How long a finger rests on a chart, the Reading Calendar's heatmap included, before it scrubs, as iOS's hold. */
internal const val HOLD_MILLIS = 200L

/** A count with its thousands grouped, as "1,234". */
fun grouped(count: Long): String = NumberFormat.getIntegerInstance().format(count)

fun Resources.books(count: Long): String = getQuantityString(R.plurals.books, count.toInt(), count.toInt())

/** A period under its bar: "Mar", or "2026". */
fun Resources.periodLabel(period: StatsPeriod): String {
    val month = period.month ?: return period.year.toString()
    return Month.of(month.toInt().coerceIn(1, 12)).getDisplayName(DateStyle.SHORT_STANDALONE, configuration.locales[0] ?: Locale.getDefault())
}

/** A period with its year: "March 2026", or "2026". */
fun Resources.periodTitle(period: StatsPeriod): String {
    val month = period.month ?: return period.year.toString()
    val name = Month.of(month.toInt().coerceIn(1, 12)).getDisplayName(DateStyle.FULL_STANDALONE, configuration.locales[0] ?: Locale.getDefault())
    return "$name ${period.year}"
}
