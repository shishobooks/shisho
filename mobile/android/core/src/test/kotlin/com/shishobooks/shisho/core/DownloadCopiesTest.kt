package com.shishobooks.shisho.core

import java.io.File
import java.nio.file.Files
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.job
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest

/**
 * Downloads of Files of several Tracks on the device: gathered a Track at a
 * time, and a Download only once every Track is there, as iOS's.
 */
class DownloadCopiesTest {
    private val folder = TempFiles.folder("downloads")
    private val store = CatalogFixture.store()
    private val copies = DownloadCopies(store, folder)

    private suspend fun apply(ids: List<Int>, sizes: List<Int> = listOf(1, 2, 3), cursor: Long, requires: String = "") {
        val tracks = ids.zip(sizes).withIndex().joinToString(",") { (index, track) ->
            """{"id":${track.first},"sort_order":${index + 1},"duration_seconds":${index + 1},"size_bytes":${track.second}}"""
        }
        val library = """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"""
        val book = CatalogFixture.bookWithFiles(
            1, """{"id":10,"file_type":"mp3","file_role":"main","size_bytes":${sizes.sum()},"tracks":[$tracks],"requires":[$requires]}""",
        )
        store.apply(CatalogFixture.page(listOf(library, book), cursor))
    }

    private suspend fun setUp() {
        store.startOverIfNeeded()
        apply(listOf(101, 102, 103), cursor = 2)
    }

    private fun track(sortOrder: Int, size: Int) = AudioTrack(id = 0, sortOrder = sortOrder.toLong(), duration = sortOrder.toDouble(), sizeBytes = size.toLong())

    private fun transferred(text: String): File = File.createTempFile("transferred", null, folder).apply { writeText(text) }

    private suspend fun publish(sortOrder: Int, text: String): DownloadCopies.Next =
        copies.publishTrack(10, TrackList.name(track(sortOrder, text.length)), transferred(text))

    private suspend fun missing(): List<Long> = (copies.next(10) as? DownloadCopies.Next.Tracks)?.missing?.map { it.id }.orEmpty()

    private suspend fun row() = store.read { download(it, 10) }

    /** A paused File of several Tracks carries on from the Tracks gathered, and a part only with its validator. */
    @Test
    fun whatAFileOfSeveralTracksCarriesOnFrom() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(2, "bb")
        assertEquals(DownloadCopies.Gathered(2, 6), copies.kept(10))
        val third = AudioTrack(103, 3, 3.0, 3)
        val part = copies.part(10, "mp3", third).apply {
            parentFile?.mkdirs()
            writeText("cc")
        }
        assertEquals(DownloadCopies.Gathered(2, 6), copies.kept(10), "a part without a validator starts over")
        assertEquals(0L, DownloadCopies.carriesOn(part, third), "nor does its transfer, which a resumed Track's progress starts from")
        ApiClient.validatorFile(part).writeText("etag")
        assertEquals(DownloadCopies.Gathered(4, 6), copies.kept(10))
        assertEquals(2L, DownloadCopies.carriesOn(part, third))
    }

    /** A Track's part, once kept, takes what it was fetched against with it, the last Track's too, which is put in place at once. */
    @Test
    fun aKeptTrackLeavesNoValidator() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        val last = copies.part(10, "mp3", AudioTrack(103, 3, 3.0, 3)).apply { writeText("ccc") }
        ApiClient.validatorFile(last).writeText("etag")
        assertEquals(DownloadCopies.Next.Placed, copies.publishTrack(10, TrackList.name(track(3, 3)), last))
        val placed = copies.location(10, "mp3")
        assertEquals(3, placed.listFiles().orEmpty().size, "only the Tracks: ${placed.list().orEmpty().toList()}")
    }

    @Test
    fun aDownloadIsCompleteOnlyWithEveryTrack() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        assertEquals(
            DownloadCopies.Next.Tracks(
                listOf(AudioTrack(101, 1, 1.0, 1), AudioTrack(102, 2, 2.0, 2), AudioTrack(103, 3, 3.0, 3)), DownloadCopies.Gathered(0, 6),
            ),
            copies.next(10),
        )
        assertEquals(
            DownloadCopies.Next.Tracks(listOf(AudioTrack(101, 1, 1.0, 1), AudioTrack(103, 3, 3.0, 3)), DownloadCopies.Gathered(2, 6)),
            publish(2, "bb"),
            "in whatever order they arrive",
        )
        assertFalse(copies.location(10, "mp3").exists(), "not a Download until every Track is here")
        assertEquals(DownloadState.Queued, row()?.state)

        // The same Track again, as after a transfer started over, changes nothing.
        publish(2, "bb")
        assertEquals(listOf(101L, 103L), missing())
        publish(3, "ccc")
        assertEquals(DownloadCopies.Next.Placed, publish(1, "a"))

        val placed = copies.location(10, "mp3")
        assertTrue(placed.isDirectory)
        assertEquals(listOf(1L, 2L, 3L), TrackList.stored(placed).map { it.first.sortOrder })
        assertEquals(DownloadState.Done, row()?.state)
        assertEquals(6L, row()?.sizeBytes, "the Tracks' total")
        assertFalse(copies.staging(10, "mp3").exists())
        assertEquals(emptyList(), store.read(::replacedDownloads))
    }

    /** A Track's transfer is the Track it's named for, so one that ends after a Scan gave every Track a new id is kept. */
    @Test
    fun aTrackIsKeptWhenItsIdChanged() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        apply(listOf(201, 202, 203), cursor = 3)
        publish(2, "bb")
        assertEquals(listOf(203L), missing(), "the Tracks gathered under their old ids are the same audio")
    }

    /** One the File doesn't have anymore isn't kept. */
    @Test
    fun aTrackThatLeftTheFileIsntKept() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        apply(listOf(101, 102, 104), sizes = listOf(1, 2, 4), cursor = 3)
        publish(3, "ccc")
        assertEquals(listOf(101L, 102L, 104L), missing())
    }

    /** Bytes other than the Track's, as when the server's Track changed after the transfer started, aren't kept. */
    @Test
    fun otherBytesThanTheTracksArentKept() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        assertFailsWith<DownloadCopies.StaleTracks> { copies.publishTrack(10, TrackList.name(track(2, 2)), transferred("bbbb")) }
        assertEquals(listOf(101L, 102L, 103L), missing())
    }

    /** A File that has several Tracks now takes none of a whole-File transfer, whose bytes are a zip of them. */
    @Test
    fun aWholeFileTransferIsntKeptForAFileOfTracks() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        var kept = false
        assertFalse(copies.publish(10, transferred("zip"), 6, "application/zip") { kept = true })
        assertFalse(kept)
        assertEquals(DownloadState.Queued, row()?.state)
    }

    /** An audiobook the catalog has as one file, served as a zip, gained Tracks since the last sync. */
    @Test
    fun aZipOfTracksIsntKeptAsAnAudiobook() = runTest {
        store.startOverIfNeeded()
        apply(listOf(101), sizes = listOf(3), cursor = 2)
        store.queueDownloads(listOf(10))
        var kept = false
        assertFailsWith<DownloadCopies.StaleTracks> { copies.publish(10, transferred("zip"), 3, "application/zip") { kept = true } }
        assertFalse(kept)
        assertEquals(DownloadState.Queued, row()?.state)
    }

    @Test
    fun aZipIsTracksOnlyForAnAudiobook() {
        assertTrue(DownloadCopies.isTrackZip("mp3", "application/zip"))
        assertTrue(DownloadCopies.isTrackZip("m4b", "application/zip; charset=binary"))
        assertFalse(DownloadCopies.isTrackZip("mp3", "audio/mpeg"))
        assertFalse(DownloadCopies.isTrackZip("cbz", "application/zip"), "a CBZ is a zip")
        assertFalse(DownloadCopies.isTrackZip("mp3", null))
    }

    /** A File of one Track downloads whole, at the File's route, as it always has. */
    @Test
    fun aFileOfOneDownloadCopiesWhole() = runTest {
        store.startOverIfNeeded()
        apply(listOf(101), sizes = listOf(3), cursor = 2)
        store.queueDownloads(listOf(10))
        assertEquals(DownloadCopies.Next.Whole, copies.next(10))
        assertTrue(copies.publish(10, transferred("abc"), 3, "audio/mpeg"))
        assertEquals("abc", copies.location(10, "mp3").readText())
    }

    /** A Download of several Tracks whose File is one file now, as after a Scan, is replaced by the whole File. */
    @Test
    fun aFolderOfTracksIsReplacedByTheWholeFile() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        assertEquals(DownloadCopies.Next.Placed, publish(3, "ccc"))

        apply(listOf(105), sizes = listOf(3), cursor = 3)
        assertEquals(listOf(10L), store.requeueReplaced())
        assertEquals(DownloadCopies.Next.Whole, copies.next(10))
        assertTrue(copies.publish(10, transferred("xyz"), 3, "audio/mpeg"))
        assertEquals("xyz", copies.location(10, "mp3").readText())
        assertEquals(DownloadState.Done, row()?.state)
        assertEquals(emptyList(), folder.listFiles().orEmpty().filter { it.name.endsWith(".replaced") }, "the old copy is gone")
    }

    /** A Download of several Tracks still on its way when its File became one file is of that file, which a sync doesn't replace again. */
    @Test
    fun aQueuedFolderThatBecameOneFileKeepsTheFilesTracks() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        apply(listOf(105), sizes = listOf(3), cursor = 3)
        assertEquals(DownloadCopies.Next.Whole, copies.next(10))
        assertTrue(copies.publish(10, transferred("xyz"), 3, "audio/mpeg"))
        assertEquals(emptyList(), store.read(::replacedDownloads))
    }

    /** A file replacing a file keeps the old one aside until its write commits, and puts it back when it doesn't. */
    @Test
    fun aFileThatIsntRecordedPutsBackTheOneItReplaced() = runTest {
        store.startOverIfNeeded()
        apply(listOf(101), sizes = listOf(3), cursor = 2)
        store.queueDownloads(listOf(10))
        assertTrue(copies.publish(10, transferred("abc"), 3, "audio/mpeg"))
        apply(listOf(101), sizes = listOf(4), cursor = 3)
        assertEquals(listOf(10L), store.requeueReplaced())
        assertFailsWith<IllegalStateException> { copies.publish(10, transferred("abcd"), 4, "audio/mpeg") { error("disk full") } }
        assertEquals("abc", copies.location(10, "mp3").readText())
        assertEquals(emptyList(), folder.listFiles().orEmpty().filter { it.name.endsWith(".replaced") })
    }

    /** A copy put in place stays once its write commits, even when the transfer is stopped as the write returns. */
    @Test
    fun aCommittedCopyStaysWhenItsTransferIsStopped() = runTest {
        store.startOverIfNeeded()
        apply(listOf(101), sizes = listOf(3), cursor = 2)
        store.queueDownloads(listOf(10))
        launch(Dispatchers.IO) {
            val transfer = coroutineContext.job
            copies.publish(10, transferred("abc"), 3, "audio/mpeg") { transfer.cancel() }
        }.join()
        assertEquals(DownloadState.Done, row()?.state)
        assertEquals("abc", copies.location(10, "mp3").readText())
    }

    /** A File that requires something this version doesn't know (ADR 0037) isn't downloaded, even when its Download was already on its way. */
    @Test
    fun aDownloadStopsWhenItsFileRequiresSomethingUnknown() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        apply(listOf(101, 102, 103), cursor = 3, requires = "\"something-new\"")
        assertEquals(DownloadCopies.Next.Nothing, copies.next(10))
        assertEquals(emptyList(), store.read(::transferable), "the worker doesn't start it again")
        val arrived = transferred("bb")
        assertEquals(DownloadCopies.Next.Nothing, copies.publishTrack(10, TrackList.name(track(2, 2)), arrived))
        assertTrue(arrived.exists(), "a Track that arrives meanwhile isn't kept")
        assertFalse(copies.staging(10, "mp3").resolve(TrackList.fileName(track(2, 2), "mp3")).exists())
        assertFalse(copies.location(10, "mp3").exists())

        apply(listOf(101), sizes = listOf(3), cursor = 4, requires = "\"something-new\"")
        assertFalse(copies.publish(10, transferred("abc"), 3, "audio/mpeg"))
    }

    /** A File whose Tracks changed downloads again, keeping the Tracks that didn't change, and its old copy plays until the new one is in place. */
    @Test
    fun aReplacedDownloadKeepsTheTracksThatDidntChange() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        assertEquals(DownloadCopies.Next.Placed, publish(3, "ccc"))

        apply(listOf(101, 102, 104), sizes = listOf(1, 2, 4), cursor = 3)
        assertEquals(listOf(10L), store.requeueReplaced())
        assertTrue(copies.location(10, "mp3").isDirectory, "the old copy plays meanwhile")
        assertEquals(listOf(104L), missing(), "only the Track that changed downloads")
        assertEquals(DownloadCopies.Next.Placed, publish(3, "dddd"))

        val placed = copies.location(10, "mp3")
        assertEquals(listOf(1L, 2L, 4L), TrackList.stored(placed).map { it.first.sizeBytes })
        assertEquals("a", TrackList.stored(placed)[0].second.readText())
        assertEquals(DownloadState.Done, row()?.state)
        assertFalse(row()?.replacing ?: true)
        assertEquals(emptyList(), folder.listFiles().orEmpty().filter { it.name.endsWith(".replaced") }, "the old copy is gone")
    }

    /**
     * A Track that didn't change is copied from the old copy, never linked:
     * Android refuses an app's hard links, so a link would fail on a phone
     * and every Track would download again.
     */
    @Test
    fun aTrackThatDidntChangeIsCopiedNotLinked() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        publish(3, "ccc")

        apply(listOf(101, 102, 104), sizes = listOf(1, 2, 4), cursor = 3)
        store.requeueReplaced()
        assertEquals(listOf(104L), missing())
        val name = TrackList.fileName(track(1, 1), "mp3")
        val old = copies.location(10, "mp3").resolve(name)
        val staged = copies.staging(10, "mp3").resolve(name)
        assertEquals("a", staged.readText())
        assertFalse(Files.isSameFile(old.toPath(), staged.toPath()), "a copy of its own, not a link")
        assertEquals(emptyList(), copies.staging(10, "mp3").listFiles().orEmpty().map { it.name }.filter { it.endsWith(".copy") })
    }

    /**
     * The catalog can change again while a replaced Download gathers: a
     * Track it gets back from the old copy comes from there, not the server,
     * whichever Track arrived last.
     */
    @Test
    fun aTrackBackInTheCatalogMidReplacementComesFromTheOldCopy() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        publish(3, "ccc")

        apply(listOf(101, 104, 105), sizes = listOf(1, 4, 5), cursor = 3)
        store.requeueReplaced()
        assertEquals(listOf(104L, 105L), missing())
        // The third Track goes back to what the old copy holds.
        apply(listOf(101, 104, 103), sizes = listOf(1, 4, 3), cursor = 4)
        assertEquals(DownloadCopies.Next.Placed, publish(2, "dddd"), "nothing more to download")
        assertEquals(listOf("a", "dddd", "ccc"), TrackList.stored(copies.location(10, "mp3")).map { it.second.readText() })
    }

    /** A Track's transfer that stopped partway carries on from its part, which the gathering keeps. */
    @Test
    fun aTracksPartIsKeptWhileItsTrackIsWanted() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        val wanted = AudioTrack(103, 3, 3.0, 3)
        val part = copies.part(10, "mp3", wanted)
        part.parentFile.mkdirs()
        part.writeText("c")
        ApiClient.validatorFile(part).writeText("etag")
        val stray = copies.staging(10, "mp3").resolve(TrackList.fileName(track(4, 9), "mp3") + ".part").apply { writeText("x") }
        assertEquals(listOf(101L, 102L, 103L), missing())
        assertTrue(part.exists())
        assertTrue(ApiClient.validatorFile(part).exists())
        assertFalse(stray.exists(), "a part of a Track the File doesn't have goes")
    }

    /**
     * A finished Download of several Tracks that lost one, or holds one cut
     * short, would play the rest closed up, every time after it wrong: it
     * downloads again, only what's gone.
     */
    @Test
    fun aDownloadMissingATrackIsIncomplete() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        publish(2, "bb")
        assertEquals(DownloadCopies.Next.Placed, publish(3, "ccc"))
        assertEquals(emptyList(), copies.incomplete())

        val (first, second, third) = TrackList.stored(copies.location(10, "mp3")).map { it.second }
        third.writeText("c")
        assertEquals(listOf(10L), copies.incomplete(), "a Track cut short")
        second.delete()
        assertEquals(listOf(10L), copies.incomplete(), "a Track gone")

        store.requeueDownloads(listOf(10))
        assertEquals(listOf(102L, 103L), missing(), "the Tracks still whole are kept")
        assertEquals("a", first.readText())
    }

    @Test
    fun deletingADownloadDeletesItsTracks() = runTest {
        setUp()
        store.queueDownloads(listOf(10))
        publish(1, "a")
        assertTrue(copies.staging(10, "mp3").exists())
        copies.delete(10, "mp3")
        assertFalse(copies.staging(10, "mp3").exists())
        publish(2, "bb")
        publish(3, "ccc")
        assertEquals(DownloadCopies.Next.Placed, publish(1, "a"))
        copies.delete(10, "mp3")
        assertFalse(copies.location(10, "mp3").exists())
    }
}
