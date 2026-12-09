package com.shishobooks.shisho.core

import kotlin.math.abs

/**
 * One drag on a half-height sheet's content, which scrolls the content in
 * place, as iOS's sheets do with `.presentationContentInteraction(.scrolls)`,
 * rather than first growing the sheet as Material's do. A pull down that
 * starts with the content at its top (atTop) still moves the sheet, to
 * shrink or close it; one that starts scrolled stops at the top, so
 * scrolling back up a long list never closes the sheet on the way.
 *
 * growsFromTop is iOS's default instead, for a drag that starts with the
 * content at its top: it moves the sheet up, and once the sheet stops the
 * content scrolls. A drag that starts with the content scrolled scrolls it
 * in place either way. Moves are in pixels, positive as the finger goes down.
 */
class SheetDrag(private val atTop: Boolean, growsFromTop: Boolean = false) {
    private val grows = growsFromTop && atTop

    /** How far this drag has moved the sheet from where it rested: down positive, up negative. */
    var pulled = 0f
        private set

    /** Whether letting go leaves the sheet to settle, rather than the content to glide. */
    val pulling: Boolean get() = abs(pulled) > 0.5f

    /**
     * Splits a move of the finger, dy, between the content and the sheet.
     * scroll scrolls the content and moveSheet moves the sheet, each
     * returning how much of the move it took. A moved sheet goes back toward
     * where it rested first. Down, the content scrolls back to its top, then
     * the sheet follows if the drag started there; up, a growing drag grows
     * the sheet as far as it goes, then the content scrolls, and what's past
     * its end goes nowhere.
     */
    fun move(dy: Float, scroll: (Float) -> Float, moveSheet: (Float) -> Float) {
        var left = dy
        if (left < 0f && pulled > 0f) left -= sheet(maxOf(left, -pulled), moveSheet)
        if (left > 0f && pulled < 0f) left -= sheet(minOf(left, -pulled), moveSheet)
        if (left < 0f && grows) left -= sheet(left, moveSheet)
        if (left != 0f && pulled <= 0f) left -= scroll(left)
        if (left > 0f && atTop) sheet(left, moveSheet)
    }

    private fun sheet(dy: Float, moveSheet: (Float) -> Float): Float {
        val moved = moveSheet(dy)
        pulled += moved
        return moved
    }
}
