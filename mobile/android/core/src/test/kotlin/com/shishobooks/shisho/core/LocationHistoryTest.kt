package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Back and forward through the places a reader jumped from, by the web
 * reader's rules (app/libraries/locationHistory.ts and its tests).
 */
class LocationHistoryTest {
    @Test
    fun itStartsWithNowhereToGo() {
        val history = LocationHistory()
        assertFalse(history.canGoBack)
        assertFalse(history.canGoForward)
        assertNull(history.back("here"))
        assertNull(history.forward("here"))
    }

    @Test
    fun itGoesBackToWhereAJumpLeftFromAndForwardToWhereBackLeft() {
        val history = LocationHistory()
        history.recordJump("start")
        assertTrue(history.canGoBack)
        // The reader paged on from where the jump landed.
        assertEquals("start", history.back("paged-on"))
        assertFalse(history.canGoBack)
        assertTrue(history.canGoForward)
        assertEquals("paged-on", history.forward("start"))
        assertFalse(history.canGoForward)
        assertEquals("start", history.back("paged-on"))
    }

    @Test
    fun itGoesBackThroughSeveralJumpsInTurn() {
        val history = LocationHistory()
        history.recordJump("a")
        history.recordJump("b")
        assertEquals("b", history.back("c"))
        assertEquals("a", history.back("b"))
        assertEquals("b", history.forward("a"))
        assertEquals("c", history.forward("b"))
    }

    @Test
    fun aNewJumpForgetsTheWayForward() {
        val history = LocationHistory()
        history.recordJump("a")
        history.back("b")
        history.recordJump("a")
        assertFalse(history.canGoForward)
        assertEquals("a", history.back("c"))
    }

    @Test
    fun itSkipsThePlaceTheReaderIsAlreadyAt() {
        val history = LocationHistory()
        history.recordJump("a")
        history.recordJump("b")
        // The reader paged back to b by hand: going back to it would do nothing.
        assertEquals("a", history.back("b"))
        assertEquals("b", history.forward("a"))
        assertFalse(history.canGoForward)
    }

    @Test
    fun itDropsEntriesThatAreAllWhereTheReaderIs() {
        val history = LocationHistory()
        history.recordJump("a")
        assertNull(history.back("a"))
        assertFalse(history.canGoBack)
        assertFalse(history.canGoForward)
    }

    /** Jumps in one group, as the results of one search, keep only the first. */
    @Test
    fun itKeepsOneEntryPerGroupOfJumps() {
        val history = LocationHistory()
        history.recordJump("before-search", group = 1)
        history.recordJump("result-1", group = 1)
        history.recordJump("result-2", group = 1)
        assertEquals("before-search", history.back("result-3"))
        assertFalse(history.canGoBack)
    }

    @Test
    fun aGroupStartsAgainAfterAnotherJumpOrGoingBack() {
        val history = LocationHistory()
        history.recordJump("before-search", group = 1)
        history.recordJump("result-1")
        history.recordJump("link-target", group = 1)
        assertEquals("link-target", history.back("result-2"))

        history.recordJump("link-target", group = 1)
        assertEquals("link-target", history.back("result-3"))
        assertEquals("result-1", history.back("link-target"))
    }

    /** A copy goes its own way, so the reader can keep the history from before a jump and put it back when the jump didn't move. */
    @Test
    fun aCopyIsKeptApart() {
        val history = LocationHistory()
        history.recordJump("a", group = 1)
        val copy = history.copy()
        // The group goes with it.
        copy.recordJump("x", group = 1)
        history.recordJump("b")
        assertEquals("b", history.back("c"))
        assertEquals("a", copy.back("c"))
        assertFalse(copy.canGoBack)
    }
}
