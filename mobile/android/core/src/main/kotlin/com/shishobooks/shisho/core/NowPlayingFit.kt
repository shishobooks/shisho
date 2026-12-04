package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.math.min

/**
 * How Now Playing fits its sheet, as the iOS app's does: the artwork takes
 * the room the rest of the page leaves, so the tools stay on screen without
 * scrolling. All sizes are in the same unit, pixels in the app.
 *
 * @property artwork the artwork's side.
 * @property spare the room left once the artwork is at its largest, which the page spreads between its parts.
 * @property scrolls the rest doesn't fit beside the smallest artwork, as at large text sizes, so the page is taller than the sheet.
 */
data class NowPlayingFit(val artwork: Int, val spare: Int, val scrolls: Boolean) {
    companion object {
        /**
         * @param room the sheet's height for the page.
         * @param rest the height of everything on the page but the artwork, at its smallest gaps.
         * @param smallest the artwork's floor.
         * @param largest the artwork's ceiling, from the page's width.
         * @param scrolling the artwork's side when the page scrolls anyway.
         */
        fun of(room: Int, rest: Int, smallest: Int, largest: Int, scrolling: Int): NowPlayingFit {
            val ceiling = max(smallest, largest)
            val left = room - rest
            if (left < smallest) return NowPlayingFit(scrolling.coerceIn(smallest, ceiling), spare = 0, scrolls = true)
            val artwork = min(left, ceiling)
            return NowPlayingFit(artwork, spare = left - artwork, scrolls = false)
        }
    }
}
