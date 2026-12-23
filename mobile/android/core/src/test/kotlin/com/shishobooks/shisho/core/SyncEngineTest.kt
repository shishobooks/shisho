package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import mockwebserver3.SocketEffect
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
    private val statsAsked = mutableListOf<String>()
    private var statsAnswer: (RecordedRequest) -> MockResponse = { json("{}", 404) }

    @BeforeTest
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                // The feed's and the journal's requests; Reading Stats, which
                // each sync fetches at its end, are tested apart.
                val path = request.url.encodedPath
                if ("/mobile/stats" in path) {
                    synchronized(statsAsked) { statsAsked += request.target }
                    return statsAnswer(request)
                }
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

    @Test
    fun startsOverWhenTheServerSaysSo() = runTest {
        val store = CatalogFixture.dune()
        answer = { if (it.cursor == "9") page(startOver = true) else page(listOf(CatalogFixture.library(1, "Fiction"), CatalogFixture.book(3, "Emma")), 20) }
        SyncEngine(client, store).run()
        assertEquals(listOf("Emma"), store.titles())
    }

    /**
     * An account that moved up to protocol 2 fetches the catalog again from
     * the start, as Files of several Tracks were left out under protocol 1
     * (ADR 0037). One that stays on its protocol goes on from its cursor.
     */
    @Test
    fun movingUpAProtocolFetchesTheCatalogAgain() = runTest {
        val store = CatalogFixture.dune()
        answer = { page(listOf(CatalogFixture.library(1, "Fiction"), CatalogFixture.book(3, "Emma")), 20) }
        SyncEngine(client, store).run()
        assertTrue("cursor=9" in asked.last(), "protocol 1 goes on from its cursor")

        val moved = client.apply { speak(AppProtocol.TRACKS) }
        SyncEngine(moved, store).run()
        assertTrue("cursor=0" in asked.last(), "protocol 2 starts over")
        assertEquals(listOf("Emma"), store.titles())

        SyncEngine(moved, store).run()
        assertTrue("cursor=20" in asked.last(), "and only once")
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
    private fun acceptingJournal(
        clockOffset: Double = 0.0, feed: (RecordedRequest) -> MockResponse = { page(cursor = 10) },
    ): (RecordedRequest) -> MockResponse = { request ->
        if (request.url.encodedPath.endsWith("/mobile/journal")) {
            val body = request.body?.utf8() ?: ""
            synchronized(journalBodies) { journalBodies += body }
            val ids = Regex("\"id\":\"([0-9a-f-]{36})\"").findAll(body).map { it.groupValues[1] }.toList()
            json("""{"results":[${ids.joinToString(",") { "{\"id\":\"$it\",\"result\":\"accepted\"}" }}],"clock_offset_seconds":$clockOffset}""")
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

    /** The log says how far the device's clock is from the server's, as iOS's does, for places that land out of order. */
    @Test
    fun theJournalsLogLineCarriesTheClockOffset() = runTest {
        val store = CatalogFixture.dune()
        store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null)
        answer = acceptingJournal(clockOffset = -42.7)
        val logged = mutableListOf<String>()
        SyncEngine(client, store, deviceId = "me", log = { synchronized(logged) { logged += it } }).run()
        val line = synchronized(logged) { logged.single { it.startsWith("journal: sent") } }
        assertTrue(line.endsWith("; clock offset -42 s"), line)
    }

    /**
     * A Read-through deleted before the feed brought it: its places go, the
     * feed brings the Read-through they made, and the delete, which waited
     * for its id, goes in the same sync.
     */
    @Test
    fun oneSyncSendsTheDeleteOnceTheFeedBringsItsId() = runTest {
        val store = CatalogFixture.store().apply {
            startOverIfNeeded()
            apply(
                CatalogFixture.page(
                    listOf(
                        """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""",
                        """
                        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book 1","sort_title":"Book 1",
                         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":10,"file_type":"m4b","file_role":"main",
                         "size_bytes":10,"audiobook_duration_seconds":600}]}}
                        """,
                    ),
                    cursor = 3,
                ),
            )
        }
        val now = 1_800_000_000.0
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        store.recordPosition(10, 590.0, 0.98, now + 20, true, sitting)
        store.record(ReadingChange.DeleteReadThrough(store.read(::history).first().id), now + 30)

        val day = day(now)
        var cursor = 10L
        answer = acceptingJournal {
            cursor += 1
            val bodies = synchronized(journalBodies) { journalBodies.toList() }
            when {
                bodies.any { "read_through_delete" in it } -> page(listOf("""{"kind":"read_through","id":11,"deleted":true}"""), cursor)
                bodies.any { "reading_position" in it } -> page(
                    listOf(
                        """{"kind":"read_through","id":11,"read_through":{"id":11,"book_id":1,"begin_day":"$day","end_day":"$day","outcome":"finished","paused":false}}""",
                    ),
                    cursor,
                )
                else -> page(cursor = cursor)
            }
        }
        SyncEngine(client, store).run()
        val batches = journalBodies.map { body -> Regex("\"type\":\"([a-z_]+)\"").findAll(body).map { it.groupValues[1] }.toList() }
        assertEquals(listOf(listOf("reading_position", "reading_position"), listOf("read_through_delete")), batches)
        assertTrue(store.read(::history).isEmpty())
        assertEquals(0, store.read(::pendingCount))
    }

    /** A client of a server that can't be reached: nothing listens at its address. */
    private fun unreachableClient(): ApiClient {
        val gone = MockWebServer().apply { start() }
        val address = gone.url("/").toString().trimEnd('/')
        gone.close()
        return ApiClient(address, "c", testInstallation)
    }

    /**
     * A batch the server never got isn't sent, so a Start made and deleted
     * while the server can't be reached goes with it, as one never sent does.
     */
    @Test
    fun aStartMadeAndDeletedWhileTheServerCantBeReachedNeverReachesIt() = runTest {
        val store = CatalogFixture.dune()
        val now = 1_800_000_000.0
        store.record(ReadingChange.Start(1), now)
        val offline = unreachableClient()
        assertFailsWith<ApiError.Unreachable> { SyncEngine(offline, store).run() }
        // Known unreachable now, so the next sync fails before trying.
        assertFalse(offline.reachability.allowsRequests)
        assertFailsWith<ApiError.Unreachable> { SyncEngine(offline, store).run() }
        store.record(ReadingChange.DeleteReadThrough(store.read(::history).first().id), now + 10)
        assertTrue(store.read(::history).isEmpty())
        assertEquals(0, store.read(::pendingCount), "never sent, so nothing to delete")

        answer = acceptingJournal()
        SyncEngine(client, store).run()
        assertEquals(emptyList(), journalBodies, "the server never hears of it")
    }

    /** A batch whose answer was lost may have reached the server, so deleting its Start waits for the id. */
    @Test
    fun aStartWhoseAnswerWasLostIsDeletedByTheIdTheFeedBrings() = runTest {
        val store = CatalogFixture.dune()
        val now = 1_800_000_000.0
        store.record(ReadingChange.Start(1), now)
        val lost = mutableListOf<String>()
        answer = { request ->
            if (request.url.encodedPath.endsWith("/mobile/journal")) {
                synchronized(lost) { lost += request.body?.utf8() ?: "" }
                MockResponse.Builder().onResponseStart(SocketEffect.ShutdownConnection).build()
            } else {
                page(cursor = 10)
            }
        }
        assertFailsWith<ApiError.Unreachable> { SyncEngine(client, store).run() }
        assertTrue(lost.isNotEmpty() && lost.all { "read_through_start" in it })
        store.record(ReadingChange.DeleteReadThrough(store.read(::history).first().id), now + 10)
        assertTrue(store.read(::history).isEmpty())
        assertEquals(2, store.read(::pendingCount), "the delete waits for the id")
    }

    /**
     * A Read-through underway that listening made, deleted before the feed
     * brought it: the Book opens at the start at once, and still once the
     * delete gets its id and goes and the server resets the Book's places.
     */
    @Test
    fun deletingAListenUnderwayOpensTheBookAtTheStartAtOnceAndOnceSynced() = runTest {
        val store = CatalogFixture.store().apply {
            startOverIfNeeded()
            apply(
                CatalogFixture.page(
                    listOf(
                        """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""",
                        """
                        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book 1","sort_title":"Book 1",
                         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":10,"file_type":"m4b","file_role":"main",
                         "size_bytes":10,"audiobook_duration_seconds":600}]}}
                        """,
                    ),
                    cursor = 3,
                ),
            )
        }
        val now = 1_800_000_000.0
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        suspend fun seconds() = store.read { listenProgress(it, 1, ownDeviceId = "me") }?.seconds
        assertEquals(12.0, seconds())
        store.record(ReadingChange.DeleteReadThrough(store.read(::history).first().id), now + 30)
        assertEquals(0.0, seconds(), "at once, though the delete waits for the id")

        val day = day(now)
        var cursor = 10L
        answer = acceptingJournal {
            cursor += 1
            val bodies = synchronized(journalBodies) { journalBodies.toList() }
            when {
                bodies.any { "read_through_delete" in it } -> page(
                    listOf("""{"kind":"read_through","id":11,"deleted":true}""", """{"kind":"reading_position","id":10,"deleted":true}"""),
                    cursor,
                )
                bodies.any { "reading_position" in it } -> page(
                    listOf(
                        """{"kind":"read_through","id":11,"read_through":{"id":11,"book_id":1,"begin_day":"$day","outcome":"underway","paused":false}}""",
                    ),
                    cursor,
                )
                else -> page(cursor = cursor)
            }
        }
        SyncEngine(client, store).run()
        val batches = journalBodies.map { body -> Regex("\"type\":\"([a-z_]+)\"").findAll(body).map { it.groupValues[1] }.toList() }
        assertEquals(listOf(listOf("reading_position"), listOf("read_through_delete")), batches)
        assertTrue(store.read(::history).isEmpty())
        assertEquals(0.0, seconds(), "the server reset the place")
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

    /** A change made just as the journal is sent is pulled back too, so what follows a sync goes by what the server made of it. */
    @Test
    fun aChangeMadeAsTheJournalIsSentIsPulledToo() = runTest {
        val store = CatalogFixture.dune()
        var made = false
        answer = acceptingJournal()
        SyncEngine(client, store, capabilities = {
            if (!made) {
                made = true
                runBlocking { store.recordPosition(10, 30.0, 0.1, 1_800_000_000.0, atEnd = false, sitting = null) }
            }
            emptyList()
        }).run()
        assertEquals(0, store.read(::pendingCount))
        assertEquals(listOf("changes", "journal", "changes"), asked.map { if ("journal" in it) "journal" else "changes" })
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

    // Reading Stats and the Calendar

    private fun stats(year: String = "null") = json(
        """{"year":$year,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,""" +
            """"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],""" +
            """"kinds":[],"ratings":[],"places":[]}""",
    )

    private val RecordedRequest.year get() = url.queryParameter("year")

    /** Every sync fetches all time and this year, and a year a screen asked for once. */
    @Test
    fun eachSyncFetchesReadingStats() = runTest {
        val store = CatalogFixture.dune()
        statsAnswer = { stats(it.year ?: "null") }
        val sync = SyncEngine(client, store, thisYear = { 2026 })
        sync.want(2024)
        sync.run()
        assertEquals(listOf("/mobile/stats", "/mobile/stats?year=2024", "/mobile/stats?year=2026"), statsAsked.map { "/mobile" + it.substringAfter("/mobile") })
        assertEquals(listOf(null, 2024L, 2026L), store.statsRanges().sortedBy { it ?: 0 })

        // The year asked for is kept now, so it's fetched as a range kept.
        statsAsked.clear()
        SyncEngine(client, store, thisYear = { 2026 }).run()
        assertEquals(3, statsAsked.size)
    }

    /** Stats that fail to come leave the sync standing. */
    @Test
    fun statsThatFailDontFailTheSync() = runTest {
        val store = CatalogFixture.dune()
        statsAnswer = { json("""{"error":{"code":"internal","message":"boom"}}""", 500) }
        SyncEngine(client, store).run()
        assertEquals(emptyList(), store.statsRanges())
    }

    /**
     * Once the journal sent something that can change the calendar, every
     * copy is fetched again; one the server refuses for good goes, and one
     * that can't come now stays, still stale.
     */
    @Test
    fun aSentChangeFetchesTheCalendarsCopiesAgain() = runTest {
        val store = CatalogFixture.dune()
        answer = acceptingJournal()
        statsAnswer = { stats(it.year ?: "null") }
        // Copies saved in the zone Reading Stats are in.
        SyncEngine(client, store).run()
        store.saveCalendar(StatsDayResponse(day = "2026-01-01", timeZone = "UTC"), CalendarCacheKey.Day("2026-01-01"), 1.0)
        store.saveCalendar(StatsCalendarResponse(year = 2026, month = 1), CalendarCacheKey.Month(2026, 1), 1.0)
        store.saveCalendar(StatsHeatmapResponse(), CalendarCacheKey.Heatmap(null), 1.0)
        store.recordPosition(10, 30.0, 0.99, 1_800_000_000.0, atEnd = true, sitting = null)
        statsAnswer = {
            when {
                it.url.encodedPath.endsWith("/day") -> json("""{"error":{"code":"not_found","message":"gone"}}""", 404)
                it.url.encodedPath.endsWith("/calendar") -> json("""{"error":{"code":"internal","message":"boom"}}""", 503)
                it.url.encodedPath.endsWith("/heatmap") -> json("""{"today":"2026-01-02","from":"2025-01-03","to":"2026-01-02","days":[]}""")
                else -> stats(it.year ?: "null")
            }
        }
        SyncEngine(client, store).run()
        val keys = store.read { db -> db.query("SELECT cache_key FROM calendar_cache ORDER BY cache_key") { it.string(0) } }
        assertEquals(listOf("calendar:2026-01", "heatmap:last"), keys)
        assertEquals(listOf(CalendarCacheKey.Month(2026, 1)), store.calendarCopiesToRefresh().filterIsInstance<CalendarCacheKey.Month>())
    }
}
