package com.shishobooks.shisho.reader

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.view.View
import android.widget.FrameLayout
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.DecodeQueue
import com.shishobooks.shisho.core.PageFlow
import com.shishobooks.shisho.core.PageImageCache
import com.shishobooks.shisho.core.PageLayout
import com.shishobooks.shisho.core.PageSize
import com.shishobooks.shisho.core.PagerTurns
import com.shishobooks.shisho.core.TurnDirection
import kotlinx.coroutines.CoroutineScope
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.max

/** What the page reader hears from its pages. */
interface ImageSourceDelegate {
    /** The first page showed, which isn't reading. */
    fun imageSourceShowed(page: Int)

    /** The reader moved to page: a turn, a scroll, a jump. */
    fun imageSourceMoved(page: Int)

    /** The pages on screen changed without the reader moving, as when rotating pairs pages into spreads. */
    fun imageSourceLaidOut()

    /** A page turn is waiting for its page to decode. */
    fun imageSourceWaiting(waiting: Boolean)

    fun imageSourceSawInput()

    /** A page turn is starting, which hides the controls. */
    fun imageSourceTurning()

    fun imageSourceToggleChrome()
}

/**
 * The image pipeline as the pager's page source for Page-based Files (ADR
 * 0025): three screens, each a page or a spread, the current one and one
 * either side, decoded ahead so a turn never shows an empty page.
 * Scrolled, the current screen holds every page in one column instead.
 * It lives on the main thread.
 */
class ImageSource(
    private val context: Context,
    private val scope: CoroutineScope,
    val pages: PageImageSource,
    private val sizes: List<PageSize>,
    flow: PageFlow,
    rightToLeft: Boolean,
    startPage: Int,
) : PagerSource {
    /** A screen's place in the pager: a plain view the pager moves, holding the page view, which zooms inside it. */
    @SuppressLint("ViewConstructor")
    class Slot(context: Context, scope: CoroutineScope) : FrameLayout(context) {
        val page = ImagePageView(context, scope)
        var onResize: (() -> Unit)? = null

        init {
            // Opaque, as the ebook's pages are: the screen settled under it
            // must not show around a page narrower than the screen.
            setBackgroundColor(Color.BLACK)
            addView(page, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        }

        override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
            super.onSizeChanged(w, h, oldw, oldh)
            onResize?.invoke()
        }
    }

    var delegate: ImageSourceDelegate? = null
    val pager = PagerView(context)

    /** Pages decode two at a time, the page on screen first, the reader's and the scrubber's alike. */
    private val queue = DecodeQueue(slots = 2)
    val cache: PageBitmaps = pageBitmaps(pages, PageImageCache.DEFAULT_LIMIT, scope, queue)

    /** The scrubber's thumbnails: apart from the reader's, so a drag across the book doesn't push the pages around the reader's place out. */
    val previewCache: PageBitmaps = pageBitmaps(pages, PREVIEW_LIMIT, scope, queue)
    val pageCount = sizes.size
    private var back = Slot(context, scope)
    private var current = Slot(context, scope)
    private var forward = Slot(context, scope)
    var flow: PageFlow = flow
        private set
    var rightToLeft: Boolean = rightToLeft
        private set

    /** The screens: pages paired into spreads in landscape. */
    private var spreads: List<List<Int>> = emptyList()
    private var spreadIndex = 0
    private var twoUp = false
    private var strip: PageStripView? = null
    private var startPage = startPage.coerceIn(0, max(0, sizes.size - 1))
    private var opened = false
    private var reconcileScheduled = false

    /** The page a jump or a rotation went to, which stays the reader's place while its spread shows, so rotating back returns to it. */
    private var anchorPage: Int? = null

    /** The place last told to the delegate: its page and screen. */
    private var reportedPlace: Pair<Int, String>? = null
    private var showedFirst = false

    init {
        for (slot in listOf(back, current, forward)) {
            slot.page.onReady = { view -> pageReady(view) }
            slot.onResize = { if (slot === current) currentResized() }
        }
        pager.backdropColor = Color.BLACK
        pager.rightToLeft = rightToLeft
        pager.paging = flow == PageFlow.Paginated
        pager.attach(this)
    }

    /**
     * The page the reader is on: the last page whenever a spread shows it,
     * since seeing it is reaching the end; otherwise the one a jump or a
     * layout change kept while its spread shows, or a spread's first.
     */
    val currentPage: Int
        get() {
            strip?.let { return it.page }
            val spread = spreads.getOrNull(spreadIndex) ?: return startPage
            if (pageCount - 1 in spread) return pageCount - 1
            anchorPage?.let { if (it in spread) return it }
            return PageLayout.place(spread, pageCount)
        }

    /** Which screen shows, for timing reading per page as the web reader does: scrolled, a screen's worth down the column. */
    val screen: String get() = strip?.let { "screen ${it.screen}" } ?: currentPage.toString()

    private val keptPage: Int get() = if (strip == null) anchorPage ?: currentPage else currentPage

    /** The pages on screen, in reading order. */
    val pagesShown: List<Int> get() = strip?.let { listOf(it.page) } ?: spreads.getOrNull(spreadIndex).orEmpty()

    // Laying out

    /** The screen's size is known, or changed, as on rotation: landscape pairs pages into spreads, keeping the page the reader was on. */
    private fun currentResized() {
        val width = current.width
        val height = current.height
        if (width <= 0 || height <= 0) return
        val landscape = width > height
        if (!opened) {
            opened = true
            twoUp = landscape
            spreads = PageLayout.spreads(sizes, twoUp)
            show(startPage)
            return
        }
        if (landscape == twoUp) return
        val keep = keptPage
        twoUp = landscape
        spreads = PageLayout.spreads(sizes, twoUp)
        if (flow != PageFlow.Paginated) return
        show(keep)
        laidOut()
    }

    /** The pages on screen changed in place: only a spread that now shows the last page is a move, the end reached. */
    private fun laidOut() {
        delegate?.imageSourceLaidOut()
        if (pageCount - 1 in pagesShown) reportMove() else reportedPlace = currentPage to screen
    }

    /** Goes to page: every screen is laid out again around it. */
    fun jump(page: Int) {
        if (!opened) {
            startPage = page.coerceIn(0, max(0, pageCount - 1))
            return
        }
        show(page)
        reportMove()
    }

    private fun reportMove() {
        val page = currentPage
        val screen = screen
        if (!showedFirst || reportedPlace == page to screen) return
        reportedPlace = page to screen
        delegate?.imageSourceMoved(page)
    }

    private fun show(page: Int) {
        val target = page.coerceIn(0, max(0, pageCount - 1))
        anchorPage = target
        pager.reset()
        if (flow == PageFlow.Scrolled) {
            showStrip(target)
        } else {
            removeStrip()
            spreadIndex = PageLayout.spread(target, spreads)
            load(current, spreadIndex)
            load(back, spreadIndex - 1)
            load(forward, spreadIndex + 1)
        }
        scheduleReconcile()
        prefetch()
    }

    private fun label(pages: List<Int>): String = when (pages.size) {
        0 -> ""
        1 -> context.getString(R.string.reader_page_of, pages[0] + 1, pageCount)
        else -> context.getString(R.string.reader_pages_of, pages[0] + 1, pages[1] + 1, pageCount)
    }

    private fun load(slot: Slot, index: Int) {
        val pages = spreads.getOrNull(index).orEmpty()
        slot.page.show(pages, pages.map { sizes[it] }, rightToLeft, cache, label(pages))
    }

    /** A flow or Reading Direction chosen while reading, keeping the page. */
    fun apply(flow: PageFlow, rightToLeft: Boolean) {
        if (flow == this.flow && rightToLeft == this.rightToLeft) return
        val keep = keptPage
        this.flow = flow
        this.rightToLeft = rightToLeft
        pager.rightToLeft = rightToLeft
        pager.paging = flow == PageFlow.Paginated
        if (!opened) return
        show(keep)
        laidOut()
    }

    private fun showStrip(page: Int) {
        for (slot in listOf(back, forward, current)) slot.page.show(emptyList(), emptyList(), rightToLeft, cache, "")
        current.page.visibility = View.GONE
        strip?.let {
            it.go(page)
            return
        }
        val strip = PageStripView(context, scope, sizes, cache, page) { label(listOf(it)) }
        strip.onMove = { reportMove() }
        strip.onReady = { currentShowed() }
        current.addView(strip, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        // Opening scrolled adds the column while the screen is laid out, after
        // it was measured, and the layout it asks for never comes: it's sized
        // here, or it never shows its first page.
        if (current.width > 0 && current.height > 0) {
            strip.measure(
                View.MeasureSpec.makeMeasureSpec(current.width, View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(current.height, View.MeasureSpec.EXACTLY),
            )
            strip.layout(0, 0, current.width, current.height)
        }
        this.strip = strip
    }

    private fun removeStrip() {
        strip?.let { (it.parent as? FrameLayout)?.removeView(it) }
        strip = null
        current.page.visibility = View.VISIBLE
    }

    // Readiness

    private fun pageReady(view: ImagePageView) {
        if (view === current.page) {
            // Scrolled, the empty page under the column isn't what shows: the column says when its first page has.
            if (flow == PageFlow.Paginated) currentShowed()
        } else {
            scheduleReconcile()
        }
    }

    private fun currentShowed() {
        if (showedFirst) return
        showedFirst = true
        // It opened at the page it was asked for, which isn't reading. A
        // spread that also shows the last page shows the end: that's a move.
        val opened = if (strip == null) anchorPage ?: currentPage else currentPage
        reportedPlace = opened to screen
        delegate?.imageSourceShowed(opened)
        reportMove()
    }

    /** Tells the pager where each neighbor stands, after the current change is done: telling it while a turn commits could start a queued turn inside that one. */
    private fun scheduleReconcile() {
        if (reconcileScheduled) return
        reconcileScheduled = true
        pager.post {
            reconcileScheduled = false
            reconcile()
        }
    }

    private fun reconcile() {
        for ((direction, slot) in listOf(TurnDirection.Back to back, TurnDirection.Forward to forward)) {
            val index = spreadIndex + direction.step
            if (flow == PageFlow.Scrolled || index !in spreads.indices) {
                pager.neighbor(direction, PagerTurns.Neighbor.Edge)
            } else if (slot.page.isReady && slot.page.pages == spreads[index]) {
                pager.neighbor(direction, PagerTurns.Neighbor.Ready)
            }
        }
    }

    /** Decodes the screens two either side ahead, and stops decoding any the reader moved away from. */
    private fun prefetch() {
        if (flow != PageFlow.Paginated || spreadIndex !in spreads.indices) {
            cache.cancel(pagesShown.toSet())
            return
        }
        val keep = mutableSetOf<Int>()
        val box = PageSize(current.width.toDouble(), current.height.toDouble())
        for (offset in listOf(0, 1, -1, 2, -2)) {
            val pages = spreads.getOrNull(spreadIndex + offset) ?: continue
            keep += pages
            if (abs(offset) != 2 || box.width <= 0) continue
            for ((page, frame) in pages.zip(PageLayout.frames(pages.map { sizes[it] }, box))) {
                cache.prefetch(page, ceil(max(frame.width, frame.height)).toInt(), PageImageCache.Need.Soon)
            }
        }
        cache.cancel(keep)
    }

    /** Memory's short: the pages kept let go; the ones showing stay in their views. */
    fun trimMemory() {
        cache.purge()
        previewCache.purge()
    }

    fun close() {
        pager.detach()
        cache.purge()
        previewCache.purge()
    }

    // PagerSource

    override val pagerViews: Triple<View, View, View> get() = Triple(back, current, forward)

    override fun pagerDidRotate(direction: TurnDirection) {
        val old = current
        if (direction == TurnDirection.Forward) {
            val oldBack = back
            back = old
            current = forward
            forward = oldBack
        } else {
            val oldForward = forward
            forward = old
            current = back
            back = oldForward
        }
        old.page.resetZoom()
        spreadIndex += direction.step
        anchorPage = null
        // The screen that came free goes on ahead.
        load(if (direction == TurnDirection.Forward) forward else back, spreadIndex + direction.step)
        scheduleReconcile()
        prefetch()
        reportMove()
    }

    // Scrolled, a tap that only stopped the column is no tap: the controls stay as they were.
    override fun pagerTapOnlyStoppedScroll(): Boolean = strip?.takeStoppedScroll() ?: false

    override fun pagerTakesTap(x: Float, y: Float, resting: Boolean): Boolean {
        if (strip != null) return false
        // Zoomed, a tap anywhere shows the controls rather than turning away from what the reader zoomed into.
        if (!current.page.isZoomed) return false
        delegate?.imageSourceToggleChrome()
        return true
    }

    override val pagerBlocksDrag: Boolean get() = false

    override fun pagerWillTurn() {
        delegate?.imageSourceTurning()
    }

    override fun pagerSawInput() {
        delegate?.imageSourceSawInput()
    }

    override fun pagerToggleChrome() {
        delegate?.imageSourceToggleChrome()
    }

    override val pagerChromeVisible: Boolean get() = chromeVisible()

    /** Whether the controls show, for TalkBack's action, which the model knows. */
    var chromeVisible: () -> Boolean = { true }

    override fun pagerWaiting(waiting: Boolean) {
        delegate?.imageSourceWaiting(waiting)
    }

    override val pagerZooms: Boolean get() = true

    override val pagerIsZoomed: Boolean get() = strip?.isZoomed ?: current.page.isZoomed

    override fun pagerDoubleTapped(x: Float, y: Float) {
        strip?.let {
            it.toggleZoom(x, y)
            return
        }
        current.page.toggleZoom(x, y)
    }

    // Scrolled, the column scrolls, and there's no screen beside it.
    override fun pagerAllowsDrag(dx: Float): Boolean = flow == PageFlow.Paginated && current.page.yieldsDrag(dx)

    private companion object {
        /** The scrubber's thumbnails: 16 MB. */
        const val PREVIEW_LIMIT = 16L * 1024 * 1024
    }
}
