package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CfiSpanTest {
    private fun span(cfi: String): CfiSpan = assertNotNull(CfiSpan.parse(cfi), cfi)

    private fun order(a: String, b: String): Int = CfiSpan.order(span(a).start, span(b).start)

    /**
     * Places are ordered as foliate orders them: step by step, a parent
     * before what's in it, then by the character offset.
     */
    @Test
    fun ordersPlacesAsFoliateDoes() {
        assertEquals(-1, order("epubcfi(/6/4!/4/2)", "epubcfi(/6/6!/4/2)"), "an earlier section")
        assertEquals(1, order("epubcfi(/6/22!/4/2/10/1:5)", "epubcfi(/6/22!/4/2/8/1:500)"), "a later paragraph")
        assertEquals(-1, order("epubcfi(/6/22!/4/2/8/1:5)", "epubcfi(/6/22!/4/2/8/1:7)"), "earlier in the text")
        assertEquals(-1, order("epubcfi(/6/22!/4/2)", "epubcfi(/6/22!/4/2/8/1:7)"), "an element before what's in it")
        assertEquals(
            0, order("epubcfi(/6/22[ch2]!/4[body]/2/8/1:7[ab^]c])", "epubcfi(/6/22!/4/2/8/1:7)"),
            "assertions say nothing of where it is",
        )
        assertEquals(0, order("epubcfi(/6/22!/4/2/8/1:7)", "epubcfi(/6/22!/4/2/8/1:7)"))
    }

    /** A range spans the page a reader saved: its parent with its start, to its parent with its end. */
    @Test
    fun aRangeSpansItsStartToItsEnd() {
        val page = span("epubcfi(/6/22!/4/2,/308/6/1:13,/322/1:127)")
        assertEquals(span("epubcfi(/6/22!/4/2/308/6/1:13)").start, page.start)
        assertEquals(span("epubcfi(/6/22!/4/2/322/1:127)").start, page.end)
        assertTrue(page.contains(span("epubcfi(/6/22!/4/2/310/1:40)").start))
        assertTrue(page.contains(span("epubcfi(/6/22!/4/2/308/6/1:13)").start), "its own start")
        assertFalse(page.contains(span("epubcfi(/6/22!/4/2/306/1:0)").start))
        assertFalse(page.contains(span("epubcfi(/6/22!/4/2/322/1:128)").start))
    }

    @Test
    fun overlapsWhenEitherStartsInTheOther() {
        val page = span("epubcfi(/6/22!/4/2,/308/1:0,/322/1:0)")
        assertTrue(page.overlaps(span("epubcfi(/6/22!/4/2/320/1:9)")))
        assertTrue(page.overlaps(span("epubcfi(/6/22!/4/2,/300/1:0,/310/1:0)")), "a page that ends in this one")
        assertFalse(page.overlaps(span("epubcfi(/6/22!/4/2,/290/1:0,/300/1:0)")))
    }

    /**
     * A page ends where the next starts: the place at its end is on the next
     * page, and two pages side by side don't overlap.
     */
    @Test
    fun pagesSideBySideDontOverlap() {
        val page = span("epubcfi(/6/22!/4/2,/308/1:0,/322/1:0)")
        val next = span("epubcfi(/6/22!/4/2,/322/1:0,/336/1:0)")
        assertFalse(page.contains(next.start))
        assertTrue(next.contains(next.start))
        assertFalse(page.overlaps(next))
        assertFalse(next.overlaps(page))
        assertTrue(page.overlaps(span("epubcfi(/6/22!/4/2/308/1:0)")), "a point at its start")
        assertTrue(span("epubcfi(/6/22!/4/2/308/1:0)").overlaps(span("epubcfi(/6/22!/4/2/308/1:0)")), "the same point")
    }

    /** A page that ends with a picture ends its range at the picture, which shows whole: the picture is on the page. */
    @Test
    fun aPageEndingAtAPictureHoldsIt() {
        val page = span("epubcfi(/6/6!/4,/2/1:0,/4[plate])")
        assertTrue(page.overlaps(span("epubcfi(/6/6!/4/4[plate])")))
        assertFalse(page.overlaps(span("epubcfi(/6/6!/4/6/1:0)")))
    }

    @Test
    fun refusesWhatIsntACfi() {
        assertNull(CfiSpan.parse("/body/DocFragment[11]/body/p[1]"))
        assertNull(CfiSpan.parse("epubcfi()"))
        assertNull(CfiSpan.parse("epubcfi(/6/4!/4/x)"))
        assertNull(CfiSpan.parse("epubcfi(/6/4,/2)"))
    }
}
