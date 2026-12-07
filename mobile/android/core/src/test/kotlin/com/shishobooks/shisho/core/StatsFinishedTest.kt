package com.shishobooks.shisho.core

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

/**
 * The Finished page a Reading Stats breakdown row opens: the finished
 * Read-throughs whose Book has that Genre, Tag, author, or Rating, matched as
 * the server's StatsFinished matches them, from the device's copy.
 */
class StatsFinishedTest {
    private fun book(id: Long, title: String, authors: String, genres: List<String>, tags: List<String>): String {
        val genreJson = genres.mapIndexed { i, name -> """{"genre_id":${i + 1},"name":"$name"}""" }.joinToString(",")
        val tagJson = tags.mapIndexed { i, name -> """{"tag_id":${i + 1},"name":"$name"}""" }.joinToString(",")
        return """
        {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"$title","sort_title":"$title",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","authors":$authors,"genres":[$genreJson],"tags":[$tagJson],
         "files":[{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":10,"display_name":"$title.epub"}]}}
        """
    }

    private fun readThrough(id: Long, book: Long, end: String?, outcome: String = "finished") =
        """{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":$book,"end_day":${end?.let { "\"$it\"" } ?: "null"},"outcome":"$outcome","paused":false}}"""

    private val sayers = """[{"person_id":1,"name":"Dorothy L. Sayers","sort_name":"Sayers, Dorothy L."}]"""

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Books","cover_aspect_ratio":"book"}}""",
                    book(1, "Gaudy Night", sayers, listOf("Mystery"), listOf("Oxford")),
                    book(
                        2, "The Nine Tailors", """[{"person_id":1,"name":"dorothy l. sayers","sort_name":"Sayers, Dorothy L."}]""",
                        listOf("mystery", "Classic"), listOf("Bells"),
                    ),
                    book(
                        3, "Watchmen",
                        """[{"person_id":2,"name":"Alan Moore","sort_name":"Moore, Alan","role":"writer"},""" +
                            """{"person_id":3,"name":"Dave Gibbons","sort_name":"Gibbons, Dave","role":"penciller"}]""",
                        listOf("Comics"), emptyList(),
                    ),
                    book(4, "Busman's Honeymoon", sayers, listOf("Mystery"), listOf("Oxford")),
                    readThrough(10, 1, "2026-03-01"),
                    readThrough(11, 1, "2026-08-15"),
                    readThrough(12, 2, "2025-12-31"),
                    readThrough(13, 3, "2026-01-01"),
                    readThrough(14, 4, "2026-05-01", outcome = "did_not_finish"),
                    readThrough(15, 4, null, outcome = "underway"),
                    """{"kind":"read_through","id":16,"read_through":{"id":16,"book_id":null,"end_day":"2026-04-01","outcome":"finished",""" +
                        """"paused":false,"book_title":"Strong Poison","book_authors":["Dorothy L. Sayers"]}}""",
                    """{"kind":"user_book","id":1,"user_book":{"book_id":1,"rating":18,"reference":false}}""",
                    """{"kind":"user_book","id":2,"user_book":{"book_id":2,"rating":16,"reference":false}}""",
                    """{"kind":"user_book","id":3,"user_book":{"book_id":3,"rating":18,"reference":false}}""",
                ),
                cursor = 2,
            ),
        )
    }

    private suspend fun CatalogStore.finished(filter: StatsFinishedFilter, year: Int? = null) = read { statsFinished(it, year, filter) }.map { it.id }

    @Test
    fun aGenreMatchesIgnoringCaseAcrossBooks() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L, 12L), store.finished(StatsFinishedFilter.Genre("Mystery")), "each finish, the latest first, whatever the name's case")
        assertEquals(listOf(11L, 10L, 12L), store.finished(StatsFinishedFilter.Genre("MYSTERY")))
        assertEquals(listOf(12L), store.finished(StatsFinishedFilter.Genre("Classic")))
        assertEquals(emptyList(), store.finished(StatsFinishedFilter.Genre("Myst")), "a whole name, not part of one")
    }

    @Test
    fun aTagMatchesItsBooks() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L), store.finished(StatsFinishedFilter.Tag("oxford")), "a Did Not Finish or one underway isn't finished")
        assertEquals(listOf(12L), store.finished(StatsFinishedFilter.Tag("Bells")))
    }

    @Test
    fun anAuthorIsAnyOfTheBooksPeople() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L, 12L), store.finished(StatsFinishedFilter.Author("Dorothy L. Sayers")), "not the detached Strong Poison")
        assertEquals(listOf(13L), store.finished(StatsFinishedFilter.Author("Dave Gibbons")), "whatever their role")
    }

    @Test
    fun aRatingIsTheBooksCurrentOneInStars() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L, 13L), store.finished(StatsFinishedFilter.Rating(4.5)))
        assertEquals(listOf(12L), store.finished(StatsFinishedFilter.Rating(4.0)))
        assertEquals(emptyList(), store.finished(StatsFinishedFilter.Rating(1.0)))
    }

    @Test
    fun aYearListsOnlyFinishesThatEndedInIt() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L), store.finished(StatsFinishedFilter.Genre("Mystery"), 2026))
        assertEquals(listOf(12L), store.finished(StatsFinishedFilter.Genre("Mystery"), 2025))
        assertEquals(listOf(13L), store.finished(StatsFinishedFilter.Genre("Comics"), 2026), "the year's first day counts")
        assertEquals(emptyList(), store.finished(StatsFinishedFilter.Genre("Mystery"), 2024))
    }

    @Test
    fun aYearMatchesInAnyLocale() = runTest {
        val store = store()
        assertEquals(listOf(11L, 10L), inArabicDigits { store.read { statsFinished(it, 2026, StatsFinishedFilter.Genre("Mystery")) } }.map { it.id })
    }

    @Test
    fun entriesOpenTheirBooks() = runTest {
        val entries = store().read { statsFinished(it, 2026, StatsFinishedFilter.Tag("Oxford")) }
        assertEquals(listOf(1L, 1L), entries.map { it.book?.id })
        assertEquals("Gaudy Night", entries.first().title)
        assertEquals("2026-08-15", entries.first().endDay)
    }

    @Test
    fun theCountIsOfBooksAsTheBreakdownRowsIs() = runTest {
        val store = store()
        val rereads = store.read { statsFinished(it, 2026, StatsFinishedFilter.Tag("Oxford")) }
        assertEquals(StatsFinishedCount(books = 1, finishes = 2), StatsFinishedCount.of(rereads), "one Book finished twice")
        val once = store.read { statsFinished(it, 2026, StatsFinishedFilter.Genre("Comics")) }
        assertEquals(StatsFinishedCount(books = 1, finishes = null), StatsFinishedCount.of(once))
    }
}
