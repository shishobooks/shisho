package com.shishobooks.shisho.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.CalendarDayDetail
import com.shishobooks.shisho.core.CalendarLayout
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.Route
import java.time.ZoneId
import java.time.ZoneOffset

/** One day's Reading Sessions and finishes, under the calendar. */
@Composable
internal fun DayDetail(
    day: String, detail: CalendarDayDetail?, waiting: Boolean, deviceOnly: Boolean, colors: Map<String, String>, books: Map<Long, BookSummary>,
    onClose: () -> Unit,
) {
    val words = rememberCalendarText()
    val response = detail?.response?.takeIf { it.day == day }
    Column(Modifier.testTag("calendar.detail"), Arrangement.spacedBy(12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                Text(words.longDay(day), Modifier.semantics { heading() }, style = Type.subheadline.semibold)
                val total = response?.sessions?.sumOf { it.seconds } ?: 0
                if (total > 0) Text(text(R.string.calendar_day_total, Format.duration(total.toDouble())), color = Theme.mutedForeground, style = Type.caption)
            }
            val close = text(R.string.calendar_close_day)
            IconButton(onClose, Modifier.testTag("calendar.detail.close")) {
                Box(Modifier.semantics { contentDescription = close }) { Icon(Lucide.X, 16.dp, tint = Theme.mutedForeground) }
            }
        }
        when {
            response != null -> {
                val zone = remember(response.timeZone) { runCatching { ZoneId.of(response.timeZone) }.getOrDefault(ZoneOffset.UTC) }
                val lanes = remember(response, zone) { CalendarLayout.dayLanes(response.sessions, day, zone) }
                val timed = remember(lanes) { CalendarLayout.timedLanes(lanes) }
                if (deviceOnly) DeviceOnlyNote()
                if (response.sessions.isEmpty() && response.finished.isEmpty()) {
                    Text(text(R.string.calendar_nothing_on_day), color = Theme.mutedForeground, style = Type.subheadline)
                } else {
                    if (response.finished.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            val notSynced = text(R.string.not_synced_yet)
                            for (ref in response.finished) {
                                val pending = ref.key in detail.pendingFinished
                                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                                    Text(
                                        text(R.string.finished), Modifier.semantics { if (pending) stateDescription = notSynced },
                                        Theme.mutedForeground, style = Type.caption,
                                    )
                                    BookName(ref, colors, books, words, Modifier.weight(1f, fill = false))
                                    if (pending) PendingMark()
                                }
                            }
                        }
                    }
                    if (lanes.isNotEmpty()) {
                        if (timed.isNotEmpty()) DayTimeline(timed, colors, words)
                        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            for (lane in lanes) LaneCard(lane, day, zone, detail.pendingSessions, colors, books, words)
                        }
                    }
                }
            }
            waiting -> CalendarSpinner(60.dp)
            else -> Text(
                text(R.string.calendar_day_unavailable), Modifier.testTag("calendar.dayUnavailable"), Theme.mutedForeground, style = Type.subheadline,
            )
        }
    }
}

@Composable
private fun LaneCard(
    lane: CalendarLayout.DayLane, day: String, zone: ZoneId, pending: Set<Long>, colors: Map<String, String>, books: Map<Long, BookSummary>,
    words: CalendarText,
) {
    val shape = RoundedCornerShape(6.dp)
    Column(Modifier.fillMaxWidth().border(1.dp, Theme.border, shape)) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            BookName(lane.book, colors, books, words, Modifier.weight(1f))
            Text(Format.duration(lane.seconds.toDouble()), color = Theme.mutedForeground, style = Type.caption.tabular)
        }
        for (placed in lane.sessions) {
            Hairline()
            SessionRow(placed.session, day, zone, placed.session.id in pending, words)
        }
    }
}

/**
 * A Session's times, time on the day, progress, pace, and where it was read,
 * marked when it's this device's and not synced yet. One that knows only its
 * day shows no times.
 */
@Composable
private fun SessionRow(session: StatsDaySession, day: String, zone: ZoneId, pending: Boolean, words: CalendarText) {
    val fromTo = text(R.string.from_to, words.time(session.startedAt, day, zone), words.time(session.endedAt, day, zone))
    val shown = CalendarLayout.sessionLine(
        session, fromTo,
        listOfNotNull(Format.duration(session.seconds.toDouble()), words.progress(session), words.pace(session), words.source(session)),
    )
    val notSynced = text(R.string.not_synced_yet)
    Row(
        Modifier
            // A Session not synced yet has no id on the server; its own is
            // negative, so it's named apart.
            .testTag(if (pending) "calendar.session.pending.${-session.id}" else "calendar.session.${session.id}")
            .clearAndSetSemantics {
                contentDescription = shown
                if (pending) stateDescription = notSynced
            }
            .fillMaxWidth()
            .padding(start = 30.dp, end = 12.dp, top = 6.dp, bottom = 6.dp),
        Arrangement.spacedBy(6.dp),
    ) {
        Text(shown, Modifier.weight(1f), Theme.mutedForeground, style = Type.caption)
        if (pending) PendingMark(Modifier.padding(top = 1.dp))
    }
}

/**
 * A Book's swatch and title, opening its page when it's in the catalog, and
 * why it can't when it was removed or is out of reach.
 */
@Composable
private fun BookName(ref: StatsBookRef, colors: Map<String, String>, books: Map<Long, BookSummary>, words: CalendarText, modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val summary = ref.bookId?.let(books::get)
    val title = words.title(ref)
    Row(modifier, Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
        Box(Modifier.size(10.dp).drawBehind { drawRoundRect(bookColor(colors, ref.key), cornerRadius = CornerRadius(2.dp.toPx())) })
        val style = Type.subheadline.medium
        val badge = when {
            ref.removed && ref.title.isNotEmpty() -> text(R.string.calendar_unlinked)
            !ref.removed && ref.bookId == null -> text(R.string.calendar_no_access)
            else -> null
        }
        val titleModifier = Modifier.weight(1f, fill = false)
        if (summary != null) {
            Text(
                title,
                titleModifier
                    .testTag("calendar.book.${summary.id}")
                    .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null) { model.push(Route.Book(summary)) }
                    .heightIn(min = 44.dp)
                    .wrapContentHeight(Alignment.CenterVertically),
                Theme.foreground, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
        } else {
            Text(
                title, titleModifier.heightIn(min = 28.dp).wrapContentHeight(Alignment.CenterVertically), Theme.foreground, style = style, maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (badge != null) {
            Text(
                badge, Modifier.border(1.dp, Theme.border, CircleShape).padding(horizontal = 6.dp, vertical = 2.dp), Theme.mutedForeground,
                style = Type.geist(11.sp), maxLines = 1, softWrap = false,
            )
        }
    }
}

/**
 * A day as a 24-hour strip, a line per Book with a block for each Session at
 * the time of day it ran. It's drawn for sighted readers; the list under it
 * carries every Session's times.
 */
@Composable
private fun DayTimeline(lanes: List<CalendarLayout.DayLane>, colors: Map<String, String>, words: CalendarText) {
    val labelHeight = with(LocalDensity.current) { 14.sp.toDp() }
    val muted = Theme.muted.copy(alpha = 0.4f)
    val line = Theme.border
    Column(Modifier.fillMaxWidth().clearAndSetSemantics {}, Arrangement.spacedBy(4.dp)) {
        BoxWithConstraints(Modifier.fillMaxWidth().height(labelHeight)) {
            for (hour in listOf(0, 6, 12, 18, 24)) {
                val align = when (hour) {
                    0 -> TextAlign.Start
                    24 -> TextAlign.End
                    else -> TextAlign.Center
                }
                val shift = when (hour) {
                    0 -> 0.dp
                    24 -> 60.dp
                    else -> 30.dp
                }
                Text(
                    words.hour(hour), Modifier.offset(maxWidth * hour / 24 - shift).width(60.dp), Theme.mutedForeground,
                    style = Type.geist(10.sp), maxLines = 1, softWrap = false, textAlign = align,
                )
            }
        }
        Column(
            Modifier
                .fillMaxWidth()
                .drawBehind {
                    for (hour in 0..24 step 3) {
                        val x = minOf(size.width - 1.dp.toPx(), size.width * hour / 24)
                        drawRect(line, Offset(x, 0f), Size(1.dp.toPx(), size.height))
                    }
                }
                .padding(vertical = 4.dp),
            Arrangement.spacedBy(6.dp),
        ) {
            for (lane in lanes) {
                val color = bookColor(colors, lane.book.key)
                Canvas(Modifier.fillMaxWidth().height(12.dp)) {
                    val radius = CornerRadius(2.dp.toPx())
                    drawRoundRect(muted, cornerRadius = radius)
                    for (placed in lane.sessions) {
                        val x = size.width * (placed.from / CalendarLayout.MINUTES_IN_DAY).toFloat()
                        val width = maxOf(3.dp.toPx(), size.width * ((placed.to - placed.from) / CalendarLayout.MINUTES_IN_DAY).toFloat())
                        drawRoundRect(color, Offset(x, 0f), Size(width, size.height), radius)
                    }
                }
            }
        }
    }
}
