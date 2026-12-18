package com.shishobooks.shisho.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.ScrollableDefaults
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.stopScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.tappableElement
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.IntState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollDispatcher
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.offset
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.SheetDrag
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlin.math.sign
import kotlinx.coroutines.launch

/**
 * A bottom sheet in the app's colors, as tall as its content, without
 * Material's stop at half the screen, or with partial, opening at half the
 * screen and growing to all of it by its top, its content scrolling in place
 * (scrollsInPlace). Its content closes it through its argument, which
 * slides it away. While unsaved holds, swiping it away,
 * tapping outside it, or Back asks first, as the web's forms do; closing
 * through the argument never asks, so Cancel and Save just close.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Sheet(close: () -> Unit, unsaved: Boolean = false, partial: Boolean = false, content: @Composable ColumnScope.(close: () -> Unit) -> Unit) {
    // Short, as a phone held sideways, half the height holds a row or two,
    // so it opens full height, as iOS's sheets do there.
    val short = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() } < 480.dp
    val partial = partial && !short
    val guarded by rememberUpdatedState(unsaved)
    var leaving by remember { mutableStateOf(false) }
    var asking by rememberSaveable { mutableStateOf(false) }
    // partial opens it at half height first, with the screen behind dimmed
    // less, so what's under it shows each change, as the reader's page does.
    val state = rememberModalBottomSheetState(
        skipPartiallyExpanded = !partial,
        confirmValueChange = { target ->
            val held = target == SheetValue.Hidden && guarded && !leaving
            if (held) asking = true
            !held
        },
    )
    val scope = rememberCoroutineScope()
    val hide = {
        leaving = true
        scope.launch { state.hide() }.invokeOnCompletion { close() }
        Unit
    }
    val holding = unsaved && !leaving
    // How far a half-open sheet runs on below the screen, which content
    // that scrolls in place leaves room for at its end (sheetBelow).
    val below = remember { mutableIntStateOf(0) }
    val windowHeight = LocalWindowInfo.current.containerSize.height
    ModalBottomSheet(
        { if (guarded && !leaving) asking = true else close() }, Modifier, state, containerColor = Theme.background, contentColor = Theme.foreground,
        tonalElevation = 0.dp, shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        scrimColor = if (partial) Color.Black.copy(alpha = 0.12f) else BottomSheetDefaults.ScrimColor,
        contentWindowInsets = { WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal) },
        // While it holds, Back asks here rather than through the sheet's
        // own predictive Back, which shrinks the sheet as it goes and,
        // refused at the end, leaves it shrunk behind the question.
        properties = ModalBottomSheetProperties(shouldDismissOnBackPress = !holding),
    ) {
        BackHandler(enabled = holding) { asking = true }
        // A sheet is a window of its own, which the root's doesn't reach.
        // Buttons for Back and Home are see-through, so the sheet's content
        // ends above them instead of scrolling under. One that opens at half
        // height is as tall as the screen when it's all the way open,
        // whatever its content, as iOS's half and full heights are.
        val tall = if (partial) {
            Modifier.fillMaxHeight().onGloballyPositioned {
                below.intValue = maxOf(0, (it.positionInWindow().y + it.size.height - windowHeight).roundToInt())
            }
        } else {
            Modifier
        }
        Column(Modifier.testIds().then(tall).backdropUnderButtons().windowInsetsPadding(WindowInsets.tappableElement.only(WindowInsetsSides.Bottom))) {
            CompositionLocalProvider(LocalSheetBelow provides below) { content(hide) }
        }
        if (asking) {
            ConfirmDialog(
                text(R.string.unsaved_changes), text(R.string.discard_changes), "unsaved.discard", { asking = false },
                text(R.string.unsaved_changes_message), cancelTag = "unsaved.stay", cancelLabel = text(R.string.stay),
            ) {
                asking = false
                hide()
            }
        }
    }
}

/** How far the half-open Sheet around this content runs on below the screen, in px. */
private val LocalSheetBelow = staticCompositionLocalOf<IntState> { mutableIntStateOf(0) }

/**
 * Room at the end of what scrolls in a half-open Sheet for the part of the
 * sheet below the screen, so its end scrolls into view there.
 */
@Composable
fun Modifier.sheetBelow(): Modifier {
    val below = LocalSheetBelow.current
    return layout { measurable, constraints ->
        val extra = below.intValue
        val placeable = measurable.measure(constraints.offset(vertical = -extra))
        layout(placeable.width, constraints.constrainHeight(placeable.height + extra)) { placeable.place(0, 0) }
    }
}

/**
 * A drag on a half-open Sheet's content scrolls it where the sheet is, as
 * iOS's sheets do with `.presentationContentInteraction(.scrolls)`, rather
 * than growing the sheet first, as Material's do (SheetDrag): the sheet
 * grows by its top, and a pull down that starts at the content's top still
 * shrinks or closes it, where one that starts scrolled stops there. Goes on the content ahead of its verticalScroll, or on a
 * LazyColumn, so it has each drag first; the content's own scrolling stays,
 * for TalkBack and a mouse wheel. The content ends with sheetBelow.
 *
 * growsFromTop is iOS's default sheet instead, as its Contents has: a drag
 * that starts with the content at its top grows the sheet first, while one
 * that starts with it scrolled still scrolls it in place.
 */
@Composable
fun Modifier.scrollsInPlace(state: ScrollableState, growsFromTop: Boolean = false): Modifier {
    // The sheet gets the pull down as Material's scrolling content gives it.
    val dispatcher = remember { NestedScrollDispatcher() }
    val connection = remember { object : NestedScrollConnection {} }
    val fling = ScrollableDefaults.flingBehavior()
    val scope = rememberCoroutineScope()
    return nestedScroll(connection, dispatcher).pointerInput(state, fling) {
        val slop = viewConfiguration.touchSlop
        val fastest = viewConfiguration.maximumFlingVelocity
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            // A touch stops a glide, as the content's own scrolling does.
            if (state.isScrollInProgress) scope.launch { state.stopScroll() }
            val tracker = VelocityTracker()
            tracker.addPosition(down.uptimeMillis, down.position)
            var pointer = down.id
            var moved = Offset.Zero
            // Up or down past the touch slop is this drag; sideways first is a slider's.
            while (true) {
                val change = awaitPointerEvent(PointerEventPass.Initial).changes.firstOrNull { it.id == pointer } ?: return@awaitEachGesture
                if (!change.pressed || change.isConsumed) return@awaitEachGesture
                moved += change.positionChange()
                tracker.addPosition(change.uptimeMillis, change.position)
                if (abs(moved.x) > slop && abs(moved.x) > abs(moved.y)) return@awaitEachGesture
                if (abs(moved.y) > slop) {
                    change.consume()
                    break
                }
            }
            val drag = SheetDrag(atTop = !state.canScrollBackward, growsFromTop = growsFromTop)
            val move = { dy: Float ->
                drag.move(
                    dy,
                    scroll = { -state.dispatchRawDelta(-it) },
                    moveSheet = { dispatcher.dispatchPostScroll(Offset.Zero, Offset(0f, it), NestedScrollSource.UserInput).y },
                )
            }
            move(moved.y - sign(moved.y) * slop)
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                val change = event.changes.firstOrNull { it.id == pointer && it.pressed }
                if (change == null) {
                    // Lifted with another finger still down, which drags from here.
                    pointer = event.changes.firstOrNull { it.pressed }?.id ?: break
                    tracker.resetTracking()
                    continue
                }
                move(change.positionChange().y)
                tracker.addPosition(change.uptimeMillis, change.position)
                change.consume()
            }
            val velocity = tracker.calculateVelocity(Velocity(fastest, fastest)).y
            scope.launch {
                if (drag.pulling) {
                    // The sheet settles, open or closed, as Material's does after a pull.
                    val used = dispatcher.dispatchPreFling(Velocity(0f, velocity))
                    dispatcher.dispatchPostFling(used, Velocity(0f, velocity) - used)
                } else {
                    state.scroll { with(fling) { performFling(-velocity) } }
                }
            }
        }
    }
}

/**
 * The sheet's own color behind see-through Back and Home buttons, wherever
 * the sheet is: half open, its content runs on past the bottom of the
 * screen, which would show under the buttons as it does nowhere else.
 */
@Composable
private fun Modifier.backdropUnderButtons(): Modifier {
    val buttons = WindowInsets.tappableElement.getBottom(LocalDensity.current)
    val windowHeight = LocalWindowInfo.current.containerSize.height
    var top by remember { mutableFloatStateOf(0f) }
    val color = Theme.background
    return onGloballyPositioned { top = it.positionInWindow().y }.drawWithContent {
        drawContent()
        if (buttons > 0) drawRect(color, Offset(0f, windowHeight - top - buttons), Size(size.width, buttons.toFloat()))
    }
}

/** Keeps a sheet's end clear of the system's bar and the keyboard: inside what scrolls, so it scrolls under them. */
@Composable
fun Modifier.sheetEnd(): Modifier = windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom))

/** A sheet's heading as the web's drawers have it: the title on the left, its actions on the right. */
@Composable
fun SheetHeading(title: String, modifier: Modifier = Modifier, actions: @Composable RowScope.() -> Unit) {
    Row(
        modifier.fillMaxWidth().padding(start = 20.dp, end = 20.dp, bottom = 12.dp),
        Arrangement.spacedBy(14.dp), Alignment.CenterVertically,
    ) {
        Text(title, Modifier.weight(1f).semantics { heading() }, style = Type.title3.semibold)
        actions()
    }
}

/**
 * A sheet's bar as iOS's form sheets have it: Cancel, in the primary color,
 * on the left, the title in the middle, and any action on the right. The
 * title is centered on the sheet when it fits between the two sides, and
 * moves aside as far as it must when it doesn't, as iOS's does.
 */
@Composable
fun SheetBar(title: String, cancel: () -> Unit, cancelTag: String, action: @Composable () -> Unit = {}) {
    val density = LocalDensity.current
    // Cancel's own padding takes it nearer the edge than the action, which
    // lines up with the content below.
    val (start, end, gap) = with(density) { Triple(12.dp.roundToPx(), 20.dp.roundToPx(), 8.dp.roundToPx()) }
    Layout(
        {
            TextButton(cancel, Modifier.testTag(cancelTag)) { Text(text(R.string.cancel), color = Theme.primary, style = Type.subheadline.medium) }
            Box { action() }
            Text(title, Modifier.semantics { heading() }, style = Type.headline.semibold, textAlign = TextAlign.Center, maxLines = 1, overflow = TextOverflow.Ellipsis)
        },
        Modifier.fillMaxWidth().padding(bottom = 8.dp),
    ) { (cancelling, acting, titled), constraints ->
        val loose = constraints.copy(minWidth = 0, minHeight = 0)
        val left = cancelling.measure(loose)
        val right = acting.measure(loose)
        val from = start + left.width + gap
        val to = constraints.maxWidth - end - right.width - (if (right.width > 0) gap else 0)
        val heading = titled.measure(loose.copy(maxWidth = (to - from).coerceAtLeast(0)))
        val height = maxOf(left.height, right.height, heading.height)
        layout(constraints.maxWidth, height) {
            left.place(start, (height - left.height) / 2)
            // Centered when it fits there, else as near the center as it fits.
            val x = ((constraints.maxWidth - heading.width) / 2).coerceIn(from, maxOf(from, to - heading.width))
            heading.place(x, (height - heading.height) / 2)
            right.place(constraints.maxWidth - end - right.width, (height - right.height) / 2)
        }
    }
}
