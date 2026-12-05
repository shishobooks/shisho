package com.shishobooks.shisho.core

/**
 * Where a footnote's card sits beside its reference: above it when there's
 * room, else below, inside the page's margins, with its arrow on the
 * reference and clear of the card's rounded corners. Sizes are in dp, as
 * the page lays them out.
 */
data class NotePlacement(
    /** The card's top-left corner in the page. */
    val x: Float,
    val y: Float,
    val above: Boolean,
    /** The arrow's middle, from the card's left edge. */
    val arrowX: Float,
) {
    /** A rectangle in the page, such as the reference's. */
    data class Box(val x: Float, val y: Float, val width: Float, val height: Float) {
        val maxY: Float get() = y + height
        val midX: Float get() = x + width / 2
    }

    companion object {
        const val MARGIN = 16f
        const val GAP = 4f
        const val ARROW_WIDTH = 16f
        const val ARROW_HEIGHT = 8f
        const val RADIUS = 10f

        fun of(reference: Box, cardWidth: Float, cardHeight: Float, pageWidth: Float, pageHeight: Float): NotePlacement {
            val reach = cardHeight + ARROW_HEIGHT + GAP
            val above = reference.y - reach >= MARGIN || reference.maxY + reach > pageHeight - MARGIN
            val y = if (above) reference.y - reach else reference.maxY + GAP + ARROW_HEIGHT
            val x = minOf(maxOf(MARGIN, reference.midX - cardWidth / 2), maxOf(MARGIN, pageWidth - MARGIN - cardWidth))
            val inset = RADIUS + ARROW_WIDTH / 2
            val arrowX = minOf(maxOf(inset, reference.midX - x), maxOf(inset, cardWidth - inset))
            return NotePlacement(x, y, above, arrowX)
        }
    }
}
