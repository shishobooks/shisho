package com.shishobooks.shisho.ui

import android.content.res.Resources
import android.icu.text.Collator
import android.icu.text.RuleBasedCollator
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.tappableElement
import androidx.compose.foundation.layout.windowInsetsBottomHeight
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.ModalBottomSheetProperties
import androidx.compose.material3.RangeSlider
import androidx.compose.material3.RangeSliderState
import androidx.compose.material3.SheetValue
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.FilterOption
import com.shishobooks.shisho.core.FilterOptions
import com.shishobooks.shisho.core.GallerySort
import com.shishobooks.shisho.core.LibraryFilter
import com.shishobooks.shisho.core.LibrarySort
import com.shishobooks.shisho.core.SortLevel
import com.shishobooks.shisho.core.TagScope
import com.shishobooks.shisho.core.containsIgnoringAccents
import com.shishobooks.shisho.core.filterOptions
import com.shishobooks.shisho.core.languageName
import com.shishobooks.shisho.core.nocase
import kotlin.math.roundToInt
import androidx.compose.foundation.gestures.ScrollableDefaults
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.stopScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.IntState
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollDispatcher
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.offset
import com.shishobooks.shisho.core.SheetDrag
import kotlin.math.abs
import kotlin.math.sign
import kotlinx.coroutines.launch

/**
 * The Library's Filter and Sort buttons, as the web gallery has them over
 * its grid, each opening its sheet. A dot marks each that's changed.
 */
@Composable
fun GalleryControls(sort: GallerySort, filter: () -> Unit, pickSort: () -> Unit) {
    val filtered = !LocalModel.current.filter.isEmpty
    val filtersOn = text(R.string.filters_on)
    val sortChanged = text(R.string.sort_changed)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Box {
            SmallOutlineButton(filter, Modifier.testTag("library.filters").semantics { if (filtered) stateDescription = filtersOn }) {
                Icon(Lucide.ListFilter, 15.dp)
                Text(text(R.string.filter))
            }
            if (filtered) ChangedDot(Modifier.align(Alignment.TopEnd))
        }
        Box {
            SmallOutlineButton(pickSort, Modifier.testTag("library.sort").semantics { if (sort.isDirty) stateDescription = sortChanged }) {
                Icon(Lucide.ArrowDownUp, 15.dp)
                Text(text(R.string.sort))
            }
            if (sort.isDirty) ChangedDot(Modifier.align(Alignment.TopEnd))
        }
    }
}

/** The web's dot on a control that's been changed from its default. */
@Composable
private fun ChangedDot(modifier: Modifier) {
    Box(modifier.padding(top = 6.dp, end = 4.dp).size(8.dp).background(Theme.primary, CircleShape))
}

/** What a filter narrows by, with the icon and color the web marks its section and chips with. */
private enum class FilterKind(val icon: Lucide) {
    ReadingStatus(Lucide.BookOpenCheck), Rating(Lucide.Star), FileType(Lucide.File),
    Genre(Lucide.Bookmark), Tag(Lucide.Tags), Language(Lucide.Languages), Downloaded(Lucide.Download);

    val color: Color
        @Composable get() = when (this) {
            ReadingStatus -> Theme.chart1
            Rating -> Theme.ratingStrong
            FileType, Language -> Theme.chart5
            Genre, Downloaded -> Theme.primary
            Tag -> Theme.chart2
        }
}

/** The Reading Statuses the filter offers, in the web's order. */
private val statuses = listOf("currently_reading", "paused", "to_read", "read", "did_not_finish", "reference", "none")

/** By name, as a person sorts them. */
internal val byName: Comparator<String>
    get() {
        val collator = Collator.getInstance()
        // "Volume 2" before "Volume 10".
        (collator as? RuleBasedCollator)?.numericCollation = true
        return Comparator { a, b -> collator.compare(a, b) }
    }

private fun Set<String>.toggled(value: String): Set<String> = if (value in this) this - value else this + value

// Chips

/** A filter that's on, which removes itself when tapped, as the web's filter chips do. */
@Composable
private fun FilterChip(kind: FilterKind, label: String, remove: () -> Unit) {
    val spoken = text(R.string.remove_named, label)
    Chip(spoken, "filter.chip", remove) {
        Icon(kind.icon, 12.dp, tint = kind.color)
        OneLine(label, Modifier.weight(1f, fill = false), style = Type.footnote.medium)
    }
}

@Composable
private fun Chip(spoken: String, tag: String, onClick: () -> Unit, content: @Composable RowScope.() -> Unit) {
    Row(
        Modifier
            .testTag(tag)
            .pressable(shape = RoundedCornerShape(6.dp), onClick = onClick)
            .semantics { contentDescription = spoken }
            .background(Theme.secondary)
            .padding(horizontal = 9.dp, vertical = 6.dp),
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        content()
        Icon(Lucide.X, 11.dp, tint = Theme.mutedForeground)
    }
}

/** The filters that are on, under the Library's heading, as the web's "Filtering by" row has them. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ActiveFilterChips() {
    val model = LocalModel.current
    val filter = model.filter
    if (filter.isEmpty) return
    val resources = resources()
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        Text(text(R.string.filtering_by), color = Theme.mutedForeground, style = Type.caption)
        statuses.filter(filter.statuses::contains).forEach { status ->
            FilterChip(FilterKind.ReadingStatus, resources.statusName(status)) { model.filter = model.filter.let { it.copy(statuses = it.statuses - status) } }
        }
        if (filter.minRating != null || filter.maxRating != null) {
            FilterChip(FilterKind.Rating, resources.ratingRange(filter.minRating, filter.maxRating)) { model.filter = model.filter.copy(minRating = null, maxRating = null) }
        }
        FileTypes.sorted(filter.fileTypes).forEach { type ->
            FilterChip(FilterKind.FileType, FileTypes.label(type)) { model.filter = model.filter.let { it.copy(fileTypes = it.fileTypes - type) } }
        }
        filter.genres.sortedWith(byName).forEach { genre ->
            FilterChip(FilterKind.Genre, genre) { model.filter = model.filter.let { it.copy(genres = it.genres - genre) } }
        }
        filter.tags.sortedWith(byName).forEach { tag ->
            FilterChip(FilterKind.Tag, tag) { model.filter = model.filter.let { it.copy(tags = it.tags - tag) } }
        }
        filter.language?.let { language ->
            FilterChip(FilterKind.Language, languageName(language)) { model.filter = model.filter.copy(language = null) }
        }
        if (filter.downloaded) FilterChip(FilterKind.Downloaded, text(R.string.downloaded)) { model.filter = model.filter.copy(downloaded = false) }
        TextLink(
            text(R.string.clear_all_chip), { model.filter = LibraryFilter() }, Modifier.testTag("library.filters.clearAll"),
            Type.caption, Theme.mutedForeground, text(R.string.clear_all_filters),
        )
    }
}

/**
 * The sort picked on this device when it isn't the saved one, under the
 * Library's heading, as the web's "Sorted by" row has it.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SortedByChips(sort: GallerySort) {
    if (!sort.isDirty) return
    val model = LocalModel.current
    val levels = sort.levels
    val resources = resources()
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        Text(text(R.string.sorted_by), color = Theme.mutedForeground, style = Type.caption)
        levels.forEach { level ->
            val name = resources.sortFieldName(level.field)
            Chip(
                text(if (level.descending) R.string.sorted_descending else R.string.sorted_ascending, name), "library.sortedBy.${level.field}",
                { model.pickSort(sort.deviceSpec(levels - level)) },
            ) {
                Text(name, style = Type.footnote.medium)
                Icon(if (level.descending) Lucide.ArrowDown else Lucide.ArrowUp, 12.dp)
            }
        }
        TextLink(
            text(R.string.reset_to_default), { model.pickSort(null) }, Modifier.testTag("library.sort.reset"),
            Type.caption, Theme.mutedForeground, text(R.string.reset_to_saved),
        )
    }
}

// Sheets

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
 * grows by its top, and a pull down from the content's top still shrinks or
 * closes it. Goes on the content ahead of its verticalScroll, or on a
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
            val drag = SheetDrag(grows = growsFromTop && !state.canScrollBackward)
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
 * A section of the filters, headed as the web's are: a tinted icon, the
 * name, and how many are picked.
 */
@Composable
private fun FilterSection(kind: FilterKind, title: String, detail: String? = null, content: @Composable ColumnScope.() -> Unit) {
    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(22.dp).background(kind.color.copy(alpha = 0.2f), RoundedCornerShape(5.dp)), Alignment.Center) { FixedIcon(kind.icon, 13.dp, tint = kind.color) }
            Text(title, Modifier.weight(1f).semantics { heading() }, style = Type.footnote.semibold)
            if (detail != null) Text(detail, color = Theme.mutedForeground, style = Type.caption2)
        }
        content()
    }
}

/**
 * What a picker shows closed, as the web's select and combobox triggers: the
 * choice, or a muted placeholder, and an up-down chevron, or where it opens
 * a page, one pointing the way it goes.
 */
@Composable
private fun Trigger(shown: String, label: String, tag: String, onClick: () -> Unit, modifier: Modifier = Modifier, placeholder: Boolean = false, pushes: Boolean = false) {
    Row(
        modifier
            .testTag(tag)
            .pressable(scale = 1f, onClick = onClick)
            .semantics {
                contentDescription = label
                stateDescription = shown
            }
            .border(1.dp, Theme.input, Theme.shape)
            .fillMaxWidth()
            .heightIn(min = 44.dp)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
    ) {
        OneLine(shown, Modifier.weight(1f).clearAndSetSemantics {}, if (placeholder) Theme.mutedForeground else Theme.foreground, Type.subheadline)
        Icon(if (pushes) Lucide.ChevronRight else Lucide.ChevronsUpDown, 13.dp, tint = Theme.mutedForeground)
    }
}

/** A picker of several, which stays open while they're picked. */
@Composable
private fun MultiPicker(
    label: String, tag: String, none: String, options: List<String>, selected: Set<String>, name: (String) -> String, change: (Set<String>) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    val chosen = options.filter(selected::contains)
    Box {
        Trigger(if (chosen.isEmpty()) none else chosen.joinToString(", ", transform = name), label, tag, { open = true }, placeholder = chosen.isEmpty())
        ChoiceMenu(open, { open = false }) {
            options.forEach { option -> Choice(name(option), option in selected) { change(selected.toggled(option)) } }
        }
    }
}

private enum class Picking { Genres, Tags }

/** Narrows the Library as the web gallery's filter sheet does. */
@Composable
fun FilterSheet(close: () -> Unit) {
    val model = LocalModel.current
    val libraryId = model.libraryId.takeIf { it != 0L }
    val options by observed("filterOptions", libraryId) { filterOptions(it, libraryId) }
    var picking by rememberSaveable { mutableStateOf<Picking?>(null) }
    Sheet(close) { hide ->
        AnimatedContent(
            picking,
            transitionSpec = {
                if (targetState != null) slideInHorizontally { it / 4 } + fadeIn() togetherWith fadeOut() else fadeIn() togetherWith slideOutHorizontally { it / 4 } + fadeOut()
            },
            label = "picking",
        ) { now ->
            val found = options ?: FilterOptions()
            when (now) {
                null -> FilterSections(found, hide) { picking = it }
                Picking.Genres -> NamePicker(
                    text(R.string.kind_genres), text(R.string.search_genres), text(R.string.no_genres_found), found.genres,
                    model.filter.genres, { model.filter = model.filter.copy(genres = it) }, { picking = null },
                )
                Picking.Tags -> NamePicker(
                    text(R.string.kind_tags), text(R.string.search_tags), text(R.string.no_tags_found), found.tags,
                    model.filter.tags, { model.filter = model.filter.copy(tags = it) }, { picking = null }, found.tagNamespaces,
                )
            }
        }
    }
}

@Composable
private fun FilterSections(options: FilterOptions, done: () -> Unit, pick: (Picking) -> Unit) {
    val model = LocalModel.current
    val filter = model.filter
    val resources = resources()
    Column {
        SheetHeading(text(R.string.filters)) {
            if (!filter.isEmpty) TextLink(text(R.string.clear_all), { model.filter = LibraryFilter() }, Modifier.testTag("filters.clear"), Type.footnote, Theme.mutedForeground)
            SmallPrimaryButton(text(R.string.done), done, Modifier.testTag("filters.done"))
        }
        Column(
            Modifier.verticalScroll(rememberScrollState()).sheetEnd().padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 32.dp),
            Arrangement.spacedBy(26.dp),
        ) {
            // What's on the device first: offline, it's what can be read and listened to.
            FilterSection(FilterKind.Downloaded, text(R.string.downloads)) {
                SettingToggle(
                    text(R.string.downloaded_only), text(R.string.downloaded_only_hint), filter.downloaded,
                    { model.filter = model.filter.copy(downloaded = it) }, "filters.downloaded", horizontal = 0.dp,
                )
            }
            FilterSection(FilterKind.ReadingStatus, text(R.string.reading_status), selectedCount(filter.statuses.size)) {
                MultiPicker(text(R.string.reading_status), "filters.status", text(R.string.any_status), statuses, filter.statuses, resources::statusName) {
                    model.filter = model.filter.copy(statuses = it)
                }
            }
            FilterSection(FilterKind.Rating, text(R.string.rating)) {
                RatingRange(filter.minRating, filter.maxRating) { min, max -> model.filter = model.filter.copy(minRating = min, maxRating = max) }
            }
            if (options.fileTypes.isNotEmpty()) {
                val types = FileTypes.sorted(options.fileTypes)
                val chosen = types.count(filter.fileTypes::contains)
                // "2 of 5", as the web counts them.
                FilterSection(FilterKind.FileType, text(R.string.file_type), if (chosen > 0) text(R.string.selected_of, chosen, types.size) else null) {
                    MultiPicker(text(R.string.file_type), "filters.fileType", text(R.string.any_file_type), types, filter.fileTypes, FileTypes::label) {
                        model.filter = model.filter.copy(fileTypes = it)
                    }
                }
            }
            if (options.genres.isNotEmpty()) {
                NamesSection(FilterKind.Genre, text(R.string.kind_genres), filter.genres, text(R.string.add_genres), "filters.genres", { pick(Picking.Genres) }) {
                    model.filter = model.filter.copy(genres = it)
                }
            }
            if (options.tags.isNotEmpty()) {
                NamesSection(FilterKind.Tag, text(R.string.kind_tags), filter.tags, text(R.string.add_tags), "filters.tags", { pick(Picking.Tags) }) {
                    model.filter = model.filter.copy(tags = it)
                }
            }
            if (options.languages.isNotEmpty()) {
                FilterSection(FilterKind.Language, text(R.string.language)) {
                    LanguagePicker(options.languages, filter.language) { model.filter = model.filter.copy(language = it) }
                }
            }
        }
    }
}

@Composable
private fun selectedCount(count: Int): String? = if (count > 0) text(R.string.selected_count, count) else null

/**
 * Genres or tags: the ones picked as chips, and a button to a searchable
 * list of the rest, since a Library can have thousands.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun NamesSection(kind: FilterKind, title: String, selected: Set<String>, add: String, tag: String, pick: () -> Unit, change: (Set<String>) -> Unit) {
    FilterSection(kind, title, selectedCount(selected.size)) {
        if (selected.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                selected.sortedWith(byName).forEach { name -> FilterChip(kind, name) { change(selected - name) } }
            }
        }
        Trigger(add, add, tag, pick, placeholder = true, pushes = true)
    }
}

@Composable
private fun LanguagePicker(languages: List<String>, selected: String?, change: (String?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val all = text(R.string.all_languages)
    Box {
        Trigger(selected?.let(::languageName) ?: all, text(R.string.language), "filters.language", { open = true })
        ChoiceMenu(open, { open = false }) {
            (listOf<String?>(null) + languages).forEach { language ->
                Choice(language?.let(::languageName) ?: all, language == selected) {
                    open = false
                    change(language)
                }
            }
        }
    }
}

/**
 * Every genre or tag in the Library to search and check off, as the web's
 * combobox has them, but most used first rather than by name, which suits a
 * list of thousands on a phone.
 */
@Composable
private fun NamePicker(
    title: String, prompt: String, empty: String, options: List<FilterOption>, selected: Set<String>, change: (Set<String>) -> Unit, back: () -> Unit,
    namespaces: List<String> = emptyList(),
) {
    BackHandler(onBack = back)
    var query by rememberSaveable { mutableStateOf("") }
    var scope by remember { mutableStateOf<TagScope>(TagScope.All) }
    val shown = remember(options, query, scope) {
        val typed = query.trim()
        options.filter { option ->
            option.namespaces.any(scope::contains) &&
                (containsIgnoringAccents(option.name, typed) || option.shownName?.let { containsIgnoringAccents(it, typed) } == true)
        }
    }
    Column(Modifier.fillMaxHeight(0.92f)) {
        Row(Modifier.padding(start = 8.dp, end = 20.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            BarButton(Lucide.ChevronLeft, text(R.string.back), back, Modifier.testTag("filters.back"))
            Text(title, Modifier.semantics { heading() }, style = Type.title3.semibold)
        }
        SearchField(query, { query = it }, prompt, Modifier.padding(horizontal = 20.dp))
        if (namespaces.isNotEmpty()) {
            val tabs = listOf(ScopeTab(TagScope.All, text(R.string.all)), ScopeTab(TagScope.Plain, text(R.string.kind_tags))) + namespaces.map { ScopeTab(TagScope.Namespace(it), it) }
            TagScopeTabs(tabs, scope, Modifier.padding(top = 8.dp)) { scope = it }
        }
        if (shown.isEmpty()) {
            Text(empty, Modifier.fillMaxWidth().padding(40.dp), Theme.mutedForeground, style = Type.subheadline, textAlign = TextAlign.Center)
        }
        LazyColumn(Modifier.padding(top = 8.dp)) {
            items(shown, key = { it.name }) { option ->
                // Ignoring case as the filter's SQLite NOCASE does, for ASCII
                // letters only, so a pick spelled differently in another
                // Library still shows as on, and "Épique" stays apart from
                // "épique".
                val picked = selected.filter { nocase(it) == nocase(option.name) }.toSet()
                OptionRow(option, scope, picked.isNotEmpty()) { on -> change(if (on) selected + option.name else selected - picked) }
            }
            // Only what the sheet hasn't kept clear already, as with
            // three-button navigation.
            item { Spacer(Modifier.windowInsetsBottomHeight(WindowInsets.safeDrawing)) }
        }
    }
}

@Composable
private fun OptionRow(option: FilterOption, scope: TagScope, on: Boolean, change: (Boolean) -> Unit) {
    // Under All, a tag in the same namespace in every Library that has it
    // names it, and shows without the prefix.
    val namespace = option.namespaces.singleOrNull()?.takeIf { scope == TagScope.All }
    val name = when (scope) {
        is TagScope.Namespace -> option.shownName ?: option.name
        TagScope.All -> if (namespace == null) option.name else option.shownName ?: option.name
        TagScope.Plain -> option.name
    }
    val spoken = text(R.string.tab_count, option.name, booksCount(option.count))
    Row(
        Modifier
            .testTag("filters.option")
            .toggleable(on, role = Role.Checkbox, onValueChange = change)
            .semantics { contentDescription = spoken }
            .fillMaxWidth()
            .heightIn(min = 48.dp)
            .padding(horizontal = 20.dp, vertical = 8.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Icon(if (on) Lucide.SquareCheck else Lucide.Square, 20.dp, tint = if (on) Theme.primary else Theme.mutedForeground)
        Column(Modifier.weight(1f).clearAndSetSemantics {}) {
            if (namespace != null) Text(namespace, color = Theme.mutedForeground, style = Type.caption2.semibold)
            Text(name, style = Type.body)
        }
        Text(option.count.toString(), Modifier.clearAndSetSemantics {}, Theme.mutedForeground, style = Type.caption.tabular)
    }
}

/**
 * Ratings from none to five stars in quarter stars, as the web's Rating
 * filter. An end at the track's own end is open, so the whole track is any
 * Rating, unrated Books too. The range is set when a thumb is let go.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun RatingRange(min: Int?, max: Int?, set: (Int?, Int?) -> Unit) {
    val slider = remember(min, max) {
        RangeSliderState((min ?: 0).toFloat(), (max ?: RATING_CEILING).toFloat(), steps = RATING_CEILING - 1, trackRange = 0f..RATING_CEILING.toFloat())
    }
    val low = slider.startValue.roundToInt().takeIf { it > 0 }
    // A top of at least the lowest Rating there is.
    val high = slider.endValue.roundToInt().takeIf { it < RATING_CEILING }?.coerceAtLeast(1)
    val resources = resources()
    val (lowest, highest) = text(R.string.lowest_rating) to text(R.string.highest_rating)
    Column {
        Text(
            resources.ratingRange(low, high), Modifier.align(Alignment.End).clearAndSetSemantics {},
            color = Theme.mutedForeground, style = Type.caption.tabular,
        )
        val colors = SliderDefaults.colors(
            thumbColor = Theme.ratingStrong, activeTrackColor = Theme.rating, inactiveTrackColor = Theme.rating.copy(alpha = 0.2f),
            activeTickColor = Color.Transparent, inactiveTickColor = Color.Transparent,
        )
        RangeSlider(
            slider,
            onValueChange = { dragged ->
                slider.startValue = dragged.start
                slider.endValue = dragged.endInclusive
            },
            colors = colors,
            onValueChangeFinished = { set(low, high) },
            startThumb = { RatingThumb(lowest, "filters.rating.low", endName(low, resources)) },
            endThumb = { RatingThumb(highest, "filters.rating.high", endName(high, resources)) },
            // Material's own track is as thick as a button, and stops short
            // of the thumbs.
            track = { range ->
                SliderDefaults.Track(
                    range, Modifier.height(6.dp), colors = colors, drawStopIndicator = null, thumbTrackGapSize = 0.dp, trackInsideCornerSize = 3.dp,
                )
            },
        )
        Row(Modifier.clearAndSetSemantics {}) {
            Text(text(R.string.any), color = Theme.mutedForeground, style = Type.caption2)
            Spacer(Modifier.weight(1f))
            Text(text(R.string.any), color = Theme.mutedForeground, style = Type.caption2)
        }
    }
}

private fun endName(value: Int?, resources: Resources): String = if (value == null) resources.getString(R.string.any) else resources.ratingRange(value, value)

@Composable
private fun RatingThumb(label: String, tag: String, value: String) {
    Box(
        Modifier
            .testTag(tag)
            .semantics {
                contentDescription = label
                stateDescription = value
            }
            .size(26.dp)
            .shadow(2.dp, CircleShape)
            .background(Theme.background, CircleShape)
            .border(1.5.dp, Theme.ratingStrong, CircleShape),
    )
}

private const val RATING_CEILING = 20

/**
 * Orders the Library as the web gallery's sort sheet does: by one field and
 * then by others, each with its own direction, starting from the sort saved
 * on the web. The order picked stays on this device.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SortSheet(sort: GallerySort, close: () -> Unit) {
    val model = LocalModel.current
    val resources = resources()
    val levels = sort.levels
    fun apply(next: List<SortLevel>) = model.pickSort(sort.deviceSpec(next))
    Sheet(close) { hide ->
        SheetHeading(text(R.string.sort)) {
            if (sort.isDirty) {
                TextLink(text(R.string.reset), { model.pickSort(null) }, Modifier.testTag("sort.reset"), Type.footnote, Theme.mutedForeground, text(R.string.reset_to_saved))
            }
            SmallPrimaryButton(text(R.string.done), hide, Modifier.testTag("sort.done"))
        }
        Column(Modifier.verticalScroll(rememberScrollState()).sheetEnd().padding(bottom = 24.dp)) {
            SortRows(levels, ::apply)
            val unused = LibrarySort.fields - levels.map { it.field }.toSet()
            if (unused.isNotEmpty() && levels.size < LibrarySort.MAX_LEVELS) {
                Column(Modifier.padding(horizontal = 20.dp, vertical = 14.dp), Arrangement.spacedBy(10.dp)) {
                    Text(text(if (levels.isEmpty()) R.string.sort_by else R.string.then_by), color = Theme.mutedForeground, style = Type.caption.semibold)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        unused.forEach { field ->
                            val spoken = text(R.string.then_by_named, resources.sortFieldName(field))
                            SmallOutlineButton(
                                { apply(levels + SortLevel(field, LibrarySort.initiallyDescending(field))) },
                                Modifier.testTag("sort.add").semantics { contentDescription = spoken },
                            ) {
                                Icon(Lucide.Plus, 13.dp)
                                Text(resources.sortFieldName(field), Modifier.clearAndSetSemantics {})
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * The sort's levels, as the web's sort rows: each a field, its direction,
 * and a button to remove it, dragged into another order by its handle.
 */
@Composable
private fun SortRows(levels: List<SortLevel>, apply: (List<SortLevel>) -> Unit) {
    val resources = resources()
    // The order while one is dragged, set once it's let go.
    var moved by remember(levels) { mutableStateOf(levels) }
    var dragging by remember { mutableStateOf<String?>(null) }
    var offset by remember { mutableFloatStateOf(0f) }
    var rowHeight by remember { mutableIntStateOf(1) }
    val current by rememberUpdatedState(apply)

    fun drop() {
        dragging = null
        offset = 0f
        if (moved != levels) current(moved)
    }

    moved.forEachIndexed { index, level ->
        key(level.field) {
            val name = resources.sortFieldName(level.field)
            val lifted = dragging == level.field
            val (up, down) = text(R.string.move_up) to text(R.string.move_down)
            val handle = text(R.string.reorder, name)
            fun swap(with: Int): Boolean {
                if (with !in moved.indices) return false
                current(moved.toMutableList().apply { add(with, removeAt(index)) })
                return true
            }
            Row(
                Modifier
                    .onSizeChanged { rowHeight = it.height }
                    .zIndex(if (lifted) 1f else 0f)
                    .offset { IntOffset(0, if (lifted) offset.roundToInt() else 0) }
                    .background(Theme.background)
                    .padding(start = 20.dp, end = 8.dp, top = 4.dp, bottom = 4.dp),
                Arrangement.spacedBy(4.dp), Alignment.CenterVertically,
            ) {
                FieldPicker(index, level, moved) { field -> current(moved.toMutableList().apply { this[index] = level.copy(field = field) }) }
                val direction = text(if (level.descending) R.string.descending else R.string.ascending, name)
                BarButton(
                    if (level.descending) Lucide.ArrowDown else Lucide.ArrowUp, direction,
                    { current(moved.toMutableList().apply { this[index] = level.copy(descending = !level.descending) }) }, Modifier.testTag("sort.direction"),
                )
                BarButton(Lucide.X, text(R.string.remove_sort_level, name), { current(moved - level) }, Modifier.testTag("sort.remove"))
                Box(
                    Modifier
                        .testTag("sort.handle")
                        .size(44.dp)
                        .semantics {
                            contentDescription = handle
                            customActions = listOfNotNull(
                                CustomAccessibilityAction(up) { swap(index - 1) }.takeIf { index > 0 },
                                CustomAccessibilityAction(down) { swap(index + 1) }.takeIf { index < moved.lastIndex },
                            )
                        }
                        .pointerInput(level.field) {
                            detectVerticalDragGestures(
                                onDragStart = { dragging = level.field }, onDragEnd = { drop() }, onDragCancel = { drop() },
                            ) { change, by ->
                                change.consume()
                                offset += by
                                val from = moved.indexOfFirst { it.field == level.field }
                                val to = (from + if (offset > rowHeight / 2) 1 else if (offset < -rowHeight / 2) -1 else 0).coerceIn(moved.indices)
                                if (to != from) {
                                    moved = moved.toMutableList().apply { add(to, removeAt(from)) }
                                    offset -= (to - from) * rowHeight
                                }
                            }
                        },
                    Alignment.Center,
                ) { FixedIcon(Lucide.GripVertical, 18.dp, tint = Theme.mutedForeground) }
            }
        }
    }
}

@Composable
private fun RowScope.FieldPicker(index: Int, level: SortLevel, levels: List<SortLevel>, change: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val resources = resources()
    val used = levels.mapTo(mutableSetOf()) { it.field }
    Box(Modifier.weight(1f)) {
        Trigger(resources.sortFieldName(level.field), text(R.string.sort_level_field, index + 1), "sort.field", { open = true })
        ChoiceMenu(open, { open = false }) {
            LibrarySort.fields.filter { it == level.field || it !in used }.forEach { field ->
                Choice(resources.sortFieldName(field), field == level.field) {
                    open = false
                    change(field)
                }
            }
        }
    }
}
