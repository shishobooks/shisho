package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/** Where an ebook's page starts, as the reader finds its chapter from it. */
class PageLocationTest {
    /** A page shown or moved to that doesn't say where it starts has no start, rather than the last page's. */
    @Test
    fun aNewPageWithoutAStartHasNone() {
        assertNull(PageLocation(fraction = 0.4).pageStart(before = 0.1, laidOutAgain = false))
        assertEquals(0.35, PageLocation(fraction = 0.4, start = 0.35).pageStart(before = 0.1, laidOutAgain = false))
    }

    /** Laid out again, the page is where it was, so the start known before stands until it says. */
    @Test
    fun aLayoutKeepsTheStartKnownBefore() {
        assertEquals(0.1, PageLocation(fraction = 0.4).pageStart(before = 0.1, laidOutAgain = true))
        assertEquals(0.35, PageLocation(fraction = 0.4, start = 0.35).pageStart(before = 0.1, laidOutAgain = true))
    }
}
