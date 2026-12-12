package com.shishobooks.shisho.reader

import android.animation.ValueAnimator
import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.RectF
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.view.VelocityTracker
import android.view.View
import android.view.ViewConfiguration
import android.view.animation.AccelerateDecelerateInterpolator
import android.widget.OverScroller
import androidx.core.graphics.withSave
import androidx.core.view.ViewCompat
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.DecodeQueue
import com.shishobooks.shisho.core.Format
import com.shishobooks.shisho.core.ImageZoom
import com.shishobooks.shisho.core.PageImageCache
import com.shishobooks.shisho.core.PageLayout
import com.shishobooks.shisho.core.PageSize
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.math.abs
import kotlin.math.ceil
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/** The decoded pages of one open File, kept up to limit bytes (PageImageCache), decoded a few at a time on the IO threads, the page on screen first. */
typealias PageBitmaps = PageImageCache<Bitmap>

fun pageBitmaps(source: PageImageSource, limit: Long, scope: CoroutineScope, queue: DecodeQueue): PageBitmaps =
    PageImageCache(limit, scope, { page, pixel, need ->
        queue.run(need) { withContext(Dispatchers.IO) { source.image(page, pixel) } }
    }) { it.width.toLong() * it.height * 4 }

/**
 * One screen of a Page-based File in the pager: a page, or a spread of two
 * side by side, fitted to the screen. Pinch or double-tap zooms it, and
 * only then is it drawn at full resolution. A zoomed page pans by drag
 * until it reaches its edge; from there a drag turns the page (the pager
 * asks [yieldsDrag]).
 */
@SuppressLint("ViewConstructor")
class ImagePageView(context: Context, private val scope: CoroutineScope) : View(context) {
    /** The pages shown, in reading order. */
    var pages: List<Int> = emptyList()
        private set

    /** Every page shown has its screen-size image, or couldn't be read: ready to turn to. */
    var onReady: ((ImagePageView) -> Unit)? = null
    var isReady = false
        private set

    private var cache: PageBitmaps? = null

    /** The pages left to right on screen, with their shapes. */
    private var visual: List<Pair<Int, PageSize>> = emptyList()
    private val images = arrayOfNulls<Bitmap>(2)
    private var frames: List<RectF> = emptyList()

    /** The pages' frames together, fitted: what zooms. */
    private var area = RectF()
    private var token = 0
    private var fittedTo = 0 to 0
    private var sharp = false
    private var waiting = 0
    private val loads = mutableListOf<Job>()

    private var zoom = ImageZoom.Zoom.Fitted
    private var zoomAnimator: ValueAnimator? = null

    /** Stops a zoom under way, which then no longer counts as moving. */
    private fun stopZoom() {
        zoomAnimator?.cancel()
        zoomAnimator = null
    }
    private val scroller = OverScroller(context)
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG)

    val isZoomed: Boolean get() = zoom.scale > 1.01f

    init {
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_YES
        // TalkBack's zoom, for those who can't pinch.
        ViewCompat.addAccessibilityAction(this, context.getString(R.string.reader_zoom_in)) { _, _ ->
            zoomTo(ImageZoom.stepped(zoom, 2f, viewSize(), fitted(), MAX_ZOOM))
            true
        }
        ViewCompat.addAccessibilityAction(this, context.getString(R.string.reader_zoom_out)) { _, _ ->
            zoomTo(ImageZoom.stepped(zoom, 0.5f, viewSize(), fitted(), MAX_ZOOM))
            true
        }
        updateZoomDescription()
    }

    private fun updateZoomDescription() {
        ViewCompat.setStateDescription(this, Format.percent(zoom.scale.toDouble()))
    }

    /** Shows pages, in reading order, with their shapes; right to left puts the first on the right. No pages show nothing, as past the end. */
    fun show(pages: List<Int>, sizes: List<PageSize>, rightToLeft: Boolean, cache: PageBitmaps, label: String) {
        token += 1
        loads.forEach { it.cancel() }
        loads.clear()
        this.pages = pages
        this.cache = cache
        val pairs = pages.zip(sizes)
        visual = if (rightToLeft) pairs.reversed() else pairs
        contentDescription = label
        sharp = false
        isReady = false
        setZoom(ImageZoom.Zoom.Fitted)
        images.fill(null)
        fittedTo = 0 to 0
        fit()
        invalidate()
    }

    /** Back to the screen-size images and no zoom, as when the page leaves the screen. */
    fun resetZoom() {
        stopZoom()
        scroller.forceFinished(true)
        if (zoom != ImageZoom.Zoom.Fitted) setZoom(ImageZoom.Zoom.Fitted)
        if (sharp) {
            sharp = false
            loadScreenImages()
        }
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        fit()
    }

    private fun fit() {
        if (width <= 0 || height <= 0 || fittedTo == width to height) return
        fittedTo = width to height
        stopZoom()
        scroller.forceFinished(true)
        setZoom(ImageZoom.Zoom.Fitted)
        frames = PageLayout.frames(visual.map { it.second }, PageSize(width.toDouble(), height.toDouble()))
            .map { RectF(it.x.toFloat(), it.y.toFloat(), it.right.toFloat(), it.bottom.toFloat()) }
        area = frames.fold(RectF()) { union, frame -> union.apply { if (isEmpty) set(frame) else union(frame) } }
        token += 1
        sharp = false
        loadScreenImages()
    }

    /** The pixels a page fills on screen at zoom. */
    private fun pixels(index: Int, scale: Float): Int {
        val frame = frames.getOrNull(index) ?: return 0
        return ceil(max(frame.width(), frame.height()) * scale).toInt()
    }

    private fun loadScreenImages() {
        val cache = cache ?: return
        if (fittedTo.first == 0) return
        val token = token
        loads.forEach { it.cancel() }
        loads.clear()
        if (visual.isEmpty()) {
            markReady()
            return
        }
        waiting = visual.size
        visual.forEachIndexed { index, (page, _) ->
            val maxPixel = pixels(index, 1f)
            val kept = cache.cached(page, maxPixel)
            if (kept != null) {
                images[index] = kept
                waiting -= 1
                return@forEachIndexed
            }
            loads += scope.launch {
                val image = cache.image(page, maxPixel, PageImageCache.Need.Now)
                if (this@ImagePageView.token != token) return@launch
                images[index] = image
                invalidate()
                waiting -= 1
                if (waiting == 0) markReady()
            }
        }
        invalidate()
        if (waiting == 0) markReady()
    }

    private fun markReady() {
        if (isReady) return
        isReady = true
        onReady?.invoke(this)
    }

    /** Full resolution for the zoomed page, held by this view alone. */
    private fun loadSharpImages() {
        val cache = cache ?: return
        if (sharp) return
        sharp = true
        val token = token
        val scale = zoom.scale
        visual.forEachIndexed { index, (page, _) ->
            loads += scope.launch {
                val image = cache.image(page, pixels(index, scale), PageImageCache.Need.Now, keep = false) ?: return@launch
                if (this@ImagePageView.token != token || !sharp) return@launch
                images[index] = image
                invalidate()
            }
        }
    }

    override fun onDraw(canvas: Canvas) {
        if (frames.isEmpty()) return
        val cx = width / 2f
        val cy = height / 2f
        canvas.withSave {
            translate(cx + zoom.x, cy + zoom.y)
            scale(zoom.scale, zoom.scale)
            translate(-cx, -cy)
            frames.forEachIndexed { index, frame ->
                images.getOrNull(index)?.let { drawBitmap(it, null, frame, paint) }
            }
        }
    }

    // Zoom

    private fun viewSize() = ImageZoom.Size(width.toFloat(), height.toFloat())

    private fun fitted() = ImageZoom.Size(area.width(), area.height())

    private fun setZoom(next: ImageZoom.Zoom) {
        if (next == zoom) return
        val wasZoomed = isZoomed
        zoom = next
        invalidate()
        if (wasZoomed != isZoomed) updateZoomDescription()
    }

    /** A double tap at (x, y), in this view's pixels: zooms in toward it, or back out when zoomed. */
    fun toggleZoom(x: Float, y: Float) {
        zoomTo(ImageZoom.doubleTap(zoom, x, y, viewSize(), fitted()))
    }

    /** Scale and place together, eased in and out as UIScrollView's animated zoom is. */
    private fun zoomTo(target: ImageZoom.Zoom) {
        stopZoom()
        scroller.forceFinished(true)
        val from = zoom
        val animator = ValueAnimator.ofFloat(0f, 1f).setDuration(ImageZoom.ANIMATION_MILLIS.toLong())
        animator.interpolator = AccelerateDecelerateInterpolator()
        animator.addUpdateListener {
            // Within the edges at each step's own scale, so zooming out from an edge never shows the black past it.
            setZoom(ImageZoom.within(ImageZoom.between(from, target, it.animatedValue as Float), viewSize(), fitted()))
            if (it.animatedFraction >= 1f) zoomEnded()
        }
        zoomAnimator = animator
        animator.start()
    }

    /** A zoom came to rest: sharper for a deeper zoom, or back to the screen's size. */
    private fun zoomEnded() {
        updateZoomDescription()
        if (zoom.scale > 1.05f) {
            sharp = false
            loadSharpImages()
        } else if (sharp) {
            sharp = false
            loadScreenImages()
        }
    }

    /**
     * Whether a sideways drag moving by dx is the pager's to turn with:
     * always when not zoomed, and zoomed, once the page is at its edge that
     * way. A finger moving right shows more of the left.
     */
    fun yieldsDrag(dx: Float): Boolean {
        if (!isZoomed) return true
        val limit = ImageZoom.limit(width.toFloat(), area.width(), zoom.scale)
        return if (dx > 0) zoom.x >= limit - 1 else zoom.x <= -limit + 1
    }

    // Touches: the pager watches them first, and lets this view have a pinch, and a pan while zoomed.

    private val scaleDetector = ScaleGestureDetector(
        context,
        object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
            override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
                stopZoom()
                scroller.forceFinished(true)
                pinched = true
                return true
            }

            override fun onScale(detector: ScaleGestureDetector): Boolean {
                // A little past fitted, which springs back once let go, as UIScrollView's bounce.
                val scale = (zoom.scale * detector.scaleFactor).coerceIn(MIN_PINCH, MAX_ZOOM)
                val fx = detector.focusX - width / 2f
                val fy = detector.focusY - height / 2f
                val grown = scale / zoom.scale
                val x = fx - (fx - zoom.x) * grown
                val y = fy - (fy - zoom.y) * grown
                setZoom(ImageZoom.within(ImageZoom.Zoom(scale, x, y), viewSize(), fitted()))
                return true
            }
        },
    ).apply { isQuickScaleEnabled = false }

    private var lastX = 0f
    private var lastY = 0f
    private var pinched = false
    private var velocity: VelocityTracker? = null
    private val flingSlop = ViewConfiguration.get(context).scaledMinimumFlingVelocity
    private val flingMost = ViewConfiguration.get(context).scaledMaximumFlingVelocity

    @SuppressLint("ClickableViewAccessibility")
    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (frames.isEmpty()) return false
        scaleDetector.onTouchEvent(event)
        val tracker = velocity ?: VelocityTracker.obtain().also { velocity = it }
        tracker.addMovement(event)
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                // A touch stops a glide where it is.
                stopZoom()
                scroller.forceFinished(true)
                pinched = false
                lastX = event.x
                lastY = event.y
            }
            MotionEvent.ACTION_POINTER_DOWN, MotionEvent.ACTION_POINTER_UP -> {
                // From the fingers left down, without a jump.
                val lifted = if (event.actionMasked == MotionEvent.ACTION_POINTER_UP) event.actionIndex else -1
                val (x, y) = focus(event, lifted)
                lastX = x
                lastY = y
            }
            MotionEvent.ACTION_MOVE -> {
                val (x, y) = focus(event, -1)
                if (!scaleDetector.isInProgress && isZoomed) {
                    val limitX = ImageZoom.limit(width.toFloat(), area.width(), zoom.scale)
                    val limitY = ImageZoom.limit(height.toFloat(), area.height(), zoom.scale)
                    setZoom(
                        ImageZoom.Zoom(
                            zoom.scale,
                            ImageZoom.pan(zoom.x, x - lastX, limitX, width.toFloat()),
                            ImageZoom.pan(zoom.y, y - lastY, limitY, height.toFloat()),
                        ),
                    )
                }
                lastX = x
                lastY = y
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                tracker.computeCurrentVelocity(1000, flingMost.toFloat())
                val vx = tracker.xVelocity
                val vy = tracker.yVelocity
                tracker.recycle()
                velocity = null
                released(if (pinched || event.actionMasked == MotionEvent.ACTION_CANCEL) 0f else vx, if (pinched) 0f else vy)
            }
        }
        return true
    }

    private fun focus(event: MotionEvent, skip: Int): Pair<Float, Float> {
        var x = 0f
        var y = 0f
        var count = 0
        for (index in 0 until event.pointerCount) {
            if (index == skip) continue
            x += event.getX(index)
            y += event.getY(index)
            count += 1
        }
        return if (count == 0) event.x to event.y else x / count to y / count
    }

    /** Every finger lifted: zoomed out past fitted springs back; zoomed in glides on and settles within its edges. */
    private fun released(vx: Float, vy: Float) {
        if (zoom.scale < 1f) {
            zoomTo(ImageZoom.Zoom.Fitted)
            return
        }
        if (!isZoomed) {
            if (zoom != ImageZoom.Zoom.Fitted) zoomTo(ImageZoom.Zoom.Fitted)
            return
        }
        val limitX = ImageZoom.limit(width.toFloat(), area.width(), zoom.scale).toInt()
        val limitY = ImageZoom.limit(height.toFloat(), area.height(), zoom.scale).toInt()
        val x = zoom.x.roundToInt()
        val y = zoom.y.roundToInt()
        val fast = abs(vx) >= flingSlop || abs(vy) >= flingSlop
        if (fast) {
            scroller.fling(x, y, vx.toInt(), vy.toInt(), -limitX, limitX, -limitY, limitY, width / 10, height / 10)
        } else {
            scroller.springBack(x, y, -limitX, limitX, -limitY, limitY)
        }
        postInvalidateOnAnimation()
        if (pinched) zoomEnded()
        pinched = false
    }

    override fun computeScroll() {
        if (!scroller.computeScrollOffset()) return
        setZoom(ImageZoom.Zoom(zoom.scale, scroller.currX.toFloat(), scroller.currY.toFloat()))
        postInvalidateOnAnimation()
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        // Loads cancelled while it was off the window, as when the pager
        // moves it, start again, or the page would never say it's ready.
        if (!isReady || waiting > 0) {
            loadScreenImages()
        } else if (sharp) {
            sharp = false
            loadSharpImages()
        }
    }

    override fun onDetachedFromWindow() {
        super.onDetachedFromWindow()
        stopZoom()
        loads.forEach { it.cancel() }
        loads.clear()
    }

    companion object {
        /** How far a pinch or TalkBack zooms in, past fitted. */
        const val MAX_ZOOM = 4f

        /** How far a pinch zooms out past fitted, before springing back. */
        private const val MIN_PINCH = 0.75f
    }
}

/**
 * The scrolled Page flow: every page in one column, edge to edge, as a
 * webtoon is read. Pages decode as they near the screen, at the column's
 * width however tall they are, and only those near the screen are held.
 * A pan, zoomed or not, moves the column, with its own momentum; a pinch
 * or a double tap zooms it, and once a zoomed column rests the pages
 * showing are drawn sharp.
 */
@SuppressLint("ViewConstructor")
class PageStripView(
    context: Context,
    private val scope: CoroutineScope,
    private val sizes: List<PageSize>,
    private val cache: PageBitmaps,
    startPage: Int,
    private val label: (Int) -> String,
) : View(context) {
    /** The reader scrolled to another page or screen. */
    var onMove: (() -> Unit)? = null

    /** Called once the page it opened at has its image. */
    var onReady: (() -> Unit)? = null

    /** Each page's place in the column at zoom 1: the column's width, its height in proportion. */
    private var frames: List<RectF> = emptyList()
    private var columnHeight = 0f

    /** The pages near the screen, with their images. */
    private val tiles = mutableMapOf<Int, Tile>()
    private var tiled: IntRange? = null

    /** The page the reader is on: the one a quarter of the way down the screen, or the last once the column is at its end. */
    var page = startPage
        private set

    /** Which screen's worth down the column shows, for timing reading per screen as the web reader does. */
    var screen = 0
        private set
    private var pending: Int? = startPage
    private var laidOut = 0 to 0
    private var ready = false
    private var screenBase = 0f to 0

    /** The zoom, from 1 to 4, and the top left of what shows, in zoomed pixels. */
    private var zoom = 1f
    private var offsetX = 0f
    private var offsetY = 0f
    private val scroller = OverScroller(context)
    private var zoomAnimator: ValueAnimator? = null

    /** Stops a zoom under way, which then no longer counts as moving. */
    private fun stopZoom() {
        zoomAnimator?.cancel()
        zoomAnimator = null
    }
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG or Paint.ANTI_ALIAS_FLAG)

    /** The last touch came down on a moving column, which it only stopped. */
    private var touchStoppedScroll = false

    val isZoomed: Boolean get() = zoom > 1.01f

    private class Tile {
        var image: Bitmap? = null
        var shownPixel = 0
        var load: Job? = null
    }

    init {
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_YES
        ViewCompat.addAccessibilityAction(this, context.getString(R.string.reader_zoom_in)) { _, _ ->
            setZoom(zoom * 2, width / 2f, height / 2f)
            true
        }
        ViewCompat.addAccessibilityAction(this, context.getString(R.string.reader_zoom_out)) { _, _ ->
            setZoom(zoom / 2, width / 2f, height / 2f)
            true
        }
        contentDescription = label(page)
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        if (w <= 0) return
        val relaid = w != laidOut.first || frames.isEmpty()
        laidOut = w to h
        val keep = pending ?: page
        val wasZoomed = isZoomed
        stopZoom()
        scroller.forceFinished(true)
        if (relaid) layOutColumn()
        // Only the height changing, as in split screen, leaves the column as
        // it was, so the reader stays where they were rather than going back
        // to the top of the page.
        val top = PageLayout.stripTopAfterResize(relaid, pending != null, offsetY, zoom, columnHeight, h.toFloat())
        zoom = 1f
        offsetX = 0f
        if (top == null) {
            go(keep, reporting = false)
            return
        }
        offsetY = top
        rebaseScreens()
        tiled = null
        showTiles()
        // Back to the column's size, from sharper zoomed in.
        if (wasZoomed) sharpenVisiblePages()
        invalidate()
    }

    /** Places every page down the column at the screen's width. */
    private fun layOutColumn() {
        val width = width.toFloat()
        var top = 0f
        frames = sizes.map { size ->
            val height = max(1f, (width * size.height / max(size.width, 1.0)).roundToInt().toFloat())
            RectF(0f, top, width, top + height).also { top += height }
        }
        columnHeight = top
        for (tile in tiles.values) tile.load?.cancel()
        tiles.clear()
        tiled = null
    }

    /** Scrolls page to the top, or as far as the column goes. reporting is false when the reader stays where they were, as on rotation. */
    fun go(page: Int, reporting: Boolean = true) {
        if (page !in sizes.indices) return
        if (laidOut.first <= 0 || page !in frames.indices) {
            pending = page
            return
        }
        pending = null
        scroller.forceFinished(true)
        offsetY = min(frames[page].top * zoom, bottomOffset())
        clampX()
        // The page asked for, even where the column's end stops it short of the top.
        this.page = page
        contentDescription = label(page)
        if (reporting) screen = currentScreen()
        rebaseScreens()
        showTiles()
        invalidate()
        if (reporting) onMove?.invoke()
    }

    private fun bottomOffset() = max(0f, columnHeight * zoom - height)

    private fun rightOffset() = max(0f, width * zoom - width)

    private fun clampX() {
        offsetX = offsetX.coerceIn(0f, rightOffset())
    }

    /** Screens as they show, zoom and all, counted from where the last zoom or layout left off. */
    private fun currentScreen(): Int = screenBase.second + ((offsetY - screenBase.first) / max(1, height)).roundToInt()

    private fun rebaseScreens() {
        screenBase = offsetY to screen
    }

    /** The page at y down the column, at zoom 1. */
    private fun pageAt(y: Float): Int {
        var low = 0
        var high = frames.size - 1
        while (low < high) {
            val middle = (low + high + 1) / 2
            if (frames[middle].top <= y) low = middle else high = middle - 1
        }
        return max(0, low)
    }

    /** Whether the tap ending now only stopped the column, which it answers once. */
    fun takeStoppedScroll(): Boolean = touchStoppedScroll.also { touchStoppedScroll = false }

    // Moving

    private fun moved(byReader: Boolean) {
        showTiles()
        invalidate()
        if (byReader) updatePlace()
    }

    private fun updatePlace() {
        if (pending != null || frames.isEmpty()) return
        val top = offsetY / zoom
        val visibleHeight = height / zoom
        val atEnd = offsetY + height >= columnHeight * zoom - 1
        val item = if (atEnd) sizes.size - 1 else pageAt(top + visibleHeight * 0.25f)
        val screen = if (zoomAnimator != null) this.screen else currentScreen()
        if (item == page && screen == this.screen) return
        page = item
        this.screen = screen
        contentDescription = label(item)
        onMove?.invoke()
    }

    /** The column is still or the reader let go: pages showing are drawn sharp for the zoom. */
    private fun settled() {
        if (isZoomed) sharpenVisiblePages()
    }

    // Zoom

    /** Zooms to scale around (x, y), in this view's pixels, animated. */
    fun setZoom(scale: Float, x: Float, y: Float) {
        val target = scale.coerceIn(1f, MAX_ZOOM)
        if (abs(target - zoom) <= 0.01f) return
        stopZoom()
        scroller.forceFinished(true)
        val from = zoom
        // The point under (x, y) in the column, kept there as the zoom changes.
        val columnX = (offsetX + x) / from
        val columnY = (offsetY + y) / from
        val animator = ValueAnimator.ofFloat(0f, 1f).setDuration(ImageZoom.ANIMATION_MILLIS.toLong())
        animator.interpolator = AccelerateDecelerateInterpolator()
        animator.addUpdateListener {
            val fraction = it.animatedValue as Float
            applyZoom(from + (target - from) * fraction, columnX, columnY, x, y)
            if (it.animatedFraction >= 1f) {
                zoomAnimator = null
                zoomEnded()
            }
        }
        zoomAnimator = animator
        animator.start()
    }

    /** A double tap at (x, y): zooms in there, or back out when zoomed. */
    fun toggleZoom(x: Float, y: Float) = setZoom(if (isZoomed) 1f else ImageZoom.DOUBLE_TAP, x, y)

    /** Sets the zoom with the column's point (columnX, columnY) under the view's (x, y), within the column's edges. */
    private fun applyZoom(scale: Float, columnX: Float, columnY: Float, x: Float, y: Float) {
        zoom = scale
        offsetX = columnX * scale - x
        offsetY = (columnY * scale - y).coerceIn(0f, bottomOffset())
        clampX()
        moved(byReader = false)
    }

    private fun zoomEnded() {
        rebaseScreens()
        tiled = null
        showTiles()
        // Sharper zoomed in, and back to the column's size zoomed out.
        sharpenVisiblePages()
        updatePlace()
    }

    private fun sharpenVisiblePages() {
        val top = offsetY / zoom
        val bottom = top + height / zoom
        for ((page, tile) in tiles) {
            if (frames[page].bottom > top && frames[page].top < bottom) load(tile, page, keepingShown = true)
        }
    }

    // Pages

    /** Gives the pages near the screen their images, a screen's worth either side, and decodes a few more ahead at the column's size. */
    /** About what a page decoded at the column's width holds. */
    private fun cost(page: Int): Long = frames.getOrNull(page)?.let { it.width().toLong() * it.height().toLong() * 4 } ?: 0

    private fun showTiles() {
        if (frames.isEmpty() || pending != null) return
        val top = offsetY / zoom
        val visibleHeight = height / zoom
        val first = pageAt(max(0f, top - visibleHeight))
        val last = pageAt(top + visibleHeight * 2)
        val range = first..last
        if (tiled == range) return
        tiled = range
        if (zoomAnimator == null) {
            val gone = tiles.keys.filter { it !in range }
            for (page in gone) tiles.remove(page)?.load?.cancel()
        }
        for (page in range) {
            if (tiles[page] != null) continue
            val tile = Tile()
            tiles[page] = tile
            load(tile, page, keepingShown = false)
        }
        // Nearest first, and only what fits in the cache beside the pages
        // showing, so a long strip's prefetches don't push each other out.
        var room = cache.limit - range.sumOf { cost(it) }
        val wanted = range.toMutableSet()
        for (page in listOf(last + 1, first - 1, last + 2, first - 2, last + 3)) {
            if (page !in sizes.indices) continue
            room -= cost(page)
            if (room < 0) break
            wanted += page
            cache.prefetch(page, pixels(page, 1f), PageImageCache.Need.Soon)
        }
        cache.cancel(wanted)
    }

    /** The pixels the page fills, as its longer side, at zoom. */
    private fun pixels(page: Int, scale: Float = zoom): Int {
        val frame = frames.getOrNull(page) ?: return 0
        return ceil(max(frame.width(), frame.height()) * scale).toInt()
    }

    private val isMoving: Boolean get() = !scroller.isFinished || dragging || zoomAnimator != null || scaleDetector.isInProgress

    /**
     * Puts page's image in tile at the zoom's size. Zoomed, a page is held
     * only by its tile: at four times the width, a few would fill the cache.
     * While the column moves, a page coming on screen shows at the column's
     * size; settled() sharpens it. keepingShown leaves the image showing
     * until the new one decodes.
     */
    private fun load(tile: Tile, page: Int, keepingShown: Boolean) {
        val sharp = isZoomed && !isMoving
        val maxPixel = pixels(page, if (sharp) zoom else 1f)
        if (keepingShown && tile.shownPixel == maxPixel && tile.image != null) return
        tile.load?.cancel()
        val keep = !sharp
        if (keep) {
            cache.cached(page, maxPixel)?.let {
                tile.image = it
                tile.shownPixel = maxPixel
                invalidate()
                imageArrived(page)
                return
            }
        }
        if (!keepingShown) {
            // The page at the column's width, when it's kept, shows until the sharper one decodes.
            tile.image = cache.cached(page, pixels(page, 1f))
            tile.shownPixel = 0
        }
        tile.load = scope.launch {
            val image = cache.image(page, maxPixel, PageImageCache.Need.Now, keep)
            if (tiles[page] !== tile) return@launch
            // A page that can't be read is done too, so the reader shows rather than waiting on it.
            if (image != null) {
                tile.image = image
                tile.shownPixel = maxPixel
                invalidate()
            }
            imageArrived(page)
        }
    }

    private fun imageArrived(page: Int) {
        if (ready || page != this.page) return
        ready = true
        onReady?.invoke()
    }

    private val drawRect = RectF()

    override fun onDraw(canvas: Canvas) {
        if (frames.isEmpty()) return
        val rect = drawRect
        for ((page, tile) in tiles) {
            val image = tile.image ?: continue
            val frame = frames[page]
            rect.set(frame.left * zoom - offsetX, frame.top * zoom - offsetY, frame.right * zoom - offsetX, frame.bottom * zoom - offsetY)
            if (rect.bottom < 0 || rect.top > height) continue
            canvas.drawBitmap(image, null, rect, paint)
        }
    }

    // Touches

    private val scaleDetector = ScaleGestureDetector(
        context,
        object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
            override fun onScaleBegin(detector: ScaleGestureDetector): Boolean {
                stopZoom()
                scroller.forceFinished(true)
                return true
            }

            override fun onScale(detector: ScaleGestureDetector): Boolean {
                val scale = (zoom * detector.scaleFactor).coerceIn(1f, MAX_ZOOM)
                applyZoom(scale, (offsetX + detector.focusX) / zoom, (offsetY + detector.focusY) / zoom, detector.focusX, detector.focusY)
                return true
            }

            override fun onScaleEnd(detector: ScaleGestureDetector) {
                zoomEnded()
            }
        },
    ).apply { isQuickScaleEnabled = false }

    private var lastX = 0f
    private var lastY = 0f
    private var dragging = false
    private var downX = 0f
    private var downY = 0f
    private var velocity: VelocityTracker? = null
    private val touchSlop = ViewConfiguration.get(context).scaledTouchSlop
    private val flingSlop = ViewConfiguration.get(context).scaledMinimumFlingVelocity
    private val flingMost = ViewConfiguration.get(context).scaledMaximumFlingVelocity

    @SuppressLint("ClickableViewAccessibility")
    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (frames.isEmpty()) return false
        scaleDetector.onTouchEvent(event)
        val tracker = velocity ?: VelocityTracker.obtain().also { velocity = it }
        tracker.addMovement(event)
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                // A touch on a column still moving only stops it: no tap.
                touchStoppedScroll = !scroller.isFinished && abs(scroller.currVelocity) > flingSlop
                scroller.forceFinished(true)
                dragging = false
                downX = event.x
                downY = event.y
                lastX = event.x
                lastY = event.y
            }
            MotionEvent.ACTION_POINTER_DOWN, MotionEvent.ACTION_POINTER_UP -> {
                dragging = true
                lastX = averageX(event, if (event.actionMasked == MotionEvent.ACTION_POINTER_UP) event.actionIndex else -1)
                lastY = averageY(event, if (event.actionMasked == MotionEvent.ACTION_POINTER_UP) event.actionIndex else -1)
            }
            MotionEvent.ACTION_MOVE -> {
                val x = averageX(event, -1)
                val y = averageY(event, -1)
                if (!dragging && (abs(x - downX) > touchSlop || abs(y - downY) > touchSlop)) {
                    dragging = true
                    parent?.requestDisallowInterceptTouchEvent(true)
                }
                if (dragging && !scaleDetector.isInProgress) {
                    offsetY = (offsetY - (y - lastY)).coerceIn(0f, bottomOffset())
                    offsetX = (offsetX - (x - lastX)).coerceIn(0f, rightOffset())
                    moved(byReader = true)
                }
                lastX = x
                lastY = y
            }
            MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                tracker.computeCurrentVelocity(1000, flingMost.toFloat())
                val vx = tracker.xVelocity
                val vy = tracker.yVelocity
                tracker.recycle()
                velocity = null
                val wasDragging = dragging
                dragging = false
                if (wasDragging && (abs(vx) >= flingSlop || abs(vy) >= flingSlop) && !scaleDetector.isInProgress) {
                    scroller.fling(
                        offsetX.roundToInt(), offsetY.roundToInt(), -vx.toInt(), -vy.toInt(),
                        0, rightOffset().toInt(), 0, bottomOffset().toInt(),
                    )
                    postInvalidateOnAnimation()
                } else if (wasDragging) {
                    settled()
                }
            }
        }
        return true
    }

    private fun averageX(event: MotionEvent, skip: Int): Float {
        var sum = 0f
        var count = 0
        for (index in 0 until event.pointerCount) if (index != skip) { sum += event.getX(index); count += 1 }
        return if (count == 0) event.x else sum / count
    }

    private fun averageY(event: MotionEvent, skip: Int): Float {
        var sum = 0f
        var count = 0
        for (index in 0 until event.pointerCount) if (index != skip) { sum += event.getY(index); count += 1 }
        return if (count == 0) event.y else sum / count
    }

    override fun computeScroll() {
        if (!scroller.computeScrollOffset()) return
        offsetX = scroller.currX.toFloat()
        offsetY = scroller.currY.toFloat()
        moved(byReader = true)
        if (scroller.isFinished) settled() else postInvalidateOnAnimation()
    }

    // TalkBack scrolls a screen at a time.

    override fun onInitializeAccessibilityNodeInfo(info: android.view.accessibility.AccessibilityNodeInfo) {
        super.onInitializeAccessibilityNodeInfo(info)
        info.isScrollable = true
        if (offsetY < bottomOffset()) info.addAction(android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD)
        if (offsetY > 0) info.addAction(android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD)
    }

    override fun performAccessibilityAction(action: Int, arguments: android.os.Bundle?): Boolean {
        val step = when (action) {
            android.view.accessibility.AccessibilityNodeInfo.ACTION_SCROLL_FORWARD -> height * 0.9f
            android.view.accessibility.AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD -> -height * 0.9f
            else -> return super.performAccessibilityAction(action, arguments)
        }
        offsetY = (offsetY + step).coerceIn(0f, bottomOffset())
        moved(byReader = true)
        settled()
        return true
    }

    override fun onDetachedFromWindow() {
        super.onDetachedFromWindow()
        stopZoom()
        for (tile in tiles.values) tile.load?.cancel()
    }

    override fun onAttachedToWindow() {
        super.onAttachedToWindow()
        // Tiles whose loads were cancelled while it was off the window load again.
        for ((page, tile) in tiles) if (tile.load?.isCancelled == true) load(tile, page, keepingShown = true)
    }

    companion object {
        const val MAX_ZOOM = 4f
    }
}
