package com.shishobooks.shisho.reader

import android.animation.Animator
import android.animation.AnimatorListenerAdapter
import android.animation.ValueAnimator
import android.annotation.SuppressLint
import android.content.Context
import android.os.Bundle
import android.view.MotionEvent
import android.view.VelocityTracker
import android.view.View
import android.view.ViewConfiguration
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.FrameLayout
import com.shishobooks.shisho.R
import com.shishobooks.shisho.core.PagerTaps
import com.shishobooks.shisho.core.PagerTurns
import com.shishobooks.shisho.core.PagerZones
import com.shishobooks.shisho.core.TurnDirection
import kotlin.math.abs
import kotlin.math.exp

/** What the pager shows and asks about: three pages, and the rules for taps the page itself takes. foliate supplies them ([FoliateSource]). */
interface PagerSource {
    /** The previous, current, and next pages' views, as first stacked. */
    val pagerViews: Triple<View, View, View>

    /** A turn committed: the source's own roles rotate the same way the pager's views did, and the page that came free is sent ahead. */
    fun pagerDidRotate(direction: TurnDirection)

    /**
     * A tap on the current page, at (x, y) in its pixels. True when the page
     * took it, as a link does. resting says no turn is moving or waiting: taps
     * in a run of quick turns are turns, not link taps.
     */
    fun pagerTakesTap(x: Float, y: Float, resting: Boolean): Boolean

    /** A drag may not turn now, as while text is selected. */
    val pagerBlocksDrag: Boolean

    /** A turn is about to start. */
    fun pagerWillTurn()

    /** Any input on the page, for timing reading. */
    fun pagerSawInput()

    /** The middle of the page was tapped. */
    fun pagerToggleChrome()

    /** The controls show, so TalkBack's action hides them. */
    val pagerChromeVisible: Boolean

    /** A turn was asked for whose page isn't laid out yet, or the last one waiting turned or was dropped. */
    fun pagerWaiting(waiting: Boolean)

    /** The pages zoom, so a double tap anywhere zooms rather than being two taps: a single tap waits a moment to see. */
    val pagerZooms: Boolean get() = false

    /** The page showing is zoomed in, so a tap at its side shows the controls rather than turning. */
    val pagerIsZoomed: Boolean get() = false

    /** A double tap at (x, y), in the pager's pixels. */
    fun pagerDoubleTapped(x: Float, y: Float) {}

    /** Whether a sideways drag moving by dx is the pager's to turn with, rather than a zoomed page's to pan. */
    fun pagerAllowsDrag(dx: Float): Boolean = true

    /** Whether the tap ending now only stopped a moving column, which is no tap. Asked once a tap. */
    fun pagerTapOnlyStoppedScroll(): Boolean = false
}

/**
 * The one native pager every File is read in (ADR 0026): pages follow the
 * finger and finish with a spring, edge taps turn, taps queue instead of
 * being dropped, and a page is never revealed before it's ready.
 *
 * The three pages stay in the view, full size and visible, so the covered
 * ones keep drawing. A drag moves the current page and the one it brings in
 * by translation only. When a turn commits, the roles rotate at once, so the
 * page that came free is laid out ahead while the turn still animates.
 *
 * Touches go to the page first, which selects text on a long press and
 * scrolls itself scrolled; the pager takes a drag over only once it's
 * clearly sideways, and judges taps itself as they lift.
 */
@SuppressLint("ViewConstructor")
class PagerView(context: Context) : FrameLayout(context) {
    var source: PagerSource? = null
        private set

    /** Pages turn by dragging and tapping. Off in scrolled mode, the page scrolls itself, a tap only shows the controls, and a clearly sideways drag brings in the section beside. */
    var paging = true
        set(value) {
            if (field == value) return
            field = value
            settle()
        }
    var rightToLeft = false

    /** The plain background shown where a page isn't ready. */
    var backdropColor: Int = android.graphics.Color.WHITE
        set(value) {
            field = value
            backdrop.setBackgroundColor(value)
        }

    val turns = PagerTurns()

    /** Taps on pages that zoom, judged for double taps. */
    private val taps = PagerTaps()

    /** A tap waiting to see whether a second makes it a double tap. */
    private var tapWait: Runnable? = null
    private val backdrop = View(context).apply {
        visibility = GONE
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
    }
    private var back: View? = null
    private var current: View? = null
    private var forward: View? = null
    private var animator: ValueAnimator? = null

    /** Which way the drag going on brings a page in. */
    private var dragDirection: TurnDirection? = null

    /** A finger is dragging the pages sideways. */
    var isDragging = false
        private set
    private var revealed = false
    private var waitingShown = false

    // The touch going on.
    private val touchSlop = ViewConfiguration.get(context).scaledTouchSlop
    private val flingSlop = ViewConfiguration.get(context).scaledMinimumFlingVelocity
    private var downX = 0f
    private var downY = 0f
    private var downAt = 0L

    /** The touch moved past the slop the page's way, or was held: the page's, never a tap or a turn. */
    private var pageOwnsTouch = false
    private var velocity: VelocityTracker? = null

    init {
        clipChildren = true
        addView(backdrop, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        backdrop.setBackgroundColor(backdropColor)
        isFocusable = false
    }

    /** Takes the source's three pages. */
    fun attach(source: PagerSource) {
        this.source = source
        val (b, c, f) = source.pagerViews
        back = b
        current = c
        forward = f
        for (page in listOf(b, f, c)) {
            (page.parent as? android.view.ViewGroup)?.removeView(page)
            addView(page, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        }
        updateAccessibility()
    }

    /** A page's view was replaced, as after its renderer ended: the new one takes its place in the stack. */
    fun replace(old: View, new: View) {
        val index = indexOfChild(old)
        if (index < 0) return
        removeView(old)
        addView(new, index, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT))
        if (back === old) back = new
        if (current === old) current = new
        if (forward === old) forward = new
        updateAccessibility()
    }

    // What the source tells the pager

    /** The page that way changed, as when it landed. */
    fun neighbor(direction: TurnDirection, state: PagerTurns.Neighbor) {
        perform(turns.neighbor(direction, state))
    }

    /** A jump, a reflow, or a layout change: anything moving stops, and both neighbors are laid out again. */
    fun reset() {
        finishAnimation()
        dropWaitingTap()
        turns.reset()
        tellWaiting()
        settle()
    }

    // Turning

    /** Turns a page, now or once the page that way is ready. */
    fun turn(direction: TurnDirection) {
        if (!paging) return
        finishAnimation()
        perform(turns.ask(direction))
    }

    /** TalkBack's scroll: a page paginated, the section beside scrolled. False when there's nowhere to go yet. */
    fun accessibilityTurn(direction: TurnDirection): Boolean {
        if (!paging) return slide(direction)
        turn(direction)
        return true
    }

    private fun perform(action: PagerTurns.Action) {
        tellWaiting()
        if (action !is PagerTurns.Action.Turn) return
        finishAnimation()
        source?.pagerWillTurn()
        prepare(action.direction)
        place(0f, action.direction)
        animate(action.direction, commit = true, velocity = 0f)
        tellWaiting()
    }

    private fun tellWaiting() {
        val waiting = turns.queued != 0
        if (waiting != waitingShown) {
            waitingShown = waiting
            source?.pagerWaiting(waiting)
        }
    }

    /**
     * Scrolled, a pull past a section's end or start: the section beside
     * slides in from below or above over this one, which moves a little the
     * other way. False when its page isn't ready.
     */
    fun slide(direction: TurnDirection): Boolean {
        if (!turns.available(direction)) return false
        finishAnimation()
        source?.pagerWillTurn()
        val outgoing = current ?: return false
        val incoming = page(direction) ?: return false
        val from = if (direction == TurnDirection.Forward) 1f else -1f
        val travel = height.toFloat()
        backdrop.visibility = GONE
        incoming.bringToFront()
        incoming.translationX = 0f
        incoming.translationY = from * travel
        run(SLIDE_MS, 0f, from * travel, 0f) { y ->
            incoming.translationY = y
            outgoing.translationY = (y - from * travel) * 0.25f
        }
        rotate(direction)
        return true
    }

    private fun page(direction: TurnDirection) = if (direction == TurnDirection.Forward) forward else back

    /** Which side of the screen the page that way comes in from: +1 the right, -1 the left. */
    private fun side(direction: TurnDirection) = if ((direction == TurnDirection.Forward) != rightToLeft) 1f else -1f

    /** Puts the page that way right under the current one, or the plain backdrop when it isn't ready, so a drag never shows a stale page. */
    private fun prepare(direction: TurnDirection) {
        page(direction.opposite)?.translationX = 0f
        revealed = turns.available(direction)
        val current = current ?: return
        val under = if (revealed) {
            backdrop.visibility = GONE
            page(direction)
        } else {
            page(direction)?.translationX = 0f
            backdrop.visibility = VISIBLE
            backdrop
        } ?: return
        // Just under the current page, which stays on top.
        under.bringToFront()
        current.bringToFront()
    }

    private fun place(dx: Float, direction: TurnDirection) {
        current?.translationX = dx
        if (revealed) page(direction)?.translationX = dx + side(direction) * width
    }

    private fun animate(direction: TurnDirection, commit: Boolean, velocity: Float) {
        val outgoing = current ?: return
        val incoming = page(direction)
        val target = if (commit) -side(direction) * width else 0f
        val moveIncoming = revealed
        val offset = side(direction) * width
        run(if (velocity == 0f) TURN_MS else FLICK_MS, velocity, outgoing.translationX, target) { x ->
            outgoing.translationX = x
            if (moveIncoming) incoming?.translationX = x + offset
        }
        // The page that comes free sits under both moving pages, so it can
        // start laying out its new page while the turn animates.
        if (commit) rotate(direction)
    }

    /**
     * Moves from start to target with a critically damped spring, which
     * starts at velocity (pixels a second) and settles in about ms, calling
     * step with each place.
     */
    private fun run(ms: Long, velocity: Float, start: Float, target: Float, step: (Float) -> Unit) {
        finishAnimation()
        val distance = start - target
        // e^(-wt)(1 + wt) is 0.1% at wt ≈ 9.2, so it's settled by ms.
        val omega = 9.2 / (ms / 1000.0)
        val v0 = velocity.toDouble()
        val animator = ValueAnimator.ofFloat(0f, 1f).setDuration(ms)
        animator.interpolator = null
        animator.addUpdateListener {
            val t = it.animatedFraction * ms / 1000.0
            val place = target + (distance + (v0 + omega * distance) * t) * exp(-omega * t)
            step(if (it.animatedFraction >= 1f) target else place.toFloat())
        }
        animator.addListener(object : AnimatorListenerAdapter() {
            override fun onAnimationEnd(animation: Animator) {
                if (this@PagerView.animator !== animator) return
                this@PagerView.animator = null
                settle()
            }
        })
        this.animator = animator
        animator.start()
    }

    private fun rotate(direction: TurnDirection) {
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
        turns.committed(direction)
        updateAccessibility()
        source?.pagerDidRotate(direction)
    }

    /** Jumps a moving turn to its end, so nothing is ever left between two pages when the next one starts. */
    private fun finishAnimation() {
        animator?.end()
    }

    /** Every page square in the frame, the current one on top. */
    private fun settle() {
        if (animator != null) return
        for (page in listOfNotNull(back, current, forward)) {
            page.translationX = 0f
            page.translationY = 0f
        }
        current?.bringToFront()
        backdrop.visibility = GONE
    }

    val isResting: Boolean get() = animator == null && turns.queued == 0

    // Touches

    override fun onInterceptTouchEvent(event: MotionEvent): Boolean = handle(event, intercepting = true)

    @SuppressLint("ClickableViewAccessibility")
    override fun onTouchEvent(event: MotionEvent): Boolean = handle(event, intercepting = false)

    /**
     * One touch event, seen before the page while intercepting, and after
     * once the pager has the touch. Returns whether the pager takes it.
     */
    private fun handle(event: MotionEvent, intercepting: Boolean): Boolean {
        val tracker = velocity ?: VelocityTracker.obtain().also { velocity = it }
        tracker.addMovement(event)
        when (event.actionMasked) {
            MotionEvent.ACTION_DOWN -> {
                downX = event.x
                downY = event.y
                downAt = event.eventTime
                pageOwnsTouch = false
                // The page under the finger takes the touch; the pager
                // watches, or has it when there's no page to take it.
                return !intercepting
            }
            MotionEvent.ACTION_POINTER_DOWN -> pageOwnsTouch = true
            MotionEvent.ACTION_MOVE -> {
                if (isDragging) {
                    dragChanged(event.x - downX)
                    return true
                }
                if (pageOwnsTouch) return false
                val dx = event.x - downX
                val dy = event.y - downY
                if (abs(dx) < touchSlop && abs(dy) < touchSlop) return !intercepting
                // A press held still this long is the page's: selection.
                val held = event.eventTime - downAt >= ViewConfiguration.getLongPressTimeout()
                val sideways = if (paging) abs(dx) > abs(dy) else abs(dx) > abs(dy) * 2
                // A zoomed page pans to its edge before a drag turns.
                if (held || !sideways || source?.pagerBlocksDrag == true || source?.pagerAllowsDrag(dx) == false) {
                    pageOwnsTouch = true
                    return false
                }
                source?.pagerSawInput()
                dragBegan()
                // From where the finger is now, without a jump of the slop.
                downX = event.x - (if (dx > 0) touchSlop else -touchSlop)
                dragChanged(event.x - downX)
                parent?.requestDisallowInterceptTouchEvent(true)
                return true
            }
            MotionEvent.ACTION_UP -> {
                val wasDragging = isDragging
                tracker.computeCurrentVelocity(1000)
                val vx = tracker.xVelocity
                recycleVelocity()
                if (wasDragging) {
                    dragEnded(event.x - downX, if (abs(vx) >= flingSlop) vx else 0f, completed = true)
                    return true
                }
                val tapped = !pageOwnsTouch && event.eventTime - downAt < ViewConfiguration.getLongPressTimeout()
                if (tapped) {
                    source?.pagerSawInput()
                    tapped(event.x, event.y)
                }
                return false
            }
            MotionEvent.ACTION_CANCEL -> {
                recycleVelocity()
                if (isDragging) dragEnded(event.x - downX, 0f, completed = false)
                return false
            }
        }
        return isDragging
    }

    private fun recycleVelocity() {
        velocity?.recycle()
        velocity = null
    }

    /**
     * A tap at (x, y), in the pager's pixels. On pages that zoom, a double
     * tap zooms anywhere on the page, so a tap that may be the first of one
     * waits a moment; taps in a run of turns don't.
     */
    private fun tapped(x: Float, y: Float) {
        val source = source ?: return
        // Judged now, for this touch: a later one can't change it, nor can it make half of a double tap.
        if (source.pagerTapOnlyStoppedScroll()) return
        if (!source.pagerZooms) {
            single(x, y)
            return
        }
        val turnsPage = paging && !source.pagerIsZoomed && PagerZones.tap(x / maxOf(1, width), rightToLeft) != PagerZones.Tap.Chrome
        // In dp, as the rule's reach is written for iOS's points.
        val density = resources.displayMetrics.density
        val result = taps.tap(now(), PagerTaps.Point(x / density, y / density), turnsPage)
        result.flush?.let { single(it.x * density, it.y * density) }
        when (result.decision) {
            PagerTaps.Decision.Single -> single(x, y)
            PagerTaps.Decision.Double -> {
                tapWait?.let(::removeCallbacks)
                tapWait = null
                source.pagerDoubleTapped(x, y)
            }
            PagerTaps.Decision.Wait -> {
                tapWait?.let(::removeCallbacks)
                val wait = Runnable {
                    tapWait = null
                    taps.expired()?.let { single(it.x * density, it.y * density) }
                }
                tapWait = wait
                postDelayed(wait, (PagerTaps.DOUBLE_TAP_WINDOW * 1000).toLong())
            }
        }
    }

    /** Forgets a tap waiting to see whether it's a double tap, which meant the page before a jump. */
    private fun dropWaitingTap() {
        tapWait?.let(::removeCallbacks)
        tapWait = null
        taps.expired()
    }

    /** A tap still waiting to see whether it's a double tap acts now, as a drag starting came after it. */
    private fun flushWaitingTap() {
        val waiting = taps.expired() ?: return
        tapWait?.let(::removeCallbacks)
        tapWait = null
        val density = resources.displayMetrics.density
        single(waiting.x * density, waiting.y * density)
    }

    private fun now(): Double = android.os.SystemClock.uptimeMillis() / 1000.0

    /** A single tap at (x, y), in the pager's pixels: the page's own, as a link, or a turn or the controls by where it lands. */
    private fun single(x: Float, y: Float) {
        if (source?.pagerTakesTap(x, y, isResting) == true) return
        if (!paging) {
            source?.pagerToggleChrome()
            return
        }
        tap(x / maxOf(1, width))
    }

    /** A tap at fraction of the width: the outer thirds turn, the middle shows the controls. */
    fun tap(fraction: Float) {
        when (val zone = PagerZones.tap(fraction, rightToLeft)) {
            is PagerZones.Tap.Turn -> {
                // A run of taps through the pages, which then turn at once.
                // Not a swipe's turn, nor a tap at the book's end, which
                // turns nothing: a double tap there still zooms.
                if (turns.state(zone.direction) != PagerTurns.Neighbor.Edge) taps.turned(now())
                turn(zone.direction)
            }
            PagerZones.Tap.Chrome -> source?.pagerToggleChrome()
        }
    }

    private fun dragBegan() {
        flushWaitingTap()
        isDragging = true
        finishAnimation()
        turns.dragBegan()
        dragDirection = null
    }

    private fun dragChanged(dx: Float) {
        val direction = PagerZones.direction(dx, rightToLeft) ?: return
        // A page that lands mid-drag is put under the finger then.
        if (direction != dragDirection || turns.available(direction) != revealed) {
            if (direction != dragDirection) source?.pagerWillTurn()
            dragDirection = direction
            prepare(direction)
        }
        // Without a page to bring in, the drag only gives a little.
        place(if (revealed) dx else dx * 0.2f, direction)
    }

    private fun dragEnded(dx: Float, velocity: Float, completed: Boolean) {
        isDragging = false
        val direction = dragDirection
        if (direction == null) {
            turns.dragEnded(TurnDirection.Forward, asked = false, revealed = false)
            settle()
            // A page that landed while the finger was down can turn now.
            perform(turns.drain())
            return
        }
        dragDirection = null
        // In points a second, as the rule is written for iOS's points.
        val density = resources.displayMetrics.density
        val asked = completed && PagerZones.asksToTurn(dx / density, velocity / density, width / density)
        val release = turns.dragEnded(direction, asked, revealed)
        animate(direction, release == PagerTurns.Release.Commit, velocity)
        perform(turns.drain())
    }

    // Accessibility

    private fun updateAccessibility() {
        // TalkBack reads the current page; the others are off screen.
        for (page in listOfNotNull(back, forward)) page.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO_HIDE_DESCENDANTS
        current?.importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_AUTO
    }

    override fun onInitializeAccessibilityNodeInfo(info: AccessibilityNodeInfo) {
        super.onInitializeAccessibilityNodeInfo(info)
        // TalkBack's scroll gestures turn pages from anywhere on the page.
        info.isScrollable = true
        val words = if (paging) R.string.reader_next_page to R.string.reader_previous_page else R.string.reader_next_chapter to R.string.reader_previous_chapter
        info.addAction(AccessibilityNodeInfo.AccessibilityAction(R.id.reader_action_forward, context.getString(words.first)))
        info.addAction(AccessibilityNodeInfo.AccessibilityAction(R.id.reader_action_back, context.getString(words.second)))
        info.addAction(AccessibilityNodeInfo.AccessibilityAction(R.id.reader_action_controls, context.getString(if (source?.pagerChromeVisible == true) R.string.reader_hide_controls else R.string.reader_show_controls)))
        info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_FORWARD)
        info.addAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_SCROLL_BACKWARD)
    }

    override fun performAccessibilityAction(action: Int, arguments: Bundle?): Boolean = when (action) {
        R.id.reader_action_forward, AccessibilityNodeInfo.ACTION_SCROLL_FORWARD -> accessibilityTurn(TurnDirection.Forward)
        R.id.reader_action_back, AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD -> accessibilityTurn(TurnDirection.Back)
        R.id.reader_action_controls -> {
            source?.pagerToggleChrome()
            true
        }
        else -> super.performAccessibilityAction(action, arguments)
    }

    /** Lets the pages go, as the reader closes. */
    fun detach() {
        dropWaitingTap()
        animator?.cancel()
        animator = null
        removeAllViews()
        source = null
    }

    private companion object {
        const val TURN_MS = 300L
        const val FLICK_MS = 350L
        const val SLIDE_MS = 400L
    }
}
