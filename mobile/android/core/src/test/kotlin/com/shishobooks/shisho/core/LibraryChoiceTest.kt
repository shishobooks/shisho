package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class LibraryChoiceTest {
    /** A new account opens on the user's default Library once its first copy arrives, and on All Libraries without one. */
    @Test
    fun theFirstCopyOpensOnTheDefaultLibrary() {
        assertEquals(3, LibraryChoice.afterSync(picked = null, showing = 0, firstCopy = true, defaultLibrary = 3))
        assertEquals(0, LibraryChoice.afterSync(picked = null, showing = 0, firstCopy = true, defaultLibrary = null))
    }

    /** An account that already had a copy keeps the Library showing, so a default set on the web later never moves someone mid-use. */
    @Test
    fun aLaterSyncKeepsTheLibraryShowing() {
        assertEquals(0, LibraryChoice.afterSync(picked = null, showing = 0, firstCopy = false, defaultLibrary = 3))
    }

    @Test
    fun aPickStays() {
        assertNull(LibraryChoice.afterSync(picked = 2, showing = 2, firstCopy = true, defaultLibrary = 3))
    }
}
