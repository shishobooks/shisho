package com.shishobooks.shisho.core

/**
 * A File page's grid of page tiles: as many columns as fit, two rows of
 * them until Show all, and which pages each row holds. Pages count from 0;
 * every size is in dp.
 */
data class PageGridLayout(val columns: Int, val shown: Int, val overflows: Boolean) {
    val rows: Int get() = (shown + columns - 1) / columns

    /** The pages in the row-th row: a full row, or the last one's rest. */
    fun pages(row: Int): IntRange = row * columns until minOf(shown, (row + 1) * columns)

    companion object {
        const val TILE_MINIMUM = 96f
        const val GAP = 12f
        const val COLLAPSED_ROWS = 2

        fun of(width: Float, pageCount: Int, expanded: Boolean): PageGridLayout {
            val columns = maxOf(1, ((width + GAP) / (TILE_MINIMUM + GAP)).toInt())
            val collapsed = columns * COLLAPSED_ROWS
            return PageGridLayout(columns, if (expanded) pageCount else minOf(pageCount, collapsed), pageCount > collapsed)
        }
    }
}
