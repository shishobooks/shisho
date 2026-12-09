package com.shishobooks.shisho.core

/**
 * One drag on a half-height sheet's content, which scrolls the content in
 * place, as iOS's sheets do with `.presentationContentInteraction(.scrolls)`,
 * rather than first growing the sheet as Material's do: the sheet grows only
 * by its top. A pull down from the content's top still moves the sheet, to
 * shrink or close it. Moves are in pixels, positive as the finger goes down.
 */
class SheetDrag {
    /** How far this drag has pulled the sheet down from where it rested. */
    var pulled = 0f
        private set

    /** Whether letting go leaves the sheet to settle, rather than the content to glide. */
    val pulling: Boolean get() = pulled > 0.5f

    /**
     * Splits a move of the finger, dy, between the content and the sheet.
     * scroll scrolls the content and moveSheet moves the sheet, each
     * returning how much of the move it took. Down, the content scrolls back
     * to its top, then the sheet follows; up, a pulled sheet goes back to
     * where it rested, then the content scrolls, and what's past its end
     * goes nowhere, so the sheet never grows.
     */
    fun move(dy: Float, scroll: (Float) -> Float, moveSheet: (Float) -> Float) {
        var left = dy
        if (left < 0f && pulled > 0f) {
            val moved = moveSheet(maxOf(left, -pulled))
            pulled += moved
            left -= moved
        }
        if (left != 0f && pulled <= 0f) left -= scroll(left)
        if (left > 0f) pulled += moveSheet(left)
    }
}
