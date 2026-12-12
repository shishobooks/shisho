package com.shishobooks.shisho.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.media.MediaRouter2
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.scale
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AudioChapters
import com.shishobooks.shisho.core.Bookmark
import com.shishobooks.shisho.core.ChapterListScroll
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ListeningFile
import com.shishobooks.shisho.core.PlaybackSpeed
import com.shishobooks.shisho.core.PlayerSettings
import com.shishobooks.shisho.core.SleepTimer
import com.shishobooks.shisho.core.SleepTimerRules
import com.shishobooks.shisho.core.bookmarks
import com.shishobooks.shisho.player.AudioPlayer
import kotlinx.coroutines.launch

// The header

/**
 * The system's output picker, for speakers and headphones, beside the menu,
 * where the iOS app has AirPlay: the Output Switcher from Android 14, the
 * media output dialog before it, and the volume panel where there's neither.
 */
@Composable
fun OutputButton() {
    val context = LocalContext.current
    Control("player.airplay", text(R.string.output), { showOutputSwitcher(context) }, Modifier.size(44.dp)) {
        RoundIcon(Lucide.Speaker)
    }
}

private fun showOutputSwitcher(context: Context) {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE && MediaRouter2.getInstance(context).showSystemOutputSwitcher()) return
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
        // System UI's media output dialog, which androidx.mediarouter opens the same way.
        context.sendBroadcast(
            Intent("com.android.systemui.action.LAUNCH_MEDIA_OUTPUT_DIALOG").setPackage("com.android.systemui")
                .putExtra("package_name", context.packageName),
        )
        return
    }
    val panel = Intent(Settings.Panel.ACTION_VOLUME).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        context.startActivity(panel)
    } catch (_: ActivityNotFoundException) {
        // A phone with no volume panel has nothing to show.
    }
}

/** An icon in the round, translucent button variant E's player header uses. */
@Composable
fun RoundIcon(icon: Lucide, size: Dp = 20.dp) {
    Box(Modifier.size(40.dp).background(Theme.background.copy(alpha = 0.4f), CircleShape), Alignment.Center) { FixedIcon(icon, size) }
}

/** The header's menu: the Bookmarks list, and the player's settings. */
@Composable
fun PlayerMenu(player: AudioPlayer, showBookmarks: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    // The menu's page: its main list, or one skip's lengths.
    var picking by remember { mutableStateOf<Boolean?>(null) }
    Box {
        Control("player.more", text(R.string.more), { picking = null; open = true }, Modifier.size(44.dp)) { RoundIcon(Lucide.Ellipsis) }
        ChoiceMenu(open, { open = false }) {
            val forward = picking
            if (forward == null) {
                MenuRow(text(R.string.bookmarks), Lucide.Bookmark, Modifier.testTag("player.bookmarks")) {
                    open = false
                    showBookmarks()
                }
                HorizontalDivider(color = Theme.border)
                MenuRow(
                    text(R.string.skip_back), Lucide.RotateCcw, Modifier.testTag("settings.skipBack"),
                    value = countOf(R.plurals.seconds_long, player.backInterval.toInt()), chevron = true,
                ) { picking = false }
                MenuRow(
                    text(R.string.skip_forward), Lucide.RotateCw, Modifier.testTag("settings.skipForward"),
                    value = countOf(R.plurals.seconds_long, player.forwardInterval.toInt()), chevron = true,
                ) { picking = true }
                MenuRow(
                    text(R.string.rewind_after_pause), Lucide.ClockArrowUp, Modifier.testTag("settings.smartRewind").semantics { selected = player.smartRewind },
                    checked = player.smartRewind,
                ) { player.chooseSmartRewind(!player.smartRewind) }
            } else {
                MenuRow(text(if (forward) R.string.skip_forward else R.string.skip_back), Lucide.ChevronLeft) { picking = null }
                HorizontalDivider(color = Theme.border)
                val current = if (forward) player.forwardInterval else player.backInterval
                for (seconds in PlayerSettings.skipLengths) {
                    Choice(countOf(R.plurals.seconds_long, seconds.toInt()), seconds == current) {
                        if (forward) player.chooseSkipForward(seconds) else player.chooseSkipBack(seconds)
                        open = false
                    }
                }
            }
        }
    }
}

/** A row of the player's menu: an icon, its name, and its value or check. */
@Composable
private fun MenuRow(
    label: String, icon: Lucide, modifier: Modifier = Modifier, value: String? = null, chevron: Boolean = false, checked: Boolean? = null,
    onClick: () -> Unit,
) {
    DropdownMenuItem(
        text = { Text(label, style = Type.subheadline) }, onClick = onClick, modifier = modifier,
        leadingIcon = { FixedIcon(icon, 18.dp) },
        trailingIcon = when {
            value != null -> ({
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(value, color = Theme.mutedForeground, style = Type.footnote)
                    if (chevron) FixedIcon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
                }
            })
            checked == true -> ({ FixedIcon(Lucide.Check, 18.dp, tint = Theme.primary) })
            else -> null
        },
    )
}

// Where playback is

/**
 * The chapter playing, which opens the chapter list, and the scrubber
 * under it with the times: the only part of Now Playing that reads where
 * playback is, so the rest doesn't redraw as it plays.
 */
@Composable
fun NowPlayingPosition(player: AudioPlayer, file: ListeningFile, dragging: (Boolean) -> Unit, showChapters: () -> Unit) {
    val model = LocalModel.current
    // Where the scrubber is while it's dragged, in seconds into the File.
    // Another File opening, as from a car, ends the drag.
    var scrubbing by remember(file.fileId) { mutableStateOf<Double?>(null) }
    // The span the scrubber keeps for the whole of a drag.
    var dragBounds by remember(file.fileId) { mutableStateOf<Pair<Double, Double>?>(null) }
    val wholeBook = model.scrubsWholeBook
    Column(Modifier.fillMaxWidth()) {
        ChapterRow(player, file, wholeBook, scrubbing, showChapters)
        val bounds = dragBounds ?: if (wholeBook) 0.0 to file.duration else player.chapterBounds
        val length = maxOf(1.0, bounds.second - bounds.first)
        val shown = scrubbing ?: player.position
        val elapsed = (shown - bounds.first).coerceIn(0.0, length)
        val left = PlaybackSpeed.timeLeft(shown, bounds.second, player.rate)
        key(file.fileId) {
            Scrubber(
                elapsed, length,
                label = text(if (wholeBook) R.string.position_in_book else R.string.position_in_chapter),
                spoken = text(R.string.position_of, Format.clock(elapsed), Format.clock(length)),
                onDrag = { dragged ->
                    if (dragged != null) {
                        if (dragBounds == null) {
                            dragBounds = bounds
                            dragging(true)
                        }
                        scrubbing = bounds.first + dragged
                    } else {
                        scrubbing = null
                        dragBounds = null
                        dragging(false)
                    }
                },
                // The end of a chapter is just before the next one starts.
                onCommit = { place -> player.seek(bounds.first + minOf(place, maxOf(0.0, length - 0.5))) },
                modifier = Modifier.padding(top = 12.dp),
            )
        }
        val leftText = text(if (wholeBook) R.string.left_in_book else R.string.left_in_chapter, Format.clock(left), PlaybackSpeed.label(player.rate))
        val timeLeft: @Composable (Modifier) -> Unit = { modifier ->
            Control(
                "player.left", leftText, { model.toggleScrubsWholeBook() }, modifier.heightIn(min = 32.dp), scale = 0.98f, shape = Theme.controlShape,
                hint = text(if (wholeBook) R.string.span_chapter_hint else R.string.span_book_hint),
            ) {
                Text(leftText, color = Theme.foreground.copy(alpha = 0.7f), style = Type.caption.medium.tabular, textAlign = TextAlign.Center, maxLines = 2)
            }
        }
        val remaining = Format.clock(length - elapsed)
        val muted = Theme.foreground.copy(alpha = 0.7f)
        // At the largest text sizes the time left goes under the times, so none of them wraps.
        val stacked = Theme.largeText
        Row(Modifier.fillMaxWidth().padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            val elapsedSpoken = text(R.string.elapsed, Format.clock(elapsed))
            Text(Format.clock(elapsed), Modifier.testTag("player.position").semantics { contentDescription = elapsedSpoken }, muted, style = Type.caption.medium.tabular)
            if (stacked) Spacer(Modifier.weight(1f)) else timeLeft(Modifier.weight(1f).padding(horizontal = 8.dp))
            val remainingSpoken = text(if (wholeBook) R.string.book_remaining else R.string.chapter_remaining, remaining)
            Text("-$remaining", Modifier.semantics { contentDescription = remainingSpoken }, muted, style = Type.caption.medium.tabular)
        }
        if (stacked) timeLeft(Modifier.fillMaxWidth())
    }
}

/** The chapter playing, or while a whole book's bar is dragged, the chapter under the drag; tapping it lists the chapters. */
@Composable
private fun ChapterRow(player: AudioPlayer, file: ListeningFile, wholeBook: Boolean, scrubbing: Double?, showChapters: () -> Unit) {
    val model = LocalModel.current
    val dragged = if (wholeBook && scrubbing != null) AudioChapters.index(scrubbing, file.chapters) else null
    val label = dragged?.let { model.chapterName(it, AudioChapters.title(it, file.chapters)) } ?: player.chapterTitle ?: text(R.string.no_chapters)
    val hasChapters = file.chapters.isNotEmpty()
    Row(Modifier.padding(top = 12.dp).heightIn(min = 32.dp), Arrangement.spacedBy(7.dp), Alignment.CenterVertically) {
        PlayingIndicator(player.showsPlaying && !player.isBuffering)
        // Its own node, so flows find the chapter by its id and name; a tap
        // on it lists the chapters too, without making it a button that
        // would take its name. A node under another is left out of the
        // accessibility tree, so the button is beside it, not over it.
        Text(
            label,
            Modifier
                .testTag("player.chapter")
                .weight(1f, fill = false)
                .then(if (hasChapters) Modifier.pointerInput(Unit) { detectTapGestures { showChapters() } } else Modifier),
            Theme.primary, style = Type.footnote.medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
        )
        if (hasChapters) {
            Control(
                "player.chapterLink", text(R.string.chapters_title), showChapters, Modifier.size(32.dp), shape = Theme.controlShape,
                hint = text(R.string.shows_chapters),
            ) {
                FixedIcon(Lucide.ChevronDown, 14.dp, Modifier.alpha(0.6f), Theme.primary)
            }
        }
        if (player.isBuffering) {
            val loading = text(R.string.loading)
            CircularProgressIndicator(Modifier.size(12.dp).semantics { contentDescription = loading }, Theme.primary, strokeWidth = 1.5.dp)
        }
    }
}

/**
 * The web player's scrubber: a thick track filled in the brand color and a
 * white handle ringed with it. Only the handle drags, so a tap near the bar
 * never jumps the place; TalkBack moves it by its own steps, or by step
 * when one's given, calling onAdjust for each instead of onCommit when the
 * bar treats a run of them as one move. marks are places ticked on the
 * track, such as where each chapter starts, in the same units as current.
 * Disabled, it shows where it is but neither drags nor adjusts.
 */
@Composable
fun Scrubber(
    current: Double, length: Double, label: String, spoken: String, onDrag: (Double?) -> Unit, onCommit: (Double) -> Unit,
    modifier: Modifier = Modifier, tag: String = "player.scrubber", step: Double? = null, onAdjust: ((Double) -> Unit)? = null,
    marks: List<Double> = emptyList(), enabled: Boolean = true,
) {
    var dragging by remember { mutableStateOf<Double?>(null) }
    val density = LocalDensity.current
    // A drag outlasts the values it began with, which change as it moves
    // and as the File plays, so its handler reads the latest.
    val latestCurrent by rememberUpdatedState(current)
    val latestLength by rememberUpdatedState(length)
    val latestDrag by rememberUpdatedState(onDrag)
    val latestCommit by rememberUpdatedState(onCommit)
    BoxWithConstraints(
        modifier
            .fillMaxWidth()
            .height(TARGET)
            .testTag(tag)
            .semantics {
                contentDescription = label
                stateDescription = spoken
                val range = 0f..length.toFloat().let { if (it > 0f) it else 1f }
                val steps = step?.let { maxOf(0, (length / it).toInt() - 1) } ?: 0
                progressBarRangeInfo = ProgressBarRangeInfo(current.toFloat(), range, steps)
                if (!enabled) {
                    disabled()
                    return@semantics
                }
                setProgress { target ->
                    (onAdjust ?: onCommit)(target.toDouble().coerceIn(0.0, length))
                    true
                }
            },
        Alignment.CenterStart,
    ) {
        val width = with(density) { maxWidth.toPx() }
        val travel = maxOf(1f, width - with(density) { THUMB.toPx() })
        val latestTravel by rememberUpdatedState(travel)
        val shown = dragging ?: current
        val fraction = if (length > 0) (shown / length).toFloat().coerceIn(0f, 1f) else 0f
        val x = with(density) { (travel * fraction).toDp() }
        Box(Modifier.fillMaxWidth().height(TRACK).clip(CircleShape).background(Theme.foreground.copy(alpha = 0.14f)))
        Box(Modifier.width(minOf(maxWidth, x + THUMB / 2)).height(TRACK).clip(CircleShape).background(Theme.primary))
        // One drawing for every mark, rather than a box each: a book can have a hundred chapters.
        if (marks.isNotEmpty()) {
            val tick = Theme.foreground.copy(alpha = 0.3f)
            Canvas(Modifier.fillMaxWidth().height(12.dp)) {
                val thumb = THUMB.toPx()
                val tickWidth = 1.5.dp.toPx()
                for (mark in marks) {
                    val centre = thumb / 2 + travel * (if (length > 0) (mark / length).toFloat() else 0f).coerceIn(0f, 1f)
                    drawRoundRect(tick, Offset(centre - tickWidth / 2, 0f), Size(tickWidth, size.height), CornerRadius(tickWidth / 2))
                }
            }
        }
        Box(
            Modifier
                .offset(x = x - (TARGET - THUMB) / 2)
                .size(TARGET)
                .pointerInput(enabled) {
                    if (!enabled) return@pointerInput
                    var start = 0.0
                    var moved = 0f
                    detectHorizontalDragGestures(
                        onDragStart = {
                            start = latestCurrent
                            moved = 0f
                            dragging = start
                            latestDrag(start)
                        },
                        onDragEnd = {
                            val place = dragging ?: start
                            dragging = null
                            latestDrag(null)
                            latestCommit(place)
                        },
                        onDragCancel = {
                            dragging = null
                            latestDrag(null)
                        },
                    ) { change, amount ->
                        change.consume()
                        moved += amount
                        val place = (start + moved / latestTravel * latestLength).coerceIn(0.0, latestLength)
                        dragging = place
                        latestDrag(place)
                    }
                },
            Alignment.Center,
        ) {
            // White in both appearances, as the system slider's handle is, ringed in the brand color.
            Box(
                Modifier
                    .scale(if (dragging == null) 1f else 1.25f)
                    .size(THUMB)
                    .shadow(3.dp, CircleShape)
                    .background(Color.White, CircleShape)
                    .border(2.dp, Theme.primary, CircleShape),
            )
        }
    }
}

private val THUMB = 20.dp
private val TRACK = 8.dp

/** The handle's touch target. */
private val TARGET = 44.dp

// The tools

/** The tools under the transport, evenly spaced: the speed stepper, then Sleep, Bookmark, and Chapters, each an icon over its name. */
@Composable
fun PlayerToolbar(player: AudioPlayer, addBookmark: () -> Unit, showChapters: () -> Unit, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxWidth()) {
        Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.foreground.copy(alpha = 0.12f)))
        // One row, spread edge to edge, as on iOS; the speed stepper gets a
        // row of its own only where the tools don't fit beside it, and there
        // each tool keeps to its share of the width.
        Layout({ Speed(player); Tools(player, addBookmark, showChapters) }, Modifier.fillMaxWidth().padding(top = 12.dp)) { measurables, constraints ->
            val width = constraints.maxWidth
            val natural = measurables.sumOf { it.maxIntrinsicWidth(Constraints.Infinity) }
            if (natural + (measurables.size - 1) * 4.dp.roundToPx() <= width) {
                val parts = measurables.map { it.measure(Constraints()) }
                val between = (width - parts.sumOf { it.width }) / (parts.size - 1)
                layout(width, parts.maxOf { it.height }) {
                    var x = 0
                    parts.forEach {
                        it.placeRelative(x, 0)
                        x += it.width + between
                    }
                }
            } else {
                val speed = measurables.first().measure(Constraints(maxWidth = width))
                val tools = measurables.drop(1).let { rest -> rest.map { it.measure(Constraints(maxWidth = width / rest.size)) } }
                val below = speed.height + 12.dp.roundToPx()
                val around = (width - tools.sumOf { it.width }).coerceAtLeast(0) / (tools.size + 1)
                layout(width, below + tools.maxOf { it.height }) {
                    speed.placeRelative((width - speed.width) / 2, 0)
                    var x = around
                    tools.forEach {
                        it.placeRelative(x, below)
                        x += it.width + around
                    }
                }
            }
        }
    }
}

@Composable
private fun Tools(player: AudioPlayer, addBookmark: () -> Unit, showChapters: () -> Unit) {
    SleepMenu(player)
    Control("player.bookmark", text(R.string.add_bookmark), addBookmark, hint = text(R.string.add_bookmark_hint), shape = Theme.controlShape) {
        ToolLabel(Lucide.BookmarkPlus, text(R.string.bookmark))
    }
    Control(
        "player.chapters", text(R.string.chapters_title), showChapters, enabled = player.file?.chapters?.isNotEmpty() == true, shape = Theme.controlShape,
    ) {
        ToolLabel(Lucide.ListMusic, text(R.string.chapters_title))
    }
}

/** A tool's icon over its name, in variant E's muted ink, or the brand color while it's on. */
@Composable
private fun ToolLabel(icon: Lucide, caption: String, active: Boolean = false, minWidth: Dp = 60.dp) {
    val color = if (active) Theme.primary else Theme.foreground.copy(alpha = 0.66f)
    Column(Modifier.widthIn(min = max(60.dp, minWidth)).heightIn(min = 44.dp), Arrangement.spacedBy(5.dp), Alignment.CenterHorizontally) {
        Box(Modifier.size(36.dp, 30.dp), Alignment.Center) { FixedIcon(icon, 22.dp, tint = color) }
        Text(caption, color = color, style = toolCaption, maxLines = 1)
    }
}

/** A tool's name under its icon. */
private val toolCaption: TextStyle @Composable get() = Type.geist(fixed(11.dp)).copy(fontWeight = FontWeight.Medium).tabular

/** Speed in the web player's 0.1 steps, remembered per File, in the web app's button group. */
@Composable
private fun Speed(player: AudioPlayer) {
    val border = Theme.foreground.copy(alpha = 0.14f)
    val shape = RoundedCornerShape(8.dp)
    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp)) {
        // As tall as the tools' icons, so the captions line up; Compose
        // widens a small button's touch target, so its buttons stay easy to
        // hit. The group's shadow is drawn behind them rather than on a
        // parent, whose clip would cut those targets back to the group.
        Box(Modifier.height(30.dp)) {
            Box(Modifier.matchParentSize().shadow(1.dp, shape).background(Theme.background, shape).background(Theme.background.copy(alpha = 0.5f), shape).border(1.dp, border, shape))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Control("player.speedDown", text(R.string.slower), { player.stepRate(-1) }, Modifier.size(32.dp, 30.dp), enabled = player.rate > PlaybackSpeed.range.start, shape = shape) {
                    FixedIcon(Lucide.Minus, 15.dp)
                }
                val label = PlaybackSpeed.label(player.rate)
                val spoken = text(R.string.speed_value, label)
                Box(
                    Modifier
                        .testTag("player.speed")
                        .clearAndSetSemantics { contentDescription = spoken }
                        .widthIn(min = 46.dp)
                        .height(30.dp)
                        .drawSides(border),
                    Alignment.Center,
                ) {
                    Text(label, style = Type.geist(fixed(14.dp)).copy(fontWeight = FontWeight.ExtraBold, letterSpacing = (-0.3).sp).tabular)
                }
                Control("player.speedUp", text(R.string.faster), { player.stepRate(1) }, Modifier.size(32.dp, 30.dp), enabled = player.rate < PlaybackSpeed.range.endInclusive, shape = shape) {
                    FixedIcon(Lucide.Plus, 15.dp)
                }
            }
        }
        Text(
            text(R.string.speed), Modifier.clearAndSetSemantics {}, Theme.foreground.copy(alpha = 0.66f),
            style = Type.geist(fixed(11.dp)).copy(fontWeight = FontWeight.Medium),
        )
    }
}

/** The lines either side of the speed, between its buttons. */
private fun Modifier.drawSides(color: Color) = drawBehind {
    val stroke = 1.dp.toPx()
    drawRect(color, size = Size(stroke, size.height))
    drawRect(color, topLeft = Offset(size.width - stroke, 0f), size = Size(stroke, size.height))
}

/** The sleep timer's lengths, the end of the chapter, and turning it off. */
@Composable
private fun SleepMenu(player: AudioPlayer) {
    var open by remember { mutableStateOf(false) }
    val timer = player.sleepTimer
    val caption = when (timer) {
        SleepTimer.Off -> text(R.string.sleep)
        is SleepTimer.Counting -> Format.clock(timer.left)
        SleepTimer.EndOfChapter -> text(R.string.chapter_end)
    }
    // The time left is in the label itself, so TalkBack reads it.
    val label = when (timer) {
        SleepTimer.Off -> text(R.string.sleep_timer_off)
        is SleepTimer.Counting -> text(R.string.sleep_timer_left, Format.clock(timer.left))
        SleepTimer.EndOfChapter -> text(R.string.sleep_timer_chapter)
    }
    // As wide as its widest caption, so setting or ending the timer doesn't
    // change whether the tools fit in one row.
    val measurer = rememberTextMeasurer()
    val style = toolCaption
    val captions = listOf(text(R.string.sleep), text(R.string.chapter_end), Format.clock(SleepTimerRules.lengths.max()))
    val widest = with(LocalDensity.current) { remember(captions, style) { captions.maxOf { measurer.measure(it, style).size.width } }.toDp() }
    Box {
        Control("player.sleep", label, { open = true }, shape = Theme.controlShape) {
            ToolLabel(if (timer == SleepTimer.Off) Lucide.Moon else Lucide.MoonFill, caption, active = timer != SleepTimer.Off, minWidth = widest)
        }
        ChoiceMenu(open, { open = false }) {
            if (timer != SleepTimer.Off) {
                DropdownMenuItem(
                    text = { Text(text(R.string.turn_off_timer), color = Theme.destructive, style = Type.subheadline) },
                    onClick = {
                        player.chooseSleepTimer(SleepTimer.Off)
                        open = false
                    },
                    modifier = Modifier.testTag("sleep.off"),
                    leadingIcon = { FixedIcon(Lucide.X, 18.dp, tint = Theme.destructive) },
                )
            }
            for (length in SleepTimerRules.lengths) {
                val minutes = (length / 60).toInt()
                DropdownMenuItem(
                    text = { Text(countOf(R.plurals.minutes_long, minutes), style = Type.subheadline) },
                    onClick = {
                        player.chooseSleepTimer(SleepTimer.Counting(length, length))
                        open = false
                    },
                    modifier = Modifier.testTag("sleep.minutes.$minutes"),
                )
            }
            DropdownMenuItem(
                text = { Text(text(R.string.end_of_chapter), style = Type.subheadline) },
                onClick = {
                    player.chooseSleepTimer(SleepTimer.EndOfChapter)
                    open = false
                },
                modifier = Modifier.testTag("sleep.endOfChapter"),
            )
        }
    }
}

// Notes

/**
 * Asks for a Bookmark's note, with its field focused, as the iOS app's
 * alert does. Ids are shared with iOS, so tags names the field, Save, and
 * Cancel.
 */
@Composable
fun NoteDialog(title: String, message: String, initial: String, tags: Triple<String, String, String>, dismiss: () -> Unit, save: (String) -> Unit) {
    var note by rememberSaveable { mutableStateOf(initial) }
    val focus = remember { FocusRequester() }
    AlertDialog(
        dismiss,
        modifier = Modifier.testIds(),
        title = { Text(title, style = Type.title3.semibold) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(message, style = Type.subheadline, color = Theme.mutedForeground)
                val spoken = text(R.string.note)
                BasicTextField(
                    note, { note = it },
                    Modifier
                        .testTag(tags.first)
                        .focusRequester(focus)
                        .semantics { contentDescription = spoken }
                        .fillMaxWidth(),
                    textStyle = Type.body.copy(color = Theme.foreground), cursorBrush = SolidColor(Theme.primary),
                    keyboardOptions = KeyboardOptions.Default,
                ) { field ->
                    Box(
                        Modifier.fillMaxWidth().heightIn(min = 44.dp).background(Theme.card, Theme.controlShape).border(1.dp, Theme.input, Theme.controlShape)
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        Alignment.CenterStart,
                    ) {
                        if (note.isEmpty()) Text(spoken, Modifier.clearAndSetSemantics {}, Theme.mutedForeground, style = Type.body)
                        field()
                    }
                }
            }
        },
        confirmButton = { TextButton({ save(note) }, Modifier.testTag(tags.second)) { Text(text(R.string.save), color = Theme.primary, style = Type.subheadline.semibold) } },
        dismissButton = { TextButton(dismiss, Modifier.testTag(tags.third)) { Text(text(R.string.cancel), color = Theme.foreground, style = Type.subheadline.medium) } },
        shape = Theme.cardShape, containerColor = Theme.card, titleContentColor = Theme.foreground, tonalElevation = 0.dp,
    )
    LaunchedEffect(Unit) { focus.requestFocus() }
}

// The chapters and Bookmarks sheet

enum class PlayerListTab { Chapters, Bookmarks }

/**
 * The File's chapters and the user's Bookmarks in it, as a sheet with a tab
 * for each, in the web app's look: bordered lists on the page's
 * background, the chapter playing in the brand color.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PlayerListSheet(player: AudioPlayer, start: PlayerListTab, close: () -> Unit) {
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = false)
    val scope = rememberCoroutineScope()
    val done: () -> Unit = { scope.launch { state.hide() }.invokeOnCompletion { close() } }
    var tab by rememberSaveable { mutableStateOf(start) }
    var editing by remember { mutableStateOf<Bookmark?>(null) }
    val fileId = player.file?.fileId ?: 0L
    val bookmarks by observed("bookmarks", fileId) { bookmarks(it, fileId) }
    ModalBottomSheet(close, sheetState = state, containerColor = Theme.background, contentColor = Theme.foreground, tonalElevation = 0.dp) {
        Column(Modifier.testIds().fillMaxWidth().fillMaxHeight(0.92f)) {
            Box(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 10.dp), Alignment.Center) {
                SegmentedChoice(
                    listOf(
                        Triple(PlayerListTab.Chapters, text(R.string.chapters_title), "list.chapters"),
                        Triple(PlayerListTab.Bookmarks, text(R.string.bookmarks), "list.bookmarks"),
                    ),
                    tab,
                ) { tab = it }
                Text(
                    text(R.string.done),
                    Modifier
                        .align(Alignment.CenterEnd)
                        .testTag("list.done")
                        .heightIn(min = 44.dp)
                        .pressable(onClick = done)
                        .padding(horizontal = 4.dp)
                        .wrapCentered(),
                    Theme.primary, style = Type.subheadline.semibold,
                )
            }
            when (tab) {
                PlayerListTab.Chapters -> ChapterList(player) { seconds ->
                    player.seek(seconds)
                    done()
                }
                PlayerListTab.Bookmarks -> BookmarkList(player, bookmarks, edit = { editing = it }) { seconds ->
                    player.seek(seconds)
                    done()
                }
            }
        }
    }
    editing?.let { bookmark ->
        NoteDialog(
            text(R.string.edit_note), text(R.string.edit_note_message), bookmark.note.orEmpty(), Triple("bookmarks.note", "bookmarks.save", "bookmarks.cancel"),
            dismiss = { editing = null },
        ) { note ->
            player.editBookmark(bookmark, note)
            editing = null
        }
    }
}

private fun Modifier.wrapCentered() = wrapContentHeight(Alignment.CenterVertically)

/** Two choices in the web app's segmented style: a muted track with the chosen one raised. */
@Composable
fun <T> SegmentedChoice(options: List<Triple<T, String, String>>, selection: T, choose: (T) -> Unit) {
    val dark = isSystemInDarkTheme()
    Row(Modifier.background(Theme.foreground.copy(alpha = 0.08f), RoundedCornerShape(8.dp)).padding(3.dp)) {
        for ((value, label, tag) in options) {
            val chosen = value == selection
            Box(
                Modifier
                    .testTag(tag)
                    .clearAndSetSemantics {
                        contentDescription = label
                        role = Role.Tab
                        selected = chosen
                        onClick {
                            choose(value)
                            true
                        }
                    }
                    .heightIn(min = 32.dp)
                    .then(
                        if (chosen) {
                            Modifier.shadow(if (dark) 0.dp else 1.5.dp, RoundedCornerShape(6.dp))
                                .background(if (dark) Theme.foreground.copy(alpha = 0.16f) else Theme.background.copy(alpha = 0.85f), RoundedCornerShape(6.dp))
                        } else {
                            Modifier
                        },
                    )
                    .pressable(shape = RoundedCornerShape(6.dp)) { choose(value) }
                    .padding(horizontal = 12.dp),
                Alignment.Center,
            ) {
                Text(label, color = if (chosen) Theme.foreground else Theme.foreground.copy(alpha = 0.65f), style = Type.caption.medium, maxLines = 1)
            }
        }
    }
}

@Composable
private fun ChapterList(player: AudioPlayer, go: (Double) -> Unit) {
    val model = LocalModel.current
    val file = player.file ?: return
    val list = rememberLazyListState(initialFirstVisibleItemIndex = ChapterListScroll.firstRow(showing = player.chapterIndex ?: 0))
    LazyColumn(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
            .clip(Theme.shape)
            .border(1.dp, Theme.border, Theme.shape),
        list,
    ) {
        itemsIndexed(file.chapters) { index, chapter ->
            if (index > 0) HorizontalDivider(color = Theme.border)
            val playing = player.chapterIndex == index
            val end = AudioChapters.end(index, file.chapters, file.duration)
            // Unknown for the last chapter of a File without a length.
            val length = if (end > chapter.start) Format.duration(end - chapter.start) else null
            val name = model.chapterName(index, AudioChapters.title(index, file.chapters))
            Control(
                "chapters.row", listOfNotNull(name, length).joinToString(", "), { go(chapter.start) }, Modifier.fillMaxWidth(),
                scale = 1f, shape = Theme.shape, selected = playing,
            ) {
                Row(
                    Modifier.fillMaxWidth().background(if (playing) Theme.primary.copy(alpha = 0.1f) else Color.Transparent).padding(horizontal = 12.dp, vertical = 11.dp),
                    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
                ) {
                    Box(Modifier.width(20.dp)) {
                        if (playing) {
                            PlayingIndicator(player.showsPlaying && !player.isBuffering)
                        } else {
                            Text((index + 1).toString(), color = Theme.mutedForeground, style = Type.caption.tabular)
                        }
                    }
                    Text(name, Modifier.weight(1f), if (playing) Theme.primary else Theme.foreground, style = Type.subheadline.medium)
                    length?.let { Text(it, color = if (playing) Theme.primary else Theme.mutedForeground, style = Type.caption.tabular) }
                }
            }
        }
        item { Spacer(Modifier.windowInsetsPadding(WindowInsets.navigationBars).height(24.dp)) }
    }
}

/**
 * As the web player lists them: each in its own bordered row, its time and
 * note, with edit and delete beside it. Pressing and holding one offers the
 * same, as on iOS.
 */
@Composable
private fun BookmarkList(player: AudioPlayer, bookmarks: List<Bookmark>?, edit: (Bookmark) -> Unit, go: (Double) -> Unit) {
    val model = LocalModel.current
    val chapters = player.file?.chapters.orEmpty()
    LazyColumn(Modifier.fillMaxWidth().padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (bookmarks?.isEmpty() == true) {
            item {
                Text(text(R.string.no_bookmarks), Modifier.padding(vertical = 8.dp).testTag("bookmarks.empty"), Theme.mutedForeground, style = Type.subheadline)
            }
        }
        items(bookmarks.orEmpty(), key = { it.id }) { bookmark ->
            val time = Format.clock(bookmark.seconds)
            val made = moment(bookmark.createdAt)
            val detail = AudioChapters.index(bookmark.seconds, chapters)?.let { "${model.chapterName(it, AudioChapters.title(it, chapters))} · $made" } ?: made
            var menu by remember { mutableStateOf(false) }
            Row(Modifier.fillMaxWidth().border(1.dp, Theme.border, RoundedCornerShape(6.dp)).padding(8.dp), Arrangement.spacedBy(4.dp), Alignment.Top) {
                Box(Modifier.weight(1f)) {
                    Control(
                        "bookmarks.row", bookmark.note?.let { text(R.string.time_and_note, time, it) } ?: time, { go(bookmark.seconds) }, Modifier.fillMaxWidth(),
                        scale = 0.99f, shape = Theme.shape, hint = text(R.string.goes_to_moment), onLongClick = { menu = true },
                    ) {
                        Column(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp), Arrangement.spacedBy(3.dp)) {
                            Text(time, style = Type.subheadline.medium.tabular)
                            bookmark.note?.let { Text(it, color = Theme.mutedForeground, style = Type.subheadline) }
                            Text(detail, color = Theme.mutedForeground, style = Type.caption)
                        }
                    }
                    ChoiceMenu(menu, { menu = false }) {
                        MenuItem(text(R.string.edit_note), "bookmarks.menu.editNote", {
                            menu = false
                            edit(bookmark)
                        }, Lucide.Pencil)
                        MenuItem(text(R.string.delete), "bookmarks.menu.delete", {
                            menu = false
                            player.deleteBookmark(bookmark)
                        }, Lucide.Trash, destructive = true)
                    }
                }
                Control("bookmarks.editNote", text(R.string.edit_note_for, time), { edit(bookmark) }, Modifier.size(44.dp)) {
                    FixedIcon(Lucide.Pencil, 17.dp, tint = Theme.mutedForeground)
                }
                Control("bookmarks.delete", text(R.string.delete_bookmark_at, time), { player.deleteBookmark(bookmark) }, Modifier.size(44.dp)) {
                    FixedIcon(Lucide.Trash, 17.dp, tint = Theme.mutedForeground)
                }
            }
        }
        item { Spacer(Modifier.windowInsetsPadding(WindowInsets.navigationBars).height(24.dp)) }
    }
}
