package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/** A list of chapters opens with the current one three rows down, as the iOS app's ChapterListScroll does. */
class ChapterListScrollTest {
    @Test
    fun theCurrentChapterShowsThreeRowsDown() {
        assertEquals(7, ChapterListScroll.firstRow(showing = 10))
    }

    @Test
    fun anEarlyChapterKeepsTheListAtItsTop() {
        assertEquals(0, ChapterListScroll.firstRow(showing = 0))
        assertEquals(0, ChapterListScroll.firstRow(showing = 2))
    }
}
