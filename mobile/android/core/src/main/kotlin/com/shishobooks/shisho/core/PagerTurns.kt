package com.shishobooks.shisho.core

import kotlin.math.hypot

/** Which way a page turn goes through the book. */
enum class TurnDirection(val step: Int) {
    Back(-1),
    Forward(1),
    ;

    val opposite: TurnDirection get() = if (this == Forward) Back else Forward
}

/**
 * When the pager turns (ADR 0026). It holds no views: the pager asks it what
 * a tap, a release, or a page landing means, and does that.
 *
 * The pages on either side of the current one are laid out ahead. A turn
 * toward a page that isn't ready yet queues and happens as soon as the page
 * lands, so fast taps and flicks are never dropped, and a page is never
 * revealed before it's ready.
 */
class PagerTurns {
    /** A page next to the current one. */
    enum class Neighbor {
        /** Being laid out. */
        Pending,

        /** Laid out and painted, one page from the current one. */
        Ready,

        /** The book has no page this way. */
        Edge,
    }

    sealed interface Action {
        data object None : Action

        data class Turn(val direction: TurnDirection) : Action
    }

    enum class Release { Commit, SpringBack }

    private var back = Neighbor.Pending
    private var forward = Neighbor.Pending

    /** Turns asked for while the page that way was still being laid out, signed by direction. */
    var queued = 0
        private set
    private var dragging = false

    fun state(direction: TurnDirection): Neighbor = if (direction == TurnDirection.Forward) forward else back

    fun available(direction: TurnDirection): Boolean = state(direction) == Neighbor.Ready

    private fun set(direction: TurnDirection, state: Neighbor) {
        if (direction == TurnDirection.Forward) forward = state else back = state
    }

    /**
     * A tap or a key asks for a turn. It turns now, or queues behind the
     * turns already waiting. Every tap counts: one the other way cancels a
     * queued turn, and turns back once it outnumbers them.
     */
    fun ask(direction: TurnDirection): Action {
        if (queued == 0) {
            if (available(direction)) return Action.Turn(direction)
            if (state(direction) == Neighbor.Edge) return Action.None
        }
        queued += direction.step
        return drain()
    }

    /** The page that way changed, as when it landed: a turn waiting for it happens now. */
    fun neighbor(direction: TurnDirection, state: Neighbor): Action {
        set(direction, state)
        return drain()
    }

    /** The next queued turn, when its page is ready and no finger is down. */
    fun drain(): Action {
        if (queued == 0 || dragging) return Action.None
        val direction = if (queued > 0) TurnDirection.Forward else TurnDirection.Back
        if (state(direction) == Neighbor.Edge) {
            queued = 0
            return Action.None
        }
        if (!available(direction)) return Action.None
        queued -= direction.step
        return Action.Turn(direction)
    }

    fun dragBegan() {
        dragging = true
    }

    /**
     * A drag let go. asked is whether it went far or fast enough to turn,
     * and revealed whether the page that way was put under the finger,
     * rather than the plain backdrop shown while it was laid out: a turn only
     * commits onto what was revealed. A turn asked for onto a page still
     * being laid out queues, as a tap does; a drag that springs back leaves
     * the taps queued before it.
     */
    fun dragEnded(direction: TurnDirection, asked: Boolean, revealed: Boolean): Release {
        dragging = false
        val commit = asked && revealed && available(direction)
        if (asked && !commit && state(direction) != Neighbor.Edge) queued += direction.step
        return if (commit) Release.Commit else Release.SpringBack
    }

    /** A turn committed: the old current page is the ready one behind, and the page that was behind it is moved ahead, to be laid out again. */
    fun committed(direction: TurnDirection) {
        set(direction.opposite, Neighbor.Ready)
        set(direction, Neighbor.Pending)
    }

    /** A jump, a reflow, or a new book: both neighbors are laid out again, and nothing queued still applies. */
    fun reset() {
        back = Neighbor.Pending
        forward = Neighbor.Pending
        queued = 0
    }
}

/** Where taps and drags turn, by Reading Direction: in a right-to-left book the left edge goes forward. Sizes are in dp. */
object PagerZones {
    /** How far from a link a tap still follows it, in the middle of the page. */
    const val LINK_SLOP = 24f

    /** A flick this fast, in dp a second, turns however short the drag. */
    const val FLICK = 300f

    sealed interface Tap {
        data class Turn(val direction: TurnDirection) : Tap

        data object Chrome : Tap
    }

    /** A tap at fraction of the page's width: the outer thirds turn, the middle shows or hides the controls. */
    fun tap(fraction: Float, rightToLeft: Boolean): Tap = when {
        fraction < 1f / 3 -> Tap.Turn(if (rightToLeft) TurnDirection.Forward else TurnDirection.Back)
        fraction > 2f / 3 -> Tap.Turn(if (rightToLeft) TurnDirection.Back else TurnDirection.Forward)
        else -> Tap.Chrome
    }

    /**
     * How far from a link a tap at fraction of the page's width still
     * follows it. In the edge thirds, where a tap turns the page, only a tap
     * on the link does: a page of links, as a book's own contents, would
     * otherwise leave nowhere to turn. A note reference, too small to hit,
     * keeps its reach everywhere.
     */
    fun linkSlop(fraction: Float): Float = if (fraction < 1f / 3 || fraction > 2f / 3) 0f else LINK_SLOP

    /** The page a drag brings in: a finger moving left brings in the page on the right. */
    fun direction(dragX: Float, rightToLeft: Boolean): TurnDirection? {
        if (dragX == 0f) return null
        return if ((dragX < 0) != rightToLeft) TurnDirection.Forward else TurnDirection.Back
    }

    /** Whether a release asks to turn: past a quarter of the width, or a flick the way it was dragged, and never a flick back. */
    fun asksToTurn(dragX: Float, velocity: Float, width: Float): Boolean {
        if (dragX < 0) return (dragX < -width * 0.25f || velocity < -FLICK) && velocity < FLICK
        return (dragX > width * 0.25f || velocity > FLICK) && velocity > -FLICK
    }
}

/**
 * When a tap on a page that zooms is a tap and when it's half of a double
 * tap, which zooms anywhere on the page. A tap waits a moment to see whether
 * a second follows close by; taps in a run of turns, as when tapping through
 * pages quickly, act at once, so tapping through stays quick and only the
 * first turn of a run waits. Times are in seconds, places in dp.
 */
class PagerTaps {
    data class Point(val x: Float, val y: Float)

    enum class Decision {
        /** A tap: act on it now. */
        Single,

        /** Maybe the first of a double tap: act on it once the window passes with no second ([expired]). */
        Wait,

        /** The second of a double tap. */
        Double,
    }

    /** What a tap means, and an earlier tap still waiting, which isn't half of a double tap with this one: act on it first. */
    data class Result(val decision: Decision, val flush: Point?)

    private var pending: Pair<Double, Point>? = null
    private var lastTurn: Double? = null

    /** A tap at point, at time. turns says whether it would turn a page on its own. */
    fun tap(time: Double, point: Point, turns: Boolean): Result {
        var flush: Point? = null
        pending?.let { (at, where) ->
            pending = null
            val near = hypot(point.x - where.x, point.y - where.y) <= DOUBLE_TAP_REACH
            if (time - at <= DOUBLE_TAP_WINDOW && near) return Result(Decision.Double, null)
            flush = where
        }
        val last = lastTurn
        if (turns && last != null && time - last <= TURN_RUN) return Result(Decision.Single, flush)
        pending = time to point
        return Result(Decision.Wait, flush)
    }

    /** The window passed with no second tap: the tap waiting, to act on now, if there is one. */
    fun expired(): Point? = pending?.second.also { pending = null }

    /** A tap turned a page. */
    fun turned(time: Double) {
        lastTurn = time
    }

    companion object {
        /**
         * How soon a second tap has to follow for a double tap, which is also
         * how long a single tap waits: well under the system's, so a tap that
         * turns a page doesn't feel slow.
         */
        const val DOUBLE_TAP_WINDOW = 0.175

        /** How near the first a second tap has to land. */
        const val DOUBLE_TAP_REACH = 50f

        /** How long after a turn a tap that turns still acts at once. */
        const val TURN_RUN = 0.8
    }
}
