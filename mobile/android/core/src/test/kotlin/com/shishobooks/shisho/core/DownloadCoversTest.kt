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
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** Keeping the covers of what's downloaded, so they show offline. */
class DownloadCoversTest {
    private val server = MockWebServer()

    /** The covers asked for, as path, version, and size. */
    private val asked = mutableListOf<String>()

    @BeforeTest
    fun start() {
        // The server has every cover but File 10's.
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.url.encodedPath
                if (path.endsWith("/cover")) {
                    synchronized(asked) { asked += "$path ${request.url.queryParameter("v")} ${request.url.queryParameter("size")}" }
                }
                val found = path != "/mobile/files/10/cover"
                return MockResponse.Builder().code(if (found) 200 else 404).body(if (found) "cover" else "{}").build()
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.close()

    private val client by lazy { ApiClient(server.url("/").toString().trimEnd('/'), "c", testInstallation) }
    private val covers by lazy { CoverFiles(client, TempFiles.folder("covers"), renderKey = "1") }

    private fun downloadCovers(store: CatalogStore) = DownloadCovers(client, store, covers, gridSize = 256)

    /** A Book with an ebook, whose cover is its own, and an audiobook with none. */
    private fun book(id: Int, fileCover: String = "f1") = """
        {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
         "created_at":"2026-01-01T00:00:00Z","authors":[],"series":[],"genres":[],"tags":[],
         "files":[{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":5,"cover_version":"$fileCover"},
                  {"id":${id * 10 + 1},"file_type":"m4b","file_role":"main","size_bytes":5,"cover_version":""}],"cover_version":"b1"}}
    """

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

    /** With the server gone, the rest wait for the next sync rather than each finding that out. */
    @Test
    fun losingTheServerStopsIt() = runTest {
        val store = store(10, 20, 30)
        server.close()
        downloadCovers(store).fetchMissing()
        assertFalse(client.reachability.allowsRequests)
        assertFalse(covers.isKept(file(20), 512))
    }

    /** Several asking at once, as each Download queued and the sync do, fetch each cover once. */
    @Test
    fun askingAtOnceFetchesOnce() = runTest {
        val downloadCovers = downloadCovers(store(20))
        coroutineScope { repeat(4) { launch(Dispatchers.Default) { downloadCovers.fetchMissing() } } }
        assertEquals(2, asked.size)
    }
}
