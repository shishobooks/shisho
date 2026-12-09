package com.shishobooks.shisho.core

/**
 * Where a list of chapters opens: the current chapter three rows down, so
 * the chapters before it show too, as the iOS app's ChapterListScroll does.
 */
object ChapterListScroll {
    /** The row scrolled to the top to show the row at showing. */
    fun firstRow(showing: Int): Int = maxOf(0, showing - 3)
}
