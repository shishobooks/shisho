package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** When the Book's page says Read, Continue Reading, or Read Again. */
class ReadProgressTest {
    private fun progress(percentage: Double, pageCount: Int? = null, pagesLeft: Int? = null) =
        ReadProgress(fileId = 1, percentage = percentage, underway = true, pageCount = pageCount, pagesLeft = pagesLeft)

    @Test
    fun aReflowableBookStartsPastATenthOfAPercentAndFinishesNearTheEnd() {
        assertFalse(progress(0.0).started)
        assertFalse(progress(0.001).started)
        assertTrue(progress(0.002).started)
        assertFalse(progress(0.998).finished)
        assertTrue(progress(0.999).finished)
    }

    @Test
    fun aPageBasedFileCountsByItsPages() {
        // A long comic's second page is well under a tenth of a percent in.
        assertFalse(progress(0.0, pageCount = 2000, pagesLeft = 1999).started)
        assertTrue(progress(0.0005, pageCount = 2000, pagesLeft = 1998).started)
        assertFalse(progress(0.9995, pageCount = 2000, pagesLeft = 1).finished)
        assertTrue(progress(0.9995, pageCount = 2000, pagesLeft = 0).finished)
    }
}
