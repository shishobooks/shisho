package com.shishobooks.shisho.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.BoxWithConstraintsScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import android.content.res.Resources
import android.icu.text.RelativeDateTimeFormatter
import android.text.format.DateUtils
import com.shishobooks.shisho.R
import com.shishobooks.shisho.api.shishoapp.StatsPace
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import com.shishobooks.shisho.api.shishoapp.StatsTotals
import com.shishobooks.shisho.core.BreakdownTotal
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.PaceRow
import com.shishobooks.shisho.core.Place
import com.shishobooks.shisho.core.PlaceName
import com.shishobooks.shisho.core.ReadingStats
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.StatsFinishedFilter
import com.shishobooks.shisho.core.StatsLayout
import com.shishobooks.shisho.core.StatsRules
import com.shishobooks.shisho.core.stats
import com.shishobooks.shisho.core.thisYear
import java.time.LocalDate
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// The web draws these sections too, in
// app/components/pages/ReadingStatsPage.tsx and
// app/components/library/ReadingStatsSections.tsx, and the iOS app in
// ReadingStatsView.swift, with the same titles, notes, and colors. A change
// to what a section shows or says changes all three;
// app/utils/appParity.test.ts fails until it does.

/** Reading Stats' two views. */
private enum class StatsView { Overview, Calendar }

/**
 * Reading Stats as the web shows them, for this year at first, another
 * year, or all time: from the copy last fetched, with reading on this device
 * the server hasn't counted yet laid over it, so an hour read on a plane
 * counts at once. Breakdowns by Book, pace, and words read catch up at the
 * next sync. The Calendar shows the same reading day by day.
 */
@Composable
fun ReadingStatsScreen() {
    val model = LocalModel.current
    // This year as the server dates reading (thisYear), the phone's own
    // before it's read.
    val currentYear = observed("thisYear") { thisYear(it) }.value ?: LocalDate.now().year
    // The range picked, null for all time, once one is.
    var picked by rememberSaveable { mutableStateOf(false) }
    var pickedYear by rememberSaveable { mutableStateOf<Int?>(null) }
    // The year shown, or null for all time. This year at first, as on the web.
    val year = if (picked) pickedYear else currentYear
    var view by rememberSaveable { mutableStateOf(StatsView.Overview) }
    val deviceId = model.session?.account?.deviceId.orEmpty()
    val found by observed("stats", year, deviceId) { Read(stats(it, year?.toLong(), deviceId)) }
    var loading by remember { mutableStateOf(false) }
    val connection = model.connection
    // A range never fetched is fetched now, when it can be, and again when
    // the connection comes back.
    LaunchedEffect(year, connection) {
        val store = model.session?.store ?: return@LaunchedEffect
        if (store.read { stats(it, year?.toLong(), deviceId) } != null) return@LaunchedEffect
        loading = connection == Connection.Online
        try {
            model.loadStats(year?.toLong())
        } finally {
            loading = false
        }
    }
    val shown = found?.value
    PushedPage(
        text(R.string.reading_stats),
        // The range is the Overview's; the Calendar has its own pickers.
        actions = { if (view == StatsView.Overview) RangePicker(year, StatsLayout.years(shown?.stats?.years.orEmpty(), currentYear, year)) {
            picked = true
            pickedYear = it
        } },
    ) {
        BoxWithConstraints(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
            val columns = if (maxWidth >= 600.dp) 3 else 2
            LazyColumn(
                Modifier.widthIn(max = 900.dp).fillMaxSize(),
                contentPadding = PaddingValues(start = PageMargin, end = PageMargin, bottom = 32.dp),
            ) {
                item("views") { ViewPicker(view) { view = it } }
                item("intro") {
                    val range = year?.toString() ?: text(R.string.stats_all_time_in_sentence)
                    Text(
                        if (view == StatsView.Calendar) text(R.string.stats_intro_calendar) else text(R.string.stats_intro, range),
                        Modifier.padding(top = 4.dp), Theme.mutedForeground, style = Type.subheadline,
                    )
                }
                if (view == StatsView.Calendar) {
                    item("calendar") { ReadingCalendarView() }
                } else {
                    overview(found, loading, year, columns)
                }
            }
        }
    }
}

private fun LazyListScope.overview(found: Read<ReadingStats>?, loading: Boolean, year: Int?, columns: Int) {
    // Nothing until the device's copy is first read.
    found ?: return
    val shown = found.value
    when {
        shown == null && loading -> item("loading") {
            Box(Modifier.fillMaxWidth().padding(top = 80.dp), Alignment.Center) { CircularProgressIndicator(color = Theme.primary) }
        }
        shown == null -> item("unavailable") {
            EmptyNotice(text(R.string.stats_unavailable), Lucide.ChartColumn, Modifier.testTag("stats.unavailable"), text(R.string.stats_unavailable_message))
        }
        !StatsRules.hasActivity(shown.stats) -> item("empty") {
            val title = year?.let { text(R.string.stats_empty_in, it.toString()) } ?: text(R.string.stats_empty)
            EmptyNotice(title, Lucide.ChartColumn, Modifier.testTag("stats.empty"), text(R.string.stats_empty_message))
        }
        else -> content(shown, year, columns)
    }
}

private fun LazyListScope.content(shown: ReadingStats, year: Int?, columns: Int) {
    val stats = shown.stats
    if (shown.unsyncedSeconds > 0) {
        item("unsynced") {
            Row(
                Modifier.testTag("stats.unsynced").padding(top = 8.dp).semantics(mergeDescendants = true) {},
                Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
            ) {
                Icon(Lucide.CloudUpload, 14.dp, tint = Theme.mutedForeground)
                Text(text(R.string.stats_unsynced, Format.duration(shown.unsyncedSeconds.toDouble())), color = Theme.mutedForeground, style = Type.footnote)
            }
        }
    }
    item("tiles") { StatTiles(stats.totals, columns, Modifier.padding(top = 16.dp)) }
    if (stats.periods.isNotEmpty()) {
        item("finishedChart") {
            StatsCard(text(if (year == null) R.string.stats_finished_by_year else R.string.stats_finished_by_month), Modifier.testTag("stats.finishedChart")) {
                FinishedChart(stats.periods)
            }
        }
        item("timeChart") {
            StatsCard(text(if (year == null) R.string.stats_time_by_year else R.string.stats_time_by_month), Modifier.testTag("stats.timeChart")) {
                TimeChart(stats.periods)
            }
        }
    }
    item("pace") { StatsCard(text(R.string.stats_pace)) { PaceList(StatsRules.pace(stats.pace)) } }
    item("places") {
        val deviceId = LocalModel.current.session?.account?.deviceId.orEmpty()
        StatsCard(text(R.string.stats_where_you_read), Modifier.testTag("stats.places")) { PlaceList(StatsRules.places(stats.places, deviceId)) }
    }
    breakdowns(stats, year)
    item("updated") {
        Text(text(R.string.stats_updated, ago(shown.fetchedAt)), Modifier.padding(top = 20.dp), Theme.mutedForeground, style = Type.caption)
    }
}

private fun LazyListScope.breakdowns(stats: StatsResponse, year: Int?) {
    val finished = stats.totals.finishedBooks
    item("genres") {
        StatsCard(text(R.string.stats_genres)) {
            CountList(
                finished, stats.genres.map { CountRow(it.name, it.books, Route.StatsFinished(StatsFinishedFilter.Genre(it.name), year)) },
                Noun(R.string.stats_noun_genres, R.plurals.stats_genres_count), emptyMessage = text(R.string.stats_no_genres), tag = "stats.genres",
            )
        }
    }
    item("tags") {
        StatsCard(text(R.string.stats_tags)) {
            CountList(
                finished, stats.tags.map { CountRow(it.name, it.books, Route.StatsFinished(StatsFinishedFilter.Tag(it.name), year)) },
                Noun(R.string.stats_noun_tags, R.plurals.stats_tags_count), emptyMessage = text(R.string.stats_no_tags), tag = "stats.tags",
            )
        }
    }
    item("authors") {
        StatsCard(text(R.string.stats_authors)) {
            CountList(
                finished, stats.authors.map { CountRow(it.name, it.books, Route.StatsFinished(StatsFinishedFilter.Author(it.name), year)) },
                Noun(R.string.stats_noun_authors, R.plurals.stats_authors_count), emptyMessage = text(R.string.stats_no_authors), tag = "stats.authors",
            )
        }
    }
    item("kinds") {
        // Kind opens nothing: the device can't tell which kind a finish was read as.
        val resources = resources()
        StatsCard(text(R.string.stats_kind)) {
            CountList(
                finished, stats.kinds.map { CountRow(resources.kindName(it.kind), it.books, null) },
                Noun(R.string.stats_noun_kinds, R.plurals.stats_kinds_count), emptyMessage = text(R.string.stats_no_finished), tag = "stats.kinds",
            )
        }
    }
    item("ratings") {
        val resources = resources()
        StatsCard(text(R.string.stats_ratings)) {
            CountList(
                finished,
                StatsLayout.ratings(stats.ratings).map {
                    CountRow(resources.stars(it.rating), it.books, Route.StatsFinished(StatsFinishedFilter.Rating(it.rating), year))
                },
                Noun(R.string.stats_noun_ratings, R.plurals.stats_ratings_count), emptyMessage = text(R.string.stats_no_ratings), tag = "stats.ratings",
            )
        }
    }
}

// Controls

/** Overview or Calendar, as iOS's segmented control picks them. */
@Composable
private fun ViewPicker(view: StatsView, pick: (StatsView) -> Unit) {
    val spoken = text(R.string.stats_view)
    SingleChoiceSegmentedButtonRow(
        Modifier.testTag("stats.tabs").fillMaxWidth().padding(top = 8.dp, bottom = 12.dp).semantics { contentDescription = spoken },
    ) {
        StatsView.entries.forEachIndexed { index, option ->
            SegmentedButton(
                view == option, { pick(option) }, SegmentedButtonDefaults.itemShape(index, StatsView.entries.size),
                colors = SegmentedButtonDefaults.colors(
                    activeContainerColor = Theme.primary.copy(alpha = 0.14f), activeContentColor = Theme.primary, activeBorderColor = Theme.border,
                    inactiveContainerColor = Theme.background, inactiveContentColor = Theme.foreground, inactiveBorderColor = Theme.border,
                ),
            ) {
                Text(text(if (option == StatsView.Overview) R.string.stats_overview else R.string.stats_calendar), style = Type.subheadline.medium, maxLines = 1)
            }
        }
    }
}

/**
 * The years, newest first, then all time, as the web's range picker lists
 * them, in the top bar.
 */
@Composable
private fun RangePicker(year: Int?, years: List<Int>, pick: (Int?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val label = year?.toString() ?: text(R.string.stats_all_time)
    val spoken = text(R.string.stats_range)
    Box {
        Row(
            Modifier
                .testTag("stats.range")
                .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null) { open = true }
                .clearAndSetSemantics {
                    contentDescription = spoken
                    stateDescription = label
                    role = Role.DropdownList
                    onClick {
                        open = true
                        true
                    }
                }
                .heightIn(min = 48.dp)
                .padding(horizontal = 12.dp),
            Arrangement.spacedBy(4.dp), Alignment.CenterVertically,
        ) {
            Text(label, color = Theme.foreground, style = Type.subheadline.medium)
            Icon(Lucide.ChevronDown, 12.dp, tint = Theme.foreground)
        }
        DropdownMenu(open, { open = false }, Modifier.testIds(), containerColor = Theme.card) {
            (years.map<Int, Int?> { it } + null).forEach { option ->
                DropdownMenuItem(
                    text = { Text(option?.toString() ?: text(R.string.stats_all_time), style = Type.subheadline) },
                    onClick = {
                        open = false
                        pick(option)
                    },
                    trailingIcon = if (option == year) ({ Icon(Lucide.Check, 16.dp, tint = Theme.primary) }) else null,
                )
            }
        }
    }
}

// Cards

/** A titled card, as the web's `StatsCard`. */
@Composable
private fun StatsCard(title: String, modifier: Modifier = Modifier, content: @Composable BoxWithConstraintsScope.() -> Unit) {
    Card(modifier.padding(top = 16.dp).fillMaxWidth(), Theme.rowShape) {
        Column(Modifier.padding(14.dp), Arrangement.spacedBy(12.dp)) {
            Text(title, Modifier.semantics { heading() }, style = Type.subheadline.semibold)
            BoxWithConstraints(Modifier.fillMaxWidth(), content = content)
        }
    }
}

@Composable
private fun EmptyNote(text: String) {
    Text(text, color = Theme.mutedForeground, style = Type.subheadline)
}

/** A track under a figure, filled by each segment's share of it, 0 to 1, in its color. */
@Composable
private fun ShareBar(vararg segments: Pair<Double, Color>) {
    val track = Theme.secondary
    Canvas(Modifier.fillMaxWidth().height(6.dp).clip(CircleShape)) {
        drawRect(track)
        var x = 0f
        segments.forEach { (share, color) ->
            val width = size.width * share.coerceIn(0.0, 1.0).toFloat()
            drawRect(color, Offset(x, 0f), Size(width, size.height))
            x += width
        }
    }
}

// Tiles

/** The range's summary figures, as the web's tiles show them. */
@Composable
private fun StatTiles(totals: StatsTotals, columns: Int, modifier: Modifier = Modifier) {
    val resources = resources()
    val tiles: List<@Composable (Modifier) -> Unit> = listOf(
        { StatTile(text(R.string.stats_books_finished), grouped(totals.finished), "stats.finished", it, totals.rereads.takeIf { n -> n > 0 }?.let(resources::rereads)) },
        { StatTile(text(R.string.status_did_not_finish), grouped(totals.didNotFinish), "stats.dnf", it) },
        { StatTile(text(R.string.stats_reading_time), Format.totalDuration(totals.readingSeconds), "stats.reading", it, Format.totalHours(totals.readingSeconds)) },
        { StatTile(text(R.string.stats_listening_time), Format.totalDuration(totals.listeningSeconds), "stats.listening", it, Format.totalHours(totals.listeningSeconds)) },
        {
            val note = if (StatsLayout.wordsShortened(totals.wordsRead)) resources.getQuantityString(R.plurals.words, 1000, grouped(totals.wordsRead)) else null
            StatTile(text(R.string.stats_words_read), Format.compact(totals.wordsRead), "stats.words", it, note)
        },
        { AverageRatingTile(totals.averageRating, it) },
    )
    Column(modifier, Arrangement.spacedBy(10.dp)) {
        tiles.chunked(columns).forEach { row ->
            Row(Modifier.height(IntrinsicSize.Min), Arrangement.spacedBy(10.dp)) {
                row.forEach { tile -> tile(Modifier.weight(1f).fillMaxHeight()) }
                repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
            }
        }
    }
}

@Composable
private fun StatTile(label: String, value: String, tag: String, modifier: Modifier, note: String? = null) {
    StatTileFrame(label, note, value, tag, modifier) { TileValue(value) }
}

@Composable
private fun AverageRatingTile(stars: Double?, modifier: Modifier) {
    val resources = resources()
    val spoken = stars?.let { resources.getString(R.string.stats_rated, resources.stars(it)) } ?: text(R.string.stats_none)
    StatTileFrame(text(R.string.stats_average_rating), null, spoken, "stats.rating", modifier) {
        if (stars == null) {
            TileValue(text(R.string.stats_none))
        } else {
            Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                TileValue(Format.number(stars))
                Icon(Lucide.StarFill, 18.dp, tint = Theme.rating)
            }
        }
    }
}

/**
 * A tile's figure, shrinking to fit a narrow tile, and on a second line at
 * the largest text sizes, where "4d 11h 40m" doesn't fit even shrunk.
 */
@Composable
private fun TileValue(value: String) {
    val style = Type.title2.semibold.tabular
    BasicText(
        value, style = style.copy(color = Theme.foreground), maxLines = if (Theme.largeText) 2 else 1,
        autoSize = TextAutoSize.StepBased(minFontSize = style.fontSize * 0.7f, maxFontSize = style.fontSize),
    )
}

/** A tile, read as one: "Listening time, 1d 2h 20m, 26h 20m". */
@Composable
private fun StatTileFrame(label: String, note: String?, spokenValue: String, tag: String, modifier: Modifier, value: @Composable () -> Unit) {
    val spoken = listOfNotNull(label, spokenValue, note).joinToString(", ")
    Card(modifier.testTag(tag).clearAndSetSemantics { contentDescription = spoken }, Theme.rowShape) {
        Column(Modifier.heightIn(min = 64.dp).padding(12.dp), Arrangement.spacedBy(4.dp)) {
            Text(label, color = Theme.mutedForeground, style = Type.caption)
            value()
            if (note != null) Text(note, color = Theme.mutedForeground, style = Type.caption)
        }
    }
}

// Lists

@Composable
private fun BoxWithConstraintsScope.PaceList(rows: List<PaceRow>) {
    if (rows.isEmpty()) {
        EmptyNote(text(R.string.stats_no_pace))
        return
    }
    val resources = resources()
    val labels = rows.map(resources::pace)
    val stacked = stackFigures(labels, pace = true) { it }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        labels.forEach { (kind, value) ->
            LabelAndFigures(kind, value, stacked, Modifier.semantics(mergeDescendants = true) {}, pace = true)
        }
        Text(text(R.string.stats_pace_note), Modifier.padding(top = 4.dp), Theme.mutedForeground, style = Type.caption)
    }
}

/**
 * Where the time went: each place with a bar of its reading and listening as
 * its share of all the time, so the bars add up to a whole, as the web's.
 */
@Composable
private fun BoxWithConstraintsScope.PlaceList(places: List<Place>) {
    if (places.isEmpty()) {
        EmptyNote(text(R.string.stats_no_places))
        return
    }
    val resources = resources()
    val total = maxOf(1L, places.sumOf { it.seconds }).toDouble()
    val labels = places.map { resources.placeName(it.name) to "${resources.placeTime(it)} · ${Format.share(it.seconds / total)}" }
    val stacked = stackFigures(labels) { it }
    val reading = StatsColors.reading
    val listening = StatsColors.listening
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        // Drawn only: each row says its own time.
        Row(Modifier.clearAndSetSemantics {}, Arrangement.spacedBy(12.dp)) {
            listOf(reading to text(R.string.stats_reading), listening to text(R.string.listening)).forEach { (color, label) ->
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Swatch(color)
                    Text(label, color = Theme.mutedForeground, style = Type.caption)
                }
            }
        }
        places.forEachIndexed { index, place ->
            val (label, figures) = labels[index]
            Column(Modifier.semantics(mergeDescendants = true) {}, Arrangement.spacedBy(5.dp)) {
                LabelAndFigures(label, figures, stacked)
                ShareBar(place.readingSeconds / total to reading, place.listeningSeconds / total to listening)
            }
        }
    }
}

/** Measure the rows in the list, including those a lazy column hasn't drawn yet. */
@Composable
private fun <T> BoxWithConstraintsScope.stackFigures(
    rows: List<T>,
    pace: Boolean = false,
    chevron: Boolean = false,
    text: (T) -> Pair<String, String>,
): Boolean {
    val measurer = rememberTextMeasurer()
    val labelStyle = Type.subheadline
    val valueStyle = if (pace) Type.subheadline.tabular else Type.caption.tabular
    val density = LocalDensity.current
    val gap = with(density) { (if (pace) 12.dp else 8.dp).roundToPx() }
    val trailing = if (chevron) with(density) { 10.dp.roundToPx() + 13.sp.roundToPx() } else 0
    return StatsLayout.stackFigures(rows.asSequence().map(text), constraints.maxWidth, gap, trailing) { label, figures ->
        measurer.measure(label, labelStyle).size.width + measurer.measure(figures, valueStyle).size.width
    }
}

@Composable
private fun LabelAndFigures(
    label: String,
    figures: String,
    stacked: Boolean,
    modifier: Modifier = Modifier,
    pace: Boolean = false,
    trailing: @Composable () -> Unit = {},
) {
    val color = if (pace) Theme.foreground else Theme.mutedForeground
    val style = if (pace) Type.subheadline.tabular else Type.caption.tabular
    Row(modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        if (stacked) {
            Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                Text(label, style = Type.subheadline)
                Text(figures, color = color, style = style)
            }
        } else {
            Text(label, Modifier.weight(1f), style = Type.subheadline)
            Text(figures, color = color, style = style)
        }
        trailing()
    }
}

/** A row of a breakdown, which opens the finished Books it counts. */
private class CountRow(val label: String, val books: Long, val opens: Route?)

/** A breakdown's noun, as "Search genres" and "Show all 12 genres" say it. */
private class Noun(val many: Int, val count: Int)

/**
 * A breakdown of finished books, most first: the first few, and all of them
 * on "Show all", scrolling inside the card with a search so hundreds of tags
 * stay usable, as the web's. The card keeps its height either way. Each
 * row's bar is its share of the finished books, so 2 mysteries of 3 books
 * fill two thirds; a book can count under several rows, so the shares
 * needn't add up to a whole. A row that opens a page lists the finished
 * books it counts, as the web's rows filter its Finished section.
 */
@Composable
private fun BoxWithConstraintsScope.CountList(books: Long?, rows: List<CountRow>, noun: Noun, emptyMessage: String, tag: String) {
    if (rows.isEmpty()) {
        EmptyNote(emptyMessage)
        return
    }
    val resources = resources()
    val total = BreakdownTotal(books, rows.maxOf { it.books })
    var expanded by rememberSaveable { mutableStateOf(false) }
    // Keep search state below the measurement so filtering doesn't move the
    // figures or measure the whole list again on every keystroke.
    val visible = if (expanded) rows else rows.take(StatsLayout.BREAKDOWN_ROWS)
    val stacked = stackFigures(visible, chevron = rows.first().opens != null) { it.label to resources.figures(it, total) }
    CountRows(visible, rows.size, total, stacked, noun, tag, expanded) { expanded = !expanded }
}

@Composable
private fun CountRows(
    rows: List<CountRow>,
    rowCount: Int,
    total: BreakdownTotal,
    stacked: Boolean,
    noun: Noun,
    tag: String,
    expanded: Boolean,
    toggle: () -> Unit,
) {
    val model = LocalModel.current
    val resources = resources()
    var search by rememberSaveable { mutableStateOf("") }
    // The list's height with its first few rows, which it keeps expanded,
    // so "Show all" never changes the card's size.
    var collapsedHeight by rememberSaveable { mutableIntStateOf(0) }
    val reveal = remember { BringIntoViewRequester() }
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    Column(
        Modifier
            .bringIntoViewRequester(reveal)
            .then(
                when {
                    !expanded -> Modifier
                    collapsedHeight > 0 -> Modifier.height(with(density) { collapsedHeight.toDp() })
                    // Never measured, should it open expanded: still bounded, for the list inside.
                    else -> Modifier.heightIn(max = 360.dp)
                },
            )
            .onSizeChanged { if (!expanded) collapsedHeight = it.height },
        Arrangement.spacedBy(2.dp),
    ) {
        if (expanded) {
            SearchField(
                search, { search = it }, text(R.string.search_named, text(noun.many)),
                // Typing in the search, the whole card shows, not only the
                // field: the matches are under it. After the keyboard's own
                // scrolling, which would undo it.
                Modifier.padding(bottom = 8.dp).onFocusChanged { focus ->
                    if (focus.isFocused) {
                        scope.launch {
                            delay(350)
                            reveal.bringIntoView()
                        }
                    }
                },
                tag = "$tag.search",
            )
            val shown = StatsLayout.matching(rows, search) { it.label }
            LazyColumn(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                items(shown) { row -> CountRowView(row, total, stacked, tag) { model.push(it) } }
                if (shown.isEmpty()) item("none") { EmptyNote(text(R.string.stats_no_match, text(noun.many))) }
            }
        } else {
            rows.forEach { row -> CountRowView(row, total, stacked, tag) { model.push(it) } }
        }
        if (expanded || StatsLayout.showsAll(rowCount)) {
            TextLink(
                if (expanded) {
                    text(R.string.stats_show_fewer)
                } else {
                    text(R.string.stats_show_all, resources.getQuantityString(noun.count, rowCount, grouped(rowCount.toLong())))
                },
                {
                    toggle()
                    search = ""
                },
                Modifier.testTag("$tag.toggle"), Type.footnote.medium,
            )
        }
    }
}

private fun Resources.figures(row: CountRow, total: BreakdownTotal): String {
    val count = books(row.books)
    return if (total.showsShare) "$count · ${Format.share(total.share(row.books))}" else count
}

@Composable
private fun CountRowView(row: CountRow, total: BreakdownTotal, stacked: Boolean, tag: String, open: (Route) -> Unit) {
    val share = total.share(row.books)
    val figures = resources().figures(row, total)
    // Every row the height of a tap target, whether it opens a page or not,
    // so a breakdown's rows are evenly spaced.
    val content = @Composable {
        Column(Modifier.heightIn(min = 44.dp), Arrangement.spacedBy(5.dp, Alignment.CenterVertically)) {
            LabelAndFigures(row.label, figures, stacked) {
                if (row.opens != null) Icon(Lucide.ChevronRight, 13.dp, Modifier.padding(start = 10.dp), Theme.mutedForeground)
            }
            ShareBar(share to StatsColors.reading)
        }
    }
    val route = row.opens
    if (route == null) {
        Box(Modifier.semantics(mergeDescendants = true) {}) { content() }
        return
    }
    // "Mystery, 2 books, 67%", on the one node that holds the row's id.
    val spoken = listOfNotNull(row.label, resources().books(row.books), Format.share(share).takeIf { total.showsShare }).joinToString(", ")
    Box(
        Modifier
            .testTag("$tag.row")
            .clickableIn(Theme.shape, remember { MutableInteractionSource() }, null) { open(route) }
            .clearAndSetSemantics {
                contentDescription = spoken
                role = Role.Button
                onClick {
                    open(route)
                    true
                }
            }
            .fillMaxWidth(),
        Alignment.CenterStart,
    ) { content() }
}

// Words

/** Rereads among the finished, as "2 rereads". */
private fun Resources.rereads(count: Long): String = getQuantityString(R.plurals.stats_rereads, count.toInt(), grouped(count))

/** A Rating in stars, as "4.5 stars" or "1 star". */
fun Resources.stars(stars: Double): String = getQuantityString(R.plurals.stars, if (stars == 1.0) 1 else 2, Format.number(stars))

private fun Resources.kindName(kind: String): String = getString(
    when (kind) {
        "ebook" -> R.string.stats_ebooks
        "comic" -> R.string.stats_comics
        "audiobook" -> R.string.stats_audiobooks
        else -> R.string.unknown
    },
)

/** A pace row's kind and its pace, as "Ebooks" and "250 words per minute", or "Audiobooks" and "1.35× real time". */
private fun Resources.pace(row: PaceRow): Pair<String, String> = when (row) {
    is PaceRow.WordsPerMinute -> getString(R.string.stats_ebooks) to paceText(row)
    is PaceRow.ComicPagesPerHour -> getString(R.string.stats_comics) to paceText(row)
    is PaceRow.PdfPagesPerHour -> getString(R.string.stats_pdfs) to paceText(row)
    is PaceRow.ListeningSpeed -> getString(R.string.stats_audiobooks) to getString(R.string.stats_real_time, paceText(row))
}

/** A pace alone. One that rounds to 0 isn't none, so it says it's under the smallest shown. */
private fun Resources.paceText(row: PaceRow): String = when (row) {
    is PaceRow.WordsPerMinute ->
        if (row.words == 0L) {
            getString(R.string.pace_words_under)
        } else {
            getQuantityString(R.plurals.stats_words_per_minute, row.words.toInt(), grouped(row.words))
        }
    is PaceRow.ComicPagesPerHour -> pagesPerHour(row.pages)
    is PaceRow.PdfPagesPerHour -> pagesPerHour(row.pages)
    is PaceRow.ListeningSpeed ->
        if (row.underSmallest) {
            getString(R.string.pace_speed_under, Format.number(PaceRow.SMALLEST_SPEED))
        } else {
            getString(R.string.pace_speed, Format.number(row.speed))
        }
}

private fun Resources.pagesPerHour(pages: Long): String =
    if (pages == 0L) getString(R.string.pace_pages_under) else getQuantityString(R.plurals.stats_pages_per_hour, pages.toInt(), grouped(pages))

/**
 * The pace of one Session or Read-through on a line of its details, such as
 * "1.35×", or null without one. A Book both read and listened to has two:
 * "250 words per minute · 1.35×". The web's `formatPace`.
 */
fun Resources.paceLine(pace: StatsPace?): String? =
    pace?.let(StatsRules::pace)?.takeIf { it.isNotEmpty() }?.joinToString(" · ") { paceText(it) }

private fun Resources.placeName(name: PlaceName): String = when (name) {
    is PlaceName.Device -> if (name.thisDevice) getString(R.string.stats_this_device_named, name.name) else name.name
    PlaceName.ThisDevice -> getString(R.string.stats_this_device)
    is PlaceName.Reader -> sourceName(name.source, listening = false)
    is PlaceName.Player -> sourceName(name.source, listening = true)
}

/** A place's time, as "2h 5m reading, 40m listening". */
private fun Resources.placeTime(place: Place): String = listOfNotNull(
    getString(R.string.stats_place_reading, Format.duration(place.readingSeconds.toDouble())).takeIf { place.readingSeconds > 0 },
    getString(R.string.stats_place_listening, Format.duration(place.listeningSeconds.toDouble())).takeIf { place.listeningSeconds > 0 },
).joinToString(", ").ifEmpty { Format.duration(0.0) }

/** When the copy was fetched, as "5 minutes ago", or "now" within the minute. */
private fun ago(fetchedAt: Double): String {
    val at = (fetchedAt * 1000).toLong()
    val now = System.currentTimeMillis()
    if (now - at < DateUtils.MINUTE_IN_MILLIS) {
        return RelativeDateTimeFormatter.getInstance().format(RelativeDateTimeFormatter.Direction.PLAIN, RelativeDateTimeFormatter.AbsoluteUnit.NOW)
    }
    return DateUtils.getRelativeTimeSpanString(at, now, DateUtils.MINUTE_IN_MILLIS).toString()
}
