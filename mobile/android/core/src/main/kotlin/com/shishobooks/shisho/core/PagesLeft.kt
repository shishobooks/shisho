package com.shishobooks.shisho.core

import kotlin.math.ceil

/**
 * Pages left to a place further on, as the reader's bar shows for the
 * chapter and the book. The section showing is laid out, so its pages are
 * exact; past it the count is an estimate, at that section's pages per share
 * of the book, since the rest isn't laid out.
 */
object PagesLeft {
    /** The section showing, as a share of the book, and the page showing in it, from 1. */
    data class Section(val from: Double, val to: Double, val page: Int, val pages: Int)

    /** A section seen: its pages, and its share of the book. */
    data class Seen(val pages: Int, val share: Double)

    /**
     * Pages after the one showing, up to the one end falls on. Past the
     * section, pagesPerShare is the rate measured over the sections seen, or
     * this section's own when there's none. Null when that can't be told
     * yet: a reflowable section of one page (see [measures]) and no rate.
     */
    fun count(section: Section, to: Double, pagesPerShare: Double? = null, reflowable: Boolean = false): Int? {
        val pages = maxOf(1, section.pages)
        val page = section.page.coerceIn(1, pages)
        val perPage = (section.to - section.from) / pages
        if (perPage <= 0) return 0
        val leftHere = pages - page
        // Within a hair of the section's end is its end.
        if (to >= section.to - perPage / 2) {
            val past = to - section.to
            if (past <= 0) return leftHere
            val rate = pagesPerShare ?: (if (measures(section.pages, reflowable)) 1 / perPage else return null)
            return leftHere + maxOf(0, Math.round(past * rate).toInt())
        }
        val pageStart = section.from + (page - 1) * perPage
        val endPage = ceil((to - pageStart) / perPage).toInt()
        return minOf(maxOf(0, endPage - 1), leftHere)
    }

    /**
     * Pages after the one showing, before the chapter that starts on page
     * next in the section: the page it starts on is the next chapter's when
     * it starts at the top, and this one's too when it starts lower.
     */
    fun countToChapter(section: Section, next: Int, atTop: Boolean): Int = maxOf(0, next - section.page - (if (atTop) 1 else 0))

    /** Pages per share of the book over the sections seen that [measures] it, each weighed by its share. */
    fun pagesPerShare(sections: List<Seen>, reflowable: Boolean = false): Double? {
        val measuring = sections.filter { measures(it.pages, reflowable) }
        val share = measuring.sumOf { it.share }
        if (share <= 0) return null
        return measuring.sumOf { it.pages }.toDouble() / share
    }

    /**
     * Whether a section's pages measure the book's. A reflowable section of
     * one page may hold a line of text or a full page, as a blank title page
     * shows, so it doesn't; a fixed-layout book's sections are each a page.
     */
    fun measures(pages: Int, reflowable: Boolean): Boolean = !reflowable || pages > 1
}
