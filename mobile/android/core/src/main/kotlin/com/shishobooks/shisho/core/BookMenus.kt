package com.shishobooks.shisho.core

/** An item of the Book page's status menu, which the app names. */
sealed interface StatusMenuItem {
    data object AddToRead : StatusMenuItem
    data object RemoveFromToRead : StatusMenuItem

    /** A change of Reading Status; again says Start is "Read again". */
    data class Transition(val transition: ReadingTransitions.Transition, val again: Boolean) : StatusMenuItem

    /** confirms when a Read-through is underway, which marking it deletes. */
    data class MarkReference(val confirms: Boolean) : StatusMenuItem
    data object RemoveReference : StatusMenuItem

    /** Deletes the Read-through underway, after asking. */
    data object NotStarted : StatusMenuItem
    data object Divider : StatusMenuItem
}

/** The Book page's status menu, as the web's and the iOS app's offer it. */
object StatusMenu {
    fun items(state: ReadingControlsState): List<StatusMenuItem> = buildList {
        val status = state.status
        if (ReadingTransitions.canQueue(status)) {
            add(if (status == "to_read") StatusMenuItem.RemoveFromToRead else StatusMenuItem.AddToRead)
            add(StatusMenuItem.Divider)
        }
        val again = ReadingTransitions.startsAgain(status, state.readBefore)
        ReadingTransitions.available(status).forEach { add(StatusMenuItem.Transition(it, again)) }
        add(StatusMenuItem.Divider)
        add(if (status == "reference") StatusMenuItem.RemoveReference else StatusMenuItem.MarkReference(confirms = state.underway != null))
        if (state.underway != null) add(StatusMenuItem.NotStarted)
    }
}

/** An item of a Book cover's press-and-hold menu for To Read and Lists, which the app names. */
enum class BookListsMenuItem { AddToRead, RemoveFromToRead, AddToList }

/**
 * What a Book cover's press-and-hold menu offers for To Read and Lists, as
 * the iOS app's `BookListsMenu`: Add to To Read, or Remove from To Read once
 * it's there, as the Book page's status menu offers them, and Add to List,
 * whose sheet holds every List however many there are.
 */
object BookListsMenu {
    fun items(status: String?): List<BookListsMenuItem> = buildList {
        if (ReadingTransitions.canQueue(status)) {
            add(if (status == "to_read") BookListsMenuItem.RemoveFromToRead else BookListsMenuItem.AddToRead)
        }
        add(BookListsMenuItem.AddToList)
    }
}

/** An item of a Book's or File's press-and-hold Download menu. */
enum class DownloadMenuItem { Download, Pause, Resume, Cancel, Remove }

/** What a press-and-hold menu offers for Downloads, as the Download buttons do. */
object DownloadMenu {
    /**
     * A Book's, from its entry in [booksDownloads], null when nothing of it
     * is on the device: Pause while some of its Files are on their way and
     * Resume while some are paused, as each File's menu does, then Cancel
     * while they're on their way, otherwise Download while some are missing,
     * and Remove once something is here. A replaced File's new copy alone on
     * its way can't be cancelled, since that would leave it going, so it
     * offers Remove.
     */
    fun book(downloads: BookDownloads?, fileTypes: List<String>): List<DownloadMenuItem> = buildList {
        if (downloads == null) {
            if (fileTypes.any(FileTypes::isKnown)) add(DownloadMenuItem.Download)
            return@buildList
        }
        if (downloads.pausable.isNotEmpty()) add(DownloadMenuItem.Pause)
        if (downloads.resumable.isNotEmpty()) add(DownloadMenuItem.Resume)
        if (downloads.cancellable.isNotEmpty()) {
            add(DownloadMenuItem.Cancel)
        } else if (downloads.missing.isNotEmpty()) {
            add(DownloadMenuItem.Download)
        }
        if (downloads.hasDownloaded) add(DownloadMenuItem.Remove)
    }

    /**
     * One File's: Download, Pause or Resume and Cancel while it's on its
     * way, or Remove. A replaced File's new copy comes with its old one still
     * here, which stopping it removes too, so it says Remove.
     */
    fun file(status: DownloadStatus, replacing: Boolean, supported: Boolean): List<DownloadMenuItem> = when (status) {
        DownloadStatus.NotDownloaded, is DownloadStatus.Failed -> if (supported) listOf(DownloadMenuItem.Download) else emptyList()
        is DownloadStatus.Waiting, is DownloadStatus.Running -> listOf(DownloadMenuItem.Pause, if (replacing) DownloadMenuItem.Remove else DownloadMenuItem.Cancel)
        is DownloadStatus.Paused -> listOf(DownloadMenuItem.Resume, if (replacing) DownloadMenuItem.Remove else DownloadMenuItem.Cancel)
        DownloadStatus.Downloaded -> listOf(DownloadMenuItem.Remove)
    }
}

/** A List's name as the List form saves it. */
object ListNames {
    /** As the web caps it. */
    const val MAX_LENGTH = 200

    /** The name entered, trimmed and capped, or null when there's none to save. */
    fun clean(entered: String): String? = entered.trim().take(MAX_LENGTH).takeIf(String::isNotEmpty)
}

/**
 * Where the mini player sits with a keyboard up. A keyboard docked at the
 * bottom covers the tab bar first (or beside a rail, the navigation bar),
 * and the mini player rises by the rest, so it sits just above the
 * keyboard. A hardware keyboard, or a floating one, takes no room at the
 * bottom and leaves it where it is, as iOS's `KeyboardRules` does.
 */
object KeyboardRules {
    /** How far to lift the mini player, in pixels, for a keyboard of that height over what's under the mini player. */
    fun lift(keyboard: Int, covered: Int): Int = (keyboard - covered).coerceAtLeast(0)
}
