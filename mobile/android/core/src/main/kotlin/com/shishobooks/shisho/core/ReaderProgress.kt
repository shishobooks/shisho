package com.shishobooks.shisho.core

/**
 * How the readout under the page shows progress, which a tap on it steps
 * through: pages left in the chapter, then in the book, then none. Both
 * readers keep it under the same keys, so the choice holds in either, for
 * every book on the device.
 */
data class ReaderProgress(
    /** Pages left count to the end of the book rather than the chapter. The ebook reader's bar counts by it too. */
    val inBook: Boolean = false,
    /** The readout shows only the chapter, or the book. The bar still says where the reader is, since it's asked for. */
    val hidden: Boolean = false,
) {
    /**
     * What a tap on the readout shows next. Where there aren't two counts to
     * choose between, scrolled or in a book with no chapters, it only hides
     * progress and shows it again, and the count chosen is kept.
     */
    fun tapped(countsBoth: Boolean): ReaderProgress = when {
        hidden -> ReaderProgress(inBook = inBook && !countsBoth)
        countsBoth && !inBook -> ReaderProgress(inBook = true)
        else -> copy(hidden = true)
    }

    fun save(settings: Settings) {
        settings.set(IN_BOOK_KEY, if (inBook) "1" else null)
        settings.set(HIDDEN_KEY, if (hidden) "1" else null)
    }

    companion object {
        /** Named before progress could be hidden, so an earlier version's choice carries on. */
        private const val IN_BOOK_KEY = "reader.pagesLeftInBook"
        private const val HIDDEN_KEY = "reader.progressHidden"

        fun load(settings: Settings) = ReaderProgress(settings.string(IN_BOOK_KEY) == "1", settings.string(HIDDEN_KEY) == "1")

        /**
         * What the readout names: the chapter, or the book where there's none
         * or it has no title. Nothing while the chapters are still being
         * placed, so the book's title doesn't flash before the chapter's.
         */
        fun title(chapter: String?, book: String, chaptersKnown: Boolean = true): String? =
            if (chapter == null && !chaptersKnown) null else chapter?.takeIf { it.isNotBlank() } ?: book
    }
}
