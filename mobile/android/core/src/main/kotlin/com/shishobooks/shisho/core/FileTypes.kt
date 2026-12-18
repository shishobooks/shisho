package com.shishobooks.shisho.core

/**
 * The File Types this version knows; any other is listed as not supported
 * (ADR 0021).
 */
object FileTypes {
    /** The order the web's filters list them in (`FILE_TYPE_OPTIONS`). */
    val order = listOf("epub", "kepub", "azw3", "mobi", "m4b", "mp3", "cbz", "pdf")

    private val known = mapOf(
        "epub" to "EPUB", "kepub" to "KePub", "cbz" to "CBZ", "pdf" to "PDF", "m4b" to "M4B", "mp3" to "MP3", "mobi" to "MOBI", "azw3" to "AZW3",
    )

    /** Sorted as the web lists them, any it doesn't know last. */
    fun sorted(types: Iterable<String>): List<String> =
        types.sortedWith(compareBy({ order.indexOf(it).let { place -> if (place < 0) order.size else place } }, { it }))

    fun label(fileType: String): String = known[fileType] ?: fileType.uppercase()

    fun isKnown(fileType: String): Boolean = fileType in known

    /** Every File Type this version knows, which a Download can be made of. */
    val all: Set<String> get() = known.keys

    /** The audiobook File Types, whose Files are one or more Tracks played in order (ADR 0035). */
    val audiobooks: Set<String> = setOf("m4b", "mp3")

    fun isAudiobook(fileType: String): Boolean = fileType in audiobooks

    /** The audiobook File Types as a SQL list, for `file_type IN (...)`. */
    val audiobookSql: String get() = audiobooks.sorted().joinToString(",") { "'$it'" }

    /**
     * The File Types this version opens: audiobooks in the player, and
     * ebooks, comics and PDFs in the reader. Home's cards go on in a File of
     * one of these.
     */
    val openable: Set<String> get() = audiobooks + ReaderTypes.readable
}

/** The shape of a cover: its width over its height. */
object CoverShape {
    const val SQUARE = 1f
    const val BOOK = 2f / 3f

    /** A main File of a Book, for the shape of the Book's own cover. */
    data class Source(val fileType: String, val hasCover: Boolean)

    /** A File's own cover. */
    fun of(fileType: String): Float = if (FileTypes.isAudiobook(fileType)) SQUARE else BOOK

    /**
     * A Book's cover among others, as the web app's grid decides: by the
     * Library's setting, and in its fallback modes by which kinds of File the
     * Book has.
     */
    fun of(book: BookSummary): Float {
        val hasAudiobook = book.fileTypes.any(FileTypes::isAudiobook)
        val square = when (book.coverAspectRatio) {
            "audiobook" -> true
            "audiobook_fallback_book" -> hasAudiobook
            "book_fallback_audiobook" -> hasAudiobook && book.fileTypes.none(::isEbook)
            else -> false
        }
        return if (square) SQUARE else BOOK
    }

    /**
     * A Book's cover on its own, as its page shows it, from its main Files:
     * the shape of the File the server takes the cover from, picked by the
     * Library's setting among those with a cover, or with none, of the kind
     * that would give one. As the web's book page shapes it
     * (`getOwnCoverShape` in app/utils/coverSelection.ts).
     */
    fun own(coverAspectRatio: String, files: List<Source>): Float {
        val ebookCover = files.any { it.hasCover && isEbook(it.fileType) }
        val audiobookCover = files.any { it.hasCover && FileTypes.isAudiobook(it.fileType) }
        val hasEbook = files.any { isEbook(it.fileType) }
        val hasAudiobook = files.any { FileTypes.isAudiobook(it.fileType) }
        val square = when (coverAspectRatio) {
            "audiobook", "audiobook_fallback_book" -> audiobookCover || (!ebookCover && hasAudiobook)
            else -> !ebookCover && (audiobookCover || (!hasEbook && hasAudiobook))
        }
        return if (square) SQUARE else BOOK
    }

    private fun isEbook(fileType: String) = !FileTypes.isAudiobook(fileType) && FileTypes.isKnown(fileType)
}

/** What's left of a File, by what there is to count it by. */
sealed interface ProgressLeft {
    /** To the second. */
    data class Time(val seconds: Double) : ProgressLeft
    data class Pages(val count: Long) : ProgressLeft
    data class Words(val count: Long) : ProgressLeft

    companion object {
        /**
         * Null at the end, or with nothing to count it by. pagesLeft, when
         * known exactly, as the Read card knows it, is said rather than an
         * estimate from the percentage.
         */
        fun of(progress: Double, durationSeconds: Double?, pageCount: Long?, wordCount: Long?, pagesLeft: Long? = null): ProgressLeft? {
            val rest = 1 - progress.coerceIn(0.0, 1.0)
            return when {
                rest <= 0 -> null
                durationSeconds != null && durationSeconds > 0 -> {
                    // The fraction's rounding error can land a hair under a
                    // whole second; that's taken as the second, and a real
                    // fraction isn't.
                    val exact = durationSeconds * rest
                    val whole = Math.round(exact).toDouble()
                    Time(if (kotlin.math.abs(exact - whole) < 0.000001) whole else exact)
                }
                pageCount != null && pageCount > 0 -> Pages(pagesLeft ?: Math.round(pageCount * rest))
                wordCount != null && wordCount > 0 -> Words(Math.round(wordCount * rest))
                else -> null
            }
        }
    }
}
