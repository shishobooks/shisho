package com.shishobooks.shisho.core

/**
 * How far a pull of the change feed has got: the entries applied, out of
 * those plus the ones the server says remain.
 */
data class FeedProgress(val done: Int, val total: Int) {
    /** How far through, 0 to 1. */
    val fraction: Float get() = if (total <= 0) 0f else minOf(1f, done.toFloat() / total)
}

/**
 * Counts one pull's pages into progress worth showing. Only a pull longer
 * than a page shows any, so the syncs that fit on one page, as most do,
 * never flash a bar; the first download after signing in, and one started
 * over, do.
 */
class FeedProgressCounter {
    private var applied = 0

    /**
     * Counts a page applied, returning the progress to show, or null once
     * the pull is at its end or the server doesn't say what remains.
     */
    fun page(entries: Int, remaining: Long?, hasMore: Boolean): FeedProgress? {
        applied += entries
        if (!hasMore || remaining == null) return null
        return FeedProgress(done = applied, total = applied + remaining.toInt())
    }

    /** The server asked to download again from the start. */
    fun startOver() {
        applied = 0
    }
}
