package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * How a Page-based File's pages lie on the screen (#927, as #921 on iOS):
 * spreads in landscape, the flow a Book opens in, and pages as places.
 */
class PageLayoutTest {
    private val portrait = PageSize(2.0, 3.0)
    private val wide = PageSize(4.0, 3.0)
    private val strip = PageSize(800.0, 2400.0)

    @Test
    fun portraitShowsOnePageAScreen() {
        assertEquals(listOf(listOf(0), listOf(1), listOf(2)), PageLayout.spreads(List(3) { portrait }, twoUp = false))
    }

    /** The cover stands alone, then pages pair up; a last page with no partner stands alone. */
    @Test
    fun landscapePairsPagesAfterTheCover() {
        assertEquals(listOf(listOf(0), listOf(1, 2), listOf(3, 4), listOf(5)), PageLayout.spreads(List(6) { portrait }, twoUp = true))
    }

    /** A wide page, two printed pages scanned as one, stands alone, and the page before it doesn't pair across it. */
    @Test
    fun aWidePageStandsAlone() {
        val sizes = listOf(portrait, portrait, wide, portrait, portrait)
        assertEquals(listOf(listOf(0), listOf(1), listOf(2), listOf(3, 4)), PageLayout.spreads(sizes, twoUp = true))
    }

    @Test
    fun theSpreadShowingAPage() {
        val spreads = listOf(listOf(0), listOf(1, 2), listOf(3, 4), listOf(5))
        assertEquals(2, PageLayout.spread(4, spreads))
        assertEquals(0, PageLayout.spread(0, spreads))
    }

    /** A spread's place is its first page, unless it shows the last, so reaching the last spread is reaching the end. */
    @Test
    fun aSpreadsPlace() {
        assertEquals(3, PageLayout.place(listOf(3, 4), pageCount = 10))
        assertEquals(9, PageLayout.place(listOf(8, 9), pageCount = 10))
    }

    /** Scrolled when the pages after the cover are tall strips, as the web reader judges a webtoon, whatever shape the cover is. */
    @Test
    fun aWebtoonOpensScrolled() {
        assertEquals(PageFlow.Scrolled, PageLayout.detectedFlow(listOf(portrait, strip, strip, strip)))
        assertEquals(PageFlow.Paginated, PageLayout.detectedFlow(listOf(strip, portrait, portrait)))
        assertEquals(PageFlow.Scrolled, PageLayout.detectedFlow(listOf(strip)))
        assertEquals(PageFlow.Paginated, PageLayout.detectedFlow(listOf(portrait, PageSize(10.0, 24.0))))
    }

    /** Pages count through the File as the web reader counts them. */
    @Test
    fun pagesAndFractions() {
        assertEquals(0.0, PageLayout.fraction(0, pageCount = 5))
        assertEquals(1.0, PageLayout.fraction(4, pageCount = 5))
        assertEquals(0.0, PageLayout.fraction(0, pageCount = 1))
        assertEquals(2, PageLayout.page(0.5, pageCount = 5))
        assertEquals(4, PageLayout.page(1.2, pageCount = 5))
        assertEquals(0, PageLayout.page(Double.NaN, pageCount = 5))
    }

    /** A spread's pages share one height and sit side by side, centered. */
    @Test
    fun aSpreadFitsTheScreen() {
        val frames = PageLayout.frames(listOf(portrait, portrait), PageSize(1000.0, 600.0))
        assertEquals(listOf(PageFrame(100.0, 0.0, 400.0, 600.0), PageFrame(500.0, 0.0, 400.0, 600.0)), frames)
        assertEquals(listOf(PageFrame(0.0, 75.0, 300.0, 450.0)), PageLayout.frames(listOf(portrait), PageSize(300.0, 600.0)))
    }

    /** Whether right-to-left Files turn that way is kept on the device, under the key iOS keeps it under. */
    @Test
    fun followingReadingDirectionIsKept() {
        val settings = MemorySettings()
        assertTrue(PageReaderSettings.load(settings).followReadingDirection)
        PageReaderSettings(followReadingDirection = false).save(settings)
        assertFalse(PageReaderSettings.load(settings).followReadingDirection)
        assertEquals("0", settings.string("reader.followReadingDirection"))
    }

    /**
     * A right-to-left File, as manga, turns right to left while Follow
     * Reading Direction is on, and left to right once it's off; any other
     * File always turns left to right.
     */
    @Test
    fun followingReadingDirection() {
        val on = PageReaderSettings()
        assertTrue(on.rightToLeft(fileRunsRightToLeft = true))
        assertFalse(on.rightToLeft(fileRunsRightToLeft = false))
        assertFalse(PageReaderSettings(followReadingDirection = false).rightToLeft(fileRunsRightToLeft = true))
    }

    /**
     * A PDF's outline, as Shisho's chapters, is the contents: each entry goes
     * to the page it starts on, placed along the book, and the chapter
     * showing is the last starting on or before the page.
     */
    @Test
    fun anOutlineIsTheContents() {
        val chapters = listOf(
            ReaderChapter("Getting Started", null, 0, startPage = 0),
            ReaderChapter("Part", null, 0),
            ReaderChapter("Troubleshooting", null, 1, startPage = 4),
            ReaderChapter("Past the end", null, 0, startPage = 40),
        )
        val contents = PageLayout.contents(chapters, pageCount = 6)
        assertEquals(listOf(0, null, 4, 5), contents.map { it.page })
        assertEquals(listOf(0.0, null, 0.8, 1.0), contents.map { it.position })
        assertEquals("Getting Started", PageLayout.entry(3, contents)?.title)
        assertEquals("Troubleshooting", PageLayout.entry(4, contents)?.title)
        // An outline out of page order still names the chapter the page is
        // in, the one counted for pages left.
        val unordered = PageLayout.contents(
            listOf(
                ReaderChapter("One", null, 0, startPage = 0),
                ReaderChapter("Three", null, 0, startPage = 8),
                ReaderChapter("Two", null, 0, startPage = 3),
            ),
            pageCount = 10,
        )
        assertEquals("Three", PageLayout.entry(9, unordered)?.title)
        assertEquals("Two", PageLayout.entry(5, unordered)?.title)
        assertEquals(0, PageLayout.pagesLeft(listOf(9), pageCount = 10, contents = unordered).chapter)
    }

    /**
     * Pages left are counted as the ebook reader counts them: to the end of
     * the chapter, which ends where the next starts, and to the end of the
     * book, from the last page showing. Without chapters there's only the
     * book's count.
     */
    @Test
    fun pagesLeftInTheChapterAndTheBook() {
        val contents = PageLayout.contents(
            listOf(ReaderChapter("One", null, 0, startPage = 0), ReaderChapter("Two", null, 0, startPage = 4)),
            pageCount = 10,
        )
        val first = PageLayout.pagesLeft(listOf(1), pageCount = 10, contents = contents)
        assertEquals(2, first.chapter)
        assertEquals(8, first.book)
        // A spread counts from its last page.
        assertEquals(0, PageLayout.pagesLeft(listOf(2, 3), pageCount = 10, contents = contents).chapter)
        val last = PageLayout.pagesLeft(listOf(9), pageCount = 10, contents = contents)
        assertEquals(0, last.chapter)
        assertEquals(0, last.book)
        assertNull(PageLayout.pagesLeft(listOf(3), pageCount = 10, contents = emptyList()).chapter)
        // A jump to a chapter's first page in a spread that starts in the
        // chapter before counts the chapter jumped to, as its title says.
        assertEquals(5, PageLayout.pagesLeft(listOf(3, 4), at = 4, pageCount = 10, contents = contents).chapter)
    }

    /** A page decodes no larger than its pixels fit under the most kept, by area, so a webtoon's strip still decodes at the screen's width. */
    @Test
    fun aPageDecodesWithinTheLargestArea() {
        assertEquals(1000, PageImages.side(PageSize(1000.0, 1500.0), maxPixel = 1000))
        // 4096 x 4096 of a square page, however much is asked for.
        assertEquals(4096, PageImages.side(PageSize(10000.0, 10000.0), maxPixel = 20000))
        // A strip ten times taller than wide fits its width to 4096²'s area.
        assertEquals(12952, PageImages.side(PageSize(800.0, 8000.0), maxPixel = 16384))
        assertEquals(16384, PageImages.side(PageSize(100.0, 100000.0), maxPixel = 100000))
    }

    /** EXIF orientations 5 to 8 turn a picture on its side. */
    @Test
    fun anImageTurnedOnItsSideIsMeasuredUpright() {
        assertEquals(PageSize(30.0, 20.0), PageImages.upright(20, 30, orientation = 6))
        assertEquals(PageSize(20.0, 30.0), PageImages.upright(20, 30, orientation = 3))
    }

    /** Only the height changing, as in split screen, keeps the scrolled column where it was, unzoomed and within its end. */
    @Test
    fun aTallerOrShorterViewKeepsTheStripsPlace() {
        assertEquals(1500f, PageLayout.stripTopAfterResize(relaidOut = false, goingToPage = false, top = 1500f, zoom = 1f, columnHeight = 10000f, viewHeight = 800f))
        assertEquals(1500f, PageLayout.stripTopAfterResize(relaidOut = false, goingToPage = false, top = 3000f, zoom = 2f, columnHeight = 10000f, viewHeight = 800f))
        assertEquals(8800f, PageLayout.stripTopAfterResize(relaidOut = false, goingToPage = false, top = 9500f, zoom = 1f, columnHeight = 10000f, viewHeight = 1200f))
        assertEquals(0f, PageLayout.stripTopAfterResize(relaidOut = false, goingToPage = false, top = 500f, zoom = 1f, columnHeight = 600f, viewHeight = 800f))
    }

    /** A new width lays the pages out again, and a page still to be gone to is gone to: both go to the top of the page. */
    @Test
    fun aNewWidthGoesBackToThePage() {
        assertNull(PageLayout.stripTopAfterResize(relaidOut = true, goingToPage = false, top = 1500f, zoom = 1f, columnHeight = 10000f, viewHeight = 800f))
        assertNull(PageLayout.stripTopAfterResize(relaidOut = false, goingToPage = true, top = 1500f, zoom = 1f, columnHeight = 10000f, viewHeight = 800f))
    }

    /** Near sizes share one decoded image. */
    @Test
    fun requestsShareSizesRoundedUp() {
        assertEquals(64, PageImages.bucket(10))
        assertEquals(1024, PageImages.bucket(1000))
        assertEquals(PageImages.LARGEST_PIXEL, PageImages.bucket(1_000_000))
    }
}
