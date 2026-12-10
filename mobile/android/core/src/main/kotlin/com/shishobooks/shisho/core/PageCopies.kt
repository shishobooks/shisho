package com.shishobooks.shisho.core

import java.io.IOException

/** Why a downloaded comic or PDF won't open, where downloading it again couldn't help. */
sealed class PageCopyFailure(message: String) : IOException(message) {
    /** The server couldn't read the CBZ's pages, so it sent none. */
    class NoPages : PageCopyFailure("the server listed no pages")

    /** A page the server lists isn't in this copy, as an older copy kept while a replacement with renamed pages downloads. */
    class NotThisCopy : PageCopyFailure("a listed page isn't in this copy")

    /** Opening the PDF needs a password, which the reader can't ask for. */
    class Locked : PageCopyFailure("the PDF needs a password")
}

/** Which copy of a Page-based File opens (ADR 0025). */
object PageCopies {
    /**
     * Whether a copy that won't open is removed, so Try Again downloads it
     * again: only when downloading it again could help, unlike a CBZ whose
     * pages the server couldn't read or a PDF with a password.
     */
    fun removesCopy(error: Throwable): Boolean = error !is PageCopyFailure

    /**
     * A CBZ's pages: the archive entries Shisho named, in Shisho's order, so
     * a page number is the same page everywhere. The server lists the pages
     * of the copy it has, by the names in it, so every one is in the same
     * copy here; one missing means this is another copy.
     */
    fun pages(archive: ZipArchive, names: List<String>): List<ZipArchive.Entry> {
        if (names.isEmpty()) throw PageCopyFailure.NoPages()
        val found = archive.entries(names)
        return found.map { it ?: throw PageCopyFailure.NotThisCopy() }
    }
}

/**
 * When a PDF opens afresh. PDFium keeps what it decoded for a page with the
 * document, so opening it again every few pages lets that go and keeps
 * memory flat however far the reader pages, as the iOS app does. Thumbnails
 * decode a scan's images too, so they count, half as much as a page drawn
 * at a screen's size.
 */
class PdfReopening(private val pagesPerOpening: Int = PAGES_PER_OPENING) {
    private var drawn = 0
    private var last = 0

    /** Counts a page about to be drawn at most maxPixel on its longer side, and says whether to open the document again first. */
    fun drawing(maxPixel: Int): Boolean {
        last = if (maxPixel >= SCREEN_SIZE) 2 else 1
        drawn += last
        return drawn > pagesPerOpening * 2
    }

    /** The document opened again, so the count starts over from the page about to be drawn in it. */
    fun reopened() {
        drawn = last
    }

    companion object {
        /** Pages drawn at a screen's size before the document opens again. */
        const val PAGES_PER_OPENING = 8

        /** The size from which a page drawn counts fully toward opening it again. */
        const val SCREEN_SIZE = 1000
    }
}
