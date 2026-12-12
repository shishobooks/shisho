package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ShelfLayoutTest {
    /** How much of the card after the last whole one shows, on a shelf width wide. */
    private fun peek(width: Float, card: Float): Float {
        val whole = ((width - GridLayout.MARGIN + GridLayout.SPACING) / (card + GridLayout.SPACING)).toInt()
        return width - GridLayout.MARGIN - whole * (card + GridLayout.SPACING)
    }

    @Test
    fun aPhoneShowsTwoCardsWithAThirdPeeking() {
        for (width in listOf(360f, 393f, 412f)) {
            val card = ShelfLayout.cardWidth(width, textScale = 1f)
            assertTrue(2 * card + 2 * GridLayout.SPACING + GridLayout.MARGIN < width, "two fit on $width")
            assertTrue(peek(width, card) >= ShelfLayout.PEEK, "a third peeks on $width")
        }
        assertEquals(ShelfLayout.CARD_WIDTH, ShelfLayout.cardWidth(412f, textScale = 1f), "its own width when there's room")
    }

    @Test
    fun aTabletKeepsTheCardsWidth() {
        assertEquals(ShelfLayout.CARD_WIDTH, ShelfLayout.cardWidth(900f, textScale = 1f))
        assertEquals(ShelfLayout.CARD_WIDTH * 1.3f, ShelfLayout.cardWidth(900f, textScale = 1.3f))
    }

    /** Larger text widens the card, down to one with the next peeking. */
    @Test
    fun largeTextWidensTheCards() {
        val larger = ShelfLayout.cardWidth(412f, textScale = 1.15f)
        assertTrue(larger > ShelfLayout.CARD_WIDTH)
        assertTrue(peek(412f, larger) >= ShelfLayout.PEEK)
        val largest = ShelfLayout.cardWidth(412f, textScale = 2f)
        assertEquals(ShelfLayout.CARD_WIDTH * 2f, largest)
        assertTrue(peek(412f, largest) >= ShelfLayout.PEEK)
        val narrow = ShelfLayout.cardWidth(320f, textScale = 2f)
        assertTrue(narrow + GridLayout.MARGIN + GridLayout.SPACING + ShelfLayout.PEEK <= 320f, "one, and the next peeking")
    }

    /** A card is never narrower than its Download line needs beside an audiobook's cover. */
    @Test
    fun aCardIsWideEnoughForItsDownloadLine() {
        assertEquals(172f, ShelfLayout.cardWidth(412f, textScale = 1f, minimum = 172f))
        // Wider than two with a third peeking, on a narrow phone.
        assertEquals(158f, ShelfLayout.cardWidth(360f, textScale = 1f, minimum = 158f))
        assertEquals(ShelfLayout.CARD_WIDTH, ShelfLayout.cardWidth(412f, textScale = 1f, minimum = 100f))
        // Never so wide the next card can't peek.
        val narrow = ShelfLayout.cardWidth(320f, textScale = 1f, minimum = 400f)
        assertTrue(narrow + GridLayout.MARGIN + GridLayout.SPACING + ShelfLayout.PEEK <= 320f)
    }

    @Test
    fun aPageOfCardsHasTwoColumnsOnAPhoneAndMoreOnATablet() {
        assertEquals(2, ShelfLayout.gridColumns(412f, tablet = false, largeText = false))
        assertEquals(2, ShelfLayout.gridColumns(800f, tablet = false, largeText = false))
        assertEquals(1, ShelfLayout.gridColumns(412f, tablet = false, largeText = true))
        assertEquals(3, ShelfLayout.gridColumns(820f, tablet = true, largeText = false))
        assertEquals(1, ShelfLayout.gridColumns(820f, tablet = true, largeText = true))
    }
}

class ContinueItemTest {
    private fun item(readThrough: Double?, file: Double?) = ContinueItem(
        BookSummary(1, 1, "Dune", "", "", "", listOf("m4b"), progress = readThrough), fileId = 10, listens = true, progress = file, opens = true,
    )

    /** The Read-through's progress, or a Reference Book's place in its File, from half a percent, which shows as 1%. */
    @Test
    fun aCardShowsHowFarThroughOnceItsBegun() {
        assertEquals(0.4, item(0.4, 0.9).shownProgress)
        assertEquals(0.9, item(null, 0.9).shownProgress)
        assertEquals(0.005, item(0.005, null).shownProgress)
        assertEquals(null, item(0.004, null).shownProgress)
        assertEquals(null, item(null, null).shownProgress)
    }
}
