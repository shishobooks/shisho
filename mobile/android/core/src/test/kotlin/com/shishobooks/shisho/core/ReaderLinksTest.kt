package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ReaderLinksTest {
    @Test
    fun aNoteReferenceKeepsItsReachWhereOtherLinksNeedAHit() {
        // A plain link and a note reference, each 10 points square, 20
        // points from the tap.
        val link = listOf(100.0, 100.0, 10.0, 10.0, 0.0, 0.0)
        val note = listOf(100.0, 200.0, 10.0, 10.0, 1.0, 1.0)
        assertNull(ReaderLinks.nearest(listOf(link, note), 130.0, 105.0, slop = 0.0, noteSlop = 24.0))
        assertEquals(1, ReaderLinks.nearest(listOf(link, note), 130.0, 205.0, slop = 0.0, noteSlop = 24.0))
        assertEquals(0, ReaderLinks.nearest(listOf(link, note), 130.0, 105.0, slop = 24.0, noteSlop = 24.0))
    }

    @Test
    fun theNearestLinkWins() {
        val far = listOf(0.0, 0.0, 10.0, 10.0, 0.0)
        val near = listOf(20.0, 0.0, 10.0, 10.0, 1.0)
        assertEquals(1, ReaderLinks.nearest(listOf(far, near), 18.0, 5.0, slop = 24.0, noteSlop = 24.0))
    }
}
