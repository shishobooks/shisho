package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * Pages left in the chapter and in the book, under the reader's bar: exact
 * in the section showing, estimated past it from that section's pages.
 */
class PagesLeftTest {
    /** Page 3 of 10 in a section a tenth of the book long, from 0.2 to 0.3. */
    private val place = PagesLeft.Section(from = 0.2, to = 0.3, page = 3, pages = 10)

    @Test
    fun aChapterEndingWithTheSectionCountsItsPagesExactly() {
        assertEquals(7, PagesLeft.count(place, to = 0.3))
    }

    @Test
    fun theLastPageOfASectionHasNoneLeftInIt() {
        val last = PagesLeft.Section(from = 0.2, to = 0.3, page = 10, pages = 10)
        assertEquals(0, PagesLeft.count(last, to = 0.3))
    }

    /** A chapter that ends partway through the section ends on the page its end falls on. */
    @Test
    fun aChapterEndingInsideTheSection() {
        // Page 3 starts at 0.22; the chapter ends at 0.265, on page 7.
        assertEquals(4, PagesLeft.count(place, to = 0.265))
    }

    /** Past the section, pages are as long as this section's. */
    @Test
    fun theBookIsEstimatedFromThisSectionsPages() {
        // 7 here, then 0.7 of the book at 0.01 a page.
        assertEquals(77, PagesLeft.count(place, to = 1.0))
    }

    /** Past the section, a rate measured over more of the book stands in for this section's, which a short section skews. */
    @Test
    fun aMeasuredRateEstimatesPastTheSection() {
        assertEquals(42, PagesLeft.count(place, to = 1.0, pagesPerShare = 50.0))
    }

    /** The rate weighs each section seen by its share of the book, so a one-page title page barely moves it. */
    @Test
    fun theRateWeighsSectionsByTheirShare() {
        val rate = PagesLeft.pagesPerShare(
            listOf(PagesLeft.Seen(pages = 1, share = 0.0005), PagesLeft.Seen(pages = 30, share = 0.03), PagesLeft.Seen(pages = 20, share = 0.02)),
        )
        assertEquals(51 / 0.0505, assertNotNull(rate), 0.001)
        assertNull(PagesLeft.pagesPerShare(emptyList()))
    }

    /**
     * Where the page knows the page the next chapter starts on, the count is
     * exact: that page is this chapter's too unless the next one starts at
     * its top.
     */
    @Test
    fun theNextChaptersPageCountsExactly() {
        assertEquals(5, PagesLeft.countToChapter(place, next = 9, atTop = true))
        assertEquals(6, PagesLeft.countToChapter(place, next = 9, atTop = false))
        assertEquals(0, PagesLeft.countToChapter(place, next = 4, atTop = true))
    }

    /** A fixed-layout book's sections are a page each. */
    @Test
    fun aFixedLayoutPageIsItsSection() {
        val spread = PagesLeft.Section(from = 0.5, to = 0.55, page = 1, pages = 1)
        assertEquals(9, PagesLeft.count(spread, to = 1.0))
    }

    /**
     * A reflowable section of one page, as a blank title page, may hold a
     * line or a page of text, so it measures nothing past it: until a longer
     * section has, the book's pages are unknown rather than a guess.
     */
    @Test
    fun aOnePageReflowableSectionMeasuresNothing() {
        val blank = PagesLeft.Section(from = 0.0, to = 0.0045, page = 1, pages = 1)
        assertNull(PagesLeft.count(blank, to = 1.0, reflowable = true))
        assertEquals(0, PagesLeft.count(blank, to = 0.0045, reflowable = true))
        assertEquals(42, PagesLeft.count(blank, to = 0.85, pagesPerShare = 50.0, reflowable = true))
        val rate = PagesLeft.pagesPerShare(
            listOf(PagesLeft.Seen(pages = 1, share = 0.0045), PagesLeft.Seen(pages = 30, share = 0.03)),
            reflowable = true,
        )
        assertEquals(1000.0, assertNotNull(rate), 0.001)
        assertNull(PagesLeft.pagesPerShare(listOf(PagesLeft.Seen(pages = 1, share = 0.0045)), reflowable = true))
    }

    @Test
    fun nothingIsLeftPastTheEnd() {
        assertEquals(0, PagesLeft.count(place, to = 0.1))
    }
}
