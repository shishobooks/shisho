package com.shishobooks.shisho.core

/** The sizes of Home's resume cards, on a shelf and on a page of them. Every size is in dp. */
object ShelfLayout {
    /** A card's width at the default text size, as the iOS app's. */
    const val CARD_WIDTH = 164f

    /** How much of the next card shows past the last whole one, to say the shelf scrolls. */
    const val PEEK = 28f

    /** A page of cards' columns on a tablet are at least this wide. */
    private const val TABLET_COLUMN = 240f

    /**
     * A card's width on a shelf width wide, at the user's text size
     * (textScale): its own width, growing with the text, where two fit with a
     * third peeking; a little narrower so they do; and with much larger text,
     * one with the next peeking. It's never narrower than minimum, what the
     * card's Download line needs beside an audiobook's cover, unless that
     * leaves no room for the next card to peek.
     */
    fun cardWidth(width: Float, textScale: Float, minimum: Float = 0f): Float {
        val own = maxOf(CARD_WIDTH * textScale, minimum)
        val two = (width - GridLayout.MARGIN - 2 * GridLayout.SPACING - PEEK) / 2
        val one = width - GridLayout.MARGIN - GridLayout.SPACING - PEEK
        return when {
            own <= two -> own
            own <= two * 1.3f -> minOf(maxOf(two, minimum), one)
            else -> minOf(own, one)
        }
    }

    /**
     * The columns of a page of cards width wide: two on a phone, as many as
     * fit on a tablet, and one at the largest text sizes.
     */
    fun gridColumns(width: Float, tablet: Boolean, largeText: Boolean): Int = when {
        largeText -> 1
        tablet -> maxOf(2, ((width - 2 * GridLayout.MARGIN + GridLayout.SPACING) / TABLET_COLUMN).toInt())
        else -> 2
    }
}
