package com.shishobooks.shisho.core

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

/** Where a page is in the book, as the reader page's script reports it. */
@Serializable
data class PageLocation(
    val cfi: String? = null,
    val fraction: Double? = null,
    /** Where the page starts along the book; fraction is where it ends. */
    val start: Double? = null,
    /** The section showing and the page in it, for pages left; null when scrolled. */
    val section: SectionPlace? = null,
    /** The page in the section the next chapter starts on, when it starts in this section, and whether at the page's top. */
    val nextChapter: NextChapter? = null,
    /** Section index, page, and page count, as foliate's paginator counts them: one page from another means the same layout. */
    val index: Int? = null,
    val page: Int? = null,
    val pages: Int? = null,
    /** The reader is at the end of the book, which finishes the Read-through (app/utils/readerEnd.ts). */
    val atEnd: Boolean? = null,
    /** Which screen shows, for timing reading per page. */
    val screen: String? = null,
    /**
     * The links on the page, in the WebView's CSS pixels: x, y, width,
     * height, the id the script knows the link by, and 1 for a note
     * reference.
     */
    val links: List<List<Double>>? = null,
    /** The images big enough to open on their own, as links are given. */
    val images: List<List<Double>>? = null,
) {
    @Serializable
    data class NextChapter(val page: Int, val atTop: Boolean)

    @Serializable
    data class SectionPlace(val from: Double, val to: Double, val page: Int, val pages: Int)

    val base: List<Int>? get() = if (index != null && page != null && pages != null) listOf(index, page, pages) else null

    /**
     * Where the page showing starts along the book, for finding its chapter.
     * A layout that kept the page where it was keeps the start known before
     * when it doesn't say; a page shown or moved to without one has none, so
     * its chapter is found from where it ends rather than the last page's
     * start.
     */
    fun pageStart(before: Double?, laidOutAgain: Boolean): Double? = if (laidOutAgain) start ?: before else start
}

/** Where the reader is, as the tracker records it: a CFI in a Reflowable File, or a 0-based page in a Page-based one. */
data class ReadingPlace(
    /** Null before foliate names the place, which saves nothing. */
    val locator: Locator?,
    val fraction: Double,
    /** The reader is at the end of the File, which finishes the Read-through. */
    val atEnd: Boolean,
    /** Which screen shows, for timing reading per page. */
    val screen: String,
) {
    sealed interface Locator {
        data class Cfi(val cfi: String) : Locator

        data class Page(val page: Long) : Locator
    }

    companion object {
        fun of(location: PageLocation): ReadingPlace = ReadingPlace(
            locator = location.cfi?.let(Locator::Cfi), fraction = location.fraction ?: 0.0, atEnd = location.atEnd ?: false,
            screen = location.screen ?: location.cfi ?: "",
        )
    }
}

/**
 * Keeps an ebook File's Reading Position and Reading Sessions current while
 * it's open, in the account's journal (ADR 0024).
 *
 * Every move saves the place, a CFI or a page, with the session so far, so a
 * kill keeps both. Where the reader opened isn't reading and saves nothing.
 * Sessions follow [ReadingRules]; one that ends asks for a sync.
 * Read-throughs start and finish on the server from the positions, as for
 * the web readers.
 *
 * Call it from one thread, the main one. scope runs its idle check and its
 * checks for moves still to send, and calls requestSync, so a scope on the
 * main thread keeps it there; it should outlive the reader screen, so the
 * place goes out after the screen closes. Saves are queued on the store
 * ([CatalogStore.writeQueued]), so a move never waits on a commit, and a
 * sync it asks for sees them.
 */
class ReadingTracker(
    val fileId: Long,
    private val store: CatalogStore,
    private val scope: CoroutineScope,
    private val now: () -> Double = ::nowSeconds,
    /** Where a save that failed is told, for Diagnostics' reader lines. */
    private val log: (String) -> Unit = {},
    private val requestSync: () -> Unit,
) {
    private var session: ReadingSession? = null

    /** Where the reader is, once it showed a page. */
    private var location: ReadingPlace? = null

    /** The place last saved, so the same place isn't saved twice. */
    private var saved: Pair<ReadingPlace.Locator, Boolean>? = null

    /** The app is off the screen, so nothing counts until it's back. */
    private var away = false
    private var idleCheck: Job? = null
    private val checks = mutableListOf<Job>()

    /** The first page showed. Opening counts as input, so its time counts from now, not from while the book was loading. */
    fun opened(location: ReadingPlace) {
        // Opened again, as by Try Again: the session before ends here.
        session?.takeIf { it.awayAt == null }?.let { record(ReadingRules.snapshot(it, now())) }
        this.location = location
        location.locator?.let { saved = it to location.atEnd }
        val begun = ReadingRules.begin(fileId, location.screen, location.fraction, now())
        // A book that finished opening while the app was away counts from
        // when it's back.
        session = if (away) ReadingRules.background(begun, now()).first else begun
        startIdleCheck()
    }

    /** The reader moved: the page left counts its time, and the place is saved with the session so far. */
    fun moved(location: ReadingPlace) {
        this.location = location
        val at = now()
        val percentage = location.fraction
        val earlierScreen = session?.page
        val current = session?.let { ReadingRules.turned(it, location.screen, percentage, at) }
            ?: ReadingRules.begin(fileId, location.screen, percentage, at)
        session = current
        val locator = location.locator ?: return
        val atEnd = location.atEnd
        if (saved == locator to atEnd) {
            // Another screen of the same page, as down a webtoon's tall
            // strip: the time it counted is kept, so a kill can't lose it.
            if (earlierScreen != location.screen) {
                ReadingRules.snapshot(current, at)?.let { snapshot ->
                    store.recordReadingQueued(snapshot) { failed("couldn't save the session", it) }
                }
            }
            return
        }
        saved = locator to atEnd
        val cfi = (locator as? ReadingPlace.Locator.Cfi)?.cfi
        val page = (locator as? ReadingPlace.Locator.Page)?.page
        store.recordReadingQueued(
            fileId, cfi, page, percentage, atEnd, at, sessionId = current.id, sessionStartedAt = current.startedAt,
            session = ReadingRules.snapshot(current, at),
        ) { failed("couldn't save the place", it) }
        // The end goes out at once; the sync's reads wait for the save.
        if (atEnd) requestSync()
    }

    /** Input that isn't a move, such as a tap that shows the controls. A session ended by idling starts again here. */
    fun input() {
        val at = now()
        val current = session
        val location = location
        if (current != null) {
            session = ReadingRules.touched(current, at)
        } else if (location != null) {
            session = ReadingRules.begin(fileId, location.screen, location.fraction, at)
        }
    }

    /** The app went to the background or the phone locked: the session ends here, and goes on if the reader is back within 30 seconds. */
    fun background() {
        away = true
        session?.let {
            val (paused, ended) = ReadingRules.background(it, now())
            session = paused
            record(ended)
        }
        syncUnsentMoves()
    }

    fun foreground() {
        away = false
        val current = session ?: return
        val location = location
        val resumed = ReadingRules.foreground(current, now())
        if (resumed != null) {
            session = resumed
        } else if (location != null) {
            session = ReadingRules.begin(fileId, location.screen, location.fraction, now())
        }
    }

    /** The reader closed: the session ends now. */
    fun close() {
        idleCheck?.cancel()
        session?.let {
            session = null
            if (it.awayAt == null) record(ReadingRules.snapshot(it, now()))
        }
        // The place goes out at once, even after pages too quick to count,
        // or a sync asked for earlier that failed.
        syncUnsentMoves()
    }

    /** Five idle minutes end the session. */
    fun checkIdle() {
        val current = session ?: return
        if (!ReadingRules.isIdle(current, now())) return
        session = null
        record(ReadingRules.endIdle(current))
    }

    /** Waits for the saves and checks started so far, as tests need. */
    suspend fun settle() {
        checks.toList().joinAll()
        store.settleQueued()
    }

    private fun startIdleCheck() {
        idleCheck?.cancel()
        idleCheck = scope.launch {
            while (isActive) {
                delay(IDLE_CHECK_EVERY)
                checkIdle()
            }
        }
    }

    private fun record(ended: FinishedSession?) {
        if (ended == null) return
        store.recordReadingQueued(ended) { failed("couldn't save the session", it) }
        requestSync()
    }

    private fun failed(what: String, error: Throwable) = log("file $fileId: $what: ${describe(error)}")

    /** Asks for a sync when moves of this File wait in the journal, once the saves still queued land. */
    private fun syncUnsentMoves() {
        checks.removeAll { it.isCompleted }
        checks += scope.launch { if (store.hasUnsentMoves(fileId)) requestSync() }
    }

    companion object {
        /** How often, in milliseconds, the session is checked for five idle minutes. */
        const val IDLE_CHECK_EVERY = 15_000L
    }
}
