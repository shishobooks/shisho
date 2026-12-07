package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxDefaults
import androidx.compose.material3.SwipeToDismissBoxState
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.shishobooks.shisho.core.ReadingLayer
import com.shishobooks.shisho.core.Reorder
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// The gestures on a list's rows: dragging them into a new order, and
// swiping one to act on it, as iOS's lists have them.

/**
 * Rows of a [LazyColumn][androidx.compose.foundation.lazy.LazyColumn] that
 * the user drags by their handles into a new order, as To Read's and a List's
 * edit sheet are. [Reorder] holds the rules: which order shows, and which move
 * a drop or a row's action records. This adds the rows themselves, kept as
 * they were when a drag started until its drop, so a sync can't take one away
 * and move the others under the finger; and where the finger is: how far the
 * dragged row is drawn from its place so it stays under the finger, which row
 * it's over, and scrolling along while it's held near the list's ends.
 */
@Stable
class DragOrder<T> internal constructor(private val list: LazyListState, private val scope: CoroutineScope, private val key: (T) -> Long) {
    var order by mutableStateOf(Reorder(emptyList()))
        private set

    /** How far the dragged row is drawn from its place in the list. */
    var offset by mutableFloatStateOf(0f)
        private set

    private var latest by mutableStateOf(emptyMap<Long, T>())
    private var held by mutableStateOf<Map<Long, T>?>(null)

    /** The rows to show, in the order shown. */
    val rows by derivedStateOf {
        val byId = held ?: latest
        order.shown.mapNotNull(byId::get)
    }

    /** Records a move; set from the latest composition, so a drag never holds an old one. */
    internal var record: (ReadingLayer.Move) -> Unit = {}

    private var scrolling: Job? = null

    internal fun update(rows: List<T>) {
        latest = rows.associateBy(key)
        order = order.update(rows.map(key))
    }

    internal fun start(id: Long) {
        order = order.start(id)
        if (order.dragged == null) return
        held = latest
        offset = 0f
        scrolling?.cancel()
        // Each frame, so a row held still near an end keeps scrolling.
        scrolling = scope.launch {
            while (true) {
                withFrameNanos {}
                follow()
                scrollAlong()
            }
        }
    }

    internal fun drag(by: Float) {
        offset += by
        follow()
    }

    /** Takes the dragged row to the place of the one it's over. */
    private fun follow() {
        val id = order.dragged ?: return
        val visible = list.layoutInfo.visibleItemsInfo
        val item = visible.firstOrNull { it.key == id } ?: return
        val middle = item.offset + offset + item.size / 2
        val target = visible.firstOrNull { it.key != id && it.key is Long && middle > it.offset && middle < it.offset + it.size } ?: return
        val from = order.shown.indexOf(id)
        val to = order.shown.indexOf(target.key as Long)
        if (from < 0 || to < 0) return
        // Its place moves to where the other was, so it's drawn that much
        // less far from it.
        val place = if (to > from) target.offset + target.size - item.size else target.offset
        offset -= place - item.offset
        order = order.over(target.key as Long)
        // The list keeps the first row in place, which would carry the page
        // with it when that's one of these two.
        val first = list.firstVisibleItemIndex
        if (item.index == first || target.index == first) {
            val scrolled = list.firstVisibleItemScrollOffset
            scope.launch { list.scrollToItem(first, scrolled) }
        }
    }

    /** Near the list's ends, the list scrolls along, carrying the row with the finger. */
    private fun scrollAlong() {
        val id = order.dragged ?: return
        val item = list.layoutInfo.visibleItemsInfo.firstOrNull { it.key == id } ?: return
        val top = item.offset + offset
        val edge = 48f
        val start = list.layoutInfo.viewportStartOffset
        val end = list.layoutInfo.viewportEndOffset
        val scroll = when {
            top < start + edge -> -edge / 4
            top + item.size > end - edge -> edge / 4
            else -> 0f
        }
        if (scroll != 0f) offset += list.dispatchRawDelta(scroll)
    }

    /** Ends the drag, recording the move when it moved the Book, and shows the rows as they are now. */
    internal fun end() {
        scrolling?.cancel()
        scrolling = null
        val (next, move) = order.drop()
        order = next
        held = null
        offset = 0f
        move?.let(record)
    }

    /** Records a row action's move, which [Reorder] works out by the Book's id, showing it at once. */
    fun send(move: ReadingLayer.Move?) {
        val made = move ?: return
        order = order.moved(made)
        record(made)
    }
}

/**
 * The drag order of a list's rows, which follows rows, as the device's copy
 * holds them, each named by key, and records each move with record.
 */
@Composable
fun <T> rememberDragOrder(list: LazyListState, rows: List<T>?, key: (T) -> Long, record: (ReadingLayer.Move) -> Unit): DragOrder<T> {
    val scope = rememberCoroutineScope()
    val order = remember(list) { DragOrder(list, scope, key).apply { rows?.let(::update) } }
    SideEffect { order.record = record }
    LaunchedEffect(order, rows) { rows?.let(order::update) }
    return order
}

/** The handle that drags the row of the Book id. */
fun Modifier.dragHandle(order: DragOrder<*>, id: Long): Modifier = pointerInput(order, id) {
    detectDragGestures(onDragStart = { order.start(id) }, onDragEnd = order::end, onDragCancel = order::end) { change, amount ->
        change.consume()
        order.drag(amount.y)
    }
}

/**
 * Where the row of the Book id, item in its list, is drawn: under the
 * finger, over the others, while it's dragged, and sliding to its new place
 * otherwise.
 */
fun Modifier.dragPlace(item: LazyItemScope, order: DragOrder<*>, id: Long): Modifier {
    val dragging = order.order.dragged == id
    return zIndex(if (dragging) 1f else 0f)
        .graphicsLayer { translationY = if (dragging) order.offset else 0f }
        .then(if (dragging) Modifier else with(item) { Modifier.animateItem(fadeInSpec = null, fadeOutSpec = null) })
}

/**
 * A row that swiping toward its start acts on, as iOS's swipe actions do,
 * showing the action's name and icon under it: tag is the action's id, as
 * iOS's button has it. The row's TalkBack actions and press-and-hold menu
 * stay the other ways in. Once acted on, the row slides back, at once, or
 * when stays, for an action that takes it away, only should it still be
 * there a moment later.
 */
@Composable
fun SwipeRow(
    label: String, icon: Lucide, tag: String, act: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, stays: Boolean = false,
    content: @Composable () -> Unit,
) {
    // Remembered, never saved: a list restores a row's saved state when its
    // key comes back, and SwipeToDismissBox acts again on one restored
    // swiped away, so a Book taken off and added back would go again.
    val threshold = SwipeToDismissBoxDefaults.positionalThreshold
    val state = remember { SwipeToDismissBoxState(SwipeToDismissBoxValue.Settled, threshold) }
    val scope = rememberCoroutineScope()
    SwipeToDismissBox(
        state,
        {
            // Drawn only while swiping, so it can't show past a row's rounded corners at rest.
            if (state.dismissDirection == SwipeToDismissBoxValue.EndToStart) Row(
                // Read through the row's own actions instead.
                Modifier.testTag(tag).clearAndSetSemantics {}.fillMaxSize().background(Theme.destructive).padding(horizontal = 20.dp),
                Arrangement.spacedBy(6.dp, Alignment.End), Alignment.CenterVertically,
            ) {
                Icon(icon, 17.dp, tint = Color.White)
                Text(label, color = Color.White, style = Type.subheadline.semibold)
            }
        },
        modifier, enableDismissFromStartToEnd = false, gesturesEnabled = enabled,
        onDismiss = {
            act()
            // Never left swiped away, so the swipe acts once. A row that goes
            // takes this with it before the wait ends: a second outlasts the
            // list taking a removed row out, so one still here after it
            // stayed, as when a delete asks first and is cancelled.
            scope.launch {
                if (stays) delay(1000)
                state.reset()
            }
        },
    ) { content() }
}
