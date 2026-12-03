package com.shishobooks.shisho.core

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
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SyncEngineTest {
    private val server = MockWebServer()
    private val asked = mutableListOf<String>()
    private var answer: (RecordedRequest) -> MockResponse = { page() }

    @BeforeTest
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                synchronized(asked) { asked += request.target }
                return answer(request)
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.close()

    private val client get() = ApiClient(server.url("/").toString().trimEnd('/'), "c", testInstallation)

    private fun json(body: String, status: Int = 200) = MockResponse.Builder().code(status).body(body).build()

    private fun page(
        entries: List<String> = emptyList(), cursor: Long = 0, hasMore: Boolean = false, startOver: Boolean = false,
        remaining: Int? = null, access: String? = null,
    ) = json(
        """{"entries":[${entries.joinToString(",")}],"cursor":$cursor,"has_more":$hasMore,"start_over":$startOver,"expired_through":0""" +
            (remaining?.let { ",\"remaining\":$it" } ?: "") + (access?.let { ",\"access\":$it" } ?: "") + "}",
    )

    private val RecordedRequest.cursor get() = url.queryParameter("cursor")
    private val RecordedRequest.scope get() = url.queryParameter("library_id")?.let { "library $it" } ?: url.queryParameter("list_id")?.let { "list $it" }

    private suspend fun CatalogStore.titles() = read { db -> books(db, null).map { it.title }.sorted() }

    @Test
    fun pullsEveryPageAfterTheCursor() = runTest {
        val store = CatalogFixture.store()
        answer = {
            if (it.cursor == "0") page(listOf(CatalogFixture.library(1, "Fiction"), CatalogFixture.book(1, "Dune")), 5, hasMore = true, remaining = 1)
            else page(listOf(CatalogFixture.book(2, "Emma")), 9)
        }
        val progress = mutableListOf<FeedProgress?>()
        SyncEngine(client, store, onProgress = { progress += it }).run()
        assertEquals(listOf("Dune", "Emma"), store.titles())
        assertEquals(9, store.syncState().cursor)
        assertEquals(listOf(FeedProgress(2, 3), null), progress)

        // The next sync goes on from there.
        SyncEngine(client, store).run()
        assertTrue("cursor=9" in asked.last())
    }

    /** The device keeps no CBZ's pages, so a server that can leaves them out. */
    @Test
    fun leavesPagesOutWhenTheServerCan() = runTest {
        SyncEngine(client, CatalogFixture.store()).run()
        SyncEngine(client, CatalogFixture.store(), capabilities = { listOf("page_lists") }).run()
        assertFalse("without_pages" in asked[0])
        assertTrue("without_pages=true" in asked[1])
    }

    @Test
    fun startsOverWhenTheServerSaysSo() = runTest {
        val store = CatalogFixture.dune()
        answer = { if (it.cursor == "9") page(startOver = true) else page(listOf(CatalogFixture.library(1, "Fiction"), CatalogFixture.book(3, "Emma")), 20) }
        SyncEngine(client, store).run()
        assertEquals(listOf("Emma"), store.titles())
    }

    @Test
    fun aServerThatKeepsStartingOverIsAnError() = runTest {
        answer = { page(startOver = true) }
        assertFailsWith<ApiError.KeepsStartingOver> { SyncEngine(client, CatalogFixture.store()).run() }
        assertEquals(3, asked.size)
    }

    /** A Library gained is fetched whole, since its records are behind the cursor. */
    @Test
    fun fetchesALibraryGained() = runTest {
        val store = CatalogFixture.dune()
        val access = """{"library_ids":[1,2],"list_ids":[],"behind_library_ids":[2]}"""
        answer = {
            when {
                it.scope == null -> page(cursor = 10, access = access)
                it.cursor == "0" -> page(listOf(CatalogFixture.library(2, "Comics"), CatalogFixture.book(7, "Saga", library = 2)), 4, hasMore = true, access = access)
                else -> page(listOf(CatalogFixture.book(8, "Saga 2", library = 2)), 6, access = access)
            }
        }
        SyncEngine(client, store).run()
        assertEquals(listOf("Dune", "Dune Messiah", "Saga", "Saga 2"), store.titles())
        assertEquals(PendingAccess(emptyList(), emptyList()), store.pendingAccess())
    }

    /** One lost again while it was fetched doesn't fail the sync. */
    @Test
    fun aLibraryLostAgainIsLeftForTheNextPage() = runTest {
        val store = CatalogFixture.dune()
        answer = {
            if (it.scope == null) page(cursor = 10, access = """{"library_ids":[1,2],"list_ids":[],"behind_library_ids":[2]}""")
            else json("""{"error":{"code":"not_found","message":"Library not found","status_code":404}}""", 404)
        }
        SyncEngine(client, store).run()
        assertEquals(listOf("Dune", "Dune Messiah"), store.titles())
    }

    @Test
    fun losingALibraryDropsItsBooks() = runTest {
        val store = CatalogFixture.dune()
        answer = { page(cursor = 10, access = """{"library_ids":[],"list_ids":[],"behind_library_ids":[]}""") }
        SyncEngine(client, store).run()
        assertEquals(emptyList(), store.titles())
    }

    // The journal (ADR 0024)

    private val journalBodies = mutableListOf<String>()

    /** Answers the journal by taking in every event, and the feed with nothing new. */
    private fun acceptingJournal(feed: (RecordedRequest) -> MockResponse = { page(cursor = 10) }): (RecordedRequest) -> MockResponse = { request ->
        if (request.url.encodedPath.endsWith("/mobile/journal")) {
            val body = request.body?.utf8() ?: ""
            synchronized(journalBodies) { journalBodies += body }
            val ids = Regex("\"id\":\"([0-9a-f-]{36})\"").findAll(body).map { it.groupValues[1] }.toList()
            json("""{"results":[${ids.joinToString(",") { "{\"id\":\"$it\",\"result\":\"accepted\"}" }}],"clock_offset_seconds":0}""")
        } else {
            feed(request)
        }
    }

    /**
     * The feed comes first, so another device's place is seen before this
     * device's moves replace it; then the journal; then the feed again for
     * what the journal changed.
     */
    @Test
    fun sendsTheJournalBetweenTwoPulls() = runTest {
        val store = CatalogFixture.dune()
        store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null)
        answer = acceptingJournal()
        SyncEngine(client, store, deviceId = "me").run()

        assertEquals(listOf("changes", "journal", "changes"), asked.map { if ("journal" in it) "journal" else "changes" })
        assertEquals(0, store.read(::pendingCount))
        val body = journalBodies.single()
        assertTrue("\"type\":\"reading_position\"" in body)
        assertTrue("\"clock\":" in body)
        assertTrue("\"seconds\":30.0" in body)
    }

    @Test
    fun nothingToSendSkipsTheJournal() = runTest {
        answer = acceptingJournal()
        SyncEngine(client, CatalogFixture.dune()).run()
        assertEquals(1, asked.size)
    }

    /** A feed that fails doesn't keep the journal from being sent, and still fails the sync. */
    @Test
    fun aFailedFeedStillSendsTheJournal() = runTest {
        val store = CatalogFixture.dune()
        store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null)
        answer = acceptingJournal { json("""{"error":{"code":"internal","message":"boom"}}""", 500) }
        assertFailsWith<ApiError.Server> { SyncEngine(client, store).run() }
        assertEquals(0, store.read(::pendingCount))
    }

    /** An answer without a result for every event, from something other than Shisho, keeps the batch. */
    @Test
    fun aJournalAnswerWithoutResultsKeepsTheBatch() = runTest {
        val store = CatalogFixture.dune()
        store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null)
        answer = { if (it.url.encodedPath.endsWith("/mobile/journal")) json("""{"items":[]}""") else page(cursor = 10) }
        assertFailsWith<ApiError.ServerPredatesApp> { SyncEngine(client, store).run() }
        assertEquals(1, store.read(::pendingCount))
        assertFailsWith<ApiError.ServerPredatesApp> { ApiClient.journalResponse("""{"results":[{"id":"a","result":"accepted"}]}""".toByteArray(), sent = 2) }
        ApiClient.journalResponse("""{"results":[{"id":"a","result":"accepted"}]}""".toByteArray(), sent = 1)
    }

    /** Signing out sends what's waiting first. */
    @Test
    fun sendsTheJournalAlone() = runTest {
        val store = CatalogFixture.dune()
        store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null)
        answer = acceptingJournal()
        SyncEngine(client, store).sendJournalCheckingFirst()
        assertEquals(1, asked.size)
        assertEquals(0, store.read(::pendingCount))
    }
}
