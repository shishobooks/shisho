package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.HistoryDays
import com.shishobooks.shisho.core.HistoryEntry
import com.shishobooks.shisho.core.HistoryRules
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.StatsFinishedCount
import com.shishobooks.shisho.core.StatsFinishedFilter
import com.shishobooks.shisho.core.statsFinished
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/**
 * The finished Books a Reading Stats breakdown row counts, as the web's
 * Finished section lists them for a filter chip: each finish in the range,
 * rereads apart, the latest first, from the device's own copy.
 */
@Composable
fun StatsFinishedScreen(filter: StatsFinishedFilter, year: Int?) {
    val model = LocalModel.current
    val resources = resources()
    val entries by observed("finished", filter, year) { statsFinished(it, year, filter) }
    PushedPage(resources.finishedTitle(filter)) {
        val shown = entries
        Box(Modifier.fillMaxSize(), Alignment.TopCenter) {
            // A list even when empty, so it can still be pulled to refresh.
            LazyColumn(
                Modifier.testTag("stats.finishedPage").widthIn(max = 680.dp).fillMaxSize(),
                contentPadding = PaddingValues(start = PageMargin, end = PageMargin, bottom = 32.dp),
            ) {
                item("summary") {
                    Column(
                        Modifier.testTag("stats.finishedPage.summary").fillMaxWidth().padding(vertical = 4.dp).semantics(mergeDescendants = true) {},
                        Arrangement.spacedBy(4.dp),
                    ) {
                        Text(resources.finishedRange(year), color = Theme.mutedForeground, style = Type.subheadline)
                        if (shown != null) Text(resources.finishedCount(StatsFinishedCount.of(shown)), style = Type.footnote.medium.tabular)
                    }
                }
                if (shown != null && shown.isEmpty()) {
                    item("empty") { EmptyNotice(text(R.string.stats_finished_none), Lucide.History, message = text(R.string.stats_finished_none_message)) }
                }
                items(shown.orEmpty(), key = { it.id }) { entry ->
                    Column {
                        FinishedRow(entry, Modifier.testTag("stats.finishedPage.row"), entry.book?.let { book -> { model.push(Route.Book(book.id)) } })
                        Hairline()
                    }
                }
            }
        }
    }
}

/**
 * A Read-through as Reading History lists it: its cover, title, and authors,
 * how it went and when, and a mark while it isn't synced. Read as one, with
 * onClick its action when it has one.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FinishedRow(entry: HistoryEntry, modifier: Modifier, onClick: (() -> Unit)?) {
    val resources = resources()
    val title = entry.title ?: text(R.string.unknown_book)
    val outcome = resources.outcome(entry)
    val days = resources.days(HistoryRules.days(entry))
    val spoken = listOf(title, entry.authors, outcome, days, if (entry.pending) text(R.string.not_synced_yet) else "")
        .filter(String::isNotEmpty).joinToString(", ")
    Row(
        modifier
            .then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
            .clearAndSetSemantics {
                contentDescription = spoken
                if (onClick != null) {
                    role = Role.Button
                    onClick {
                        onClick()
                        true
                    }
                }
            }
            .fillMaxWidth()
            .heightIn(min = 70.dp)
            .padding(vertical = 8.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        val book = entry.book
        if (book != null) {
            Cover(book, 44.dp)
        } else {
            Box(Modifier.size(44.dp, 66.dp).background(Theme.muted, RoundedCornerShape(4.dp)))
        }
        Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
            Text(title, style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (entry.authors.isNotEmpty()) OneLine(entry.authors, color = Theme.mutedForeground, style = Type.footnote)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(2.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                Text(outcome, color = statusColor(HistoryRules.status(entry)), style = Type.caption.semibold)
                Text(days, color = Theme.mutedForeground, style = Type.caption)
                if (entry.pending) Icon(Lucide.CloudUpload, 13.dp, tint = Theme.mutedForeground)
            }
        }
    }
}

// Words

/** The page's title: the Genre, Tag, or Author, or the Rating in stars. */
private fun Resources.finishedTitle(filter: StatsFinishedFilter): String = when (filter) {
    is StatsFinishedFilter.Genre -> filter.name
    is StatsFinishedFilter.Tag -> filter.name
    is StatsFinishedFilter.Author -> filter.name
    is StatsFinishedFilter.Rating -> stars(filter.stars)
}

private fun Resources.finishedRange(year: Int?): String =
    year?.let { getString(R.string.stats_finished_in, it.toString()) } ?: getString(R.string.stats_finished_all_time)

/** "2 books", or "2 books · 3 finishes" when a Book was finished more than once. */
private fun Resources.finishedCount(count: StatsFinishedCount): String {
    val books = books(count.books.toLong())
    val finishes = count.finishes ?: return books
    return "$books · ${getQuantityString(R.plurals.stats_finishes, finishes, grouped(finishes.toLong()))}"
}

/** How a Read-through went, as the web's `readThroughOutcomeLabel`. */
private fun Resources.outcome(entry: HistoryEntry): String = getString(
    when (entry.outcome) {
        "underway" -> if (entry.paused) R.string.status_paused else R.string.history_reading
        "finished" -> R.string.finished
        else -> R.string.status_did_not_finish
    },
)

/** A Read-through's days, as the web's `readThroughDatesLabel`. */
private fun Resources.days(days: HistoryDays): String = when (days) {
    is HistoryDays.Started -> getString(R.string.history_started, day(days.begin))
    HistoryDays.StartUnknown -> getString(R.string.history_start_unknown)
    is HistoryDays.Between -> getString(R.string.history_between, day(days.begin), day(days.end))
    is HistoryDays.Ended -> getString(R.string.history_ended_start_unknown, day(days.end))
    is HistoryDays.StartedEndUnknown -> getString(R.string.history_started_end_unknown, day(days.begin))
    HistoryDays.Unknown -> getString(R.string.history_dates_unknown)
}

/** A day as the web formats it, such as "Mar 1, 2026". */
private fun day(day: LocalDate): String = DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).format(day)
