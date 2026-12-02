package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/** How far a pull of the change feed has got, as the banner shows it. */
class FeedProgressTest {
    @Test
    fun aLongDownloadCountsItsPages() {
        val counter = FeedProgressCounter()
        assertEquals(FeedProgress(500, 10_000), counter.page(500, 9_500, true))
        assertEquals(FeedProgress(1_000, 10_000), counter.page(500, 9_000, true))
        assertEquals(0.15f, counter.page(500, 8_500, true)?.fraction)
    }

    /** Records changed on the server while the download runs are counted as they're seen, so the total can grow. */
    @Test
    fun theTotalGrowsWithChangesMadeMeanwhile() {
        val counter = FeedProgressCounter()
        counter.page(500, 500, true)
        assertEquals(FeedProgress(1_000, 1_100), counter.page(500, 100, true))
    }

    /** A sync that fits on one page shows nothing, and the last page of a long one ends its progress. */
    @Test
    fun theLastPageShowsNothing() {
        val counter = FeedProgressCounter()
        assertNull(counter.page(12, 0, false))
        counter.page(500, 20, true)
        assertNull(counter.page(20, 0, false))
    }

    @Test
    fun aServerThatDoesntCountShowsNothing() {
        assertNull(FeedProgressCounter().page(500, null, true))
    }

    @Test
    fun startingOverCountsFromNothing() {
        val counter = FeedProgressCounter()
        counter.page(500, 500, true)
        counter.startOver()
        assertEquals(FeedProgress(500, 1_100), counter.page(500, 600, true))
    }

    @Test
    fun theFractionStaysInRange() {
        assertEquals(0f, FeedProgress(0, 0).fraction)
        assertEquals(1f, FeedProgress(12, 10).fraction)
    }
}
