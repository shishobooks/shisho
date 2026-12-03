package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Dragging To Read's and a List's rows into a new order, and moving one from its actions. */
class ReorderTest {
    @Test
    fun aDropSendsTheMoveAfterTheBookItNowFollows() {
        val dragged = Reorder(listOf(1L, 2L, 3L)).start(1).over(3)
        assertEquals(listOf(2L, 3L, 1L), dragged.shown)
        val (dropped, move) = dragged.drop()
        assertEquals(ReadingLayer.Move(1, 3), move)
        assertEquals(listOf(2L, 3L, 1L), dropped.shown, "the move shows until the device's copy brings it back")
        assertNull(dropped.dragged)
    }

    @Test
    fun aDropToTheTopSendsNoBookBefore() {
        val (_, move) = Reorder(listOf(1L, 2L, 3L)).start(3).over(1).drop()
        assertEquals(ReadingLayer.Move(3, null), move)
    }

    @Test
    fun aDropBackWhereItStartedSendsNothing() {
        val (dropped, move) = Reorder(listOf(1L, 2L, 3L)).start(2).over(3).over(3).drop()
        assertNull(move)
        assertEquals(listOf(1L, 2L, 3L), dropped.shown)
    }

    @Test
    fun theSameRowDraggedTwiceSendsBothMoves() {
        var order = Reorder(listOf(1L, 2L, 3L))
        val (first, move) = order.start(1).over(2).drop()
        assertEquals(ReadingLayer.Move(1, 2), move)
        // The device's copy brings the first move back between the drags.
        order = first.update(listOf(2L, 1L, 3L))
        val (_, again) = order.start(1).over(3).drop()
        assertEquals(ReadingLayer.Move(1, 3), again)
    }

    @Test
    fun aSecondDragBeforeTheDeviceCatchesUpWorksFromTheFirstDrop() {
        // A is dragged below B, then back to the top, before the device's
        // copy brings the first move back.
        val (first, move) = Reorder(listOf(1L, 2L, 3L)).start(1).over(2).drop()
        assertEquals(ReadingLayer.Move(1, 2), move)
        val (second, again) = first.start(1).over(2).drop()
        assertEquals(ReadingLayer.Move(1, null), again)
        assertEquals(listOf(1L, 2L, 3L), second.shown)
        // The first move's order arriving late shows until the second's does.
        val caught = second.update(listOf(2L, 1L, 3L)).update(listOf(1L, 2L, 3L))
        assertEquals(listOf(1L, 2L, 3L), caught.shown)
    }

    @Test
    fun aRowActionShowsAtOnceAndTheNextOneWorksFromIt() {
        val order = Reorder(listOf(1L, 2L, 3L))
        val move = assertNotNull(order.toBottom(1))
        val moved = order.moved(move)
        assertEquals(listOf(2L, 3L, 1L), moved.shown)
        assertEquals(ReadingLayer.Move(1, 2), moved.up(1), "a second action before the device catches up")
    }

    @Test
    fun anOrderArrivingMidDragWaitsForTheDrop() {
        val dragged = Reorder(listOf(1L, 2L, 3L)).start(2).update(listOf(2L, 3L))
        assertEquals(listOf(1L, 2L, 3L), dragged.shown, "the rows don't jump under the finger")
        val (dropped, move) = dragged.drop()
        assertNull(move)
        assertEquals(listOf(2L, 3L), dropped.shown, "a drop that moved nothing still shows the latest order")
    }

    @Test
    fun aDropAfterASyncIsSentAgainstTheLatestOrder() {
        // B is dragged below C while a sync takes A off and adds D at the end.
        val dragged = Reorder(listOf(1L, 2L, 3L)).start(2).over(3).update(listOf(2L, 3L, 4L))
        val (dropped, move) = dragged.drop()
        assertEquals(ReadingLayer.Move(2, 3), move)
        assertEquals(listOf(3L, 2L, 4L), dropped.shown)
    }

    @Test
    fun aDropAfterABookTheSyncRemovedFollowsTheOneBeforeIt() {
        // A is dragged below C while a sync takes C off.
        val (dropped, move) = Reorder(listOf(1L, 2L, 3L)).start(1).over(3).update(listOf(1L, 2L)).drop()
        assertEquals(ReadingLayer.Move(1, 2), move)
        assertEquals(listOf(2L, 1L), dropped.shown)
    }

    @Test
    fun aDropOfABookTheSyncRemovedSendsNothing() {
        val (dropped, move) = Reorder(listOf(1L, 2L, 3L)).start(1).over(3).update(listOf(2L, 3L)).drop()
        assertNull(move)
        assertEquals(listOf(2L, 3L), dropped.shown)
    }

    @Test
    fun aDropWhereTheSyncAlreadyPutItSendsNothing() {
        val (_, move) = Reorder(listOf(1L, 2L, 3L)).start(1).over(3).update(listOf(2L, 3L, 1L)).drop()
        assertNull(move)
    }

    @Test
    fun rowActionsMoveTheBookTheyBelongTo() {
        // A drag of B is let go unmoved after a sync took A off: B's Move
        // to Bottom moves B, not what was at its old place.
        val (order, _) = Reorder(listOf(1L, 2L, 3L)).start(2).update(listOf(2L, 3L)).drop()
        assertEquals(ReadingLayer.Move(2, 3), order.toBottom(2))
        assertNull(order.toTop(2))
        assertEquals(ReadingLayer.Move(3, null), order.toTop(3))
        assertEquals(ReadingLayer.Move(3, null), order.up(3))
        assertEquals(ReadingLayer.Move(2, 3), order.down(2))
        assertNull(order.down(3))
        assertNull(order.up(1), "a Book no longer there doesn't move")
    }

    @Test
    fun rowActionsAreOfferedOnlyWhereTheyMoveSomething() {
        val order = Reorder(listOf(1L, 2L, 3L))
        assertFalse(order.canMoveUp(1))
        assertTrue(order.canMoveDown(1))
        assertTrue(order.canMoveUp(3))
        assertFalse(order.canMoveDown(3))
        assertFalse(order.canMoveUp(9))
        assertEquals(2, order.place(2))
    }

    @Test
    fun aDragOfABookNotShownDoesNothing() {
        val order = Reorder(listOf(1L, 2L)).start(9)
        assertNull(order.dragged)
        assertEquals(order, order.over(1))
    }
}
