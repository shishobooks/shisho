package com.shishobooks.shisho.core

/** What Home shows in place of its shelves when it has none. */
enum class HomeEmptyState {
    /** A shelf to show, or the device's copy not read yet, so it can't tell it's empty: nothing in their place. */
    Shelves,

    /** The shelves wait for the first copy (FirstDownloadHold). */
    FirstDownload,

    /** Empty while a sync runs, with no banner to say how far it has got. */
    Syncing,

    /** Empty while a long download runs, which the banner above shows. */
    Downloading,
    NothingToPickUp,
    ;

    companion object {
        /**
         * shelfCounts has each shelf's count, null until it's been read.
         * progressShown says the download banner is up.
         */
        fun of(shelfCounts: List<Int?>, syncing: Boolean, holding: Boolean, progressShown: Boolean): HomeEmptyState = when {
            holding -> FirstDownload
            shelfCounts.any { it != 0 } -> Shelves
            syncing -> if (progressShown) Downloading else Syncing
            else -> NothingToPickUp
        }
    }
}

/**
 * Whether Home and the Library wait for the account's first copy rather than
 * show part of it: only while it downloads, as just after signing in. A part
 * that shifts with every page, fetching covers for Books gone from the screen
 * moments later, is worse than waiting. Offline, or once a sync fails, they
 * show what has arrived.
 */
object FirstDownloadHold {
    /** firstCopy is downloadingFirstCopy, null until read. */
    fun holds(firstCopy: Boolean?, syncing: Boolean): Boolean = firstCopy == true && syncing
}
