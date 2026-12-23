package com.shishobooks.shisho.reader

import android.view.ViewGroup
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.AnimationState
import androidx.compose.animation.core.EaseIn
import androidx.compose.animation.core.EaseInOut
import androidx.compose.animation.core.FloatDecayAnimationSpec
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateDecay
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.generateDecayAnimationSpec
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.tappableElement
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.scale
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Outline
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathOperation
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.changedToDownIgnoreConsumed
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.boundsInRoot
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.dismiss
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.invisibleToUser
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.graphics.toColorInt
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ImageDismiss
import com.shishobooks.shisho.core.ImageZoom
import com.shishobooks.shisho.core.NotePlacement
import com.shishobooks.shisho.core.ReaderProgress
import com.shishobooks.shisho.core.ReaderSettings
import com.shishobooks.shisho.core.ReaderTitleLayout
import com.shishobooks.shisho.core.TurnDirection
import com.shishobooks.shisho.ui.Control
import com.shishobooks.shisho.ui.FixedIcon
import com.shishobooks.shisho.ui.Icon
import com.shishobooks.shisho.ui.Lucide
import com.shishobooks.shisho.ui.OutlineButton
import com.shishobooks.shisho.ui.PlaceOfferBanner
import com.shishobooks.shisho.ui.Scrubber
import com.shishobooks.shisho.ui.Theme
import com.shishobooks.shisho.ui.Type
import com.shishobooks.shisho.ui.medium
import com.shishobooks.shisho.ui.semibold
import com.shishobooks.shisho.ui.tabular
import com.shishobooks.shisho.ui.text
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/** The sheet showing over the reader, at most one at a time. */
private enum class ReaderSheet { Contents, Settings, Search }

/**
 * The reader for a Reflowable File: the book's own page, with controls over
 * it that a tap in the middle shows and hides. The page stays the book's;
 * the controls take the app's look whatever the reader's theme (variant E).
 */
@Composable
fun ReaderScreen(model: ReaderModel, close: () -> Unit) {
    var sheet by remember { mutableStateOf<ReaderSheet?>(null) }
    val theme = model.settings.theme
    val pageForeground = Color(theme.foregroundArgb())
    val searchState by model.search.state.collectAsState()
    // A chosen search result's bar, while the results are away.
    val showingSearchBar = searchState.current != null && sheet != ReaderSheet.Search
    var pagerBounds by remember { mutableStateOf(Rect.Zero) }
    val reading = model.phase == ReaderModel.Phase.Reading
    // A sheet, note, or picture over the page is all TalkBack reaches, as iOS marks them modal.
    val covered = sheet != null || model.note != null || model.image != null
    // Under the page, the readout and the search bar in its place sit this
    // far above three buttons, which are drawn right on the system bar's
    // edge, so they don't look stuck to them; the page leaves them the room.
    // The gesture handle leaves room of its own, as iOS's home indicator
    // does, and each dp higher there covers more of the page's last line.
    val overButtons = if (WindowInsets.tappableElement.getBottom(LocalDensity.current) > 0) 8.dp else 0.dp

    val dark = isSystemInDarkTheme()
    LaunchedEffect(dark) { model.appDarkChanged(dark) }
    ReaderWindow(reading)
    ReaderShortcuts(model, reading, searchState.active) { sheet = ReaderSheet.Search }

    Box(Modifier.fillMaxSize().background(Color(theme.backgroundArgb())).semantics { paneTitle = model.file.book.title }) {
        model.source?.let { source ->
            val activity = LocalContext.current
            // The page's text may have changed while TalkBack couldn't read
            // it, under the opening overlay or a sheet.
            val readable = reading && !covered
            LaunchedEffect(source, readable) { if (readable) source.refreshAccessibility() }
            // Try Again makes a new source, with new pages.
            key(source) {
                AndroidView(
                    factory = {
                        source.show(activity)
                        (source.pager.parent as? ViewGroup)?.removeView(source.pager)
                        source.pager
                    },
                    modifier = Modifier
                        .fillMaxSize()
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(top = 8.dp, bottom = 28.dp + overButtons)
                        .onGloballyPositioned { pagerBounds = it.boundsInRoot() }
                        .testTag("reader.page")
                        // Hidden pages are still read by TalkBack; under a
                        // sheet, a note, or a picture, the page's text isn't
                        // read out each time, and TalkBack stays in front.
                        .then(if (!reading || covered) Modifier.semantics { invisibleToUser() } else Modifier),
                )
            }
        }
        // Over the page, in its colors, while the book opens or if it can't.
        ReaderStatus(model.phase, model.downloadFraction, pageForeground, Color(theme.backgroundArgb()), model::reload)
        AnimatedVisibility(model.turnWaiting, Modifier.align(Alignment.Center), enter = fadeIn(tween(150)), exit = fadeOut(tween(150))) {
            val label = text(R.string.reader_loading_page)
            Box(
                Modifier
                    .background(Theme.background.copy(alpha = 0.85f), CircleShape)
                    .padding(14.dp)
                    .testTag("reader.turnLoading")
                    .clearAndSetSemantics { contentDescription = label },
            ) {
                CircularProgressIndicator(Modifier.size(22.dp), color = pageForeground, strokeWidth = 2.dp)
            }
        }
        // The bars' words grow with the system's text size up to a point, as
        // on iOS, so at the largest they don't cover the page.
        CappedTextSize {
        Column(Modifier.fillMaxSize().then(if (covered) Modifier.clearAndSetSemantics {} else Modifier)) {
            AnimatedVisibility(model.chromeVisible, enter = slideInVertically(tween(180)) { -it } + fadeIn(tween(180)), exit = slideOutVertically(tween(180)) { -it } + fadeOut(tween(180))) {
                ReaderTopBar(model, close, open = { sheet = it })
            }
            // Only once the book shows, so going there has a page to move.
            val offer = model.offer
            AnimatedVisibility(offer != null && reading, enter = fadeIn(tween(200)), exit = fadeOut(tween(200))) {
                if (offer != null) {
                    PlaceOfferBanner(
                        offer, model::acceptOffer, model::dismissOffer,
                        Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Horizontal + if (model.chromeVisible) WindowInsetsSides.Start else WindowInsetsSides.Top))
                            .padding(horizontal = 12.dp).padding(top = 8.dp),
                        reading = true,
                    )
                }
            }
            Spacer(Modifier.weight(1f))
            // Only once the page shows, so it never reads 0% while the book opens.
            if (reading) {
                AnimatedVisibility(showingSearchBar, enter = fadeIn(tween(180)), exit = fadeOut(tween(180))) {
                    // Over the bottom bar, or in the readout's place clear of
                    // the system's bar and gesture handle, as iOS's safe area keeps it.
                    val clear = if (model.chromeVisible) {
                        Modifier.padding(bottom = 8.dp)
                    } else {
                        Modifier.windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                            .padding(bottom = overButtons)
                    }
                    ReaderSearchBar(model.search, searchState, clear) { sheet = ReaderSheet.Search }
                }
                AnimatedVisibility(model.chromeVisible, enter = slideInVertically(tween(180)) { it } + fadeIn(tween(180)), exit = slideOutVertically(tween(180)) { it } + fadeOut(tween(180))) {
                    ReaderBottomBar(model)
                }
                if (!model.chromeVisible && !showingSearchBar) ReaderReadout(model, pageForeground, overButtons)
            }
        }
        }
        model.pull?.let { pull -> ReaderPullHint(pull, pageForeground) }
        model.image?.let { image -> ImageViewer(image) { model.image = null } }
        model.note?.let { note -> NoteOverlay(note, theme, pagerBounds, model::goToNote, model::closeNote) }
    }

    when (sheet) {
        ReaderSheet.Contents -> ContentsSheet(model.contents, model.currentEntry?.id, close = { sheet = null }) { entry ->
            sheet = null
            model.go(entry)
        }
        ReaderSheet.Settings -> ReaderSettingsSheet(model) { sheet = null }
        ReaderSheet.Search -> ReaderSearchSheet(
            model.search,
            choose = { index ->
                // Leaving the sheet for a result hides the controls, as a contents jump does.
                sheet = null
                model.hideChromeToRead()
                model.search.goToResult(index)
            },
            step = { forward ->
                sheet = null
                model.hideChromeToRead()
                if (forward) model.search.next() else model.search.previous()
            },
            done = { sheet = null },
        )
        null -> Unit
    }
}

/**
 * While reading, the status bar is hidden, as the page may be in a theme
 * the app's bars don't show on, and the screen stays on past its timeout.
 * The bars come back with a swipe from the edge.
 */
@Composable
internal fun ReaderWindow(reading: Boolean) {
    val view = LocalView.current
    val activity = LocalActivity.current
    DisposableEffect(view) {
        view.keepScreenOn = true
        onDispose { view.keepScreenOn = false }
    }
    DisposableEffect(activity, reading) {
        val window = activity?.window
        val controller = window?.let { WindowCompat.getInsetsController(it, view) }
        if (controller != null) {
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            if (reading) controller.hide(WindowInsetsCompat.Type.statusBars()) else controller.show(WindowInsetsCompat.Type.statusBars())
        }
        onDispose { controller?.show(WindowInsetsCompat.Type.statusBars()) }
    }
}

/**
 * Search from a hardware keyboard, as in the web reader: Ctrl+F opens it,
 * Ctrl+G and Shift+Ctrl+G step through the results from anywhere in the
 * reader, and Escape closes it.
 */
@Composable
private fun ReaderShortcuts(model: ReaderModel, reading: Boolean, searchActive: Boolean, openSearch: () -> Unit) {
    val latestReading by rememberUpdatedState(reading)
    val latestActive by rememberUpdatedState(searchActive)
    val latestOpen by rememberUpdatedState(openSearch)
    DisposableEffect(model) {
        model.onKey = { event ->
            when (val shortcut = ReaderShortcut.of(event)) {
                null -> false
                ReaderShortcut.Search -> latestReading.also { if (it) latestOpen() }
                else -> latestActive.also {
                    if (it) {
                        when (shortcut) {
                            ReaderShortcut.NextResult -> model.search.next()
                            ReaderShortcut.PreviousResult -> model.search.previous()
                            else -> model.search.close()
                        }
                    }
                }
            }
        }
        onDispose { model.onKey = null }
    }
}

// The bars

/**
 * The bar over the page, in the app's look whatever the page's: Book on
 * the left, the chapter and book in the middle, and search, contents, and
 * settings on the right. Solid, so nothing moves under it.
 */
@Composable
private fun ReaderTopBar(model: ReaderModel, close: () -> Unit, open: (ReaderSheet) -> Unit) {
    val reading = model.phase == ReaderModel.Phase.Reading
    ReaderTopBarFrame(model.chapterTitle, model.file.book.title, close, TOP_BAR_SIDE) {
        Control("reader.search", text(R.string.reader_search), { open(ReaderSheet.Search) }, Modifier.size(44.dp), enabled = reading) {
            FixedIcon(Lucide.Search, 20.dp, tint = Theme.foreground)
        }
        // A book with no table of contents has no Contents to show.
        if (model.contents.isNotEmpty()) {
            Control("reader.contents", text(R.string.reader_contents), { open(ReaderSheet.Contents) }, Modifier.size(44.dp), enabled = reading) {
                FixedIcon(Lucide.List, 20.dp, tint = Theme.foreground)
            }
        }
        Control("reader.settings", text(R.string.reader_settings), { open(ReaderSheet.Settings) }, Modifier.size(44.dp), enabled = reading) {
            FixedIcon(Lucide.Settings, 20.dp, tint = Theme.foreground)
        }
    }
}

/**
 * The bar over the page every reader shares: Book on the left, the chapter
 * and book in the middle, centered while it fits (ReaderTitleLayout), and
 * the reader's own buttons on the right. sideRoom is the wider side's,
 * which doesn't grow with the text size.
 */
@Composable
internal fun ReaderTopBarFrame(chapter: String?, book: String, close: () -> Unit, sideRoom: Dp, buttons: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().background(Theme.background)) {
        Layout(
            {
                ReaderCloseButton(close)
                ReaderTitle(chapter, book)
                Row(verticalAlignment = Alignment.CenterVertically) { buttons() }
            },
            Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Top + WindowInsetsSides.Horizontal))
                .padding(horizontal = 6.dp, vertical = 2.dp)
                .heightIn(min = 48.dp),
        ) { (closeButton, title, buttons), constraints ->
            val loose = constraints.copy(minWidth = 0, minHeight = 0)
            val closePlaced = closeButton.measure(loose)
            val buttonsPlaced = buttons.measure(loose)
            val bar = constraints.maxWidth
            val place = ReaderTitleLayout.of(
                bar, title.maxIntrinsicWidth(constraints.maxHeight), closePlaced.width, buttonsPlaced.width, sideRoom.roundToPx(), 4.dp.roundToPx(),
            )
            val titlePlaced = title.measure(loose.copy(minWidth = place.width, maxWidth = place.width))
            val height = maxOf(constraints.minHeight, closePlaced.height, titlePlaced.height, buttonsPlaced.height)
            layout(bar, height) {
                closePlaced.placeRelative(0, (height - closePlaced.height) / 2)
                titlePlaced.placeRelative(place.x, (height - titlePlaced.height) / 2)
                buttonsPlaced.placeRelative(bar - buttonsPlaced.width, (height - buttonsPlaced.height) / 2)
            }
        }
        Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.border))
    }
}

/**
 * The room each side of the title keeps for the buttons, so the title stays
 * centered on the bar (ReaderTitleLayout): the three on the right, which
 * don't grow with the text size, and are wider than Book on the left.
 */
private val TOP_BAR_SIDE = 44.dp * 3

/** Back to the Book's page. */
@Composable
internal fun ReaderCloseButton(close: () -> Unit) {
    val book = text(R.string.reader_book)
    val hint = text(R.string.reader_closes_the_book)
    Row(
        Modifier
            .testTag("reader.close")
            .clearAndSetSemantics {
                contentDescription = book
                role = Role.Button
                onClick(hint) { close(); true }
            }
            .clickable(onClick = close)
            .heightIn(min = 44.dp)
            .padding(start = 2.dp, end = 6.dp),
        Arrangement.spacedBy(2.dp), Alignment.CenterVertically,
    ) {
        FixedIcon(Lucide.ChevronLeft, 24.dp, tint = Theme.primary)
        Text(book, style = Type.subheadline.medium, color = Theme.primary)
    }
}

/** The chapter and the book over the page, or the book alone. */
@Composable
internal fun ReaderTitle(chapter: String?, book: String) {
    val spoken = listOfNotNull(chapter, book).joinToString(", ")
    Column(Modifier.testTag("reader.title").clearAndSetSemantics { contentDescription = spoken; heading() }, horizontalAlignment = Alignment.CenterHorizontally) {
        Text(chapter ?: book, style = Type.subheadline.semibold, color = Theme.foreground, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (chapter != null) Text(book, style = Type.caption2, color = Theme.mutedForeground, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/**
 * The bar under the page: back and forward through jumps either side of the
 * scrubber, then the chapter, pages left, and how far through. Short, as a
 * phone held sideways, it's one row, the chapter left to the title.
 */
@Composable
private fun ReaderBottomBar(model: ReaderModel) {
    var scrubbing by remember { mutableStateOf<Double?>(null) }
    val shown = scrubbing ?: model.fraction
    val percent = Format.percent(shown)
    val pagesLeft = if (scrubbing == null) model.pagesLeftLabel(model.progress.inBook) else null
    val place = model.placeLabel(model.chapterTitle, percent, pagesLeft)
    val scrubValue = listOfNotNull(model.chapterTitle(shown), percent).joinToString(", ")
    // Short, as a phone held sideways: one row, so the bar covers less of the page.
    val compact = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() } < 480.dp
    Box(Modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxWidth().background(Theme.background)) {
            Box(Modifier.fillMaxWidth().height(1.dp).background(Theme.border))
            val content = Modifier
                .fillMaxWidth()
                .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
                .padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 6.dp)
            val scrubberRow: @Composable (Modifier) -> Unit = { modifier ->
                Row(modifier, Arrangement.spacedBy(2.dp), Alignment.CenterVertically) {
                    HistoryButton(Lucide.Undo2, text(R.string.reader_back_location), model.history.canGoBack, "reader.back", model::goBack)
                    Scrubber(
                        shown, 1.0, text(R.string.reader_place_in_book), scrubValue, onDrag = { scrubbing = it },
                        onCommit = { value ->
                            scrubbing = null
                            model.goToFraction(value)
                        },
                        modifier = Modifier.weight(1f), tag = "reader.scrubber", step = 0.01,
                        onAdjust = { model.goToFraction(it, adjusting = true) }, marks = model.marks,
                    )
                    HistoryButton(Lucide.Redo2, text(R.string.reader_forward_location), model.history.canGoForward, "reader.forward", model::goForward)
                }
            }
            if (compact) {
                Row(content, Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    scrubberRow(Modifier.weight(1f))
                    PlaceRow(model, showingChapter = false, scrubbing, pagesLeft, percent, place)
                }
            } else {
                Column(content, Arrangement.spacedBy(4.dp)) {
                    scrubberRow(Modifier.fillMaxWidth())
                    PlaceRow(model, showingChapter = true, scrubbing, pagesLeft, percent, place)
                }
            }
        }
        // Where a drag would go, above the bar where a finger doesn't cover it.
        scrubbing?.let { at ->
            ScrubLabel(model.chapterTitle(at), percent, Modifier.align(Alignment.TopCenter).offset(y = (-52).dp))
        }
    }
}

/** The chapter, pages left, and how far through, under the scrubber. */
@Composable
private fun PlaceRow(model: ReaderModel, showingChapter: Boolean, scrubbing: Double?, pagesLeft: String?, percent: String, place: String) {
    val style = Type.caption.tabular
    Row(if (showingChapter) Modifier.fillMaxWidth() else Modifier, Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
        if (showingChapter) {
            Text(
                (scrubbing?.let(model::chapterTitle) ?: model.chapterTitle).orEmpty(), Modifier.weight(1f).clearAndSetSemantics {},
                Theme.mutedForeground, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
        }
        // Kept while the scrubber's dragged, hidden, in the one-row bar, so the scrubber beside it doesn't change width under the drag.
        val left = if (showingChapter) pagesLeft else model.pagesLeftLabel(model.progress.inBook)
        if (left != null) {
            val hidden = !showingChapter && scrubbing != null
            // A tap counts the other, where both are known.
            val countsBoth = model.countsBoth
            val hint = text(if (model.progress.inBook) R.string.reader_counts_chapter else R.string.reader_counts_book)
            Text(
                left,
                Modifier
                    .testTag("reader.pagesLeft")
                    .alpha(if (hidden) 0f else 1f)
                    .clearAndSetSemantics {
                        if (!hidden) {
                            contentDescription = left
                            if (countsBoth) {
                                role = Role.Button
                                onClick(hint) { model.togglePagesLeftInBook(); true }
                            }
                        }
                    }
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() }, indication = null, enabled = countsBoth,
                        onClick = model::togglePagesLeftInBook,
                    )
                    .heightIn(min = 32.dp)
                    .wrapContentHeight(Alignment.CenterVertically),
                Theme.mutedForeground, style = style, maxLines = 1,
            )
            Text("·", Modifier.alpha(if (hidden) 0f else 1f).clearAndSetSemantics {}, Theme.mutedForeground, style = style)
        }
        Text(percent, Modifier.testTag("reader.progress").clearAndSetSemantics { contentDescription = place }, Theme.mutedForeground, style = style)
    }
}

/**
 * Back or forward through jumps, either side of the scrubber, as the web
 * reader has them: always there, and disabled when there's nowhere to go.
 */
@Composable
internal fun HistoryButton(icon: Lucide, label: String, enabled: Boolean, tag: String, action: () -> Unit) {
    Control(tag, label, action, Modifier.size(width = 44.dp, height = 44.dp), enabled = enabled, shape = RoundedCornerShape(8.dp)) {
        FixedIcon(icon, 18.dp, tint = Theme.foreground.copy(alpha = 0.85f))
    }
}

/** The chapter and place a scrubber drag would go to, in a pill over the bar, in the brand color so it catches the eye. */
@Composable
private fun ScrubLabel(chapter: String?, percent: String, modifier: Modifier) {
    Row(
        modifier
            .padding(horizontal = 24.dp)
            .shadow(10.dp, CircleShape, ambientColor = Theme.primary, spotColor = Theme.primary)
            .background(Theme.primary, CircleShape)
            .padding(horizontal = 14.dp, vertical = 8.dp)
            .clearAndSetSemantics {},
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        chapter?.let { Text(it, Modifier.weight(1f, fill = false), Theme.primaryForeground, style = Type.footnote.semibold, maxLines = 1, overflow = TextOverflow.Ellipsis) }
        Text(percent, Modifier.alpha(if (chapter == null) 1f else 0.8f), Theme.primaryForeground, style = Type.footnote.tabular)
    }
}

/** Where the reader is, small under the page while the controls are hidden. */
@Composable
private fun ReaderReadout(model: ReaderModel, foreground: Color, overButtons: Dp) {
    val percent = Format.percent(model.fraction)
    val pagesLeft = model.pagesLeftLabel(model.progress.inBook)
    Readout(
        title = model.readoutTitle, pagesLeft = pagesLeft, percent = percent,
        place = model.placeLabel(model.readoutTitle, percent, pagesLeft),
        progress = model.progress, countsBoth = model.countsBoth, foreground = foreground,
        minHeight = 28.dp, overButtons = overButtons, step = model::stepProgress,
    )
}

/**
 * Both readers' readout: title, the chapter or the book where there's none,
 * which gives way first so the counts always show, pages left, and how far
 * through. title is null while the chapter isn't known yet. A tap changes
 * the progress it shows. place is what TalkBack says while progress shows,
 * and countsBoth that pages left are known for the chapter and the book, so
 * a tap can count either.
 */
@Composable
internal fun Readout(
    title: String?,
    pagesLeft: String?,
    percent: String,
    place: String,
    progress: ReaderProgress,
    countsBoth: Boolean,
    foreground: Color,
    minHeight: Dp,
    overButtons: Dp,
    step: () -> Unit,
) {
    val spoken = if (progress.hidden) title ?: text(R.string.reader_progress_hidden) else place
    val hint = text(
        when {
            progress.hidden -> R.string.reader_shows_progress
            progress.tapped(countsBoth).hidden -> R.string.reader_hides_progress
            else -> R.string.reader_counts_book
        },
    )
    val style = Type.caption2.medium.tabular
    // The room by the gesture handle, which takes the tap too, unlike the
    // three buttons' bar.
    val byHandle = with(LocalDensity.current) {
        (WindowInsets.safeDrawing.getBottom(this) - WindowInsets.tappableElement.getBottom(this)).coerceAtLeast(0).toDp()
    }
    // Over the page's margin, as far as iOS's reaches, and further where
    // there's less room below, so what takes the tap is 44 dp tall. Compose's
    // own larger touch target loses to the page under it.
    val overPage = maxOf(11.dp, 44.dp - minHeight - overButtons - byHandle)
    Row(
        Modifier
            .fillMaxWidth()
            .windowInsetsPadding(WindowInsets.tappableElement.only(WindowInsetsSides.Bottom))
            .testTag("reader.progress")
            .clearAndSetSemantics {
                contentDescription = spoken
                role = Role.Button
                onClick(hint) { step(); true }
            }
            .clickable(interactionSource = remember { MutableInteractionSource() }, indication = null, onClick = step)
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(top = overPage, bottom = overButtons)
            .heightIn(min = minHeight)
            .padding(horizontal = 24.dp),
        Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
    ) {
        val color = foreground.copy(alpha = 0.55f)
        title?.let {
            Text(it, Modifier.weight(1f, fill = false), color, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (!progress.hidden) {
            if (title != null) Text("·", color = color, style = style)
            pagesLeft?.let {
                Text(it, color = color, style = style, maxLines = 1)
                Text("·", color = color, style = style)
            }
            Text(percent, color = color, style = style)
        }
    }
}

// Opening

/**
 * The book opening, or why it couldn't, over the page in the page's own
 * colors rather than the app's notice, which is drawn for the app's
 * background.
 */
@Composable
internal fun ReaderStatus(phase: ReaderModel.Phase, fraction: Double?, foreground: Color, background: Color, retry: () -> Unit) {
    when (phase) {
        ReaderModel.Phase.Loading -> {
            val label = text(if (fraction == null) R.string.reader_opening else R.string.reader_downloading_book)
            val value = fraction?.let(Format::percent).orEmpty()
            Box(Modifier.fillMaxSize().background(background).pointerInput(Unit) {}, Alignment.Center) {
                Column(
                    Modifier.testTag("reader.loading").clearAndSetSemantics {
                        contentDescription = label
                        stateDescription = value
                        liveRegion = LiveRegionMode.Polite
                    },
                    Arrangement.spacedBy(16.dp), Alignment.CenterHorizontally,
                ) {
                    CircularProgressIndicator(Modifier.size(36.dp), color = foreground, strokeWidth = 3.dp)
                    AnimatedVisibility(fraction != null, enter = fadeIn(tween(200)), exit = fadeOut(tween(200))) {
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Text(text(R.string.reader_downloading), color = foreground, style = Type.subheadline.medium)
                            LinearProgressIndicator(
                                { (fraction ?: 0.0).toFloat() }, Modifier.widthIn(max = 180.dp).fillMaxWidth(),
                                color = foreground, trackColor = foreground.copy(alpha = 0.2f), drawStopIndicator = {},
                            )
                            Text(value, Modifier.alpha(0.7f), foreground, style = Type.footnote.tabular)
                        }
                    }
                }
            }
        }
        is ReaderModel.Phase.Failed -> Box(Modifier.fillMaxSize().background(background).pointerInput(Unit) {}, Alignment.Center) {
            Column(Modifier.testTag("reader.error").padding(32.dp), Arrangement.spacedBy(14.dp), Alignment.CenterHorizontally) {
                FixedIcon(Lucide.TriangleAlert, 30.dp, tint = foreground)
                Text(phase.message, color = foreground, style = Type.body, textAlign = TextAlign.Center)
                OutlineButton(text(R.string.reader_try_again), Lucide.RotateCcw, retry, Modifier.widthIn(max = 200.dp).testTag("reader.retry"))
            }
        }
        ReaderModel.Phase.Reading -> Unit
    }
}

// Scrolled pulls

/** Scrolled, the hint for a pull past a section's end or start: it fades in as the pull goes on, and says letting go brings the chapter in once it would. */
@Composable
private fun ReaderPullHint(pull: ReaderPull, foreground: Color) {
    val armed = pull.progress >= 1
    val forward = pull.direction == TurnDirection.Forward
    val words = when {
        armed && pull.chapter != null -> text(R.string.reader_release_for, pull.chapter)
        armed -> text(if (forward) R.string.reader_release_next else R.string.reader_release_previous)
        else -> text(if (forward) R.string.reader_pull_next else R.string.reader_pull_previous)
    }
    val turn by animateFloatAsState(if (armed) 180f else 0f, tween(200), label = "pull")
    Box(Modifier.fillMaxSize().padding(vertical = 56.dp).clearAndSetSemantics {}, if (forward) Alignment.BottomCenter else Alignment.TopCenter) {
        Row(
            Modifier
                .padding(horizontal = 24.dp)
                .graphicsLayer {
                    alpha = minOf(1.0, pull.progress * 1.4).toFloat()
                    val scale = (0.92 + 0.08 * minOf(1.0, pull.progress)).toFloat()
                    scaleX = scale
                    scaleY = scale
                }
                .background(foreground.copy(alpha = 0.08f), CircleShape)
                .padding(horizontal = 14.dp, vertical = 8.dp),
            Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
        ) {
            FixedIcon(if (forward) Lucide.ArrowUp else Lucide.ArrowDown, 15.dp, Modifier.rotate(turn), foreground.copy(alpha = 0.75f))
            Text(words, color = foreground.copy(alpha = 0.75f), style = Type.footnote.medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

// An image on its own

/**
 * An image from the book on its own, over everything, to pinch or
 * double-tap into, then drag and flick around as UIScrollView does
 * (ImageZoom); a drag up or down while it fits closes it (ImageDismiss), as
 * does Back.
 */
@Composable
private fun ImageViewer(image: OpenImage, close: () -> Unit) {
    var scale by remember(image) { mutableStateOf(1f) }
    var offset by remember(image) { mutableStateOf(Offset.Zero) }
    var dismissing by remember(image) { mutableStateOf(0f) }
    var size by remember { mutableStateOf(IntSize.Zero) }
    // Whether the drag under way, while it fits, is one up or down to close
    // it; null until it has moved.
    var closingDrag by remember(image) { mutableStateOf<Boolean?>(null) }
    var leaving by remember(image) { mutableStateOf(false) }
    // The picture going back into place after a drag, which another stops.
    var settling by remember(image) { mutableStateOf<Job?>(null) }
    // A double tap's zoom under way, which a pinch or another double tap stops.
    var zooming by remember(image) { mutableStateOf<Job?>(null) }
    // Whether the fingers down now have pinched, so letting go doesn't fling the picture.
    var pinched by remember(image) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val density = LocalDensity.current
    val view = { ImageZoom.Size(size.width.toFloat(), size.height.toFloat()) }
    val picture = ImageZoom.Size(image.bitmap.width.toFloat(), image.bitmap.height.toFloat())
    val fitted = { ImageZoom.fitted(view(), picture) }
    val most = { ImageZoom.most(view(), picture) }
    // Zoomed in and let go: on at the speed it was moving, slowing, and back
    // to an edge it went past, along each side on its own, as UIScrollView does.
    val glide = { velocity: Velocity ->
        settling?.cancel()
        val fit = fitted()
        val limitX = ImageZoom.limit(size.width.toFloat(), fit.width, scale)
        val limitY = ImageZoom.limit(size.height.toFloat(), fit.height, scale)
        settling = scope.launch {
            launch { glideSide(offset.x, velocity.x, limitX, size.width.toFloat()) { offset = Offset(it, offset.y) } }
            launch { glideSide(offset.y, velocity.y, limitY, size.height.toFloat()) { offset = Offset(offset.x, it) } }
        }
    }
    // Scale and place together, eased in and out as UIScrollView's animated zoom is.
    val zoomTo = { target: ImageZoom.Zoom ->
        zooming?.cancel()
        settling?.cancel()
        val from = ImageZoom.Zoom(scale, offset.x, offset.y)
        zooming = scope.launch {
            animate(0f, 1f, animationSpec = tween(ImageZoom.ANIMATION_MILLIS, easing = EaseInOut)) { fraction, _ ->
                // Within the edges at each step's own scale, so zooming out
                // from an edge never shows the black past it.
                val zoom = ImageZoom.within(ImageZoom.between(from, target, fraction), view(), fitted())
                scale = zoom.scale
                offset = Offset(zoom.x, zoom.y)
            }
        }
    }
    // Every finger lifted, at velocity, in px a second.
    val release = { velocity: Velocity ->
        val speed = velocity.y
        val drag = with(density) { offset.y.toDp().value }
        val closing = closingDrag == true
        closingDrag = null
        val flung = !pinched
        pinched = false
        if (scale > 1f && !leaving) {
            // A double tap's zoom moves it already.
            if (zooming?.isActive != true) glide(if (flung) velocity else Velocity.Zero)
        } else if (scale <= 1f && !leaving) {
            if (closing && ImageDismiss.closes(drag, with(density) { speed.toDp().value })) {
                // Off the screen the way it was going, then gone.
                leaving = true
                dismissing = 1f
                scope.launch {
                    val away = if (offset.y >= 0) size.height.toFloat() else -size.height.toFloat()
                    animate(offset.y, away, animationSpec = tween(ImageDismiss.LEAVE_MILLIS, easing = EaseIn)) { y, _ -> offset = Offset(0f, y) }
                    close()
                }
            } else if (offset != Offset.Zero) {
                dismissing = 0f
                settling = scope.launch {
                    animate(offset.y, 0f, animationSpec = spring(dampingRatio = 0.85f, stiffness = Spring.StiffnessMediumLow)) { y, _ ->
                        if (scale <= 1f) offset = Offset(0f, y)
                    }
                }
            }
        }
    }
    BackHandler(onBack = close)
    val label = text(R.string.reader_image)
    val zoomIn = text(R.string.reader_zoom_in)
    val zoomOut = text(R.string.reader_zoom_out)
    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black.copy(alpha = 1f - dismissing * 0.8f))
            .testTag("reader.image")
            .semantics { paneTitle = label }
            .onSizeChanged { size = it },
    ) {
        Image(
            image.bitmap.asImageBitmap(), label,
            Modifier
                .fillMaxSize()
                // Pinching and double-tapping, for TalkBack.
                .semantics {
                    customActions = listOf(
                        CustomAccessibilityAction(zoomIn) {
                            if (!leaving) zoomTo(ImageZoom.stepped(ImageZoom.Zoom(scale, offset.x, offset.y), 2f, view(), fitted(), most()))
                            true
                        },
                        CustomAccessibilityAction(zoomOut) {
                            if (!leaving) zoomTo(ImageZoom.stepped(ImageZoom.Zoom(scale, offset.x, offset.y), 0.5f, view(), fitted(), most()))
                            true
                        },
                    )
                }
                .pointerInput(image) {
                    detectTapGestures(onDoubleTap = { at ->
                        // In with the point tapped brought to the middle, or back out.
                        if (!leaving) zoomTo(ImageZoom.doubleTap(ImageZoom.Zoom(scale, offset.x, offset.y), at.x, at.y, view(), fitted()))
                    })
                }
                .pointerInput(image) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        if (leaving) return@detectTransformGestures
                        zooming?.cancel()
                        val next = (scale * zoom).coerceIn(1f, most())
                        if (next <= 1f && zoom == 1f) {
                            // Fitting, a drag up or down closes it; one
                            // that starts sideways does nothing.
                            val closing = closingDrag ?: ImageDismiss.isDismissing(pan.x, pan.y).also { closingDrag = it }
                            if (closing) {
                                settling?.cancel()
                                offset = Offset(0f, offset.y + pan.y)
                                dismissing = ImageDismiss.fade(with(density) { offset.y.toDp().value })
                            }
                        } else {
                            scale = next
                            val fit = fitted()
                            val limitX = ImageZoom.limit(size.width.toFloat(), fit.width, scale)
                            val limitY = ImageZoom.limit(size.height.toFloat(), fit.height, scale)
                            offset = if (zoom != 1f) {
                                // A pinch holds it within the picture's edges.
                                pinched = true
                                Offset((offset.x + pan.x).coerceIn(-limitX, limitX), (offset.y + pan.y).coerceIn(-limitY, limitY))
                            } else {
                                // A drag goes past them on a rubber band, showing the black around it.
                                Offset(ImageZoom.pan(offset.x, pan.x, limitX, size.width.toFloat()), ImageZoom.pan(offset.y, pan.y, limitY, size.height.toFloat()))
                            }
                        }
                    }
                }
                // A touch stops a glide where it is, as UIScrollView's does.
                .pointerInput(image) { awaitEveryFingerLifted({ if (scale > 1f) settling?.cancel() }, release) }
                .graphicsLayer {
                    scaleX = scale
                    scaleY = scale
                    translationX = offset.x
                    translationY = offset.y
                },
        )
        Control(
            "reader.image.close", text(R.string.reader_close), close,
            Modifier.align(Alignment.TopEnd).windowInsetsPadding(WindowInsets.safeDrawing).padding(end = 12.dp).size(44.dp),
        ) {
            Box(Modifier.size(36.dp).background(Color.White.copy(alpha = 0.18f), CircleShape), Alignment.Center) {
                FixedIcon(Lucide.X, 20.dp, tint = Color.White)
            }
        }
    }
}

/** Text over the reader at most as large as iOS's xxxLarge, about 1.35 times the default, as its bars are there. */
@Composable
internal fun CappedTextSize(content: @Composable () -> Unit) {
    val density = LocalDensity.current
    CompositionLocalProvider(LocalDensity provides Density(density.density, minOf(density.fontScale, 1.35f)), content = content)
}

/**
 * Runs onDown as the first finger touches, and onEnd each time every finger
 * has lifted, with how fast the last one was moving, in px a second.
 */
private suspend fun PointerInputScope.awaitEveryFingerLifted(onDown: () -> Unit, onEnd: (Velocity) -> Unit) {
    val tracker = VelocityTracker()
    val fastest = viewConfiguration.maximumFlingVelocity
    var followed: PointerId? = null
    awaitPointerEventScope {
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Final)
            if (followed == null) {
                followed = event.changes.firstOrNull { it.changedToDownIgnoreConsumed() }?.id
                if (followed != null) onDown()
                tracker.resetTracking()
            }
            val change = event.changes.firstOrNull { it.id == followed }
            change?.let { tracker.addPosition(it.uptimeMillis, it.position) }
            if (event.changes.all { !it.pressed }) {
                followed = null
                onEnd(tracker.calculateVelocity(Velocity(fastest, fastest)))
                tracker.resetTracking()
            } else if (change != null && !change.pressed) {
                // Lifted with another finger still down, which moves it from here.
                followed = event.changes.first { it.pressed }.id
                tracker.resetTracking()
            }
        }
    }
}

/**
 * Along one side of a zoomed picture let go at offset, moving at speed:
 * gliding on, slowing as UIScrollView does, and carried a little past an
 * edge it reaches, then back to it on a spring, as from a drag let go past
 * it. Along a side the picture fits, it stays.
 */
private suspend fun glideSide(offset: Float, speed: Float, limit: Float, view: Float, set: (Float) -> Unit) {
    if (limit <= 0f) return
    var at = offset
    var left = speed
    if (at in -limit..limit) {
        if (left == 0f) return
        var reached = false
        AnimationState(at, left).animateDecay(ZoomGlide) {
            at = value
            set(value)
            if (value !in -limit..limit) {
                reached = true
                left = velocity
                cancelAnimation()
            }
        }
        if (!reached) return
    }
    val edge = at.coerceIn(-limit, limit)
    animate(at, edge, ImageZoom.bounceSpeed(left, view), spring(dampingRatio = 1f, stiffness = ImageZoom.BOUNCE_STIFFNESS)) { value, _ -> set(value) }
}

/** ImageZoom's glide, UIScrollView's, for Compose's animations. */
private val ZoomGlide = object : FloatDecayAnimationSpec {
    override val absVelocityThreshold = ImageZoom.GLIDE_STOP

    private fun seconds(nanos: Long) = nanos / 1_000_000_000f

    override fun getValueFromNanos(playTimeNanos: Long, initialValue: Float, initialVelocity: Float) =
        initialValue + ImageZoom.glide(initialVelocity, seconds(playTimeNanos))

    override fun getVelocityFromNanos(playTimeNanos: Long, initialValue: Float, initialVelocity: Float) =
        ImageZoom.glideSpeed(initialVelocity, seconds(playTimeNanos))

    override fun getDurationNanos(initialValue: Float, initialVelocity: Float) = (ImageZoom.glideSeconds(initialVelocity) * 1_000_000_000.0).toLong()

    override fun getTargetValue(initialValue: Float, initialVelocity: Float) =
        initialValue + ImageZoom.glide(initialVelocity, ImageZoom.glideSeconds(initialVelocity))
}.generateDecayAnimationSpec<Float>()

// Footnotes

/**
 * A footnote's card beside its reference, over everything dimmed a little,
 * with an arrow to the reference. A tap outside closes it, as does Back.
 */
@Composable
private fun NoteOverlay(note: OpenNote, theme: ReaderSettings.Theme, page: Rect, goToNote: () -> Unit, close: () -> Unit) {
    BackHandler(onBack = close)
    val density = LocalDensity.current
    var cardSize by remember(note.id) { mutableStateOf(IntSize.Zero) }
    val light = theme == ReaderSettings.Theme.Light || theme == ReaderSettings.Theme.Sepia
    val pageWidth = with(density) { page.width.toDp() }
    val pageHeight = with(density) { page.height.toDp() }
    val width = minOf(pageWidth - (NotePlacement.MARGIN * 2).dp, 380.dp)
    val reference = with(density) {
        NotePlacement.Box(note.rect.left.toDp().value, note.rect.top.toDp().value, note.rect.width().toDp().value, note.rect.height().toDp().value)
    }
    val cardWidth = with(density) { cardSize.width.toDp() }
    val cardHeight = with(density) { cardSize.height.toDp() }
    val placement = NotePlacement.of(reference, cardWidth.value, cardHeight.value, pageWidth.value, pageHeight.value)
    Box(Modifier.fillMaxSize()) {
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black.copy(alpha = if (light) 0.18f else 0.4f))
                .pointerInput(note.id) { detectTapGestures { close() } }
                .clearAndSetSemantics {},
        )
        val shape = NoteCardShape(placement.arrowX.dp, placement.above)
        Box(
            Modifier
                .offset {
                    IntOffset((page.left + placement.x.dp.toPx()).roundToInt(), (page.top + placement.y.dp.toPx()).roundToInt())
                }
                .width(width)
                .onSizeChanged { cardSize = it }
                .alpha(if (cardSize == IntSize.Zero) 0f else 1f)
                .shadow(18.dp, shape, clip = false)
                .background(Color(theme.backgroundArgb()), shape)
                .semantics {
                    dismiss { close(); true }
                },
        ) {
            NoteCard(note, theme, minOf(360.dp, pageHeight * 0.45f), goToNote)
        }
    }
}

/** The card with its arrow, on the edge toward the reference: one shape, so the two join with no seam. */
private class NoteCardShape(private val arrowX: Dp, private val above: Boolean) : Shape {
    override fun createOutline(size: Size, layoutDirection: LayoutDirection, density: Density): Outline {
        with(density) {
            val radius = NotePlacement.RADIUS.dp.toPx()
            val half = (NotePlacement.ARROW_WIDTH / 2).dp.toPx()
            val height = NotePlacement.ARROW_HEIGHT.dp.toPx()
            val card = Path().apply { addRoundRect(RoundRect(0f, 0f, size.width, size.height, CornerRadius(radius))) }
            val edge = if (above) size.height else 0f
            val tip = if (above) edge + height else edge - height
            val base = if (above) edge - 2f else edge + 2f
            val x = arrowX.toPx()
            val arrow = Path().apply {
                moveTo(x - half, base)
                lineTo(x, tip)
                lineTo(x + half, base)
                close()
            }
            return Outline.Generic(Path.combine(PathOperation.Union, card, arrow))
        }
    }
}

/** A footnote's text in the page's colors and the book's font, with a way to the full note. */
@Composable
private fun NoteCard(note: OpenNote, theme: ReaderSettings.Theme, maxTextHeight: Dp, goToNote: () -> Unit) {
    val foreground = Color(theme.foregroundArgb())
    val density = LocalDensity.current
    // The note is the book's text, not the app's: its size is the reader's CSS pixels, whatever the system's text size.
    val size = with(density) { note.size.toFloat().dp.toSp() }
    val lineHeight = note.lineHeight?.let { with(density) { (note.size * it).toFloat().dp.toSp() } } ?: TextUnit.Unspecified
    val style = TextStyle(fontFamily = note.font, fontSize = size, lineHeight = lineHeight, color = foreground)
    val pane = text(R.string.reader_note)
    Column(Modifier.testTag("reader.note").semantics { paneTitle = pane }.padding(start = 16.dp, end = 16.dp, top = 14.dp, bottom = 12.dp), Arrangement.spacedBy(6.dp)) {
        Column(
            Modifier.heightIn(max = maxTextHeight).verticalScroll(rememberScrollState()).testTag("reader.note.text"),
            Arrangement.spacedBy(8.dp),
        ) {
            note.paragraphs.forEach { Text(it, style = style) }
        }
        val go = text(R.string.reader_go_to_note)
        Row(
            Modifier
                .testTag("reader.note.go")
                .clearAndSetSemantics {
                    contentDescription = go
                    role = Role.Button
                    onClick { goToNote(); true }
                }
                .clickable(onClick = goToNote)
                .heightIn(min = 44.dp),
            Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
        ) {
            val link = Color(theme.colors.noteLink.toColorInt())
            Icon(Lucide.ArrowDownRight, 16.dp, tint = link)
            Text(go, color = link, style = Type.subheadline.semibold)
        }
    }
}
