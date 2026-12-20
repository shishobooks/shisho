package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.test.runTest

/**
 * App protocol 2's Files in the account's copy of the catalog (ADR 0037):
 * each audiobook File's Tracks, what it requires, and the copy fetched again
 * when the account moves up a protocol.
 */
class TrackCatalogTest {
    private val library = """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"""

    private fun tracks(ids: List<Int>, sizes: List<Int> = listOf(100, 200, 300)): String =
        ids.zip(sizes).withIndex().joinToString(",") { (index, track) ->
            val title = if (index == 0) "\"Opening\"" else "null"
            """{"id":${track.first},"sort_order":${index + 1},"duration_seconds":${(index + 1) * 10.0},"size_bytes":${track.second},""" +
                """"relative_path":"CD1/0${index + 1}.mp3","title":$title}"""
        }

    private fun book(tracks: String, requires: String = "[]", size: Int = 600, fileType: String = "mp3"): String = """
        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Lantern Road","sort_title":"Lantern Road",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],"files":[
           {"id":10,"file_type":"$fileType","file_role":"main","size_bytes":$size,"display_name":"MP3","audiobook_duration_seconds":60,
            "tracks":[$tracks],"requires":$requires},
           {"id":11,"file_type":"epub","file_role":"main","size_bytes":3,"display_name":"EPUB","tracks":[],"requires":[]}]}}
    """

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(CatalogFixture.page(listOf(library, book(tracks(listOf(101, 102, 103)))), cursor = 3))
    }

    @Test
    fun aFilesTracksAreKeptInPlayOrder() = runTest {
        val store = store()
        val file = assertNotNull(store.read { listeningFile(it, 10) })
        assertEquals(listOf(101L, 102L, 103L), file.tracks.map { it.id })
        assertEquals(listOf(10.0, 20.0, 30.0), file.tracks.map { it.duration })
        assertTrue(file.isMultiTrack)
        assertEquals("mp3", file.fileType)
        assertEquals(emptyList(), store.read { fileTracks(it, 11) })
    }

    @Test
    fun theBooksPageHasEachTracksPathAndTitle() = runTest {
        val book = assertNotNull(store().read { book(it, 1) })
        val file = assertNotNull(book.files.firstOrNull { it.id == 10L })
        assertEquals(listOf("CD1/01.mp3", "CD1/02.mp3", "CD1/03.mp3"), file.tracks.map { it.relativePath })
        assertEquals(listOf("Opening", null, null), file.tracks.map { it.title })
        assertEquals(emptyList(), book.files.first { it.id == 11L }.tracks)
    }

    /**
     * The issue's case: a Scan after the Book's folder was renamed gives
     * every Track a new id, with the same audio, and the Download stays.
     */
    @Test
    fun aDownloadStaysWhenOnlyItsTracksIdsChange() = runTest {
        val store = store()
        assertEquals(listOf(10L), store.queueDownloads(listOf(10)))
        assertTrue(store.markDownloaded(10, 600))
        store.apply(CatalogFixture.page(listOf(book(tracks(listOf(201, 202, 203)))), cursor = 4))
        assertEquals(emptyList(), store.read(::replacedDownloads))
        assertEquals(listOf(201L, 202L, 203L), store.read { fileTracks(it, 10) }.map { it.id })
    }

    /** Tracks that change, even keeping the File's total size, replace it. */
    @Test
    fun aDownloadIsReplacedWhenItsTracksChange() = runTest {
        val store = store()
        store.queueDownloads(listOf(10))
        assertTrue(store.markDownloaded(10, 600))
        store.apply(CatalogFixture.page(listOf(book(tracks(listOf(101, 102, 103), sizes = listOf(150, 150, 300)))), cursor = 4))
        assertEquals(listOf(10L), store.read(::replacedDownloads))
        assertEquals(listOf(10L), store.requeueReplaced())
        assertEquals(emptyList(), store.read(::replacedDownloads), "queued at its new Tracks")
    }

    /**
     * A server that drops to protocol 1, as after a rollback, leaves out
     * Files of several Tracks, so their Downloads go with the rest that left
     * the catalog, but the log can say it's for the protocol. A single-Track
     * MP3 is still sent, so one gone left the library, as did anything else,
     * and one still listed that needs a newer app says so itself.
     */
    @Test
    fun aDownloadTheProtocolLeavesOutIsToldApart() = runTest {
        val withoutEither = """
            {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Lantern Road","sort_title":"Lantern Road",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],"files":[]}}
        """
        val severalTracks = tracks(listOf(101, 102, 103))
        // The Downloads that go when then arrives, and those of them the
        // protocol leaves out, speaking 1 and 2.
        suspend fun removed(file: String, then: String = withoutEither): Triple<List<Long>, List<Long>, List<Long>> {
            val store = CatalogFixture.store().apply {
                startOverIfNeeded()
                apply(CatalogFixture.page(listOf(library, file), cursor = 3))
            }
            store.queueDownloads(listOf(10, 11))
            assertTrue(store.markDownloaded(10, 600))
            assertTrue(store.markDownloaded(11, 3))
            store.apply(CatalogFixture.page(listOf(then), cursor = 4))
            return Triple(
                store.read(::orphanedDownloads).sorted(),
                store.read { protocolHiddenDownloads(it, speaks = 1) },
                store.read { protocolHiddenDownloads(it, speaks = AppProtocol.TRACKS) },
            )
        }
        assertEquals(Triple(listOf(10L, 11L), listOf(10L), emptyList()), removed(book(severalTracks, fileType = "m4b")), "an M4B of several Tracks")
        assertEquals(Triple(listOf(10L, 11L), listOf(10L), emptyList()), removed(book(severalTracks)), "an MP3 of several Tracks")
        assertEquals(
            Triple(listOf(10L, 11L), emptyList(), emptyList()),
            removed(book(tracks(listOf(101)))),
            "a single-Track MP3 left the library",
        )
        assertEquals(
            Triple(listOf(10L), emptyList(), emptyList()),
            removed(book(severalTracks), then = book(severalTracks, requires = """["something-new"]""")),
            "still listed, needing a newer app",
        )
    }

    /** A File that comes to require something this version doesn't know can't be queued, and its Download is removed. */
    @Test
    fun aFileRequiringSomethingUnknownLosesItsDownload() = runTest {
        val store = store()
        store.queueDownloads(listOf(10))
        assertTrue(store.markDownloaded(10, 600))
        assertEquals(emptyList(), store.read(::orphanedDownloads))
        store.apply(CatalogFixture.page(listOf(book(tracks(listOf(101, 102, 103)), requires = """["something-new"]""")), cursor = 4))
        assertEquals(listOf(10L), store.read(::orphanedDownloads))
        assertEquals(listOf(10L), store.read(::unsupportedDownloads), "still in the library, so the log says why it goes")
        store.deleteDownloads(listOf(10))
        assertEquals(emptyList(), store.queueDownloads(listOf(10)), "never downloaded")
        assertNull(store.read { listeningFile(it, 10) }, "never played")
        assertNull(store.read { audiobookFileId(it, 1) }, "the Book has nothing to listen to")
        assertEquals(listOf(11L), store.read { bookDownloads(it, 1) }.files.map { it.fileId }, "a Book's Download leaves it out")
        val detail = assertNotNull(store.read { book(it, 1) })
        assertEquals(listOf("something-new"), detail.files.first { it.id == 10L }.requires)
    }

    /**
     * Moving up to protocol 2 fetches the catalog again from the start, so
     * Files of several Tracks show up, and leaves Downloads, places, and the
     * journal as they are.
     */
    @Test
    fun movingUpAProtocolFetchesTheCatalogAgain() = runTest {
        val store = store()
        store.queueDownloads(listOf(11))
        store.recordPosition(10, seconds = 12.0, percentage = 0.2, at = nowSeconds(), atEnd = false, sitting = null)
        val pending = store.read(::pendingCount)
        assertTrue(pending > 0)

        assertFalse(store.useFeedProtocol(1), "the copy was fetched under protocol 1")
        assertEquals(3L, store.syncState().cursor)
        assertTrue(store.useFeedProtocol(2))
        assertEquals(0L, store.syncState().cursor)
        assertTrue(store.syncState().startingOver)
        assertFalse(store.useFeedProtocol(2), "only once")

        assertEquals(listOf(11L), store.read(::downloads).map { it.fileId })
        assertEquals(12.0, store.read { localPlace(it, 10) }?.seconds)
        assertEquals(pending, store.read(::pendingCount))
        assertNotNull(store.read { book(it, 1) }, "the copy stays on screen meanwhile")
    }

    /** A copy with nothing fetched yet has nothing to fetch again. */
    @Test
    fun aNewCopyIsntFetchedAgainForItsProtocol() = runTest {
        val store = CatalogFixture.store()
        assertFalse(store.useFeedProtocol(2))
        assertEquals(0L, store.syncState().cursor)
        assertFalse(store.useFeedProtocol(2))
    }

    /** A queued Download keeps the size it was queued at, and the tab says the catalog's, which is what the transfer counts against. */
    @Test
    fun aQueuedDownloadShowsTheCatalogsSize() = runTest {
        val store = store()
        store.queueDownloads(listOf(10))
        store.apply(CatalogFixture.page(listOf(book(tracks(listOf(101, 102, 103)), size = 5000)), cursor = 4))
        val stored = assertNotNull(store.read(::storedDownloads).firstOrNull { it.fileId == 10L })
        assertEquals(600L, stored.sizeBytes, "the size it was queued at")
        assertEquals(5000L, stored.fileSizeBytes)
    }

    /** An MP3 audiobook is an audiobook wherever the app asks. */
    @Test
    fun anMp3IsListenedTo() = runTest {
        val store = store()
        assertEquals(10L, store.read { audiobookFileId(it, 1) })
        assertEquals(1, store.read { listenProgress(it, 1, ownDeviceId = "me") }?.audiobookCount)
    }
}
