package com.shishobooks.shisho.core

/**
 * An ordered list of Books that the user drags into a new order, as To Read
 * and an ordered List's edit sheet are: the order the device's copy holds,
 * the order shown, which differs while a row is dragged, and the moves a drop
 * and each row's actions record. Moves are worked out against the device's
 * latest order, never the one a drag started from, so a sync landing mid-drag
 * can't make a drop or a row action move the wrong Book. Each move recorded
 * counts as the latest order until the device's copy next changes.
 */
data class Reorder(
    /** The order the device's copy holds now. */
    val latest: List<Long>,
    /** The order shown: latest, or with the Book dragged where it's been taken. */
    val shown: List<Long> = latest,
    /** The Book being dragged. */
    val dragged: Long? = null,
    /** Where the drag started, to tell whether the drop moved anything. */
    private val started: List<Long> = emptyList(),
) {
    /** The device's copy changed: shown at once, or at the drop while a drag lasts. */
    fun update(order: List<Long>): Reorder = if (dragged == null) Reorder(order) else copy(latest = order)

    fun start(id: Long): Reorder = if (id in shown) copy(dragged = id, started = shown) else this

    /** The dragged Book taken to the place of the one shown as target. */
    fun over(target: Long): Reorder {
        val id = dragged ?: return this
        val from = shown.indexOf(id)
        val to = shown.indexOf(target)
        if (from < 0 || to < 0 || from == to) return this
        return copy(shown = shown.toMutableList().apply { add(to, removeAt(from)) })
    }

    /**
     * Ends the drag: the order to show from now on, and the move to record,
     * as the Book and the one it now follows, or null for the top. The move
     * is null when the Book wasn't moved, or when the device's latest order
     * already has it there or no longer has it. A move is taken as the
     * latest order at once, so a second drag before the device's copy brings
     * it back works from it; the device's copy replaces it when it comes.
     */
    fun drop(): Pair<Reorder, ReadingLayer.Move?> {
        val id = dragged ?: return this to null
        val settled = Reorder(latest)
        if (shown == started || id !in latest) return settled to null
        // The nearest Book above it that's still there, should the sync have
        // taken the one right above it away.
        val after = shown.subList(0, shown.indexOf(id)).lastOrNull { it in latest }
        val order = latest.toMutableList()
        ReadingLayer.move(id, after, order)
        if (order == latest) return settled to null
        return Reorder(order) to ReadingLayer.Move(id, after)
    }

    /**
     * A move a row's action records, shown at once and taken as the latest
     * order, as a drop's is, so the next action works from it.
     */
    fun moved(move: ReadingLayer.Move): Reorder {
        val order = latest.toMutableList()
        ReadingLayer.move(move.book, move.after, order)
        return if (dragged == null) Reorder(order) else copy(latest = order)
    }

    /** The Book's place in the latest order, from 1. */
    fun place(id: Long): Int = latest.indexOf(id) + 1

    fun canMoveUp(id: Long): Boolean = latest.indexOf(id) > 0

    fun canMoveDown(id: Long): Boolean = latest.indexOf(id).let { it >= 0 && it < latest.lastIndex }

    fun up(id: Long): ReadingLayer.Move? = to(id, latest.indexOf(id) - 1)

    fun down(id: Long): ReadingLayer.Move? = to(id, latest.indexOf(id) + 1)

    fun toTop(id: Long): ReadingLayer.Move? = to(id, 0)

    fun toBottom(id: Long): ReadingLayer.Move? = to(id, latest.lastIndex)

    private fun to(id: Long, place: Int): ReadingLayer.Move? {
        val from = latest.indexOf(id)
        if (from < 0 || place !in latest.indices) return null
        return ReadingLayer.move(latest, from, place)
    }
}
