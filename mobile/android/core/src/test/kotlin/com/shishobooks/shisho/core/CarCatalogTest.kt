package com.shishobooks.shisho.core

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * What Android Auto lists, read from the account's database so it works
 * with no phone screen and no connection: Continue Listening (the
 * audiobooks partway through), Downloads, and Libraries. The same lists as
 * CarPlay's (`CarPlayCatalogTests`).
 */
class CarCatalogTest {
    /** Every audiobook in the fixtures is this long. */
    private val duration = 1000.0

    private fun library(id: Int, name: String) =
        """{"kind":"library","id":$id,"library_id":$id,"library":{"id":$id,"name":"$name","cover_aspect_ratio":"book"}}"""

    private fun book(id: Int, title: String, library: Int = 1, files: List<Triple<Int, String, String>>, cover: String = ""): String {
        val fileJson = files.joinToString(",") { (fileId, type, role) ->
            val version = if (fileId == 21) cover else ""
            val length = if (type == "m4b") ""","audiobook_duration_seconds":$duration""" else ""
            """{"id":$fileId,"file_type":"$type","file_role":"$role","size_bytes":100,"display_name":"File $fileId","cover_version":"$version"$length}"""
        }
        return """
            {"kind":"book","id":$id,"library_id":$library,"book":{"id":$id,"library_id":$library,"title":"$title","sort_title":"$title",
             "created_at":"2026-01-0${id}T00:00:00Z","authors":[{"person_id":1,"name":"Author $id","sort_name":"Author $id"}],
             "series":[],"genres":[],"tags":[],"files":[$fileJson],"cover_version":"$id-1"}}
        """
    }

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                listOf(
                    library(1, "Fiction"), library(2, "Comics"),
                    book(1, "Dune", files = listOf(Triple(10, "m4b", "main"), Triple(11, "epub", "main"))),
                    book(2, "Hyperion", files = listOf(Triple(20, "m4b", "main"), Triple(21, "m4b", "main")), cover = "f21"),
                    book(3, "Foundation", files = listOf(Triple(30, "m4b", "main"))),
                    book(4, "Neuromancer", files = listOf(Triple(40, "epub", "main"), Triple(41, "m4b", "supplement"))),
                    book(5, "Saga", library = 2, files = listOf(Triple(50, "cbz", "main"))),
                ),
                cursor = 5,
            ),
        )
    }

    /** Another device's place, from the feed. */
    private suspend fun CatalogStore.serverPlace(fileId: Int, percentage: Double, at: String) = apply(
        CatalogFixture.page(
            """{"entries":[{"kind":"reading_position","id":$fileId,"reading_position":{"file_id":$fileId,"seconds":${percentage * duration},
              "percentage":$percentage,"occurred_at":"$at","source":"web_reader"}}],"cursor":6}""",
        ),
    )

    private suspend fun CatalogStore.readThrough(id: Int, book: Int, outcome: String, paused: Boolean = false) = apply(
        CatalogFixture.page(
            """{"entries":[{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":$book,"outcome":"$outcome","paused":$paused}}],"cursor":7}""",
        ),
    )

    /** This device's place, waiting to be sent. */
    private suspend fun CatalogStore.listen(fileId: Int, percentage: Double, at: Double) =
        recordPosition(fileId.toLong(), percentage * duration, percentage, at, percentage >= 1, null)

    private suspend fun CatalogStore.continueListening(limit: Int = 50) = read { CarCatalog.continueListening(it, limit, "phone") }

    @Test
    fun continueListeningIsTheAudiobooksStartedAndNotFinishedNewestFirst() = runTest {
        val store = store()
        assertEquals(emptyList(), store.continueListening(), "nothing listened to yet")

        store.serverPlace(30, 0.5, "2026-01-01T00:00:00Z")
        store.listen(10, 0.25, 1_800_000_000.0)
        // An ebook's place and a supplement's aren't listening.
        store.listen(11, 0.5, 1_800_000_100.0)
        store.listen(41, 0.5, 1_800_000_100.0)

        val listed = store.continueListening()
        assertEquals(listOf(10L, 30L), listed.map { it.fileId }, "this device's newer place first")
        assertEquals(
            CarAudiobook(fileId = 10, bookId = 1, title = "Dune", authors = "Author 1", label = null, coverVersion = "", progress = 0.25),
            listed.first(), "no cover of its own: never its Book's, which can be an ebook's",
        )
        assertEquals(0.5, listed.last().progress, "the server's place, with none on this device")
        assertEquals(listOf(10L), store.continueListening(1).map { it.fileId })
        assertEquals(emptyList(), store.continueListening(0))

        store.listen(10, 0.9995, 1_800_000_300.0)
        assertEquals(listOf(30L), store.continueListening().map { it.fileId }, "where playing starts over is the end")
    }

    /** A Book with several audiobooks lists each, told apart by its label, with its own cover. */
    @Test
    fun continueListeningListsEachOfABooksAudiobooks() = runTest {
        val store = store()
        store.listen(20, 0.1, 1_800_000_000.0)
        store.listen(21, 0.4, 1_800_000_100.0)
        val listed = store.continueListening()
        assertEquals(listOf(21L, 20L), listed.map { it.fileId })
        assertEquals(listOf<String?>("File 21", "File 20"), listed.map { it.label })
        assertEquals(listOf("f21", ""), listed.map { it.coverVersion })
    }

    /** Each audiobook is where the player would open it: this device's own place while it waits to be sent. */
    @Test
    fun continueListeningIsWhereThePlayerWouldOpen() = runTest {
        val store = store()
        store.listen(30, 0.2, 1_700_000_000.0)
        store.serverPlace(30, 1.0, "2026-06-01T00:00:00Z")
        assertEquals(listOf<Double?>(0.2), store.continueListening().map { it.progress }, "this device's place, not yet sent")

        // Sent: the other device's place, at the end, is newer.
        store.write { it.execute("DELETE FROM journal") }
        assertEquals(emptyList(), store.continueListening())
    }

    @Test
    fun continueListeningLeavesOutBooksNotBeingListenedTo() = runTest {
        val store = store()
        for (fileId in listOf(10, 20, 30)) store.listen(fileId, 0.3, 1_800_000_000.0)
        store.readThrough(1, book = 1, outcome = "finished")
        store.readThrough(3, book = 3, outcome = "underway", paused = true)
        store.readThrough(2, book = 2, outcome = "underway")
        assertEquals(listOf(2L), store.continueListening().map { it.bookId }, "not a Book read, nor one paused")
        store.readThrough(2, book = 2, outcome = "abandoned")
        assertEquals(emptyList(), store.continueListening(), "nor one given up on")
    }

    @Test
    fun downloadsAreTheAudiobooksOnThePhoneNewestFirst() = runTest {
        val store = store()
        assertEquals(listOf(10L, 11L), store.queueDownloads(listOf(10, 11), 1_800_000_000.0))
        assertEquals(listOf(30L), store.queueDownloads(listOf(30), 1_800_000_100.0))
        assertEquals(emptyList(), store.read(CarCatalog::downloadedAudiobooks), "none has arrived yet")

        for (fileId in listOf(10L, 11L, 30L)) assertTrue(store.markDownloaded(fileId, 100))
        store.listen(30, 0.3, nowSeconds())
        var listed = store.read(CarCatalog::downloadedAudiobooks)
        assertEquals(listOf(30L, 10L), listed.map { it.fileId }, "only audiobooks, the newest Download first")
        assertEquals(0.3, listed.first().progress)
        assertNull(listed.last().progress, "never started")

        // A downloaded supplement is audio too, named so it isn't taken for
        // its Book's audiobook.
        assertEquals(listOf(41L), store.queueDownloads(listOf(41), 1_800_000_200.0))
        assertTrue(store.markDownloaded(41, 100))
        listed = store.read(CarCatalog::downloadedAudiobooks)
        assertEquals(listOf(41L, 30L, 10L), listed.map { it.fileId })
        assertEquals("File 41", listed.first().label)

        // One being replaced plays the copy it has meanwhile.
        store.write { it.execute("UPDATE downloads SET state = 'queued', replacing = 1 WHERE file_id = 30") }
        assertEquals(listOf(41L, 30L, 10L), store.read(CarCatalog::downloadedAudiobooks).map { it.fileId })
    }

    /** Libraries lists the Libraries with audiobooks, or the only one's audiobooks. */
    @Test
    fun librariesListsLibrariesOrTheOnlyOnesAudiobooks() = runTest {
        val store = store()
        assertEquals(listOf(LibrarySummary(1, "Fiction")), store.read(CarCatalog::audiobookLibraries))
        fun List<CarRow>.files() = mapNotNull { (it as? CarRow.Audiobook)?.audiobook?.fileId }
        assertEquals(listOf(30L, 20L, 21L, 10L), store.read { CarCatalog.libraries(it) { null } }.files(), "the only Library's audiobooks, in its order")
        assertEquals(listOf(10L, 30L, 20L, 21L), store.read { CarCatalog.libraries(it) { "title:asc" } }.files(), "in the order picked on the phone")

        store.apply(CatalogFixture.page(listOf(library(3, "Audio"), book(6, "Anathem", library = 3, files = listOf(Triple(60, "m4b", "main")))), cursor = 8))
        assertEquals(
            listOf(CarRow.Library(LibrarySummary(3, "Audio")), CarRow.Library(LibrarySummary(1, "Fiction"))),
            store.read { CarCatalog.libraries(it) { null } },
        )
    }

    /** A Library lists every audiobook of its Books, in its order, and a Book without one not at all. */
    @Test
    fun aLibraryListsEachAudiobookInItsOrder() = runTest {
        val store = store()
        store.listen(21, 0.4, 1_800_000_100.0)
        val listed = store.read { CarCatalog.audiobooks(it, 1) }
        // Newest first, as the Library is sorted with no saved sort; a
        // supplement alone doesn't make a Book an audiobook.
        assertEquals(listOf("Foundation", "Hyperion", "Hyperion", "Dune"), listed.map { it.title })
        assertEquals(listOf(30L, 20L, 21L, 10L), listed.map { it.fileId })
        assertEquals(listOf(null, "File 20", "File 21", null), listed.map { it.label })
        assertEquals(0.4, listed[2].progress)
        assertNull(listed[1].progress)

        assertEquals(listOf("Dune", "Foundation", "Hyperion", "Hyperion"), store.read { CarCatalog.audiobooks(it, 1, "title:asc") }.map { it.title })
        assertEquals(emptyList(), store.read { CarCatalog.audiobooks(it, 2) })
    }

    /** "Play Hyperion on Shisho": the audiobook a spoken title names, the one its Book's Listen button plays. */
    @Test
    fun aSpokenTitlePicksItsAudiobook() = runTest {
        val store = store()
        suspend fun spoken(query: String) = store.read { CarCatalog.spoken(it, query) }?.fileId
        assertEquals(10L, spoken("dune"))
        assertEquals(20L, spoken("Hyperion"), "its first audiobook, with neither listened to")
        store.listen(21, 0.4, 1_800_000_100.0)
        assertEquals(21L, spoken("hyperion"), "the one listened to last")
        assertNull(spoken("Saga"), "a Book with no audiobook")
        assertNull(spoken("Neuromancer"), "a supplement alone isn't its Book's audiobook")
        assertNull(spoken("  "))
    }

    /** A row the car was given can be asked for again, wherever it was listed. */
    @Test
    fun anAudiobookIsFoundByItsFile() = runTest {
        val store = store()
        suspend fun audiobook(fileId: Long) = store.read { CarCatalog.audiobook(it, fileId) }
        assertEquals(
            CarAudiobook(fileId = 21, bookId = 2, title = "Hyperion", authors = "Author 2", label = "File 21", coverVersion = "f21", progress = null),
            audiobook(21), "never listened to, nor downloaded",
        )
        store.listen(21, 0.4, 1_800_000_100.0)
        assertEquals(0.4, audiobook(21)?.progress)
        assertEquals("File 41", audiobook(41)?.label, "a supplement")
        assertNull(audiobook(11), "an ebook")
        assertNull(audiobook(99), "gone")
    }

    @Test
    fun aLibraryIsFoundByItsId() = runTest {
        val store = store()
        assertEquals(LibrarySummary(1, "Fiction"), store.read { CarCatalog.library(it, 1) })
        assertNull(store.read { CarCatalog.library(it, 2) }, "no audiobooks")
        assertNull(store.read { CarCatalog.library(it, 9) })
    }
}
