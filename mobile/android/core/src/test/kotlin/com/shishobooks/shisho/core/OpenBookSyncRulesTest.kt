package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

/**
 * When the app syncs while the player is open, so a place another device
 * sends moments later is offered without leaving the app.
 */
class OpenBookSyncRulesTest {
    private val opened = 1_800_000_000.0

    private fun next(after: Double, foreground: Boolean = true): Double? =
        OpenBookSyncRules.nextSync(opened, foreground, opened + after)?.minus(opened)

    /** The first comes about 30 seconds after opening: long enough for an e-reader just put to sleep to have sent its place. */
    @Test
    fun theFirstSyncIsAboutThirtySecondsAfterOpening() {
        assertEquals(30.0, next(0.0))
        assertEquals(30.0, next(12.0))
    }

    /** Then every couple of minutes, counted from the first. */
    @Test
    fun thenEveryCoupleOfMinutes() {
        assertEquals(150.0, next(30.0), "the one due now has run")
        assertEquals(150.0, next(31.0))
        assertEquals(150.0, next(149.0))
        assertEquals(270.0, next(150.0))
        assertEquals(1110.0, next(1000.0))
    }

    /** A late wake, as after the phone was busy, catches up with one sync rather than one for each that was missed. */
    @Test
    fun aLateWakeSyncsOnce() {
        assertEquals(630.0, next(600.0))
    }

    /** Never in the background, and never with nothing open. */
    @Test
    fun neverInTheBackgroundOrWithNothingOpen() {
        assertNull(next(0.0, foreground = false))
        assertNull(next(100.0, foreground = false))
        assertNull(OpenBookSyncRules.nextSync(null, true, opened))
    }
}
