package com.shishobooks.shisho.reader

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.RectF
import android.util.Base64
import android.view.accessibility.AccessibilityManager
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.font.FontFamily
import androidx.core.graphics.createBitmap
import androidx.core.net.toUri
import com.shishobooks.shisho.AccountSession
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.AdjustmentRun
import com.shishobooks.shisho.core.Connection
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.LocationHistory
import com.shishobooks.shisho.core.PageLocation
import com.shishobooks.shisho.core.PagesLeft
import com.shishobooks.shisho.core.PlaceRules
import com.shishobooks.shisho.core.ReaderChapter
import com.shishobooks.shisho.core.ReaderProgress
import com.shishobooks.shisho.core.ReaderSearch
import com.shishobooks.shisho.core.ReaderSettings
import com.shishobooks.shisho.core.ReadingFile
import com.shishobooks.shisho.core.ReadingPlace
import com.shishobooks.shisho.core.ReadingTracker
import com.shishobooks.shisho.core.ServerPlace
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.TurnDirection
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.ebookOpening
import com.shishobooks.shisho.core.noteReaderPlace
import com.shishobooks.shisho.core.nowSeconds
import com.shishobooks.shisho.core.readingFile
import com.shishobooks.shisho.core.resolveOffer
import com.shishobooks.shisho.core.serverPlace
import com.shishobooks.shisho.core.stayHere
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.IOException
import java.io.RandomAccessFile
import java.util.UUID
import kotlin.math.roundToInt

/** What every reader shares: the app's context, where settings are kept, the imported fonts, the booted pages, and the log. */
class ReaderShared(
    val context: Context,
    val settings: Settings,
    val fonts: ImportedFontStore,
    val pages: ReaderPagePool,
    /** The app's connection to the server now. */
    val connection: () -> Connection,
    /** The app's own, for work that outlives a reader, as its last saves do. */
    val appScope: CoroutineScope,
    val log: (String) -> Unit,
)

/** An entry in the reader's table of contents. */
data class ContentsEntry(
    val id: Int,
    val title: String,
    val depth: Int,
    /** Where it goes, or null for a heading, or a chapter this copy of the book doesn't have. */
    val target: ReaderTarget? = null,
    /** Where it starts along the book, from 0 to 1, once known. */
    val position: Double? = null,
)

/** An image from the book, shown on its own to zoom into. */
class OpenImage(val bitmap: Bitmap) {
    val id: String = UUID.randomUUID().toString()
}

/** A footnote shown in a card beside its reference. */
data class OpenNote(
    val paragraphs: List<String>,
    /** The reference's box, in the pager's pixels. */
    val rect: RectF,
    val href: String,
    /** The book's font around the reference, or the one chosen in the settings. */
    val font: FontFamily,
    /** The text's size in CSS pixels: 90% of the reader's font size. */
    val size: Double,
    /** The line height, as a multiple of the text's size. */
    val lineHeight: Double?,
    val id: String = UUID.randomUUID().toString(),
)

/** A pull past a section's end or start: which way, how far toward letting go bringing the section beside in, and the chapter there. */
data class ReaderPull(val direction: TurnDirection, val progress: Double, val chapter: String?)

/** Pages left in the chapter, null before the contents know where it ends, and in the book. */
data class PagesLeftCount(val chapter: Int?, val book: Int?)

/**
 * One open Reflowable File: the pages, where the reader is, and what's
 * recorded as they read. It lives on the main thread.
 */
class ReaderModel(
    val file: ReadingFile,
    private val session: AccountSession,
    private val shared: ReaderShared,
    requestSync: () -> Unit,
    /** Asks the app to close the reader, as when the File is gone. */
    private val onGone: () -> Unit,
) : FoliateSourceDelegate, ReaderSearch.Engine {
    sealed interface Phase {
        data object Loading : Phase

        data object Reading : Phase

        data class Failed(val message: String) : Phase
    }

    private val scope = MainScope()
    private val context get() = shared.context

    /** The fonts imported from the device, for the settings' font list. */
    val fontStore: ImportedFontStore get() = shared.fonts

    var phase: Phase by mutableStateOf(Phase.Loading)
        private set
    var chromeVisible by mutableStateOf(true)
    var fraction by mutableStateOf(0.0)
        private set

    /** Where the page showing starts, which names its chapter. */
    private var pageStart by mutableStateOf<Double?>(null)

    /** The section showing and the page in it, for pages left. */
    private var pageSection by mutableStateOf<PageLocation.SectionPlace?>(null)

    /** The page in the section the next chapter starts on, when it does. */
    private var nextChapter by mutableStateOf<PageLocation.NextChapter?>(null)

    /** Each section shown, by index: its pages and share of the book, for estimating pages past the one showing. */
    private val seenSections = mutableMapOf<Int, PagesLeft.Seen>()

    var contents: List<ContentsEntry> by mutableStateOf(entries(file.chapters))
        private set

    /** Where the chapters start along the book, one per point the scrubber can show: a table of contents can run to thousands of entries. */
    var marks: List<Double> by mutableStateOf(emptyList())
        private set

    /** The placed chapters' starts in order along the book, so the chapter showing is found by halving. */
    private var starts: List<Pair<Double, Int>> by mutableStateOf(emptyList())

    var note: OpenNote? by mutableStateOf(null)
        private set

    /** An image open on its own, to zoom into. */
    var image: OpenImage? by mutableStateOf(null)

    /** Scrolled, a pull past a section's end or start under way. */
    var pull: ReaderPull? by mutableStateOf(null)
        private set

    /** A page turn has waited a moment for its page to be laid out: shown, so the page doesn't look frozen. */
    var turnWaiting by mutableStateOf(false)
        private set
    private var turnWait: Job? = null

    /** Another device's place, offered without jumping. */
    var offer: ServerPlace? by mutableStateOf(null)
        private set

    var settings: ReaderSettings by mutableStateOf(ReaderSettings.load(shared.settings))
        private set

    /** Search inside the Book. */
    val search = ReaderSearch(this, scope)

    /** How the readout shows progress, kept for every reader. */
    var progress by mutableStateOf(ReaderProgress.load(shared.settings))
        private set

    /** A tap on the readout. */
    fun stepProgress() = keep(progress.tapped(countsBoth))

    /** A tap on the bar's pages left, which count the chapter's or the book's. */
    fun togglePagesLeftInBook() = keep(progress.copy(inBook = !progress.inBook))

    private fun keep(changed: ReaderProgress) {
        progress = changed
        changed.save(shared.settings)
    }

    /** The reader screen's keyboard shortcuts, which the activity hands each key press first. */
    var onKey: ((android.view.KeyEvent) -> Boolean)? = null

    /** How far the File's download has got while it opens, from 0 to 1, or null while nothing is known. */
    var downloadFraction: Double? by mutableStateOf(null)
        private set
    private var attempt = 0

    var source: FoliateSource? by mutableStateOf(null)
        private set
    private val tracker = ReadingTracker(file.fileId, session.store, shared.appScope, log = shared.log, requestSync = requestSync)
    private var location: PageLocation? = null

    /** When the server's place was from that the reader last knew of: a later one from another device is offered. */
    private var knownServerAt: Double? = null
    private var dismissedOffer: ServerPlace? = null

    /**
     * The place the reader was sent to, opening the book or from the offer,
     * until they move: the page the jump lands on saves it as that place
     * when it holds it (PlaceRules.arrived), and another device's place
     * there isn't offered (PlaceRules.offerWhileReading).
     */
    private var arrivingAt: String? = null
    private var placeWatch: Job? = null
    private var fileWatch: Job? = null

    /** Shisho's chapters as the contents last showed them. */
    private var shownChapters: List<ReaderChapter> = file.chapters

    /** The contents are Shisho's chapters rather than the book's own. */
    private var chaptersFromShisho = false

    /** The reader closed, so a load still running stops where it is. */
    private var closed = false
    private var loading: Job? = null

    /** The book couldn't open for want of a connection: it opens once the connection is back. */
    private var waitingForConnection = false

    /** A page at the end showed, which finishes the Read-through. */
    private var readToEnd = false

    /** The copy this open downloaded, which can go if it won't open, to be downloaded again on Try Again. */
    private var fetchedCopy: String? = null

    init {
        indexStarts()
        reload()
        // A footnote's card in a serif is set in Tinos, as the page is.
        scope.launch { NoteFont.readStandard(context) }
    }

    /** The chapter the reader is in: the last one starting at or before the place. */
    val chapterTitle: String? get() = currentEntry?.title

    /** What the readout names. An ebook's contents are placed just after its first page shows. */
    val readoutTitle: String? get() = ReaderProgress.title(chapterTitle, file.book.title, chaptersKnown)

    /** Whether the page is in a chapter, and which, is known. */
    private val chaptersKnown: Boolean get() = contents.isEmpty() || contentsPlaced

    /** Pages left are known for the chapter and the book, so the readout can count either. */
    val countsBoth: Boolean get() = pagesLeft?.let { it.chapter != null && it.book != null } ?: false

    /** The page has said where the contents' chapters start. */
    private var contentsPlaced by mutableStateOf(false)

    /** The table of contents' entry for the chapter the reader is in. */
    val currentEntry: ContentsEntry? get() = start(pageStart ?: fraction)?.let { contents[starts[it].second] }

    /** Pages left in the chapter and in the book, or null scrolled. The book's are null before a section has measured how long its pages are. */
    val pagesLeft: PagesLeftCount?
        get() {
            val place = pageSection ?: return null
            val section = PagesLeft.Section(place.from, place.to, place.page, place.pages)
            // A fixed-layout book's one-page sections measure it; a reflowable one's don't.
            val reflowable = source?.fixedLayout != true
            val rate = PagesLeft.pagesPerShare(seenSections.values.toList(), reflowable)
            // Where the page knows the next chapter's page, it counts to it
            // exactly: a chapter's share of the text misplaces its end among
            // pages that are photos.
            // On a page before the first chapter there's no chapter to count,
            // though the next one's page is known.
            val inNoChapter = chaptersKnown && currentEntry == null
            val chapter = if (inNoChapter) {
                null
            } else {
                nextChapter?.let { PagesLeft.countToChapter(section, it.page, it.atTop) }
                    ?: chapterEnd?.let { PagesLeft.count(section, it, rate, reflowable) }
            }
            return PagesLeftCount(chapter, PagesLeft.count(section, 1.0, rate, reflowable))
        }

    private fun noteSection(location: PageLocation) {
        val index = location.index ?: return
        val section = location.section ?: return
        if (section.to > section.from) seenSections[index] = PagesLeft.Seen(section.pages, section.to - section.from)
    }

    /** Where the reader is, as the bar and the readout both tell TalkBack: the chapter, or what the readout names instead, pages left, and how far through. */
    fun placeLabel(title: String?, percent: String, pagesLeft: String?): String = (listOfNotNull(title, pagesLeft) + percent).joinToString(" · ")

    /** Pages left in the chapter, or the book, as the bar and readout say it. Scrolled there are no pages. */
    fun pagesLeftLabel(inBook: Boolean): String? {
        val left = pagesLeft ?: return null
        val resources = context.resources
        // Each stands in for the other while it isn't known.
        val book = left.book
        if (book != null && (inBook || left.chapter == null)) {
            return if (book == 0) {
                resources.getString(R.string.last_page_in_book)
            } else {
                resources.getQuantityString(R.plurals.pages_left_in_book, book, book)
            }
        }
        val chapter = left.chapter ?: return null
        return if (chapter == 0) resources.getString(R.string.last_page_in_chapter) else resources.getQuantityString(R.plurals.pages_left_in_chapter, chapter, chapter)
    }

    /** Where the chapter showing ends: where the next one starts, or the end of the book. */
    private val chapterEnd: Double?
        get() {
            val current = start(pageStart ?: fraction) ?: return null
            return if (current + 1 < starts.size) starts[current + 1].first else 1.0
        }

    private fun indexStarts() {
        starts = contents.mapIndexedNotNull { index, entry -> entry.position?.let { it to index } }
            .sortedWith(compareBy({ it.first }, { it.second }))
        val seen = mutableSetOf<Int>()
        marks = starts.mapNotNull { (position, _) -> position.takeIf { seen.add((position * 2000).roundToInt()) } }
    }

    private fun placeContents(entries: List<ContentsEntry>, placed: Boolean = false) {
        contentsPlaced = placed
        contents = entries
        indexStarts()
    }

    /** The last placed start at or before place, as an index into starts. */
    private fun start(place: Double): Int? {
        var low = 0
        var high = starts.size
        while (low < high) {
            val middle = (low + high) / 2
            if (starts[middle].first <= place + 0.0001) low = middle + 1 else high = middle
        }
        return if (low > 0) low - 1 else null
    }

    /** The chapter at fraction of the way through, as the scrubber's label names where it would go. */
    fun chapterTitle(at: Double): String? = start(at)?.let { contents[starts[it].second].title }

    // Opening

    /**
     * Loads again, as opening, Try Again, and a connection coming back do.
     * Closing the reader cancels it, so a download under way carries on as
     * a Download (DownloadManager.fetchNow).
     */
    fun reload() {
        loading?.cancel()
        loading = scope.launch { load() }
    }

    /** Fetches the File if it isn't on the device, then opens it where the reader left off, here or on another device. */
    private suspend fun load() {
        phase = Phase.Loading
        attempt += 1
        downloadFraction = null
        // Try Again opens new pages, with no search running in them.
        search.close()
        source?.close()
        source = null
        placeWatch?.cancel()
        fileWatch?.cancel()
        waitingForConnection = false
        fetchedCopy = null
        val bookFile = try {
            val downloaded = session.downloads.localFile(file.fileId)
            if (downloaded != null) {
                downloaded
            } else if (shared.connection() != Connection.Online) {
                // Not on the device and no connection: say so at once, and
                // open by itself once the connection is back.
                waitingForConnection = true
                phase = Phase.Failed(connectionMessage())
                return
            } else {
                // The reader needs all of a book before it can show a page,
                // so opening one downloads it, as a Download like any other.
                val current = attempt
                val fetched = session.downloads.fetchNow(file.fileId) { fraction ->
                    scope.launch { if (attempt == current) downloadFraction = fraction }
                }
                // One a transfer finished meanwhile is a Download like any other, kept if it won't open.
                fetchedCopy = fetched.copy
                fetched.file
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            if (closed) return
            log("couldn't fetch the File: ${describe(error)}")
            if (shared.connection() != Connection.Online) {
                waitingForConnection = true
                phase = Phase.Failed(connectionMessage())
            } else {
                phase = Phase.Failed(context.getString(R.string.reader_download_failed))
            }
            return
        }
        val ownDevice = session.account.deviceId
        val choice = try {
            session.store.read { db -> ebookOpening(db, file.fileId, ownDevice) to serverPlace(db, file.fileId)?.occurredAt }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't read where it opens: ${describe(error)}")
            null
        }
        if (closed) return
        knownServerAt = choice?.second
        offer = choice?.first?.offer
        val start = when (val at = choice?.first?.start) {
            is PlaceRules.EbookStart.Cfi -> ReaderTarget.Cfi(at.cfi)
            is PlaceRules.EbookStart.Fraction -> ReaderTarget.Fraction(at.fraction)
            // A page is a Page-based File's place, never a Reflowable one's.
            is PlaceRules.EbookStart.Page -> ReaderTarget.Fraction(choice.first.percentage)
            null -> null
        }
        val fallback = choice?.first?.takeIf { it.start != null }?.percentage
        // Opened once, so a sync replacing or removing the File while it's
        // open leaves the reader reading the one it opened.
        val book = try {
            RandomAccessFile(bookFile, "r").channel
        } catch (error: IOException) {
            log("couldn't open the File: ${describe(error)}")
            phase = Phase.Failed(context.getString(R.string.reader_download_failed))
            return
        }
        val opened = FoliateSource(context, book, file.fileType, settings, shared.pages.take(), shared.fonts, file.language, ::log)
        opened.delegate = this
        source = opened
        // An EPUB with no chapters in Shisho, as when the scan couldn't read
        // its navigation, uses the book's own table of contents.
        chaptersFromShisho = file.usesShishoChapters && shownChapters.isNotEmpty()
        if (start is ReaderTarget.Cfi) arrivingAt = start.value
        opened.open(start, fallback, if (chaptersFromShisho) shownChapters else null)
        logMemory("opened")
        watch()
    }

    private fun connectionMessage(): String =
        context.getString(if (shared.connection() == Connection.Offline) R.string.book_offline else R.string.book_unreachable)

    // Moving

    fun go(entry: ContentsEntry) {
        val target = entry.target ?: return
        recordJump()
        hideChromeToRead()
        source?.jump(target)
    }

    /**
     * After a jump from a sheet, the page shows clear of the bars, which
     * would otherwise cover its first and last lines. With TalkBack they
     * stay, as on a turn, so they don't move out from under its focus.
     */
    fun hideChromeToRead() {
        if (!touchExploring) chromeVisible = false
    }

    private val touchExploring: Boolean
        get() = context.getSystemService(AccessibilityManager::class.java)?.isTouchExplorationEnabled == true

    // Back and forward

    /** The places jumps left from (LocationHistory). It's replaced, never changed, so the buttons follow it. */
    var history: LocationHistory by mutableStateOf(LocationHistory())
        private set

    /**
     * The history before the jump under way, and where it left from: a jump
     * that lands where it left records nothing, as the web reader's rules
     * have it (app/libraries/locationHistory.ts).
     */
    private var unmovedCheck: Pair<LocationHistory, String>? = null
    private val adjustments = AdjustmentRun()

    /**
     * Notes where the reader is before a jump, so they can come back. A jump
     * made before the last one lands records nothing. Jumps in one group,
     * as one search's results, record only the first that moves.
     */
    private fun recordJump(group: Int? = null) {
        // Any jump ends a run of the scrubber's adjustments; one of those sets it again after.
        adjustments.end()
        arrivingAt = null
        if (source?.isJumping == true) return
        val cfi = location?.cfi ?: return
        unmovedCheck = history to cfi
        history = history.copy().also { it.recordJump(cfi, group) }
    }

    override fun foliateJumpLanded() {
        val check = unmovedCheck ?: return
        unmovedCheck = null
        // The same CFI: the same page when paginated, so nothing moved.
        if (location?.cfi == check.second) history = check.first
    }

    /** Back to where the reader was before the last jump. Not while a jump is landing. */
    fun goBack() {
        if (source?.isJumping == true) return
        val cfi = location?.cfi ?: return
        val next = history.copy()
        val target = next.back(cfi)
        history = next
        if (target == null) return
        adjustments.end()
        arrivingAt = null
        unmovedCheck = null
        source?.jump(ReaderTarget.Cfi(target))
    }

    /** Forward to where the reader was when they went back. */
    fun goForward() {
        if (source?.isJumping == true) return
        val cfi = location?.cfi ?: return
        val next = history.copy()
        val target = next.forward(cfi)
        history = next
        if (target == null) return
        adjustments.end()
        arrivingAt = null
        unmovedCheck = null
        source?.jump(ReaderTarget.Cfi(target))
    }

    override fun foliatePull(direction: TurnDirection?, progress: Double, destination: Double?) {
        val wasArmed = (pull?.progress ?: 0.0) >= 1
        pull = direction?.let { ReaderPull(it, progress, destination?.let(::chapterTitle)) }
        // A tick when letting go would turn, as a pull to refresh gives.
        if (!wasArmed && progress >= 1 && direction != null) source?.pager?.performHapticFeedback(if (android.os.Build.VERSION.SDK_INT >= 30) android.view.HapticFeedbackConstants.CONFIRM else android.view.HapticFeedbackConstants.VIRTUAL_KEY)
    }

    override fun foliateImage(dataUrl: String) {
        scope.launch {
            val bitmap = withContext(Dispatchers.Default) { decodeImage(dataUrl) }
            if (!closed && bitmap != null) image = OpenImage(bitmap)
        }
    }

    override fun foliateFollowLink(href: String) {
        recordJump()
        source?.jump(ReaderTarget.Href(href))
    }

    /**
     * Goes to fraction of the way through, from the scrubber. A run of
     * TalkBack's adjustments, each a few seconds from the last, is one jump,
     * so going back returns to where the run started.
     */
    fun goToFraction(value: Double, adjusting: Boolean = false) {
        val now = System.currentTimeMillis()
        if (adjustments.starts(adjusting, now)) {
            recordJump()
            // Recording a jump ends any run, so this adjustment starts it again.
            if (adjusting) adjustments.starts(adjusting = true, now = now)
        }
        source?.jump(ReaderTarget.Fraction(value))
    }

    fun turn(direction: TurnDirection) {
        source?.pager?.turn(direction)
    }

    fun goToNote() {
        val open = note ?: return
        note = null
        recordJump()
        source?.jump(ReaderTarget.Href(open.href))
    }

    fun closeNote() {
        note = null
    }

    fun acceptOffer() {
        val place = offer ?: return
        offer = null
        resolveOffer()
        recordJump()
        arrivingAt = place.cfi
        source?.jump(place.cfi?.let(ReaderTarget::Cfi) ?: ReaderTarget.Fraction(place.percentage), place.percentage)
    }

    fun dismissOffer() {
        dismissedOffer = offer
        offer = null
        // Staying keeps this place for the next open, even with no turn of this device's to send.
        val cfi = location?.cfi
        val here = fraction
        scope.launch {
            try {
                if (cfi != null) session.store.stayHere(file.fileId, cfi, percentage = here, at = nowSeconds()) else session.store.resolveOffer(file.fileId)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't keep the place: ${describe(error)}")
            }
        }
    }

    private fun resolveOffer() {
        scope.launch {
            try {
                session.store.resolveOffer(file.fileId)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't clear the offer: ${describe(error)}")
            }
        }
    }

    // Settings

    /** Changes the settings, keeping them, and restyles the pages when they look different. */
    fun changeSettings(change: (ReaderSettings) -> ReaderSettings) {
        val old = settings
        val next = change(old)
        if (next == old) return
        settings = next
        next.save(shared.settings)
        if (next.restyles(old, shared.fonts.fonts.value, ReaderAssets.ORIGIN)) source?.apply(next)
    }

    /** The app's appearance, which the System theme follows. */
    fun appDarkChanged(dark: Boolean) {
        if (settings.appDark == dark) return
        val old = settings
        settings = old.copy(appDark = dark)
        if (settings.restyles(old, shared.fonts.fonts.value, ReaderAssets.ORIGIN)) source?.apply(settings)
    }

    /** A font was removed: one chosen goes back to the book's, and the pages forget it. */
    fun fontRemoved(font: com.shishobooks.shisho.core.ReaderFont) {
        NoteFont.forget(font)
        if (settings.font == font) changeSettings { it.copy(font = com.shishobooks.shisho.core.ReaderFont.Book) }
    }

    // Search

    override fun startSearch(query: String): Int? = source?.search(query)

    override fun cancelSearch() {
        source?.cancelSearch()
    }

    override fun markResult(cfi: String?) {
        source?.markResult(cfi)
    }

    override fun goToResult(cfi: String, group: Int) {
        recordJump(group)
        source?.jump(ReaderTarget.Cfi(cfi))
    }

    override fun foliateSearchResults(results: List<PageMessage.SearchResult>, token: Int) {
        search.received(results.map { ReaderSearch.Result(it.cfi, it.pre, it.match, it.post, it.chapter) }, token)
    }

    override fun foliateSearchDone(token: Int) = search.finished(token)

    override fun foliateSearchInterrupted(token: Int) = search.interrupted(token)

    // The app's life

    fun background() {
        noteReaderPlace()
        tracker.background()
    }

    fun foreground() {
        tracker.foreground()
    }

    /** The connection came back: a book that couldn't open for want of it opens now. */
    fun connectionChanged(connection: Connection) {
        if (connection != Connection.Online || !waitingForConnection || closed) return
        waitingForConnection = false
        reload()
    }

    fun close() {
        noteReaderPlace()
        if (!closed) session.downloads.released(file.fileId)
        closed = true
        loading?.cancel()
        turnWait?.cancel()
        tracker.close()
        placeWatch?.cancel()
        fileWatch?.cancel()
        search.close()
        source?.close()
        source = null
        image = null
        logMemory("closed")
        scope.cancel()
    }

    // Following the catalog

    /**
     * Follows the File in the catalog: chapter edits show at once, and a
     * place another device synced while reading is offered, never jumped to.
     */
    private fun watch() {
        val fileId = file.fileId
        placeWatch = scope.launch {
            session.store.observe { db -> serverPlace(db, fileId) }.distinctUntilChanged().collect(::serverPlaceChanged)
        }
        // A File removed from the user's Libraries closes the reader, as it closes the player.
        fileWatch = scope.launch {
            session.store.observe { db -> readingFile(db, fileId) }.distinctUntilChanged().collect { updated ->
                if (updated == null) onGone() else chaptersChanged(updated.chapters)
            }
        }
    }

    private fun serverPlaceChanged(place: ServerPlace?) {
        if (place == null || place.isSameMove(dismissedOffer)) return
        // A renamed Device sends its place again: the offer shown takes the new name.
        if (place.isSameMove(offer)) {
            if (place != offer) offer = place
            return
        }
        val here = PlaceRules.EbookPlace(location?.cfi, location?.fraction ?: fraction)
        PlaceRules.offerWhileReading(place, here, sentTo = arrivingAt, known = knownServerAt, ownDeviceId = session.account.deviceId)
            ?.let { offer = it }
    }

    private fun chaptersChanged(chapters: List<ReaderChapter>) {
        if (!chaptersFromShisho || chapters == shownChapters) return
        shownChapters = chapters
        placeContents(entries(chapters))
        // It may be gone, or another chapter now, and the page tells again
        // only as it moves.
        nextChapter = null
        source?.updateChapters(chapters)
    }

    // FoliateSourceDelegate

    override fun foliateOpened(toc: List<PageMessage.TocItem>) {
        if (!chaptersFromShisho) placeContents(toc.mapIndexed { index, item -> ContentsEntry(index, item.label, item.depth) })
    }

    override fun foliateShowed(location: PageLocation) {
        this.location = location
        fraction = location.fraction ?: 0.0
        place(location)
        // A page reopened after its renderer ended shows the place again; the session goes on.
        if (phase == Phase.Reading) return
        phase = Phase.Reading
        tracker.opened(ReadingPlace.of(location))
    }

    override fun foliateMoved(location: PageLocation) {
        this.location = location
        place(location)
        fraction = location.fraction ?: fraction
        tracker.moved(ReadingPlace.of(arrival(location)))
        if (location.atEnd == true && !readToEnd) {
            readToEnd = true
            // The pages read the file as they open, so it goes once the reader closes, or at the next launch.
            session.downloads.finished(file.fileId, holding = true)
        } else if (location.atEnd != true && readToEnd) {
            // Back from the end, which undoes an automatic finish.
            readToEnd = false
            session.downloads.unfinished(file.fileId)
        }
    }

    /** Notes where the page is; laidOutAgain when the page stayed put, which keeps the start known before. */
    private fun place(location: PageLocation, laidOutAgain: Boolean = false) {
        pageStart = location.pageStart(pageStart, laidOutAgain)
        pageSection = location.section
        nextChapter = location.nextChapter
        noteSection(location)
    }

    /**
     * location as the tracker saves it: the page a jump lands on as the place
     * the reader was sent to, when it holds it. The reader's own first move
     * ends the arrival, so the place saved is where they've moved to.
     */
    private fun arrival(location: PageLocation): PageLocation {
        val target = arrivingAt ?: return location
        if (source?.isJumping != true) {
            arrivingAt = null
            return location
        }
        val place = PlaceRules.arrived(location.cfi, target) ?: return location
        return location.copy(cfi = place)
    }

    override fun foliateLaidOut(location: PageLocation) {
        if (phase != Phase.Reading) return
        this.location = location
        place(location, laidOutAgain = true)
        fraction = location.fraction ?: fraction
    }

    override fun foliateContents(entries: List<PageMessage.ContentsEntry>) {
        if (entries.size != contents.size) return
        placeContents(
            contents.mapIndexed { index, entry -> entry.copy(target = entries[index].target?.let(ReaderTarget::Href), position = entries[index].position) },
            placed = true,
        )
    }

    override fun foliateNote(paragraphs: List<String>, rect: RectF, href: String, fontFamily: String, lineHeight: Double?) {
        // A chosen font replaces the book's in the note as on the page. One
        // not read yet comes in once it is, if the note still shows: it opens
        // at once, where the page is now.
        val font = settings.font
        val book = NoteFont.resolve(fontFamily)
        // The reader's line spacing, as the web's popover takes it, rather than whatever the book sets around the reference.
        val opened = OpenNote(paragraphs, rect, href, NoteFont.cached(font) ?: book, NoteFont.size(settings.size), settings.lineSpacing)
        note = opened
        if (NoteFont.isRead(font)) return
        scope.launch {
            val chosen = NoteFont.chosen(font, context, shared.fonts) ?: return@launch
            if (note === opened) note = opened.copy(font = chosen)
        }
    }

    override fun foliateWaiting(waiting: Boolean) {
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

    override fun foliateExternalLink(url: String) {
        try {
            context.startActivity(Intent(Intent.ACTION_VIEW, url.toUri()).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (_: ActivityNotFoundException) {
            log("no app opens a link")
        }
    }

    override fun foliateFailed(byBook: Boolean) {
        if (phase != Phase.Loading && source == null) return
        // A copy this open just downloaded that won't open is downloaded
        // again on Try Again. One downloaded before stays: a page that fails
        // under memory pressure, say on a plane, mustn't cost the only copy.
        // Nor does a WebView that can't run the reader, which no copy fixes.
        val copy = fetchedCopy
        if (byBook && phase == Phase.Loading && copy != null) session.downloads.discard(file.fileId, copy)
        phase = Phase.Failed(context.getString(R.string.reader_open_failed))
        // The session ends with the page; time on the error screen isn't reading.
        tracker.close()
        // Its WebViews may have lost their renderer, which leaves them
        // unusable: let them go, after the callback that said so returns.
        val failed = source ?: return
        source = null
        search.close()
        failed.delegate = null
        // On the app's scope, which closing the reader meanwhile can't cancel.
        shared.appScope.launch { failed.close() }
    }

    override fun foliateSawInput() = tracker.input()

    override fun foliateTurning() {
        // With TalkBack the bars stay: hiding them on every turn would move them out from under its focus.
        if (!touchExploring) chromeVisible = false
    }

    override fun foliateToggleChrome() {
        chromeVisible = !chromeVisible
    }

    override val foliateChromeVisible: Boolean get() = chromeVisible

    /** Keeps the chapter and pages left for the Book's page, which can't work them out without the book. */
    private fun noteReaderPlace() {
        if (phase != Phase.Reading || location == null) return
        val chapter = chapterTitle
        val left = pagesLeft?.book
        val at = fraction
        // On the app's scope, so it lands after the reader closes.
        session.store.let { store ->
            shared.appScope.launch {
                try {
                    store.noteReaderPlace(file.fileId, chapter, left, at)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    log("couldn't note the place for the Book's page: ${describe(error)}")
                }
            }
        }
    }

    // Diagnostics

    /**
     * Three WebViews each read the book (ADR 0026), so the log notes the
     * book's size and the app's memory as a book opens and closes. The
     * WebViews' own memory is in their renderer, which the app can't
     * measure; when Android ends it, FoliateSource logs it.
     */
    private fun logMemory(event: String) {
        val runtime = Runtime.getRuntime()
        val used = (runtime.totalMemory() - runtime.freeMemory()) / (1024 * 1024)
        log("$event, ${file.fileType}, ${file.sizeBytes / 1024} KB; app heap $used MB")
    }

    private fun log(message: String) = shared.log("file ${file.fileId}: $message")

    companion object {
        private fun entries(chapters: List<ReaderChapter>): List<ContentsEntry> =
            chapters.mapIndexed { index, chapter -> ContentsEntry(index, chapter.title, chapter.depth) }

        /** The longest side, in pixels, an image opens at: room to zoom without holding a huge map's every pixel. */
        const val LARGEST_IMAGE_SIDE = 3000

        fun decodeImage(dataUrl: String): Bitmap? = decodeScaled(dataUrl)?.let(::onWhite)

        /** A picture with see-through parts on white, as the page draws it, so black line art shows on the viewer's black. */
        private fun onWhite(bitmap: Bitmap): Bitmap {
            if (!bitmap.hasAlpha()) return bitmap
            val flat = createBitmap(bitmap.width, bitmap.height)
            Canvas(flat).apply {
                drawColor(android.graphics.Color.WHITE)
                drawBitmap(bitmap, 0f, 0f, null)
            }
            bitmap.recycle()
            return flat
        }

        private fun decodeScaled(dataUrl: String): Bitmap? {
            val comma = dataUrl.indexOf(',').takeIf { it >= 0 } ?: return null
            val bytes = try {
                Base64.decode(dataUrl.substring(comma + 1), Base64.DEFAULT)
            } catch (_: IllegalArgumentException) {
                return null
            }
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
            var sample = 1
            while (maxOf(bounds.outWidth, bounds.outHeight) / sample > LARGEST_IMAGE_SIDE) sample *= 2
            return BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
        }
    }
}
