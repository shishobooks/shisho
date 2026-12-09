package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long

/**
 * Reading a comic in one account's database (#927): its pages come in the
 * server's order, the Book page counts them, and the Page flow the user
 * chose for a Book is kept with their record of it.
 */
class CatalogPageReadingTest {
    private val now = 1_800_000_000.0

    // The pages aren't in name order: the server's order is the one kept.
    private suspend fun manga(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                listOf(
                    CatalogFixture.library(1, "Comics"),
                    CatalogFixture.bookWithFiles(
                        1,
                        """{"id":8,"file_type":"cbz","file_role":"main","size_bytes":4096,"display_name":"Manga","reading_direction":"rtl",
                            "pages":["cover.jpg","page10.jpg","page2.jpg"],
                            "chapters":[{"id":20,"title":"Chapter One","start_page":1},{"id":21,"title":"Chapter Two","start_page":2}]},
                           {"id":9,"file_type":"pdf","file_role":"main","size_bytes":10,"display_name":"Manual","pages":[],"chapters":[]}""",
                    ),
                ),
                cursor = 2,
            ),
        )
    }

    /** A CBZ is read with its pages as the server listed them, its Reading Direction, and chapters that start on pages. */
    @Test
    fun aComicIsReadInTheServersPageOrder() = runTest {
        val store = manga()
        val file = assertNotNull(store.read { readingFile(it, 8) })
        assertTrue(file.isPageBased)
        assertEquals(listOf("cover.jpg", "page10.jpg", "page2.jpg"), file.pages)
        assertTrue(file.rightToLeft)
        assertEquals(listOf(1L, 2L), file.chapters.map { it.startPage })
        val pdf = assertNotNull(store.read { readingFile(it, 9) })
        assertTrue(pdf.isPageBased)
        assertEquals(emptyList(), pdf.pages)
        assertFalse(pdf.rightToLeft)
    }

    /** A CBZ's own page list is the count the Book page gives, before it's read and as it's read. */
    @Test
    fun theBookPageCountsAComicsListedPages() = runTest {
        val store = manga()
        var progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(2, progress.ebookCount)
        assertEquals(3, progress.pageCount)
        assertEquals(2, progress.pagesLeft)
        store.recordReading(8, cfi = null, page = 1, percentage = 0.5, atEnd = false, at = now, sessionId = "s", sessionStartedAt = now, session = null)
        progress = assertNotNull(store.read { readProgress(it, 1, "me") })
        assertEquals(1, progress.pagesLeft)
        assertEquals("Chapter One", progress.chapter)
    }

    /** A list fetched apart from the feed is the File's pages while it's for the copy the catalog has. */
    @Test
    fun aFetchedListIsForTheCopyItWasFetchedFor() = runTest {
        val store = manga()
        store.savePageList(8, sizeBytes = 4096, pages = listOf("a.jpg", "b.jpg"))
        assertEquals(listOf("a.jpg", "b.jpg"), store.read { readingFile(it, 8) }?.pages)
        store.savePageList(8, sizeBytes = 1, pages = listOf("old.jpg"))
        assertEquals(listOf("cover.jpg", "page10.jpg", "page2.jpg"), store.read { readingFile(it, 8) }?.pages)
    }

    // Page flow

    private suspend fun CatalogStore.flow() = read { pageFlow(it, 1) }

    private suspend fun CatalogStore.userBook(flow: String, cursor: Long) =
        apply(CatalogFixture.page("""{"entries":[{"kind":"user_book","id":1,"user_book":{"book_id":1,"page_flow":"$flow"}}],"cursor":$cursor}"""))

    private suspend fun CatalogStore.journalTypes() = read { db -> db.query("SELECT type FROM journal ORDER BY seq") { it.string("type") } }

    /** The flow the user chose for a Book comes with their record of it, from the web or another device. */
    @Test
    fun theBooksFlowComesFromTheFeed() = runTest {
        val store = manga()
        assertNull(store.flow())
        store.userBook("scrolled", 5)
        assertEquals(PageFlow.Scrolled, store.flow())
    }

    /**
     * A flow chosen here shows at once and is queued for the server, one per
     * Book. The feed doesn't undo it while it waits, nor once the server took
     * it in but before the feed brings the Book's record back: then the
     * feed's is the Book's, as the server kept it.
     */
    @Test
    fun aFlowChosenHereShowsUntilTheFeedBringsItBack() = runTest {
        val store = manga()
        store.choosePageFlow(PageFlow.Paginated, 1, now)
        store.choosePageFlow(PageFlow.Scrolled, 1, now)
        assertEquals(listOf("page_flow"), store.journalTypes())
        val payload = store.read { db -> db.first("SELECT payload FROM journal") { it.string(0) } }
        val sent = ShishoJson.parseToJsonElement(assertNotNull(payload)).jsonObject
        assertEquals(1, sent["book_id"]?.jsonPrimitive?.long)
        assertEquals("scrolled", sent["page_flow"]?.jsonPrimitive?.content)

        store.userBook("paginated", 6)
        assertEquals(PageFlow.Scrolled, store.flow())

        val rows = store.pendingJournal("", 10)
        store.applyJournalResults(listOf(JournalResult(id = rows[0].eventId, result = JournalResultKind.Accepted)), rows, "")
        assertEquals(PageFlow.Scrolled, store.flow())
        store.userBook("scrolled", 7)
        assertEquals(PageFlow.Scrolled, store.flow())
        // Chosen on the web since: the feed's is the Book's again.
        store.userBook("paginated", 8)
        assertEquals(PageFlow.Paginated, store.flow())
    }

    /** A flow the server refused stops showing, and the Book's own shows again. */
    @Test
    fun aRefusedFlowGoes() = runTest {
        val store = manga()
        store.userBook("paginated", 5)
        store.choosePageFlow(PageFlow.Scrolled, 1, now)
        assertEquals(PageFlow.Scrolled, store.flow())
        val rows = store.pendingJournal("", 10)
        store.applyJournalResults(listOf(JournalResult(id = rows[0].eventId, result = JournalResultKind.Refused, reason = "no")), rows, "")
        assertEquals(PageFlow.Paginated, store.flow())
    }

    @Test
    fun flowsReadFromTheirNames() {
        assertEquals(PageFlow.Paginated, PageFlow.of("paginated"))
        assertEquals(PageFlow.Scrolled, PageFlow.of("scrolled"))
        assertNull(PageFlow.of("sideways"))
        assertNull(PageFlow.of(null))
    }
}
