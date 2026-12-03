package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.ListAbilities
import com.shishobooks.shisho.core.ListSummary
import com.shishobooks.shisho.core.ReadingChange
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.currentListId
import com.shishobooks.shisho.core.list as readList
import com.shishobooks.shisho.core.listAbilities
import com.shishobooks.shisho.core.listBooks
import com.shishobooks.shisho.core.listLocalId
import com.shishobooks.shisho.core.listOrder
import com.shishobooks.shisho.core.lists as readLists
import com.shishobooks.shisho.core.plainText

/**
 * The user's Lists and the ones shared with them, read from the device, as
 * the web app's Lists page shows them.
 */
@Composable
fun ListsScreen() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val lists by observed("lists") { readLists(it) }
    var making by rememberSaveable { mutableStateOf(false) }
    val state = rememberLazyGridState()
    val headingSettled = with(LocalDensity.current) { 24.dp.roundToPx() }
    val showsTitle by remember { derivedStateOf { state.firstVisibleItemIndex > 0 || state.firstVisibleItemScrollOffset > headingSettled } }
    ScrollToTop(AppTab.Lists, state)
    Column {
        RootTopBar(text(R.string.lists), showsTitle) {
            BarButton(Lucide.Plus, text(R.string.new_list), { making = true }, Modifier.testTag("lists.new"))
        }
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
    if (making) {
        ListFormSheet(text(R.string.new_list), close = { making = false }) { name, ordered ->
            val create = ReadingChange.CreateList(name, null, ordered)
            scope.record(model, create) { id -> if (id != null) model.push(Route.List(id, name, create.localId)) }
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
    Card(Modifier.testTag("lists.row").fillMaxWidth(), Theme.rowShape, onClick = { model.push(Route.List(list.id, list.name, list.localId)) }) {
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

/**
 * A List's Books, in the order the List's people chose for it, with what the
 * user may do with the List under its menu. A List made here and not synced
 * yet has a negative id until the feed brings the server's, and the page
 * follows it there by madeAs, the local id it was made under, which the
 * route carries from where it was opened, so the feed can't take it away
 * before the page looks.
 */
@Composable
fun ListScreen(id: Long, name: String, madeAs: String?) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    // Should the route not carry it, the page looks it up.
    var localId by rememberSaveable(id) { mutableStateOf(madeAs) }
    LaunchedEffect(id) {
        if (id < 0 && localId == null) localId = model.session?.store?.read { listLocalId(it, id) }
    }
    val resolved by observed("listId", id, localId) { currentListId(it, id, localId) }
    val shownId = resolved ?: id
    val found by observed("list", shownId) { Read(readList(it, shownId)) }
    val books by observed("books", shownId) { listBooks(it, shownId) }
    val abilities by observed("abilities", shownId) { listAbilities(it, shownId) }
    val list = found?.value
    var editing by rememberSaveable { mutableStateOf(false) }
    var renaming by rememberSaveable { mutableStateOf(false) }
    var deleting by rememberSaveable { mutableStateOf(false) }
    val can = abilities
    PushedPage(
        list?.name ?: name,
        {
            DownloadAllButton(listId = shownId)
            if (can != null && list != null && (can.canEditBooks || can.canRename || can.canDelete)) {
                ListMenu(can, hasBooks = !books.isNullOrEmpty(), edit = { editing = true }, rename = { renaming = true }, delete = { deleting = true })
            }
        },
    ) {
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
    if (editing) ListEditSheet(shownId, localId, ordered = can?.ordered == true) { editing = false }
    if (renaming) {
        ListFormSheet(text(R.string.rename_list), list?.name ?: name, asksOrdered = false, close = { renaming = false }) { renamed, _ ->
            scope.record(model, ReadingChange.RenameList(shownId, renamed, madeAs = localId))
        }
    }
    if (deleting) {
        ConfirmDialog(
            text(R.string.delete_list_title), text(R.string.delete), "list.delete.confirm", { deleting = false },
            text(R.string.delete_list_message),
        ) {
            deleting = false
            scope.record(model, ReadingChange.DeleteList(shownId, madeAs = localId))
            model.leaveDeletedList()
        }
    }
}

/** What the user may do with a List: edit its Books, rename it, or delete it. */
@Composable
private fun ListMenu(can: ListAbilities, hasBooks: Boolean, edit: () -> Unit, rename: () -> Unit, delete: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        BarButton(Lucide.Ellipsis, text(R.string.list_actions), { open = true }, Modifier.testTag("list.menu"))
        ChoiceMenu(open, { open = false }) {
            if (can.canEditBooks && hasBooks) {
                MenuItem(text(if (can.ordered) R.string.reorder_or_remove_books else R.string.remove_books), "list.edit", {
                    open = false
                    edit()
                }, Lucide.GripVertical)
            }
            if (can.canRename) {
                MenuItem(text(R.string.rename), "list.rename", {
                    open = false
                    rename()
                }, Lucide.Pencil)
            }
            if (can.canDelete) {
                MenuItem(text(R.string.delete_list), "list.delete", {
                    open = false
                    delete()
                }, Lucide.Trash, destructive = true)
            }
        }
    }
}

/**
 * A List's Books to remove, and in an ordered List, to drag into a new
 * order by their handles, offline or not. The latest move of each Book wins
 * when it syncs. TalkBack moves and removes them through each row's actions.
 * Each change names the List by madeAs too, the local id of a List made on
 * this device, should the feed replace listId as it's recorded.
 */
@Composable
private fun ListEditSheet(listId: Long, madeAs: String?, ordered: Boolean, close: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    // The manual order, which this sheet changes.
    val found by observed("listEdit", listId) { db ->
        val byId = listBooks(db, listId).associateBy { it.id }
        listOrder(db, listId).mapNotNull(byId::get)
    }
    val list = rememberLazyListState()
    val order = rememberDragOrder(list, found, BookSummary::id) { scope.record(model, ReadingChange.MoveInList(listId, it.book, it.after, madeAs)) }
    Sheet(close) { hide ->
        SheetHeading(text(if (ordered) R.string.reorder_or_remove else R.string.remove_books)) {
            SmallPrimaryButton(text(R.string.done), hide, Modifier.testTag("list.edit.done"))
        }
        LazyColumn(Modifier.sheetEnd(), list, PaddingValues(bottom = 24.dp)) {
            itemsIndexed(order.rows, key = { _, book -> book.id }) { index, book ->
                ListEditRow(
                    book, if (ordered) index + 1 else null, order, { scope.record(model, ReadingChange.RemoveFromList(listId, book.id, madeAs)) },
                    Modifier.dragPlace(this, order, book.id),
                )
            }
        }
    }
}

/**
 * A Book in the List's edit sheet: the button that removes it, its place in
 * an ordered List, and the handle that drags it there. Its moves go by its
 * id, whatever order shows.
 */
@Composable
private fun ListEditRow(book: BookSummary, place: Int?, order: DragOrder<*>, remove: () -> Unit, modifier: Modifier) {
    val reorder = order.order
    val spoken = listOfNotNull(place?.toString(), book.title).joinToString(". ")
    val up = text(R.string.move_up)
    val down = text(R.string.move_down)
    val removeLabel = text(R.string.remove_from_list)
    Row(
        modifier
            .then(if (reorder.dragged == book.id) Modifier.shadow(8.dp, RoundedCornerShape(10.dp)) else Modifier)
            .background(Theme.background, RoundedCornerShape(10.dp))
            .fillMaxWidth()
            .heightIn(min = 56.dp)
            .padding(start = 8.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
        Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
    ) {
        IconButton(remove, Modifier.testTag("list.edit.remove").semantics { contentDescription = removeLabel }) {
            FixedIcon(Lucide.CircleMinus, 22.dp, tint = Theme.destructive)
        }
        Row(
            Modifier
                .weight(1f)
                .testTag("list.edit.row")
                .clearAndSetSemantics {
                    contentDescription = spoken
                    customActions = listOfNotNull(
                        CustomAccessibilityAction(up) {
                            order.send(order.order.up(book.id))
                            true
                        }.takeIf { place != null && reorder.canMoveUp(book.id) },
                        CustomAccessibilityAction(down) {
                            order.send(order.order.down(book.id))
                            true
                        }.takeIf { place != null && reorder.canMoveDown(book.id) },
                        CustomAccessibilityAction(removeLabel) {
                            remove()
                            true
                        },
                    )
                },
            Arrangement.spacedBy(10.dp), Alignment.CenterVertically,
        ) {
            if (place != null) {
                Text(place.toString(), Modifier.widthIn(min = 20.dp), Theme.mutedForeground, style = Type.footnote.medium, textAlign = TextAlign.End)
            }
            Cover(book, 36.dp)
            Column(Modifier.weight(1f), Arrangement.spacedBy(2.dp)) {
                Text(book.title, style = Type.callout.medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (book.authors.isNotEmpty()) OneLine(book.authors, color = Theme.mutedForeground, style = Type.footnote)
            }
        }
        if (place != null) {
            // Drags the row; TalkBack moves it with the row's actions.
            Box(Modifier.dragHandle(order, book.id).clearAndSetSemantics {}.size(44.dp), Alignment.Center) {
                FixedIcon(Lucide.GripVertical, 18.dp, tint = Theme.mutedForeground)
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
