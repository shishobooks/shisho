package com.shishobooks.shisho.core

import kotlin.math.abs
import kotlin.math.min

/**
 * Closing a picture from the book, shown on its own, with a drag up or
 * down while it isn't zoomed in, as the iOS app's ZoomView does, as in
 * Photos. Distances are in dp, and speeds in dp a second.
 */
object ImageDismiss {
    /** How far a drag goes before letting go closes the picture. */
    const val DISTANCE = 140f

    /** How fast a flick goes to close the picture short of [DISTANCE]. */
    const val SPEED = 900f

    /** How long the picture takes to leave the screen once it closes, in milliseconds. */
    const val LEAVE_MILLIS = 220

    /** Whether a drag that starts this way is one up or down, to close the picture, rather than sideways. */
    fun isDismissing(dx: Float, dy: Float): Boolean = abs(dy) > abs(dx) * 1.5f

    /** Whether letting go after a drag of drag, moving at speed, closes the picture. */
    fun closes(drag: Float, speed: Float): Boolean = abs(drag) > DISTANCE || abs(speed) > SPEED

    /** How far the backdrop has faded toward the page for a drag of drag, from 0 to 1. */
    fun fade(drag: Float): Float = min(1f, abs(drag) / (DISTANCE * 2))
}
