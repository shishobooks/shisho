package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * Now Playing's artwork uses the iOS app's sizes, and fits the sheet by
 * shrinking toward its smallest before the page scrolls.
 */
class NowPlayingLayoutTest {
    private fun phone(rest: Float, room: Float = 750f, space: Float = 790f, largeText: Boolean = false, notice: Float = 0f) =
        NowPlayingLayout.of(room = room, rest = rest, width = 340f, space = space, tablet = false, largeText = largeText, noticeHeight = notice)

    @Test
    fun aRoomyPhoneGetsTheIOSArtworkAndSpreadsWhatIsLeft() {
        // 0.38 of the space, under the 336 a phone's artwork stops at.
        assertEquals(NowPlayingLayout(artwork = 300.2f, spare = 99.8f, scrolls = false), phone(rest = 350f).rounded())
        assertEquals(336f, phone(rest = 100f, space = 1000f, room = 960f).artwork)
    }

    @Test
    fun aShortPhoneShrinksTheArtworkSoTheToolsStayOnScreen() {
        assertEquals(NowPlayingLayout(artwork = 200f, spare = 0f, scrolls = false), phone(rest = 550f))
    }

    @Test
    fun aPageThatDoesNotFitScrollsWithTheSmallestArtwork() {
        assertEquals(NowPlayingLayout(artwork = 121f, spare = 0f, scrolls = false), phone(rest = 629f))
        assertEquals(NowPlayingLayout(artwork = 120f, spare = 0f, scrolls = true), phone(rest = 631f))
    }

    @Test
    fun aNoticeLetsTheArtworkShrinkFurther() {
        assertEquals(NowPlayingLayout(artwork = 100f, spare = 0f, scrolls = false), phone(rest = 650f, notice = 60f))
        assertEquals(NowPlayingLayout(artwork = 72f, spare = 0f, scrolls = true), phone(rest = 700f, notice = 60f))
    }

    @Test
    fun aNoticeTakesItsHeightFromAPhonesArtworkSoTheScrubberStaysPut() {
        // A roomy phone's 300.2, less the notice's 60.
        assertEquals(NowPlayingLayout(artwork = 240.2f, spare = 99.8f, scrolls = false), phone(rest = 410f, notice = 60f).rounded())
    }

    @Test
    fun largeTextKeepsTheArtworkSmaller() {
        assertEquals(221.2f, phone(rest = 300f, largeText = true).rounded().artwork)
    }

    @Test
    fun aTabletsArtworkIsAsWideAsTheColumnOrHalfTheSpace() {
        val tablet = NowPlayingLayout.of(room = 1150f, rest = 400f, width = 596f, space = 1200f, tablet = true, largeText = false, noticeHeight = 0f)
        assertEquals(NowPlayingLayout(artwork = 596f, spare = 154f, scrolls = false), tablet)
        val short = NowPlayingLayout.of(room = 750f, rest = 400f, width = 596f, space = 800f, tablet = true, largeText = false, noticeHeight = 0f)
        assertEquals(350f, short.artwork)
    }

    /** To one decimal place, past the float error of 0.38 of the space. */
    private fun NowPlayingLayout.rounded() = copy(artwork = Math.round(artwork * 10) / 10f, spare = Math.round(spare * 10) / 10f)
}
