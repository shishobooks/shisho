package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * A drag on a half-height sheet's content scrolls the content in place, as
 * iOS's sheets do with `.presentationContentInteraction(.scrolls)`, rather
 * than first growing the sheet: only a pull down that starts at the
 * content's top moves the sheet, to shrink or close it.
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
        val drag = SheetDrag(atTop = content.at == 0f)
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
    fun aDragDownFromTheTopPullsTheSheet() {
        val content = Content(at = 0f, end = 500f)
        val sheet = FakeSheet()
        val pull = drag(content, sheet, 100f, 100f)
        assertEquals(200f, sheet.at)
        assertEquals(200f, pull.pulled)
        assertEquals(true, pull.pulling)
    }

    @Test
    fun aDragDownThatStartsScrolledStopsAtTheTop() {
        // Scrolling back to the top of a long list never closes the sheet
        // on the way: only a new pull from the top moves it.
        val content = Content(at = 120f, end = 500f)
        val sheet = FakeSheet()
        val pull = drag(content, sheet, 100f, 100f)
        assertEquals(0f, content.at)
        assertEquals(0f, sheet.at)
        assertEquals(false, pull.pulling)
    }

    @Test
    fun aDragFromTheTopThatScrollsAndComesBackPullsTheSheet() {
        val content = Content(at = 0f, end = 500f)
        val sheet = FakeSheet()
        drag(content, sheet, -100f, 150f)
        assertEquals(0f, content.at)
        assertEquals(50f, sheet.at)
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

    /** A sheet that grows only so far up, as one opened at half height stops at full. */
    private class TallestSheet(val tallest: Float) {
        var at = 0f
        fun move(dy: Float): Float {
            val to = maxOf(at + dy, tallest)
            val moved = to - at
            at = to
            return moved
        }
    }

    @Test
    fun aGrowingDragUpGrowsTheSheetThenScrollsTheContent() {
        // iOS's default: a drag that starts with the content at its top
        // moves the sheet, and once it's full the content scrolls.
        val content = Content(at = 0f, end = 500f)
        val sheet = TallestSheet(tallest = -300f)
        val drag = SheetDrag(atTop = true, growsFromTop = true)
        listOf(-200f, -200f).forEach { drag.move(it, content::scroll, sheet::move) }
        assertEquals(-300f, sheet.at)
        assertEquals(100f, content.at)
        assertEquals(-300f, drag.pulled)
        assertEquals(true, drag.pulling)
    }

    @Test
    fun aGrownSheetFollowsTheFingerBackDown() {
        val content = Content(at = 0f, end = 500f)
        val sheet = TallestSheet(tallest = -300f)
        val drag = SheetDrag(atTop = true, growsFromTop = true)
        listOf(-150f, 100f).forEach { drag.move(it, content::scroll, sheet::move) }
        assertEquals(-50f, sheet.at)
        assertEquals(0f, content.at)
        assertEquals(-50f, drag.pulled)
    }

    @Test
    fun aDragThatDoesntGrowLeavesTheSheetWhereItIs() {
        // Started with the content scrolled, the sheet stays put.
        val content = Content(at = 200f, end = 500f)
        val sheet = TallestSheet(tallest = -300f)
        val drag = SheetDrag(atTop = false, growsFromTop = true)
        drag.move(-100f, content::scroll, sheet::move)
        assertEquals(0f, sheet.at)
        assertEquals(300f, content.at)
        assertEquals(false, drag.pulling)
    }

    @Test
    fun aSheetThatStopsShortKeepsCount() {
        // Pulled down only as far as the sheet goes.
        val content = Content(at = 0f, end = 0f)
        val drag = SheetDrag(atTop = true)
        drag.move(100f, content::scroll) { dy -> max(0f, minOf(dy, 30f)) }
        assertEquals(30f, drag.pulled)
    }
}
