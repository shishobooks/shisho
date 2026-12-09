package com.shishobooks.shisho.reader

import com.shishobooks.shisho.core.PageLocation
import kotlinx.serialization.Serializable

/** A message from the reader page's script (ReaderWeb/reader.js), as JSON. */
@Serializable
data class PageMessage(
    val type: String,
    val token: Int? = null,
    val loc: PageLocation? = null,
    val results: List<SearchResult>? = null,
    /** The current page's [index, page, pages] a neighbor stepped from. */
    val base: List<Int>? = null,
    val edge: Boolean? = null,
    /** A sync or jump that threw: the neighbor isn't anywhere. */
    val failed: Boolean? = null,
    val reason: String? = null,
    /** The move came from opening or syncing the page, not the reader. */
    val quiet: Boolean? = null,
    val toc: List<TocItem>? = null,
    val rtl: Boolean? = null,
    val fixedLayout: Boolean? = null,
    /** Each section's text, as the page that opened the book counted it. */
    val lengths: Map<String, Int>? = null,
    val contents: List<ContentsEntry>? = null,
    val active: Boolean? = null,
    val paragraphs: List<String>? = null,
    /** The note reference's box, in the WebView's CSS pixels. */
    val rect: List<Double>? = null,
    val href: String? = null,
    /** The CSS font-family around a note reference. */
    val fontFamily: String? = null,
    /** The line height around a note reference, as a multiple of the text's size. */
    val lineHeight: Double? = null,
    val dir: Int? = null,
    /** How far a pull has gone past a section's end or start, and how far it has to go to bring the section beside in. */
    val amount: Double? = null,
    val threshold: Double? = null,
    /** Whether letting go of the pull now would bring the section in. */
    val armed: Boolean? = null,
    /** Where the section a pull brings in starts along the book. */
    val destination: Double? = null,
    val message: String? = null,
) {
    @Serializable
    data class TocItem(val label: String, val href: String, val depth: Int)

    @Serializable
    data class ContentsEntry(
        /** Where the chapter is in this book, as foliate goes there. */
        val target: String? = null,
        /** Where it starts along the book, from 0 to 1. */
        val position: Double? = null,
    )

    /** A match of a search inside the Book, with the text around it, and the chapter it's in. */
    @Serializable
    data class SearchResult(val cfi: String, val pre: String, val match: String, val post: String, val chapter: String)
}
