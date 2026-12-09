package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Where a footnote's card sits beside its reference. */
class NotePlacementTest {
    private val pageWidth = 390f
    private val pageHeight = 800f
    private val cardWidth = 358f
    private val cardHeight = 150f

    private fun place(x: Float, y: Float) =
        NotePlacement.of(NotePlacement.Box(x, y, 10f, 20f), cardWidth, cardHeight, pageWidth, pageHeight)

    @Test
    fun itSitsAboveAReferenceWithRoomAbove() {
        val placement = place(300f, 600f)
        assertTrue(placement.above)
        assertEquals(600 - NotePlacement.GAP, placement.y + cardHeight + NotePlacement.ARROW_HEIGHT, 0.5f)
    }

    @Test
    fun itSitsBelowAReferenceNearTheTop() {
        val placement = place(40f, 60f)
        assertFalse(placement.above)
        assertEquals(80 + NotePlacement.GAP + NotePlacement.ARROW_HEIGHT, placement.y, 0.5f)
    }

    /**
     * The card stays inside the page's margins, and its arrow still points
     * at the reference, short of the card's rounded corners.
     */
    @Test
    fun theCardStaysOnThePageAndTheArrowOnTheReference() {
        val placement = place(375f, 600f)
        assertEquals(390 - NotePlacement.MARGIN - cardWidth, placement.x, 0.5f)
        assertEquals(cardWidth - NotePlacement.RADIUS - NotePlacement.ARROW_WIDTH / 2, placement.arrowX, 0.5f)

        val middle = place(190f, 600f)
        assertEquals(195f, middle.x + middle.arrowX, 0.5f)
    }
}
