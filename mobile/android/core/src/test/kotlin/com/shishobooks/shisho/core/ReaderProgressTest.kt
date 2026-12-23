package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/** What a tap on the readout under the page shows next, and that every reader opens with it. */
class ReaderProgressTest {
    private val chapter = ReaderProgress()
    private val book = ReaderProgress(inBook = true)

    @Test
    fun aTapStepsThroughTheChapterTheBookAndNone() {
        assertEquals(book, chapter.tapped(countsBoth = true))
        val none = book.tapped(countsBoth = true)
        assertEquals(ReaderProgress(inBook = true, hidden = true), none)
        assertEquals(chapter, none.tapped(countsBoth = true))
    }

    /** Scrolled, or in a book with no chapters, there's one count at most, so no tap changes nothing on screen, and the choice is kept for a book with both. */
    @Test
    fun withoutTwoCountsATapOnlyHidesAndShows() {
        for (shown in listOf(chapter, book)) {
            val none = shown.tapped(countsBoth = false)
            assertEquals(shown.copy(hidden = true), none)
            assertEquals(shown, none.tapped(countsBoth = false))
        }
    }

    @Test
    fun theChoiceIsKeptForTheNextBook() {
        val settings = MemorySettings()
        assertEquals(chapter, ReaderProgress.load(settings))
        for (choice in listOf(book, ReaderProgress(inBook = true, hidden = true), ReaderProgress(hidden = true), chapter)) {
            choice.save(settings)
            assertEquals(choice, ReaderProgress.load(settings))
        }
    }

    /** An earlier version kept only which pages left to count. */
    @Test
    fun anEarlierVersionsChoiceCarriesOn() {
        val settings = MemorySettings()
        settings.set("reader.pagesLeftInBook", "1")
        assertEquals(book, ReaderProgress.load(settings))
    }

    /** The chapter, or the book where there's none or it has no title, but not the book while the chapters are still being placed. */
    @Test
    fun theReadoutNamesTheChapterOrTheBook() {
        assertEquals("One", ReaderProgress.title("One", "Book"))
        assertEquals("Book", ReaderProgress.title(null, "Book"))
        assertEquals("Book", ReaderProgress.title(" ", "Book"))
        assertNull(ReaderProgress.title(null, "Book", chaptersKnown = false))
        assertEquals("One", ReaderProgress.title("One", "Book", chaptersKnown = false))
    }
}
