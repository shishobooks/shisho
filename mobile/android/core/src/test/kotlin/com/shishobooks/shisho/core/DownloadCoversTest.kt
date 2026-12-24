package com.shishobooks.shisho.core

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import mockwebserver3.SocketEffect
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** Keeping the covers of what's downloaded, so they show offline. */
class DownloadCoversTest {
    private val server = MockWebServer()

    /** The covers asked for, as path, version, and size. */
    private val asked = mutableListOf<String>()

    /** How often it was asked which server it is. */
    private val checks = AtomicInteger()

    /** The path whose answer waits for [release], once it has [arrived]. */
    @Volatile private var held: String? = null
    private val arrived = CountDownLatch(1)
    private val release = CountDownLatch(1)

    private var now = 1_000_000L

    @BeforeTest
    fun start() {
        // The server has every cover but File 10's, and never finishes File
        // 11's. File 12's is a page from something in front of it, and File
        // 13's is in a format it can't name.
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.url.encodedPath
                if (path.endsWith("/cover")) {
                    synchronized(asked) { asked += "$path ${request.url.queryParameter("v")} ${request.url.queryParameter("size")}" }
                    if (path == held) {
                        arrived.countDown()
                        release.await(15, TimeUnit.SECONDS)
                    }
                }
                when (path) {
                    "/mobile/server" -> {
                        checks.incrementAndGet()
                        return MockResponse.Builder().body("""{"instance_id":"one"}""").build()
                    }
                    "/mobile/files/11/cover" -> return MockResponse.Builder().onResponseStart(SocketEffect.ShutdownConnection).build()
                    "/mobile/files/12/cover" -> return MockResponse.Builder().addHeader("Content-Type", "text/html").body("<html>Sign in</html>").build()
                }
                if (path == "/mobile/files/13/cover") {
                    return MockResponse.Builder().addHeader("Content-Type", "application/octet-stream").body("cover").build()
                }
                val found = path != "/mobile/files/10/cover"
                return MockResponse.Builder().code(if (found) 200 else 404).addHeader("Content-Type", if (found) "image/jpeg" else "application/json")
                    .body(if (found) "cover" else "{}").build()
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.close()

    private val client by lazy { ApiClient(server.url("/").toString().trimEnd('/'), "c", testInstallation) }
    private val covers by lazy { CoverFiles(client, TempFiles.folder("covers"), renderKey = "1") }

    private fun downloadCovers(store: CatalogStore) = DownloadCovers(client, store, covers, gridSize = 256, now = { now })

    /** A Book with an ebook, whose cover is its own, and an audiobook with none unless it's given. */
    private fun book(id: Int, fileCover: String = "f1", audiobookCover: String = "", audiobook: Int = id * 10 + 1) = CatalogFixture.bookWithFiles(
        id,
        """{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":5,"cover_version":"$fileCover"},
           {"id":$audiobook,"file_type":"m4b","file_role":"main","size_bytes":5,"cover_version":"$audiobookCover"}""",
        coverVersion = "b1",
    )

    private suspend fun store(vararg downloads: Long): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(CatalogFixture.page(listOf(CatalogFixture.library(1, "Fiction"), book(1), book(2), book(3)), cursor = 4))
        queueDownloads(downloads.toList())
    }

    private fun file(id: Long, version: String = "f1") = CoverKey(CoverOwner.File(id), version)

    private fun bookKey(id: Long) = CoverKey(CoverOwner.Book(id), "b1")

    /**
     * The File's own cover, which its Download's row shows, and its Book's,
     * for the grid and the Book's page, are kept with none of them seen.
     * Books with nothing downloaded are left to be seen.
     */
    @Test
    fun keepsADownloadsCoversWithoutThemBeingSeen() = runTest {
        downloadCovers(store(20, 21)).fetchMissing()
        // A Book with two Downloads has its cover fetched once.
        assertEquals(listOf("/mobile/books/2/cover b1 256", "/mobile/files/20/cover f1 512"), asked.sorted())

        server.close()
        assertNotNull(covers.bytes(file(20), 128))
        assertNotNull(covers.bytes(bookKey(2), 1024))
    }

    /** Every sync asks, so covers already here aren't fetched again; one edited since is. */
    @Test
    fun fetchesOnlyWhatIsntHere() = runTest {
        val store = store(20)
        val downloadCovers = downloadCovers(store)
        downloadCovers.fetchMissing()
        downloadCovers.fetchMissing()
        assertEquals(2, asked.size)

        store.apply(CatalogFixture.page(listOf(book(2, fileCover = "f2")), cursor = 5))
        downloadCovers.fetchMissing()
        assertEquals(listOf("/mobile/files/20/cover f2 512"), asked.drop(2))
    }

    /** A cover the server doesn't have doesn't keep the rest from coming. */
    @Test
    fun oneCoverFailingDoesntHoldUpTheRest() = runTest {
        downloadCovers(store(10, 20)).fetchMissing()
        assertFalse(covers.isKept(file(10), 512))
        assertTrue(covers.isKept(bookKey(1), 256))
        assertTrue(covers.isKept(file(20), 512))
    }

    /**
     * With the server gone, the rest wait for the next sync rather than each
     * finding that out, and none counts as the server not having it.
     */
    @Test
    fun losingTheServerStopsIt() = runTest {
        val downloadCovers = downloadCovers(store(20, 30))
        // Every request is dropped, the check of which server it is too.
        val working = server.dispatcher
        val dropped = AtomicInteger()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.url.encodedPath == "/mobile/server") dropped.incrementAndGet()
                return MockResponse.Builder().onResponseStart(SocketEffect.ShutdownConnection).build()
            }
        }
        downloadCovers.fetchMissing()
        val afterOne = dropped.get()
        assertFalse(client.reachability.allowsRequests)

        // Last heard not to answer, it's asked first, so a cover that was
        // never asked for doesn't count as failing.
        server.dispatcher = working
        downloadCovers.fetchMissing()
        assertTrue(covers.isKept(file(20), 512))
        assertTrue(covers.isKept(file(30), 512))
        assertTrue(afterOne in 1..2, "the server is asked once whether it's there, not for every cover: $afterOne")
    }

    /**
     * A cover that times out marks the server unreachable, and asking it
     * brings the app back online, which syncs, which asks for covers again:
     * one that keeps timing out waits longer each time, or that would never
     * end.
     */
    @Test
    fun aCoverThatKeepsFailingWaitsBeforeItsAskedForAgain() = runTest {
        val store = store()
        store.apply(CatalogFixture.page(listOf(book(1, audiobookCover = "a1")), cursor = 5))
        store.queueDownloads(listOf(20, 11))
        val downloadCovers = downloadCovers(store)
        // OkHttp may try a dropped connection again by itself, so what
        // counts is whether it was asked for at all since.
        fun askedSince(before: Int) = synchronized(asked) { asked.drop(before).any { it.startsWith("/mobile/files/11/cover ") } }
        suspend fun asksAgain(): Boolean {
            val before = asked.size
            downloadCovers.fetchMissing()
            return askedSince(before)
        }
        assertTrue(asksAgain())
        assertTrue(covers.isKept(file(20), 512), "it doesn't keep the rest from coming")
        assertFalse(asksAgain())

        now += 61_000
        assertTrue(asksAgain())
        now += 61_000
        assertFalse(asksAgain(), "longer each time")

        store.apply(CatalogFixture.page(listOf(book(1, audiobookCover = "a2")), cursor = 6))
        assertTrue(asksAgain(), "another cover is asked for at once")
    }

    /**
     * What's downloaded while many covers are being fetched, as after the
     * update that began keeping them, comes before the rest of those.
     */
    @Test
    fun aDownloadQueuedDuringARunComesNext() = runTest {
        val store = store(20, 30)
        val downloadCovers = downloadCovers(store)
        held = "/mobile/files/30/cover"
        coroutineScope {
            launch(Dispatchers.Default) { downloadCovers.fetchMissing() }
            withContext(Dispatchers.IO) { assertTrue(arrived.await(15, TimeUnit.SECONDS)) }
            store.apply(CatalogFixture.page(listOf(book(4)), cursor = 5))
            store.queueDownloads(listOf(40))
            // Runs until it waits for the held cover.
            val asking = launch(Dispatchers.Unconfined) { downloadCovers.fetchMissing() }
            release.countDown()
            asking.join()
            assertTrue(covers.isKept(file(40), 512), "asking waits for what it asked for")
        }
        assertEquals(
            listOf(
                "/mobile/files/30/cover", "/mobile/files/40/cover", "/mobile/books/4/cover",
                "/mobile/books/3/cover", "/mobile/files/20/cover", "/mobile/books/2/cover",
            ),
            asked.map { it.substringBefore(' ') },
        )
    }

    /** Something in front of the server answering with a page of its own isn't kept as a cover; one in a format the server can't name is. */
    @Test
    fun aPageInPlaceOfACoverIsntKept() = runTest {
        val store = store()
        store.apply(CatalogFixture.page(listOf(book(1, audiobookCover = "a1", audiobook = 12), book(2, audiobookCover = "a1", audiobook = 13)), cursor = 5))
        store.queueDownloads(listOf(12, 13))
        downloadCovers(store).fetchMissing()
        assertFalse(covers.isKept(file(12, "a1"), 512))
        assertTrue(covers.isKept(file(13, "a1"), 512))
    }

    /** Several asking at once, as each Download queued and the sync do, fetch each cover once. */
    @Test
    fun askingAtOnceFetchesOnce() = runTest {
        val downloadCovers = downloadCovers(store(20))
        coroutineScope { repeat(4) { launch(Dispatchers.Default) { downloadCovers.fetchMissing() } } }
        assertEquals(2, asked.size)
    }
}
