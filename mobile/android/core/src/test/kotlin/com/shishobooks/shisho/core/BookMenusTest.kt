package com.shishobooks.shisho.core

import com.shishobooks.shisho.core.ReadingTransitions.Transition
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The Book page's menus, the Rating sheet, and the List form follow the iOS app's rules. */
class BookMenusTest {
    /** A cover's press-and-hold menu puts a Book on To Read or takes it off, as its page does, and opens Add to List. */
    @Test
    fun aCoversMenuOffersToReadAndLists() {
        assertEquals(listOf(BookListsMenuItem.AddToRead, BookListsMenuItem.AddToList), BookListsMenu.items(null))
        assertEquals(listOf(BookListsMenuItem.AddToRead, BookListsMenuItem.AddToList), BookListsMenu.items("read"))
        assertEquals(listOf(BookListsMenuItem.RemoveFromToRead, BookListsMenuItem.AddToList), BookListsMenu.items("to_read"))
        // A Book being read can't go on To Read.
        assertEquals(listOf(BookListsMenuItem.AddToList), BookListsMenu.items("currently_reading"))
        assertEquals(listOf(BookListsMenuItem.AddToList), BookListsMenu.items("paused"))
    }

    @Test
    fun theStatusMenuQueuesTransitionsAndMarksReference() {
        assertEquals(
            listOf(
                StatusMenuItem.AddToRead, StatusMenuItem.Divider,
                StatusMenuItem.Transition(Transition.Start, again = false), StatusMenuItem.Transition(Transition.Finish, again = false),
                StatusMenuItem.Divider, StatusMenuItem.MarkReference(confirms = false),
            ),
            StatusMenu.items(ReadingControlsState()),
        )
        assertEquals(
            listOf(
                StatusMenuItem.RemoveFromToRead, StatusMenuItem.Divider,
                StatusMenuItem.Transition(Transition.Start, again = false), StatusMenuItem.Transition(Transition.Finish, again = false),
                StatusMenuItem.Divider, StatusMenuItem.MarkReference(confirms = false),
            ),
            // Back on To Read after a finish, it starts rather than starting again, as the web's menu says.
            StatusMenu.items(ReadingControlsState(status = "to_read", readBefore = true)),
        )
        assertTrue(StatusMenuItem.Transition(Transition.Start, again = true) in StatusMenu.items(ReadingControlsState(status = "read")))
    }

    @Test
    fun aBookBeingReadCantBeQueuedAndAsksBeforeReference() {
        val reading = ReadingControlsState(status = "currently_reading", underway = UnderwayReadThrough(4, pending = false))
        assertEquals(
            listOf(
                StatusMenuItem.Transition(Transition.Pause, again = false), StatusMenuItem.Transition(Transition.Finish, again = false),
                StatusMenuItem.Transition(Transition.Abandon, again = false), StatusMenuItem.Divider,
                StatusMenuItem.MarkReference(confirms = true), StatusMenuItem.NotStarted,
            ),
            StatusMenu.items(reading),
        )
    }

    @Test
    fun aReferenceBookIsTakenOffReferenceAndReadAgainWhenReadBefore() {
        val items = StatusMenu.items(ReadingControlsState(status = "reference", readBefore = true))
        assertTrue(StatusMenuItem.RemoveReference in items)
        assertTrue(StatusMenuItem.Transition(Transition.Start, again = true) in items)
        assertFalse(items.any { it is StatusMenuItem.MarkReference })
        assertFalse(StatusMenuItem.NotStarted in items, "nothing underway to take back")
    }

    @Test
    fun aBooksDownloadMenuOffersWhatItsFilesNeed() {
        fun book(vararg files: BookDownloads.File) = BookDownloads(1, files.toList())
        fun file(id: Long, state: DownloadState?, replacing: Boolean = false, paused: Boolean = false) =
            BookDownloads.File(id, 100, state, supplement = false, replacing = replacing, paused = paused)
        // Nothing of it on the device: Download when it has a File this version knows.
        assertEquals(listOf(DownloadMenuItem.Download), DownloadMenu.book(null, listOf("epub")))
        assertEquals(emptyList(), DownloadMenu.book(null, listOf("djvu")))
        assertEquals(listOf(DownloadMenuItem.Pause, DownloadMenuItem.Cancel), DownloadMenu.book(book(file(1, DownloadState.Queued), file(2, null)), emptyList()))
        assertEquals(
            listOf(DownloadMenuItem.Download, DownloadMenuItem.Remove),
            DownloadMenu.book(book(file(1, DownloadState.Done), file(2, DownloadState.Failed)), emptyList()),
        )
        assertEquals(listOf(DownloadMenuItem.Remove), DownloadMenu.book(book(file(1, DownloadState.Done)), emptyList()))
        // Only a replaced File's new copy on its way: Cancel would leave it going, so it offers Remove.
        assertEquals(
            listOf(DownloadMenuItem.Pause, DownloadMenuItem.Remove), DownloadMenu.book(book(file(1, DownloadState.Queued, replacing = true)), emptyList()),
        )
        // Pauses what's on its way and resumes what's paused, as each File's menu does.
        assertEquals(listOf(DownloadMenuItem.Resume, DownloadMenuItem.Cancel), DownloadMenu.book(book(file(1, DownloadState.Queued, paused = true)), emptyList()))
        val mixed = book(file(1, DownloadState.Queued, paused = true), file(2, DownloadState.Queued), file(3, DownloadState.Done))
        assertEquals(
            listOf(DownloadMenuItem.Pause, DownloadMenuItem.Resume, DownloadMenuItem.Cancel, DownloadMenuItem.Remove), DownloadMenu.book(mixed, emptyList()),
        )
        assertEquals(listOf(2L), mixed.pausable)
        assertEquals(listOf(1L), mixed.resumable)
    }

    @Test
    fun aFilesDownloadMenuAsksToRemoveAReplacedCopy() {
        assertEquals(listOf(DownloadMenuItem.Download), DownloadMenu.file(DownloadStatus.NotDownloaded, replacing = false, supported = true))
        assertEquals(listOf(DownloadMenuItem.Download), DownloadMenu.file(DownloadStatus.Failed(null), replacing = false, supported = true))
        assertEquals(emptyList(), DownloadMenu.file(DownloadStatus.NotDownloaded, replacing = false, supported = false))
        assertEquals(listOf(DownloadMenuItem.Pause, DownloadMenuItem.Cancel), DownloadMenu.file(DownloadStatus.Running(0.4), replacing = false, supported = true))
        assertEquals(listOf(DownloadMenuItem.Pause, DownloadMenuItem.Remove), DownloadMenu.file(DownloadStatus.Running(0.4), replacing = true, supported = true))
        assertEquals(listOf(DownloadMenuItem.Remove), DownloadMenu.file(DownloadStatus.Downloaded, replacing = false, supported = true))
    }

    @Test
    fun aFilesDownloadMenuPausesAndResumes() {
        assertEquals(
            listOf(DownloadMenuItem.Pause, DownloadMenuItem.Cancel),
            DownloadMenu.file(DownloadStatus.Waiting(DownloadRules.Wait.Turn), replacing = false, supported = true),
        )
        assertEquals(listOf(DownloadMenuItem.Resume, DownloadMenuItem.Cancel), DownloadMenu.file(DownloadStatus.Paused(null), replacing = false, supported = true))
        assertEquals(
            listOf(DownloadMenuItem.Resume, DownloadMenuItem.Remove), DownloadMenu.file(DownloadStatus.Paused(null), replacing = true, supported = true),
            "a replaced File's new copy pauses too",
        )
    }

    @Test
    fun aListsNameIsTrimmedAndCapped() {
        assertEquals("Offline Picks", ListNames.clean("  Offline Picks \n"))
        assertNull(ListNames.clean("   "))
        assertEquals(200, ListNames.clean("x".repeat(300))?.length)
    }

    @Test
    fun aDockedKeyboardLiftsTheMiniPlayerByWhatTheBarDoesntCover() {
        assertEquals(0, KeyboardRules.lift(keyboard = 0, covered = 160), "no keyboard, or a hardware or floating one")
        assertEquals(0, KeyboardRules.lift(keyboard = 120, covered = 160), "a keyboard's bar of shortcuts shorter than the tabs")
        assertEquals(740, KeyboardRules.lift(keyboard = 900, covered = 160))
    }

    @Test
    fun starsFillToTheQuarterAndDoneSavesOnlyAChange() {
        assertEquals(listOf(1.0, 1.0, 1.0, 0.25, 0.0), (0 until 5).map { RatingRules.fill(13, it) })
        assertEquals(listOf(0.0, 0.0, 0.0, 0.0, 0.0), (0 until 5).map { RatingRules.fill(0, it) })
        assertNull(RatingRules.saved(0))
        assertEquals(14, RatingRules.saved(14))
        assertFalse(RatingRules.changed(14, opened = 14))
        assertTrue(RatingRules.changed(0, opened = 14), "clearing it is a change")
        assertFalse(RatingRules.changed(0, opened = null))
    }

    @Test
    fun aFileHasAPlaceToClearOnlyOnceSavedOrListenedPast() {
        fun listen(file: Long, seconds: Double) = ListenProgress(file, seconds, duration = 240.0, underway = true, fileName = "", audiobookCount = 1, sizeBytes = 0)
        assertFalse(FileProgress.hasSavedPlace(5, saved = null, listen = null))
        assertTrue(FileProgress.hasSavedPlace(5, saved = 0.4, listen = null))
        assertTrue(FileProgress.hasSavedPlace(5, saved = null, listen = listen(5, 90.0)))
        // Cleared, or only loaded into the player: nothing to clear.
        assertFalse(FileProgress.hasSavedPlace(5, saved = null, listen = listen(5, 0.0)))
        assertFalse(FileProgress.hasSavedPlace(5, saved = null, listen = listen(6, 90.0)), "another File's place")
    }
}
