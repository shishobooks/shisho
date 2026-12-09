package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** TalkBack's adjustments of a reader's scrubber, a few seconds apart, are one jump, so going back returns to where they started. */
class AdjustmentRunTest {
    @Test
    fun adjustmentsAFewSecondsApartAreOneJump() {
        val run = AdjustmentRun()
        assertTrue(run.starts(adjusting = true, now = 0))
        assertFalse(run.starts(adjusting = true, now = 2_000))
        assertFalse(run.starts(adjusting = true, now = 4_500))
        assertTrue(run.starts(adjusting = true, now = 8_000))
    }

    /** A drag, or a jump from Contents, is a jump of its own and ends a run, so an adjustment straight after starts another. */
    @Test
    fun anotherMoveEndsTheRun() {
        val run = AdjustmentRun()
        assertTrue(run.starts(adjusting = true, now = 0))
        assertTrue(run.starts(adjusting = false, now = 1_000))
        assertTrue(run.starts(adjusting = true, now = 1_500))
        run.end()
        assertTrue(run.starts(adjusting = true, now = 2_000))
    }
}
