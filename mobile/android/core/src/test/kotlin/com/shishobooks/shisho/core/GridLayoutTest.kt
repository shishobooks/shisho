package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class GridLayoutTest {
    private fun columns(width: Float, tablet: Boolean = false, largeText: Boolean = false) = GridLayout.of(width, tablet, largeText).columns

    @Test
    fun aPhoneShowsThreeUprightAndMoreOnItsSide() {
        assertEquals(3, columns(412f))
        assertEquals(3, columns(320f))
        assertEquals(6, columns(750f))
    }

    @Test
    fun aTabletFitsMoreColumns() {
        assertEquals(5, columns(820f, tablet = true))
        assertEquals(7, columns(1180f, tablet = true))
    }

    @Test
    fun largeTextUsesWiderColumns() {
        assertEquals(2, columns(412f, largeText = true))
        assertEquals(4, columns(750f, largeText = true))
    }

    /** Columns and gaps fill the width between the margins and never more. */
    @Test
    fun cellsFitTheWidth() {
        for (width in 320..1400 step 37) {
            val layout = GridLayout.of(width.toFloat(), tablet = width > 700, largeText = false)
            val used = layout.columns * layout.cellWidth + (layout.columns - 1) * GridLayout.SPACING
            assertTrue(used <= width - 2 * GridLayout.MARGIN, "width $width")
            assertTrue(used > width - 2 * GridLayout.MARGIN - layout.columns, "width $width")
        }
    }
}
