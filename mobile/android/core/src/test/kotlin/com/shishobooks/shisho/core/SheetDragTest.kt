package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * A drag on a half-height sheet's content scrolls the content in place, as
 * iOS's sheets do with `.presentationContentInteraction(.scrolls)`, rather
 * than first growing the sheet: only a pull down from the content's top
 * moves the sheet, to shrink or close it.
 */
class SheetDragTest {
    /** Content scrolled at, from 0 to end; a finger moving down scrolls it back toward its top. */
    private class Content(var at: Float, val end: Float) {
        fun scroll(dy: Float): Float {
            val to = (at - dy).coerceIn(0f, end)
            val moved = at - to
            at = to
            return moved
        }
    }

    /** A sheet that goes anywhere it's moved, up past where it rests too, as Material's does. */
    private class FakeSheet {
        var at = 0f
        var highest = 0f
        fun move(dy: Float): Float {
            at += dy
            highest = minOf(highest, at)
            return dy
        }
    }

    private fun drag(content: Content, sheet: FakeSheet, vararg moves: Float): SheetDrag {
        val drag = SheetDrag()
        moves.forEach { drag.move(it, content::scroll, sheet::move) }
        return drag
    }

    @Test
    fun aDragUpScrollsTheContentAndNeverGrowsTheSheet() {
        val content = Content(at = 0f, end = 500f)
        val sheet = FakeSheet()
        drag(content, sheet, -100f, -300f, -400f)
        assertEquals(500f, content.at)
        // Past the content's end, the rest goes nowhere.
        assertEquals(0f, sheet.highest)
    }

    @Test
    fun aDragDownScrollsBackToTheTopThenPullsTheSheet() {
        val content = Content(at = 120f, end = 500f)
        val sheet = FakeSheet()
        val pull = drag(content, sheet, 100f, 100f)
        assertEquals(0f, content.at)
        assertEquals(80f, sheet.at)
        assertEquals(80f, pull.pulled)
    }

    @Test
    fun aPulledSheetGoesBackFirstThenTheContentScrolls() {
        val content = Content(at = 0f, end = 500f)
        val sheet = FakeSheet()
        val pull = drag(content, sheet, 60f, -100f)
        assertEquals(0f, sheet.at)
        assertEquals(0f, sheet.highest)
        assertEquals(40f, content.at)
        assertEquals(0f, pull.pulled)
    }

    @Test
    fun aSheetThatStopsShortKeepsCount() {
        // Pulled down only as far as the sheet goes.
        val content = Content(at = 0f, end = 0f)
        val drag = SheetDrag()
        drag.move(100f, content::scroll) { dy -> max(0f, minOf(dy, 30f)) }
        assertEquals(30f, drag.pulled)
    }
}
