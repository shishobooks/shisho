package com.shishobooks.shisho.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.Stable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.shishobooks.shisho.AccountSession
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.DecodeQueue
import com.shishobooks.shisho.core.DownloadRow
import com.shishobooks.shisho.core.DownloadState
import com.shishobooks.shisho.core.PageGridLayout
import com.shishobooks.shisho.core.PageImageCache
import com.shishobooks.shisho.core.readingFile
import com.shishobooks.shisho.reader.PageBitmaps
import com.shishobooks.shisho.reader.PageImageSource
import com.shishobooks.shisho.reader.pageBitmaps
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * A CBZ's or PDF's pages as a grid of tiles on its File page, as the web's
 * FilePageGrid: two rows, the second fading out above Show all, and each
 * tile opening the reader on its page.
 *
 * A downloaded File's pages are drawn on the device (ADR 0025). One that
 * isn't downloaded shows the server's thumbnails, as the web's grid does,
 * while the server can be reached; without it, each tile shows its number.
 * Showing the File page never downloads the File.
 *
 * The grid is rows of the File page's lazy list ([filePageGrid]), as
 * iOS's is a lazy grid, so Show all on a long File builds only the rows
 * near the screen. This holds whether it's expanded and where its tiles'
 * pictures come from.
 */
@Stable
class FilePageGridState internal constructor(
    val fileId: Long,
    val pageCount: Int,
    expandedState: MutableState<Boolean>,
    pagesState: State<TilePages?>,
) {
    var expanded by expandedState

    internal val pages by pagesState
}

/**
 * The page grid's state for a File page, for a CBZ or PDF with pages.
 *
 * download is the File's Download as its page has it: null until that's
 * known, so a downloaded File doesn't first fetch from the server.
 */
@Composable
fun rememberFilePageGrid(fileId: Long, pageCount: Int, download: Read<DownloadRow>?): FilePageGridState {
    val model = LocalModel.current
    val session = model.session
    val expanded = rememberSaveable(fileId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    // Where the tiles come from now: changes as the File downloads or the server comes and goes.
    val row = download?.value
    val source: TileSource = when {
        download == null || session == null -> TileSource.None
        // A replaced File's old copy still opens while the new one downloads; the new one, once there, is another copy to open.
        row != null && (row.state == DownloadState.Done || row.replacing) -> TileSource.Downloaded("${row.state}-${row.replacing}-${row.sizeBytes}")
        model.connection == Connection.Online -> TileSource.Server
        else -> TileSource.None
    }
    val pages = remember(fileId) { mutableStateOf<TilePages?>(null) }
    LaunchedEffect(source, session) {
        // Server thumbnails already shown stay when the connection goes, rather than turning back into numbers.
        if (source == TileSource.None && pages.value?.fromServer == true) return@LaunchedEffect
        val opened = when (source) {
            TileSource.None -> null
            TileSource.Server -> session?.let { TilePages.Server(it.client, fileId) }
            is TileSource.Downloaded -> session?.let { openDevicePages(it, fileId, scope, model.appScope) }
        }
        pages.value?.close()
        pages.value = opened
    }
    DisposableEffect(fileId) { onDispose { pages.value?.close() } }
    return remember(fileId, pageCount) { FilePageGridState(fileId, pageCount, expanded, pages) }
}

/** The page grid's rows, and its Show all, as items of the File page's list, each width wide. */
fun LazyListScope.filePageGrid(grid: FilePageGridState, width: Dp, list: LazyListState) {
    val layout = PageGridLayout.of(width.value, grid.pageCount, grid.expanded)
    if (layout.overflows && !grid.expanded) {
        // The two rows fade out together above Show all.
        item("file.pages") {
            Column(Modifier.width(width).testTag("file.pages").fadedOut(), Arrangement.spacedBy(GAP)) {
                for (row in 0 until layout.rows) PageRow(grid, layout.pages(row), layout.columns, Modifier.fillMaxWidth())
            }
        }
    } else {
        // Each row is its own item, so each carries the grid's id: a lazy
        // list has no node around them all, as iOS's grid has.
        items(layout.rows, key = { "file.pages.$it" }) { row ->
            PageRow(grid, layout.pages(row), layout.columns, Modifier.width(width).testTag("file.pages").padding(top = if (row > 0) GAP else 0.dp))
        }
    }
    if (layout.overflows || grid.expanded) {
        item("file.pages.toggle") {
            Box(Modifier.width(width).padding(top = 4.dp)) {
                val label = if (grid.expanded) text(R.string.file_pages_show_fewer) else text(R.string.file_pages_show_all, resources().pages(grid.pageCount.toLong()))
                val toggle = {
                    // A list keeps its first item on screen where it was: with
                    // Show all there, that would put the rows it reveals above
                    // the screen. As on iOS, they come in below it instead,
                    // while Show fewer stays where it was.
                    if (!grid.expanded) list.requestScrollToItem(list.firstVisibleItemIndex, list.firstVisibleItemScrollOffset)
                    grid.expanded = !grid.expanded
                }
                Control("file.pages.toggle", label, toggle, Modifier.heightIn(min = 44.dp), scale = 0.97f, shape = Theme.shape) {
                    Row(Modifier.heightIn(min = 44.dp), Arrangement.spacedBy(4.dp), Alignment.CenterVertically) {
                        Text(label, color = Theme.primary, style = Type.subheadline.medium)
                        FixedIcon(if (grid.expanded) Lucide.ChevronUp else Lucide.ChevronDown, 16.dp, tint = Theme.primary)
                    }
                }
            }
        }
    }
}

/** One row of the grid's tiles, a few columns across: a full row, or the last one's rest. */
@Composable
private fun PageRow(grid: FilePageGridState, pages: IntRange, columns: Int, modifier: Modifier) {
    val model = LocalModel.current
    // Opening a page downloads the File, which needs the server.
    val available = model.canOpen(grid.fileId)
    Row(modifier.needsConnection(available), Arrangement.spacedBy(GAP)) {
        for (page in pages) PageTile(page, grid.pages, available, Modifier.weight(1f)) { model.read(grid.fileId, page) }
        repeat(columns - pages.count()) { Spacer(Modifier.weight(1f)) }
    }
}

/** The second row fades out above Show all. */
private fun Modifier.fadedOut(): Modifier = graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }.drawWithContent {
    drawContent()
    drawRect(Brush.verticalGradient(0.6f to Color.Black, 1f to Color.Transparent), blendMode = BlendMode.DstIn)
}

private val GAP = PageGridLayout.GAP.dp

private sealed interface TileSource {
    data object None : TileSource

    data object Server : TileSource

    data class Downloaded(val copy: String) : TileSource
}

/** Opens the downloaded File's pages, off the main thread, or null when it can't be read. */
private suspend fun openDevicePages(session: AccountSession, fileId: Long, scope: CoroutineScope, appScope: CoroutineScope): TilePages? {
    val file = try {
        session.store.read { readingFile(it, fileId) }
    } catch (error: CancellationException) {
        throw error
    } catch (_: Exception) {
        null
    } ?: return null
    val local = session.downloads.localFile(fileId) ?: return null
    // Closed here when leaving the page cancels the open, even once it's done.
    var held: PageImageSource? = null
    val pages = try {
        withContext(Dispatchers.IO) { runCatching { PageImageSource.open(local, file.fileType, file.pages) }.getOrNull()?.also { held = it } }
    } catch (error: CancellationException) {
        held?.let { opened -> appScope.launch(Dispatchers.IO) { opened.close() } }
        throw error
    } ?: return null
    return TilePages.Device(pages, pageBitmaps(pages, TilePages.LIMIT, scope, DecodeQueue(slots = 2)), appScope)
}

/**
 * The tiles' pictures: drawn from the downloaded File, or the server's
 * thumbnails. Either is kept while the File's page is open, up to a few
 * megabytes, so a tile scrolled back to doesn't decode or fetch again, and
 * Show all on a long File doesn't hold every page.
 */
internal sealed class TilePages {
    abstract val fromServer: Boolean

    abstract suspend fun image(page: Int): Bitmap?

    open fun close() = Unit

    class Device(private val source: PageImageSource, private val cache: PageBitmaps, private val appScope: CoroutineScope) : TilePages() {
        override val fromServer = false

        override suspend fun image(page: Int): Bitmap? = cache.cached(page, TILE_PIXELS) ?: cache.image(page, TILE_PIXELS, PageImageCache.Need.Later)

        override fun close() {
            cache.purge()
            // Once any decode under way has let go of it.
            appScope.launch(Dispatchers.IO) { source.close() }
        }
    }

    class Server(private val client: ApiClient, private val fileId: Long) : TilePages() {
        override val fromServer = true
        private val fetched = object : LruCache<Int, Bitmap>(LIMIT.toInt()) {
            override fun sizeOf(key: Int, value: Bitmap): Int = value.allocationByteCount
        }

        override suspend fun image(page: Int): Bitmap? {
            fetched.get(page)?.let { return it }
            val image = try {
                val bytes = client.pageThumbnail(fileId, page, THUMBNAIL_SIZE)
                withContext(Dispatchers.Default) { BitmapFactory.decodeByteArray(bytes, 0, bytes.size) }
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                null
            } ?: return null
            fetched.put(page, image)
            return image
        }
    }

    companion object {
        /** Small: thumbnails. */
        const val LIMIT = 24L * 1024 * 1024

        /** A tile's picture, drawn on the device. */
        const val TILE_PIXELS = 300

        /** The server's thumbnail tier for a tile: its longer side is about 170 dp, at three pixels a dp. */
        const val THUMBNAIL_SIZE = 512
    }
}

/** One page's tile: its thumbnail, or a blank page without one, with its number under it. */
@Composable
private fun PageTile(page: Int, pages: TilePages?, enabled: Boolean, modifier: Modifier, open: () -> Unit) {
    // A window resized across a column count gives a row's tiles other pages.
    var image by remember(pages, page) { mutableStateOf<Bitmap?>(null) }
    // A tile is only built near the screen, its row being a lazy list's
    // item, so it fetches or decodes its picture then, and one scrolled away
    // lets go of it, which the bounded cache keeps or not: Show all on a long
    // File doesn't hold every page.
    LaunchedEffect(pages, page) {
        if (pages != null) image = pages.image(page)
    }
    val label = text(R.string.page_number, page + 1)
    Control(
        "file.page.$page", label, open,
        modifier,
        enabled = enabled, scale = 0.97f, shape = RoundedCornerShape(4.dp),
    ) {
        Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp), Alignment.CenterHorizontally) {
            val shape = RoundedCornerShape(4.dp)
            Box(
                Modifier
                    .fillMaxWidth()
                    .aspectRatio(2f / 3f)
                    .clip(shape)
                    .background(Theme.muted)
                    .border(1.dp, Theme.border, shape),
                Alignment.Center,
            ) {
                image?.let {
                    Image(it.asImageBitmap(), null, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
                }
            }
            Text("${page + 1}", Modifier.heightIn(min = 16.dp), Theme.mutedForeground, style = Type.caption.tabular)
        }
    }
}
