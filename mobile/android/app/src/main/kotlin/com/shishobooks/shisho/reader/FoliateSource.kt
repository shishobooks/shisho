package com.shishobooks.shisho.reader

import android.content.Context
import android.content.MutableContextWrapper
import android.graphics.RectF
import android.view.View
import androidx.core.graphics.toColorInt
import androidx.webkit.WebViewFeature
import com.shishobooks.shisho.core.ImportedFontStore
import com.shishobooks.shisho.core.PageLocation
import com.shishobooks.shisho.core.PagerTurns
import com.shishobooks.shisho.core.PagerZones
import com.shishobooks.shisho.core.ReaderChapter
import com.shishobooks.shisho.core.ReaderFonts
import com.shishobooks.shisho.core.ReaderSettings
import com.shishobooks.shisho.core.StandardFont
import com.shishobooks.shisho.core.TurnDirection
import java.nio.channels.FileChannel
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** Where a jump goes in a Reflowable File. */
sealed interface ReaderTarget {
    data class Cfi(val value: String) : ReaderTarget

    /** A link inside the book, as foliate resolves it. */
    data class Href(val value: String) : ReaderTarget

    /** How far through the book, from 0 to 1. */
    data class Fraction(val value: Double) : ReaderTarget

    /** The target as the page's script takes it. */
    val script: String
        get() = when (this) {
            is Cfi -> javaScriptLiteral(value)
            is Href -> javaScriptLiteral(value)
            is Fraction -> "{\"fraction\":${(if (value.isFinite()) value else 0.0).coerceIn(0.0, 1.0)}}"
        }
}

/** What the reader screen hears from the pages. */
interface FoliateSourceDelegate {
    /** The book is open, with the file's own table of contents. */
    fun foliateOpened(toc: List<PageMessage.TocItem>)

    /** Where the current page first showed, which isn't reading. */
    fun foliateShowed(location: PageLocation)

    /** The reader moved: a turn, a scroll, a jump. */
    fun foliateMoved(location: PageLocation)

    /** The page showing laid out again without moving, as once its images load or the settings change: its page counts may differ. */
    fun foliateLaidOut(location: PageLocation)

    /** Where each chapter given to `contents` is in the book. */
    fun foliateContents(entries: List<PageMessage.ContentsEntry>)

    /** A footnote, shown beside its reference (in the pager's pixels). */
    fun foliateNote(paragraphs: List<String>, rect: RectF, href: String, fontFamily: String, lineHeight: Double?)
    fun foliateExternalLink(url: String)

    /** A page turn is waiting for its page to be laid out. */
    fun foliateWaiting(waiting: Boolean)

    /**
     * The book couldn't be shown, or its pages kept failing. byBook says the
     * book itself failed to open, rather than the WebView, which a copy
     * downloaded again could fix.
     */
    fun foliateFailed(byBook: Boolean)
    fun foliateSawInput()

    /** A page turn is starting, which hides the controls. */
    fun foliateTurning()
    fun foliateToggleChrome()
    val foliateChromeVisible: Boolean

    /**
     * Scrolled, a pull past a section's end or start: which way, how far
     * toward bringing the section beside in, from 0 to 1 (1 only once letting
     * go would), and where that section starts along the book; null when it
     * stopped.
     */
    fun foliatePull(direction: TurnDirection?, progress: Double, destination: Double?)

    /** An image to show on its own, as a data URL. */
    fun foliateImage(dataUrl: String)

    /** Matches a search found in a section, under its token. */
    fun foliateSearchResults(results: List<PageMessage.SearchResult>, token: Int)

    /** A search read the whole book, or stopped. */
    fun foliateSearchDone(token: Int)

    /** The page running a search ended before it finished. */
    fun foliateSearchInterrupted(token: Int)

    /** The last jump landed, or failed. */
    fun foliateJumpLanded()

    /** A link inside the book was tapped: the reader jumps there. */
    fun foliateFollowLink(href: String)
}

/**
 * foliate as the pager's page source for Reflowable Files (ADR 0026).
 *
 * Three WebViews hold the current page and the pages on either side. A
 * neighbor is moved one page from the current one by section and page, not
 * by CFI (a blank or image-only page's CFI resolves to another page), and
 * counts as ready only once its fonts, the images on its page, and two
 * frames have painted, and only while it's one page from where the current
 * page really is.
 */
class FoliateSource(
    context: Context,
    /** The book, open for the source to read, which [close] closes. */
    private val book: FileChannel,
    fileType: String,
    settings: ReaderSettings,
    pages: ReaderPagePool.Pages,
    /** The fonts imported from the device, which a chosen one is among. */
    private val fonts: ImportedFontStore,
    /** The File's language, as Shisho has it, for the page's lang and direction. */
    private val language: String?,
    private val log: (String) -> Unit,
) : PagerSource {
    private data class PageState(
        /** A sync, jump, or open is running; its answer decides ready. */
        val inFlight: Boolean = false,
        val token: Int = 0,
        /** The current page's [index, page, pages] this neighbor is one page from. */
        val base: List<Int>? = null,
        val edge: Boolean = false,
        /** The current page's place this neighbor's syncs failed from, and how many times in a row. */
        val failedBase: List<Int>? = null,
        val failures: Int = 0,
        /** The current page's place a sync in flight was sent from; null for an open or a jump. */
        val syncedFrom: List<Int>? = null,
    )

    var delegate: FoliateSourceDelegate? = null
    /** On a context the reader swaps for its activity's once it shows ([show]), which a selection's menu needs. */
    private val pagerContext = MutableContextWrapper(context)
    val pager = PagerView(pagerContext)
    private val scope = MainScope()
    private var bootWatch: Job? = null
    private val assets = pages.assets
    private var back = pages.back
    private var current = pages.current
    private var forward = pages.forward
    private val states = mutableMapOf<ReaderPage, PageState>()
    private var tokens = 0
    var settings: ReaderSettings = settings
        private set
    private var opened = false

    /** The current page is going somewhere: its neighbors wait for it. */
    private var navigating = false

    /** The last jump sent: jumps land in turn, and the reader is still jumping until this one has. */
    private var jumpToken = 0

    /** What the page's apply styles the book with: every setting, the chosen font's faces, and Tinos for Times and a serif. */
    private fun pageScript(settings: ReaderSettings) =
        settings.script(ReaderFonts.face(settings.font, fonts.fonts.value, ReaderAssets.ORIGIN), StandardFont.face(ReaderAssets.ORIGIN))

    /** Whether a jump hasn't landed yet. */
    val isJumping: Boolean get() = navigating
    private var navigationTimeout: Job? = null

    /** The place to reopen at if a page's renderer ends. */
    private var lastCfi: String? = null

    /** The table of contents to place: Shisho's chapters, whose links are as the book's navigation document wrote them, or the file's own. */
    private var chapters: List<ReaderChapter> = emptyList()
    private var chaptersFromShisho = true

    /** Names the latest request for the chapters' places, whose answer can come from a page that has since become a neighbor. */
    private var contentsToken = 0

    /** Where the book first opened. */
    private var openStart: ReaderTarget? = null

    /** Each section's text, as the current page counted it opening the book: the pages beside it and a page opened again take it rather than counting the whole book again. */
    private var textLengths: String? = null
    private var fallback: Double? = null

    /** When pages' renderers ended lately, to stop reopening a book that keeps failing. */
    private var restarts = mutableListOf<Long>()

    /** The section the book first opened in. */
    private var openedSection: Int? = null

    /** Gives a page the chapters' places, sent again to one that restarts. */
    private var chapterTargetsScript: String? = null

    /** The neighbors waiting to open, with the tokens their open answers. */
    private var unopenedNeighbors = listOf<Pair<ReaderPage, TurnDirection>>()

    /** The search under way, by token, and the page running it: the page that was current when it started, whichever it is now. */
    private var searchTokens = 0
    private var runningSearch: Pair<Int, ReaderPage>? = null

    /** Marks the chosen search result, sent again to a page that restarts. */
    private var markScript: String? = null

    /** The search's matches so far, which every page shades, sent again to a page that restarts. */
    private var matchCfis = mutableListOf<String>()

    /** How the page opens the book a part at a time: as a zip (EPUB, KePub) or as MOBI records (MOBI, AZW3), and how big it is. */
    private val bookFormat = if (fileType in setOf("mobi", "azw3")) "mobi" else "zip"
    private val bookSize = book.size()

    /** A fixed-layout book, which is paged whatever the layout setting, as foliate lays it out. */
    var fixedLayout = false
        private set
    private val paginated: Boolean get() = settings.layout == ReaderSettings.Layout.Paginated || fixedLayout

    init {
        assets.book = book
        val background = settings.theme.backgroundArgb()
        pager.backdropColor = background
        pager.paging = settings.layout == ReaderSettings.Layout.Paginated
        for (page in pages.all) {
            page.attach(context)
            page.setBackground(background)
            states[page] = PageState()
            page.onMessage = { message -> handle(message, page) }
            page.onUnreadable = log
            page.onTerminate = { restart(page) }
            page.onReplaced = { old, new -> pager.replace(old, new) }
        }
        pager.attach(this)
    }

    // Opening

    /**
     * Opens the book at start. The neighbors open once the current page
     * shows, each then stepping one page itself: opening all three at once
     * slows the first page. chapters is the table of contents from Shisho,
     * or null to use the file's own.
     */
    fun open(start: ReaderTarget?, fallback: Double?, chapters: List<ReaderChapter>?) {
        this.chapters = chapters.orEmpty()
        chaptersFromShisho = chapters != null
        openStart = start
        this.fallback = fallback
        if (start is ReaderTarget.Cfi) lastCfi = start.value
        current.call("R.open(${openArguments(start, 0, 0)})")
        watchBoot()
        // Waiting for their open, so nothing syncs them before it.
        unopenedNeighbors = listOf(forward to TurnDirection.Forward, back to TurnDirection.Back)
        for (page in listOf(forward, back)) startFlight(page)
    }

    /**
     * The page's script loads from the app, so it's up in moments: one that
     * never says so, as in a WebView too old for the bridge, won't open.
     */
    private fun watchBoot() {
        if (!WebViewFeature.isFeatureSupported(WebViewFeature.WEB_MESSAGE_LISTENER)) {
            log("this WebView has no message bridge")
            scope.launch { delegate?.foliateFailed(byBook = false) }
            return
        }
        bootWatch?.cancel()
        bootWatch = scope.launch {
            delay(BOOT_TIMEOUT_MS)
            if (!current.booted) {
                log("the reader's page never started")
                delegate?.foliateFailed(byBook = false)
            }
        }
    }

    /** The neighbors' first open, once the current page shows, from where it is and in the settings then. */
    private fun openNeighbors() {
        val start = lastCfi?.let(ReaderTarget::Cfi) ?: openStart
        for ((page, direction) in unopenedNeighbors) {
            val token = startFlight(page)
            page.call("R.open(${openArguments(start, direction.step, token)})")
        }
        unopenedNeighbors = emptyList()
    }

    private fun openArguments(start: ReaderTarget?, neighbor: Int, token: Int): String =
        "{url: ${javaScriptLiteral(ReaderAssets.BOOK_URL)}, size: $bookSize, format: ${javaScriptLiteral(bookFormat)}, " +
            "start: ${start?.script ?: "null"}, fallback: ${fallback?.toString() ?: "null"}, settings: ${pageScript(settings)}, " +
            "neighborDir: $neighbor, token: $token, idle: false, " +
            "language: ${language?.let(::javaScriptLiteral) ?: "null"}, lengths: ${textLengths ?: "null"}}"

    /** WebView ended a page's renderer, as under memory pressure: it opens again where the reader was. */
    private fun restart(page: ReaderPage) {
        val now = System.currentTimeMillis()
        // The three pages share a renderer, so one ending ends them all at once: counted once.
        if (restarts.lastOrNull()?.let { now - it < 2_000 } != true) restarts = (restarts.filter { now - it < 120_000 } + now).toMutableList()
        if (restarts.size > 3) {
            log("pages' renderers keep ending; giving up on the book")
            delegate?.foliateFailed(byBook = true)
            return
        }
        log("a page's renderer ended; reopening it")
        page.reload()
        page.attach(pagerContext.baseContext)
        page.setBackground(settings.theme.backgroundArgb())
        chapterTargetsScript?.let(page::call)
        if (matchCfis.isNotEmpty()) page.call(addMatchesScript(matchCfis))
        markScript?.let(page::call)
        val start = lastCfi?.let(ReaderTarget::Cfi) ?: openStart
        if (page === current) {
            watchBoot()
            // The neighbors are sent beside it again once it shows.
            opened = false
            pager.reset()
            current.call("R.open(${openArguments(start, 0, 0)})")
            for (neighbor in listOf(back, forward)) {
                tokens += 1
                states[neighbor] = PageState(token = tokens)
            }
        } else {
            val token = startFlight(page)
            pager.neighbor(direction(page), PagerTurns.Neighbor.Pending)
            page.call("R.open(${openArguments(start, direction(page).step, token)})")
        }
        // A search the page was running ended with it, part way.
        runningSearch?.let { (token, running) ->
            if (running === page) {
                runningSearch = null
                delegate?.foliateSearchInterrupted(token)
            }
        }
    }

    // Moving

    /**
     * A table of contents or link jump. fallback, how far through the book,
     * is where to go instead when the target isn't in this copy.
     *
     * The neighbors follow once the page lands, from where it landed
     * ([reconcile]), rather than jumping at the same time as the iOS app's
     * do. Android's WebViews share one renderer, whose one main thread runs
     * every page's script, and the book reaches them all through the same
     * request threads: the neighbors loading their sections at the same
     * time, each as large as a photo cookbook's chapter of photos, only
     * slowed the page the reader is waiting for.
     */
    fun jump(target: ReaderTarget, fallback: Double? = null) {
        val fallbackScript = fallback?.toString() ?: "null"
        pager.reset()
        jumpToken += 1
        current.call("R.goTo(${target.script}, $fallbackScript, $jumpToken)")
        navigating = true
        // In case the page never says it landed, as when its renderer ends.
        navigationTimeout?.cancel()
        navigationTimeout = scope.launch {
            delay(4_000)
            if (!navigating) return@launch
            navigating = false
            delegate?.foliateJumpLanded()
            reconcile()
        }
    }

    fun apply(settings: ReaderSettings) {
        val layoutChanged = settings.layout != this.settings.layout
        this.settings = settings
        pager.backdropColor = settings.theme.backgroundArgb()
        pager.paging = paginated
        pager.reset()
        for (page in listOf(back, current, forward)) {
            page.setBackground(settings.theme.backgroundArgb())
            if (page !== current) {
                // Laid out again from the current page once it has reflowed.
                tokens += 1
                states[page] = PageState(token = tokens)
            }
            // The page showing keeps its place by its text.
            page.call("R.apply(${pageScript(settings)}, ${page === current})")
        }
        if (layoutChanged) navigating = false
    }

    fun turn(direction: TurnDirection) = pager.turn(direction)

    // Search

    /** Searches the whole book from the current page, which sends each section's matches as it reads them; returns the token they come with. */
    fun search(query: String): Int {
        cancelSearch()
        searchTokens += 1
        runningSearch = searchTokens to current
        current.call("R.search(${javaScriptLiteral(query)}, $searchTokens)")
        return searchTokens
    }

    /** Stops any search and takes its marks off every page. */
    fun cancelSearch() {
        runningSearch = null
        matchCfis.clear()
        markScript = null
        for (page in listOf(back, current, forward)) page.call("R.cancelSearch()")
    }

    /** Marks the chosen result on every page, so it shows on whichever the reader turns to. */
    fun markResult(cfi: String?) {
        val script = "R.markResult(${cfi?.let(::javaScriptLiteral) ?: "null"})"
        markScript = if (cfi == null) null else script
        for (page in listOf(back, current, forward)) page.call(script)
    }

    /**
     * Brings the showing page's accessibility tree up to date: WebView can
     * keep a page's tree from before the book opened, which TalkBack reads
     * as nothing. Called as the page becomes one TalkBack can read.
     */
    fun refreshAccessibility() = current.call("R.refreshAccessibility()")

    /** Shisho's chapters changed, as when they were edited on the server. */
    fun updateChapters(chapters: List<ReaderChapter>) {
        if (!chaptersFromShisho) return
        this.chapters = chapters
        if (opened) requestContents()
    }

    /** Asks where each chapter is, for the table of contents and the scrubber's marks. */
    private fun requestContents() {
        val list = JsonArray(chapters.map { JsonObject(mapOf("title" to JsonPrimitive(it.title), "href" to JsonPrimitive(it.href ?: ""))) })
        contentsToken += 1
        current.call("R.contents($list, $chaptersFromShisho, $contentsToken)")
    }

    // Messages

    private fun state(page: ReaderPage) = states[page] ?: PageState()

    private fun direction(page: ReaderPage) = if (page === forward) TurnDirection.Forward else TurnDirection.Back

    private fun startFlight(page: ReaderPage): Int {
        tokens += 1
        val token = tokens
        val old = state(page)
        states[page] = PageState(inFlight = true, token = token, failedBase = old.failedBase, failures = old.failures)
        return token
    }

    private fun handle(message: PageMessage, page: ReaderPage) {
        when (message.type) {
            "error" -> {
                log("page script failed: ${message.message ?: "unknown error"}")
                // Before the book shows, it didn't open. After, the page is
                // still there to read, so the failure is only logged.
                if (page === current && !opened) delegate?.foliateFailed(byBook = true)
                return
            }
            "log" -> {
                log("page: ${message.message.orEmpty()}")
                return
            }
            "contents" -> {
                if (message.token != contentsToken) return
                val entries = message.contents.orEmpty()
                delegate?.foliateContents(entries)
                // Every page counts pages to the next chapter from these.
                val targets = JsonArray(entries.mapNotNull { it.target }.map(::JsonPrimitive))
                val script = "R.setChapterTargets($targets)"
                chapterTargetsScript = script
                for (each in listOf(back, current, forward)) each.call(script)
                return
            }
            "synced" -> {
                if (page === current || message.token != state(page).token) return
                if (message.failed == true) {
                    // Tried again from the same place once; a page that still
                    // can't be laid out is treated as the end, so turns
                    // toward it stop queueing. Charged to the place the sync
                    // was sent from, which the current page may have moved
                    // off since.
                    val base = state(page).syncedFrom ?: currentBase
                    val failures = if (state(page).failedBase == base) state(page).failures + 1 else 1
                    states[page] = PageState(failedBase = base, failures = failures)
                    if (failures >= 2) states[page] = state(page).copy(base = base, edge = true)
                    reconcile()
                    return
                }
                states[page] = state(page).copy(inFlight = false, base = message.base, edge = message.edge ?: false, failedBase = null, failures = 0)
                reconcile()
                return
            }
            "activity" -> {
                if (page === current) delegate?.foliateSawInput()
                return
            }
            "searchResults" -> {
                val token = message.token ?: return
                if (token != runningSearch?.first) return
                val results = message.results.orEmpty()
                // Every page shades them, whichever shows their section.
                val cfis = results.map { it.cfi }
                matchCfis += cfis
                val script = addMatchesScript(cfis)
                for (each in listOf(back, current, forward)) each.call(script)
                delegate?.foliateSearchResults(results, token)
                return
            }
            "searchDone" -> {
                val token = message.token ?: return
                if (token != runningSearch?.first) return
                runningSearch = null
                delegate?.foliateSearchDone(token)
                return
            }
        }
        if (page !== current) return
        when (message.type) {
            "opened" -> {
                if (textLengths == null) message.lengths?.let { lengths -> textLengths = json.encodeToString<Map<String, Int>>(lengths.toSortedMap()) }
                val toc = message.toc.orEmpty()
                if (!chaptersFromShisho) chapters = toc.map { ReaderChapter(it.label, it.href.ifEmpty { null }, it.depth) }
                pager.rightToLeft = message.rtl ?: false
                if (message.fixedLayout == true && !fixedLayout) {
                    // Paged whatever the layout setting: the neighbors, which
                    // open once the page shows, open paged.
                    fixedLayout = true
                    pager.paging = true
                }
                delegate?.foliateOpened(toc)
            }
            "ready" -> {
                opened = true
                // Every page judges a first-screen scroll by where the book
                // first opened, whichever page is showing then.
                openedSection = openedSection ?: message.loc?.index
                openedSection?.let { section -> for (each in listOf(back, current, forward)) each.call("R.setOpenedSection($section)") }
                lastCfi = message.loc?.cfi ?: lastCfi
                refreshAccessibility()
                delegate?.foliateShowed(current.location)
                openNeighbors()
                requestContents()
                reconcile()
            }
            "relocate" -> {
                val reason = message.reason
                if (message.quiet == false && reason != "anchor" && reason != null) {
                    // A scroll, a jump landing, or a turn inside the page
                    // while selecting: the reader moved.
                    lastCfi = current.location.cfi ?: lastCfi
                    delegate?.foliateMoved(current.location)
                } else if (opened) {
                    // The page laid out again in place, as once a large
                    // image loads: the same place, with new page counts.
                    delegate?.foliateLaidOut(current.location)
                }
                reconcile()
            }
            "jumped" -> {
                // The last jump landed, or failed: an earlier one landing
                // leaves the reader jumping still.
                if (message.token != jumpToken || !navigating) return
                navigating = false
                navigationTimeout?.cancel()
                delegate?.foliateJumpLanded()
                reconcile()
            }
            "applied" -> {
                if (opened) delegate?.foliateLaidOut(current.location)
                reconcile()
            }
            "note" -> {
                val box = message.rect.orEmpty()
                val density = pager.resources.displayMetrics.density
                val rect = if (box.size == 4) {
                    RectF(box[0].toFloat(), box[1].toFloat(), (box[0] + box[2]).toFloat(), (box[1] + box[3]).toFloat()).also {
                        it.left *= density
                        it.top *= density
                        it.right *= density
                        it.bottom *= density
                    }
                } else {
                    RectF()
                }
                delegate?.foliateNote(message.paragraphs.orEmpty(), rect, message.href.orEmpty(), message.fontFamily.orEmpty(), message.lineHeight)
            }
            "link" -> message.href?.let { delegate?.foliateFollowLink(it) }
            "pull" -> {
                val amount = message.amount ?: 0.0
                val direction = if ((message.dir ?: 1) > 0) TurnDirection.Forward else TurnDirection.Back
                val progress = if (message.armed == true) 1.0 else minOf(0.99, amount / maxOf(1.0, message.threshold ?: 80.0))
                delegate?.foliatePull(if (amount > 0) direction else null, progress, message.destination)
            }
            "pullRelease" -> {
                // Not while a sideways drag has the touch, which turns instead.
                if (pager.isDragging) return
                // The section beside slides in when it's laid out; when it
                // isn't yet, the page moves into it in place.
                val direction = if ((message.dir ?: 1) > 0) TurnDirection.Forward else TurnDirection.Back
                if (!pager.slide(direction)) current.call("R.pullThrough(${direction.step})")
            }
            "image" -> message.message?.let { delegate?.foliateImage(it) }
            "external" -> {
                val href = message.href ?: return
                val scheme = href.substringBefore(':', "").lowercase()
                if (scheme in setOf("http", "https", "mailto")) delegate?.foliateExternalLink(href)
            }
            "selectionEdge" -> {
                // A selection dragged past the page's edge: the current page
                // turns in place, keeping the selection, and the neighbors
                // follow.
                val dir = message.dir ?: return
                if (paginated) {
                    pager.reset()
                    current.call(if (dir > 0) "R.next()" else "R.prev()")
                }
            }
        }
    }

    /**
     * Marks each landed neighbor ready when it's one page from where the
     * current page really is, and sends it again when it isn't, as when the
     * current page re-laid out after its fonts loaded.
     */
    private fun reconcile() {
        if (!opened || navigating) return
        val base = currentBase ?: return
        for (page in listOf(forward, back)) {
            val state = state(page)
            if (state.inFlight) continue
            if (state.base == base) {
                pager.neighbor(direction(page), if (state.edge) PagerTurns.Neighbor.Edge else PagerTurns.Neighbor.Ready)
            } else {
                sync(page)
            }
        }
    }

    /** Sends a neighbor to the page next to the current one. */
    private fun sync(page: ReaderPage) {
        val base = currentBase ?: return
        val token = startFlight(page)
        states[page] = state(page).copy(base = null, syncedFrom = base)
        pager.neighbor(direction(page), PagerTurns.Neighbor.Pending)
        page.call("R.sync(${base[0]}, ${base[1]}, ${base[2]}, ${direction(page).step}, $token)")
    }

    /** Where the neighbors are laid out from: the current page's section, page, and page count, or scrolled, its section alone, so scrolling within a section doesn't move them. */
    private val currentBase: List<Int>?
        get() = if (paginated) current.location.base else current.location.index?.let { listOf(it, 0, 0) }

    // PagerSource

    override val pagerViews: Triple<View, View, View> get() = Triple(back.webView, current.webView, forward.webView)

    override fun pagerDidRotate(direction: TurnDirection) {
        val old = current
        val recycled: ReaderPage
        if (direction == TurnDirection.Forward) {
            recycled = back
            back = old
            current = forward
            forward = recycled
        } else {
            recycled = forward
            forward = old
            current = back
            back = recycled
        }
        if (old.hasSelection) old.clearSelection()
        lastCfi = current.location.cfi ?: lastCfi
        delegate?.foliateMoved(current.location)
        current.call("R.preloadNotes()")
        refreshAccessibility()
        if (paginated) {
            // The old page is one page from the new one: it's where it was.
            states[old] = PageState(base = currentBase)
        } else {
            // Scrolled, it's the section beside but scrolled to wherever the
            // reader left it; a neighbor shows its section from the top.
            sync(old)
        }
        sync(recycled)
    }

    override fun pagerTakesTap(x: Float, y: Float, resting: Boolean): Boolean {
        if (current.hasSelection) {
            current.clearSelection()
            return true
        }
        // The page's own coordinates are CSS pixels.
        val density = pager.resources.displayMetrics.density.toDouble()
        val px = x / density
        val py = y / density
        if (!paginated) {
            // The page scrolls under the pager, so the page hit-tests.
            scope.launch {
                val took = current.evaluate("R.tapLink($px, $py)") == "true"
                if (!took) delegate?.foliateToggleChrome()
            }
            return true
        }
        val width = pager.width
        val fraction = if (width > 0) x / width else 0.5f
        val slop = PagerZones.linkSlop(fraction).toDouble()
        val noteSlop = PagerZones.LINK_SLOP.toDouble()
        // An image opens on its own from the middle of the page; the edges
        // still turn, so a page that's all photo can.
        val link = current.link(px, py, slop, noteSlop)
        if (resting && link == null && slop > 0) {
            current.image(px, py)?.let { image ->
                current.call("R.openImage($image)")
                return true
            }
        }
        if (!resting || link == null) return false
        current.call("R.activateLink($link, $px, $py)")
        return true
    }

    override val pagerBlocksDrag: Boolean get() = current.hasSelection

    override fun pagerWillTurn() {
        // A sideways drag or turn ends any pull past a section's end.
        if (!paginated) {
            current.call("R.cancelPull()")
            delegate?.foliatePull(null, 0.0, null)
        }
        if (current.hasSelection) current.clearSelection()
        delegate?.foliateTurning()
    }

    override fun pagerSawInput() {
        delegate?.foliateSawInput()
    }

    override fun pagerToggleChrome() {
        delegate?.foliateToggleChrome()
    }

    override val pagerChromeVisible: Boolean get() = delegate?.foliateChromeVisible == true

    override fun pagerWaiting(waiting: Boolean) {
        delegate?.foliateWaiting(waiting)
    }

    /** The pages are on screen in activity, whose context a selection's menu and links need. */
    fun show(activity: Context) {
        pagerContext.baseContext = activity
        for (page in listOf(back, current, forward)) page.attach(activity)
    }

    /** Lets the pages go, as the reader closes. */
    fun close() {
        scope.cancel()
        delegate = null
        pager.detach()
        for (page in listOf(back, current, forward)) page.destroy()
        assets.book = null
        book.close()
    }

    private companion object {
        val json = Json
        const val BOOT_TIMEOUT_MS = 20_000L

        fun addMatchesScript(cfis: List<String>) = "R.addMatches(${JsonArray(cfis.map(::JsonPrimitive))})"
    }
}

/** The theme's page color, as an Android color. */
fun ReaderSettings.Theme.backgroundArgb(): Int = colors.bg.toColorInt()

/** The theme's text color, as an Android color. */
fun ReaderSettings.Theme.foregroundArgb(): Int = colors.fg.toColorInt()
