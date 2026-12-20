package com.shishobooks.shisho.ui

import android.content.res.Resources
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBarDefaults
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.BookDetail
import com.shishobooks.shisho.core.BookStanding
import com.shishobooks.shisho.core.BookSummary
import com.shishobooks.shisho.core.CoverShape
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ListenProgress
import com.shishobooks.shisho.core.ReadProgress
import com.shishobooks.shisho.core.ReaderTypes
import com.shishobooks.shisho.core.ResourceKind
import com.shishobooks.shisho.core.Route
import com.shishobooks.shisho.core.TagNamespaces
import com.shishobooks.shisho.core.book as readBook
import com.shishobooks.shisho.core.download as readDownload
import com.shishobooks.shisho.core.listenProgress
import com.shishobooks.shisho.core.plainText
import com.shishobooks.shisho.core.readProgress
import com.shishobooks.shisho.core.related as readRelated
import com.shishobooks.shisho.core.standing as readStanding
import kotlinx.coroutines.launch

/**
 * A Book from the device's copy of the catalog: its cover, with the cover's
 * color washed behind it, its title and authors, and its Files. initial is
 * what the page it was opened from knew, shown until the full Book loads.
 */
@Composable
fun BookScreen(id: Long, relatedTab: String?, initial: BookSummary? = null) {
    // Read is null until it's read, and its book null when it's gone.
    val found by observed("book", id) { Read(readBook(it, id)) }
    val standing by observed("standing", id) { readStanding(it, id) }
    val related by observed("related", id) { Read(readRelated(it, id)) }
    val deviceId = LocalModel.current.session?.account?.deviceId.orEmpty()
    val listen by observed("listen", id, deviceId) { Read(listenProgress(it, id, ownDeviceId = deviceId)) }
    val reading by observed("read", id, deviceId) { Read(readProgress(it, id, ownDeviceId = deviceId)) }
    var tab by rememberSaveable { mutableStateOf(relatedTab) }
    val scroll = rememberScrollState()
    var tint by remember { mutableStateOf<Color?>(null) }
    val book = found?.value
    val summary = book?.summary ?: initial.takeIf { found == null }

    CoverPage(summary?.title.orEmpty(), scroll, tint) {
        when {
            summary != null -> {
                BookHero(summary, book, standing) { tint = it }
                val progress = listen?.value
                val read = reading?.value
                Column(Modifier.widthIn(max = 520.dp).fillMaxWidth().align(Alignment.CenterHorizontally)) {
                    if (progress != null) {
                        val available = LocalModel.current.canOpen(progress.fileId)
                        ListenCard(progress, Modifier.padding(top = 22.dp).needsConnection(available), available)
                    }
                    if (read != null) {
                        val pool = LocalModel.current.readerPages
                        val readerOpen = LocalModel.current.reader != null
                        // The reader opens on pages booted while the Book's
                        // page shows, and boots more once it closes. Not while
                        // it's open, as when the window changes under it.
                        LaunchedEffect(pool, readerOpen) { if (!readerOpen) pool.prewarm() }
                        val available = LocalModel.current.canOpen(read.fileId)
                        ReadCard(read, Modifier.padding(top = if (progress == null) 22.dp else 10.dp).needsConnection(available), available)
                    }
                    BookDownloadButton(id, Modifier.padding(top = if (progress == null && read == null) 22.dp else 10.dp))
                }
                if (book != null) {
                    Details(book, progress, read)
                    val near = related?.value
                    // The Books near this one, at the bottom as the web's
                    // phone layout has its Related panel.
                    if (near != null && !near.isEmpty) RelatedPanel(id, near, tab, { tab = it }, Modifier.padding(top = 32.dp))
                }
            }
            found != null -> EmptyNotice(text(R.string.book_gone), Lucide.Book, Modifier.padding(top = 80.dp))
        }
    }
}

/** What a page read, which may be nothing, as for a Book that's gone. */
data class Read<T>(val value: T?)

/**
 * A page led by a cover, whose color washes it from the top. Its bar is
 * clear until the cover has scrolled away, then shows the page's title.
 */
@Composable
fun CoverPage(title: String, scroll: ScrollState, tint: Color?, actions: @Composable () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) {
    CoverFrame(title, { scroll.value }, tint, actions) {
        Column(Modifier.fillMaxSize().verticalScroll(scroll), horizontalAlignment = Alignment.CenterHorizontally) {
            Column(
                Modifier
                    .windowInsetsPadding(WindowInsets.statusBars)
                    .widthIn(max = PAGE_WIDTH)
                    .fillMaxWidth()
                    .padding(start = PAGE_MARGIN, end = PAGE_MARGIN, top = 68.dp, bottom = 40.dp),
                content = content,
            )
        }
    }
}

/**
 * A [CoverPage] whose content is a lazy list, for a page that can run long,
 * as a File's page grid does: only what's near the screen is built. content
 * is given its items' width, which each item takes, as the page's column.
 */
@Composable
fun LazyCoverPage(title: String, list: LazyListState, tint: Color?, actions: @Composable () -> Unit = {}, content: LazyListScope.(width: Dp) -> Unit) {
    // How far it's scrolled: past the items above the first on screen, by
    // their heights as last measured, so the wash under short ones scrolls
    // on rather than jumping away. One never measured is far enough down
    // that the cover is long gone.
    val heights = remember(list) { HashMap<Int, Int>() }
    val scrolled: () -> Int = scrolled@{
        list.layoutInfo.visibleItemsInfo.forEach { heights[it.index] = it.size }
        var above = 0
        for (index in 0 until list.firstVisibleItemIndex) above += heights[index] ?: return@scrolled Int.MAX_VALUE
        above + list.firstVisibleItemScrollOffset
    }
    CoverFrame(title, scrolled, tint, actions) {
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val width = minOf(maxWidth, PAGE_WIDTH) - PAGE_MARGIN * 2
            val top = WindowInsets.statusBars.asPaddingValues().calculateTopPadding() + 68.dp
            LazyColumn(Modifier.fillMaxSize(), list, PaddingValues(top = top, bottom = 40.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                content(width)
            }
        }
    }
}

/** A cover page's wash and bar, over its scrolling content, from how far down it's scrolled. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CoverFrame(title: String, scrolled: () -> Int, tint: Color?, actions: @Composable () -> Unit, content: @Composable () -> Unit) {
    val model = LocalModel.current
    val collapseAfter = with(LocalDensity.current) { 210.dp.roundToPx() }
    val washHeight = 640.dp
    val collapsed by remember { derivedStateOf { scrolled() > collapseAfter } }
    val shown by animateFloatAsState(if (collapsed) 1f else 0f, label = "bar")
    Box(Modifier.fillMaxSize()) {
        // Scrolls away with the page it washes.
        Box(Modifier.fillMaxWidth().height(washHeight).graphicsLayer { translationY = -minOf(scrolled().toFloat(), washHeight.toPx()) }.background(coverWash(tint)))
        Refreshable { content() }
        CenterAlignedTopAppBar(
            title = { Text(title, Modifier.alpha(shown).then(if (collapsed) Modifier.semantics { heading() } else Modifier.clearAndSetSemantics {}), style = Type.headline.semibold, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { BarButton(Lucide.ChevronLeft, text(R.string.back), model::back, Modifier.testTag("back")) },
            actions = { actions() },
            windowInsets = topBarInsets(),
            colors = TopAppBarDefaults.topAppBarColors(containerColor = Theme.background.copy(alpha = shown), scrolledContainerColor = Theme.background.copy(alpha = shown)),
        )
    }
}

/** A cover page's column: no wider than this, with this margin either side. */
private val PAGE_WIDTH = 680.dp
private val PAGE_MARGIN = 20.dp

/** A large cover over a page's title, which washes the page with its color. */
@Composable
fun HeroCover(book: BookSummary, width: Dp, shape: Float, modifier: Modifier = Modifier, file: CoverFile? = null, onTint: (Color) -> Unit) {
    val scope = rememberCoroutineScope()
    Cover(book, width, modifier, file, shape, large = true) { image: ImageBitmap -> scope.launch { onTint(averageColor(image)) } }
}

/**
 * The cover, Series, title, subtitle, and creators: from summary alone, what
 * the page was opened with, until the full Book loads.
 */
@Composable
private fun BookHero(summary: BookSummary, book: BookDetail?, standing: BookStanding?, onTint: (Color) -> Unit) {
    val model = LocalModel.current
    val resources = resources()
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
        Box {
            // The cover's own shape, from which main Files have a cover once
            // the Book has loaded, and from their kinds alone until then.
            val sources = book?.files?.filter { it.fileRole != "supplement" }?.map { CoverShape.Source(it.fileType, it.coverVersion.isNotEmpty()) }
                ?: summary.fileTypes.map { CoverShape.Source(it, false) }
            val shape = CoverShape.own(summary.coverAspectRatio, sources)
            HeroCover(summary, if (Theme.tablet) 260.dp else 200.dp, shape, onTint = onTint)
            standing?.status?.let { ReadingStatusRibbon(it, summary.progress, Modifier.padding(start = 10.dp), 1.25f) }
        }
        book?.series?.firstOrNull()?.let { series ->
            val range = series.number?.let { Format.seriesRange(it, series.numberEnd) }
            val spoken = listOfNotNull(range?.let { spokenNumber(it, resources) }, series.name).joinToString(", ")
            Row(
                Modifier
                    .padding(top = 11.dp)
                    .testTag("book.detail.series")
                    .pressable { model.push(Route.Resource(ResourceKind.Series, series.seriesId, series.name)) }
                    .semantics { contentDescription = spoken }
                    .heightIn(min = 44.dp)
                    .padding(horizontal = 8.dp),
                Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
            ) {
                if (range != null) SeriesNumberBadge(range)
                Text(series.name, style = Type.callout.semibold, textAlign = TextAlign.Center)
            }
        }
        Text(
            summary.title, Modifier.padding(top = 10.dp).testTag("book.detail.title").semantics { heading() },
            style = Type.geist(30.sp).bold.copy(letterSpacing = (-0.4).sp, lineHeight = 36.sp), textAlign = TextAlign.Center,
        )
        book?.subtitle?.takeIf(String::isNotEmpty)?.let {
            Text(it, Modifier.padding(top = 6.dp), Theme.mutedForeground, style = Type.callout, textAlign = TextAlign.Center)
        }
        val by = text(R.string.by_links)
        if (book != null && book.authors.isNotEmpty()) {
            Text(
                linkedText {
                    muted(by)
                    byline(book.authors, resources)
                },
                Modifier.padding(top = 10.dp).testTag("book.detail.authors"), style = Type.callout, textAlign = TextAlign.Center,
            )
        } else if (book == null && summary.authors.isNotEmpty()) {
            // Until the Book loads, its creators unlinked, as the grid names them.
            val muted = Theme.mutedForeground
            Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(color = muted)) { append(by) }
                    append(summary.authors)
                },
                Modifier.padding(top = 10.dp), style = Type.callout, textAlign = TextAlign.Center,
            )
        }
    }
}

/** Each creator once, with their roles, linked to their page, as the web's byline writes them. */
private fun LinkedText.byline(authors: List<BookDetail.Author>, resources: Resources) {
    authors.groupBy { it.personId }.values.forEachIndexed { index, credits ->
        if (index > 0) muted(", ")
        val person = credits.first()
        link(person.name, Route.Resource(ResourceKind.Person, person.personId, person.name))
        val roles = credits.mapNotNull { it.role }.distinct().map(resources::roleName)
        if (roles.isNotEmpty()) muted(" (${roles.joinToString(", ")})")
    }
}

@Composable
private fun Details(book: BookDetail, listen: ListenProgress?, read: ReadProgress?) {
    // The user's Reading Status and Rating, changed here online or not,
    // between its Download button and its facts, where iOS's Book page has
    // them.
    BookReadingControls(book.summary.id, book.summary.title, Modifier.padding(top = 24.dp))
    // Its facts, when it has any: an empty column would leave a gap.
    val hasFacts = book.series.isNotEmpty() || book.genres.isNotEmpty() || book.tags.isNotEmpty() || book.publishedYear != null
    if (hasFacts) Column(Modifier.padding(top = 22.dp), Arrangement.spacedBy(14.dp)) {
        if (book.series.isNotEmpty()) {
            val resources = resources()
            InfoRow(text(R.string.label_series)) {
                Text(
                    linkedText { links(book.series.map { Route.Resource(ResourceKind.Series, it.seriesId, it.name) to seriesLine(it, resources) }) },
                    Modifier.testTag("book.detail.series.link"), style = Type.subheadline,
                )
            }
        }
        if (book.genres.isNotEmpty()) {
            InfoRow(text(R.string.label_genres), chips = true) {
                LinkChips(book.genres.map { Route.Resource(ResourceKind.Genre, it.id, it.name) to it.name }, "book.detail.genre")
            }
        }
        // Plain tags under Tags, then a row for each tag namespace, in the
        // Library's order, as the web's Book page lists them.
        TagNamespaces.group(book.tags, { it.name }, book.tagNamespaces).forEach { row ->
            InfoRow(row.namespace ?: text(R.string.label_tags), chips = true) {
                LinkChips(row.tags.map { (tag, name) -> Route.Resource(ResourceKind.Tag, tag.id, tag.name) to name }, "book.detail.tag")
            }
        }
        book.publishedYear?.let { InfoRow(text(R.string.label_published)) { Text(it, style = Type.subheadline) } }
    }
    book.description?.takeIf(String::isNotEmpty)?.let { description ->
        ExpandableText(
            remember(description) { plainText(description) }, "book.detail.description", Modifier.padding(top = 22.dp),
            style = Type.subheadline.copy(color = Theme.foreground.copy(alpha = 0.85f), lineHeight = 22.sp),
        )
    }
    if (book.files.isNotEmpty()) {
        Text(
            countOf(R.plurals.files, book.files.size), Modifier.padding(top = 32.dp, bottom = 10.dp).semantics { heading() },
            Theme.mutedForeground, style = Type.subheadline,
        )
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) { book.files.forEach { FileCard(it, book.summary, listen, read) } }
    }
}

@Composable
private fun InfoRow(label: String, chips: Boolean = false, value: @Composable () -> Unit) {
    // Beside chips, the label lines up with the first row's text.
    LabeledRow(label, 96.dp, Modifier.then(if (chips) Modifier else Modifier.semantics(mergeDescendants = true) {}), value)
}

private fun seriesLine(series: BookDetail.Series, resources: Resources): String =
    series.number?.let { resources.getString(R.string.series_numbered, series.name, Format.seriesRange(it, series.numberEnd)) } ?: series.name

/**
 * Links that wrap onto as many lines as they need, each opening its page. A
 * long run collapses, as on the web: sources like MangaUpdates attach dozens
 * of tags. One a couple past the limit shows whole, so the button never
 * hides just one or two.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LinkChips(items: List<Pair<Route, String>>, tag: String) {
    val model = LocalModel.current
    var expanded by rememberSaveable { mutableStateOf(false) }
    val collapsible = items.size > CHIPS + 2
    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        (if (collapsible && !expanded) items.take(CHIPS) else items).forEach { (route, name) ->
            CountBadge(name, Modifier.testTag(tag).pressable(shape = RoundedCornerShape(6.dp)) { model.push(route) })
        }
        if (collapsible) {
            Text(
                if (expanded) text(R.string.show_less) else text(R.string.more_count, items.size - CHIPS),
                Modifier.testTag("$tag.more").clickable(role = Role.Button) { expanded = !expanded }.padding(4.dp),
                Theme.primary, style = Type.footnote.medium,
            )
        }
    }
}

private const val CHIPS = 12

/**
 * One of a Book's Files, as the web app's file row shows it: its cover,
 * name, format, a quiet line of facts, its narrators, and how far through it
 * the user is, as the Listen or Read card says when it's about the File
 * ([listen], [read]). Tapping it opens the File's own page.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FileCard(file: BookDetail.File, book: BookSummary, listen: ListenProgress?, read: ReadProgress?) {
    val model = LocalModel.current
    val download by observed("download.${file.id}", file.id) { readDownload(it, file.id) }
    val supported = file.isSupported
    // The File has a saved place to clear.
    val canClear = shownProgress(file, listen, read) != null
    val hasMenu = canClear || hasFileDownloadItems(supported, download)
    var menu by remember { mutableStateOf(false) }
    var clearing by rememberSaveable { mutableStateOf(false) }
    val clearLabel = text(R.string.clear_saved_position)
    val opensPage = text(R.string.opens_file_page)
    val narrators = file.narrators.map { Route.Resource(ResourceKind.Person, it.personId, it.name) to text(R.string.open_named, it.name) }
    // The File, which opens its page, with its menu.
    val details: @Composable (Modifier) -> Unit = { modifier ->
        Box(modifier) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .testTag("file.open.${file.id}")
                    .semantics(mergeDescendants = true) {
                        role = Role.Button
                        // Each narrator's page, since the row's one
                        // press opens the File's.
                        customActions = narrators.map { (route, label) ->
                            CustomAccessibilityAction(label) {
                                model.push(route)
                                true
                            }
                        } + listOfNotNull(
                            CustomAccessibilityAction(clearLabel) {
                                clearing = true
                                true
                            }.takeIf { canClear },
                        )
                    }
                    // Pressed and held, its menu clears its saved place and
                    // downloads, cancels, or removes it.
                    .combinedClickable(onClickLabel = opensPage, onLongClick = if (hasMenu) ({ menu = true }) else null) { model.push(Route.File(book.id, file.id)) },
                Arrangement.spacedBy(12.dp),
            ) {
                FileCover(file.id, file.fileType, file.coverVersion, book)
                Column(Modifier.weight(1f).heightIn(min = COVER_SLOT), Arrangement.spacedBy(5.dp, Alignment.CenterVertically)) {
                    // Each File by its own label, as the web app's file list
                    // does; the Book's title would name every File the same.
                    Text(file.label, style = Type.subheadline.semibold, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    if (!supported) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                            Icon(Lucide.CircleAlert, 14.dp, tint = Theme.mutedForeground)
                            Text(text(R.string.not_supported), color = Theme.mutedForeground, style = Type.footnote)
                        }
                    } else {
                        Facts(file, fileFacts(file))
                        Narrators(file, Modifier.testTag("book.detail.narrator"), Type.footnote)
                        FileProgressLine(file, listen, read, Modifier.padding(top = 3.dp))
                        DownloadStatusLine(file.id, file.sizeBytes, download)
                    }
                }
            }
            ChoiceMenu(menu, { menu = false }) {
                if (canClear) {
                    MenuItem(
                        clearLabel, "file.clearPosition.${file.id}",
                        {
                            menu = false
                            clearing = true
                        },
                        Lucide.RotateCcw,
                    )
                }
                FileDownloadMenuItems(file.id, supported, download) { menu = false }
            }
        }
    }
    val actions: @Composable () -> Unit = {
        // Every audiobook File plays from here; Listen above plays the
        // one listened to last.
        // One that requires something this version doesn't know isn't
        // played or opened (ADR 0037).
        if (FileTypes.isAudiobook(file.fileType) && supported) FileListenButton(file.id, file.label, model.canOpen(file.id), file.narrators.map { it.name })
        // Every ebook, comic and PDF File opens from here; Read above
        // opens the one read last.
        if (file.fileType in ReaderTypes.readable && supported) FileReadButton(file.id, file.label, model.canOpen(file.id))
        // Every File downloads on its own, so the space goes only to
        // what the user wants offline. One on its way pauses beside it.
        DownloadPauseControl(file.id, file.label, download)
        DownloadControl(file.id, file.label, supported, download)
    }
    Card(Modifier.fillMaxWidth()) {
        // One line: the File, then its actions. How far through it the user
        // is sits under its facts, as on the web's row. At large text sizes,
        // or on a narrow screen, the actions go under it instead, so its
        // words keep the card's width rather than breaking mid-word beside
        // the buttons.
        FileRowLayout(Theme.largeText, Modifier.padding(12.dp)) {
            Box { details(Modifier.fillMaxWidth()) }
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) { actions() }
        }
    }
    if (clearing) ClearPositionDialog(file.id, file.label) { clearing = false }
}

/**
 * A File's row on its Book's page: the File, then its actions beside it,
 * centered on each other, or under it at the end when stacked says so or
 * the File would get less than [FILE_ROW_MIN_DETAILS] beside them, as with
 * three buttons on a narrow screen. iOS's row does the same.
 */
@Composable
private fun FileRowLayout(stacked: Boolean, modifier: Modifier, content: @Composable () -> Unit) {
    Layout(content, modifier) { measurables, constraints ->
        val (details, actions) = measurables
        val gap = 10.dp.roundToPx()
        val row = actions.measure(Constraints())
        val width = constraints.maxWidth
        val beside = !stacked && width - row.width - gap >= FILE_ROW_MIN_DETAILS.roundToPx()
        if (beside) {
            val file = details.measure(Constraints.fixedWidth(width - row.width - gap))
            val height = maxOf(file.height, row.height)
            layout(width, height) {
                file.placeRelative(0, (height - file.height) / 2)
                row.placeRelative(width - row.width, (height - row.height) / 2)
            }
        } else {
            val file = details.measure(Constraints.fixedWidth(width))
            layout(width, file.height + gap + row.height) {
                file.placeRelative(0, 0)
                row.placeRelative(width - row.width, file.height + gap)
            }
        }
    }
}

/** The cover's slot and some words of the File's name. */
private val FILE_ROW_MIN_DETAILS = 150.dp

/** Who narrates the File, each linked to their page. */
@Composable
fun Narrators(file: BookDetail.File, modifier: Modifier, style: TextStyle, align: TextAlign? = null) {
    if (file.narrators.isEmpty()) return
    val narratedBy = text(R.string.narrated_by)
    Text(
        linkedText {
            muted(narratedBy)
            links(file.narrators.map { Route.Resource(ResourceKind.Person, it.personId, it.name) to it.name })
        },
        modifier, style = style, textAlign = align,
    )
}

/**
 * A File's format beside its facts, or over them at large text sizes, so
 * they keep the row's width. In a File's row on its Book's page they sit
 * beside it when they fit on one line and under it when they don't, so the
 * facts keep the row's width even with the File's buttons beside them.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun Facts(file: BookDetail.File, facts: String, centered: Boolean = false) {
    if (Theme.largeText) {
        // Stacked at large sizes, lined up as the page around it is.
        Column(
            verticalArrangement = Arrangement.spacedBy(4.dp),
            horizontalAlignment = if (centered) Alignment.CenterHorizontally else Alignment.Start,
        ) {
            FileTypeChip(file.fileType, outlined = true)
            Text(facts, color = Theme.mutedForeground, style = Type.footnote.tabular, textAlign = if (centered) TextAlign.Center else null)
        }
    } else if (centered) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            FileTypeChip(file.fileType, outlined = true)
            Text(facts, Modifier.weight(1f, fill = false), Theme.mutedForeground, style = Type.footnote.tabular)
        }
    } else {
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp),
            itemVerticalAlignment = Alignment.CenterVertically,
        ) {
            FileTypeChip(file.fileType, outlined = true)
            Text(facts, color = Theme.mutedForeground, style = Type.footnote.tabular)
        }
    }
}

/**
 * A File's cover in a square slot, as on the web, so a tall ebook cover
 * doesn't make its row taller than an audiobook's.
 */
@Composable
fun FileCover(id: Long, fileType: String, coverVersion: String, book: BookSummary) {
    Box(Modifier.width(COVER_SLOT), Alignment.TopCenter) {
        Cover(book, if (FileTypes.isAudiobook(fileType)) COVER_SLOT else COVER_SLOT * 2 / 3, file = CoverFile(id, fileType, coverVersion))
    }
}

private val COVER_SLOT = 52.dp

/**
 * The facts the web's row shows under a File's name: Tracks, length, pages or words,
 * an audiobook's bitrate, year, and size, and whether it's a supplement.
 */
@Composable
private fun fileFacts(file: BookDetail.File): String {
    val resources = resources()
    // Wrapped only between facts, so "2.0 MB" doesn't break in two.
    return listOfNotNull(
        // An audiobook's Tracks when it has several, as the web's row.
        resources.tracks(file.tracks.size),
        file.durationSeconds?.takeIf { it > 0 }?.let(Format::duration),
        file.pageCount?.takeIf { it > 0 }?.let(resources::pages),
        file.wordCount?.takeIf { it > 0 }?.let(resources::words),
        file.bitrate?.takeIf { it > 0 }?.let(Format::bitrate),
        file.releaseDate?.let(Format::year),
        fileSize(file.sizeBytes),
        if (file.fileRole == "supplement") text(R.string.supplement) else null,
    ).joinToString("\u00A0· ", transform = ::noBreak)
}
