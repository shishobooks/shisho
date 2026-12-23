package com.shishobooks.shisho.reader

import android.content.ComponentCallbacks2
import android.content.res.Configuration
import android.view.accessibility.AccessibilityManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.shishobooks.shisho.AccountSession
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AdjustmentRun
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.LocationHistory
import com.shishobooks.shisho.core.PageEntry
import com.shishobooks.shisho.core.PageCopies
import com.shishobooks.shisho.core.PageFlow
import com.shishobooks.shisho.core.PageLayout
import com.shishobooks.shisho.core.PageReaderSettings
import com.shishobooks.shisho.core.PageSize
import com.shishobooks.shisho.core.PlaceRules
import com.shishobooks.shisho.core.ReaderChapter
import com.shishobooks.shisho.core.ReaderProgress
import com.shishobooks.shisho.core.ReadingFile
import com.shishobooks.shisho.core.ReadingPlace
import com.shishobooks.shisho.core.ReadingTracker
import com.shishobooks.shisho.core.ServerPlace
import com.shishobooks.shisho.core.TurnDirection
import com.shishobooks.shisho.core.choosePageFlow
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.ebookOpening
import com.shishobooks.shisho.core.noteReaderPlace
import com.shishobooks.shisho.core.nowSeconds
import com.shishobooks.shisho.core.pageFlow
import com.shishobooks.shisho.core.readingFile
import com.shishobooks.shisho.core.resolveOffer
import com.shishobooks.shisho.core.serverPlace
import com.shishobooks.shisho.core.stayHereQueued
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/**
 * One open Page-based File, a CBZ or a PDF, in the image pager (ADR 0025):
 * the pages, where the reader is, and what's recorded as they read. Places
 * are 0-based pages, as Shisho stores them. It lives on the main thread.
 */
class PageReaderModel(
    file: ReadingFile,
    private val session: AccountSession,
    private val shared: ReaderShared,
    /** The page a tile of the File's page grid opened, rather than the place. */
    private val askedPage: Int? = null,
    private val requestSync: () -> Unit,
    /** Asks the app to close the reader, as when the File is gone. */
    private val onGone: () -> Unit,
) : ImageSourceDelegate {
    /** Read again from the catalog on each load, so Try Again after a sync opens the File as it is now, its page list included. */
    var file: ReadingFile by mutableStateOf(file)
        private set
    val fileId: Long = file.fileId

    private val scope = MainScope()
    private val context get() = shared.context

    var phase: ReaderModel.Phase by mutableStateOf(ReaderModel.Phase.Loading)
        private set

    /** How far the File's download has got while it opens, from 0 to 1, or null while nothing is known. */
    var downloadFraction: Double? by mutableStateOf(null)
        private set
    var chromeVisible by mutableStateOf(true)

    /** The page the reader is on, 0-based. */
    var page by mutableIntStateOf(0)
        private set
    var pageCount by mutableIntStateOf(0)
        private set

    /** The pages on screen, in reading order: two in a spread. */
    var pagesShown: List<Int> by mutableStateOf(emptyList())
        private set

    /** Shisho's chapters, each going to the page it starts on. */
    private var entries: List<PageEntry> by mutableStateOf(emptyList())

    /** The chapters as the contents sheet shows them. */
    val contents: List<ContentsEntry>
        get() = entries.map { ContentsEntry(it.id, it.title, it.depth, it.position?.let(ReaderTarget::Fraction), it.position) }

    /** A page turn has waited a moment for its page to decode. */
    var turnWaiting by mutableStateOf(false)
        private set
    private var turnWait: Job? = null

    /** Another device's place, offered without jumping. */
    var offer: ServerPlace? by mutableStateOf(null)
        private set
    var settings: PageReaderSettings by mutableStateOf(PageReaderSettings.load(shared.settings))
        private set

    /** The places jumps left from, as pages. It's replaced, never changed, so the buttons follow it. */
    var history: LocationHistory by mutableStateOf(LocationHistory())
        private set
    var source: ImageSource? by mutableStateOf(null)
        private set

    /** The flow the user chose for the Book, here or on the web, which otherwise follows the pages' shapes. */
    var chosenFlow: PageFlow? by mutableStateOf(null)
        private set
    val flowChosen: Boolean get() = chosenFlow != null
    private var shownFlow by mutableStateOf(PageFlow.Paginated)
    val flow: PageFlow get() = shownFlow

    /** The pages turn right to left, the File's direction followed. */
    val rightToLeft: Boolean get() = settings.rightToLeft(file.rightToLeft)

    /** How the readout shows progress, kept for both readers. */
    var progress by mutableStateOf(ReaderProgress.load(shared.settings))
        private set

    /** The page is in a chapter, so the readout can count its pages left or the book's. */
    val countsBoth: Boolean get() = PageLayout.entry(page, entries) != null

    /** A tap on the readout. */
    fun stepProgress() {
        progress = progress.tapped(countsBoth)
        progress.save(shared.settings)
    }

    private val tracker = ReadingTracker(file.fileId, session.store, shared.appScope, log = shared.log, requestSync = requestSync)
    private var knownServerAt: Double? = null
    private var dismissedOffer: ServerPlace? = null
    private var placeWatch: Job? = null
    private var fileWatch: Job? = null
    private var detectedFlow = PageFlow.Paginated
    private var closed = false
    private var loading: Job? = null
    private var waitingForConnection = false
    private var readToEnd = false
    private var shownChapters: List<ReaderChapter> = file.chapters
    private val adjustments = AdjustmentRun()
    private var attempt = 0

    /** Memory running short lets the pages kept go, as iOS's memory warning does. */
    private val memory = object : ComponentCallbacks2 {
        override fun onTrimMemory(level: Int) {
            // From Android 14 the RUNNING_ levels never come, so the app going
            // out of sight (UI_HIDDEN) lets them go too: they decode again.
            if (level >= ComponentCallbacks2.TRIM_MEMORY_RUNNING_LOW) {
                source?.trimMemory()
                logMemory("memory low")
            }
        }

        override fun onConfigurationChanged(newConfig: Configuration) = Unit

        @Deprecated("Deprecated in Java")
        override fun onLowMemory() {
            source?.trimMemory()
            logMemory("memory low")
        }
    }

    init {
        context.registerComponentCallbacks(memory)
        reload()
    }

    // Where the reader is

    val fraction: Double get() = PageLayout.fraction(page, pageCount)

    /** The chapter the reader is in: the last starting at or before the page. */
    val currentEntry: ContentsEntry? get() = PageLayout.entry(page, entries)?.let { found -> contents.firstOrNull { it.id == found.id } }

    val chapterTitle: String? get() = PageLayout.entry(page, entries)?.title

    /** What the readout names. */
    val readoutTitle: String? get() = ReaderProgress.title(chapterTitle, file.book.title)

    /** The chapter page is in, as the scrubber names where it goes. */
    fun chapterTitle(page: Int): String? = PageLayout.entry(page, entries)?.title

    /** Where the chapters start, as fractions, for the scrubber's marks. */
    val marks: List<Double> get() = entries.mapNotNull { it.position }

    /** Pages left in the chapter, or the book, as the ebook reader says it. Without chapters, the book's count stands in. */
    fun pagesLeftLabel(inBook: Boolean): String? {
        if (pageCount <= 0) return null
        val left = PageLayout.pagesLeft(pagesShown, page, pageCount, entries)
        val ofBook = inBook || left.chapter == null
        val count = if (ofBook) left.book else left.chapter ?: left.book
        val resources = context.resources
        return when {
            ofBook && count == 0 -> resources.getString(R.string.last_page_in_book)
            ofBook -> resources.getQuantityString(R.plurals.pages_left_in_book, count, count)
            count == 0 -> resources.getString(R.string.last_page_in_chapter)
            else -> resources.getQuantityString(R.plurals.pages_left_in_chapter, count, count)
        }
    }

    /** "Page 3 of 20", or "Pages 4–5 of 20" for a spread. */
    fun pagesLabel(pages: List<Int>? = null): String {
        val shown = pages ?: pagesShown
        if (shown.size > 1) return context.getString(R.string.reader_pages_of, shown.first() + 1, shown.last() + 1, pageCount)
        return context.getString(R.string.reader_page_of, (shown.firstOrNull() ?: page) + 1, pageCount)
    }

    val percentShown: String get() = Format.percent(fraction)

    /** Where the reader is, as TalkBack says it: the title, the page, how far through, and any pages left. */
    fun placeLabel(title: String?, pagesLeft: String? = null): String =
        listOfNotNull(title, pagesLabel(), percentShown, pagesLeft).joinToString(" · ")

    // Opening

    /** Loads again, as opening, Try Again and a connection coming back do. Closing the reader cancels it, so a download under way carries on as a Download. */
    fun reload() {
        loading?.cancel()
        loading = scope.launch { load() }
    }

    /** Downloads the File if it isn't on the device, then opens it where the reader left off, here or on another device. */
    private suspend fun load() {
        phase = ReaderModel.Phase.Loading
        attempt += 1
        downloadFraction = null
        placeWatch?.cancel()
        fileWatch?.cancel()
        source?.let { old ->
            old.close()
            closeLater(old.pages)
        }
        source = null
        waitingForConnection = false
        current()?.let { file = it }
        if (closed) return
        // The copy this open downloaded, which can go if it won't open, to be downloaded again on Try Again.
        var fetchedCopy: String? = null
        val local: File = try {
            val downloaded = session.downloads.localFile(fileId)
            if (downloaded != null) {
                downloaded
            } else if (shared.connection() != Connection.Online) {
                // Not on the device and no connection: say so at once, and open by itself once the connection is back.
                waitForConnection()
                return
            } else {
                // The pages are drawn from the whole File, so opening one downloads it, as a Download like any other.
                val current = attempt
                val fetched = session.downloads.fetchNow(fileId) { fraction ->
                    scope.launch { if (attempt == current) downloadFraction = fraction }
                }
                fetchedCopy = fetched.copy
                fetched.file
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            if (closed) return
            log("couldn't fetch the File: ${describe(error)}")
            if (shared.connection() != Connection.Online) {
                waitForConnection()
            } else {
                phase = ReaderModel.Phase.Failed(context.getString(R.string.reader_download_failed))
            }
            return
        }
        // A CBZ downloaded from a server that lists its pages apart from the
        // feed opens with the list fetched for it, fetched now when it has
        // none, as just after opening downloaded it.
        val listed = file.fileType == "cbz" && shared.connection() == Connection.Online
        if (listed) {
            try {
                session.pageLists.ensure(fileId)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't fetch the page list: ${describe(error)}")
            }
            if (closed) return
            current()?.let { file = it }
        }
        // A CBZ whose list of pages hasn't come yet, rather than one the
        // server found no pages in, opens once the connection that fetches it is back.
        if (file.fileType == "cbz" && !listed && file.pages.isEmpty() && session.pageLists.needs(fileId)) {
            waitForConnection(listingPages = true)
            // Back while the list was looked up: it opens again now, fetching the list.
            if (shared.connection() == Connection.Online) connectionChanged(Connection.Online)
            return
        }
        // Opened, and not yet the reader's: closed here when the open is cancelled, even once it's done.
        var held: PageImageSource? = null
        val opened = try {
            withContext(Dispatchers.IO) {
                val pages = PageImageSource.open(local, file.fileType, file.pages)
                held = pages
                try {
                    pages to pages.pageSizes()
                } catch (error: Exception) {
                    held = null
                    pages.close()
                    throw error
                }
            }
        } catch (error: CancellationException) {
            held?.let(::closeLater)
            throw error
        } catch (error: Exception) {
            if (closed) return
            log("couldn't open the File: ${describe(error)}")
            // Only the copy this open downloaded: a newer one a transfer put in
            // its place meanwhile stays, and so does one downloaded before,
            // whatever the error, since failing under memory pressure, say on
            // a plane, mustn't cost the only copy.
            val copy = fetchedCopy
            if (copy != null && PageCopies.removesCopy(error)) session.downloads.discard(fileId, copy)
            phase = ReaderModel.Phase.Failed(context.getString(R.string.reader_open_failed))
            return
        }
        val (pages, sizes) = opened
        if (closed) {
            pages.close()
            return
        }
        if (sizes.isEmpty()) {
            pages.close()
            phase = ReaderModel.Phase.Failed(context.getString(R.string.reader_no_pages))
            return
        }
        pageCount = sizes.size
        detectedFlow = PageLayout.detectedFlow(sizes)
        val bookId = file.book.id
        val ownDevice = session.account.deviceId
        val choice = try {
            session.store.read { db -> Triple(ebookOpening(db, fileId, ownDevice), serverPlace(db, fileId)?.occurredAt, pageFlow(db, bookId)) }
        } catch (error: CancellationException) {
            closeLater(pages)
            throw error
        } catch (error: Exception) {
            log("couldn't read where it opens: ${describe(error)}")
            null
        }
        if (closed) {
            pages.close()
            return
        }
        chosenFlow = choice?.third
        knownServerAt = choice?.second
        offer = choice?.first?.offer
        val start = askedPage?.coerceIn(0, pageCount - 1) ?: startPage(choice?.first)
        page = start
        pagesShown = listOf(start)
        entries = PageLayout.contents(shownChapters, pageCount)
        open(pages, sizes, chosenFlow ?: detectedFlow, start)
        logMemory("opened")
        watch()
    }

    /** Closes pages off the main thread, once any decode under way has let go of them. */
    private fun closeLater(pages: PageImageSource) {
        shared.appScope.launch(Dispatchers.IO) { pages.close() }
    }

    private fun open(pages: PageImageSource, sizes: List<PageSize>, flow: PageFlow, start: Int) {
        shownFlow = flow
        val opened = ImageSource(context, scope, pages, sizes, flow, rightToLeft, start)
        opened.delegate = this
        opened.chromeVisible = { chromeVisible }
        source = opened
    }

    private suspend fun current(): ReadingFile? = try {
        session.store.read { readingFile(it, fileId) }
    } catch (error: CancellationException) {
        throw error
    } catch (_: Exception) {
        null
    }

    /** No connection to open with: the reader says so, and opens once it's back. listingPages is a downloaded CBZ waiting for its list of pages, rather than a File not on the device. */
    private fun waitForConnection(listingPages: Boolean = false) {
        waitingForConnection = true
        val offline = shared.connection() == Connection.Offline
        val message = when {
            listingPages && offline -> R.string.comic_pages_offline
            listingPages -> R.string.comic_pages_unreachable
            offline -> R.string.book_offline
            else -> R.string.book_unreachable
        }
        phase = ReaderModel.Phase.Failed(context.getString(message))
    }

    /** The page a place opens at: its page, or the page its percentage lands on when it has none, as from a reader that saves only that. */
    private fun startPage(choice: PlaceRules.EbookChoice?): Int = when (val start = choice?.start) {
        is PlaceRules.EbookStart.Page -> start.page.toInt().coerceIn(0, pageCount - 1)
        is PlaceRules.EbookStart.Fraction -> PageLayout.page(start.fraction, pageCount)
        is PlaceRules.EbookStart.Cfi, null -> PageLayout.page(choice?.percentage ?: 0.0, pageCount)
    }

    // Moving

    fun go(entry: ContentsEntry) {
        val target = entries.firstOrNull { it.id == entry.id }?.page ?: return
        adjustments.end()
        jump(target)
    }

    /** Goes to page from the scrubber. A run of TalkBack's adjustments, each a few seconds from the last, is one jump. */
    fun goToPage(target: Int, adjusting: Boolean = false) {
        val now = System.currentTimeMillis()
        jump(target, recording = adjustments.starts(adjusting, now))
    }

    private fun jump(target: Int, recording: Boolean = true) {
        if (target == page) return
        if (recording) history = history.copy().also { it.recordJump(page.toString()) }
        source?.jump(target)
    }

    fun goBack() {
        val next = history.copy()
        val target = next.back(page.toString())?.toIntOrNull()
        history = next
        target ?: return
        adjustments.end()
        source?.jump(target)
    }

    fun goForward() {
        val next = history.copy()
        val target = next.forward(page.toString())?.toIntOrNull()
        history = next
        target ?: return
        adjustments.end()
        source?.jump(target)
    }

    fun turn(direction: TurnDirection) {
        source?.pager?.turn(direction)
    }

    private val touchExploring: Boolean
        get() = context.getSystemService(AccessibilityManager::class.java)?.isTouchExplorationEnabled == true

    fun acceptOffer() {
        val place = offer ?: return
        offer = null
        adjustments.end()
        scope.launch {
            try {
                session.store.resolveOffer(fileId)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't clear the offer: ${describe(error)}")
            }
        }
        jump(place.page?.toInt()?.coerceIn(0, pageCount - 1) ?: PageLayout.page(place.percentage, pageCount))
    }

    fun dismissOffer() {
        dismissedOffer = offer
        offer = null
        // Staying keeps this page for the next open, even with no turn of this device's to send.
        // Queued, so closing the reader and opening it again straight after keeps it.
        session.store.stayHereQueued(fileId, cfi = null, page = page.toLong(), percentage = fraction, at = nowSeconds()) { error ->
            log("couldn't keep the place: ${describe(error)}")
        }
    }

    // Settings

    /** Picks the flow for this Book, kept with it on the server, so it's the flow on the web and every device too. */
    fun choose(flow: PageFlow) {
        chosenFlow = flow
        shownFlow = flow
        // Queued, so closing the reader and opening it again straight after
        // keeps it; the sync it asks for sends it once it's written.
        session.store.choosePageFlow(flow, file.book.id, at = nowSeconds()) { error -> log("couldn't save the flow: ${describe(error)}") }
        requestSync()
        source?.apply(flow, rightToLeft)
    }

    var followReadingDirection: Boolean
        get() = settings.followReadingDirection
        set(value) {
            settings = settings.copy(followReadingDirection = value)
            settings.save(shared.settings)
            source?.apply(flow, rightToLeft)
        }

    // The app's life

    fun background() {
        noteReaderPlace()
        tracker.background()
    }

    fun foreground() {
        tracker.foreground()
    }

    /** The connection came back: a File that couldn't open for want of it opens now. */
    fun connectionChanged(connection: Connection) {
        if (connection != Connection.Online || !waitingForConnection || closed) return
        waitingForConnection = false
        reload()
    }

    fun close() {
        noteReaderPlace()
        if (!closed) session.downloads.released(fileId)
        closed = true
        context.unregisterComponentCallbacks(memory)
        loading?.cancel()
        turnWait?.cancel()
        tracker.close()
        placeWatch?.cancel()
        fileWatch?.cancel()
        logMemory("closed")
        val closing = source
        source = null
        // The decodes under way stop with the scope; the File closes once they have.
        scope.cancel()
        closing?.close()
        closing?.pages?.let(::closeLater)
    }

    /** Keeps the chapter and pages left for the Book's page. */
    private fun noteReaderPlace() {
        if (phase != ReaderModel.Phase.Reading) return
        val chapter = chapterTitle
        val left = pageCount - 1 - page
        val at = fraction
        shared.appScope.launch {
            try {
                session.store.noteReaderPlace(fileId, chapter, left, at)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't note the place for the Book's page: ${describe(error)}")
            }
        }
    }

    // Following the catalog

    private fun watch() {
        placeWatch = scope.launch {
            session.store.observe { db -> serverPlace(db, fileId) }.distinctUntilChanged().collect(::serverPlaceChanged)
        }
        // A File removed from the user's Libraries closes the reader.
        fileWatch = scope.launch {
            session.store.observe { db -> readingFile(db, fileId) }.distinctUntilChanged().collect { updated ->
                if (updated == null) {
                    onGone()
                } else if (updated.chapters != shownChapters) {
                    shownChapters = updated.chapters
                    entries = PageLayout.contents(updated.chapters, pageCount)
                }
            }
        }
    }

    private fun serverPlaceChanged(place: ServerPlace?) {
        if (place == null || place.isSameMove(dismissedOffer)) return
        if (place.isSameMove(offer)) {
            if (place != offer) offer = place
            return
        }
        PlaceRules.offerWhileReading(
            place, PlaceRules.EbookPlace(null, fraction), page = page.toLong(), known = knownServerAt, ownDeviceId = session.account.deviceId,
        )?.let { offer = it }
    }

    // ImageSourceDelegate

    private fun place(page: Int): ReadingPlace = ReadingPlace(
        ReadingPlace.Locator.Page(page.toLong()), PageLayout.fraction(page, pageCount), atEnd = page == pageCount - 1,
        screen = source?.screen ?: page.toString(),
    )

    override fun imageSourceShowed(page: Int) {
        this.page = page
        pagesShown = source?.pagesShown ?: listOf(page)
        if (phase == ReaderModel.Phase.Reading) return
        phase = ReaderModel.Phase.Reading
        // Where it opened isn't reading, whether at the place or at a page
        // tapped in the File's grid. Reading on from there is: the first turn
        // moves the place, and starts a Read-through.
        tracker.opened(place(page))
    }

    override fun imageSourceMoved(page: Int) {
        this.page = page
        pagesShown = source?.pagesShown ?: listOf(page)
        if (phase != ReaderModel.Phase.Reading) return
        val place = place(page)
        tracker.moved(place)
        if (place.atEnd && !readToEnd) {
            readToEnd = true
            // The pages are read from the File as they show, so it goes once the reader closes, or at the next launch.
            session.downloads.finished(fileId, holding = true)
        } else if (!place.atEnd && readToEnd) {
            // Back from the end, which undoes an automatic finish.
            readToEnd = false
            session.downloads.unfinished(fileId)
        }
    }

    override fun imageSourceLaidOut() {
        page = source?.currentPage ?: page
        pagesShown = source?.pagesShown ?: listOf(page)
    }

    override fun imageSourceWaiting(waiting: Boolean) {
        turnWait?.cancel()
        if (!waiting) {
            turnWaiting = false
            return
        }
        // Not for a page that lands in a moment, so quick turns don't flicker.
        turnWait = scope.launch {
            delay(300)
            turnWaiting = true
        }
    }

    override fun imageSourceSawInput() = tracker.input()

    override fun imageSourceTurning() {
        // With TalkBack the bars stay: hiding them on every turn would move them out from under its focus.
        if (!touchExploring) chromeVisible = false
    }

    override fun imageSourceToggleChrome() {
        chromeVisible = !chromeVisible
    }

    // Diagnostics

    /** The app's memory as a File opens and closes and when memory runs low, since a large scan is where memory runs out. */
    private fun logMemory(event: String) {
        val runtime = Runtime.getRuntime()
        val heap = (runtime.totalMemory() - runtime.freeMemory()) / (1024 * 1024)
        val native = android.os.Debug.getNativeHeapAllocatedSize() / (1024 * 1024)
        log("$event, ${file.fileType}, ${file.sizeBytes / 1024} KB; app heap $heap MB, native $native MB")
    }

    private fun log(message: String) = shared.log("file $fileId: $message")
}
