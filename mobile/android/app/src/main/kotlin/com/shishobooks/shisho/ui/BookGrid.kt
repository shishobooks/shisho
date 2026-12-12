package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.text.InlineTextContent
import androidx.compose.foundation.text.appendInlineContent
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.Placeholder
import androidx.compose.ui.text.PlaceholderVerticalAlign
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.BookDownloads
import com.shishobooks.shisho.core.BookListsMenu
import com.shishobooks.shisho.core.BookListsMenuItem
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.ConnectionRules
import com.shishobooks.shisho.core.DownloadMenu
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.GridLayout
import com.shishobooks.shisho.core.ReadingChange
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.booksDownloads
import kotlinx.coroutines.launch

val PageMargin = GridLayout.MARGIN.dp

/** Pulls down to sync. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Refreshable(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    val state = rememberPullToRefreshState()
    PullToRefreshBox(
        refreshing,
        onRefresh = {
            refreshing = true
            scope.launch {
                try {
                    model.refresh()
                } finally {
                    refreshing = false
                }
            }
        },
        modifier.fillMaxSize(), state,
        indicator = {
            PullToRefreshDefaults.Indicator(state, refreshing, Modifier.align(Alignment.TopCenter), containerColor = Theme.card, color = Theme.primary)
        },
    ) { content() }
}

/** Scrolls to the top when the tab showing is tapped again. */
@Composable
fun ScrollToTop(tab: AppTab, state: LazyGridState) {
    val asked = LocalModel.current.scrollToTop[tab] ?: 0
    val seen = remember { asked }
    LaunchedEffect(asked) { if (asked != seen) state.animateScrollToItem(0) }
}

/**
 * A scrolling page of Books: as many columns as fit, with headings across
 * them.
 */
@Composable
fun CoverGrid(
    modifier: Modifier = Modifier, state: LazyGridState = rememberLazyGridState(),
    content: LazyGridScope.(GridLayout) -> Unit,
) {
    // Read once for the grid rather than once a cover, for each Book's
    // mark and menu, and which Books open offline.
    val downloads by observed("booksDownloads") { booksDownloads(it) }
    val downloaded = remember(downloads) { downloads?.values?.filter { it.hasDownloaded }?.mapTo(HashSet()) { it.bookId } }
    BoxWithConstraints(modifier) {
        val layout = GridLayout.of(maxWidth.value, Theme.tablet, Theme.largeText)
        // The Add to List sheet its covers' menus open, held here so it
        // stays when its Book leaves the grid, as it does on a List's page
        // when the user takes it off that List.
        var addingToList by rememberSaveable { mutableStateOf<Long?>(null) }
        val addToList = remember { { bookId: Long -> addingToList = bookId } }
        CompositionLocalProvider(
            LocalBooksDownloads provides downloads.orEmpty(), LocalDownloadedBooks provides downloaded, LocalAddToList provides addToList,
        ) {
            LazyVerticalGrid(
                GridCells.Fixed(layout.columns), Modifier.fillMaxSize(), state,
                contentPadding = PaddingValues(start = PageMargin, end = PageMargin, bottom = 32.dp),
                verticalArrangement = Arrangement.spacedBy(22.dp),
                horizontalArrangement = Arrangement.spacedBy(GridLayout.SPACING.dp),
            ) { content(layout) }
        }
        addingToList?.let { AddToListSheet(it) { addingToList = null } }
    }
}

/** Opens the Add to List sheet of the [CoverGrid] around a cover, or null outside one. */
private val LocalAddToList = compositionLocalOf<((Long) -> Unit)?> { null }

/** Each Book with a Download of any of its Files, for the covers of the grid around them. */
val LocalBooksDownloads = compositionLocalOf<Map<Long, BookDownloads>> { emptyMap() }

/** The Books with a File on the device, for the grid around them, or null until that's known. */
private val LocalDownloadedBooks = compositionLocalOf<Set<Long>?> { null }

/** Something across every column of a [CoverGrid]. */
fun LazyGridScope.wide(key: Any, content: @Composable () -> Unit) {
    item(key = key, span = { GridItemSpan(maxLineSpan) }, contentType = "wide") { content() }
}

/** Books in a [CoverGrid], each opening its Book. numbers are Series Numbers to show inline with titles. */
fun LazyGridScope.books(books: List<BookSummary>, layout: GridLayout, numbers: Map<Long, String> = emptyMap(), prefix: String = "book") {
    items(books, key = { "$prefix.${it.id}" }, contentType = { "book" }) { book ->
        val model = LocalModel.current
        // Without the server, a Book with nothing downloaded can't be
        // listened to or read: dimmed, though its page still opens.
        val dimmed = ConnectionRules.dimmed(book.id, model.connection, LocalDownloadedBooks.current)
        BookCell(book, layout.cellWidth.dp, numbers[book.id], dimmed = dimmed) { model.push(Route.Book(book)) }
    }
}

/**
 * A Book on its cover: the user's Reading Status as a ribbon from the
 * cover's top, their Rating on its corner, and how far through a Book being
 * read is, as the web gallery shows them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun BookCell(
    book: BookSummary, width: Dp, seriesNumber: String?, downloads: BookDownloads? = LocalBooksDownloads.current[book.id], dimmed: Boolean = false,
    open: () -> Unit,
) {
    // Where its Downloads stand after the rest: "Downloading, 40%", or "Downloaded".
    val spoken = listOfNotNull(spokenBook(book, seriesNumber), bookDownloadWords(downloads)).joinToString(", ")
    var menu by remember(book.id) { mutableStateOf(false) }
    var addingToList by remember(book.id) { mutableStateOf(false) }
    val gridAddToList = LocalAddToList.current
    val notDownloaded = text(R.string.not_downloaded)
    Box {
        Column(
            Modifier
                .testTag("book.cell")
                .pressable(scale = 0.96f, onLongClick = { menu = true }, longClickLabel = text(R.string.show_book_options), onClick = open)
                .semantics {
                    contentDescription = spoken
                    if (dimmed) stateDescription = notDownloaded
                }
                .alpha(if (dimmed) 0.5f else 1f),
            Arrangement.spacedBy(6.dp),
        ) {
            Box(Modifier.padding(bottom = if (book.progress == null) 4.dp else 0.dp)) {
                Cover(book, width)
                book.status?.let { ReadingStatusRibbon(it, book.progress, Modifier.padding(start = 6.dp)) }
                book.rating?.let { CoverRatingBadge(it, Modifier.align(Alignment.BottomStart).padding(4.dp)) }
                BookDownloadMark(downloads, Modifier.align(Alignment.BottomEnd).padding(8.dp))
            }
            book.progress?.let { ProgressBar(it.toFloat(), Modifier.padding(vertical = 2.dp).clearAndSetSemantics {}) }
            // Larger text fits fewer words on a line, so it gets more lines.
            BookTitle(book.title, seriesNumber, if (Theme.largeText) 5 else 2)
            if (book.authors.isNotEmpty()) OneLine(book.authors, color = Theme.mutedForeground, style = Type.footnote)
            if (book.fileTypes.isNotEmpty()) {
                FlowRow(Modifier.padding(top = 2.dp).clearAndSetSemantics {}, Arrangement.spacedBy(4.dp), maxLines = 1) {
                    book.fileTypes.take(3).forEach { FileTypeChip(it) }
                }
            }
        }
        // Pressed and held, it offers what the Book page's status menu and
        // Add to List do for To Read and Lists, and what its Download
        // button does.
        ChoiceMenu(menu, { menu = false }) {
            BookListsMenuItems(book, { menu = false }) {
                if (gridAddToList != null) gridAddToList(book.id) else addingToList = true
            }
            if (DownloadMenu.book(downloads, book.fileTypes).isNotEmpty()) {
                HorizontalDivider(Modifier.padding(vertical = 4.dp), 1.dp, Theme.border)
                BookDownloadMenuItems(book, downloads) { menu = false }
            }
        }
        if (addingToList) AddToListSheet(book.id) { addingToList = false }
    }
}

/** A Book's To Read and Lists items for its press-and-hold menu ([BookListsMenu]). */
@Composable
private fun BookListsMenuItems(book: BookSummary, close: () -> Unit, addToList: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    BookListsMenu.items(book.status).forEach { item ->
        when (item) {
            BookListsMenuItem.AddToRead -> MenuItem(
                text(R.string.add_to_to_read), "book.menu.addToRead",
                {
                    close()
                    scope.record(model, ReadingChange.AddToRead(book.id))
                },
                Lucide.BookmarkPlus,
            )
            BookListsMenuItem.RemoveFromToRead -> MenuItem(
                text(R.string.remove_from_to_read), "book.menu.removeFromToRead",
                {
                    close()
                    scope.record(model, ReadingChange.RemoveFromToRead(book.id))
                },
                Lucide.Trash,
                destructive = true,
            )
            BookListsMenuItem.AddToList -> MenuItem(
                text(R.string.add_to_list), "book.menu.addToList",
                {
                    close()
                    addToList()
                },
                Lucide.ListPlus,
            )
        }
    }
}

/**
 * The title, after its Series Number's badge on a Series' page, in the text,
 * so the title wraps under it rather than beside it.
 */
@Composable
private fun BookTitle(title: String, seriesNumber: String?, maxLines: Int) {
    val style = Type.subheadline.semibold
    val modifier = Modifier.testTag("book.title")
    if (seriesNumber == null) {
        Text(title, modifier, style = style, maxLines = maxLines, overflow = TextOverflow.Ellipsis)
        return
    }
    val measurer = rememberTextMeasurer()
    val badge = with(LocalDensity.current) {
        val size = measurer.measure(seriesNumber, Type.caption.bold.tabular, maxLines = 1).size
        Placeholder(maxOf(18.dp, size.width.toDp() + 10.dp).toSp(), maxOf(18.dp, size.height.toDp() + 2.dp).toSp(), PlaceholderVerticalAlign.Center)
    }
    val text = buildAnnotatedString {
        appendInlineContent("number", seriesNumber)
        append(" ")
        append(title)
    }
    Text(
        text, modifier, style = style, maxLines = maxLines, overflow = TextOverflow.Ellipsis,
        inlineContent = mapOf("number" to InlineTextContent(badge) { SeriesNumberBadge(seriesNumber) }),
    )
}

/** What TalkBack says of a Book in a grid. */
@Composable
private fun spokenBook(book: BookSummary, seriesNumber: String?): String {
    val resources = resources()
    return remember(book, seriesNumber, resources) {
        listOfNotNull(
            seriesNumber?.let { spokenNumber(it, resources) },
            book.title,
            book.authors.takeIf(String::isNotEmpty)?.let { resources.getString(R.string.by, it) },
            book.status?.let(resources::statusName),
            book.progress?.takeIf { book.status == "currently_reading" }?.let { resources.getString(R.string.through, Format.percent(it)) },
            book.rating?.let { resources.getString(R.string.rated, Format.rating(it)) },
        ).joinToString(", ")
    }
}

/** A Series Number as TalkBack says it: "Number 3", or "Numbers 1 to 6". */
fun spokenNumber(range: String, resources: Resources): String {
    val (from, to) = range.split("-").let { it.first() to it.getOrNull(1) }
    return if (to == null) resources.getString(R.string.number_label, from) else resources.getString(R.string.numbers_label, from, to)
}
