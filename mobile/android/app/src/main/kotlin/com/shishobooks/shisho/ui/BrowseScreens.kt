package com.shishobooks.shisho.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MediumTopAppBar
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ResourceDetail
import com.shishobooks.shisho.core.ResourceFile
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.ResourceSummary
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.TagScope
import com.shishobooks.shisho.core.plainText
import com.shishobooks.shisho.core.publisherFiles
import com.shishobooks.shisho.core.resource as readResource
import com.shishobooks.shisho.core.resourceBooks
import com.shishobooks.shisho.core.resourceMatches
import com.shishobooks.shisho.core.resources as readResources
import com.shishobooks.shisho.core.searchQuery
import com.shishobooks.shisho.core.seriesNumbers
import com.shishobooks.shisho.core.tagNamespaces

/**
 * A page pushed on a tab, under a bar whose title shrinks into it as the
 * page scrolls.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PushedPage(title: String, actions: @Composable () -> Unit = {}, content: @Composable () -> Unit) {
    val model = LocalModel.current
    val bar = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    Column(Modifier.fillMaxSize()) {
        MediumTopAppBar(
            title = { Text(title, Modifier.semantics { heading() }, maxLines = 2, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { BarButton(Lucide.ChevronLeft, text(R.string.back), model::back, Modifier.testTag("back")) },
            actions = { actions() },
            windowInsets = topBarInsets(),
            colors = TopAppBarDefaults.topAppBarColors(containerColor = Theme.background, scrolledContainerColor = Theme.background),
            scrollBehavior = bar,
        )
        // The bar's scrolling sits inside the pull to refresh, so a pull down
        // at the top grows the title back before it starts a sync.
        Refreshable { Box(Modifier.fillMaxSize().nestedScroll(bar.nestedScrollConnection)) { content() } }
    }
}

/** What a browsing list shows of its kind, in the web's words. */
private class KindWords(val hint: Int, val search: Int, val noMatches: Int)

private val ResourceKind.words: KindWords
    get() = when (this) {
        ResourceKind.Series -> KindWords(R.string.browse_series_hint, R.string.search_kind_series, R.string.no_matching_series)
        ResourceKind.Person -> KindWords(R.string.browse_people_hint, R.string.search_kind_people, R.string.no_matching_people)
        ResourceKind.Genre -> KindWords(R.string.browse_genres_hint, R.string.search_kind_genres, R.string.no_matching_genres)
        ResourceKind.Tag -> KindWords(R.string.browse_tags_hint, R.string.search_kind_tags, R.string.no_matching_tags)
        ResourceKind.Publisher -> KindWords(R.string.browse_publishers_hint, R.string.search_kind_publishers, R.string.no_matching_publishers)
    }

/** The ids the kind's search index matched, and what they're for. */
private data class Matches(val text: String, val libraryId: Long?, val ids: Set<Long>)

/**
 * Every Series, Person, Genre, Tag, or Publisher in the Library picked, by
 * name, with how many Books name each, filtered as the user types through
 * the kind's search index, as the web's lists search.
 */
@Composable
fun BrowseScreen(kind: ResourceKind) {
    val model = LocalModel.current
    val libraryId = model.libraryId.takeIf { it != 0L }
    var filter by rememberSaveable { mutableStateOf("") }
    val found by observed("items", kind, libraryId) { readResources(it, kind, libraryId) }
    val matched by observed("matches", kind, libraryId, filter) { Matches(filter, libraryId, resourceMatches(it, kind, filter, libraryId)) }
    // The Library's tag namespaces, whose tabs a Tags list shows.
    val namespaces by observed("namespaces", libraryId) { if (kind == ResourceKind.Tag) tagNamespaces(it, libraryId) else emptyList() }
    var chosen by rememberSaveable { mutableStateOf<String?>(null) }

    val searching = searchQuery(filter) != null
    val scope = when {
        namespaces.isNullOrEmpty() -> TagScope.All
        // A namespace the Library no longer lists falls back to the plain tags.
        else -> chosen?.takeIf { it in namespaces.orEmpty() }?.let(TagScope::Namespace) ?: TagScope.Plain
    }
    val all = found
    // Until the index answers new text, the last answer stays on screen.
    val matching = remember(all, searching, matched) {
        if (searching) matched?.ids.orEmpty().let { ids -> all.orEmpty().filter { it.id in ids } } else all.orEmpty()
    }
    val shown = remember(matching, scope) {
        matching.filter { scope.contains(it.namespace) }
            // A namespace's tags sort by their names without the prefix.
            .let { if (scope is TagScope.Namespace) it.sortedWith(compareBy(byName, ResourceSummary::shownName)) else it }
    }
    val settled = searching && matched?.text == filter && matched?.libraryId == libraryId

    PushedPage(text(kind.title)) {
        if (all != null && namespaces != null) {
            CoverGrid { layout ->
                wide("top") {
                    Column(Modifier.padding(bottom = 4.dp), Arrangement.spacedBy(14.dp)) {
                        Text(text(kind.words.hint), color = Theme.mutedForeground, style = Type.subheadline)
                        // As the web's: a namespace's tab searches it by name.
                        val prompt = if (scope is TagScope.Namespace) text(R.string.search_named, scope.name) else text(kind.words.search)
                        SearchField(filter, { filter = it }, prompt, tag = "browse.search")
                        if (scope != TagScope.All) {
                            val tabs = (listOf(TagScope.Plain) + namespaces.orEmpty().map(TagScope::Namespace)).map { tab ->
                                val label = if (tab is TagScope.Namespace) tab.name else text(R.string.kind_tags)
                                ScopeTab(tab, label, matching.count { tab.contains(it.namespace) })
                            }
                            TagScopeTabs(tabs, scope, Modifier.bleed(PageMargin)) { chosen = (it as? TagScope.Namespace)?.name }
                        }
                    }
                }
                when {
                    // As the web's lists say a search matched nothing, even in
                    // a list that's empty.
                    settled && shown.isEmpty() -> wide("none") {
                        EmptyNotice(text(kind.words.noMatches), Lucide.SearchX, Modifier.testTag("browse.noMatches"), text(R.string.try_different_search))
                    }
                    all.isEmpty() -> wide("empty") { EmptyNotice(text(R.string.nothing_here), kind.icon, message = text(R.string.kind_empty, text(kind.title))) }
                    // Series as the web app shows them: a grid of their first covers.
                    kind == ResourceKind.Series -> items(shown, key = { it.id }, contentType = { "series" }) { SeriesCard(it, layout.cellWidth.dp) }
                    else -> rows(shown, "browse.item") {
                        // A namespace's tab doesn't repeat it on each row.
                        ResourceRow(it, kind, "browse.item", showsNamespace = scope == TagScope.All)
                    }
                }
            }
        }
    }
}

/** Rows across a [CoverGrid], as close together as a list's. */
private fun LazyGridScope.rows(items: List<ResourceSummary>, prefix: String, row: @Composable (ResourceSummary) -> Unit) {
    items.forEach { item -> wide("$prefix.${item.id}") { Box(Modifier.closer()) { row(item) } } }
}

/** Draws a row up into the grid's spacing, leaving a list's between rows. */
private fun Modifier.closer(): Modifier = layout { measurable, constraints ->
    val placeable = measurable.measure(constraints)
    val up = 14.dp.roundToPx()
    layout(placeable.width, (placeable.height - up).coerceAtLeast(0)) { placeable.place(0, 0) }
}

/** Lets a row that scrolls sideways run to the page's edges. */
private fun Modifier.bleed(margin: Dp): Modifier = layout { measurable, constraints ->
    val extra = margin.roundToPx() * 2
    val placeable = measurable.measure(constraints.copy(minWidth = 0, maxWidth = constraints.maxWidth + extra))
    layout(constraints.maxWidth, placeable.height) { placeable.place(-extra / 2, 0) }
}

/** A Series as the web app's grid shows one: its first cover, its name, and how many Books it has. */
@Composable
private fun SeriesCard(item: ResourceSummary, width: Dp) {
    val model = LocalModel.current
    val count = booksCount(item.bookCount)
    val spoken = "${item.name}, $count"
    Column(
        Modifier
            .testTag("browse.item")
            .pressable(scale = 0.96f) { model.push(Route.Resource(ResourceKind.Series, item.id, item.name)) }
            .semantics { contentDescription = spoken },
        Arrangement.spacedBy(6.dp),
    ) {
        val first = item.previews.firstOrNull()
        Cover(first ?: BookSummary(0, 0, item.name, "", "", "", emptyList()), width, Modifier.padding(bottom = 2.dp))
        Text(item.name, Modifier.clearAndSetSemantics {}, style = Type.subheadline.semibold, maxLines = if (Theme.largeText) 5 else 2, overflow = TextOverflow.Ellipsis)
        CountBadge(count, Modifier.clearAndSetSemantics {})
    }
}

// One resource

/**
 * One Series, Person, Genre, Tag, or Publisher: its name, description, and
 * other names, and its Books. A Series' are in its order with their
 * numbers; a Person's are the Books they wrote and the ones they narrated.
 * A Publisher's page, as the web's, links up its tree and lists its child
 * Publishers over its Files, which include theirs: a publisher belongs to
 * a File, not a Book.
 */
@Composable
fun ResourceScreen(kind: ResourceKind, id: Long, name: String) {
    val found by observed("detail", kind, id) { Read(readResource(it, kind, id)) }
    val books by observed("books", kind, id) { resourceBooks(it, kind, id) }
    val narrated by observed("narrated", kind, id) { if (kind == ResourceKind.Person) resourceBooks(it, kind, id, narrated = true) else emptyList() }
    val files by observed("files", kind, id) { if (kind == ResourceKind.Publisher) publisherFiles(it, id) else emptyList() }
    val numbers by observed("numbers", kind, id) { if (kind == ResourceKind.Series) seriesNumbers(it, id) else emptyMap() }
    val detail = found?.value

    // A namespaced Tag's name without its prefix, which its header names.
    // A whole Series downloads in one tap, for a trip.
    PushedPage(detail?.shownName ?: name, { if (kind == ResourceKind.Series) DownloadAllButton(seriesId = id) }) {
        val authored = books
        val read = narrated
        val published = files
        val numbered = numbers
        if (found != null && authored != null && read != null && published != null && numbered != null) {
            CoverGrid(Modifier.testTag("resource.grid")) { layout ->
                if (detail == null) {
                    wide("gone") { EmptyNotice(text(R.string.resource_gone), kind.icon) }
                    return@CoverGrid
                }
                wide("header") { ResourceHeader(detail, counts(detail, authored.size)) }
                if (detail.children.isNotEmpty()) {
                    wide("children") { GridHeading(text(R.string.child_publishers)) }
                    rows(detail.children, "child") { ResourceRow(it, ResourceKind.Publisher, "resource.child", showsParent = false) }
                }
                if (kind == ResourceKind.Publisher) {
                    if (published.isNotEmpty()) wide("files") { GridHeading(text(R.string.files_heading)) }
                    published.forEach { file -> wide("file.${file.id}") { Box(Modifier.closer()) { ResourceFileRow(file) } } }
                } else if (kind == ResourceKind.Person) {
                    if (authored.isNotEmpty()) wide("authored") { GridHeading(text(R.string.books_authored_heading)) }
                    books(authored, layout)
                    if (read.isNotEmpty()) wide("narrated") { GridHeading(text(R.string.books_narrated_heading)) }
                    books(read, layout, prefix = "narrated")
                } else {
                    wide("heading") { GridHeading(text(if (kind == ResourceKind.Series) R.string.books_in_series else R.string.books_heading)) }
                    books(authored, layout, numbered)
                }
            }
        }
    }
}

/** A heading in a [CoverGrid], whose spacing is already around it. */
@Composable
fun GridHeading(title: String, count: String? = null) {
    Row(Modifier.padding(top = 4.dp), Arrangement.spacedBy(8.dp)) {
        Text(title, Modifier.alignByBaseline().semantics { heading() }, style = Type.title3.semibold)
        if (count != null) Text(count, Modifier.alignByBaseline(), Theme.mutedForeground, style = Type.subheadline)
    }
}

@Composable
private fun counts(detail: ResourceDetail, authored: Int): List<String> = when (detail.kind) {
    ResourceKind.Publisher -> listOfNotNull(
        countOf(R.plurals.files, detail.fileCount),
        if (detail.subPublisherFileCount > 0) countOf(R.plurals.files_in_sub_publishers, detail.subPublisherFileCount) else null,
    )
    ResourceKind.Person -> listOfNotNull(
        if (authored > 0) countOf(R.plurals.books_authored, authored) else null,
        // Files, as the web and the People list count a narrator.
        if (detail.narratedFiles > 0) countOf(R.plurals.files_narrated, detail.narratedFiles) else null,
    )
    else -> listOf(booksCount(authored))
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ResourceHeader(detail: ResourceDetail, counts: List<String>) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        // A namespaced Tag's namespace, over it as the web shows it.
        detail.namespace?.let { namespace ->
            val spoken = text(R.string.namespace_label, namespace)
            Text(
                namespace, Modifier.testTag("resource.namespace").semantics { contentDescription = spoken },
                Theme.mutedForeground, style = Type.footnote.semibold,
            )
        }
        // A Publisher's parents, as the web's breadcrumbs name them.
        if (detail.ancestors.isNotEmpty()) {
            val partOf = text(R.string.part_of_links)
            Text(
                linkedText {
                    muted(partOf)
                    detail.ancestors.forEachIndexed { index, ancestor ->
                        if (index > 0) muted(" › ")
                        link(ancestor.name, Route.Resource(ResourceKind.Publisher, ancestor.id, ancestor.name))
                    }
                },
                Modifier.testTag("resource.ancestors"), style = Type.footnote.semibold,
            )
        }
        // Its counts, as the web app badges them under the name.
        FlowRow(Modifier.semantics(mergeDescendants = true) {}, Arrangement.spacedBy(6.dp), Arrangement.spacedBy(6.dp)) { counts.forEach { CountBadge(it) } }
        detail.description?.takeIf(String::isNotEmpty)?.let { description ->
            ExpandableText(remember(description) { plainText(description) }, "resource.description", lines = 4)
        }
        if (detail.aliases.isNotEmpty()) {
            Text(text(R.string.also_known_as, detail.aliases.joinToString(", ")), color = Theme.mutedForeground, style = Type.footnote)
        }
    }
}

/**
 * A File in a resource's list, as the web's file lists show one: its cover,
 * name, its Book's authors, its format, and its length, pages, or words.
 * Tapping it opens the File's page.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ResourceFileRow(file: ResourceFile) {
    val model = LocalModel.current
    val resources = resources()
    val name = file.displayName.ifEmpty { FileTypes.label(file.fileType) }
    // Its Book's authors, or the Book's title, as the web's line.
    val subtitle = file.book.authors.ifEmpty { file.book.title }
    val seconds = file.durationSeconds?.takeIf { FileTypes.isAudiobook(file.fileType) && it > 0 }
    val pages = file.pageCount?.takeIf { (file.fileType == "cbz" || file.fileType == "pdf") && it > 0 }
    // Length, pages, or words, whichever the File's kind has, as the web's.
    val fact = seconds?.let(Format::duration) ?: pages?.let(resources::pages) ?: file.wordCount?.takeIf { it > 0 }?.let(resources::words)
    val spoken = listOfNotNull(name, subtitle, FileTypes.label(file.fileType), fact).joinToString(", ")
    Card(
        Modifier.testTag("resource.file").fillMaxWidth().semantics { contentDescription = spoken }, Theme.rowShape,
        onClick = { model.push(Route.File(file.book.id, file.id)) },
    ) {
        Row(Modifier.clearAndSetSemantics {}.padding(10.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            FileCover(file.id, file.fileType, file.coverVersion, file.book)
            Column(Modifier.weight(1f), Arrangement.spacedBy(4.dp)) {
                Text(name, style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                OneLine(subtitle, color = Theme.mutedForeground, style = Type.footnote)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                    FileTypeChip(file.fileType)
                    if (fact != null) Text(fact, color = Theme.mutedForeground, style = Type.caption)
                }
            }
        }
    }
}
