package com.shishobooks.shisho.core

/**
 * The places a reader can go back and forward to in an open book, by the
 * web reader's rules (app/libraries/locationHistory.ts, after KOReader's
 * "Go back to previous location"); a change there changes these too:
 *
 * - A jump (a link, a footnote's note, the contents, the scrubber) records
 *   where it left from.
 * - Turning pages records nothing, so going back after paging around where a
 *   jump landed returns to where the jump left from.
 * - Jumps in one group, as the results of one search, record only the first.
 * - Going back keeps the place it left for going forward again; a new jump
 *   forgets the way forward, as a browser does.
 * - Going back or forward skips the place the reader is already at.
 *
 * Places are what the reader keeps a place as: CFIs of what the screen shows
 * in a Reflowable File, page numbers in a Page-based one. The history lasts
 * while the book is open.
 */
class LocationHistory {
    private val backStack = mutableListOf<String>()
    private val forwardStack = mutableListOf<String>()

    /** The group of the last jump recorded, until another jump or a move. */
    private var group: Int? = null

    val canGoBack: Boolean get() = backStack.isNotEmpty()
    val canGoForward: Boolean get() = forwardStack.isNotEmpty()

    /** A history of its own with the same places, as the reader keeps the one from before a jump. */
    fun copy(): LocationHistory = LocationHistory().also {
        it.backStack += backStack
        it.forwardStack += forwardStack
        it.group = group
    }

    fun recordJump(origin: String, group: Int? = null) {
        if (group != null && group == this.group) return
        backStack.add(origin)
        forwardStack.clear()
        this.group = group
    }

    /** The place to go back to from current, keeping current for going forward again; null for none. */
    fun back(current: String): String? = move(backStack, forwardStack, current)

    fun forward(current: String): String? = move(forwardStack, backStack, current)

    private fun move(from: MutableList<String>, to: MutableList<String>, current: String): String? {
        var target = from.removeLastOrNull()
        while (target != null && target == current) target = from.removeLastOrNull()
        if (target == null) return null
        to.add(current)
        group = null
        return target
    }
}
