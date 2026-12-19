package com.shishobooks.shisho.ui

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.material3.ripple
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.onLongClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AppTab
import com.shishobooks.shisho.core.BookDownloads
import com.shishobooks.shisho.core.ContinueItem
import com.shishobooks.shisho.core.CoverShape
import com.shishobooks.shisho.core.DownloadMenu
import com.shishobooks.shisho.core.DownloadMenuItem
import com.shishobooks.shisho.core.FirstDownloadHold
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.GridLayout
import com.shishobooks.shisho.core.HomeEmptyState
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.ShelfLayout
import com.shishobooks.shisho.core.booksDownloads
import com.shishobooks.shisho.core.continueItems
import com.shishobooks.shisho.core.downloadingFirstCopy
import com.shishobooks.shisho.core.recentReferenceItems
import com.shishobooks.shisho.core.toReadBooks

/** Home's content is no wider than this, centered on a tablet, as on iOS. */
private val HomeWidth = 900.dp

/** A shelf shows its first Books; its heading opens the rest. */
private const val SHELF_LIMIT = 20

/** Where the first shelf's heading sits in the list, after the notices and the empty state. */
private const val FIRST_SHELF_ITEM = 2

/**
 * Home, the first tab: what to pick up next, each as a shelf that scrolls
 * sideways and opens its own page from its heading. The Books being read
 * come first, then the Reference Books opened lately, which have no
 * Read-through to keep them anywhere else, each as a card that goes straight
 * back into the player; then To Read, as covers that open the Book's page.
 * Reading Stats and Reading History are below. All of it reads the device's
 * copy, with changes made offline on top.
 */
@Composable
fun HomeScreen() {
    val model = LocalModel.current
    val firstCopy by observed("firstCopy") { downloadingFirstCopy(it) }
    // The shelves wait for the first copy while its download runs, as the
    // Library's grid does. Holding reads nothing, so pages landing don't run
    // these again.
    val holding = FirstDownloadHold.holds(firstCopy, model.isSyncing)
    val current by observed("current", holding) { if (holding) emptyList() else continueItems(it) }
    val reference by observed("reference", holding) { if (holding) emptyList() else recentReferenceItems(it) }
    val toRead by observed("toRead", holding) { if (holding) emptyList() else toReadBooks(it) }
    val downloads by observed("downloads", holding) { if (holding) emptyMap() else booksDownloads(it) }

    val list = rememberLazyListState()
    val settled = with(LocalDensity.current) { 48.dp.toPx() }
    // The notices and the empty state take no height when there's nothing to
    // show, and the list counts the first shelf as its first item then, so
    // the bar only settles once the page has moved past what comes before it.
    val collapsed by remember {
        derivedStateOf {
            when {
                !list.canScrollBackward -> 0f
                list.firstVisibleItemIndex > FIRST_SHELF_ITEM -> 1f
                else -> (list.firstVisibleItemScrollOffset / settled).coerceIn(0f, 1f)
            }
        }
    }
    ScrollToTop(AppTab.Home, list)
    val currentTitle = text(R.string.currently_reading)
    val referenceTitle = text(R.string.recent_reference)
    val toReadTitle = text(R.string.to_read)
    val statsTitle = text(R.string.reading_stats)
    val historyTitle = text(R.string.reading_history)
    Column {
        RootTopBar(text(R.string.home), showsTitle = false, collapsed = collapsed)
        Refreshable {
            LazyColumn(
                Modifier.testTag("home.root").fillMaxSize(), list, PaddingValues(bottom = 32.dp), horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                item("notices") { AppNotices(Modifier.homeWidth().padding(horizontal = PageMargin)) }
                item("empty") {
                    when (HomeEmptyState.of(listOf(current?.size, reference?.size, toRead?.size), model.isSyncing, holding, model.downloadProgress != null)) {
                        HomeEmptyState.Shelves, HomeEmptyState.Downloading -> Unit
                        HomeEmptyState.FirstDownload -> FirstDownloadNotice(Modifier.testTag("home.firstDownload"))
                        HomeEmptyState.Syncing -> SyncingNotice(Modifier.testTag("home.syncing"))
                        HomeEmptyState.NothingToPickUp -> EmptyNotice(
                            text(R.string.nothing_to_pick_up), Lucide.BookOpen, Modifier.testTag("home.empty"), text(R.string.nothing_to_pick_up_hint),
                        )
                    }
                }
                current?.takeIf { it.isNotEmpty() }?.let { items ->
                    resumeShelf("current", currentTitle, Route.CurrentlyReading, items, downloads)
                }
                reference?.takeIf { it.isNotEmpty() }?.let { items ->
                    resumeShelf("reference", referenceTitle, Route.RecentReference, items, downloads) { model.clearRecent(listOf(it.book.id)) }
                }
                toRead?.takeIf { it.isNotEmpty() }?.let { books ->
                    item("toRead.heading") { ShelfHeading(toReadTitle, books.size, Route.ToRead, "home.toRead") }
                    item("toRead.shelf") {
                        // All laid out at once, so a later Book's longer title
                        // isn't cut to the first ones' height.
                        Box(Modifier.homeWidth()) {
                            Shelf("home.toRead.shelf") {
                                val width = with(LocalDensity.current) { 112.sp.toDp() }
                                books.take(SHELF_LIMIT).forEach { book ->
                                    // As wide as its cover, so its title wraps under it.
                                    key(book.id) {
                                        Box(Modifier.width(width)) { BookCell(book, width, null, downloads?.get(book.id)) { model.push(Route.Book(book)) } }
                                    }
                                }
                            }
                        }
                    }
                }
                item("links") {
                    // In the web's user menu's order.
                    Column(Modifier.homeWidth().padding(start = PageMargin, end = PageMargin, top = 32.dp), Arrangement.spacedBy(8.dp)) {
                        HomeLink(statsTitle, Lucide.ChartColumn, Route.ReadingStats, "reading.stats")
                        HomeLink(historyTitle, Lucide.History, Route.ReadingHistory, "reading.history")
                    }
                }
            }
        }
    }
}

/**
 * A shelf of resume cards, with its heading. ids are iOS's: "home.<name>".
 * remove takes a card off the shelf, for Recent Reference.
 */
private fun LazyListScope.resumeShelf(
    name: String, title: String, route: Route, items: List<ContinueItem>, downloads: Map<Long, BookDownloads>?, remove: ((ContinueItem) -> Unit)? = null,
) {
    item("$name.heading") { ShelfHeading(title, items.size, route, "home.$name") }
    item("$name.shelf") {
        BoxWithConstraints(Modifier.homeWidth()) {
            val width = ShelfLayout.cardWidth(maxWidth.value, textScale(), resumeTileMinimumWidth().value).dp
            Shelf("home.$name.shelf") {
                items.take(SHELF_LIMIT).forEach { item ->
                    ResumeTile(item, "home.$name.tile", downloads?.get(item.book.id), Modifier.width(width), remove?.let { { it(item) } })
                }
            }
        }
    }
}

private fun Modifier.homeWidth(): Modifier = widthIn(max = HomeWidth).fillMaxWidth()

/** Scrolls to the top when the tab showing is tapped again. */
@Composable
fun ScrollToTop(tab: AppTab, state: LazyListState) {
    val asked = LocalModel.current.scrollToTop[tab] ?: 0
    val seen = remember { asked }
    LaunchedEffect(asked) { if (asked != seen) state.animateScrollToItem(0) }
}

/** A shelf's heading, which opens the shelf's own page. */
@Composable
private fun ShelfHeading(title: String, count: Int, route: Route, tag: String) {
    val model = LocalModel.current
    val spoken = text(R.string.shelf_heading_spoken, title, count)
    val hint = text(R.string.opens_every_one)
    val open = { model.push(route) }
    Box(Modifier.homeWidth().padding(start = PageMargin, end = PageMargin, top = 24.dp, bottom = 4.dp)) {
        Row(
            Modifier
                .testTag("$tag.header")
                .clearAndSetSemantics {
                    contentDescription = spoken
                    heading()
                    role = Role.Button
                    onClick(hint) {
                        open()
                        true
                    }
                }
                .pressable(onClick = open)
                .fillMaxWidth()
                .heightIn(min = 44.dp),
            Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(title, Modifier.alignByBaseline(), style = Type.title3.semibold)
                Text(count.toString(), Modifier.alignByBaseline(), Theme.mutedForeground, style = Type.subheadline)
            }
            Icon(Lucide.ChevronRight, 16.dp, tint = Theme.mutedForeground)
        }
    }
}

/**
 * A row of a shelf, scrolling sideways. Every item is laid out at once, as
 * tall as the tallest, which a resume card fills so its button lines up
 * with the others'.
 */
@Composable
private fun Shelf(tag: String, content: @Composable RowScope.() -> Unit) {
    Row(
        Modifier
            .testTag(tag)
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .height(IntrinsicSize.Max)
            .padding(horizontal = PageMargin, vertical = 6.dp),
        Arrangement.spacedBy(GridLayout.SPACING.dp), content = content,
    )
}

/**
 * The narrowest a shelf's card can be and still say Downloaded beside an
 * audiobook's square cover, which is wider than an ebook's, so every card
 * says it: [ResumeTile]'s padding, cover, and gap, and
 * [ResumeDownloadLine]'s icon and word, measured in the user's language and
 * text size.
 */
@Composable
private fun resumeTileMinimumWidth(): Dp {
    val measurer = rememberTextMeasurer()
    val word = text(R.string.downloaded)
    val density = LocalDensity.current
    val wordWidth = remember(measurer, word, density) {
        with(density) { measurer.measure(word, Type.caption2, maxLines = 1, softWrap = false).size.width.toDp() }
    }
    // The icon grows with the text, as Icon sizes it.
    val icon = with(density) { DOWNLOADED_ICON.value.sp.toDp() }
    // A point to spare, for the word's width rounded to pixels.
    return TILE_PADDING * 2 + SQUARE_COVER * textScale() + TILE_GAP + icon + DOWNLOADED_GAP + wordWidth + 1.dp
}

private val SQUARE_COVER = 60.dp
private val TILE_PADDING = 8.dp
private val TILE_GAP = 8.dp
private val DOWNLOADED_ICON = 10.dp
private val DOWNLOADED_GAP = 4.dp

/**
 * A Book that opens straight into the player where it was left, drawn as a
 * card rather than a Library cell, since a tap here doesn't open the Book's
 * page: a small cover beside the title, and a Listen or Read button that
 * fills as far as the user is. A Book the app has nothing to open in yet,
 * such as a comic before Android has a pager, still says Read, as iOS
 * does, but a tap opens its page. Pressing and holding offers the
 * Book's page, its File's Download, and for a Recent Reference Book,
 * taking it off the shelf it's on. modifier sets its width.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ResumeTile(item: ContinueItem, tag: String, bookDownloads: BookDownloads?, modifier: Modifier = Modifier, remove: (() -> Unit)? = null) {
    val model = LocalModel.current
    // The card is about the File it opens, so its Download line and menu
    // are that File's alone, not the Book's other Files.
    val downloads = remember(bookDownloads, item.fileId) { bookDownloads?.only(item.fileId) }
    val scale = textScale()
    // The text beside the cover is this tall, whatever the cover's shape.
    val rowHeight = 72.dp * scale
    val coverShape = CoverShape.of(item.fileType)
    val coverWidth = if (coverShape == CoverShape.SQUARE) SQUARE_COVER * scale else rowHeight * CoverShape.BOOK
    val player = model.session?.player
    val playing = item.opens && player?.file?.fileId == item.fileId && player.showsPlaying
    val progress = item.shownProgress
    val available = !item.opens || model.canOpen(item.fileId)
    var menu by remember { mutableStateOf(false) }

    val openBook = { model.push(Route.Book(item.book)) }
    val resume = {
        when {
            !item.opens -> openBook()
            item.listens -> model.listen(item.fileId)
            else -> model.read(item.fileId)
        }
    }
    val label = if (item.listens) text(R.string.listen_to, item.book.title) else text(R.string.read_named, item.book.title)
    val transfers = if (downloads?.isDownloading == true) model.session?.downloads?.progress.orEmpty() else emptyMap()
    val detail = listOfNotNull(
        progress?.let(Format::percent),
        bookDownloadWords(downloads),
        needsConnectionWords(available),
    ).joinToString(", ")
    val openPage = text(R.string.open_book_page)
    val removeLabel = text(R.string.remove_from_recent)
    val interactions = remember { MutableInteractionSource() }
    val pressed by interactions.collectIsPressedAsState()
    val shown by animateFloatAsState(if (pressed) 0.97f else 1f, label = "press")
    val shape = RoundedCornerShape(14.dp)

    Box(modifier.fillMaxHeight()) {
        Card(
            Modifier
                .testTag(tag)
                .fillMaxHeight()
                .graphicsLayer {
                    scaleX = shown
                    scaleY = shown
                }
                // Cleared on the card itself, so the one node holds both its
                // id and its words (mobile/AGENTS.md).
                .clearAndSetSemantics {
                    contentDescription = label
                    if (detail.isNotEmpty()) stateDescription = detail
                    role = Role.Button
                    if (!available) disabled()
                    onClick(if (item.opens) null else openPage) {
                        if (available) resume()
                        available
                    }
                    onLongClick {
                        menu = true
                        true
                    }
                    customActions = listOfNotNull(
                        CustomAccessibilityAction(openPage) {
                            openBook()
                            true
                        }.takeIf { item.opens },
                        remove?.let {
                            CustomAccessibilityAction(removeLabel) {
                                it()
                                true
                            }
                        },
                    )
                },
            shape,
        ) {
            Column(
                Modifier
                    .fillMaxSize()
                    .combinedClickable(interactions, ripple(), enabled = true, role = Role.Button, onLongClick = { menu = true }) { if (available) resume() }
                    .padding(TILE_PADDING),
            ) {
                Row(Modifier.alpha(if (available) 1f else 0.5f), Arrangement.spacedBy(TILE_GAP)) {
                    // The cover of the File it opens: square for an audiobook.
                    Box(Modifier.width(coverWidth).heightIn(min = rowHeight), Alignment.TopCenter) {
                        Cover(item.book, coverWidth, file = CoverFile(item.fileId, item.fileType, item.coverVersion), shape = coverShape)
                    }
                    Column(Modifier.weight(1f).heightIn(min = rowHeight), Arrangement.spacedBy(2.dp)) {
                        Text(item.book.title, style = Type.footnote.semibold, maxLines = 3, overflow = TextOverflow.Ellipsis)
                        if (item.book.authors.isNotEmpty()) OneLine(item.book.authors, color = Theme.mutedForeground, style = Type.caption)
                        // Right under the title and author, not at the foot
                        // of the row, which an ebook's taller cover sets.
                        ResumeDownloadLine(downloads, transfers, Modifier.padding(top = 2.dp))
                    }
                }
                // A card made as tall as its shelf's tallest keeps the room
                // here, so every card's button sits along the bottom.
                Spacer(Modifier.weight(1f).heightIn(min = 8.dp))
                ActionBar(item, playing, progress, Modifier.alpha(if (available) 1f else 0.5f))
            }
        }
        ChoiceMenu(menu, { menu = false }) {
            MenuItem(openPage, "$tag.book", {
                menu = false
                openBook()
            }, Lucide.Book)
            if (remove != null) {
                MenuItem(removeLabel, "$tag.remove", {
                    menu = false
                    remove()
                }, Lucide.X)
            }
            ResumeDownloadMenuItems(item, downloads) { menu = false }
        }
    }
}

/**
 * A resume card's Download items: only the File it opens, as that File's
 * card on its Book's page offers them. downloads is that File's alone
 * ([BookDownloads.only]), null when it has no Download.
 */
@Composable
private fun ResumeDownloadMenuItems(item: ContinueItem, downloads: BookDownloads?, close: () -> Unit) {
    val manager = LocalModel.current.session?.downloads
    val fileId = item.fileId
    val act = { action: () -> Unit ->
        close()
        action()
    }
    // A Book's rules give one File's answer when it's the only one there.
    DownloadMenu.book(downloads, listOf(item.fileType)).forEach {
        when (it) {
            DownloadMenuItem.Download -> MenuItem(
                text(R.string.download), "file.menu.download.$fileId", { act { manager?.download(listOf(fileId)) } }, Lucide.Download, enabled = online(),
            )
            DownloadMenuItem.Pause -> MenuItem(
                text(R.string.pause_download), "file.menu.pauseDownload.$fileId", { act { manager?.pauseDownloads(listOf(fileId)) } }, Lucide.Pause,
            )
            DownloadMenuItem.Resume -> MenuItem(
                text(R.string.resume_download), "file.menu.resumeDownload.$fileId", { act { manager?.resumeDownloads(listOf(fileId)) } }, Lucide.Download,
            )
            DownloadMenuItem.Cancel -> MenuItem(text(R.string.stop_download), "file.menu.cancelDownload.$fileId", { act { manager?.remove(listOf(fileId)) } }, Lucide.X)
            DownloadMenuItem.Remove -> MenuItem(
                text(R.string.remove_download), "file.menu.removeDownload.$fileId", { act { manager?.remove(listOf(fileId)) } }, Lucide.Trash, destructive = true,
            )
        }
    }
}

/**
 * Listen or Read, filled as far as the user is, with the percent at its
 * end: the button is the progress bar. A Book the app can't open yet says
 * Read too, though its card opens the Book's page.
 */
@Composable
private fun ActionBar(item: ContinueItem, playing: Boolean, progress: Double?, modifier: Modifier) {
    val title = text(
        when {
            playing -> R.string.listening
            item.listens -> R.string.listen
            else -> R.string.read_action
        },
    )
    Row(
        modifier
            .fillMaxWidth()
            .heightIn(min = 32.dp)
            .clip(RoundedCornerShape(9.dp))
            .progressFill(progress ?: 0.0)
            .padding(horizontal = 10.dp, vertical = 4.dp),
        Arrangement.spacedBy(6.dp), Alignment.CenterVertically,
    ) {
        when {
            playing -> PlayingIndicator(true, 11.dp)
            else -> Icon(if (item.listens) Lucide.Headphones else Lucide.BookOpen, 13.dp, tint = Theme.primary)
        }
        Text(title, Modifier.weight(1f).padding(end = 4.dp), style = Type.footnote.bold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        if (progress != null) Text(Format.percent(progress), color = Theme.mutedForeground, style = Type.caption.semibold.tabular, maxLines = 1)
    }
}

/**
 * A quiet button's background filled from the left as far as the user is,
 * as iOS's ProgressFill subtle style: a muted track with the part done in
 * purple.
 */
@Composable
fun Modifier.progressFill(fraction: Double): Modifier {
    val track = Theme.secondary
    val done = Theme.primary.copy(alpha = 0.3f)
    val shown = fraction.coerceIn(0.0, 1.0).toFloat()
    return drawBehind {
        drawRect(track)
        if (shown > 0f) drawRect(done, size = Size(size.width * shown, size.height))
    }
}

/**
 * Where a resume card's Downloads stand, under its title: a filling ring
 * while on the way or paused, then Downloaded. Only a card downloading reads the
 * transfers' progress, so the rest aren't redrawn as bytes arrive.
 */
@Composable
private fun ResumeDownloadLine(downloads: BookDownloads?, transfers: Map<Long, Double>, modifier: Modifier = Modifier) {
    val style = Type.caption2
    when {
        downloads?.isDownloading == true -> {
            val fraction = downloads.fraction(transfers)
            Row(modifier.clearAndSetSemantics {}, Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
                Box(Modifier.size(13.dp), Alignment.Center) {
                    Box(Modifier.requiredSize(20.dp).graphicsLayer { scaleX = 0.65f; scaleY = 0.65f }) { DownloadRing(fraction, moving = !downloads.isPaused) }
                }
                val words = when {
                    downloads.isPaused -> fraction?.let { text(R.string.paused_short, Format.percent(it)) } ?: text(R.string.download_paused)
                    else -> fraction?.let { text(R.string.downloading_short, Format.percent(it)) } ?: text(R.string.downloading)
                }
                // The word when it fits, else only the percent, else the ring alone.
                FirstThatFits(
                    { Text(words, color = Theme.mutedForeground, style = style, maxLines = 1, softWrap = false) },
                    { Text(fraction?.let(Format::percent).orEmpty(), color = Theme.mutedForeground, style = style, maxLines = 1, softWrap = false) },
                    {},
                )
            }
        }
        // The word when it fits, else the mark. A shelf's cards are made
        // wide enough for it (resumeTileMinimumWidth); a page's columns may
        // not be.
        downloads?.hasDownloaded == true -> FirstThatFits(
            {
                Row(horizontalArrangement = Arrangement.spacedBy(DOWNLOADED_GAP), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Lucide.ArrowDownToLine, DOWNLOADED_ICON, tint = Theme.mutedForeground)
                    Text(text(R.string.downloaded), color = Theme.mutedForeground, style = style, maxLines = 1, softWrap = false)
                }
            },
            { Icon(Lucide.ArrowDownToLine, 11.dp, tint = Theme.mutedForeground) },
            modifier = modifier.clearAndSetSemantics {},
        )
    }
}

/** A row that opens one of Home's other pages. */
@Composable
private fun HomeLink(title: String, icon: Lucide, route: Route, tag: String) {
    val model = LocalModel.current
    Card(Modifier.testTag(tag).fillMaxWidth(), Theme.rowShape, onClick = { model.push(route) }) {
        Row(Modifier.heightIn(min = 44.dp).padding(14.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Box(Modifier.width(24.dp), Alignment.Center) { Icon(icon, 18.dp, tint = Theme.primary) }
            Text(title, Modifier.weight(1f), style = Type.callout.medium)
            Icon(Lucide.ChevronRight, 14.dp, tint = Theme.mutedForeground)
        }
    }
}

/**
 * The resume cards in columns, for the pages Home's headings open: two
 * across on a phone, more on a tablet, one at the largest text sizes. Each
 * row is laid out at once, so its cards are as tall as its tallest, as on
 * Home's shelf.
 */
fun LazyListScope.resumeGrid(items: List<ContinueItem>, downloads: Map<Long, BookDownloads>?, columns: Int, tag: String, remove: ((ContinueItem) -> Unit)? = null) {
    items.chunked(columns).forEach { row ->
        item(row.first().book.id, "resume.row") {
            Row(
                Modifier.fillMaxWidth().height(IntrinsicSize.Max).padding(horizontal = PageMargin, vertical = GridLayout.SPACING.dp / 2),
                Arrangement.spacedBy(GridLayout.SPACING.dp),
            ) {
                row.forEach { item ->
                    ResumeTile(item, tag, downloads?.get(item.book.id), Modifier.weight(1f), remove?.let { { it(item) } })
                }
                // A short last row keeps its cards the width of the rest.
                repeat(columns - row.size) { Spacer(Modifier.weight(1f)) }
            }
        }
    }
}

/** The columns a page of resume cards has at width. */
@Composable
fun resumeColumns(width: Dp): Int = ShelfLayout.gridColumns(width.value, Theme.tablet, Theme.largeText)

/**
 * The Reference Books opened on this device lately, each opening straight
 * into the player. Nothing about them is saved anywhere else, so taking one
 * off only tidies the list: opening it again brings it back.
 */
@Composable
fun RecentReferenceScreen() {
    val model = LocalModel.current
    val items by observed("items") { recentReferenceItems(it) }
    val downloads by observed("downloads") { booksDownloads(it) }
    var confirmingClear by rememberSaveable { mutableStateOf(false) }
    PushedPage(
        text(R.string.recent_reference),
        {
            if (!items.isNullOrEmpty()) {
                TextLink(text(R.string.clear), { confirmingClear = true }, Modifier.testTag("recentReference.clear").padding(end = 8.dp), Type.body.medium)
            }
        },
    ) {
        val shown = items ?: return@PushedPage
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val columns = resumeColumns(maxWidth)
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 8.dp, bottom = 32.dp)) {
                if (shown.isEmpty()) {
                    // In the list, so it can still be pulled to refresh.
                    item("empty") { EmptyNotice(text(R.string.no_recent_reference), Lucide.Library, message = text(R.string.no_recent_reference_hint)) }
                }
                resumeGrid(shown, downloads, columns, "recentReference.tile") { model.clearRecent(listOf(it.book.id)) }
            }
        }
    }
    if (confirmingClear) {
        ConfirmDialog(
            text(R.string.clear_recent_reference), text(R.string.clear), "recentReference.clear.confirm", { confirmingClear = false },
            text(R.string.clear_recent_reference_message),
        ) {
            confirmingClear = false
            model.clearRecent(null)
        }
    }
}

/** Every Book being read, the most recently read first, each opening straight back into the player where it was left. */
@Composable
fun CurrentlyReadingScreen() {
    val items by observed("items") { continueItems(it) }
    val downloads by observed("downloads") { booksDownloads(it) }
    PushedPage(text(R.string.currently_reading)) {
        val shown = items ?: return@PushedPage
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val columns = resumeColumns(maxWidth)
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(top = 8.dp, bottom = 32.dp)) {
                if (shown.isEmpty()) {
                    item("empty") { EmptyNotice(text(R.string.nothing_underway), Lucide.BookOpen, message = text(R.string.nothing_underway_hint)) }
                }
                resumeGrid(shown, downloads, columns, "currentlyReading.tile")
            }
        }
    }
}
