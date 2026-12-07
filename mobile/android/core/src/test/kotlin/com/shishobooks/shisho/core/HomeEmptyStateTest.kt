package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class HomeEmptyStateTest {
    private fun state(counts: List<Int?>, syncing: Boolean = false, holding: Boolean = false, progress: Boolean = false) =
        HomeEmptyState.of(counts, syncing, holding, progress)

    /**
     * Just signed in, the device's copy is empty while the first sync brings
     * it down, so Home says it's syncing rather than that there's nothing to
     * pick up.
     */
    @Test
    fun anEmptyHomeWhileSyncingSaysItsSyncing() {
        assertEquals(HomeEmptyState.Syncing, state(listOf(0, 0, 0), syncing = true))
    }

    /** The banner above says how far a long download has got, so Home adds nothing of its own. */
    @Test
    fun aLongDownloadLeavesItToTheBanner() {
        assertEquals(HomeEmptyState.Downloading, state(listOf(0, 0, 0), syncing = true, progress = true))
    }

    /** While the first copy downloads, the shelves wait for it, whatever they've read. */
    @Test
    fun theFirstDownloadHoldsTheShelves() {
        assertEquals(HomeEmptyState.FirstDownload, state(listOf(0, 0, 0), syncing = true, holding = true))
        assertEquals(HomeEmptyState.FirstDownload, state(listOf(null, null, null), syncing = true, holding = true, progress = true))
    }

    @Test
    fun anEmptyHomeOnceSyncedSaysThereIsNothingToPickUp() {
        assertEquals(HomeEmptyState.NothingToPickUp, state(listOf(0, 0, 0)))
    }

    /** A shelf to show says nothing, syncing or not: the sync only updates it. */
    @Test
    fun anyShelfShowingSaysNothing() {
        assertEquals(HomeEmptyState.Shelves, state(listOf(0, 2, 0), syncing = true))
        assertEquals(HomeEmptyState.Shelves, state(listOf(1, 0, 0)))
    }

    /** Until every shelf has been read from the device's copy, Home can't tell it's empty, so it says nothing rather than flash a notice. */
    @Test
    fun shelvesNotReadYetSayNothing() {
        assertEquals(HomeEmptyState.Shelves, state(listOf(0, null, 0)))
        assertEquals(HomeEmptyState.Shelves, state(listOf(null, null, null), syncing = true))
    }

    /** Only the first copy's download holds, and only while it runs: offline or after a failed sync, what has arrived shows. */
    @Test
    fun theHoldIsForTheFirstCopyWhileItDownloads() {
        assertTrue(FirstDownloadHold.holds(firstCopy = true, syncing = true))
        assertFalse(FirstDownloadHold.holds(firstCopy = true, syncing = false))
        assertFalse(FirstDownloadHold.holds(firstCopy = false, syncing = true))
        assertFalse(FirstDownloadHold.holds(firstCopy = null, syncing = true))
    }
}
