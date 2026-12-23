package com.shishobooks.shisho.core

import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import java.io.File
import java.util.concurrent.TimeUnit
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import mockwebserver3.SocketEffect

/**
 * Downloads' rows in the account's database (ADR 0022): what can be queued,
 * what a finished transfer records, and which go when their File leaves the
 * catalog.
 */
class DownloadStoreTest {
    private val library = """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"""

    private fun book(id: Int, files: List<Triple<Int, String, String>>, series: Boolean = true, sizes: Map<Int, Int> = emptyMap()): String {
        val fileJson = files.joinToString(",") { (fileId, type, role) ->
            """{"id":$fileId,"file_type":"$type","file_role":"$role","size_bytes":${sizes[fileId] ?: (fileId * 100)},"display_name":"File $fileId"}"""
        }
        val seriesJson = if (series) """[{"series_id":1,"name":"Saga","sort_name":"Saga","number":$id}]""" else "[]"
        return """{"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
            "created_at":"2026-01-01T00:00:00Z","authors":[],"genres":[],"tags":[],"series":$seriesJson,"files":[$fileJson],"cover_version":"$id-1"}}"""
    }

    private val book1 = listOf(Triple(10, "m4b", "main"), Triple(11, "epub", "main"), Triple(12, "pdf", "supplement"))

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                listOf(library, book(1, book1), book(2, listOf(Triple(20, "epub", "main"), Triple(21, "cbr", "main"))),
                    book(3, listOf(Triple(30, "epub", "main")), series = false)),
                3,
            ),
        )
    }

    private suspend fun CatalogStore.row(fileId: Long) = read { download(it, fileId) }

    @Test
    fun queuesOnlyFilesItCanDownloadOnce() = runTest {
        val store = store()
        // A File Type this version doesn't know, and one not in the catalog, aren't queued.
        assertEquals(listOf(10L), store.queueDownloads(listOf(10, 21, 99)))
        assertEquals(listOf(11L), store.queueDownloads(listOf(10, 11)), "one already queued isn't queued again")
        assertEquals(listOf(10L, 11L), store.read(::downloads).map { it.fileId })
        assertEquals(DownloadState.Queued, store.row(10)?.state)
        assertEquals(1000L, store.row(10)?.sizeBytes, "the catalog's size, until it's downloaded")

        assertTrue(store.markDownloaded(10, 987))
        assertEquals(DownloadState.Done, store.row(10)?.state)
        assertEquals(987L, store.row(10)?.sizeBytes)
        assertEquals(emptyList(), store.queueDownloads(listOf(10)), "a finished Download isn't downloaded again")

        store.markDownloadFailed(11, "gone")
        assertEquals("gone", store.row(11)?.error)
        assertEquals(listOf(11L), store.queueDownloads(listOf(11)), "a failed one is tried again")
        assertEquals(DownloadState.Queued, store.row(11)?.state)
        assertNull(store.row(11)?.error)
    }

    @Test
    fun aFinishedTransferForARemovedDownloadIsntKept() = runTest {
        val store = store()
        store.queueDownloads(listOf(10))
        store.deleteDownloads(listOf(10))
        var kept = false
        assertFalse(store.markDownloaded(10, 5) { kept = true })
        assertFalse(kept)
        assertEquals(emptyList(), store.read(::downloads))
    }

    /**
     * The Library's Downloaded only filter keeps the Books with a File on
     * the device, an old copy being replaced included, but not one only on
     * its way.
     */
    @Test
    fun theDownloadedFilterKeepsBooksWithAFileOnTheDevice() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 20, 30))
        store.markDownloaded(20, 5)
        store.markDownloaded(30, 5)
        store.apply(CatalogFixture.page(listOf(book(3, listOf(Triple(30, "epub", "main")), series = false, sizes = mapOf(30 to 9000))), 5))
        assertEquals(listOf(30L), store.requeueReplaced())
        val filtered = store.read { books(it, null, LibraryFilter(downloaded = true)) }.map { it.id }.sorted()
        assertEquals(listOf(2L, 3L), filtered)
        assertEquals(listOf(1L, 2L, 3L), store.read { books(it, null) }.map { it.id }.sorted())
    }

    /** A Book's update leaves its Downloads alone; a File gone from it, or the Book gone, orphans them. */
    @Test
    fun downloadsWhoseFileLeftTheCatalogAreOrphaned() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11, 20, 30))
        store.apply(CatalogFixture.page(listOf(book(1, listOf(Triple(10, "m4b", "main"), Triple(12, "pdf", "supplement")))), 5))
        assertEquals(listOf(11L), store.read(::orphanedDownloads))
        store.apply(CatalogFixture.page(listOf("""{"kind":"book","id":2,"deleted":true,"library_id":1}"""), 6))
        assertEquals(listOf(11L, 20L), store.read(::orphanedDownloads).sorted())
    }

    /** Stopping takes only Downloads still on their way, so one that arrived as Stop was confirmed stays. */
    @Test
    fun stoppingLeavesOneThatArrived() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11, 30))
        store.markDownloaded(30, 5)
        assertEquals(listOf(10L), store.deleteQueuedDownloads(listOf(10, 30, 99)))
        assertEquals(null, store.row(10))
        assertEquals(DownloadState.Done, store.row(30)?.state)
        assertEquals(DownloadState.Queued, store.row(11)?.state)
    }

    /**
     * A paused Download stays on its way, with what it has so far, and asking
     * for it again, as the automatic rules do, doesn't start it. Only one on
     * its way pauses.
     */
    @Test
    fun aPausedDownloadStaysPausedUntilResumed() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11, 30))
        store.markDownloaded(30, 5)
        assertEquals(listOf(10L), store.pauseDownloads(listOf(10, 30, 99)), "only one on its way")
        assertEquals(DownloadState.Queued, store.row(10)?.state)
        assertEquals(true, store.row(10)?.paused)
        assertEquals(emptyList(), store.pauseDownloads(listOf(10)), "already paused")
        assertEquals(emptyList(), store.queueDownloads(listOf(10)), "asking again doesn't start it")
        assertEquals(true, store.row(10)?.paused)
        assertEquals(true, store.read { storedDownloads(it) }.first { it.fileId == 10L }.paused)
        assertEquals(true, store.read { bookDownloads(it, 1) }.files.first().paused)
        assertEquals(listOf(11L), store.read(::transferable).map { it.fileId }, "the worker leaves it be")

        assertEquals(listOf(10L), store.resumeDownloads(listOf(10, 11)), "only one paused")
        assertEquals(false, store.row(10)?.paused)
        assertEquals(listOf(10L, 11L), store.read(::transferable).map { it.fileId }, "and starts it again once resumed")
    }

    /** How far a Download not running has got is what its partial copy holds, while the copy it came from is known to carry on from. */
    @Test
    fun howFarAKeptPartialGoes() {
        assertEquals(0.25, DownloadRules.keptFraction(partialBytes = 250, carriesOn = true, sizeBytes = 1000))
        assertNull(DownloadRules.keptFraction(partialBytes = 250, carriesOn = false, sizeBytes = 1000), "it would start over")
        assertNull(DownloadRules.keptFraction(partialBytes = null, carriesOn = true, sizeBytes = 1000), "nothing kept")
        assertNull(DownloadRules.keptFraction(partialBytes = 0, carriesOn = true, sizeBytes = 1000), "nothing arrived yet, as a File of several Tracks paused early")
        assertNull(DownloadRules.keptFraction(partialBytes = 250, carriesOn = true, sizeBytes = 0), "a size the catalog doesn't know")
        assertEquals(1.0, DownloadRules.keptFraction(partialBytes = 1200, carriesOn = true, sizeBytes = 1000))
    }

    /** A pause shows a running transfer's progress, else its partial copy's, and nothing when it would start over. */
    @Test
    fun howFarAPausedDownloadGot() {
        assertEquals(0.6, DownloadRules.pausedFraction(live = 0.6, partialBytes = 250, carriesOn = true, sizeBytes = 1000))
        assertEquals(0.25, DownloadRules.pausedFraction(live = null, partialBytes = 250, carriesOn = true, sizeBytes = 1000))
        assertNull(DownloadRules.pausedFraction(live = 0.6, partialBytes = 600, carriesOn = false, sizeBytes = 1000), "no validator, so it starts over")
    }

    /** A paused Download keeps how far it got, which its ring shows, until it's paused further along or asked for afresh. */
    @Test
    fun aPausedDownloadKeepsHowFarItGot() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11))
        store.pauseDownloads(listOf(10, 11), mapOf(10L to 0.4))
        assertEquals(0.4, store.row(10)?.pausedFraction)
        assertNull(store.row(11)?.pausedFraction, "never running, nothing known")
        assertEquals(0.4, store.read { bookDownloads(it, 1) }.files.first { it.fileId == 10L }.pausedFraction)
        assertEquals(0.4, store.read { storedDownloads(it) }.first { it.fileId == 10L }.pausedFraction, "the Downloads tab shows it too")
        store.resumeDownloads(listOf(10))
        store.pauseDownloads(listOf(10))
        assertEquals(0.4, store.row(10)?.pausedFraction, "paused again before it ran, as far as before")
        store.resumeDownloads(listOf(10))
        store.pauseDownloads(listOf(10), mapOf(10L to 0.7))
        assertEquals(0.7, store.row(10)?.pausedFraction)
        store.resumeDownloads(listOf(10))
        store.pauseDownloads(listOf(10), mapOf(10L to null))
        assertNull(store.row(10)?.pausedFraction, "nothing kept to carry on from")
        store.resumeDownloads(listOf(11))
        store.pauseDownloads(listOf(11), mapOf(11L to 0.3))
        assertEquals(0.3, store.row(11)?.pausedFraction)
        store.resumeDownloads(listOf(11))
        store.markDownloaded(11, 5)
        assertNull(store.row(11)?.pausedFraction, "done, so a replacement queued later starts from nothing")
        store.markDownloadFailed(10, "gone")
        store.queueDownloads(listOf(10))
        store.pauseDownloads(listOf(10))
        assertNull(store.row(10)?.pausedFraction, "asked for afresh")
    }

    /** Paused is about a Download on its way: one that finishes anyway, as by opening it, or fails and is asked for again, isn't. */
    @Test
    fun finishingOrFailingEndsThePause() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11))
        store.pauseDownloads(listOf(10, 11))
        assertTrue(store.markDownloaded(10, 5))
        assertEquals(false, store.row(10)?.paused)
        store.markDownloadFailed(11, "gone")
        assertEquals(listOf(11L), store.queueDownloads(listOf(11)))
        assertEquals(false, store.row(11)?.paused)
    }

    /** A File replaced on the server, which the catalog sees as a new size, downloads again. */
    @Test
    fun aReplacedFileDownloadsAgain() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11))
        store.markDownloaded(10, 987)
        store.markDownloaded(11, 1100)
        assertEquals(emptyList(), store.read(::replacedDownloads), "the catalog's size is the one it was queued at")

        store.apply(CatalogFixture.page(listOf(book(1, book1, sizes = mapOf(10 to 5000))), 5))
        assertEquals(listOf(10L), store.read(::replacedDownloads))
        assertEquals(listOf(10L), store.requeueReplaced())
        val row = store.row(10)!!
        assertEquals(DownloadState.Queued, row.state)
        assertEquals(5000L, row.sizeBytes)
        assertTrue(row.replacing)
        assertTrue(store.read { bookDownloads(it, 1) }.hasDownloaded, "the old copy is still on the device")
        assertEquals(emptyList(), store.read(::replacedDownloads), "queued at its new size")
        store.markDownloaded(10, 4999)
        assertFalse(store.row(10)!!.replacing)
    }

    /**
     * A copy that won't open is taken away: a finished Download goes with
     * it, and one whose replacement is queued keeps that replacement, with
     * no copy to use meanwhile, as on iOS.
     */
    @Test
    fun aCopyThatWontOpenKeepsAQueuedReplacement() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11))
        store.markDownloaded(10, 987)
        store.markDownloaded(11, 1100)
        val deleted = mutableListOf<String>()

        assertEquals(DiscardedCopy.Download, store.discardCopy(11, isCopy = { true }) { deleted += it })
        assertNull(store.row(11))
        assertEquals(listOf("epub"), deleted)

        store.apply(CatalogFixture.page(listOf(book(1, book1, sizes = mapOf(10 to 5000))), 5))
        store.requeueReplaced()
        assertEquals(DiscardedCopy.Copy, store.discardCopy(10, isCopy = { true }) { deleted += it })
        val row = store.row(10)!!
        assertEquals(DownloadState.Queued, row.state, "the replacement stays on its way")
        assertFalse(row.replacing, "with no old copy to use meanwhile")
        assertEquals(listOf("epub", "m4b"), deleted)
        assertFalse(store.read { bookDownloads(it, 1) }.hasDownloaded)
    }

    /** A copy a transfer put in its place meanwhile isn't the one that won't open, and stays. */
    @Test
    fun anotherCopyInItsPlaceStays() = runTest {
        val store = store()
        store.queueDownloads(listOf(10))
        store.markDownloaded(10, 987)
        var deletes = 0
        assertEquals(DiscardedCopy.Nothing, store.discardCopy(10, isCopy = { false }) { deletes++ })
        assertEquals(DiscardedCopy.Nothing, store.discardCopy(11, isCopy = { true }) { deletes++ }, "no Download")
        assertEquals(DownloadState.Done, store.row(10)?.state)
        assertEquals(0, deletes)
    }

    /** What the feed brings as Book 1's Read-through begins or ends, here or anywhere else. */
    private suspend fun CatalogStore.readThrough(id: Int = 7, outcome: String = "finished", endDay: String = "2026-12-23") {
        val end = if (outcome == "underway") "" else """"end_day":"$endDay","""
        applyEntry("""{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":1,$end"outcome":"$outcome","paused":false}}""")
    }

    private suspend fun CatalogStore.applyEntry(entry: String) = apply(CatalogFixture.page(listOf(entry), syncState().cursor + 1))

    private suspend fun CatalogStore.finished(since: Double = 0.0) = read { finishedDownloads(it, since) }.map { it.fileId }

    /** Every File's, the supplement's and one still on its way too, whatever day it was finished. */
    @Test
    fun aFinishedBooksDownloadsGo() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11, 12, 20), at = nowSeconds() - 60)
        store.markDownloaded(10, 1)
        store.markDownloaded(12, 1)
        store.readThrough(outcome = "underway")
        assertEquals(emptyList(), store.finished(), "still being read")
        store.readThrough(endDay = "2026-01-02")
        assertEquals(listOf(10L, 11L, 12L), store.finished(), "not another Book's")
        assertEquals(listOf(1L), store.read { finishedDownloads(it, 0.0) }.map { it.bookId }.distinct())
        assertEquals(emptyList(), store.finished(since = nowSeconds() + 1), "finished before the setting was turned on")
    }

    /** Downloaded after it was finished, or not Read now: being read again, on To Read, a Reference, or given up on since. */
    @Test
    fun aDownloadStillWantedStays() = runTest {
        val store = store()
        store.readThrough()
        store.queueDownloads(listOf(10), at = nowSeconds() + 0.001)
        assertEquals(emptyList(), store.finished(), "downloaded after it was finished")
        Thread.sleep(5)
        store.readThrough(endDay = "2026-01-02")
        assertEquals(emptyList(), store.finished(), "a new date for the same finish isn't a new one")

        store.deleteDownloads(listOf(10))
        store.queueDownloads(listOf(10), at = nowSeconds() - 60)
        assertEquals(listOf(10L), store.finished())
        for (wanted in listOf(""""to_read_position":1,"reference":false""", """"to_read_position":null,"reference":true""")) {
            store.applyEntry("""{"kind":"user_book","id":1,"user_book":{"book_id":1,$wanted}}""")
            assertEquals(emptyList(), store.finished(), wanted)
        }
        store.applyEntry("""{"kind":"user_book","id":1,"deleted":true}""")
        store.readThrough(9, "abandoned")
        assertEquals(emptyList(), store.finished(), "given up on since")
        store.readThrough(9, "underway")
        assertEquals(emptyList(), store.finished(), "being read again")
    }

    /** A place still to send may undo the finish, as going back from the end just before closing the reader does. */
    @Test
    fun aBookWithAPlaceToSendKeepsItsDownloads() = runTest {
        val store = store()
        store.queueDownloads(listOf(10), at = nowSeconds() - 60)
        store.readThrough()
        store.write { it.execute("INSERT INTO journal (event_id, type, at, payload, file_id) VALUES ('e', 'reading_position', 1, '{}', 11)") }
        assertEquals(emptyList(), store.finished())
        store.write { it.execute("DELETE FROM journal") }
        assertEquals(listOf(10L), store.finished())
    }

    /** An account's first copy brings finishes from before this device, which can come after their Book was downloaded. */
    @Test
    fun aFinishTheFirstCopyBringsIsntNew() = runTest {
        val store = store()
        store.queueDownloads(listOf(10), at = nowSeconds() - 60)
        // Each page here is the feed's last, which ends the first copy.
        suspend fun copying() = store.write { it.execute("UPDATE sync_state SET starting_over = 1, first_copy = 1") }
        copying()
        store.readThrough()
        assertEquals(emptyList(), store.finished())
        store.readThrough(8, "underway")
        copying()
        store.readThrough(8)
        assertEquals(listOf(10L), store.finished(), "one it saw underway is")
    }

    /** A Book finished before the update that keeps when it was first seen finished still counts, so a Download left behind goes. */
    @Test
    fun aFinishAlreadyOnTheDeviceCounts() = runTest {
        val path = File.createTempFile("catalog", ".sqlite").apply { delete(); deleteOnExit() }.path
        Database(path, catalogMigrations.takeWhile { it.name != "v4" }).apply {
            write { db ->
                for ((id, outcome) in listOf(7 to "finished", 8 to "abandoned")) {
                    db.execute(
                        """
                        INSERT INTO synced_read_throughs (id, book_id, end_day, outcome, paused, generation, ended_seen_at)
                        VALUES (?, 1, '2026-12-01', ?, 0, 0, 100)
                        """,
                        id, outcome,
                    )
                }
            }
            close()
        }
        Database(path, catalogMigrations).apply {
            assertEquals(listOf(7L), read { db -> db.longs("SELECT id FROM synced_read_throughs WHERE finished_seen_at = 100") })
            close()
        }
    }

    @Test
    fun aSeriesDownloadsItsBooksFilesItKnows() = runTest {
        val store = store()
        val files = store.read { downloadableFiles(it, seriesId = 1) }
        assertEquals(listOf(10L, 11L, 12L, 20L), files, "supplements too, after their Book's main Files")
        assertEquals(4, store.read { notDownloaded(it, files) })
        store.queueDownloads(files)
        assertEquals(0, store.read { notDownloaded(it, files) })
        store.markDownloadFailed(20, "gone")
        assertEquals(1, store.read { notDownloaded(it, files) })
    }

    @Test
    fun aListDownloadsItsBooks() = runTest {
        val store = store()
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"list","id":7,"list":{"id":7,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":3,"username":"ann"},
                     "permission":"viewer","books":[{"book_id":3,"sort_order":1,"added_at":"2026-01-02T00:00:00Z"}]}}""",
                ),
                8,
            ),
        )
        assertEquals(listOf(30L), store.read { downloadableFiles(it, listId = 7) })
    }

    /** The Downloads tab lists each with its Book and how far the user is, this device's place first. */
    @Test
    fun theDownloadsTabListsEachWithItsBook() = runTest {
        val store = store()
        store.queueDownloads(listOf(10, 11, 30))
        store.markDownloaded(10, 900)
        store.apply(
            CatalogFixture.page(
                listOf("""{"kind":"reading_position","id":11,"reading_position":{"file_id":11,"percentage":0.4,"occurred_at":"2026-01-01T00:00:00Z","source":"web_reader"}}"""),
                4,
            ),
        )
        store.recordPosition(10, 0.0, 0.25, 1_800_000_000.0, atEnd = false, sitting = null)
        val stored = store.read(::storedDownloads)
        assertEquals(listOf(10L, 11L, 30L), stored.map { it.fileId }.sorted())
        val audiobook = stored.first { it.fileId == 10L }
        assertEquals("Book 1", audiobook.book.title)
        assertEquals("File 10", audiobook.displayName)
        assertEquals(DownloadState.Done, audiobook.state)
        assertEquals(0.25, audiobook.progress)
        assertEquals(0.4, stored.first { it.fileId == 11L }.progress)
        assertNull(stored.first { it.fileId == 30L }.progress)
        assertEquals(900L, totalSize(stored), "only finished Downloads take space")
        assertEquals(2, store.read(::downloadingCount))
    }

    @Test
    fun theTopOfToReadIsInItsOrderWithItsFiles() = runTest {
        val store = store()
        fun toRead(bookId: Int, position: Int) =
            """{"kind":"user_book","id":$bookId,"user_book":{"book_id":$bookId,"to_read_position":$position,"reference":false}}"""
        // Book 9's own record hasn't synced, and book 4's File is of a type
        // this version can't download.
        store.apply(CatalogFixture.page(listOf(book(4, listOf(Triple(40, "cbr", "main")))), 4))
        store.apply(CatalogFixture.page(listOf(toRead(3, 1), toRead(1, 2), toRead(9, 3), toRead(4, 4)), 5))
        assertEquals(listOf(3L to 1, 1L to 3, 4L to 0), store.read(::toReadDownloadables))
    }

    @Test
    fun aBooksDownloadsAreTheFilesItKnows() = runTest {
        val store = store()
        assertEquals(listOf(10L, 11L, 12L), store.read { bookDownloads(it, 1) }.files.map { it.fileId }, "the supplement comes with it")
        assertEquals(listOf(20L), store.read { bookDownloads(it, 2) }.files.map { it.fileId }, "not a File Type it doesn't know")
    }

    @Test
    fun aDownloadedSupplementIsCounted() = runTest {
        val store = store()
        store.queueDownloads(listOf(12))
        store.markDownloaded(12, 1150)
        val book = store.read { bookDownloads(it, 1) }
        assertEquals(listOf(10L, 11L, 12L), book.files.map { it.fileId })
        assertEquals(1150L, book.files.last().sizeBytes, "the bytes on the device once it's here")
        assertEquals(BookDownloads.Phase.PartlyDownloaded(2, 2100), book.phase(emptyMap()), "the main Files are left")
    }

    /** The grid reads every Book's Downloads at once, only of Books with one. */
    @Test
    fun theGridReadsOnlyBooksWithDownloads() = runTest {
        val store = store()
        assertEquals(emptyMap(), store.read(::booksDownloads))
        store.queueDownloads(listOf(10, 30))
        store.markDownloaded(30, 3000)
        val books = store.read(::booksDownloads)
        assertEquals(setOf(1L, 3L), books.keys)
        assertEquals(listOf(DownloadState.Queued, null, null), books[1]?.files?.map { it.state }, "its supplement too")
        assertEquals(true, books[1]?.isDownloading)
        assertEquals(BookDownloads.Phase.Downloaded(1, 3000), books[3]?.phase(emptyMap()))
        assertEquals(store.read { bookDownloads(it, 1) }, books[1], "as the Book's own page reads it")
    }

    @Test
    fun theGridLeavesOutFileTypesItDoesntKnow() = runTest {
        val store = store()
        store.queueDownloads(listOf(20))
        val books = store.read(::booksDownloads)
        assertEquals(listOf(20L), books[2]?.files?.map { it.fileId }, "the File of a type this version doesn't know isn't counted")
        assertEquals(BookDownloads.Phase.Downloading(null, 2000), books[2]?.phase(emptyMap()))
    }

    @Test
    fun aBookOfOnlyFileTypesItDoesntKnowHasNothingToDownload() = runTest {
        val store = store()
        store.apply(CatalogFixture.page(listOf(book(4, listOf(Triple(40, "cbr", "main"), Triple(41, "djvu", "supplement")))), 4))
        val book = store.read { bookDownloads(it, 4) }
        assertEquals(emptyList(), book.files)
        assertEquals(BookDownloads.Phase.Unavailable, book.phase(emptyMap()), "its Download button shows nothing")
        assertEquals(emptyList(), store.queueDownloads(listOf(40, 41)))
    }
}

class DownloadRulesTest {
    private fun row(state: DownloadState, error: String? = null) = DownloadRow(1, "m4b", state, 10, error, false)

    @Test
    fun wifiOnlyWaitsOffWifi() {
        assertNull(DownloadRules.wait(wifiOnly = false, network = DownloadNetwork.Metered))
        assertNull(DownloadRules.wait(wifiOnly = true, network = DownloadNetwork.Wifi))
        assertEquals(DownloadRules.Wait.Wifi, DownloadRules.wait(wifiOnly = true, network = DownloadNetwork.Metered))
        assertEquals(DownloadRules.Wait.Connection, DownloadRules.wait(wifiOnly = false, network = DownloadNetwork.Offline))
    }

    @Test
    fun status() {
        assertEquals(DownloadStatus.NotDownloaded, DownloadRules.status(null, running = false, progress = null, wait = null))
        assertEquals(DownloadStatus.Downloaded, DownloadRules.status(row(DownloadState.Done), running = false, progress = null, wait = null))
        assertEquals(DownloadStatus.Failed("gone"), DownloadRules.status(row(DownloadState.Failed, "gone"), running = false, progress = null, wait = null))
        assertEquals(DownloadStatus.Running(0.5), DownloadRules.status(row(DownloadState.Queued), running = true, progress = 0.5, wait = null))
        assertEquals(
            DownloadStatus.Waiting(DownloadRules.Wait.Wifi),
            DownloadRules.status(row(DownloadState.Queued), running = true, progress = 0.5, wait = DownloadRules.Wait.Wifi),
        )
        assertEquals(DownloadStatus.Waiting(DownloadRules.Wait.Turn), DownloadRules.status(row(DownloadState.Queued), running = false, progress = null, wait = null))
        val paused = row(DownloadState.Queued).copy(paused = true)
        assertEquals(DownloadStatus.Paused(null), DownloadRules.status(paused, running = false, progress = null, wait = null))
        assertEquals(
            DownloadStatus.Paused(0.4), DownloadRules.status(paused.copy(pausedFraction = 0.4), running = true, progress = 0.5, wait = DownloadRules.Wait.Wifi),
            "paused by the user, whatever the network, and while its transfer stops, with how far it had got",
        )
        assertEquals(
            DownloadStatus.Paused(0.4), DownloadRules.status(row(DownloadState.Queued), running = false, progress = 0.4, wait = null, pausing = true),
            "just paused, before its row says so, it isn't taken for one waiting its turn",
        )
        assertEquals(
            DownloadStatus.Paused(0.4),
            DownloadRules.status(row(DownloadState.Queued), running = true, progress = 0.4, wait = DownloadRules.Wait.Wifi, pausing = true),
        )
        assertEquals(DownloadStatus.Downloaded, DownloadRules.status(row(DownloadState.Done), running = false, progress = null, wait = null, pausing = true))
        assertTrue(row(DownloadState.Queued).waitsToTransfer)
        assertFalse(paused.waitsToTransfer, "the queue passes a paused one over")
        assertFalse(row(DownloadState.Done).waitsToTransfer)
    }

    @Test
    fun onlyAPassingTroubleIsRetried() {
        assertTrue(DownloadRules.retries(ApiError.Unreachable("timeout")))
        assertTrue(DownloadRules.retries(ApiError.Server(503, "")))
        assertTrue(DownloadRules.retries(ApiError.Server(429, "")))
        assertFalse(DownloadRules.retries(ApiError.Server(404, "")))
        assertFalse(DownloadRules.retries(ApiError.SignedOut))
        // The next sync finds the protocol that fits, and it tries again with it.
        assertTrue(DownloadRules.retries(ApiError.AppTooOld("0.20.0")))
        assertTrue(DownloadRules.retries(ApiError.ServerTooOld(null)))
    }

    /**
     * A transfer that finds the catalog's Tracks out of date waits for a
     * sync to bring them: a Track the server has no more by its id, or
     * bytes other than the ones asked for.
     */
    @Test
    fun aTransferCanFindTheCatalogOutOfDate() {
        assertTrue(DownloadRules.catalogStale(ApiError.Server(404, ""), track = true))
        assertFalse(DownloadRules.catalogStale(ApiError.Server(404, ""), track = false), "a File that's gone is gone")
        assertTrue(DownloadRules.catalogStale(DownloadCopies.StaleTracks(), track = false))
        assertFalse(DownloadRules.catalogStale(ApiError.Server(500, ""), track = true))
    }

    /**
     * A transfer that stops for a reason that may pass counts a try, and
     * fails after [DownloadManager]'s fifth: so does one that keeps finding
     * the catalog out of date, as for a Track missing from the server's
     * disk, which no sync puts right.
     */
    @Test
    fun aStaleCatalogCountsAsATry() {
        assertTrue(DownloadRules.countsAsTry(ApiError.Server(404, ""), track = true))
        assertTrue(DownloadRules.countsAsTry(DownloadCopies.StaleTracks(), track = false))
        assertTrue(DownloadRules.countsAsTry(ApiError.Server(503, ""), track = false))
        assertFalse(DownloadRules.countsAsTry(ApiError.Server(404, ""), track = false), "a File that's gone fails at once")
        assertFalse(DownloadRules.countsAsTry(java.io.IOException("disk full"), track = true))
    }

    @Test
    fun twoTransferAtOnceInTheOrderAskedFor() {
        assertEquals(listOf(4L, 7L), DownloadRules.starts(listOf(4, 7, 9), running = emptySet(), skipped = emptySet()))
        // One running leaves room for one more.
        assertEquals(listOf(7L), DownloadRules.starts(listOf(4, 7, 9), running = setOf(4), skipped = emptySet()))
        assertEquals(emptyList(), DownloadRules.starts(listOf(4, 7, 9), running = setOf(4, 7), skipped = emptySet()))
        // One that stopped for now waits until the next try.
        assertEquals(listOf(7L, 9L), DownloadRules.starts(listOf(4, 7, 9), running = emptySet(), skipped = setOf(4)))
    }
}

/** A whole Book's Downloads: where they stand together for its Download button. */
class BookDownloadsTest {
    private fun file(
        id: Long, size: Long, state: DownloadState?, supplement: Boolean = false, replacing: Boolean = false, paused: Boolean = false, pausedFraction: Double? = null,
    ) = BookDownloads.File(id, size, state, supplement, replacing, paused, pausedFraction)

    private fun book(vararg files: BookDownloads.File) = BookDownloads(1, files.toList())

    @Test
    fun phases() {
        assertEquals(
            BookDownloads.Phase.NotDownloaded(3, 450),
            book(file(10, 300, null), file(11, 100, null), file(12, 50, null, supplement = true)).phase(emptyMap()),
            "a supplement comes with the Book",
        )
        assertEquals(BookDownloads.Phase.NotDownloaded(1, 300), book(file(10, 300, DownloadState.Failed)).phase(emptyMap()))
        assertEquals(BookDownloads.Phase.PartlyDownloaded(1, 100), book(file(10, 300, DownloadState.Done), file(11, 100, null)).phase(emptyMap()))
        assertEquals(BookDownloads.Phase.Downloaded(2, 400), book(file(10, 300, DownloadState.Done), file(11, 100, DownloadState.Done)).phase(emptyMap()))
        val downloading = book(file(10, 300, DownloadState.Done), file(11, 100, DownloadState.Queued), file(12, 100, null))
        assertEquals(
            BookDownloads.Phase.Downloading(350.0 / 400, bytes = 400),
            downloading.phase(mapOf(11L to 0.5)),
            "how much it comes to: what's here and what's on its way, as its fraction counts",
        )
        assertEquals(listOf(11L), downloading.cancellable)
        assertEquals(BookDownloads.Phase.Unavailable, BookDownloads(1, emptyList()).phase(emptyMap()))
    }

    @Test
    fun aBookOnItsWaySaysWhyItWaits() {
        val downloading = book(file(10, 300, DownloadState.Done), file(11, 100, DownloadState.Queued))
        assertEquals(
            BookDownloads.Phase.Downloading(350.0 / 400, bytes = 400, waiting = DownloadRules.Wait.Wifi),
            downloading.phase(mapOf(11L to 0.5), DownloadRules.Wait.Wifi),
            "a Book held for Wi-Fi says so, not how far it got",
        )
        assertEquals(BookDownloads.Phase.Downloading(350.0 / 400, bytes = 400), downloading.phase(mapOf(11L to 0.5), null))
        assertEquals(
            BookDownloads.Phase.Downloaded(1, 300),
            book(file(10, 300, DownloadState.Done)).phase(emptyMap(), DownloadRules.Wait.Connection),
            "only a Book with something on its way waits",
        )
    }

    /** A Book whose Files on their way are all paused says so; while any still moves, it's downloading. Cancelling takes paused ones too. */
    @Test
    fun aBookPausedSaysSo() {
        val paused = book(file(10, 300, DownloadState.Done), file(11, 100, DownloadState.Queued, paused = true))
        assertEquals(BookDownloads.Phase.Paused(300.0 / 400, bytes = 400), paused.phase(emptyMap(), DownloadRules.Wait.Wifi), "paused, whatever the network")
        val along = book(file(10, 300, DownloadState.Done), file(11, 100, DownloadState.Queued, paused = true, pausedFraction = 0.5))
        assertEquals(BookDownloads.Phase.Paused(350.0 / 400, bytes = 400), along.phase(emptyMap()), "as far as it got when paused")
        assertEquals(listOf(11L), paused.cancellable)
        assertTrue(paused.isPaused)
        val some = book(file(10, 300, DownloadState.Queued), file(11, 100, DownloadState.Queued, paused = true))
        assertEquals(BookDownloads.Phase.Downloading(150.0 / 400, bytes = 400), some.phase(mapOf(10L to 0.5)))
        assertFalse(some.isPaused)
        assertFalse(book(file(10, 300, DownloadState.Done)).isPaused, "nothing on its way is nothing paused")
    }

    @Test
    fun cancellingKeepsAReplacedFilesOldCopy() {
        val downloads = book(file(10, 300, DownloadState.Queued, replacing = true), file(11, 100, DownloadState.Queued))
        assertEquals(listOf(11L), downloads.cancellable)
        assertTrue(downloads.hasDownloaded)
    }

    @Test
    fun aResumeCardSeesOnlyItsFile() {
        val downloads = book(file(10, 300, DownloadState.Done), file(11, 100, null))
        val audiobook = downloads.only(11)!!
        assertEquals(listOf(11L), audiobook.files.map { it.fileId })
        assertFalse(audiobook.hasDownloaded, "the ebook being here doesn't make the audiobook downloaded")
        assertEquals(BookDownloads.Phase.NotDownloaded(1, 100), audiobook.phase(emptyMap()))
        assertNull(downloads.only(12), "a File with nothing to download")
    }

    @Test
    fun theFraction() {
        assertEquals(150.0 / 400, book(file(10, 300, DownloadState.Queued), file(11, 100, DownloadState.Queued)).fraction(mapOf(10L to 0.5))!!, 0.0001)
        assertEquals(0.5, book(file(10, 100, DownloadState.Done), file(11, 100, DownloadState.Queued)).fraction(emptyMap())!!, 0.0001)
        assertNull(book(file(10, 100, DownloadState.Queued), file(11, 100, null)).fraction(emptyMap()))
        assertEquals(0.75, book(file(10, 0, DownloadState.Done), file(11, 0, DownloadState.Queued)).fraction(mapOf(11L to 0.5))!!, 0.0001)
    }
}

/** Fetching a File's bytes to the device, carrying on where a transfer stopped. */
class FileTransferTest {
    private val server = MockWebServer()
    private val bytes = ByteArray(1000) { (it % 251).toByte() }
    private val ranges = mutableListOf<String?>()
    private val ifRanges = mutableListOf<String?>()
    private var honorsRange = true
    private var rangeStartsAt: Int? = null
    private var shortPartOnce = false
    private var slowOnce = false

    /** The next whole File comes slowly, and its connection drops partway. */
    private var dropOnce = false

    /** A host another server answers checks at. */
    @Volatile private var otherAt: String? = null

    /** Every answer comes slowly, a part as well as the whole File. */
    private var slow = false

    @BeforeTest
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                if (request.url.encodedPath.endsWith("/mobile/server")) {
                    val instance = if (request.url.host == otherAt) "two" else "one"
                    return MockResponse.Builder().body("""{"protocol_min":1,"protocol_max":1,"instance_id":"$instance"}""").build()
                }
                val range = request.headers["Range"]
                synchronized(ranges) {
                    ranges += range
                    ifRanges += request.headers["If-Range"]
                }
                if (request.url.encodedPath.endsWith("/missing/download") || request.url.encodedPath.contains("/9/")) {
                    return MockResponse.Builder().code(404).body("""{"error":{"code":"not_found","message":"File not found"}}""").build()
                }
                val from = range?.removePrefix("bytes=")?.removeSuffix("-")?.toIntOrNull()
                if (from != null && honorsRange && shortPartOnce) {
                    // A proxy's answer that names a span short of the end.
                    shortPartOnce = false
                    return MockResponse.Builder().code(206).addHeader("Content-Range", "bytes $from-${from + 199}/${bytes.size}")
                        .addHeader("ETag", "\"v1\"")
                        .body(okio.Buffer().write(bytes.copyOfRange(from, from + 200))).build()
                }
                if (from != null && honorsRange && from >= bytes.size) {
                    return MockResponse.Builder().code(416).addHeader("Content-Range", "bytes */${bytes.size}").build()
                }
                if (from != null && honorsRange) {
                    val start = rangeStartsAt ?: from
                    return MockResponse.Builder().code(206).addHeader("Content-Range", "bytes $start-${bytes.size - 1}/${bytes.size}")
                        .addHeader("ETag", "\"v1\"")
                        .apply { if (slow) throttleBody(50, 100, TimeUnit.MILLISECONDS) }
                        .body(okio.Buffer().write(bytes.copyOfRange(start, bytes.size))).build()
                }
                if (dropOnce) {
                    dropOnce = false
                    return MockResponse.Builder().code(200).addHeader("ETag", "\"v1\"")
                        .throttleBody(50, 100, TimeUnit.MILLISECONDS).onResponseBody(SocketEffect.ShutdownConnection)
                        .body(okio.Buffer().write(bytes)).build()
                }
                if (slowOnce || slow) {
                    slowOnce = false
                    return MockResponse.Builder().code(200).addHeader("ETag", "\"v1\"")
                        .throttleBody(100, 100, TimeUnit.MILLISECONDS).body(okio.Buffer().write(bytes)).build()
                }
                return MockResponse.Builder().code(200).addHeader("ETag", "\"v1\"")
                    .addHeader("Content-Disposition", "attachment; filename=\"Harbor Lights.m4b\"; filename*=UTF-8''Harbor%20Lights%20%C3%A9dition.m4b")
                    .body(okio.Buffer().write(bytes)).build()
            }
        }
        server.start()
    }

    @AfterTest
    fun stop() = server.close()

    private val client get() = ApiClient(server.url("/").toString().trimEnd('/'), "c", testInstallation)

    /** Waits, a few seconds at most, until what's waited for is so. */
    private fun waitUntil(what: String, until: () -> Boolean) {
        val deadline = System.nanoTime() + 5_000_000_000
        while (!until()) {
            check(System.nanoTime() < deadline) { "timed out waiting until $what" }
            Thread.sleep(10)
        }
    }

    /** Where a transfer writes, in a folder of its own, as it keeps a file beside it. */
    private fun into() = TempFiles.folder("dl").resolve("5.partial")

    /** What a transfer stopped partway leaves: the start of the File, and the name of the copy it came from. */
    private fun partial(size: Int) = into().apply {
        writeBytes(bytes.copyOfRange(0, size))
        ApiClient.validatorFile(this).writeText("\"v1\"")
    }

    @Test
    fun downloadsAWholeFile() = runTest {
        val into = into()
        val heard = mutableListOf<Double?>()
        val fetched = client.download(5, into) { heard += it }
        assertEquals(1000L, fetched.bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        assertEquals(1.0, heard.last())
        assertEquals(listOf<String?>(null), ranges)
    }

    /**
     * A network change stops a transfer to a plain HTTP home address, which
     * may be someone else's server on the new network, and it carries on from
     * where it was once the address answers as the server again.
     */
    @Test
    fun aNetworkChangeCutsOffATransferToAHomeAddressUntilItAnswersAgain() = runTest {
        slowOnce = true
        val into = into()
        val client = client
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        waitUntil("part of the File arrived") { into.length() > 0 }
        client.networkChanged()
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        val resumedFrom = synchronized(ranges) { ranges.last() }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
        assertTrue(resumedFrom != null && resumedFrom > 0, "resumed from $resumedFrom")
    }

    /**
     * A transfer goes on at the address it started at after another takes
     * over, and a network change stops it there too, as that address may be
     * someone else's server on the new network.
     */
    @Test
    fun aNetworkChangeCutsOffATransferAtAHomeAddressNoLongerInUse() = runTest {
        slowOnce = true
        val first = "http://localhost:${server.port}"
        val second = "http://127.0.0.1:${server.port}"
        val client = ApiClient(listOf(first, second), "c", testInstallation, "one")
        val into = into()
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        waitUntil("part of the File arrived") { into.length() > 0 }
        client.setAddresses(listOf(second, first))
        client.checkServer()
        assertEquals(second, client.addressInUse)
        client.networkChanged()
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        val resumedFrom = synchronized(ranges) { ranges.last() }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
        assertTrue(resumedFrom != null && resumedFrom > 0, "resumed from $resumedFrom")
    }

    /**
     * A transfer at a home address removed while it ran stops at the next
     * network change too, though the account no longer lists it.
     */
    @Test
    fun aNetworkChangeCutsOffATransferAtAHomeAddressNoLongerListed() = runTest {
        slowOnce = true
        val first = "http://localhost:${server.port}"
        val second = "http://127.0.0.1:${server.port}"
        val client = ApiClient(listOf(first, second), "c", testInstallation, "one")
        val into = into()
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        waitUntil("part of the File arrived") { into.length() > 0 }
        client.setAddresses(listOf(second))
        client.checkServer()
        assertEquals(second, client.addressInUse)
        client.networkChanged()
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        val resumedFrom = synchronized(ranges) { ranges.last() }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
        assertTrue(resumedFrom != null && resumedFrom > 0, "resumed from $resumedFrom")
    }

    /**
     * A check that hears another server answer where a transfer runs cuts
     * it off, and it carries on at the address in use.
     */
    @Test
    fun aCheckThatHearsAnotherServerWhereATransferRunsCutsItOff() = runTest {
        slowOnce = true
        val first = "http://localhost:${server.port}"
        val second = "http://127.0.0.1:${server.port}"
        val client = ApiClient(listOf(first, second), "c", testInstallation, "one")
        val into = into()
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        waitUntil("part of the File arrived") { into.length() > 0 }
        otherAt = "localhost"
        client.checkServer()
        assertEquals(second, client.addressInUse)
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        val resumedFrom = synchronized(ranges) { ranges.last() }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
        assertTrue(resumedFrom != null && resumedFrom > 0, "resumed from $resumedFrom")
    }

    /**
     * A transfer that fails at an address after another took over carries
     * on at the one in use, as a failure there says nothing of it.
     */
    @Test
    fun aTransferThatFailsAtAnAddressNoLongerInUseCarriesOn() = runTest {
        dropOnce = true
        val first = "http://localhost:${server.port}"
        val second = "http://127.0.0.1:${server.port}"
        val client = ApiClient(listOf(first, second), "c", testInstallation, "one")
        val into = into()
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        waitUntil("part of the File arrived") { into.length() > 0 }
        client.setAddresses(listOf(second, first))
        client.checkServer()
        assertEquals(second, client.addressInUse)
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
        val resumedFrom = synchronized(ranges) { ranges.last() }?.removePrefix("bytes=")?.removeSuffix("-")?.toInt()
        assertTrue(resumedFrom != null && resumedFrom > 0, "resumed from $resumedFrom")
    }

    /** However many network changes cut a transfer off, it carries on from what's there each time, rather than failing. */
    @Test
    fun aTransferCarriesOnThroughSeveralNetworkChanges() = runTest {
        slow = true
        val into = into()
        val client = client
        val transfer = async(Dispatchers.IO) { client.download(5, into) }
        repeat(3) { cut ->
            waitUntil("request ${cut + 1} brought part of the File") {
                synchronized(ranges) { ranges.size } == cut + 1 && into.length() > (cut * 50).toLong()
            }
            client.networkChanged()
        }
        assertEquals(1000L, transfer.await().bytes)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    @Test
    fun carriesOnFromWhatsThere() = runTest {
        val into = partial(400)
        client.download(5, into)
        assertEquals(listOf<String?>("bytes=400-"), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    /** Without the name of the copy it came from, what's there can't be told from another copy's start, so it starts over. */
    @Test
    fun aPartWithoutItsCopysNameStartsOver() = runTest {
        val into = partial(400)
        ApiClient.validatorFile(into).delete()
        client.download(5, into)
        assertEquals(listOf<String?>(null), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    /**
     * A part that stops short of the end its range names isn't the whole
     * File: what came is kept, and the next try carries on from it.
     */
    @Test
    fun aShortPartIsntTheWholeFile() = runTest {
        shortPartOnce = true
        val into = partial(400)
        assertFailsWith<ApiError.Unreachable> { client.download(5, into) }
        assertEquals(600L, into.length())
        client.download(5, into)
        assertEquals(listOf<String?>("bytes=400-", "bytes=600-"), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    /**
     * A transfer carries on only from the same copy of the File: it names the
     * copy it has, so a File replaced meanwhile comes whole rather than
     * appended to the old one's start.
     */
    @Test
    fun carriesOnOnlyFromTheSameCopy() = runTest {
        val into = partial(400)
        client.download(5, into)
        assertEquals(listOf<String?>("\"v1\""), ifRanges)
        assertTrue(bytes.contentEquals(into.readBytes()))
        assertTrue(ApiClient.validatorFile(into).exists(), "the copy's name stays until the caller keeps the File")
    }

    /**
     * A transfer stopped after its last byte, before the File was kept, as by
     * a pause, has all of this copy: the next one finds it done rather than
     * starting over.
     */
    @Test
    fun aWholeCopyStoppedBeforeItWasKeptIsDone() = runTest {
        val into = partial(1000)
        assertEquals(1000L, client.download(5, into).bytes)
        assertEquals(listOf<String?>("bytes=1000-"), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    /** A part that doesn't start where what's there ends isn't appended: it starts over. */
    @Test
    fun startsOverWhenThePartDoesntFollowOn() = runTest {
        rangeStartsAt = 100
        val into = partial(400)
        client.download(5, into)
        assertEquals(listOf<String?>("bytes=400-", null), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    /** A server that sends the whole File again is written over what was there. */
    @Test
    fun startsOverWhenTheServerCant() = runTest {
        honorsRange = false
        val into = partial(400)
        client.download(5, into)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    @Test
    fun aFileGoneFromTheServerIsAnError() = runTest {
        val into = into()
        val error = assertFailsWith<ApiError.Server> { client.download(9, into) }
        assertEquals(404, error.status)
    }

    /** Sharing names the file as the server does, whole, never resuming. */
    @Test
    fun sharingNamesTheFile() = runTest {
        val into = partial(400)
        val fetched = client.share(5, into)
        assertEquals("Harbor Lights édition.m4b", fetched.filename)
        assertEquals(listOf<String?>(null), ranges)
        assertTrue(bytes.contentEquals(into.readBytes()))
    }

    @Test
    fun filenames() {
        assertEquals("Dune.epub", ApiClient.filename("attachment; filename=\"Dune.epub\""))
        assertEquals("a-b.epub", ApiClient.filename("attachment; filename=\"a/b.epub\""))
        assertEquals("Dune.epub", ApiClient.filename("attachment; filename=Dune.epub"))
        assertNull(ApiClient.filename("attachment"))
        assertNull(ApiClient.filename(null))
    }
}

/** Downloading the top of To Read: which Books download, and which are remembered so a Download the user removed stays removed. */
class ToReadDownloadsTest {
    @Test
    fun downloadsTheTopBooksInOrder() {
        val plan = ToReadDownloads.plan(listOf(5, 3, 9, 1), count = 2, handled = emptySet())
        assertEquals(listOf(5L, 3L), plan.download)
        assertEquals(setOf(5L, 3L), plan.handled)
    }

    @Test
    fun offDownloadsNothingAndForgetsEverything() {
        val plan = ToReadDownloads.plan(listOf(5, 3), count = 0, handled = setOf(5))
        assertEquals(emptyList(), plan.download)
        // Turning it on again downloads the top as it is then.
        assertEquals(emptySet(), plan.handled)
    }

    @Test
    fun aRemovedDownloadStaysRemovedWhileTheBookStaysInTheTop() {
        // The user removed 5's Download.
        assertEquals(emptyList(), ToReadDownloads.plan(listOf(5, 3, 9), count = 2, handled = setOf(5, 3)).download)
    }

    @Test
    fun aBookComingBackIntoTheTopDownloadsAgain() {
        // 3 moved down out of the top, and its Download was removed there.
        val down = ToReadDownloads.plan(listOf(5, 9, 3), count = 2, handled = setOf(5, 3))
        assertEquals(listOf(9L), down.download)
        assertEquals(setOf(5L, 9L), down.handled)
        assertEquals(listOf(3L), ToReadDownloads.plan(listOf(3, 5, 9), count = 2, handled = down.handled).download)
    }

    @Test
    fun aBookMovingIntoTheTopDownloads() {
        val plan = ToReadDownloads.plan(listOf(9, 5, 3), count = 2, handled = setOf(5, 3))
        assertEquals(listOf(9L), plan.download)
        assertEquals(setOf(9L, 5L), plan.handled)
    }

    @Test
    fun aBookLeavingToReadIsForgotten() {
        // Starting 5 took it off To Read; 9 moves up into the top two.
        val plan = ToReadDownloads.plan(listOf(3, 9), count = 2, handled = setOf(5, 3))
        assertEquals(listOf(9L), plan.download)
        assertEquals(setOf(3L, 9L), plan.handled)
    }

    @Test
    fun raisingTheCountDownloadsTheNextBooks() {
        assertEquals(listOf(9L), ToReadDownloads.plan(listOf(5, 3, 9, 1), count = 3, handled = setOf(5, 3)).download)
    }

    @Test
    fun loweringTheCountKeepsWhatsDownloaded() {
        // Nothing is removed: the plan only ever downloads.
        val plan = ToReadDownloads.plan(listOf(5, 3, 9), count = 1, handled = setOf(5, 3))
        assertEquals(emptyList(), plan.download)
        assertEquals(setOf(5L), plan.handled)
    }

    @Test
    fun booksAreRememberedOnlyOnceQueued() {
        val plan = ToReadDownloads.plan(listOf(9, 5, 3), count = 2, handled = setOf(5, 3))
        assertEquals(setOf(9L, 5L), ToReadDownloads.remembered(setOf(5, 3), plan, queued = true))
        // The queue write failed: 9 isn't remembered, so it's tried again,
        // and 3, out of the top now, is still forgotten.
        assertEquals(setOf(5L), ToReadDownloads.remembered(setOf(5, 3), plan, queued = false))
    }
}

/** Downloading what's being read: which Files download, and which are remembered so a Download the user removed stays removed. */
class CurrentlyReadingDownloadsTest {
    @Test
    fun downloadsEachBooksFile() {
        val plan = CurrentlyReadingDownloads.plan(listOf(50, 30), handled = emptySet())
        assertEquals(listOf(50L, 30L), plan.download)
        assertEquals(setOf(50L, 30L), plan.handled)
    }

    @Test
    fun aRemovedDownloadStaysRemovedWhileItsBookIsBeingRead() {
        // The user removed 50's Download.
        assertEquals(emptyList(), CurrentlyReadingDownloads.plan(listOf(50, 30), handled = setOf(50, 30)).download)
    }

    @Test
    fun aBookStartedDownloadsItsFile() {
        val plan = CurrentlyReadingDownloads.plan(listOf(90, 50), handled = setOf(50))
        assertEquals(listOf(90L), plan.download)
        assertEquals(setOf(90L, 50L), plan.handled)
    }

    @Test
    fun movingToAnotherFileDownloadsThatOne() {
        // The Book's audiobook, 51, was listened to after its ebook, 50.
        val plan = CurrentlyReadingDownloads.plan(listOf(51), handled = setOf(50))
        assertEquals(listOf(51L), plan.download)
        // 50 downloads again if the Book goes back to it.
        assertEquals(setOf(51L), plan.handled)
    }

    @Test
    fun aBookFinishedIsForgotten() {
        val plan = CurrentlyReadingDownloads.plan(listOf(30), handled = setOf(50, 30))
        assertEquals(emptyList(), plan.download)
        // 50 downloads again if its Book is started again.
        assertEquals(setOf(30L), plan.handled)
    }

    @Test
    fun nothingBeingReadForgetsEverything() {
        val plan = CurrentlyReadingDownloads.plan(emptyList(), handled = setOf(50))
        assertEquals(emptyList(), plan.download)
        assertEquals(emptySet(), plan.handled)
    }
}
