package com.shishobooks.shisho.reader

import com.shishobooks.shisho.core.Connection

/** The reader open over the app: an ebook's, or a comic's or PDF's (ADR 0025), as the iOS app's OpenReader. */
sealed interface OpenReader {
    /** The Book it has open. */
    val bookId: Long

    fun close()

    fun foreground()

    fun background()

    fun connectionChanged(connection: Connection)

    data class Reflowable(val model: ReaderModel) : OpenReader {
        override val bookId get() = model.file.book.id

        override fun close() = model.close()

        override fun foreground() = model.foreground()

        override fun background() = model.background()

        override fun connectionChanged(connection: Connection) = model.connectionChanged(connection)
    }

    data class Pages(val model: PageReaderModel) : OpenReader {
        override val bookId get() = model.file.book.id

        override fun close() = model.close()

        override fun foreground() = model.foreground()

        override fun background() = model.background()

        override fun connectionChanged(connection: Connection) = model.connectionChanged(connection)
    }
}
