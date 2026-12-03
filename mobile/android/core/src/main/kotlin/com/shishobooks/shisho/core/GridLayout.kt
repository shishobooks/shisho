package com.shishobooks.shisho.core

/**
 * The Library grid's columns: as many as fit, and on a phone held upright
 * always three, as the prototype has. Every size is in dp.
 */
data class GridLayout(val columns: Int, val cellWidth: Float) {
    companion object {
        const val MARGIN = 16f
        const val SPACING = 10f

        /** tablet is a wide window; largeText the sizes past the usual ones. */
        fun of(width: Float, tablet: Boolean, largeText: Boolean): GridLayout {
            val available = maxOf(0f, width - 2 * MARGIN)
            val target = (if (tablet) 140f else 110f) * (if (largeText) 1.5f else 1f)
            val fitting = ((available + SPACING) / (target + SPACING)).toInt()
            val columns = maxOf(if (largeText) 2 else 3, fitting)
            return GridLayout(columns, kotlin.math.floor((available - (columns - 1) * SPACING) / columns))
        }
    }
}
