package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * A cover among others takes the Library's cover aspect ratio, so a grid's
 * covers line up; a cover on its own, as on the Book's screen, takes the
 * shape of the File it comes from.
 */
class CoverShapeTest {
    private fun summary(aspect: String, vararg types: String) =
        BookSummary(1, 1, "Book", "", coverVersion = "", coverAspectRatio = aspect, fileTypes = types.toList())

    private fun own(aspect: String, vararg files: Pair<String, Boolean>) =
        CoverShape.own(aspect, files.map { CoverShape.Source(it.first, it.second) })

    @Test
    fun aGridFollowsTheLibrarysSetting() {
        assertEquals(CoverShape.SQUARE, CoverShape.of(summary("audiobook", "epub")))
        assertEquals(CoverShape.BOOK, CoverShape.of(summary("book", "m4b")))
        assertEquals(CoverShape.SQUARE, CoverShape.of(summary("audiobook_fallback_book", "epub", "m4b")))
        assertEquals(CoverShape.BOOK, CoverShape.of(summary("book_fallback_audiobook", "epub", "m4b")))
        assertEquals(CoverShape.SQUARE, CoverShape.of(summary("book_fallback_audiobook", "cbr", "m4b")))
    }

    @Test
    fun onItsOwnABookOfOneKindTakesThatShape() {
        assertEquals(CoverShape.BOOK, own("audiobook", "epub" to true))
        assertEquals(CoverShape.BOOK, own("audiobook_fallback_book", "cbz" to true))
        assertEquals(CoverShape.SQUARE, own("book", "m4b" to true))
        assertEquals(CoverShape.SQUARE, own("book_fallback_audiobook", "m4b" to true))
    }

    /** With both kinds, the cover comes from the kind the setting prefers. */
    @Test
    fun aBookWithBothKindsTakesThePreferredKindsShape() {
        val both = arrayOf("epub" to true, "m4b" to true)
        assertEquals(CoverShape.SQUARE, own("audiobook", *both))
        assertEquals(CoverShape.SQUARE, own("audiobook_fallback_book", *both))
        assertEquals(CoverShape.BOOK, own("book", *both))
        assertEquals(CoverShape.BOOK, own("book_fallback_audiobook", *both))
    }

    /** The server takes the cover from a File that has one. */
    @Test
    fun theShapeFollowsTheFileWithTheCover() {
        assertEquals(CoverShape.SQUARE, own("book", "epub" to false, "m4b" to true))
        assertEquals(CoverShape.BOOK, own("audiobook", "epub" to true, "m4b" to false))
    }

    @Test
    fun withNoCoverTheShapeIsTheKindThatWouldGiveOne() {
        assertEquals(CoverShape.BOOK, own("book", "epub" to false, "m4b" to false))
        assertEquals(CoverShape.SQUARE, own("audiobook", "epub" to false, "m4b" to false))
        assertEquals(CoverShape.SQUARE, own("book", "m4b" to false))
        assertEquals(CoverShape.BOOK, own("audiobook"))
    }
}

class FileTypesTest {
    @Test
    fun anUnknownTypeIsLabeledButNotKnown() {
        assertTrue(FileTypes.isKnown("azw3"))
        assertFalse(FileTypes.isKnown("cbr"))
        assertEquals("CBR", FileTypes.label("cbr"))
        assertEquals("KePub", FileTypes.label("kepub"))
    }

    @Test
    fun typesSortAsTheWebListsThem() {
        assertEquals(listOf("epub", "m4b", "pdf", "cbr", "djvu"), FileTypes.sorted(listOf("djvu", "pdf", "cbr", "m4b", "epub")))
    }
}

class ProgressLeftTest {
    @Test
    fun countsByTimeThenPagesThenWords() {
        assertEquals(ProgressLeft.Time(3600.0), ProgressLeft.of(0.5, 7200.0, 10, 100))
        assertEquals(ProgressLeft.Pages(4), ProgressLeft.of(0.6, null, 10, 100))
        assertEquals(ProgressLeft.Words(60_000), ProgressLeft.of(0.4, null, 0, 100_000))
        assertNull(ProgressLeft.of(0.4, null, null, null))
        assertNull(ProgressLeft.of(1.0, 7200.0, null, null), "nothing is left at the end")
    }

    /** Pages left known exactly, as the Read card knows them, are said rather than an estimate. */
    @Test
    fun exactPagesLeftWin() {
        assertEquals(ProgressLeft.Pages(3), ProgressLeft.of(0.6, null, 10, 100, pagesLeft = 3))
        assertEquals(ProgressLeft.Words(60_000), ProgressLeft.of(0.4, null, 0, 100_000, pagesLeft = 3), "only a File counted in pages")
    }

    /** A fraction's rounding error doesn't lose a second. */
    @Test
    fun aHairUnderASecondIsTheSecond() {
        assertEquals(ProgressLeft.Time(70.0), ProgressLeft.of(0.3, 100.0, null, null))
    }
}
