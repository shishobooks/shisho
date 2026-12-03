package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.ListSummary
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.list as readList
import com.shishobooks.shisho.core.listBooks
import com.shishobooks.shisho.core.lists as readLists
import com.shishobooks.shisho.core.plainText

/**
 * The user's Lists and the ones shared with them, read from the device, as
 * the web app's Lists page shows them.
 */
@Composable
fun ListsScreen() {
    val lists by observed("lists") { readLists(it) }
    val state = rememberLazyGridState()
    val headingSettled = with(LocalDensity.current) { 24.dp.roundToPx() }
    val showsTitle by remember { derivedStateOf { state.firstVisibleItemIndex > 0 || state.firstVisibleItemScrollOffset > headingSettled } }
    ScrollToTop(AppTab.Lists, state)
    Column {
        RootTopBar(text(R.string.lists), showsTitle)
        val shown = lists
        if (shown != null) {
            Refreshable {
                Box(Modifier.fillMaxSize(), Alignment.TopCenter) {
                    LazyVerticalGrid(
                        GridCells.Fixed(1), Modifier.widthIn(max = 680.dp).fillMaxSize(), state,
                        contentPadding = PaddingValues(start = PageMargin, end = PageMargin, bottom = 32.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        wide("heading") {
                            Column(Modifier.padding(top = 4.dp, bottom = 8.dp)) {
                                TabHeading(text(R.string.lists))
                                AppNotices()
                                Text(text(R.string.lists_hint), Modifier.padding(top = 2.dp), Theme.mutedForeground, style = Type.subheadline)
                            }
                        }
                        if (shown.isEmpty()) wide("empty") { EmptyNotice(text(R.string.no_lists), Lucide.List, Modifier.testTag("lists.empty"), text(R.string.no_lists_hint)) }
                        items(shown, key = { it.id }, contentType = { "list" }) { ListRow(it) }
                    }
                }
            }
        }
    }
}

/**
 * A List as the web app's Lists page shows one: its name over its
 * description, what the user may do with it when it's someone else's, and
 * how many Books it has.
 */
@Composable
private fun ListRow(list: ListSummary) {
    val model = LocalModel.current
    val description = list.description?.takeIf(String::isNotEmpty)?.let { remember(it) { plainText(it) } }
    val shared = list.permission != "owner"
    Card(Modifier.testTag("lists.row").fillMaxWidth(), Theme.rowShape, onClick = { model.push(Route.List(list.id, list.name)) }) {
        val counts: @Composable () -> Unit = {
            if (shared) {
                Text(
                    resources().permissionName(list.permission),
                    Modifier.border(1.dp, Theme.border, RoundedCornerShape(6.dp)).padding(horizontal = 8.dp, vertical = 3.dp), style = Type.caption.medium,
                )
            }
            CountBadge(booksCount(list.bookCount))
        }
        val stacked = Theme.largeText
        Column(Modifier.padding(12.dp), Arrangement.spacedBy(8.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
                    Text(list.name, style = Type.callout.medium)
                    val line = description ?: if (shared) text(R.string.shared_by, list.ownerName) else null
                    if (line != null) OneLine(line, color = Theme.mutedForeground, style = Type.footnote)
                }
                if (!stacked) counts()
            }
            if (stacked) Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) { counts() }
        }
    }
}

/** What someone may do with a List, as its badge names it. */
private fun Resources.permissionName(permission: String): String = when (permission) {
    "viewer" -> getString(R.string.permission_viewer)
    "editor" -> getString(R.string.permission_editor)
    "manager" -> getString(R.string.permission_manager)
    else -> permission
}

/** What someone may do with a List, in a sentence. */
private fun Resources.permissionText(permission: String): String = when (permission) {
    "viewer" -> getString(R.string.can_view)
    "editor" -> getString(R.string.can_edit)
    "manager" -> getString(R.string.can_manage)
    else -> permission
}

/** A List's Books, in the order the List's people chose for it. */
@Composable
fun ListScreen(id: Long, name: String) {
    val found by observed("list", id) { Read(readList(it, id)) }
    val books by observed("books", id) { listBooks(it, id) }
    val list = found?.value
    PushedPage(list?.name ?: name, { DownloadAllButton(listId = id) }) {
        val shown = books
        if (found != null && shown != null) {
            CoverGrid(Modifier.testTag("list.grid")) { layout ->
                if (list == null) {
                    wide("gone") { EmptyNotice(text(R.string.list_gone), Lucide.ListX) }
                    return@CoverGrid
                }
                wide("header") {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        list.description?.takeIf(String::isNotEmpty)?.let { description ->
                            Text(remember(description) { plainText(description) }, color = Theme.mutedForeground, style = Type.subheadline)
                        }
                        if (list.shares.isNotEmpty()) Shares(list)
                        GridHeading(text(R.string.books_heading), booksCount(shown.size))
                    }
                }
                if (shown.isEmpty()) wide("empty") { EmptyNotice(text(R.string.no_books), Lucide.Book, message = text(R.string.no_books_hint)) }
                books(shown, layout)
            }
        }
    }
}

@Composable
private fun Shares(list: ListSummary) {
    val resources = resources()
    val people = list.shares.joinToString(", ") { resources.getString(R.string.share_person, it.username, resources.permissionText(it.permission)) }
    Row(Modifier.testTag("list.shares"), Arrangement.spacedBy(6.dp)) {
        Icon(Lucide.Users, 14.dp, Modifier.padding(top = 2.dp), Theme.mutedForeground)
        Text(text(R.string.shared_with, people), color = Theme.mutedForeground, style = Type.footnote)
    }
}
