package com.shishobooks.shisho.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.ResourceSummary
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.SearchResults
import com.shishobooks.shisho.core.search
import com.shishobooks.shisho.core.searchQuery
import kotlin.time.Duration.Companion.milliseconds
import kotlinx.coroutines.delay

/**
 * Searches the device's copy of the catalog, so it works offline, with the
 * server's own way of matching and ranking. Its field is ready to type in,
 * and it lists what it finds as the web app's search does: Books, then
 * Series, People, Genres, Tags, and Publishers.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SearchScreen() {
    val model = LocalModel.current
    var text by rememberSaveable { mutableStateOf("") }
    // Searched for a moment after typing stops.
    var query by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(text) {
        if (text != query) delay(150.milliseconds)
        query = text
    }
    val libraryId = model.libraryId.takeIf { it != 0L }
    val found by observed("results", query, libraryId) { Found(query, search(it, query, libraryId)) }
    val list = rememberLazyListState()
    // A new search starts at its top; one returned to stays where it was.
    var listed by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(found?.query) {
        val now = found?.query ?: return@LaunchedEffect
        if (now != listed) list.scrollToItem(0)
        listed = now
    }
    val focus = remember { FocusRequester() }
    var opened by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (!opened) focus.requestFocus()
        opened = true
    }

    Column(Modifier.fillMaxSize()) {
        TopAppBar(
            title = { SearchField(text, { text = it }, text(R.string.search_prompt), Modifier.focusRequester(focus).padding(end = 12.dp)) },
            navigationIcon = { BarButton(Lucide.ChevronLeft, text(R.string.back), model::back, Modifier.testTag("back")) },
            windowInsets = topBarInsets(),
            colors = TopAppBarDefaults.topAppBarColors(containerColor = Theme.background, scrolledContainerColor = Theme.background),
        )
        val results = found?.takeIf { searchQuery(text) != null }?.results
        Box(Modifier.fillMaxSize().imePadding(), Alignment.TopCenter) {
            when {
                searchQuery(text) == null -> EmptyNotice(text(R.string.search_intro), Lucide.Search, message = text(R.string.search_intro_hint))
                results == null -> Unit
                results.isEmpty -> if (found?.query == text) {
                    EmptyNotice(text(R.string.search_none, text), Lucide.Search, Modifier.testTag("search.none"), text(R.string.search_none_hint))
                }
                else -> LazyColumn(
                    Modifier.widthIn(max = 680.dp).fillMaxSize(), list,
                    contentPadding = PaddingValues(start = PageMargin, end = PageMargin, bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (results.books.isNotEmpty()) {
                        item("books") { SectionHeading(text(R.string.books_heading)) }
                        items(results.books, key = { "book.${it.id}" }) { SearchBookRow(it) }
                    }
                    section(ResourceKind.Series, results.series)
                    section(ResourceKind.Person, results.persons)
                    section(ResourceKind.Genre, results.genres)
                    section(ResourceKind.Tag, results.tags)
                    section(ResourceKind.Publisher, results.publishers)
                }
            }
        }
    }
}

/** What a search found, and what for. */
private data class Found(val query: String, val results: SearchResults)

private fun LazyListScope.section(kind: ResourceKind, found: List<ResourceSummary>) {
    if (found.isEmpty()) return
    item(kind.name) { SectionHeading(text(kind.title)) }
    items(found, key = { "${kind.name}.${it.id}" }) { ResourceRow(it, kind, "search.${kind.tag}") }
}

/** A Book the search found, as the web app's search lists one: its cover, title, and authors. */
@Composable
private fun SearchBookRow(book: BookSummary) {
    val model = LocalModel.current
    Card(Modifier.testTag("search.book").fillMaxWidth(), Theme.rowShape, onClick = { model.push(Route.Book(book.id)) }) {
        Row(Modifier.padding(10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Cover(book, 40.dp)
            Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
                Text(book.title, style = Type.callout.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (book.authors.isNotEmpty()) OneLine(book.authors, color = Theme.mutedForeground, style = Type.footnote)
            }
            Row(Modifier.clearAndSetSemantics {}, Arrangement.spacedBy(4.dp)) { book.fileTypes.take(2).forEach { FileTypeChip(it) } }
        }
    }
}
