package com.shishobooks.shisho.reader

import android.graphics.Bitmap
import android.view.ViewGroup
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.tappableElement
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.invisibleToUser
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.paneTitle
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.PageFlow
import com.shishobooks.shisho.core.PageImageCache
import com.shishobooks.shisho.ui.Control
import com.shishobooks.shisho.ui.FixedIcon
import com.shishobooks.shisho.ui.Lucide
import com.shishobooks.shisho.ui.PlaceOfferBanner
import com.shishobooks.shisho.ui.Scrubber
import com.shishobooks.shisho.ui.SettingToggle
import com.shishobooks.shisho.ui.Theme
import com.shishobooks.shisho.ui.Type
import com.shishobooks.shisho.ui.medium
import com.shishobooks.shisho.ui.scrollsInPlace
import com.shishobooks.shisho.ui.semibold
import com.shishobooks.shisho.ui.sheetBelow
import com.shishobooks.shisho.ui.tabular
import com.shishobooks.shisho.ui.text
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

private enum class PageReaderSheet { Contents, Settings }

/** The pages show on black, as the web's page reader shows them, with white over them while the File opens. */
private val PageForeground = Color.White

/**
 * The reader for a Page-based File, a CBZ or a PDF: its pages on black, as
 * the web's page reader shows them, with the reader's bars over them that a
 * tap in the middle shows and hides. The bars and sheets are the ebook
 * reader's (ADR 0026).
 */
@Composable
fun PageReaderScreen(model: PageReaderModel, close: () -> Unit) {
    var sheet by remember { mutableStateOf<PageReaderSheet?>(null) }
    val reading = model.phase == ReaderModel.Phase.Reading
    val covered = sheet != null
    // As in the ebook reader: the readout sits clear of three buttons drawn on the system bar's edge.
    val overButtons = if (WindowInsets.tappableElement.getBottom(LocalDensity.current) > 0) 8.dp else 0.dp

    ReaderWindow(reading)

    Box(Modifier.fillMaxSize().background(Color.Black).semantics { paneTitle = model.file.book.title }) {
        model.source?.let { source ->
            // Try Again makes a new source, with new pages.
            key(source) {
                AndroidView(
                    factory = {
                        (source.pager.parent as? ViewGroup)?.removeView(source.pager)
                        source.pager
                    },
                    modifier = Modifier
                        .fillMaxSize()
                        .windowInsetsPadding(WindowInsets.safeDrawing)
                        .padding(bottom = 24.dp + overButtons)
                        .testTag("reader.page")
                        .then(if (!reading || covered) Modifier.semantics { invisibleToUser() } else Modifier),
                )
            }
        }
        ReaderStatus(model.phase, model.downloadFraction, PageForeground, Color.Black, model::reload)
        AnimatedVisibility(model.turnWaiting, Modifier.align(Alignment.Center), enter = fadeIn(tween(150)), exit = fadeOut(tween(150))) {
            val label = text(R.string.reader_loading_page)
            Box(
                Modifier
                    .background(Theme.background.copy(alpha = 0.85f), CircleShape)
                    .padding(14.dp)
                    .testTag("reader.turnLoading")
                    .clearAndSetSemantics { contentDescription = label },
            ) {
                CircularProgressIndicator(Modifier.size(22.dp), color = Theme.foreground, strokeWidth = 2.dp)
            }
        }
        CappedTextSize {
            Column(Modifier.fillMaxSize().then(if (covered) Modifier.clearAndSetSemantics {} else Modifier)) {
                AnimatedVisibility(model.chromeVisible, enter = slideInVertically(tween(180)) { -it } + fadeIn(tween(180)), exit = slideOutVertically(tween(180)) { -it } + fadeOut(tween(180))) {
                    PageReaderTopBar(model, close) { sheet = it }
                }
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
                if (reading) {
                    AnimatedVisibility(model.chromeVisible, enter = slideInVertically(tween(180)) { it } + fadeIn(tween(180)), exit = slideOutVertically(tween(180)) { it } + fadeOut(tween(180))) {
                        PageReaderBottomBar(model)
                    }
                    if (!model.chromeVisible) PageReaderReadout(model, overButtons)
                }
            }
        }
    }

    when (sheet) {
        PageReaderSheet.Contents -> ContentsSheet(model.contents, model.currentEntry?.id, close = { sheet = null }) { entry ->
            sheet = null
            model.go(entry)
        }
        PageReaderSheet.Settings -> PageReaderSettingsSheet(model) { sheet = null }
        null -> Unit
    }
}

/** The room each side of the title keeps for the buttons: the two on the right. */
private val PAGE_TOP_BAR_SIDE = 44.dp * 2 + 8.dp

@Composable
private fun PageReaderTopBar(model: PageReaderModel, close: () -> Unit, open: (PageReaderSheet) -> Unit) {
    val reading = model.phase == ReaderModel.Phase.Reading
    ReaderTopBarFrame(model.chapterTitle, model.file.book.title, close, PAGE_TOP_BAR_SIDE) {
        // A PDF's outline and a comic's chapters are Shisho's chapters; a File with none has no Contents to show.
        if (model.contents.isNotEmpty()) {
            Control("reader.contents", text(R.string.reader_contents), { open(PageReaderSheet.Contents) }, Modifier.size(44.dp), enabled = reading) {
                FixedIcon(Lucide.List, 20.dp, tint = Theme.foreground)
            }
        }
        Control("reader.settings", text(R.string.reader_settings), { open(PageReaderSheet.Settings) }, Modifier.size(44.dp), enabled = reading) {
            FixedIcon(Lucide.Settings, 20.dp, tint = Theme.foreground)
        }
    }
}

/**
 * The bar under the pages: back and forward through jumps, the thumbnail
 * scrubber, and the page and how far through. The scrubber runs the way the
 * pages turn: right to left in a right-to-left File. Short, as a phone held
 * sideways, it's one row.
 */
@Composable
private fun PageReaderBottomBar(model: PageReaderModel) {
    // The page under the scrubber's handle while it's dragged.
    var scrubbing by remember { mutableStateOf<Int?>(null) }
    val lastPage = maxOf(0, model.pageCount - 1)
    val shown = scrubbing ?: model.page
    val scrubValue = listOfNotNull(model.chapterTitle(shown), model.pagesLabel(listOf(shown))).joinToString(", ")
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
                        shown.toDouble(), lastPage.toDouble(), text(R.string.reader_place_in_book), scrubValue,
                        onDrag = { value -> scrubbing = value?.let { it.roundToInt().coerceIn(0, lastPage) } },
                        onCommit = { value ->
                            scrubbing = null
                            model.goToPage(value.roundToInt().coerceIn(0, lastPage))
                        },
                        // Mirrored, touches and all, so it runs the way the pages turn.
                        modifier = Modifier.weight(1f).graphicsLayer { scaleX = if (model.rightToLeft) -1f else 1f },
                        tag = "reader.scrubber", step = 1.0,
                        onAdjust = { model.goToPage(it.roundToInt().coerceIn(0, lastPage), adjusting = true) },
                        marks = model.marks.map { it * lastPage },
                        // A File of one page has nowhere to go.
                        enabled = lastPage > 0,
                    )
                    HistoryButton(Lucide.Redo2, text(R.string.reader_forward_location), model.history.canGoForward, "reader.forward", model::goForward)
                }
            }
            if (compact) {
                Row(content, Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    scrubberRow(Modifier.weight(1f))
                    PagePlaceRow(model, showingChapter = false)
                }
            } else {
                Column(content, Arrangement.spacedBy(4.dp)) {
                    scrubberRow(Modifier.fillMaxWidth())
                    PagePlaceRow(model, showingChapter = true)
                }
            }
        }
        // The page a drag would go to, as a thumbnail above the bar where a finger doesn't cover it.
        val preview = model.source?.previewCache
        AnimatedVisibility(
            scrubbing != null && preview != null,
            Modifier
                .align(Alignment.TopCenter)
                // No height of its own: it stands on the bar's top edge, 12 dp above it.
                .layout { measurable, constraints ->
                    val placed = measurable.measure(constraints.copy(minHeight = 0, maxHeight = Constraints.Infinity))
                    layout(placed.width, 0) { placed.place(0, -placed.height - 12.dp.roundToPx()) }
                },
            enter = fadeIn(tween(120)), exit = fadeOut(tween(120)),
        ) {
            val page = scrubbing
            if (page != null && preview != null) PagePreview(preview, page, model.pagesLabel(listOf(page)), model.chapterTitle(page), model.pageCount)
        }
    }
}

/** The chapter, and the page and how far through, under the scrubber. */
@Composable
private fun PagePlaceRow(model: PageReaderModel, showingChapter: Boolean) {
    val style = Type.caption.tabular
    Row(if (showingChapter) Modifier.fillMaxWidth() else Modifier, Arrangement.spacedBy(6.dp), Alignment.CenterVertically) {
        if (showingChapter) {
            Text(model.chapterTitle.orEmpty(), Modifier.weight(1f).clearAndSetSemantics {}, Theme.mutedForeground, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        val place = model.placeLabel
        Text(
            "${model.pagesLabel()} · ${model.percentShown}",
            Modifier.testTag("reader.progress").clearAndSetSemantics { contentDescription = place },
            Theme.mutedForeground, style = style, maxLines = 1,
        )
    }
}

/**
 * A page's thumbnail with its number, over the bar while the scrubber is
 * dragged. A page decoded already shows the moment the drag reaches it,
 * and one that isn't decodes first in line; a page the drag passes on
 * cancels its own.
 */
@Composable
private fun PagePreview(cache: PageBitmaps, page: Int, label: String, chapter: String?, pageCount: Int) {
    var image by remember { mutableStateOf<Bitmap?>(null) }
    val pixels = with(LocalDensity.current) { PREVIEW_SIDE.roundToPx() }
    LaunchedEffect(page) {
        image = cache.cached(page, pixels) ?: cache.image(page, pixels, PageImageCache.Need.Now)
        // The pages either side, where the drag goes next, once it rests on this one.
        delay(150)
        for (offset in listOf(1, -1, 2, -2, 3, -3)) {
            if (page + offset in 0 until pageCount) cache.prefetch(page + offset, pixels, PageImageCache.Need.Later)
        }
    }
    Column(
        Modifier
            .padding(horizontal = 24.dp)
            .clearAndSetSemantics {},
        Arrangement.spacedBy(8.dp), Alignment.CenterHorizontally,
    ) {
        val shape = RoundedCornerShape(6.dp)
        Box(
            Modifier
                .shadow(10.dp, shape)
                .size(PREVIEW_SIDE * 0.7f, PREVIEW_SIDE)
                .clip(shape)
                .background(Color.Black)
                .border(2.dp, Theme.primary, shape),
            Alignment.Center,
        ) {
            image?.let { Image(it.asImageBitmap(), null, Modifier.fillMaxSize(), contentScale = ContentScale.Fit) }
        }
        Column(
            Modifier
                .shadow(10.dp, CircleShape, ambientColor = Theme.primary, spotColor = Theme.primary)
                .background(Theme.primary, CircleShape)
                .padding(horizontal = 14.dp, vertical = 6.dp),
            Arrangement.spacedBy(2.dp), Alignment.CenterHorizontally,
        ) {
            chapter?.let { Text(it, color = Theme.primaryForeground, style = Type.footnote.semibold, maxLines = 1, overflow = TextOverflow.Ellipsis) }
            Text(label, color = Theme.primaryForeground, style = Type.footnote.tabular)
        }
    }
}

private val PREVIEW_SIDE = 150.dp

/**
 * Where the reader is, small under the page while the controls are
 * hidden: the chapter, which gives way first so the counts always show,
 * the pages left, and how far through. A tap counts the book's pages
 * rather than the chapter's.
 */
@Composable
private fun PageReaderReadout(model: PageReaderModel, overButtons: Dp) {
    val pagesLeft = model.pagesLeftLabel(model.pagesLeftInBook)
    // The page as well, which the readout leaves to the bar.
    val place = listOfNotNull(model.placeLabel, pagesLeft).joinToString(" · ")
    val hint = text(if (model.pagesLeftInBook) R.string.reader_counts_chapter else R.string.reader_counts_book)
    val style = Type.caption2.medium.tabular
    Row(
        Modifier
            .fillMaxWidth()
            .windowInsetsPadding(WindowInsets.safeDrawing.only(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal))
            .padding(bottom = overButtons)
            .heightIn(min = 24.dp)
            .testTag("reader.progress")
            .clearAndSetSemantics {
                contentDescription = place
                if (pagesLeft != null) {
                    role = Role.Button
                    onClick(hint) { model.togglePagesLeftInBook(); true }
                }
            }
            .clickable(enabled = pagesLeft != null, interactionSource = remember { MutableInteractionSource() }, indication = null, onClick = model::togglePagesLeftInBook)
            .padding(horizontal = 24.dp),
        Arrangement.spacedBy(4.dp, Alignment.CenterHorizontally), Alignment.CenterVertically,
    ) {
        val color = PageForeground.copy(alpha = 0.55f)
        model.chapterTitle?.let {
            Text(it, Modifier.weight(1f, fill = false), color, style = style, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("·", color = color, style = style)
        }
        pagesLeft?.let {
            Text(it, color = color, style = style, maxLines = 1)
            Text("·", color = color, style = style)
        }
        Text(model.percentShown, color = color, style = style)
    }
}

/**
 * The page reader's settings, as the web's page reader names them: the
 * flow, kept for the Book, and whether right-to-left Files turn that way,
 * kept on this device.
 */
@Composable
private fun PageReaderSettingsSheet(model: PageReaderModel, close: () -> Unit) {
    ReaderSheetFrame(text(R.string.reader_settings), "reader.settings.done", close, partial = true) {
        val scroll = rememberScrollState()
        Column(
            Modifier.scrollsInPlace(scroll).verticalScroll(scroll).sheetBelow().padding(horizontal = 20.dp).padding(top = 8.dp, bottom = 24.dp).widthIn(max = 560.dp),
            Arrangement.spacedBy(22.dp),
        ) {
            ChoiceSet(
                text(R.string.reader_flow), PageFlow.entries, model.flow, { it.raw },
                { text(if (it == PageFlow.Paginated) R.string.reader_layout_paginated else R.string.reader_layout_scrolled) }, "reader.flow",
                hint = text(if (model.flowChosen) R.string.reader_flow_saved else R.string.reader_flow_picked),
            ) { model.choose(it) }
            SettingToggle(
                text(R.string.reader_follow_direction),
                text(if (model.followReadingDirection) R.string.reader_follow_direction_on else R.string.reader_follow_direction_off),
                model.followReadingDirection, { model.followReadingDirection = it }, "reader.followReadingDirection", horizontal = 0.dp,
            )
        }
    }
}
