package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * Now Playing fits the sheet without scrolling: the artwork takes the room
 * the rest of the page leaves, up to its largest, and scrolls only when the
 * rest doesn't fit beside the smallest artwork.
 */
class NowPlayingFitTest {
    @Test
    fun aRoomySheetGetsTheLargestArtworkAndSpreadsWhatIsLeft() {
        assertEquals(NowPlayingFit(artwork = 336, spare = 64, scrolls = false), NowPlayingFit.of(room = 800, rest = 400, smallest = 120, largest = 336, scrolling = 300))
    }

    @Test
    fun aShortSheetShrinksTheArtworkSoTheToolsStayOnScreen() {
        assertEquals(NowPlayingFit(artwork = 200, spare = 0, scrolls = false), NowPlayingFit.of(room = 800, rest = 600, smallest = 120, largest = 336, scrolling = 300))
    }

    @Test
    fun aPageThatDoesNotFitBesideTheSmallestArtworkScrolls() {
        assertEquals(NowPlayingFit(artwork = 300, spare = 0, scrolls = true), NowPlayingFit.of(room = 800, rest = 700, smallest = 120, largest = 336, scrolling = 300))
    }

    @Test
    fun theArtworkNeverGoesUnderItsSmallest() {
        assertEquals(NowPlayingFit(artwork = 120, spare = 80, scrolls = false), NowPlayingFit.of(room = 800, rest = 600, smallest = 120, largest = 100, scrolling = 300))
        assertEquals(NowPlayingFit(artwork = 120, spare = 0, scrolls = true), NowPlayingFit.of(room = 800, rest = 700, smallest = 120, largest = 336, scrolling = 60))
    }
}
