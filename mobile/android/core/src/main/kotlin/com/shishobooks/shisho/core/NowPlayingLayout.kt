package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.math.min

/**
 * Now Playing's artwork, sized as the iOS app's `NowPlayingLayout` sizes
 * it: on a phone at most 336, and 0.38 of the space (0.28 at large text);
 * on a tablet as wide as the column, or half the space (0.28 at large
 * text); never under 120, or 72 under a notice, which on a phone also takes
 * its height from the artwork, so the scrubber stays put as one shows. Where
 * iOS would scroll a page that doesn't fit, this shrinks the artwork toward
 * that smallest size first, so the tools stay on screen; only when the rest
 * of the page doesn't fit beside the smallest artwork does the page scroll.
 * Every size is in dp.
 *
 * @property artwork the artwork's side.
 * @property spare the room left over, which the page spreads between its parts.
 * @property scrolls the page is taller than the sheet.
 */
data class NowPlayingLayout(val artwork: Float, val spare: Float, val scrolls: Boolean) {
    companion object {
        /** How large a phone's artwork gets. */
        const val PHONE_LARGEST = 336f

        /**
         * @param room the sheet's height for the page.
         * @param rest the height of everything on the page but the artwork, at its smallest gaps.
         * @param width the page's width, inside its side padding.
         * @param space the sheet's height, which the artwork's largest size is a share of.
         * @param noticeHeight the height of the notices over the artwork, such as the offer of another place; 0 with none.
         */
        fun of(room: Float, rest: Float, width: Float, space: Float, tablet: Boolean, largeText: Boolean, noticeHeight: Float): NowPlayingLayout {
            val smallest = if (noticeHeight > 0f) 72f else 120f
            val share = if (largeText) 0.28f else if (tablet) 0.5f else 0.38f
            val largest = if (tablet) min(width, space * share) else min(min(PHONE_LARGEST, width), space * share - noticeHeight)
            val left = room - rest
            if (left < smallest) return NowPlayingLayout(smallest, spare = 0f, scrolls = true)
            val artwork = min(left, max(smallest, largest))
            return NowPlayingLayout(artwork, spare = left - artwork, scrolls = false)
        }
    }
}
