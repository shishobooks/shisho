package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Reading Sessions are timed with the web reader's rules: 5 idle minutes end
 * one, each page counts 5 seconds to 2 minutes, backgrounding or locking ends
 * one, and coming back within 30 seconds resumes it.
 */
class ReadingRulesTest {
    private val start = 1_800_000_000.0

    private fun at(seconds: Double) = start + seconds

    /** Each page counts from 5 seconds up to 2 minutes; pages flipped past add nothing. */
    @Test
    fun eachPageCountsFiveSecondsToTwoMinutes() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.turned(session, "0:2", percentage = 0.11, at = at(3.0)) // 3 s: nothing
        session = ReadingRules.turned(session, "0:3", percentage = 0.12, at = at(33.0)) // 30 s
        session = ReadingRules.turned(session, "0:4", percentage = 0.13, at = at(333.0)) // 300 s: 120

        val snapshot = assertNotNull(ReadingRules.snapshot(session, at(343.0))) // 10 s so far
        assertEquals(7, snapshot.fileId)
        assertEquals(session.id, snapshot.sittingId)
        assertEquals(at(0.0), snapshot.startedAt)
        assertEquals(at(343.0), snapshot.endedAt)
        assertEquals(30L + 120 + 10, snapshot.duration)
        assertEquals(0.1, snapshot.startPercentage)
        assertEquals(0.13, snapshot.endPercentage)
    }

    /** Reopening the same page isn't a turn: its time keeps adding up. */
    @Test
    fun theSamePageKeepsCounting() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.turned(session, "0:1", percentage = 0.1, at = at(4.0))
        assertEquals(8, assertNotNull(ReadingRules.snapshot(session, at(8.0))).duration)
    }

    /** A session with no counted time isn't one. */
    @Test
    fun aSessionWithNothingCountedIsLeftOut() {
        val session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        assertNull(ReadingRules.snapshot(session, at(4.0)))
    }

    /** Five minutes without input end the session at its last input, or two minutes into the page when that's later. */
    @Test
    fun fiveIdleMinutesEndTheSession() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.turned(session, "0:2", percentage = 0.2, at = at(60.0))
        assertFalse(ReadingRules.isIdle(session, at(60.0 + 300)))
        assertTrue(ReadingRules.isIdle(session, at(60.0 + 301)))

        val ended = assertNotNull(ReadingRules.endIdle(session))
        assertEquals(at(60.0 + 120), ended.endedAt)
        assertEquals(60L + 120, ended.duration)
    }

    /** Input that isn't a turn, such as a tap that shows the controls, keeps the session going. */
    @Test
    fun inputKeepsTheSessionGoing() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.touched(session, at(250.0))
        assertFalse(ReadingRules.isIdle(session, at(500.0)))
    }

    /** Going to the background ends the session there; coming back within 30 seconds goes on with it, without counting the time away. */
    @Test
    fun comingBackWithinThirtySecondsResumes() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.turned(session, "0:2", percentage = 0.2, at = at(40.0))
        val (away, ended) = ReadingRules.background(session, at(70.0))
        val first = assertNotNull(ended)
        assertEquals(at(70.0), first.endedAt)
        assertEquals(70, first.duration)

        val resumed = assertNotNull(ReadingRules.foreground(away, at(95.0)))
        assertEquals(session.id, resumed.id)
        val later = assertNotNull(ReadingRules.snapshot(ReadingRules.turned(resumed, "0:3", percentage = 0.3, at = at(105.0)), at(105.0)))
        assertEquals(first.sittingId, later.sittingId)
        assertEquals(at(0.0), later.startedAt)
        // The page shown when the app went away counts 30 s before and 10 s
        // after, as one visit.
        assertEquals(40L + 30 + 10, later.duration)
    }

    @Test
    fun comingBackLaterStartsAnotherSession() {
        val session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        val (away, _) = ReadingRules.background(session, at(70.0))
        assertNull(ReadingRules.foreground(away, at(101.0)))
    }

    /** Time away from the reader isn't idle time, so coming back within 30 seconds never finds the session over. */
    @Test
    fun timeAwayIsntIdle() {
        var session = ReadingRules.begin(fileId = 7, page = "0:1", percentage = 0.1, at = at(0.0))
        session = ReadingRules.turned(session, "0:2", percentage = 0.2, at = at(290.0))
        val (away, _) = ReadingRules.background(session, at(295.0))
        val resumed = assertNotNull(ReadingRules.foreground(away, at(320.0)))
        assertFalse(ReadingRules.isIdle(resumed, at(330.0)))
    }
}
