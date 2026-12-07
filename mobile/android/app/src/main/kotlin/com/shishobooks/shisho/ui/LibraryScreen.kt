package com.shishobooks.shisho.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.GallerySort
import com.shishobooks.shisho.core.LibraryFilter
import com.shishobooks.shisho.core.LibrarySummary
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.books as readBooks
import com.shishobooks.shisho.core.downloadingFirstCopy
import com.shishobooks.shisho.core.libraries as readLibraries
import com.shishobooks.shisho.core.savedSort as readSavedSort

/**
 * Every Book in the user's Libraries, read from the device's copy of the
 * catalog, so it works offline. It keeps itself current as syncs land.
 */
@Composable
fun LibraryScreen() {
    val model = LocalModel.current
    val libraryId = model.libraryId.takeIf { it != 0L }
    val firstCopy by observed("firstCopy") { downloadingFirstCopy(it) }
    // The grid waits for the first copy while its download runs. Holding
    // reads nothing, so pages landing don't sort the whole library again
    // each time.
    val holding = firstCopy == true && model.isSyncing
    val libraries by observed("libraries") { readLibraries(it) }
    val savedSort by observed("savedSort", libraryId) { readSavedSort(it, libraryId) }
    val filter = model.filter
    val sort = model.sortSpec
    val books by observed("books", libraryId, filter, sort, holding) { if (holding) emptyList() else readBooks(it, libraryId, filter, sort) }

    LaunchedEffect(libraries, libraryId) {
        val known = libraries
        if (known != null && libraryId != null && known.none { it.id == libraryId }) model.pickLibrary(0)
    }

    val grid = rememberLazyGridState()
    val headingSettled = with(LocalDensity.current) { 24.dp.roundToPx() }
    val showsTitle by remember { derivedStateOf { grid.firstVisibleItemIndex > 1 || (grid.firstVisibleItemIndex == 1 && grid.firstVisibleItemScrollOffset > headingSettled) } }
    var filtering by rememberSaveable { mutableStateOf(false) }
    var sorting by rememberSaveable { mutableStateOf(false) }
    val gallerySort = GallerySort(savedSort.orEmpty(), sort)

    ScrollToTop(AppTab.Library, grid)
    Column {
        RootTopBar(text(R.string.library), showsTitle)
        val shown = books
        // Nothing until the Books are read, so the grid opens where it was
        // scrolled to.
        if (shown != null && firstCopy != null) {
            Refreshable {
                val hasBooks = shown.isNotEmpty() && !holding
                CoverGrid(if (hasBooks) Modifier.testTag("library.grid") else Modifier, grid) { layout ->
                    wide("top") {
                        Column {
                            BrowseRow(libraries.orEmpty(), model.libraryId, model::pickLibrary)
                            AppNotices(Modifier.padding(top = 4.dp))
                        }
                    }
                    if (holding) {
                        wide("holding") { FirstDownloadNotice(Modifier.testTag("library.firstDownload")) }
                    } else {
                        wide("heading") { LibraryHeading(shown.size, gallerySort, { filtering = true }, { sorting = true }) }
                        books(shown, layout)
                        if (shown.isEmpty()) wide("empty") { EmptyLibrary() }
                    }
                }
            }
        }
    }
    if (filtering) FilterSheet { filtering = false }
    if (sorting) SortSheet(gallerySort) { sorting = false }
}

/**
 * The Library picked, and the ways into it besides its grid: its Series,
 * People, Genres, Tags, and Publishers, as the web app's navigation lists
 * them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun BrowseRow(libraries: List<LibrarySummary>, selected: Long, pick: (Long) -> Unit) {
    val model = LocalModel.current
    FlowRow(Modifier.padding(top = 8.dp), Arrangement.spacedBy(8.dp), Arrangement.spacedBy(8.dp)) {
        if (libraries.size > 1) LibraryPicker(libraries, selected, pick)
        ResourceKind.entries.forEach { kind ->
            SmallOutlineButton({ model.push(Route.Browse(kind)) }, Modifier.testTag("browse.${kind.tag}")) {
                Icon(kind.icon, 15.dp)
                Text(text(kind.title))
            }
        }
    }
}

/** Which Library the grid shows, as the web app's library picker does. */
@Composable
private fun LibraryPicker(libraries: List<LibrarySummary>, selected: Long, pick: (Long) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val all = text(R.string.all_libraries)
    val name = libraries.firstOrNull { it.id == selected }?.name ?: all
    val spoken = text(R.string.library_named, name)
    Box {
        SmallOutlineButton({ open = true }, Modifier.testTag("library.picker").semantics { contentDescription = spoken }) {
            Icon(Lucide.Library, 17.dp)
            OneLine(name, Modifier.widthIn(max = 220.dp))
            Icon(Lucide.ChevronDown, 13.dp, tint = Theme.mutedForeground)
        }
        ChoiceMenu(open, { open = false }) {
            (listOf(LibrarySummary(0, all)) + libraries).forEach { library ->
                Choice(library.name, library.id == selected, icon = Lucide.Layers.takeIf { library.id == 0L }) {
                    open = false
                    pick(library.id)
                }
            }
        }
    }
}

/** The grid's heading, its count, and its Filter and Sort, stacked where they don't fit on a line. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LibraryHeading(count: Int, sort: GallerySort, filter: () -> Unit, pickSort: () -> Unit) {
    // The grid's spacing is already under it.
    Column(Modifier.padding(top = 2.dp), Arrangement.spacedBy(12.dp)) {
        FlowRow(Modifier.fillMaxWidth(), Arrangement.SpaceBetween, Arrangement.spacedBy(10.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(text(R.string.library), Modifier.alignByBaseline().semantics { heading() }, style = Type.title3.semibold)
                Text(booksCount(count), Modifier.alignByBaseline(), Theme.mutedForeground, style = Type.subheadline)
            }
            GalleryControls(sort, filter, pickSort)
        }
        ActiveFilterChips()
        SortedByChips(sort)
    }
}

@Composable
private fun EmptyLibrary() {
    val model = LocalModel.current
    when {
        !model.filter.isEmpty -> Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(14.dp), Alignment.CenterHorizontally) {
            EmptyNotice(text(R.string.no_matches), Lucide.ListFilter, message = text(R.string.no_matches_hint))
            SmallOutlineButton({ model.filter = LibraryFilter() }, Modifier.testTag("library.filters.clear")) { Text(text(R.string.clear_filters)) }
        }
        // The banner above says how far the download has got.
        model.downloadProgress != null -> Unit
        model.isSyncing -> SyncingNotice(Modifier.testTag("library.empty"))
        else -> EmptyNotice(text(R.string.no_books_yet), Lucide.Library, Modifier.testTag("library.empty"), text(R.string.no_books_yet_hint), iconSize = 44.dp)
    }
}

/** A menu in the web's style. */
@Composable
fun ChoiceMenu(open: Boolean, close: () -> Unit, content: @Composable () -> Unit) {
    DropdownMenu(open, close, Modifier.testIds(), shape = Theme.controlShape, containerColor = Theme.card, shadowElevation = 6.dp) { content() }
}

/** One choice of a [ChoiceMenu], checked when it's on, with its icon in front when it has one. */
@Composable
fun Choice(label: String, on: Boolean, modifier: Modifier = Modifier, icon: Lucide? = null, onClick: () -> Unit) {
    DropdownMenuItem(
        text = { Text(label, style = Type.subheadline) }, onClick = onClick, modifier = modifier.semantics { selected = on },
        leadingIcon = icon?.let { { Icon(it, 17.dp) } },
        trailingIcon = if (on) ({ FixedIcon(Lucide.Check, 18.dp, tint = Theme.primary) }) else null,
    )
}
