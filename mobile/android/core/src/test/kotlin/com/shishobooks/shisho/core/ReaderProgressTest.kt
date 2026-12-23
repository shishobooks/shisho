package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/** What a tap on the readout under the page shows next, and that every reader opens with it. */
class ReaderProgressTest {
    private val chapter = ReaderProgress()
    private val book = ReaderProgress(inBook = true)

    @Test
    fun aTapStepsThroughTheChapterTheBookAndNone() {
        assertEquals(book, chapter.tapped(countsChapter = true))
        val none = book.tapped(countsChapter = true)
        assertEquals(ReaderProgress(inBook = true, hidden = true), none)
        assertEquals(chapter, none.tapped(countsChapter = true))
    }

    /** Scrolled, or in a book with no chapters, there's one count at most, so no tap changes nothing on screen, and the choice is kept for a book with both. */
    @Test
    fun withoutAChapterToCountATapOnlyHidesAndShows() {
        for (shown in listOf(chapter, book)) {
            val none = shown.tapped(countsChapter = false)
            assertEquals(shown.copy(hidden = true), none)
            assertEquals(shown, none.tapped(countsChapter = false))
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
}
