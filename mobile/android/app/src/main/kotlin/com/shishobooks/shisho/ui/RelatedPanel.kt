package com.shishobooks.shisho.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookRelated
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.Route

private enum class RelatedTab(val label: Int, val tag: String) {
    Series(R.string.label_series, "series"), Author(R.string.related_author, "author"), Lists(R.string.lists, "lists")
}

/**
 * The Books near this one, as the web Book page's Related panel shows them:
 * a tab for the rest of its Series, its first author's Books, and the Lists
 * it's on, led by To Read. Each tab is a window about four and a half Books
 * tall, opened on this Book. selected is the tab picked on this page, or
 * null for its first.
 */
@Composable
fun RelatedPanel(bookId: Long, related: BookRelated, selected: String?, select: (String?) -> Unit, modifier: Modifier = Modifier) {
    fun groups(tab: RelatedTab) = when (tab) {
        RelatedTab.Series -> related.series
        RelatedTab.Author -> listOfNotNull(related.author)
        RelatedTab.Lists -> related.lists
    }
    val tabs = RelatedTab.entries.filter { groups(it).isNotEmpty() }
    val active = tabs.firstOrNull { it.tag == selected } ?: tabs.firstOrNull() ?: return
    Column(modifier.testTag("book.related"), Arrangement.spacedBy(12.dp)) {
        TabStrip(tabs, active, related.lists.size) { tab ->
            // The first tab is the default, kept as none, so the next Book
            // opens on its own first tab.
            select(tab.tag.takeIf { tab != tabs.first() })
        }
        Window(bookId, active, groups(active), selected)
    }
}

/** The web's tab list: the tabs over a hairline, the open one underlined. */
@Composable
private fun TabStrip(tabs: List<RelatedTab>, active: RelatedTab, lists: Int, pick: (RelatedTab) -> Unit) {
    Box {
        Hairline(Modifier.align(Alignment.BottomStart))
        Row(Modifier.horizontalScroll(rememberScrollState()), Arrangement.spacedBy(4.dp)) {
            tabs.forEach { tab ->
                val on = tab == active
                Column(
                    Modifier
                        .testTag("book.related.${tab.tag}")
                        .width(IntrinsicSize.Max)
                        .selectable(on, role = Role.Tab) { pick(tab) },
                ) {
                    Row(
                        Modifier.heightIn(min = 46.dp).padding(horizontal = 12.dp),
                        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
                    ) {
                        Text(text(tab.label), color = if (on) Theme.foreground else Theme.mutedForeground, style = Type.footnote.medium, maxLines = 1)
                        if (tab == RelatedTab.Lists) {
                            Text(
                                lists.toString(), Modifier.background(Theme.muted, CircleShape).padding(horizontal = 6.dp, vertical = 1.dp),
                                Theme.mutedForeground, style = Type.caption2.semibold.tabular,
                            )
                        }
                    }
                    Box(Modifier.fillMaxWidth().height(2.dp).background(if (on) Theme.primary else Color.Transparent))
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Window(bookId: Long, tab: RelatedTab, groups: List<BookRelated.Group>, selected: String?) {
    // A heading and four and a half rows tall, as on the web, so the cut-off
    // row says the window scrolls. Both grow with the text size.
    val scale = LocalDensity.current.fontScale.coerceAtLeast(1f)
    val row = 56.dp * scale
    val heading = 26.dp * scale
    val rows = groups.sumOf { it.lines.size }
    val height = minOf(heading + row * 4.5f, heading * groups.size + row * rows)
    val density = LocalDensity.current
    // Opened on this Book, centered, as the web's window opens.
    val state = remember(tab, bookId) {
        var index = 0
        var current: Int? = null
        for (group in groups) {
            index++
            val here = group.lines.indexOfFirst { it.book.id == bookId }
            if (here >= 0 && current == null) current = index + here
            index += group.lines.size
        }
        LazyListState(current ?: 0, if (current == null) 0 else with(density) { -((height - row) / 2).roundToPx() })
    }
    Card {
        LazyColumn(Modifier.padding(6.dp).height(height), state) {
            groups.forEachIndexed { index, group ->
                stickyHeader(key = "heading.$index") { GroupHeading(group, heading) }
                items(group.lines, key = { "$index.${it.book.id}" }) { line -> RelatedLine(line, line.book.id == bookId, row, selected) }
            }
        }
    }
}

/**
 * A group's heading, which stays in view while its Books scroll: its name,
 * linked to its page, and how many Books it has.
 */
@Composable
private fun GroupHeading(group: BookRelated.Group, height: Dp) {
    val model = LocalModel.current
    val (name, route) = when (val source = group.source) {
        is BookRelated.Source.Series -> source.name to Route.Resource(ResourceKind.Series, source.id, source.name)
        is BookRelated.Source.Person -> source.name to Route.Resource(ResourceKind.Person, source.id, source.name)
        is BookRelated.Source.List -> source.name to Route.List(source.id, source.name, source.localId)
        BookRelated.Source.ToRead -> text(R.string.status_to_read) to null
    }
    Row(
        Modifier.fillMaxWidth().background(Theme.card).heightIn(min = height).padding(horizontal = 6.dp).semantics { heading() },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        OneLine(
            name,
            Modifier.weight(1f, fill = false).then(if (route == null) Modifier else Modifier.testTag("book.related.heading").clickable(role = Role.Button) { model.push(route) }),
            style = Type.caption.medium.copy(textDecoration = if (route == null) null else TextDecoration.Underline),
        )
        Text(" · " + booksCount(group.total), color = Theme.mutedForeground, style = Type.caption.medium, maxLines = 1)
    }
}

/**
 * One Book in a tab: its cover, a small line (its number, year, or place),
 * and its title. This Book is marked, not linked. Opening another carries
 * the tab along, as the web's links do.
 */
@Composable
private fun RelatedLine(line: BookRelated.Line, current: Boolean, height: Dp, tab: String?) {
    val model = LocalModel.current
    val resources = resources()
    val meta = listOfNotNull(line.meta?.let(resources::relatedMeta), if (current) text(R.string.this_book) else null).joinToString(" · ")
    val spoken = listOf(meta, line.book.title).filter(String::isNotEmpty).joinToString(", ")
    val shape = RoundedCornerShape(6.dp)
    Row(
        Modifier
            .clip(shape)
            .then(
                if (current) {
                    Modifier.background(Theme.muted).semantics(mergeDescendants = true) {}
                } else {
                    Modifier.testTag("book.related.book").clickable(role = Role.Button) { model.push(Route.Book(line.book.id, tab)) }.semantics { contentDescription = spoken }
                },
            )
            .fillMaxWidth()
            .height(height)
            .padding(horizontal = 6.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Box(Modifier.width(32.dp).height(48.dp), Alignment.Center) { Cover(line.book, 32.dp) }
        Column(Modifier.weight(1f), Arrangement.spacedBy(1.dp)) {
            if (meta.isNotEmpty()) OneLine(meta, color = Theme.mutedForeground, style = Type.caption)
            Text(line.book.title, style = Type.subheadline, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}
