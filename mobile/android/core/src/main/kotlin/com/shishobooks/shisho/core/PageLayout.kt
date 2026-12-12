package com.shishobooks.shisho.core

import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt
import kotlin.math.sqrt

/** A page's or a box's size: pixels for a CBZ's page, points for a PDF's, or the screen's pixels. */
data class PageSize(val width: Double, val height: Double)

/** Where a page sits in a box, in the box's own units. */
data class PageFrame(val x: Double, val y: Double, val width: Double, val height: Double) {
    val right: Double get() = x + width
    val bottom: Double get() = y + height
}

/** An entry in a Page-based File's contents: one of Shisho's chapters, a PDF's outline among them. */
data class PageEntry(
    val id: Int,
    val title: String,
    val depth: Int,
    /** The 0-based page it starts on, kept within the File, or null for a heading that goes nowhere. */
    val page: Int?,
    /** Where it starts along the File, from 0 to 1, for the scrubber's marks. */
    val position: Double?,
)

/** Pages left to the end of the chapter, null before the first chapter or without chapters, and of the book. */
data class PageCount(val chapter: Int?, val book: Int)

/** How a Page-based File's pages lie on the screen (ADR 0025), as the iOS app's PageLayout. */
object PageLayout {
    /**
     * A page at least this many times taller than it is wide is a strip from
     * a comic made for vertical scrolling, as the web reader judges
     * (app/hooks/useDetectedPageFlow.ts).
     */
    const val TALL_PAGE_RATIO = 2.5

    /**
     * The flow a Book opens in until the user picks one, from its pages'
     * shapes as the web reader picks it: scrolled when the two pages after
     * the cover, often printed size even in a webtoon, or the only page, are
     * a tall strip.
     */
    fun detectedFlow(sizes: List<PageSize>): PageFlow {
        val probed = if (sizes.size == 1) listOf(0) else listOf(1, 2).filter { it < sizes.size }
        val tall = probed.any { sizes[it].width > 0 && sizes[it].height / sizes[it].width >= TALL_PAGE_RATIO }
        return if (tall) PageFlow.Scrolled else PageFlow.Paginated
    }

    /**
     * The screens the pages are shown on, each one or two pages in reading
     * order. Turned sideways (twoUp), pages pair into spreads, except the
     * cover, a wide page (two printed pages scanned as one), and a page whose
     * partner would be wide or missing, which stand alone.
     */
    fun spreads(sizes: List<PageSize>, twoUp: Boolean): List<List<Int>> {
        if (sizes.isEmpty()) return emptyList()
        if (!twoUp) return sizes.indices.map { listOf(it) }
        fun wide(page: Int) = sizes[page].width > sizes[page].height
        val spreads = mutableListOf(listOf(0))
        var page = 1
        while (page < sizes.size) {
            if (wide(page) || page == sizes.size - 1 || wide(page + 1)) {
                spreads += listOf(page)
                page += 1
            } else {
                spreads += listOf(page, page + 1)
                page += 2
            }
        }
        return spreads
    }

    /** The spread showing page. */
    fun spread(page: Int, spreads: List<List<Int>>): Int = spreads.indexOfFirst { page in it }.coerceAtLeast(0)

    /** The page a spread records as the reader's place: its first, or the File's last when it shows it, so reaching the last spread is reaching the end. */
    fun place(spread: List<Int>, pageCount: Int): Int = if ((pageCount - 1) in spread) pageCount - 1 else spread.firstOrNull() ?: 0

    /** The frames of a spread's pages, left to right on screen, at one height and fitted in box. */
    fun frames(sizes: List<PageSize>, box: PageSize): List<PageFrame> {
        if (sizes.isEmpty() || box.width <= 0 || box.height <= 0) return emptyList()
        val widths = sizes.map { if (it.height > 0) it.width / it.height else 1.0 }
        val total = widths.sum()
        val height = min(box.height, box.width / max(total, 0.0001))
        var x = (box.width - total * height) / 2
        val y = (box.height - height) / 2
        return widths.map { width ->
            PageFrame(x, y, width * height, height).also { x += width * height }
        }
    }

    /**
     * Shisho's chapters as the contents, a PDF's outline among them: each
     * goes to the page it starts on, kept within the File, and is placed
     * along the scrubber there. A heading with no page goes nowhere.
     */
    fun contents(chapters: List<ReaderChapter>, pageCount: Int): List<PageEntry> = chapters.mapIndexed { index, chapter ->
        val start = chapter.startPage?.let { it.coerceIn(0L, max(0, pageCount - 1).toLong()).toInt() }
        PageEntry(index, chapter.title, chapter.depth, start, start?.let { fraction(it, pageCount) })
    }

    /**
     * Pages left to the end of the chapter and of the book, counted from the
     * last page shown, as the ebook reader counts them. The chapter is the
     * one at is in, the page the title names, or else the first shown's, and
     * ends where the next one starts; before the first chapter, or without
     * chapters, there's only the book's count.
     */
    fun pagesLeft(shown: List<Int>, at: Int? = null, pageCount: Int, contents: List<PageEntry>): PageCount {
        val first = at ?: shown.minOrNull() ?: 0
        val last = shown.maxOrNull() ?: 0
        val book = max(0, pageCount - 1 - last)
        val starts = contents.mapNotNull { it.page }.toSortedSet().toList()
        val current = starts.lastOrNull { it <= first } ?: return PageCount(null, book)
        val end = (starts.firstOrNull { it > current } ?: pageCount) - 1
        return PageCount(max(0, end - last), book)
    }

    /**
     * The chapter page is in: the latest start at or before page, whatever
     * order the outline lists its chapters in, as pagesLeft counts it; of two
     * starting on one page, the later listed.
     */
    fun entry(page: Int, contents: List<PageEntry>): PageEntry? {
        var found: PageEntry? = null
        for (entry in contents) {
            val start = entry.page ?: continue
            if (start <= page && start >= (found?.page ?: Int.MIN_VALUE)) found = entry
        }
        return found
    }

    /** How far through the File page is, as the web reader counts it: the first page is 0 and the last 1. */
    fun fraction(page: Int, pageCount: Int): Double = if (pageCount > 1) page.toDouble() / (pageCount - 1) else 0.0

    /** The page fraction of the way through lands on. */
    fun page(fraction: Double, pageCount: Int): Int {
        if (pageCount <= 1 || !fraction.isFinite()) return 0
        return (fraction * (pageCount - 1)).roundToInt().coerceIn(0, pageCount - 1)
    }

    /**
     * Where the scrolled column's top goes, unzoomed, once the view changes
     * size, from top, where it was at zoom. Null goes to the top of the page
     * the reader is on instead: when the pages were laid out again, at a new
     * width or for the first time, or while a page is still to be gone to.
     * Only the height changing, as in split screen, keeps the place, as far
     * as the column's end allows.
     */
    fun stripTopAfterResize(relaidOut: Boolean, goingToPage: Boolean, top: Float, zoom: Float, columnHeight: Float, viewHeight: Float): Float? {
        if (relaidOut || goingToPage) return null
        return (top / zoom).coerceIn(0f, max(0f, columnHeight - viewHeight))
    }
}

/** The sizes pages decode at (ADR 0025), as the iOS app's PageImages. */
object PageImages {
    /**
     * The most pixels a page is ever decoded at, zoomed in or not: past this
     * a scan's every pixel would cost more memory than it shows. By area
     * rather than side, so a webtoon's tall strip still decodes at the
     * screen's width.
     */
    const val LARGEST_AREA = 4096 * 4096

    /** The longest side a request can ask for: a strip many screens tall. */
    const val LARGEST_PIXEL = 16384

    /** A page's shape when it can't be read: portrait, as most are. */
    val UNKNOWN_SIZE = PageSize(2.0, 3.0)

    /** The longer side to decode a page of size at, for a request of maxPixel: no more than its pixels fit under LARGEST_AREA. */
    fun side(size: PageSize, maxPixel: Int): Int {
        val long = max(size.width, size.height)
        val short = max(1.0, min(size.width, size.height))
        val byArea = sqrt(LARGEST_AREA.toDouble() * (long / short)).toInt()
        return max(1, min(min(maxPixel, LARGEST_PIXEL), byArea))
    }

    /** The size an image is when drawn upright: EXIF orientations 5 to 8 turn it on its side. */
    fun upright(width: Int, height: Int, orientation: Int): PageSize =
        if (orientation in 5..8) PageSize(height.toDouble(), width.toDouble()) else PageSize(width.toDouble(), height.toDouble())

    /** The size a request for maxPixel is decoded at, rounded up, so near sizes share an image. */
    fun bucket(maxPixel: Int): Int = max(64, (min(maxPixel, LARGEST_PIXEL) + 63) / 64 * 64)
}

/**
 * The page reader's settings kept on the device, for every account on it,
 * as the web keeps them per browser: whether right-to-left Files turn the
 * other way. The Page flow is the Book's, kept on the server with the
 * user's record of it ([pageFlow]).
 */
data class PageReaderSettings(
    /** Right-to-left Files, as manga, turn right to left. Off, every File turns left to right. */
    val followReadingDirection: Boolean = true,
) {
    /** Whether a File turns right to left: its own Reading Direction, while it's followed. */
    fun rightToLeft(fileRunsRightToLeft: Boolean): Boolean = followReadingDirection && fileRunsRightToLeft

    fun save(settings: Settings) = settings.set(FOLLOW_KEY, if (followReadingDirection) "1" else "0")

    companion object {
        /** The key iOS keeps it under. */
        const val FOLLOW_KEY = "reader.followReadingDirection"

        fun load(settings: Settings): PageReaderSettings = PageReaderSettings(followReadingDirection = settings.string(FOLLOW_KEY) != "0")
    }
}
