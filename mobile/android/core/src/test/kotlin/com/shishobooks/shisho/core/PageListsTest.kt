package com.shishobooks.shisho.core

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

/**
 * Fetching the pages of downloaded CBZs from a server that lists them apart
 * from the feed (`page_lists`), so the reader opens a downloaded copy
 * offline and a sync never has the server open every archive in a library.
 */
class PageListsTest {
    private val server = MockWebServer()
    private val asked = mutableListOf<String>()

    @BeforeTest
    fun start() {
        // File 10 can't be read, File 20 lists two pages, and anything else
        // is an empty page of the feed.
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                synchronized(asked) { asked += request.target }
                return when (request.url.encodedPath) {
                    "/mobile/files/10/pages" -> json("""{"error":{"code":"internal_error","message":"unreadable"}}""", 500)
                    "/mobile/files/20/pages" -> json("""{"pages":["1.jpg","2.jpg"]}""")
                    "/mobile/files/30/pages" -> json("<html>not Shisho</html>")
                    else -> json("""{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}""")
                }
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.close()

    private val client get() = ApiClient(server.url("/").toString().trimEnd('/'), "c", testInstallation)

    private fun json(body: String, status: Int = 200) = MockResponse.Builder().code(status).body(body).build()

    private fun comic(id: Int) = CatalogFixture.bookWithFiles(
        id, """{"id":${id * 10},"file_type":"cbz","file_role":"main","size_bytes":5,"page_count":2,"pages":[]}""",
    )

    private suspend fun comics(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(CatalogFixture.page(listOf(CatalogFixture.library(1, "Comics"), comic(1), comic(2)), cursor = 3))
        queueDownloads(listOf(10, 20))
    }

    private suspend fun CatalogStore.needing() = read(::filesNeedingPageLists).map { it.fileId }

    /** A File the server can't read is tried again later, and doesn't keep the Files after it from getting their lists. */
    @Test
    fun oneFileFailingDoesntHoldUpTheRest() = runTest {
        val store = comics()
        PageLists(client, store, { listOf(PageLists.CAPABILITY) }).fetchMissing()
        assertEquals(listOf("/mobile/files/10/pages", "/mobile/files/20/pages"), asked)
        assertEquals(listOf(10L), store.needing())
        assertEquals(listOf("1.jpg", "2.jpg"), store.read { readingFile(it, 20) }?.pages)
    }

    /** Several asking at once, as each Download queued and the sync do, fetch each list once rather than all at the same time. */
    @Test
    fun askingAtOnceFetchesOnce() = runTest {
        val store = comics()
        val lists = PageLists(client, store, { listOf(PageLists.CAPABILITY) })
        coroutineScope { repeat(4) { launch(Dispatchers.Default) { lists.fetchMissing() } } }
        assertEquals(1, asked.count { it == "/mobile/files/20/pages" })
        assertEquals(listOf(10L), store.needing())
    }

    /** Opening a File fetches its own list, and no other. */
    @Test
    fun opening() = runTest {
        val store = comics()
        PageLists(client, store, { listOf(PageLists.CAPABILITY) }).ensure(20)
        assertEquals(listOf("/mobile/files/20/pages"), asked)
        assertEquals(listOf(10L), store.needing())
    }

    /** A server without it is never asked, as one from before it would answer with something else. */
    @Test
    fun aServerWithoutPageListsIsntAsked() = runTest {
        val store = comics()
        val lists = PageLists(client, store, { emptyList() })
        lists.fetchMissing()
        lists.ensure(20)
        assertEquals(emptyList(), asked)
    }

    /** A File replaced on the server needs its list again, for the new copy. */
    @Test
    fun aReplacedFileNeedsItsListAgain() = runTest {
        val store = comics()
        store.savePageList(20, sizeBytes = 5, pages = listOf("1.jpg"))
        assertEquals(listOf(10L), store.needing())
        store.apply(
            CatalogFixture.page(
                listOf(CatalogFixture.bookWithFiles(2, """{"id":20,"file_type":"cbz","file_role":"main","size_bytes":6,"pages":[]}""")), cursor = 4,
            ),
        )
        assertEquals(listOf(10L, 20L), store.needing())
    }

    /** An answer that isn't a page list, from something other than Shisho, fails rather than reading as a comic with no pages. */
    @Test
    fun aListMustBeShishos() = runTest {
        assertFailsWith<ApiError> { client.pageList(30) }
        assertEquals(listOf("1.jpg", "2.jpg"), client.pageList(20))
    }

    /** The feed is asked to leave pages out only of a server listing `page_lists`: an older one refuses a request field it doesn't know. */
    @Test
    fun theFeedLeavesPagesOutOnlyWhereTheServerOffersIt() = runTest {
        for (listed in listOf(emptyList(), listOf(PageLists.CAPABILITY))) {
            synchronized(asked) { asked.clear() }
            val store = comics()
            SyncEngine(client, store, { listed }, pageLists = PageLists(client, store, { listed })).run()
            val feed = asked.first { it.startsWith("/mobile/changes") }
            assertEquals(listed.isNotEmpty(), "without_pages=true" in feed, message = "$listed")
            // The sync fetches the lists the feed left out.
            assertEquals(listed.isNotEmpty(), asked.any { it == "/mobile/files/20/pages" }, message = "$listed")
        }
    }

    /**
     * Once the feed left pages out, a server that stops offering that, as one
     * rolled back to an older release, would never send the pages of the
     * Books it already sent, so the copy downloads again from the start.
     */
    @Test
    fun aServerThatStopsLeavingPagesOutStartsOver() = runTest {
        val store = comics()
        store.feedPagesLeftOut(true)
        assertEquals(3, store.syncState().cursor)
        store.feedPagesLeftOut(true)
        assertEquals(3, store.syncState().cursor)
        store.feedPagesLeftOut(false)
        val state = store.syncState()
        assertEquals(0, state.cursor)
        assertTrue(state.startingOver)
        // Asking for them again doesn't start over a second time.
        store.feedPagesLeftOut(false)
        assertEquals(0, store.syncState().cursor)
    }
}
