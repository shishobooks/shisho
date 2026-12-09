package com.shishobooks.shisho.core

import kotlin.math.E
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.ln
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sign
import kotlin.math.sqrt

/**
 * Zooming a picture from the book, shown on its own, as the iOS app's
 * ZoomView does: fitted to the view at first, a double tap zooms in 2.5
 * times with the point tapped brought to the middle, as far as the
 * picture's edges allow, and another zooms back out. Zoomed in, it moves as
 * UIScrollView does: past its edges on a rubber band, gliding on after a
 * flick, and springing back to an edge it went past. Sizes and offsets are
 * in pixels, speeds in pixels a second; an offset moves the zoomed picture
 * from the middle of the view.
 */
object ImageZoom {
    /** How far a pinch zooms in, past the fitted size, for a picture no larger than six views. */
    const val MAX = 6f

    /**
     * How far a pinch zooms in, past the fitted size: [MAX], or the
     * picture's own size when that's further, as iOS's maximum zoom of
     * max(fit * 6, 1) is.
     */
    fun most(view: Size, image: Size): Float {
        if (image.width <= 0f || image.height <= 0f || view.width <= 0f || view.height <= 0f) return MAX
        val fit = min(view.width / image.width, view.height / image.height)
        return max(MAX, 1f / fit)
    }

    /**
     * zoom scaled by factor, between fitted and most, keeping what shows in
     * the middle of the view there and the picture within its edges, as
     * UIScrollView's setZoomScale does: TalkBack's zoom in and out.
     */
    fun stepped(zoom: Zoom, factor: Float, view: Size, fitted: Size, most: Float): Zoom {
        val scale = (zoom.scale * factor).coerceIn(1f, most)
        if (scale <= 1f) return Zoom.Fitted
        val limitX = limit(view.width, fitted.width, scale)
        val limitY = limit(view.height, fitted.height, scale)
        val grown = scale / zoom.scale
        return Zoom(scale, (zoom.x * grown).coerceIn(-limitX, limitX), (zoom.y * grown).coerceIn(-limitY, limitY))
    }

    /** How far a double tap zooms in. */
    const val DOUBLE_TAP = 2.5f

    /** How long a double tap's zoom takes, in milliseconds: UIScrollView's animated zoom, ease in and out. */
    const val ANIMATION_MILLIS = 300

    data class Size(val width: Float, val height: Float)

    data class Zoom(val scale: Float, val x: Float, val y: Float) {
        companion object {
            val Fitted = Zoom(1f, 0f, 0f)
        }
    }

    /** The picture's size fitted to the view, keeping its shape, grown when it's smaller. */
    fun fitted(view: Size, image: Size): Size {
        if (image.width <= 0f || image.height <= 0f) return view
        val fit = min(view.width / image.width, view.height / image.height)
        return Size(image.width * fit, image.height * fit)
    }

    /** How far the picture can move either way along one side at scale, so its edge never comes in past the view's. */
    fun limit(view: Float, fitted: Float, scale: Float): Float = max(0f, (fitted * scale - view) / 2)

    /** Where a double tap at x, y in the view goes from zoom: in, toward the tap, or back out when already in. */
    fun doubleTap(zoom: Zoom, x: Float, y: Float, view: Size, fitted: Size): Zoom {
        if (zoom.scale > 1.01f) return Zoom.Fitted
        val scale = DOUBLE_TAP
        val limitX = limit(view.width, fitted.width, scale)
        val limitY = limit(view.height, fitted.height, scale)
        return Zoom(
            scale,
            ((view.width / 2 - x) * scale).coerceIn(-limitX, limitX),
            ((view.height / 2 - y) * scale).coerceIn(-limitY, limitY),
        )
    }

    /** How far a drag just past an edge moves the picture, of the finger's move: UIScrollView's rubber band. */
    const val RUBBER_BAND = 0.55f

    /** How much of its speed a glide keeps each millisecond: UIScrollView's normal deceleration. */
    const val DECELERATION = 0.998f

    /** The speed below which a glide has stopped, too slow to see. */
    const val GLIDE_STOP = 10f

    /**
     * How stiff the spring is that brings the picture back to an edge it
     * went past, critically damped: back in about half a second, as
     * UIScrollView's bounce is.
     */
    const val BOUNCE_STIFFNESS = 180f

    /** The furthest a glide carries the picture past an edge, of the view. */
    const val MOST_PAST_EDGE = 0.12f

    /** How fast a glide's speed falls, per second. */
    private val decay = -ln(DECELERATION) * 1000f

    /**
     * Where a drag of delta along one side takes the picture from offset:
     * with the finger within its edges, and past them less the further it
     * goes, never a whole view, as if held by a rubber band. Along a side
     * the picture fits, it stays in the middle, as UIScrollView bounces
     * only along a side its content overflows.
     */
    fun pan(offset: Float, delta: Float, limit: Float, view: Float): Float {
        if (limit <= 0f || view <= 0f) return 0f
        return banded(unbanded(offset, limit, view) + delta, limit, view)
    }

    /** Where the picture shows for where the finger would have taken it with no rubber band: UIScrollView's curve. */
    private fun banded(free: Float, limit: Float, view: Float): Float {
        val past = abs(free) - limit
        if (past <= 0f) return free
        return sign(free) * (limit + (1f - 1f / (past * RUBBER_BAND / view + 1f)) * view)
    }

    /** banded's inverse, for where the finger would have taken a picture shown at offset. */
    private fun unbanded(offset: Float, limit: Float, view: Float): Float {
        val past = abs(offset) - limit
        if (past <= 0f) return offset
        // Short of a whole view past, which no drag reaches.
        val fraction = min(past / view, 0.999f)
        return sign(offset) * (limit + fraction * view / (RUBBER_BAND * (1f - fraction)))
    }

    /** How far a flick at speed has glided after seconds, slowing as UIScrollView's does. */
    fun glide(speed: Float, seconds: Float): Float = speed / decay * (1f - exp(-decay * seconds))

    /** How fast a flick at speed is still going after seconds. */
    fun glideSpeed(speed: Float, seconds: Float): Float = speed * exp(-decay * seconds)

    /** How long a flick at speed glides before it's too slow to see. */
    fun glideSeconds(speed: Float): Float = if (abs(speed) <= GLIDE_STOP) 0f else ln(abs(speed) / GLIDE_STOP) / decay

    /** The speed a glide that reaches an edge at speed carries on past it with, before springing back: never far. */
    fun bounceSpeed(speed: Float, view: Float): Float {
        val most = view * MOST_PAST_EDGE * sqrt(BOUNCE_STIFFNESS) * E.toFloat()
        return speed.coerceIn(-most, most)
    }

    /** zoom with the picture moved no further than its edges allow at its scale, as each step of an animated zoom is. */
    fun within(zoom: Zoom, view: Size, fitted: Size): Zoom {
        val limitX = limit(view.width, fitted.width, zoom.scale)
        val limitY = limit(view.height, fitted.height, zoom.scale)
        return Zoom(zoom.scale, zoom.x.coerceIn(-limitX, limitX), zoom.y.coerceIn(-limitY, limitY))
    }

    /** The zoom fraction of the way from one to another, scale and place together. */
    fun between(from: Zoom, to: Zoom, fraction: Float): Zoom = when {
        fraction <= 0f -> from
        // Exactly there, so a zoom back out ends fitted.
        fraction >= 1f -> to
        else -> Zoom(
            from.scale + (to.scale - from.scale) * fraction,
            from.x + (to.x - from.x) * fraction,
            from.y + (to.y - from.y) * fraction,
        )
    }
}
