package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class PageGridLayoutTest {
    @Test
    fun asManyColumnsAsFit() {
        assertEquals(3, PageGridLayout.of(372f, 60, expanded = false).columns)
        assertEquals(6, PageGridLayout.of(640f, 60, expanded = false).columns)
        assertEquals(1, PageGridLayout.of(40f, 60, expanded = false).columns)
    }

    @Test
    fun aLongFileShowsTwoRowsUntilShowAll() {
        val collapsed = PageGridLayout.of(372f, 60, expanded = false)
        assertTrue(collapsed.overflows)
        assertEquals(6, collapsed.shown)
        assertEquals(2, collapsed.rows)
        assertEquals(3..5, collapsed.pages(1))

        val expanded = PageGridLayout.of(372f, 60, expanded = true)
        assertTrue(expanded.overflows)
        assertEquals(60, expanded.shown)
        assertEquals(20, expanded.rows)
        assertEquals(57..59, expanded.pages(19))
    }

    @Test
    fun aShortFileShowsEveryPageWithoutShowAll() {
        val layout = PageGridLayout.of(372f, 5, expanded = false)
        assertFalse(layout.overflows)
        assertEquals(5, layout.shown)
        assertEquals(2, layout.rows)
        assertEquals(3..4, layout.pages(1))

        assertFalse(PageGridLayout.of(372f, 6, expanded = false).overflows)
    }

    /** Every page is in exactly one row, in order. */
    @Test
    fun rowsCoverThePagesShown() {
        for (count in 0..40) {
            for (expanded in listOf(false, true)) {
                val layout = PageGridLayout.of(372f, count, expanded)
                val pages = (0 until layout.rows).flatMap { layout.pages(it) }
                assertEquals((0 until layout.shown).toList(), pages, "$count pages, expanded $expanded")
            }
        }
    }
}
