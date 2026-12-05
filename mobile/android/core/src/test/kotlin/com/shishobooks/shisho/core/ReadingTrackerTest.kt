package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/** What reading an ebook leaves in the journal, and when it asks for a sync. */
class ReadingTrackerTest {
    private val store = CatalogFixture.store()
    private var clock = 1_800_000_000.0
    private var syncs = 0

    private fun TestScope.tracker() = ReadingTracker(8, store, backgroundScope, now = { clock }) { syncs += 1 }

    private fun page(n: Int, percentage: Double = 0.1, atEnd: Boolean = false) =
        ReadingPlace(ReadingPlace.Locator.Cfi("epubcfi(/6/${n * 2}!/4/2)"), percentage, atEnd, screen = "$n:1")

    private suspend fun journal(tracker: ReadingTracker): List<String> {
        tracker.settle()
        return store.read { db -> db.query("SELECT type FROM journal ORDER BY seq") { it.string(0) } }
    }

    private suspend fun payload(type: String) =
        store.read { db -> db.first("SELECT payload FROM journal WHERE type = ?", type) { it.string(0) } }?.let { ShishoJson.parseToJsonElement(it).jsonObject }

    private fun wait(seconds: Double) {
        clock += seconds
    }

    /** Pages turned too quickly to count still move the place, which goes out when the reader closes. */
    @Test
    fun closingAfterASkimSendsThePlace() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        for (n in 2..4) {
            wait(1.0)
            tracker.moved(page(n, percentage = n / 10.0))
        }
        assertEquals(0, syncs)
        tracker.close()
        assertEquals(listOf("reading_position"), journal(tracker))
        assertEquals(1, syncs)
    }

    /** Where the reader opened isn't a move, and the same place twice is saved once. */
    @Test
    fun onlyMovesAreSaved() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        tracker.moved(page(1))
        assertEquals(emptyList(), journal(tracker))
        wait(6.0)
        tracker.moved(page(2))
        tracker.moved(page(2))
        assertEquals(listOf("reading_position", "reading_session"), journal(tracker))
    }

    /** Going to the background records the session there; closing while away doesn't record it again. */
    @Test
    fun backgroundThenCloseRecordsTheSessionOnce() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(20.0)
        tracker.background()
        assertEquals(listOf("reading_session"), journal(tracker))
        assertEquals(1, syncs)
        wait(10.0)
        tracker.close()
        assertEquals(listOf("reading_session"), journal(tracker))
    }

    /** Reaching the end is sent at once, and asked for again on closing while it still waits, as after a sync that failed. */
    @Test
    fun reachingTheEndSyncs() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(6.0)
        tracker.moved(page(9, percentage = 1.0, atEnd = true))
        assertEquals(1, syncs)
        tracker.close()
        tracker.settle()
        assertEquals(3, syncs)
    }

    /** Opening again, as Try Again does after a page failed, records the session before it instead of dropping it. */
    @Test
    fun openingAgainRecordsTheSessionBefore() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(20.0)
        tracker.opened(page(1))
        assertEquals(listOf("reading_session"), journal(tracker))
    }

    /** A book that finishes opening while the app is away counts nothing until it's back. */
    @Test
    fun openingWhileAwayCountsFromTheReturn() = runTest {
        val tracker = tracker()
        tracker.background()
        tracker.opened(page(1))
        wait(25.0)
        tracker.foreground()
        wait(8.0)
        tracker.moved(page(2))
        tracker.settle()
        assertEquals(8, payload("reading_session")?.get("duration")?.jsonPrimitive?.long)
    }

    private suspend fun durations(tracker: ReadingTracker): List<Long> {
        tracker.settle()
        return store.read { db -> db.query("SELECT payload FROM journal WHERE type = 'reading_session' ORDER BY seq") { it.string(0) } }
            .map { ShishoJson.parseToJsonElement(it).jsonObject["duration"]!!.jsonPrimitive.long }
    }

    /** Back within 30 seconds, the session goes on: the time away isn't counted, and it's still one session. */
    @Test
    fun comingBackSoonGoesOn() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(20.0)
        tracker.background()
        wait(10.0)
        tracker.foreground()
        wait(15.0)
        tracker.close()
        assertEquals(listOf(35L), durations(tracker))
    }

    /** Back after 30 seconds, a new session starts. */
    @Test
    fun comingBackLaterStartsAgain() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(20.0)
        tracker.background()
        wait(40.0)
        tracker.foreground()
        wait(15.0)
        tracker.close()
        assertEquals(listOf(20L, 15L), durations(tracker))
    }

    /** Input after idling ended the session starts another, from then. */
    @Test
    fun inputAfterIdlingStartsAgain() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(400.0)
        tracker.checkIdle()
        wait(5.0)
        tracker.input()
        wait(10.0)
        tracker.close()
        assertEquals(listOf(120L, 10L), durations(tracker))
    }

    /** Another screen of the same place saves the session so far, but not the place again. */
    @Test
    fun anotherScreenOfThePlaceSavesTheSession() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(10.0)
        tracker.moved(page(1).copy(screen = "1:2"))
        assertEquals(listOf("reading_session"), journal(tracker))
        assertEquals(listOf(10L), durations(tracker))
    }

    /** Five idle minutes end the session at its last input, or two minutes into the page. */
    @Test
    fun idlingEndsTheSession() = runTest {
        val tracker = tracker()
        tracker.opened(page(1))
        wait(30.0)
        tracker.checkIdle()
        assertEquals(emptyList(), journal(tracker))
        wait(301.0)
        tracker.checkIdle()
        assertEquals(listOf("reading_session"), journal(tracker))
        assertEquals(1, syncs)
        assertEquals(120, payload("reading_session")?.get("duration")?.jsonPrimitive?.long)
    }

    /** A comic's or a PDF's place is a 0-based page: a turn saves it as one, and reaching the last page is the end, sent at once. */
    @Test
    fun pagesAreSavedAsPages() = runTest {
        val tracker = tracker()
        fun page(n: Long) = ReadingPlace(ReadingPlace.Locator.Page(n), n / 4.0, atEnd = n == 4L, screen = n.toString())
        tracker.opened(page(0))
        wait(6.0)
        tracker.moved(page(4))
        tracker.settle()
        val sent = payload("reading_position")!!
        assertEquals(4, sent["page"]?.jsonPrimitive?.long)
        assertNull(sent["cfi"])
        assertEquals(true, sent["at_end"]?.jsonPrimitive?.boolean)
        assertEquals(1, syncs)
    }

    /** Where the reader's page script says it is, as the tracker records it. */
    @Test
    fun aPageLocationIsAPlace() {
        val location = ShishoJson.decodeFromString(
            PageLocation.serializer(),
            """{"cfi":"epubcfi(/6/4!/4/2)","fraction":0.25,"atEnd":false,"screen":"2:3","index":2,"page":3,"pages":9,
               "section":{"from":0.2,"to":0.3,"page":3,"pages":9},"nextChapter":{"page":7,"atTop":true}}""",
        )
        assertEquals(ReadingPlace(ReadingPlace.Locator.Cfi("epubcfi(/6/4!/4/2)"), 0.25, atEnd = false, screen = "2:3"), ReadingPlace.of(location))
        assertEquals(listOf(2, 3, 9), location.base)
        assertEquals(PageLocation.NextChapter(7, atTop = true), location.nextChapter)
        // Before foliate names a place, the screen falls back to the CFI, or nothing.
        assertEquals(ReadingPlace(null, 0.0, atEnd = false, screen = ""), ReadingPlace.of(PageLocation()))
    }
}
