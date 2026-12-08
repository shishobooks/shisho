package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The reader's title sits where the iOS app's ReaderTopBar puts it: in the
 * middle of the bar while it clears the buttons' room on both sides, and
 * otherwise across the room between Book and the buttons.
 */
class ReaderTitleLayoutTest {
    private fun layout(title: Int, bar: Int = 400, close: Int = 70, buttons: Int = 132) =
        ReaderTitleLayout.of(bar = bar, title = title, close = close, buttons = buttons, sideRoom = 132, spacing = 4)

    @Test
    fun aShortTitleIsCenteredOnTheBarNotBetweenTheButtons() {
        // Between Book (70) and the buttons (132) its middle would be at 169.
        assertEquals(ReaderTitleLayout(x = 160, width = 80, centered = true), layout(title = 80))
    }

    @Test
    fun aTitleThatJustClearsTheButtonsRoomStaysCentered() {
        assertEquals(ReaderTitleLayout(x = 132, width = 136, centered = true), layout(title = 136))
    }

    @Test
    fun aLongerTitleTakesAllTheRoomBetweenBookAndTheButtons() {
        assertEquals(ReaderTitleLayout(x = 74, width = 190, centered = false), layout(title = 137))
        assertEquals(ReaderTitleLayout(x = 74, width = 190, centered = false), layout(title = 900))
    }

    @Test
    fun theButtonsRoomDoesNotShrinkWhenABookHasNoContents() {
        // Two buttons on the right still keep the three's room, as on iOS.
        assertEquals(ReaderTitleLayout(x = 74, width = 234, centered = false), layout(title = 137, buttons = 88))
    }

    @Test
    fun aBarTooNarrowForTheButtonsLeavesTheTitleNoRoom() {
        assertEquals(ReaderTitleLayout(x = 74, width = 0, centered = false), layout(title = 40, bar = 200))
    }
}
