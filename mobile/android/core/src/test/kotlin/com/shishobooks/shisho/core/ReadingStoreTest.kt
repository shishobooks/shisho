package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.core.PlaceRules.EbookPlace
import com.shishobooks.shisho.core.PlaceRules.EbookStart
import kotlin.random.Random
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/**
 * Reading an ebook in one account's database: CFI Reading Positions and
 * Reading Sessions go into the journal, the table of contents comes from
 * Shisho's chapters, and a File opens at the newest place across devices.
 */
class ReadingStoreTest {
    private val now = 1_800_000_000.0

    private suspend fun novel(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                """
                {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Books","cover_aspect_ratio":"book"}},
                 {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"The Harness Novel","sort_title":"Harness Novel",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],"files":[
                   {"id":8,"file_type":"epub","file_role":"main","size_bytes":4096,"display_name":"Novel","word_count":80321,"language":"en","chapters":[
                    {"id":20,"title":"Part One","href":"part1.xhtml"},
                    {"id":21,"parent_id":20,"title":"Chapter One","href":"chapter1.xhtml"},
                    {"id":22,"parent_id":20,"title":"Chapter Two","href":"chapter2.xhtml#start"},
                    {"id":23,"title":"Notes"}]},
                   {"id":9,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600,"chapters":[]}]}}],
                 "cursor":2}
                """,
            ),
        )
    }

    private suspend fun CatalogStore.journal() = read { db ->
        db.query("SELECT type, payload FROM journal ORDER BY seq") { it.string("type") to it.string("payload") }
    }

    private fun payload(json: String): JsonObject = ShishoJson.parseToJsonElement(json).jsonObject

    private fun session(id: String, duration: Long, end: Double) =
        FinishedSession(sittingId = id, fileId = 8, startedAt = now, endedAt = now + end, startPercentage = 0.1, endPercentage = 0.2, duration = duration)

    private suspend fun CatalogStore.turn(cfi: String, percentage: Double, at: Double = now, session: String = "s", atEnd: Boolean = false) =
        recordReading(8, cfi, page = null, percentage = percentage, atEnd = atEnd, at = at, sessionId = session, sessionStartedAt = now, session = null)

    private suspend fun CatalogStore.serverPosition(cfi: String?, percentage: Double, at: String, device: String?, file: Long = 8, page: Long? = null) =
        apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"reading_position","id":$file,"reading_position":{"file_id":$file,"cfi":${cfi?.let { "\"$it\"" }},
                  "page":$page,"percentage":$percentage,"occurred_at":"$at","source":"web_reader","device_id":${device?.let { "\"$it\"" }}}}],
                  "cursor":${Random.nextInt(3, 1000)}}""",
            ),
            ownDeviceId = "me",
        )

    private suspend fun CatalogStore.opening(file: Long = 8) = read { ebookOpening(it, file, "me") }

    // Recording

    /** A turn saves the CFI and the session so far together; later turns of the same session replace both until they're sent. */
    @Test
    fun turnsSaveTheCfiAndTheSessionSoFar() = runTest {
        val store = novel()
        store.recordReading(8, "epubcfi(/6/4!/4/2)", null, 0.1, atEnd = false, at = now, sessionId = "s1", sessionStartedAt = now, session = session("s1", 6, 6.0))
        store.recordReading(
            8, "epubcfi(/6/6!/4/2)", null, 0.2, atEnd = false, at = now + 20, sessionId = "s1", sessionStartedAt = now, session = session("s1", 20, 20.0),
        )

        val rows = store.journal()
        assertEquals(listOf("reading_position", "reading_session"), rows.map { it.first })
        val position = payload(rows[0].second)
        assertEquals(8, position["file_id"]?.jsonPrimitive?.long)
        assertEquals("epubcfi(/6/6!/4/2)", position["cfi"]?.jsonPrimitive?.content)
        assertEquals(0.2, position["percentage"]?.jsonPrimitive?.double)
        assertNull(position["seconds"])
        assertNull(position["listened_seconds"])
        assertNull(position["page"])
        // When the session began, so a Read-through it starts begins then.
        assertEquals(JournalTime.string(now), position["listening_since"]?.jsonPrimitive?.content)
        val sent = payload(rows[1].second)
        assertEquals("s1", sent["session_id"]?.jsonPrimitive?.content)
        assertEquals(20, sent["duration"]?.jsonPrimitive?.long)

        val local = assertNotNull(store.read { localPlace(it, 8) })
        assertEquals("epubcfi(/6/6!/4/2)", local.cfi)
        assertEquals(0.2, local.percentage)
        assertTrue(local.pending)
    }

    /** Reaching the end is always sent, never replaced by a later move. */
    @Test
    fun reachingTheEndIsKept() = runTest {
        val store = novel()
        store.turn("epubcfi(/6/20!/4/2)", 1.0, atEnd = true)
        store.turn("epubcfi(/6/18!/4/2)", 0.95, at = now + 5)
        assertEquals(listOf(true, false), store.journal().map { payload(it.second)["at_end"]?.jsonPrimitive?.boolean ?: false })
    }

    /** Every end is sent, in order: the server finishes at the first and undoes it only for a move back soon after. */
    @Test
    fun everyEndIsSent() = runTest {
        val store = novel()
        listOf("epubcfi(/6/20!/4/2)", "epubcfi(/6/18!/4/2)", "epubcfi(/6/20!/4/4)").forEachIndexed { offset, cfi ->
            store.turn(cfi, if (offset == 1) 0.95 else 1.0, at = now + offset * 1200, atEnd = offset != 1)
        }
        assertEquals(
            listOf("epubcfi(/6/20!/4/2)", "epubcfi(/6/18!/4/2)", "epubcfi(/6/20!/4/4)"),
            store.journal().map { payload(it.second)["cfi"]?.jsonPrimitive?.content },
        )
    }

    /** Turns of two sessions are sent apart, even before either counted time, so the first turn that starts a Read-through isn't replaced by a later day's. */
    @Test
    fun turnsOfAnotherSessionAreKept() = runTest {
        val store = novel()
        store.turn("epubcfi(/6/4!/4/2)", 0.1, session = "a")
        store.recordReading(8, "epubcfi(/6/6!/4/2)", null, 0.2, atEnd = false, at = now + 86400, sessionId = "b", sessionStartedAt = now + 86400, session = null)
        assertEquals(2, store.journal().size)
    }

    /** Saves made while the reader moves don't wait, and land in order before any read or write after them. */
    @Test
    fun queuedTurnsLandInOrder() = runTest {
        val store = novel()
        val failures = mutableListOf<Throwable>()
        for (n in 1..5) {
            store.recordReadingQueued(
                8, "epubcfi(/6/${n * 2}!/4/2)", null, n / 10.0, atEnd = false, at = now + n, sessionId = "s", sessionStartedAt = now,
                session = session("s", n.toLong(), n.toDouble()), onFailure = { failures += it },
            )
        }
        val rows = store.journal()
        assertEquals(listOf("reading_position", "reading_session"), rows.map { it.first })
        assertEquals("epubcfi(/6/10!/4/2)", payload(rows[0].second)["cfi"]?.jsonPrimitive?.content)
        assertEquals(5, payload(rows[1].second)["duration"]?.jsonPrimitive?.long)
        assertEquals(emptyList(), failures)
    }

    /** An audiobook's move after an ebook's place, as for a File read and then listened to, keeps no CFI. */
    @Test
    fun anAudiobookMoveKeepsNoCfi() = runTest {
        val store = novel()
        store.turn("epubcfi(/6/4!/4/2)", 0.1)
        store.recordPosition(8, 30.0, 0.2, now + 1, atEnd = false, sitting = null)
        assertNull(assertNotNull(store.read { localPlace(it, 8) }).cfi)
    }

    /** Staying where the reader is, over another device's place, keeps it for the next open even with no turn of this device's to send. */
    @Test
    fun stayingKeepsThePlaceWithoutSendingIt() = runTest {
        val store = novel()
        store.serverPosition("epubcfi(/6/14!/4/2)", 0.6, "2026-05-02T10:00:00Z", device = "tablet")
        store.stayHere(8, "epubcfi(/6/4!/4/2)", percentage = 0.1, at = now)
        val choice = store.opening()
        assertEquals(EbookStart.Cfi("epubcfi(/6/4!/4/2)"), choice.start)
        assertNull(choice.offer)
        assertEquals(0, store.journal().size)
    }

    /** Staying replaces an older place of this device's, so the next open isn't sent back to it. */
    @Test
    fun stayingReplacesAnOlderPlaceHere() = runTest {
        val store = novel()
        store.turn("epubcfi(/6/4!/4/2)", 0.1)
        store.write { it.execute("DELETE FROM journal") }
        store.serverPosition("epubcfi(/6/10!/4/2)", 0.4, "2030-01-01T10:00:00Z", device = "tablet")
        store.serverPosition("epubcfi(/6/14!/4/2)", 0.6, "2030-01-02T10:00:00Z", device = "laptop")
        store.stayHere(8, "epubcfi(/6/10!/4/2)", percentage = 0.4, at = now)
        val choice = store.opening()
        assertEquals(EbookStart.Cfi("epubcfi(/6/10!/4/2)"), choice.start)
        assertNull(choice.offer)
    }

    /** A session ending on its own, as when the reader closes, is queued with no move. */
    @Test
    fun aSessionCanBeSavedAlone() = runTest {
        val store = novel()
        store.recordReading(session("s2", 30, 40.0))
        assertEquals(listOf("reading_session"), store.journal().map { it.first })
    }

    // Where it opens

    /** With nothing moved here, a File opens at the server's place. */
    @Test
    fun itOpensAtTheServersPlace() = runTest {
        val store = novel()
        store.serverPosition("epubcfi(/6/8!/4/2)", 0.4, "2026-05-01T10:00:00Z", device = null)
        val choice = store.opening()
        assertEquals(EbookStart.Cfi("epubcfi(/6/8!/4/2)"), choice.start)
        assertNull(choice.offer)
    }

    /** A place another reader left only as a percentage opens there. */
    @Test
    fun aPercentageOnlyPlaceOpensAtItsPercentage() = runTest {
        val store = novel()
        store.serverPosition(null, 0.25, "2026-05-01T10:00:00Z", device = "kobo")
        val choice = store.opening()
        assertEquals(EbookStart.Fraction(0.25), choice.start)
        assertEquals(0.25, choice.percentage)
    }

    @Test
    fun aNewFileOpensAtTheStart() = runTest {
        assertNull(novel().opening().start)
    }

    /** Moves here not yet sent win, and another device's newer place is offered instead of jumped to. */
    @Test
    fun bothMovedOffersTheOtherPlace() = runTest {
        val store = novel()
        store.serverPosition("epubcfi(/6/4!/4/2)", 0.1, "2026-05-01T10:00:00Z", device = null)
        store.turn("epubcfi(/6/6!/4/2)", 0.2)
        store.serverPosition("epubcfi(/6/14!/4/2)", 0.6, "2026-05-02T10:00:00Z", device = "tablet")

        val choice = store.opening()
        assertEquals(EbookStart.Cfi("epubcfi(/6/6!/4/2)"), choice.start)
        assertEquals("epubcfi(/6/14!/4/2)", choice.offer?.cfi)
        assertEquals(0.6, choice.offer?.percentage)
    }

    /** A place with no CFI to compare, as one from a copy a user linked, is the same as one this close by percentage. */
    @Test
    fun nearbyPercentagesAreTheSame() {
        val place = ServerPlace(0.0, now, "tablet", "shisho_app", cfi = null, percentage = 0.2015)
        assertNull(PlaceRules.offerWhileReading(place, EbookPlace("epubcfi(/6/6!/4/2)", 0.2), known = null, ownDeviceId = "me"))
        val far = ServerPlace(0.0, now, "tablet", "shisho_app", cfi = null, percentage = 0.6)
        assertEquals(far, PlaceRules.offerWhileReading(far, EbookPlace("epubcfi(/6/6!/4/2)", 0.2), known = null, ownDeviceId = "me"))
    }

    /** Two places with CFIs are compared by where they are, whatever each reader measures their percentages as. */
    @Test
    fun placesWithCfisAreComparedByWhereTheyAre() {
        val elsewhere = ServerPlace(0.0, now, "kobo", "koreader", cfi = "epubcfi(/6/6!/4/40/1:0)", percentage = 0.2)
        assertEquals(
            elsewhere,
            PlaceRules.offerWhileReading(elsewhere, EbookPlace("epubcfi(/6/6!/4,/2/1:0,/8/1:0)", 0.2), known = null, ownDeviceId = "me"),
        )
    }

    /**
     * A place on the page the reader is showing is where the reader is,
     * however differently another reader measures how far through the book
     * it is: KOReader's place comes as a point, and this reader's as its page.
     */
    @Test
    fun aPlaceOnThePageShowingIsTheSame() {
        val page = EbookPlace("epubcfi(/6/22!/4/2,/308/6/1:13,/322/1:127)", 0.2218)
        val onIt = ServerPlace(0.0, now, "kobo", "koreader", cfi = "epubcfi(/6/22!/4/2/314/1:40)", percentage = 0.1938)
        assertNull(PlaceRules.offerWhileReading(onIt, page, known = null, ownDeviceId = "me"))
        val pageBefore = ServerPlace(0.0, now, "kobo", "koreader", cfi = "epubcfi(/6/22!/4/2/300/1:0)", percentage = 0.1917)
        assertEquals(pageBefore, PlaceRules.offerWhileReading(pageBefore, page, known = null, ownDeviceId = "me"))
    }

    /** A place another device left before the reader knew of one, or this device's own, isn't offered. */
    @Test
    fun onlyAnotherDevicesNewerPlaceIsOffered() {
        val place = ServerPlace(0.0, now, "kobo", "koreader", cfi = "epubcfi(/6/40!/4/2)", percentage = 0.9)
        val here = EbookPlace("epubcfi(/6/4!/4/2)", 0.1)
        assertNull(PlaceRules.offerWhileReading(place, here, known = now, ownDeviceId = "me"))
        assertNull(PlaceRules.offerWhileReading(place.copy(deviceId = "me"), here, known = null, ownDeviceId = "me"))
        assertEquals(place, PlaceRules.offerWhileReading(place, here, known = now - 1, ownDeviceId = "me"))
        assertNull(PlaceRules.offerWhileReading(null, here, known = null, ownDeviceId = "me"))
    }

    /**
     * A place where the reader was sent, opening the book or from the offer,
     * is where the reader is until they move, even when the screen landed a
     * few lines past it, as a scrolled book can.
     */
    @Test
    fun thePlaceTheReaderWasSentToIsTheSame() {
        val screen = EbookPlace("epubcfi(/6/10!/4,/18/1:300,/26/1:75)", 0.419)
        val back = ServerPlace(0.0, now, "kobo", "koreader", cfi = "epubcfi(/6/10!/4/18/1:142)", percentage = 0.4367)
        assertNull(PlaceRules.offerWhileReading(back, screen, sentTo = "epubcfi(/6/10!/4,/18/1:142,/24/1:75)", known = null, ownDeviceId = "me"))
        assertEquals(back, PlaceRules.offerWhileReading(back, screen, known = null, ownDeviceId = "me"), "once the reader moves, it's another place")
    }

    /**
     * Gone to another device's place, the reader saves the page it landed on
     * as that place, not as the page's top: saving the top would send the
     * other device back a place a little before its own.
     */
    @Test
    fun aLandedPageIsSavedAsThePlaceItWentTo() {
        val target = "epubcfi(/6/22!/4/2/314/1:40)"
        assertEquals(target, PlaceRules.arrived("epubcfi(/6/22!/4/2,/308/6/1:13,/322/1:127)", goingTo = target))
        assertNull(PlaceRules.arrived("epubcfi(/6/22!/4/2,/322/1:127,/336/1:20)", goingTo = target), "the page after")
        assertNull(PlaceRules.arrived(null, goingTo = target))
    }

    /** Pages are compared as pages: one page away is another place, however close its percentage in a long book. */
    @Test
    fun pagesAreTheSamePlaceOnlyOnTheSamePage() {
        val place = ServerPlace(0.0, now, "tablet", "shisho_app", percentage = 0.501, page = 501)
        assertEquals(place, PlaceRules.offerWhileReading(place, EbookPlace(null, 0.5), page = 500, known = null, ownDeviceId = "me"))
        assertNull(PlaceRules.offerWhileReading(place, EbookPlace(null, 0.6), page = 501, known = null, ownDeviceId = "me"))
    }

    /** The same place by CFI, or by percentage where either has none, isn't another place. */
    @Test
    fun ebookPlacesDifferByWhereTheyAre() {
        assertFalse(PlaceRules.ebookPlacesDiffer(EbookPlace("epubcfi(/6/4!/4/2)", 0.1), EbookPlace("epubcfi(/6/4!/4/2)", 0.9)))
        assertTrue(PlaceRules.ebookPlacesDiffer(EbookPlace("epubcfi(/6/4!/4/2)", 0.1), EbookPlace("epubcfi(/6/6!/4/2)", 0.1)))
        assertFalse(PlaceRules.ebookPlacesDiffer(EbookPlace(null, 0.1), EbookPlace("epubcfi(/6/6!/4/2)", 0.104)))
        assertTrue(PlaceRules.ebookPlacesDiffer(EbookPlace(null, 0.1), EbookPlace(null, 0.11)))
    }

    // Contents

    /** Shisho's chapters, nested under their parents, are the table of contents for an EPUB, so chapter edits show up in the reader. */
    @Test
    fun theContentsAreShishosChapters() = runTest {
        val store = novel()
        val file = assertNotNull(store.read { readingFile(it, 8) })
        assertEquals("epub", file.fileType)
        assertEquals("The Harness Novel", file.book.title)
        assertEquals("en", file.language)
        assertEquals(
            listOf(
                ReaderChapter("Part One", "part1.xhtml", 0),
                ReaderChapter("Chapter One", "chapter1.xhtml", 1),
                ReaderChapter("Chapter Two", "chapter2.xhtml#start", 1),
                ReaderChapter("Notes", null, 0),
            ),
            file.chapters,
        )
        assertTrue(file.usesShishoChapters)
        assertFalse(file.isPageBased)
        assertFalse(file.rightToLeft)
    }

    /** An audiobook isn't read. */
    @Test
    fun onlyEbooksAreRead() = runTest {
        assertNull(novel().read { readingFile(it, 9) })
    }

    /** The Book page's Read card: the ebook read most recently, and how far through it the reader is. */
    @Test
    fun theBookPageShowsHowFarThroughTheEbook() = runTest {
        val store = novel()
        var progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(8, progress.fileId)
        assertEquals(0.0, progress.percentage)
        assertEquals(80321, progress.wordCount)
        assertEquals(4096, progress.sizeBytes)
        assertEquals("Novel", progress.fileName)
        assertEquals(1, progress.ebookCount)
        assertEquals("epub", progress.fileType)
        assertFalse(progress.underway)
        store.turn("epubcfi(/6/6!/4/2)", 0.35)
        progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(0.35, progress.percentage)
        assertEquals(8, store.read { ebookFileId(it, 1) })
    }

    /**
     * A reader that opens only some File Types, as Android's opens no PDF
     * yet, shows the card for the ebook it opens, though a PDF was read
     * more recently elsewhere.
     */
    @Test
    fun theBookPageCardsOnlyAnEbookTheReaderOpens() = runTest {
        val store = CatalogFixture.store().apply {
            startOverIfNeeded()
            apply(
                CatalogFixture.page(
                    """
                    {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Books","cover_aspect_ratio":"book"}},
                     {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Both","sort_title":"Both",
                      "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],"files":[
                       {"id":8,"file_type":"epub","file_role":"main","size_bytes":4096,"display_name":"Novel","chapters":[]},
                       {"id":10,"file_type":"pdf","file_role":"main","size_bytes":4096,"display_name":"Scan","page_count":3,"chapters":[]}]}}],
                     "cursor":2}
                    """,
                ),
            )
        }
        store.serverPosition(null, 0.5, "2026-05-01T10:00:00Z", device = null, file = 10, page = 1)
        assertEquals(10, store.read { readProgress(it, 1, "me") }?.fileId)
        val epub = assertNotNull(store.read { readProgress(it, 1, "me", ReaderTypes.reflowable) })
        assertEquals(8, epub.fileId)
        assertEquals(1, epub.ebookCount)
    }

    /**
     * The chapter and pages left the reader last showed come with the place,
     * while it's still the place the card shows; they're dropped once the
     * card shows another, as one another device moved to.
     */
    @Test
    fun theBookPageShowsTheChapterAndPagesLeftAtThePlace() = runTest {
        val store = novel()
        store.turn("epubcfi(/6/6!/4/2)", 0.35)
        store.noteReaderPlace(8, chapter = "Chapter Two", pagesLeft = 120, percentage = 0.35)
        var progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals("Chapter Two", progress.chapter)
        assertEquals(120, progress.pagesLeft)

        store.noteReaderPlace(8, chapter = "Chapter One", pagesLeft = 200, percentage = 0.1)
        progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(0.35, progress.percentage)
        assertNull(progress.chapter)
        assertNull(progress.pagesLeft)
    }

    // Page-based Files

    private suspend fun manual(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                listOf(
                    CatalogFixture.library(1, "Manuals"),
                    CatalogFixture.bookWithFiles(
                        1,
                        """{"id":8,"file_type":"pdf","file_role":"main","size_bytes":4096,"display_name":"Manual","page_count":3,"reading_direction":"rtl",
                            "chapters":[{"id":20,"title":"Chapter One","start_page":1},{"id":21,"title":"Chapter Two","start_page":2}]}""",
                    ),
                ),
                cursor = 2,
            ),
        )
    }

    /** A PDF is read in pages, with its Reading Direction and chapters that start on pages. */
    @Test
    fun aPdfIsReadInPages() = runTest {
        val file = assertNotNull(manual().read { readingFile(it, 8) })
        assertTrue(file.isPageBased)
        assertTrue(file.rightToLeft)
        assertFalse(file.usesShishoChapters)
        assertEquals(listOf(1L, 2L), file.chapters.map { it.startPage })
    }

    /** A turn saves the page, sent as a page, and kept as this device's; another device's newer page is offered. */
    @Test
    fun aTurnSavesThePage() = runTest {
        val store = manual()
        store.serverPosition(null, 0.0, "2026-05-01T10:00:00Z", device = null, page = 0)
        store.recordReading(8, cfi = null, page = 1, percentage = 0.5, atEnd = false, at = now, sessionId = "s", sessionStartedAt = now, session = null)
        val sent = payload(store.journal().single().second)
        assertEquals(1, sent["page"]?.jsonPrimitive?.long)
        assertNull(sent["cfi"])
        assertEquals(EbookStart.Page(1), store.opening().start)

        store.serverPosition(null, 1.0, "2026-05-02T10:00:00Z", device = "tablet", page = 2)
        val choice = store.opening()
        assertEquals(EbookStart.Page(1), choice.start)
        assertEquals(2, choice.offer?.page)

        store.stayHere(8, cfi = null, page = 1, percentage = 0.5, at = now)
        assertEquals(EbookStart.Page(1), store.opening().start)
    }

    /** The Read card counts a Page-based File's pages, exactly, from wherever it was read. */
    @Test
    fun theBookPageCountsPages() = runTest {
        val store = manual()
        var progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(3, progress.pageCount)
        assertEquals(2, progress.pagesLeft)
        assertTrue(progress.fileType in ReaderTypes.pageBased)
        store.serverPosition(null, 0.5, "2026-05-01T10:00:00Z", device = null, page = 1)
        progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(1, progress.pagesLeft)
        assertEquals("Chapter One", progress.chapter)
    }
}
