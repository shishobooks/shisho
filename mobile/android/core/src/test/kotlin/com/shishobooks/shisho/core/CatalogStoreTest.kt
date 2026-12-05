package com.shishobooks.shisho.core

import com.shishobooks.shisho.core.CatalogFixture.library
import com.shishobooks.shisho.core.CatalogFixture.page
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CatalogStoreTest {
    private fun book(id: Int, title: String, added: String = "2026-01-01T00:00:00Z") = """
        {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"$title","sort_title":"$title","created_at":"$added",
         "authors":[{"person_id":1,"name":"Ann Author","sort_name":"Author, Ann"}],"files":[{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":10,"display_name":"$title.epub"}],"cover_version":"$id-1"}}
    """

    private val fiction = library(1, "Fiction")
    private suspend fun CatalogStore.ids(library: Long? = null) = read { books(it, library) }.map { it.id }

    /** A queued write that fails says so to its caller, and the writes after it still land. */
    @Test
    fun aFailedQueuedWriteIsReportedAndTheNextStillLands() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        val failures = mutableListOf<Throwable>()
        store.writeQueued({ failures += it }) { db -> db.execute("INSERT INTO no_such_table VALUES (1)") }
        store.writeQueued({ failures += it }) { db -> db.execute("UPDATE sync_state SET first_copy_finished = 1 WHERE id = 1") }
        store.settleQueued()
        assertEquals(1, failures.size)
        assertTrue(store.takeFirstCopyFinished())
    }

    @Test
    fun appliesCreatesUpdatesAndDeletes() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction, book(1, "Dune"), book(2, "Emma")), 3))
        assertEquals(listOf("Dune", "Emma"), store.read { books(it, null) }.map { it.title })
        assertEquals(3, store.syncState().cursor)

        store.apply(page(listOf(book(1, "Anathem"), """{"kind":"book","id":2,"deleted":true,"library_id":1}"""), 5))
        assertEquals(listOf("Anathem"), store.read { books(it, null) }.map { it.title })
        val detail = assertNotNull(store.read { book(it, 1) })
        assertEquals(listOf("Ann Author"), detail.authors.map { it.name })
        assertEquals(listOf("epub"), detail.files.map { it.fileType })
        assertEquals(listOf("Anathem.epub"), detail.files.map { it.displayName })
        assertNull(store.read { book(it, 2) })
    }

    /**
     * A File moved from Book 2 into Book 1 arrives in Book 1's document
     * before Book 2's, which still lists it until its own entry comes.
     */
    @Test
    fun aFileMovedBetweenBooks() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction, book(1, "Dune"), book(2, "Emma")), 3))
        val moved = """
            {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Dune","sort_title":"Dune",
             "files":[{"id":10,"file_type":"epub","file_role":"main","size_bytes":10},{"id":20,"file_type":"epub","file_role":"main","size_bytes":10}],"cover_version":"1-1"}}
        """
        store.apply(page(listOf(moved, """{"kind":"book","id":2,"deleted":true,"library_id":1}"""), 5))
        assertEquals(listOf(10L, 20L), store.read { book(it, 1) }?.files?.map { it.id })
    }

    /** How far the server's deletions had expired is kept with the cursor, for the next request to send back. */
    @Test
    fun keepsTheExpiryWithTheCursor() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page("""{"entries":[$fiction],"cursor":2,"expired_through":7}"""))
        assertEquals(2, store.syncState().cursor)
        assertEquals(7, store.syncState().expiredThrough)
        assertNotNull(store.syncState().lastSyncedAt)
        Unit
    }

    /**
     * A page applies only on top of the cursor it was asked for. A sync that
     * was stopped and whose answer came late can't rewind a newer one.
     */
    @Test
    fun aPageFromAnOlderCursorIsDropped() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        assertTrue(store.apply(page(listOf(fiction), 2), after = 0))
        assertTrue(store.apply(page(listOf(book(1, "Dune")), 4), after = 2))
        assertFalse(store.apply(page(listOf(book(2, "Emma")), 3), after = 2))
        assertEquals(4, store.syncState().cursor)
        assertEquals(listOf(1L), store.ids())
    }

    @Test
    fun ignoresKindsItDoesntKnow() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf("""{"kind":"highlight","id":9}""", """{"kind":"bookmark","id":9,"bookmark":{"seconds":3}}""", book(1, "Dune")), 2))
        assertEquals(listOf(1L), store.ids())
        assertEquals(2, store.syncState().cursor)
    }

    @Test
    fun aDeletedLibraryTakesItsBooks() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction, book(1, "Dune")), 2))
        store.apply(page(listOf("""{"kind":"library","id":1,"deleted":true,"library_id":1}"""), 3))
        assertEquals(emptyList(), store.ids())
        assertEquals(emptyList(), store.read(::libraries))
    }

    @Test
    fun startingOverKeepsTheCopyUntilTheDownloadFinishes() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction, book(1, "Dune"), book(2, "Emma")), 3))
        assertFalse(store.syncState().startingOver)

        store.startOverIfNeeded(serverSaidSo = true)
        assertEquals(0, store.syncState().cursor)
        store.apply(page(listOf(fiction, book(1, "Dune")), 8, hasMore = true))
        // Book 2 wasn't sent yet, and stays on screen meanwhile.
        assertEquals(listOf(1L, 2L), store.ids())
        store.apply(page(emptyList(), 9))
        // The download is done: Book 2 wasn't in it, so it was deleted while
        // the cursor was too old to say so.
        assertEquals(listOf(1L), store.ids())
        assertEquals(emptyList(), store.read { search(it, "Emma") }.books)
        assertFalse(store.syncState().startingOver)
    }

    /**
     * All Libraries sorts by the default Library's saved sort, the one the
     * user opens on, and only by a sort every Library shares without one. A
     * default the copy doesn't have, as a Library lost, counts as none.
     */
    @Test
    fun allLibrariesSortsByTheDefaultLibrarysSavedSort() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Fiction", sort = "title:asc"), library(2, "Comics")), 2))
        assertEquals("", store.read { savedSort(it, null) }, "the Libraries' sorts differ")
        assertNull(store.read(::defaultLibrary))

        store.apply(page("""{"entries":[],"cursor":3,"default_library_id":1}"""))
        assertEquals(1, store.read(::defaultLibrary))
        assertEquals("title:asc", store.read { savedSort(it, null) })

        store.apply(page("""{"entries":[],"cursor":4,"default_library_id":9}"""))
        assertNull(store.read(::defaultLibrary))
        assertEquals("", store.read { savedSort(it, null) })
    }

    /**
     * The first copy of a library is still downloading until its last page. A
     * download started over keeps the copy before it on screen, so it isn't
     * the first.
     */
    @Test
    fun theFirstCopyIsDownloadingUntilItsLastPage() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        assertTrue(store.read(::downloadingFirstCopy), "nothing has arrived yet")
        store.apply(page(listOf(fiction, book(1, "Dune")), 2, hasMore = true))
        assertTrue(store.read(::downloadingFirstCopy))
        store.apply(page(listOf(book(2, "Emma")), 3))
        assertFalse(store.read(::downloadingFirstCopy))

        store.startOverIfNeeded(serverSaidSo = true)
        assertFalse(store.read(::downloadingFirstCopy), "the copy before it is still on screen")
        store.apply(page(listOf(fiction, book(1, "Dune"), book(2, "Emma")), 8, hasMore = true))
        assertFalse(store.read(::downloadingFirstCopy))
    }

    /** The first copy finishing is kept until asked, and a download started over isn't a first copy. */
    @Test
    fun theFirstCopyFinishingIsKeptUntilAsked() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction), 1, hasMore = true))
        assertFalse(store.takeFirstCopyFinished(), "not yet")
        store.apply(page(listOf(book(1, "Dune")), 2))
        assertTrue(store.takeFirstCopyFinished())
        assertFalse(store.takeFirstCopyFinished(), "asking clears it")

        store.startOverIfNeeded(serverSaidSo = true)
        store.apply(page(listOf(fiction, book(1, "Dune")), 4))
        assertFalse(store.takeFirstCopyFinished())
    }

    /** A first copy started again partway is still the first copy. */
    @Test
    fun aFirstCopyStartedAgainIsStillTheFirst() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction, book(1, "Dune")), 2, hasMore = true))
        store.startOverIfNeeded(serverSaidSo = true)
        assertTrue(store.read(::downloadingFirstCopy))
    }

    /**
     * Newest first, as the web app's Library sorts by default, with ties in
     * id order. Go writes fractional seconds only when there are any.
     */
    @Test
    fun booksAreNewestFirst() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(
            page(
                listOf(
                    fiction,
                    book(1, "Oldest", added = "2024-05-01T10:00:00Z"),
                    book(2, "Newest", added = "2026-02-03T04:05:06.5Z"),
                    book(3, "Same second, later", added = "2026-02-03T04:05:06.75Z"),
                    book(4, "Tie", added = "2025-01-01T00:00:00Z"),
                    book(5, "Tie too", added = "2025-01-01T00:00:00Z"),
                ),
                6,
            ),
        )
        assertEquals(listOf(3L, 2, 4, 5, 1), store.ids())
    }

    private class SortFile(val id: Int, val released: String? = null, val pages: Int? = null, val words: Int? = null)

    /** A Book in Library 2 with what each sort reads. */
    private fun sortable(
        id: Int, title: String, author: String? = null, series: Triple<String, Double?, Double?>? = null,
        files: List<SortFile> = emptyList(), added: String = "2026-01-01T00:00:00Z",
    ): String {
        val authors = author?.let { """[{"person_id":1,"name":"$it","sort_name":"$it"}]""" } ?: "[]"
        val seriesJson = series?.let { (name, number, end) -> """[{"series_id":1,"name":"$name","sort_name":"$name","number":$number,"number_end":$end}]""" } ?: "[]"
        val filesJson = files.joinToString(",") {
            """{"id":${it.id},"file_type":"epub","file_role":"main","size_bytes":1,"release_date":${it.released?.let { date -> "\"$date\"" }},"page_count":${it.pages},"word_count":${it.words}}"""
        }
        return """{"kind":"book","id":$id,"library_id":2,"book":{"id":$id,"library_id":2,"title":"$title","sort_title":"$title","created_at":"$added","authors":$authors,"series":$seriesJson,"files":[$filesJson],"cover_version":""}}"""
    }

    private suspend fun sorted(spec: String, books: List<String>): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(page(listOf(library(2, "Sorted", sort = spec)) + books, 99))
    }

    /** The order of books in a fresh copy whose Library has spec. */
    private suspend fun order(spec: String, vararg books: String): List<Int> = sorted(spec, books.toList()).ids(2).map { it.toInt() }

    /**
     * A Library sorts by the user's saved sort, as the server does
     * (pkg/sortspec/sql.go): missing values last in either direction, and the
     * Book's id after every level.
     */
    @Test
    fun aLibrarySortsByTheSavedSort() = runBlocking {
        // Title: byte order, as the server compares, so "Zed" before "apple".
        assertEquals(listOf(3, 2, 1), order("title:asc", sortable(1, "apple"), sortable(2, "Zed"), sortable(3, "Mid")))
        // Author: the first author's sort name; no author is last both ways.
        val byAuthor = arrayOf(sortable(1, "a", author = "Brown"), sortable(2, "b"), sortable(3, "c", author = "Adams"))
        assertEquals(listOf(1, 3, 2), order("author:desc", *byAuthor))
        assertEquals(listOf(3, 1, 2), order("author:asc", *byAuthor))
        // Series: name, then singles before ranges, then number, then the
        // range's end.
        assertEquals(
            listOf(4, 3, 1, 2, 5),
            order(
                "series:asc",
                sortable(1, "a", series = Triple("Dune", 2.0, null)), sortable(2, "b", series = Triple("Dune", 1.0, 3.0)),
                sortable(3, "c", series = Triple("Dune", 1.0, null)), sortable(4, "d", series = Triple("Alpha", 9.0, null)), sortable(5, "e"),
            ),
        )
        // Release date: the newest File's, or the newest File that has one.
        assertEquals(
            listOf(1, 2, 3),
            order(
                "date_released:desc",
                sortable(1, "a", files = listOf(SortFile(10, released = "1990-01-01T00:00:00Z"), SortFile(11))),
                sortable(2, "b", files = listOf(SortFile(20, released = "2000-01-01T00:00:00Z"), SortFile(21, released = "1980-01-01T00:00:00Z"))),
                sortable(3, "c", files = listOf(SortFile(30))),
            ),
        )
        // Several levels, then the id.
        assertEquals(
            listOf(3, 4, 2, 1),
            order(
                "page_count:asc,title:desc",
                sortable(1, "a", files = listOf(SortFile(10, pages = 100))), sortable(2, "b", files = listOf(SortFile(20, pages = 100))),
                sortable(3, "c", files = listOf(SortFile(30, pages = 50))), sortable(4, "c", files = listOf(SortFile(40, pages = 50))),
            ),
        )
        // Word count: the newest File's, as page count is.
        assertEquals(
            listOf(2, 1, 3),
            order(
                "word_count:desc",
                sortable(1, "a", files = listOf(SortFile(10, words = 80_000))), sortable(2, "b", files = listOf(SortFile(20, words = 120_000))),
                sortable(3, "c", files = listOf(SortFile(30))),
            ),
        )
    }

    private val undated = listOf(
        sortable(1, "b", added = "2024-01-01T00:00:00Z"), sortable(2, "a", added = "2026-01-01T00:00:00Z"), sortable(3, "c", added = "2025-01-01T00:00:00Z"),
    )

    /** All Libraries together sort by their saved sort when they share one, and newest first when they differ. */
    @Test
    fun allLibrariesShareASortOnlyWhenTheyAgree() = runBlocking {
        val store = sorted("title:asc", undated)
        assertEquals(listOf(2L, 1, 3), store.ids())
        store.apply(page(listOf(library(3, "Other", sort = "title:asc")), 100))
        assertEquals(listOf(2L, 1, 3), store.ids())
        store.apply(page(listOf(library(3, "Other", sort = "author:asc")), 101))
        assertEquals(listOf(2L, 3, 1), store.ids())
    }

    /** Levels the app doesn't know, such as one a newer server adds, are skipped; with none left, it's newest first. */
    @Test
    fun aSortTheAppCantApplyFallsBack() = runBlocking {
        val books = undated.toTypedArray()
        assertEquals(listOf(2, 1, 3), order("someday_field:desc,title:asc", *books))
        assertEquals(listOf(2, 3, 1), order("someday_field:desc,other_field:asc", *books))
        assertEquals(listOf(2, 3, 1), order("", *books))
    }

    /** An app that understands more of the feed downloads the catalog again. */
    @Test
    fun aNewerFeedVersionStartsOver() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(fiction), 2))
        store.write { it.execute("UPDATE sync_state SET feed_version = ? WHERE id = 1", CatalogStore.FEED_VERSION - 1) }
        store.startOverIfNeeded()
        assertEquals(0, store.syncState().cursor)
        assertTrue(store.syncState().startingOver)
    }

    @Test
    fun aFreshCopyStartsFromTheStart() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        val state = store.syncState()
        assertEquals(0, state.cursor)
        assertTrue(state.startingOver)
        // A second call while that first download hasn't started changes
        // nothing.
        store.startOverIfNeeded()
        assertEquals(state.generation, store.syncState().generation)
    }

    /**
     * The access a page brings lands with it: a sync stopped between the two
     * would leave a cursor past the news.
     */
    @Test
    fun aPagesAccessLandsWithIt() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(page(emptyList(), cursor = 10), after = 9, access = CatalogFixture.access(emptyList()))
        assertEquals(10, store.syncState().cursor)
        assertEquals(emptyList(), store.ids())

        store.apply(page(emptyList(), cursor = 11), after = 10, access = CatalogFixture.access(listOf(1), behind = listOf(1)))
        assertEquals(listOf(1L), store.pendingAccess().libraries.map { it.id })
        // As does a whole fetch's.
        store.applyScoped(page(listOf(fiction), cursor = 4), libraryId = 1, access = CatalogFixture.access(emptyList()))
        assertEquals(emptyList(), store.pendingAccess().libraries)
    }

    /**
     * What the user recorded for Books isn't in a Library's whole fetch, so a
     * copy emptied because the user could read no Books downloads from the
     * start once they can again.
     */
    @Test
    fun aCopyEmptiedDownloadsAgainFromTheStart() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(page(listOf("""{"kind":"user_book","id":1,"user_book":{"book_id":1,"rating":8}}"""), cursor = 12), access = CatalogFixture.access(listOf(1)))
        val nothing = CatalogFixture.access(emptyList())
        store.reconcileAccess(nothing, force = true)
        val emptied = store.syncState()
        assertEquals(0, emptied.cursor)
        assertTrue(emptied.startingOver)

        // Refused again, there's nothing more to start over.
        store.reconcileAccess(nothing, force = true)
        assertEquals(emptied.generation, store.syncState().generation)
    }

    /** A sync that brought nothing doesn't have every Book read again. */
    @Test
    fun aSyncThatBroughtNothingReadsNothingAgain() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(page("""{"entries":[],"cursor":10,"default_library_id":1}"""))
        val reads = Channel<Unit>(Channel.UNLIMITED)
        val watching = launch(Dispatchers.Default) {
            store.observe { db ->
                reads.trySend(Unit)
                books(db, null)
            }.collect {}
        }
        withTimeout(5000) { reads.receive() }
        store.apply(page("""{"entries":[],"cursor":11,"default_library_id":1}"""))
        assertNull(withTimeoutOrNull(200) { reads.receive() })
        store.apply(page("""{"entries":[],"cursor":12}"""))
        withTimeout(5000) { reads.receive() }
        watching.cancel()
    }
}
