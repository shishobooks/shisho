package com.shishobooks.shisho.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.AppModel
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ListChoice
import com.shishobooks.shisho.core.ListNames
import com.shishobooks.shisho.core.RatingRules
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.ReadingChange
import com.shishobooks.shisho.core.ReadingControlsState
import com.shishobooks.shisho.core.ReadingTransitions
import com.shishobooks.shisho.core.ReadingTransitions.Transition
import com.shishobooks.shisho.core.StatusMenu
import com.shishobooks.shisho.core.StatusMenuItem
import com.shishobooks.shisho.core.listChoices
import kotlin.math.roundToInt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * Records a change to the reading record, then runs then with what it
 * returned. It's seen through even when the screen that asked goes
 * meanwhile, as a sheet closing or a page popped does.
 */
fun CoroutineScope.record(model: AppModel, change: ReadingChange, then: suspend (Long?) -> Unit = {}) {
    // Started at once, so the screen going on the next frame can't stop it before it starts.
    launch(start = CoroutineStart.UNDISPATCHED) { withContext(NonCancellable) { then(model.change(change)) } }
}

/**
 * How much the user's text size scales body text, which sizes beside text
 * grow by, as iOS's scaled metrics relative to body do.
 */
@Composable
fun textScale(): Float = with(LocalDensity.current) { 16.sp.toDp().value / 16f }

/** What the Book page asks before, for its status menu. */
private enum class Confirmation { Reference, NotStarted }

/**
 * The user's Reading Status, Rating, and place on To Read for a Book,
 * changed here as on the web's Book page, online or not, with Add to List
 * under them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun BookReadingControls(bookId: Long, title: String, modifier: Modifier = Modifier) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    val read by observed("readingControls", bookId) { ReadingControlsState.fetch(it, bookId) }
    val state = read ?: ReadingControlsState()
    var confirming by rememberSaveable { mutableStateOf<Confirmation?>(null) }
    var addingToList by rememberSaveable { mutableStateOf(false) }
    val change = { change: ReadingChange -> scope.record(model, change) }
    Column(modifier.fillMaxWidth(), Arrangement.spacedBy(10.dp)) {
        // Side by side when they fit, the Rating under the status when they
        // don't, as at the largest text sizes.
        FlowRow(Modifier.fillMaxWidth(), Arrangement.SpaceBetween, Arrangement.spacedBy(6.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            StatusControl(bookId, state, change) { confirming = it }
            RatingControl(state.rating, title) { change(ReadingChange.Rating(bookId, it?.toLong())) }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(14.dp), itemVerticalAlignment = Alignment.CenterVertically) {
            state.toReadPlace?.let { place ->
                Text(
                    text(R.string.to_read_place, place),
                    Modifier
                        .testTag("book.detail.toReadPlace")
                        .clip(Theme.shape)
                        .clickable(role = Role.Button) { model.push(Route.ToRead) }
                        .heightIn(min = 44.dp)
                        .padding(vertical = 12.dp),
                    Theme.mutedForeground, style = Type.footnote,
                )
            }
            Row(
                Modifier
                    .testTag("book.detail.addToList")
                    .clip(Theme.shape)
                    .clickable(role = Role.Button) { addingToList = true }
                    .semantics(mergeDescendants = true) {}
                    .heightIn(min = 44.dp)
                    .padding(horizontal = 2.dp),
                Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
            ) {
                Icon(Lucide.ListPlus, 14.dp)
                Text(text(R.string.add_to_list), style = Type.footnote.medium)
            }
        }
    }
    when (confirming) {
        Confirmation.Reference -> ConfirmDialog(
            text(R.string.mark_as_reference_title), text(R.string.mark_as_reference), "reference.confirm", { confirming = null },
            text(R.string.mark_as_reference_message), cancelTag = "reference.cancel",
        ) {
            confirming = null
            change(ReadingChange.MarkReference(bookId))
        }
        Confirmation.NotStarted -> ConfirmDialog(
            text(R.string.mark_not_started_title), text(R.string.mark_not_started), "notStarted.confirm", { confirming = null },
            text(R.string.mark_not_started_message), cancelTag = "notStarted.cancel",
        ) {
            confirming = null
            change(ReadingChange.NotStarted(bookId))
        }
        null -> {}
    }
    if (addingToList) AddToListSheet(bookId) { addingToList = false }
}

/**
 * The status in a small outlined box, as the Library's picker shows its
 * Library, opening the status menu. It says when a change to it hasn't
 * synced yet.
 */
@Composable
private fun StatusControl(bookId: Long, state: ReadingControlsState, change: (ReadingChange) -> Unit, confirm: (Confirmation) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val status = state.status
    val name = status?.let { resources().statusName(it) } ?: text(R.string.not_started)
    val spoken = text(R.string.reading_status_named, name)
    val pending = if (state.pending) text(R.string.not_synced_yet) else null
    Box {
        Row(
            Modifier
                .testTag("book.detail.status")
                // One node with its id and words, which flows find together.
                .clearAndSetSemantics {
                    contentDescription = spoken
                    if (pending != null) stateDescription = pending
                    role = Role.DropdownList
                    onClick {
                        open = true
                        true
                    }
                }
                .pressable(scale = 0.97f) { open = true }
                .heightIn(min = 40.dp)
                .background(Theme.card, Theme.shape)
                .border(1.dp, Theme.border, Theme.shape)
                .padding(horizontal = 12.dp, vertical = 6.dp),
            Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
        ) {
            Icon(status?.let(::statusIcon) ?: Lucide.BookOpen, 14.dp, tint = status?.let { statusColor(it) } ?: Theme.mutedForeground)
            Text(name, style = Type.footnote.medium, maxLines = 1, softWrap = false)
            Icon(Lucide.ChevronDown, 12.dp, tint = Theme.mutedForeground)
            if (state.pending) PendingMark()
        }
        ChoiceMenu(open, { open = false }) {
            StatusMenu.items(state).forEach { item ->
                val pick = { action: () -> Unit ->
                    open = false
                    action()
                }
                when (item) {
                    StatusMenuItem.Divider -> HorizontalDivider(Modifier.padding(vertical = 4.dp), 1.dp, Theme.border)
                    StatusMenuItem.AddToRead -> MenuItem(text(R.string.add_to_to_read), "status.toRead.add", { pick { change(ReadingChange.AddToRead(bookId)) } })
                    StatusMenuItem.RemoveFromToRead -> MenuItem(text(R.string.remove_from_to_read), "status.toRead.remove", { pick { change(ReadingChange.RemoveFromToRead(bookId)) } })
                    is StatusMenuItem.Transition -> MenuItem(
                        transitionLabel(item.transition, item.again), "status.${item.transition.name.lowercase()}",
                        { pick { change(ReadingTransitions.change(item.transition, bookId)) } },
                    )
                    is StatusMenuItem.MarkReference -> MenuItem(
                        text(R.string.mark_as_reference), "status.reference.mark",
                        { pick { if (item.confirms) confirm(Confirmation.Reference) else change(ReadingChange.MarkReference(bookId)) } },
                    )
                    StatusMenuItem.RemoveReference -> MenuItem(text(R.string.remove_from_reference), "status.reference.remove", { pick { change(ReadingChange.RemoveReference(bookId)) } })
                    StatusMenuItem.NotStarted -> MenuItem(text(R.string.mark_not_started), "status.notStarted", { pick { confirm(Confirmation.NotStarted) } }, destructive = true)
                }
            }
        }
    }
}

/** A status menu transition as the web's menu names it. */
@Composable
private fun transitionLabel(transition: Transition, again: Boolean): String = text(
    when (transition) {
        Transition.Start -> if (again) R.string.read_again else R.string.start_reading
        Transition.Pause -> R.string.pause
        Transition.Resume -> R.string.resume
        Transition.Finish -> R.string.mark_as_read
        Transition.Abandon -> R.string.mark_did_not_finish
    },
)

/** One item of a menu: what it does, in red when it can't be taken back. */
@Composable
fun MenuItem(label: String, tag: String, onClick: () -> Unit, icon: Lucide? = null, destructive: Boolean = false, enabled: Boolean = true) {
    val color = (if (destructive) Theme.destructive else Theme.foreground).copy(alpha = if (enabled) 1f else 0.45f)
    DropdownMenuItem(
        { Text(label, color = color, style = Type.subheadline) }, onClick, Modifier.testTag(tag), enabled = enabled,
        leadingIcon = icon?.let { { Icon(it, 17.dp, tint = color) } },
    )
}

/**
 * The small mark on something the server hasn't confirmed yet. It's drawn
 * only: what it sits in says "Not synced yet" to TalkBack.
 */
@Composable
fun PendingMark(modifier: Modifier = Modifier) {
    Icon(Lucide.CloudUpload, 13.dp, modifier, Theme.mutedForeground)
}

// Rating

/**
 * A Rating in stars, in quarter steps as on the web. A tap opens a sheet to
 * rate, change, or clear it in, with room for quarter stars that a row this
 * size can't give a finger; it doesn't rate under a swipe, so scrolling past
 * never changes it.
 */
@Composable
fun RatingControl(units: Int?, title: String, set: (Int?) -> Unit) {
    var rating by rememberSaveable { mutableStateOf(false) }
    val label = text(R.string.rating)
    val value = units?.let { text(R.string.rating_value, Format.rating(it)) } ?: text(R.string.not_rated)
    val hint = text(R.string.rating_hint)
    Box(
        Modifier
            .testTag("book.detail.rating")
            .clearAndSetSemantics {
                contentDescription = label
                stateDescription = value
                role = Role.Button
                onClick(hint) {
                    rating = true
                    true
                }
            }
            .pressable(scale = 0.96f) { rating = true }
            .heightIn(min = 44.dp)
            .padding(horizontal = 4.dp),
        Alignment.Center,
    ) { PreciseStars(units ?: 0, 22.dp * textScale()) }
    if (rating) RatingSheet(title, units, set) { rating = false }
}

/** Five stars filled to a Rating's exact quarter, as the web's StarRating draws them, rather than rounded to halves. */
@Composable
fun PreciseStars(units: Int, size: Dp, modifier: Modifier = Modifier, spacing: Dp = 2.dp) {
    Row(modifier.clearAndSetSemantics {}, Arrangement.spacedBy(spacing)) {
        for (index in 0 until 5) {
            val fill = RatingRules.fill(units, index).toFloat()
            Box(Modifier.size(size)) {
                FixedIcon(Lucide.Star, size, tint = Theme.rating.copy(alpha = 0.55f))
                if (fill > 0f) {
                    FixedIcon(
                        Lucide.StarFill, size,
                        Modifier.drawWithContent { clipRect(right = this.size.width * fill) { this@drawWithContent.drawContent() } },
                        Theme.rating,
                    )
                }
            }
        }
    }
}

/**
 * Where a Rating is set in quarter stars: big stars to tap or drag across,
 * the number as it changes, and steps of a quarter either way. Done reads
 * Save once the Rating differs from what was saved, which it saves;
 * Cancel leaves the Rating as it was, and swiping the sheet away asks
 * before it does.
 */
@Composable
private fun RatingSheet(title: String, initial: Int?, set: (Int?) -> Unit, close: () -> Unit) {
    // The Rating as the sheet opened, kept when a sync changes it meanwhile,
    // so Done saves only what was picked here.
    val opened = rememberSaveable { initial ?: 0 }
    var value by rememberSaveable { mutableIntStateOf(initial ?: 0) }
    val haptics = LocalHapticFeedback.current
    val choose = { units: Int ->
        if (units != value) {
            value = units
            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        }
    }
    val ratingLabel = text(R.string.rating)
    val words = if (value == 0) text(R.string.not_rated) else text(R.string.rating_value, Format.rating(value))
    val changed = RatingRules.changed(value, opened.takeIf { it > 0 })
    Sheet(close, unsaved = changed) { hide ->
        Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 20.dp, bottom = 8.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            TextButton(hide, Modifier.testTag("rating.cancel")) { Text(text(R.string.cancel), color = Theme.foreground, style = Type.subheadline.medium) }
            Text(title, Modifier.weight(1f).semantics { heading() }, style = Type.headline.semibold, textAlign = TextAlign.Center, maxLines = 1, overflow = TextOverflow.Ellipsis)
            SmallPrimaryButton(
                text(if (changed) R.string.save else R.string.done),
                {
                    if (changed) set(RatingRules.saved(value))
                    hide()
                },
                Modifier.testTag("rating.done"),
            )
        }
        Column(
            Modifier.verticalScroll(rememberScrollState()).sheetEnd().fillMaxWidth().padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 24.dp),
            Arrangement.spacedBy(18.dp), Alignment.CenterHorizontally,
        ) {
            // As tall as a Rating's line even while it says Not rated, so the
            // sheet doesn't grow when the first star is picked.
            Box(Modifier.heightIn(min = 48.dp).clearAndSetSemantics {}, Alignment.Center) {
                Text("5", Modifier.alpha(0f), style = Type.geist(40.sp).bold.tabular)
                Text(
                    if (value == 0) text(R.string.not_rated) else Format.rating(value),
                    color = if (value == 0) Theme.mutedForeground else Theme.foreground,
                    style = Type.geist(if (value == 0) 22.sp else 40.sp).bold.tabular,
                )
            }
            BoxWithConstraints(Modifier.fillMaxWidth(), Alignment.Center) {
                val spacing = 6.dp
                // As big as the text size asks, but never wider than the sheet.
                val size = min(42.dp * textScale(), (maxWidth - spacing * 4) / 5)
                val across = with(LocalDensity.current) { (size * 5 + spacing * 4).toPx() }
                Box(
                    Modifier
                        .testTag("rating.stars")
                        .clearAndSetSemantics {
                            contentDescription = ratingLabel
                            stateDescription = words
                            progressBarRangeInfo = ProgressBarRangeInfo(value.toFloat(), 0f..20f, 19)
                            setProgress { target ->
                                value = target.roundToInt().coerceIn(0, 20)
                                true
                            }
                        }
                        .pointerInput(across) {
                            // A tick under the finger at each quarter, as it
                            // taps or drags across.
                            awaitEachGesture {
                                val down = awaitFirstDown()
                                choose(RatingRules.units((down.position.x / across).toDouble()))
                                down.consume()
                                while (true) {
                                    val event = awaitPointerEvent()
                                    val moved = event.changes.firstOrNull { it.id == down.id } ?: break
                                    if (!moved.pressed) break
                                    choose(RatingRules.units((moved.position.x / across).toDouble()))
                                    moved.consume()
                                }
                            }
                        },
                ) { PreciseStars(value, size, spacing = spacing) }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.CenterVertically) {
                StepCircle(Lucide.Minus, text(R.string.quarter_star_less), "rating.less", value > 0) { choose(RatingRules.step(value, -1)) }
                Text(
                    text(R.string.tap_or_drag_stars), Modifier.weight(1f, fill = false).clearAndSetSemantics {},
                    Theme.mutedForeground, style = Type.footnote, textAlign = TextAlign.Center,
                )
                StepCircle(Lucide.Plus, text(R.string.quarter_star_more), "rating.more", value < 20) { choose(RatingRules.step(value, 1)) }
            }
            // Its room is kept while there's no Rating to clear, so the
            // sheet doesn't jump when the first star is picked.
            val clearable = value != 0
            TextButton(
                { choose(0) },
                Modifier.alpha(if (clearable) 1f else 0f).then(if (clearable) Modifier.testTag("rating.clearInSheet") else Modifier.clearAndSetSemantics {}),
                enabled = clearable,
            ) {
                Text(text(R.string.clear_rating), color = Theme.destructive, style = Type.subheadline.medium)
            }
        }
    }
}

/** A round step button, a quarter star either way. */
@Composable
private fun StepCircle(icon: Lucide, label: String, tag: String, enabled: Boolean, onClick: () -> Unit) {
    Control(tag, label, onClick, Modifier.size(44.dp), enabled = enabled) {
        Box(Modifier.size(44.dp).background(Theme.secondary, CircleShape), Alignment.Center) { FixedIcon(icon, 18.dp, tint = Theme.foreground) }
    }
}

// Lists

/** The Lists a Book can go in, each with a check when it's there, and a new List made right here. */
@Composable
fun AddToListSheet(bookId: Long, close: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    // With the Book they're for, so a grid's sheet doesn't show the last
    // Book's checks until this one's are read.
    val read by observed("listChoices", bookId) { bookId to listChoices(it, bookId) }
    val choices = read?.takeIf { it.first == bookId }?.second
    var making by rememberSaveable { mutableStateOf(false) }
    Sheet(close) { hide ->
        SheetHeading(text(R.string.add_to_list)) { SmallPrimaryButton(text(R.string.done), hide, Modifier.testTag("addToList.done")) }
        Column(
            Modifier.verticalScroll(rememberScrollState()).sheetEnd().padding(start = 20.dp, end = 20.dp, top = 4.dp, bottom = 24.dp),
            Arrangement.spacedBy(14.dp),
        ) {
            Card(Modifier.fillMaxWidth(), Theme.rowShape) {
                CardRow({ making = true }, Modifier.testTag("addToList.new"), minHeight = 48.dp) {
                    Icon(Lucide.Plus, 16.dp, tint = Theme.primary)
                    Text(text(R.string.new_list), color = Theme.primary, style = Type.body.medium)
                }
            }
            val shown = choices ?: return@Column
            if (shown.isEmpty()) {
                Text(text(R.string.add_to_list_empty), Modifier.padding(horizontal = 4.dp), Theme.mutedForeground, style = Type.footnote)
            } else {
                Card(Modifier.fillMaxWidth(), Theme.rowShape) {
                    shown.forEachIndexed { index, choice ->
                        if (index > 0) Hairline(Modifier.padding(start = 16.dp))
                        ListChoiceRow(choice) {
                            scope.record(
                                model,
                                if (choice.contains) {
                                    ReadingChange.RemoveFromList(choice.id, bookId, choice.localId)
                                } else {
                                    ReadingChange.AddToList(choice.id, bookId, choice.localId)
                                },
                            )
                        }
                    }
                }
            }
        }
    }
    if (making) {
        ListFormSheet(text(R.string.new_list), close = { making = false }) { name, ordered ->
            val create = ReadingChange.CreateList(name, null, ordered)
            scope.record(model, create) { id -> if (id != null) model.change(ReadingChange.AddToList(id, bookId, create.localId)) }
        }
    }
}

/** A List the Book can go in, checked when it's there. One node, so flows find it by its id and name together. */
@Composable
private fun ListChoiceRow(choice: ListChoice, toggle: () -> Unit) {
    Row(
        Modifier
            .testTag("addToList.row")
            .fillMaxWidth()
            .clearAndSetSemantics {
                contentDescription = choice.name
                selected = choice.contains
                role = Role.Button
                onClick {
                    toggle()
                    true
                }
            }
            .clickable(onClick = toggle)
            .heightIn(min = 48.dp)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Text(choice.name, Modifier.weight(1f), style = Type.body)
        if (choice.contains) Icon(Lucide.Check, 16.dp, tint = Theme.primary)
    }
}

/** Names a List, new or renamed. A new List also picks whether its Books keep an order of their own (asksOrdered). */
@Composable
fun ListFormSheet(title: String, name: String = "", asksOrdered: Boolean = true, close: () -> Unit, save: (String, Boolean) -> Unit) {
    var entered by rememberSaveable { mutableStateOf(name) }
    var ordered by rememberSaveable { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    val fieldLabel = text(R.string.list_name)
    Sheet(close) { hide ->
        val submit = {
            ListNames.clean(entered)?.let { cleaned ->
                save(cleaned, ordered)
                hide()
            }
        }
        Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 20.dp, bottom = 8.dp), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            TextButton(hide, Modifier.testTag("listForm.cancel")) { Text(text(R.string.cancel), color = Theme.foreground, style = Type.subheadline.medium) }
            Text(title, Modifier.weight(1f).semantics { heading() }, style = Type.headline.semibold, textAlign = TextAlign.Center, maxLines = 1, overflow = TextOverflow.Ellipsis)
            SmallPrimaryButton(text(R.string.save), { submit() }, Modifier.testTag("listForm.save"), enabled = ListNames.clean(entered) != null)
        }
        Column(
            Modifier.verticalScroll(rememberScrollState()).sheetEnd().padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 24.dp),
            Arrangement.spacedBy(16.dp),
        ) {
            BasicTextField(
                entered, { entered = it },
                Modifier.testTag("listForm.name").fillMaxWidth().focusRequester(focus).semantics { contentDescription = fieldLabel },
                singleLine = true, textStyle = Type.body.copy(color = Theme.foreground), cursorBrush = SolidColor(Theme.primary),
                keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { submit() }),
            ) { field ->
                Box(
                    Modifier.heightIn(min = 48.dp).background(Theme.card, Theme.controlShape).border(1.dp, Theme.border, Theme.controlShape).padding(horizontal = 14.dp),
                    Alignment.CenterStart,
                ) {
                    if (entered.isEmpty()) OneLine(fieldLabel, color = Theme.mutedForeground, style = Type.body)
                    field()
                }
            }
            if (asksOrdered) {
                Row(
                    Modifier
                        .testTag("listForm.ordered")
                        .clip(Theme.controlShape)
                        .toggleable(ordered, role = Role.Switch) { ordered = it }
                        .fillMaxWidth()
                        .heightIn(min = 48.dp)
                        .padding(horizontal = 4.dp),
                    Arrangement.spacedBy(16.dp), Alignment.CenterVertically,
                ) {
                    Text(text(R.string.keep_own_order), Modifier.weight(1f), style = Type.body)
                    // Drawn only; the row is the control.
                    Switch(
                        ordered, onCheckedChange = null,
                        colors = SwitchDefaults.colors(
                            checkedTrackColor = Theme.primary, checkedThumbColor = Theme.primaryForeground,
                            uncheckedTrackColor = Theme.muted, uncheckedThumbColor = Theme.mutedForeground, uncheckedBorderColor = Theme.mutedForeground,
                        ),
                    )
                }
            }
        }
        LaunchedEffect(Unit) { focus.requestFocus() }
    }
}

// Saved positions

/**
 * Clears the user's saved place in a File, after asking, as the web's file
 * menu does: its readers open at the start, and the status and reading
 * history stay as they are.
 */
@Composable
fun ClearPositionDialog(fileId: Long, label: String, dismiss: () -> Unit) {
    val model = LocalModel.current
    val scope = rememberCoroutineScope()
    ConfirmDialog(
        text(R.string.clear_saved_position_title), text(R.string.clear), "clearPosition.confirm", dismiss,
        text(R.string.clear_saved_position_message, label), cancelTag = "clearPosition.cancel",
    ) {
        dismiss()
        scope.record(model, ReadingChange.ClearPosition(fileId))
    }
}

