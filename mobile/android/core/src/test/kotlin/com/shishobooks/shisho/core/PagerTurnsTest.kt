package com.shishobooks.shisho.core

import com.shishobooks.shisho.core.PagerTurns.Action
import com.shishobooks.shisho.core.PagerTurns.Neighbor
import com.shishobooks.shisho.core.PagerTurns.Release
import com.shishobooks.shisho.core.TurnDirection.Back
import com.shishobooks.shisho.core.TurnDirection.Forward
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * When the pager turns, queues, or springs back (ADR 0026): taps queue
 * instead of being dropped, and a page is never revealed before it's ready.
 */
class PagerTurnsTest {
    private fun ready(): PagerTurns = PagerTurns().apply {
        neighbor(Back, Neighbor.Ready)
        neighbor(Forward, Neighbor.Ready)
    }

    @Test
    fun aTapTurnsAtOnceWhenTheNeighborIsReady() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        assertEquals(0, turns.queued)
    }

    /** Ten quick taps all turn: each waits for the page behind it to be laid out, then turns. */
    @Test
    fun rapidTapsQueueAndEachTurnsOnceItsPageIsReady() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        var turned = 1
        repeat(9) {
            if (turns.ask(Forward) == Action.Turn(Forward)) {
                turned += 1
                turns.committed(Forward)
            }
        }
        assertEquals(9, turns.queued)
        while (turns.queued > 0) {
            assertEquals(Action.Turn(Forward), turns.neighbor(Forward, Neighbor.Ready))
            turns.committed(Forward)
            turned += 1
        }
        assertEquals(10, turned)
    }

    /** Every tap counts: a tap the other way cancels one queued turn rather than everything queued. */
    @Test
    fun aTapTheOtherWayCancelsOneQueuedTurn() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        repeat(3) { assertEquals(Action.None, turns.ask(Forward)) }
        assertEquals(3, turns.queued)
        assertEquals(Action.None, turns.ask(Back))
        assertEquals(2, turns.queued)
    }

    /** Taps back past what was queued turn back once they outnumber it. */
    @Test
    fun tapsBackPastTheQueueTurnBack() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        assertEquals(Action.None, turns.ask(Forward))
        assertEquals(Action.None, turns.ask(Back))
        assertEquals(0, turns.queued)
        assertEquals(Action.Turn(Back), turns.ask(Back))
    }

    /** A drag that springs back leaves the taps queued before it. */
    @Test
    fun aShortDragKeepsQueuedTaps() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        turns.ask(Forward)
        turns.dragBegan()
        assertEquals(Release.SpringBack, turns.dragEnded(Back, asked = false, revealed = true))
        assertEquals(1, turns.queued)
    }

    @Test
    fun nothingQueuesAtTheEndOfTheBook() {
        val turns = ready()
        turns.neighbor(Forward, Neighbor.Edge)
        assertEquals(Action.None, turns.ask(Forward))
        assertEquals(0, turns.queued)
    }

    /** A queued turn that reaches the end of the book is dropped. */
    @Test
    fun aQueuedTurnStopsAtTheEnd() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        turns.ask(Forward)
        turns.ask(Forward)
        assertEquals(Action.None, turns.neighbor(Forward, Neighbor.Edge))
        assertEquals(0, turns.queued)
    }

    /** A drag commits only onto the page it revealed, never onto a page that became ready mid-drag behind the plain backdrop. */
    @Test
    fun aDragCommitsOnlyOntoARevealedPage() {
        var turns = ready()
        turns.dragBegan()
        assertEquals(Release.Commit, turns.dragEnded(Forward, asked = true, revealed = true))

        turns = PagerTurns()
        turns.neighbor(Back, Neighbor.Ready)
        turns.dragBegan()
        assertEquals(Action.None, turns.neighbor(Forward, Neighbor.Ready))
        assertEquals(Release.SpringBack, turns.dragEnded(Forward, asked = true, revealed = false))
        // The turn the reader asked for still happens, once the drag is done.
        assertEquals(1, turns.queued)
        assertEquals(Action.Turn(Forward), turns.drain())
    }

    /** A drag that wasn't far or fast enough springs back and queues nothing. */
    @Test
    fun aShortDragSpringsBack() {
        val turns = ready()
        turns.dragBegan()
        assertEquals(Release.SpringBack, turns.dragEnded(Forward, asked = false, revealed = true))
        assertEquals(0, turns.queued)
    }

    /** Nothing turns while a finger is down, even when a queued page lands. */
    @Test
    fun queuedTurnsWaitForTheDragToEnd() {
        val turns = ready()
        assertEquals(Action.Turn(Forward), turns.ask(Forward))
        turns.committed(Forward)
        turns.ask(Forward)
        turns.dragBegan()
        assertEquals(Action.None, turns.neighbor(Forward, Neighbor.Ready))
        assertEquals(Release.Commit, turns.dragEnded(Forward, asked = true, revealed = true))
        turns.committed(Forward)
        // The queued tap and the flick add up, as two taps do.
        assertEquals(1, turns.queued)
    }

    /** After a turn, the old page is the ready one behind, and the page ahead is being laid out. */
    @Test
    fun committingRotatesTheNeighbors() {
        val turns = ready()
        turns.committed(Forward)
        assertEquals(Neighbor.Ready, turns.state(Back))
        assertEquals(Neighbor.Pending, turns.state(Forward))
        assertFalse(turns.available(Forward))
    }

    /** A jump drops the queue, and both neighbors are laid out again. */
    @Test
    fun aJumpStartsOver() {
        val turns = ready()
        turns.committed(Forward)
        turns.ask(Forward)
        turns.reset()
        assertEquals(0, turns.queued)
        assertEquals(Neighbor.Pending, turns.state(Forward))
        assertEquals(Neighbor.Pending, turns.state(Back))
    }

    // Tap zones and Reading Direction

    @Test
    fun tapZonesFollowTheReadingDirection() {
        assertEquals(PagerZones.Tap.Turn(Back), PagerZones.tap(0.1f, rightToLeft = false))
        assertEquals(PagerZones.Tap.Chrome, PagerZones.tap(0.5f, rightToLeft = false))
        assertEquals(PagerZones.Tap.Turn(Forward), PagerZones.tap(0.9f, rightToLeft = false))
        assertEquals(PagerZones.Tap.Turn(Forward), PagerZones.tap(0.1f, rightToLeft = true))
        assertEquals(PagerZones.Tap.Turn(Back), PagerZones.tap(0.9f, rightToLeft = true))
    }

    /**
     * In the edge thirds, where a tap turns the page, only a tap right on a
     * link follows it; in the middle a tap near one does, as links in text
     * are small.
     */
    @Test
    fun aTapNearALinkFollowsItOnlyInTheMiddle() {
        assertEquals(PagerZones.LINK_SLOP, PagerZones.linkSlop(0.5f))
        assertEquals(0f, PagerZones.linkSlop(0.1f))
        assertEquals(0f, PagerZones.linkSlop(0.9f))
    }

    /** A finger moving left brings in the page on the right: the next one, or the previous one in a right-to-left book. */
    @Test
    fun dragsFollowTheReadingDirection() {
        assertEquals(Forward, PagerZones.direction(-10f, rightToLeft = false))
        assertEquals(Back, PagerZones.direction(10f, rightToLeft = false))
        assertEquals(Back, PagerZones.direction(-10f, rightToLeft = true))
        assertEquals(Forward, PagerZones.direction(10f, rightToLeft = true))
        assertNull(PagerZones.direction(0f, rightToLeft = false))
    }

    /** A release turns past a quarter of the width or on a flick toward the page, and never on a flick back. */
    @Test
    fun whatAReleaseAsksFor() {
        assertTrue(PagerZones.asksToTurn(dragX = -120f, velocity = 0f, width = 400f))
        assertFalse(PagerZones.asksToTurn(dragX = -60f, velocity = 0f, width = 400f))
        assertTrue(PagerZones.asksToTurn(dragX = -20f, velocity = -800f, width = 400f))
        assertFalse(PagerZones.asksToTurn(dragX = -200f, velocity = 600f, width = 400f))
        assertTrue(PagerZones.asksToTurn(dragX = 150f, velocity = 0f, width = 400f))
    }
}

/** When a tap on a zooming page is a tap and when it's a double tap. */
class PagerTapsTest {
    private val middle = PagerTaps.Point(200f, 400f)
    private val edge = PagerTaps.Point(380f, 400f)

    /** Two taps close in time and place are a double tap, anywhere, even at the edge where one tap would turn. */
    @Test
    fun twoQuickTapsAreADoubleTap() {
        val taps = PagerTaps()
        assertEquals(PagerTaps.Decision.Wait, taps.tap(1.0, edge, turns = true).decision)
        assertEquals(PagerTaps.Decision.Double, taps.tap(1.15, PagerTaps.Point(385f, 410f), turns = true).decision)
        assertNull(taps.expired())
    }

    /** A tap with no second acts once the window passes. */
    @Test
    fun aLoneTapActsOnceTheWindowPasses() {
        val taps = PagerTaps()
        assertEquals(PagerTaps.Decision.Wait, taps.tap(1.0, middle, turns = false).decision)
        assertEquals(middle, taps.expired())
        assertNull(taps.expired())
    }

    /** A second tap too late or too far is two taps: the first acts before the second is judged. */
    @Test
    fun lateOrFarTapsAreTwoTaps() {
        val taps = PagerTaps()
        taps.tap(1.0, middle, turns = false)
        val late = taps.tap(1 + PagerTaps.DOUBLE_TAP_WINDOW + 0.05, middle, turns = false)
        assertEquals(PagerTaps.Decision.Wait, late.decision)
        assertEquals(middle, late.flush)
        val far = taps.tap(1.4, edge, turns = true)
        assertEquals(PagerTaps.Decision.Wait, far.decision)
        assertEquals(middle, far.flush)
    }

    /** Tapping through pages: once a page has turned, taps that turn act at once, never waiting or zooming, until the run ends. */
    @Test
    fun tapsInARunOfTurnsActAtOnce() {
        val taps = PagerTaps()
        assertEquals(PagerTaps.Decision.Wait, taps.tap(1.0, edge, turns = true).decision)
        assertEquals(edge, taps.expired())
        taps.turned(1.25)
        assertEquals(PagerTaps.Decision.Single, taps.tap(1.4, edge, turns = true).decision)
        taps.turned(1.4)
        assertEquals(PagerTaps.Decision.Single, taps.tap(1.5, edge, turns = true).decision)
        // A tap in the middle, which doesn't turn, still waits for a second.
        assertEquals(PagerTaps.Decision.Wait, taps.tap(1.6, middle, turns = false).decision)
        // The run ends.
        taps.expired()
        assertEquals(PagerTaps.Decision.Wait, taps.tap(1.5 + PagerTaps.TURN_RUN + 0.1, edge, turns = true).decision)
    }
}
