package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.math.min

/**
 * Zooming a picture from the book, shown on its own, as the iOS app's
 * ZoomView does: fitted to the view at first, a double tap zooms in 2.5
 * times with the point tapped brought to the middle, as far as the
 * picture's edges allow, and another zooms back out. Sizes and offsets are
 * in pixels; an offset moves the zoomed picture from the middle of the view.
 */
object ImageZoom {
    /** How far a pinch zooms in, past the fitted size. */
    const val MAX = 6f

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
