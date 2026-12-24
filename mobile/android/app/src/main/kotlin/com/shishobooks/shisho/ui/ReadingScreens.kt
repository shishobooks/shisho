package com.shishobooks.shisho.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.HistoryDays
import com.shishobooks.shisho.core.HistoryEntry
import com.shishobooks.shisho.core.HistoryRules
import com.shishobooks.shisho.core.ReadThroughDeletion
import com.shishobooks.shisho.core.ReadingChange
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.history as readHistory
import com.shishobooks.shisho.core.toReadBooks
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/** A list page's rows are no wider than this, centered on a tablet. */
private val ListWidth = 680.dp

// To Read

/**
 * To Read, in the user's order, which they change by dragging a row's
 * handle, or from its press-and-hold menu, offline or not, and swiping a row
 * takes it off. The latest move of each Book wins when it syncs (ADR 0024).
 */
@Composable
fun ToReadScreen() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val books by observed("books") { toReadBooks(it) }
    val list = rememberLazyListState()
    val change: (ReadingChange) -> Unit = { scope.record(model, it) }
    val order = rememberDragOrder(list, books, BookSummary::id) { change(ReadingChange.MoveToRead(it.book, it.after)) }
    PushedPage(text(R.string.to_read)) {
        val shown = books ?: return@PushedPage
        LazyColumn(Modifier.fillMaxSize(), list, PaddingValues(bottom = 32.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (shown.isEmpty()) {
                // In the list, so it can still be pulled to refresh.
                item("empty") { EmptyNotice(text(R.string.to_read_empty), Lucide.Clock, message = text(R.string.to_read_empty_hint)) }
            }
            itemsIndexed(order.rows, key = { _, book -> book.id }) { index, book ->
                ToReadRow(book, index + 1, order, { change(ReadingChange.RemoveFromToRead(book.id)) }, Modifier.dragPlace(this, order, book.id))
            }
        }
    }
}

/**
 * A Book on To Read: its place, its row, and the handle that drags it.
 * Pressing and holding offers moving it to the top or bottom and taking it
 * off, and swiping it takes it off; TalkBack has those and moving it up and
 * down as actions. Each moves this Book by its id, whatever order shows.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ToReadRow(book: BookSummary, place: Int, order: DragOrder<*>, remove: () -> Unit, modifier: Modifier) {
    val model = LocalModel.current
    var menu by remember { mutableStateOf(false) }
    val reorder = order.order
    val dragging = reorder.dragged == book.id
    val open = { model.push(Route.Book(book)) }
    val spoken = text(R.string.to_read_row_spoken, place, listOfNotNull(book.title, book.authors.takeIf(String::isNotEmpty)).joinToString(", "))
    val up = text(R.string.move_up)
    val down = text(R.string.move_down)
    val toTop = text(R.string.move_to_top)
    val toBottom = text(R.string.move_to_bottom)
    val removeLabel = text(R.string.remove_from_to_read)
    Box(modifier.widthIn(max = ListWidth).fillMaxWidth()) {
        SwipeRow(text(R.string.remove), Lucide.Trash, "toRead.remove", remove, enabled = reorder.dragged == null, stays = true) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .then(if (dragging) Modifier.shadow(8.dp, RoundedCornerShape(10.dp)) else Modifier)
                    .background(Theme.background, RoundedCornerShape(10.dp))
                    .padding(start = PageMargin - 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier
                        .weight(1f)
                        .testTag("toRead.row")
                        // Cleared on the row itself, so the one node holds both
                        // its id and its words (mobile/AGENTS.md).
                        .clearAndSetSemantics {
                            contentDescription = spoken
                            role = Role.Button
                            onClick {
                                open()
                                true
                            }
                            onLongClick {
                                menu = true
                                true
                            }
                            customActions = listOfNotNull(
                                CustomAccessibilityAction(up) {
                                    order.send(order.order.up(book.id))
                                    true
                                }.takeIf { reorder.canMoveUp(book.id) },
                                CustomAccessibilityAction(down) {
                                    order.send(order.order.down(book.id))
                                    true
                                }.takeIf { reorder.canMoveDown(book.id) },
                                CustomAccessibilityAction(removeLabel) {
                                    remove()
                                    true
                                },
                            )
                        }
                        .combinedClickable(role = Role.Button, onLongClick = { menu = true }, onClick = open)
                        .padding(horizontal = 4.dp, vertical = 6.dp),
                ) {
                    BookRow(book, place)
                }
                // Drags the row; TalkBack moves it with the row's actions.
                // A lone Book has nowhere to go, so it has none, as on iOS.
                if (order.rows.size > 1) {
                    Box(Modifier.dragHandle(order, book.id).clearAndSetSemantics {}.size(48.dp), Alignment.Center) {
                        Icon(Lucide.GripVertical, 18.dp, tint = Theme.mutedForeground)
                    }
                } else {
                    Spacer(Modifier.width(PageMargin - 4.dp))
                }
                ChoiceMenu(menu, { menu = false }) {
                    if (reorder.canMoveUp(book.id)) {
                        MenuItem(toTop, "toRead.moveToTop", {
                            menu = false
                            order.send(order.order.toTop(book.id))
                        }, Lucide.ArrowUp)
                    }
                    if (reorder.canMoveDown(book.id)) {
                        MenuItem(toBottom, "toRead.moveToBottom", {
                            menu = false
                            order.send(order.order.toBottom(book.id))
                        }, Lucide.ArrowDown)
                    }
                    MenuItem(removeLabel, "toRead.menuRemove", {
                        menu = false
                        remove()
                    }, Lucide.Trash, destructive = true)
                }
            }
        }
        if (!dragging) Hairline(Modifier.align(Alignment.BottomStart).padding(start = PageMargin + 34.dp))
    }
}

/** A Book in a list: its cover, title, and authors, with its place when it has one. */
@Composable
fun BookRow(book: BookSummary, place: Int? = null) {
    Row(Modifier.fillMaxWidth().heightIn(min = 60.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        if (place != null) {
            Text(place.toString(), Modifier.widthIn(min = 22.dp), Theme.mutedForeground, style = Type.footnote.semibold.tabular, maxLines = 1)
        }
        Cover(book, 44.dp)
        Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
            Text(book.title, style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (book.authors.isNotEmpty()) OneLine(book.authors, color = Theme.mutedForeground, style = Type.footnote)
        }
    }
}

// Reading History

/**
 * Every Read-through, the ones underway first, then by when each ended, as
 * the web's Reading History lists them. One holding a change or reading the
 * server hasn't confirmed has a small mark. Swiping one, or pressing and
 * holding it, deletes it.
 */
@Composable
fun ReadingHistoryScreen() {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val entries by observed("entries") { readHistory(it) }
    var deleting by remember { mutableStateOf<HistoryEntry?>(null) }
    // The feed can replace a Read-through made here with the server's while
    // its confirmation is open, which would then delete nothing: it closes,
    // and the row is there under its new id to delete again.
    LaunchedEffect(entries) {
        val shown = entries ?: return@LaunchedEffect
        if (deleting?.let { entry -> shown.none { it.id == entry.id } } == true) deleting = null
    }
    PushedPage(text(R.string.reading_history)) {
        val shown = entries ?: return@PushedPage
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 32.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            if (shown.isEmpty()) {
                // In the list, so it can still be pulled to refresh.
                item("empty") { EmptyNotice(text(R.string.no_history), Lucide.History, message = text(R.string.no_history_hint)) }
            }
            items(shown, key = { it.id }) { entry -> HistoryListRow(entry) { deleting = entry } }
        }
    }
    deleting?.let { entry ->
        val message = when (HistoryRules.deletion(entry)) {
            ReadThroughDeletion.Unlinked -> R.string.delete_read_through_unlinked
            ReadThroughDeletion.Underway -> R.string.delete_read_through_underway
            ReadThroughDeletion.Ended -> R.string.delete_read_through_ended
        }
        ConfirmDialog(
            text(R.string.delete_read_through_title), text(R.string.delete), "history.delete.confirm", { deleting = null }, text(message),
            cancelTag = "history.delete.cancel",
        ) {
            deleting = null
            scope.record(model, ReadingChange.DeleteReadThrough(entry.id))
        }
    }
}

/** A Read-through on Reading History, opening its Book, which swiping or its menu deletes. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun HistoryListRow(entry: HistoryEntry, delete: () -> Unit) {
    val model = LocalModel.current
    var menu by remember { mutableStateOf(false) }
    val book = entry.book
    val open = { if (book != null) model.push(Route.Book(book)) }
    val spoken = historySpoken(entry)
    val deleteLabel = text(R.string.delete_read_through)
    Box(Modifier.widthIn(max = ListWidth).fillMaxWidth()) {
        SwipeRow(text(R.string.delete), Lucide.Trash, "history.delete", delete) {
            Box(
                Modifier
                    .background(Theme.background)
                    .testTag("history.row")
                    // Said in words, on the one node with its id, since TalkBack
                    // drops the pending mark's meaning otherwise.
                    .clearAndSetSemantics {
                        contentDescription = spoken
                        role = Role.Button
                        if (book == null) disabled()
                        onClick {
                            open()
                            book != null
                        }
                        onLongClick {
                            menu = true
                            true
                        }
                        customActions = listOf(
                            CustomAccessibilityAction(deleteLabel) {
                                delete()
                                true
                            },
                        )
                    }
                    .combinedClickable(role = Role.Button, onLongClick = { menu = true }, onClick = open)
                    .fillMaxWidth()
                    .padding(horizontal = PageMargin, vertical = 6.dp),
            ) {
                HistoryRow(entry)
            }
        }
        Hairline(Modifier.align(Alignment.BottomStart).padding(start = PageMargin + 56.dp))
        ChoiceMenu(menu, { menu = false }) {
            MenuItem(text(R.string.delete), "history.menuDelete", {
                menu = false
                delete()
            }, Lucide.Trash, destructive = true)
        }
    }
}

/**
 * A Read-through as Reading History lists it: its Book's cover and names, its
 * outcome, its days, and whether it's synced. Drawn only: what it sits in
 * says [historySpoken] to TalkBack.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun HistoryRow(entry: HistoryEntry) {
    val status = HistoryRules.status(entry)
    Row(Modifier.fillMaxWidth().heightIn(min = 70.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        val book = entry.book
        if (book != null) {
            Cover(book, 44.dp)
        } else {
            Box(Modifier.width(44.dp).heightIn(min = 66.dp).background(Theme.muted, RoundedCornerShape(4.dp)))
        }
        Column(Modifier.weight(1f), Arrangement.spacedBy(3.dp)) {
            Text(entry.title ?: text(R.string.unknown_book), style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (entry.authors.isNotEmpty()) OneLine(entry.authors, color = Theme.mutedForeground, style = Type.footnote)
            // Wraps rather than squeezing the days at large text.
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(2.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                Text(historyOutcome(status), color = statusColor(status), style = Type.caption.semibold)
                Text(historyDays(entry), color = Theme.mutedForeground, style = Type.caption)
                resources().paceLine(entry.pace)?.let { Text(it, color = Theme.mutedForeground, style = Type.caption) }
                if (entry.pending) PendingMark()
            }
        }
    }
}

/** What TalkBack says of a Read-through, the pending mark in words. */
@Composable
fun historySpoken(entry: HistoryEntry): String = listOfNotNull(
    entry.title ?: text(R.string.unknown_book),
    entry.authors.takeIf(String::isNotEmpty),
    historyOutcome(HistoryRules.status(entry)),
    historyDays(entry),
    resources().paceLine(entry.pace),
    text(R.string.not_synced_yet).takeIf { entry.pending },
).joinToString(", ")

/** How Reading History names a Read-through's outcome, as the web's `readThroughOutcomeLabel`. */
@Composable
private fun historyOutcome(status: String): String = text(
    when (status) {
        "currently_reading" -> R.string.history_reading
        "paused" -> R.string.status_paused
        "read" -> R.string.finished
        else -> R.string.status_did_not_finish
    },
)

/** A Read-through's days, as the web's `readThroughDatesLabel` says them, such as "Mar 1, 2026 to Mar 9, 2026". */
@Composable
private fun historyDays(entry: HistoryEntry): String {
    val format = remember { DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM) }
    val day: (LocalDate) -> String = { format.format(it) }
    return when (val days = HistoryRules.days(entry)) {
        is HistoryDays.Started -> text(R.string.history_started, day(days.begin))
        HistoryDays.StartUnknown -> text(R.string.history_start_unknown)
        is HistoryDays.Between -> text(R.string.from_to, day(days.begin), day(days.end))
        is HistoryDays.Ended -> text(R.string.history_ended, day(days.end))
        is HistoryDays.StartedEndUnknown -> text(R.string.history_started_end_unknown, day(days.begin))
        HistoryDays.Unknown -> text(R.string.history_dates_unknown)
    }
}
