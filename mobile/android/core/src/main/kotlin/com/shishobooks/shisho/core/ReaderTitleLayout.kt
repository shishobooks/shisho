package com.shishobooks.shisho.core

/**
 * Where the reader's top bar puts its title, as the iOS app's ReaderTopBar
 * does: in the middle of the bar when it fits with sideRoom left clear on
 * both sides for the buttons, and otherwise across all the room between
 * Book and the buttons, a little off center, as a navigation bar's title
 * does, rather than cut off. Every size is in one unit, inside the bar's
 * padding.
 *
 * @property x where the title starts, from the bar's leading edge.
 * @property width the title's width: its own when centered, the room between otherwise.
 */
data class ReaderTitleLayout(val x: Int, val width: Int, val centered: Boolean) {
    companion object {
        /**
         * @param bar the bar's width.
         * @param title the title's width on one line, uncut.
         * @param close the width of Book, on the left.
         * @param buttons the width of the buttons on the right.
         * @param sideRoom the room kept each side of a centered title: the
         *   wider side's, which doesn't change with the text size or when a
         *   button is missing.
         * @param spacing the gap either side of a title that isn't centered.
         */
        fun of(bar: Int, title: Int, close: Int, buttons: Int, sideRoom: Int, spacing: Int): ReaderTitleLayout {
            if (title + 2 * sideRoom <= bar && close + buttons <= bar) return ReaderTitleLayout((bar - title) / 2, title, centered = true)
            return ReaderTitleLayout(close + spacing, maxOf(0, bar - close - buttons - 2 * spacing), centered = false)
        }
    }
}
