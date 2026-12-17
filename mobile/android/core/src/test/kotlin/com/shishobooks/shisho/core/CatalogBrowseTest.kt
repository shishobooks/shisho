package com.shishobooks.shisho.core

import com.shishobooks.shisho.core.CatalogFixture.access
import com.shishobooks.shisho.core.CatalogFixture.book
import com.shishobooks.shisho.core.CatalogFixture.bookWithFiles
import com.shishobooks.shisho.core.CatalogFixture.library
import com.shishobooks.shisho.core.CatalogFixture.page
import kotlinx.coroutines.runBlocking
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The whole catalog on the device (#914): Series, Persons, Genres, Tags,
 * Lists, the user's own record of each Book, search, and access changes.
 */
class CatalogBrowseTest {
    private suspend fun CatalogStore.ids() = read { books(it, null) }.map { it.id }
    private suspend fun CatalogStore.find(text: String) = read { search(it, text) }

    @Test
    fun booksCarryTheirDetails() = runBlocking {
        val detail = assertNotNull(CatalogFixture.dune().read { book(it, 1) })
        assertEquals("About Dune.", detail.description)
        assertEquals(listOf("Science Fiction"), detail.genres.map { it.name })
        assertEquals(listOf("Desert"), detail.tags.map { it.name })
        assertEquals(1, detail.series.first().seriesId)
        assertEquals(1, detail.authors.first().personId)
        assertEquals("Chilton", detail.files.first().publisher)
        assertEquals(listOf(BookDetail.Identifier("isbn_13", "9780441013591")), detail.files.first().identifiers)
        assertEquals(listOf(BookDetail.Narrator(2, "Scott Brick")), detail.files.first().narrators)
    }

    /**
     * A Library with tag namespaces, as the web shows them (metadata.md, Tag
     * Namespaces): each tag split by its own Library's namespaces.
     */
    @Test
    fun tagNamespacesSplitTagsByTheirLibrary() = runBlocking {
        fun tag(id: Int, library: Int, name: String) = """{"kind":"tag","id":$id,"library_id":$library,"tag":{"id":$id,"library_id":$library,"name":"$name","aliases":[]}}"""
        // Each Book's own tags in place of the fixture's.
        val desert = """"tags":[{"tag_id":1,"name":"Desert"}]"""
        val tagged = book(3, "Bloom", library = 2).replace(desert, """"tags":[{"tag_id":3,"name":"Full Color"},{"tag_id":2,"name":"Circle: Moon Factory"}]""")
        val other = book(4, "Other").replace(desert, """"tags":[{"tag_id":4,"name":"Circle: Not Here"}]""")
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(
            page(
                listOf(
                    library(1, "Fiction"), library(2, "Doujin", namespaces = listOf("Circle", "Magazine")), book(1, "Dune"), tagged, other,
                    tag(2, 2, "Circle: Moon Factory"), tag(3, 2, "Full Color"), tag(4, 1, "Circle: Not Here"),
                ) + CatalogFixture.resources,
                9,
            ),
        )

        assertEquals(listOf("Circle", "Magazine"), store.read { tagNamespaces(it, 2) })
        assertEquals(emptyList(), store.read { tagNamespaces(it, 1) })
        assertEquals(listOf("Circle", "Magazine"), store.read { tagNamespaces(it, null) }, "every Library's, for every Library at once")

        val listed = store.read { resources(it, ResourceKind.Tag) }.associateBy { it.id }
        assertEquals("Circle", listed[2]?.namespace)
        assertEquals("Moon Factory", listed[2]?.shownName)
        assertNull(listed[4]?.namespace, "Fiction has no Circle namespace")
        assertEquals("Circle: Not Here", listed[4]?.shownName)

        val detail = assertNotNull(store.read { resource(it, ResourceKind.Tag, 2) })
        assertEquals("Circle", detail.namespace)
        assertEquals("Moon Factory", detail.shownName)
        assertEquals(listOf("Circle", "Magazine"), store.read { book(it, 3) }?.tagNamespaces)
        assertEquals(listOf("Circle", "Magazine"), store.read { filterOptions(it, 2) }.tagNamespaces)

        // The tag picker, for every Library at once, splits each tag by its
        // own Library too.
        val picked = store.read { filterOptions(it, null) }.tags.associateBy { it.name }
        assertEquals(listOf<String?>("Circle"), picked["Circle: Moon Factory"]?.namespaces)
        assertEquals("Moon Factory", picked["Circle: Moon Factory"]?.shownName)
        assertEquals(listOf<String?>(null), picked["Circle: Not Here"]?.namespaces)
        assertNull(picked["Circle: Not Here"]?.shownName, "shown whole")
        assertEquals(listOf<String?>(null), picked["Full Color"]?.namespaces)

        // A third Library lists the same namespace in other letters, with a
        // Book of the same tag: one namespace, its Books counted together.
        val zine = book(5, "Zine", library = 3).replace(desert, """"tags":[{"tag_id":5,"name":"Circle: Moon Factory"}]""")
        store.apply(page(listOf(library(3, "Zines", namespaces = listOf("circle")), zine, tag(5, 3, "Circle: Moon Factory")), 10))
        val both = store.read { filterOptions(it, null) }.tags.first { it.name == "Circle: Moon Factory" }
        assertEquals(2, both.count)
        assertEquals(1, both.namespaces.size)

        // A Library sent again with its namespaces changed.
        store.apply(page(listOf(library(2, "Doujin")), 11))
        assertNull(store.read { resource(it, ResourceKind.Tag, 2) }?.namespace)
    }

    @Test
    fun browsesResources() = runBlocking {
        val store = CatalogFixture.dune()
        val series = store.read { resources(it, ResourceKind.Series) }
        assertEquals(listOf("Dune Chronicles"), series.map { it.name })
        assertEquals(2, series.first().bookCount)
        assertEquals(listOf("Dune", "Dune Messiah"), series.first().previews.map { it.title }, "its first Books, in its order")
        assertEquals("Dune Saga", series.first().detail, "its other names")
        val persons = store.read { resources(it, ResourceKind.Person, libraryId = 1) }
        assertEquals(listOf("Scott Brick", "Frank Herbert"), persons.map { it.name }, "by sort name")
        assertEquals(listOf("Brick, Scott", "Herbert, Frank, F. P. Herbert"), persons.map { it.detail })
        assertEquals(listOf(0, 2), persons.map { it.authoredCount })
        assertEquals(listOf(2, 0), persons.map { it.narratedCount }, "Files narrated")
        assertEquals(listOf(1L, 2L), store.read { resourceBooks(it, ResourceKind.Person, 2, narrated = true) }.map { it.id })
        assertEquals(2, store.read { resource(it, ResourceKind.Person, 2) }?.narratedFiles, "as the People list counts")
        assertEquals(emptyList(), store.read { resourceBooks(it, ResourceKind.Person, 2) })
        assertEquals(listOf("Dune", "Dune Messiah"), store.read { resourceBooks(it, ResourceKind.Series, 1) }.map { it.title })
        assertEquals(mapOf(1L to "1", 2L to "2"), store.read { seriesNumbers(it, 1) })
        val detail = assertNotNull(store.read { resource(it, ResourceKind.Series, 1) })
        assertEquals("Arrakis.", detail.description)
        assertEquals(listOf("Dune Saga"), detail.aliases)

        // A renamed Series reaches its page.
        store.apply(page(listOf("""{"kind":"series","id":1,"library_id":1,"series":{"id":1,"library_id":1,"name":"Dune","sort_name":"Dune","aliases":[]}}"""), 10))
        assertEquals("Dune", store.read { resource(it, ResourceKind.Series, 1) }?.name)
    }

    /**
     * Publishers as the web's list and page show them: each counts its
     * sub-publishers' Files too, names its parent, lists its children, and
     * lists its Files, since a publisher belongs to a File.
     */
    @Test
    fun browsesPublishersWithTheirSubPublishers() = runBlocking {
        fun publisher(id: Int, name: String, parent: Int?, aliases: String = "") =
            """{"kind":"publisher","id":$id,"library_id":1,"publisher":{"id":$id,"library_id":1,"name":"$name","parent_id":$parent,"aliases":[$aliases]}}"""
        val chilton = """"publisher":{"publisher_id":1,"name":"Chilton"}"""
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(
            page(
                listOf(
                    library(1, "Fiction"),
                    book(1, "Dune"),
                    book(2, "Dune Messiah").replace(chilton, """"publisher":{"publisher_id":2,"name":"Ace"}"""),
                    book(3, "Children of Dune").replace(chilton, """"publisher":{"publisher_id":3,"name":"Ace Specials"}"""),
                    book(4, "Unpublished").replace(chilton, """"publisher":null"""),
                    publisher(1, "Chilton", null, "\"Chilton Books\""), publisher(2, "Ace", 1), publisher(3, "Ace Specials", 2),
                    publisher(4, "Unused", null), publisher(5, "Ace Empty", 2),
                ) + CatalogFixture.resources,
                9,
            ),
        )

        val listed = store.read { resources(it, ResourceKind.Publisher, libraryId = 1) }
        assertEquals(listOf("Ace", "Ace Specials", "Chilton"), listed.map { it.name }, "by name, without one no Book names")
        assertEquals(listOf(2, 1, 3), listed.map { it.fileCount }, "with their sub-publishers' Files")
        assertEquals(listOf(2, 0, 3), listed.map { it.subPublisherCount }, "every one under it, as the web counts them")
        assertEquals(listOf(1, 0, 2), listed.map { it.subPublisherFileCount }, "the Files that are its sub-publishers'")
        assertEquals(listOf("Chilton", "Ace", null), listed.map { it.parentName })
        assertEquals(listOf("", "", "Chilton Books"), listed.map { it.detail }, "other names")
        assertEquals(3, listed.last().previews.size)

        assertEquals(listOf(10L, 20L, 30L), store.read { publisherFiles(it, 1) }.map { it.id })
        val ace = store.read { publisherFiles(it, 2) }
        assertEquals(listOf(20L, 30L), ace.map { it.id }, "its own and its sub-publishers'")
        assertEquals(listOf("Dune Messiah", "Children of Dune"), ace.map { it.book.title })

        assertEquals(listOf("Chilton", "Ace"), store.read { resource(it, ResourceKind.Publisher, 3) }?.ancestors?.map { it.name }, "from the top")
        val top = assertNotNull(store.read { resource(it, ResourceKind.Publisher, 1) })
        assertEquals(emptyList(), top.ancestors)
        assertEquals(listOf("Ace"), top.children.map { it.name }, "its own children only")
        assertEquals(listOf("Chilton Books"), top.aliases)
        assertEquals(3, top.fileCount)
        assertEquals(2, top.subPublisherFileCount, "as the web badges Files in sub-publishers")
        val acePage = assertNotNull(store.read { resource(it, ResourceKind.Publisher, 2) })
        assertEquals(listOf("Ace Empty", "Ace Specials"), acePage.children.map { it.name }, "one no File names too, which it counts")

        assertEquals(2, store.read { book(it, 2) }?.files?.first()?.publisherId)
        assertNull(store.read { book(it, 4) }?.files?.first()?.publisherId)

        // Search finds them as the server's publishers_fts does: by name and
        // other names, matching the start of a word.
        assertEquals(listOf("Chilton"), store.find("Chil").publishers.map { it.name })
        assertEquals(listOf("Chilton"), store.find("Chilton Books").publishers.map { it.name }, "another name")
        assertEquals(setOf("Ace", "Ace Specials"), store.find("ace").publishers.map { it.name }.toSet())
        assertEquals(emptyList(), store.find("pecials").publishers, "the start of a word, not its middle")
        assertEquals(emptyList(), store.find("Unused").publishers, "one no Book names")

        // A renamed Publisher is found by its new name, and a deleted one
        // isn't found at all.
        store.apply(page(listOf(publisher(3, "Ace Classics", 2), """{"kind":"publisher","id":2,"library_id":1,"deleted":true}"""), 10))
        assertEquals(listOf("Ace Classics"), store.find("Classics").publishers.map { it.name })
        assertEquals(emptyList(), store.find("Specials").publishers)
        assertEquals(listOf("Ace Classics"), store.find("ace").publishers.map { it.name })
    }

    /**
     * A list's search box matches as the web's lists do, through each kind's
     * index: a Series by its Books' titles and authors too, and only from the
     * start of a word.
     */
    @Test
    fun listsSearchTheirIndexAsTheWebsDo() = runBlocking {
        val store = CatalogFixture.dune()
        suspend fun matches(kind: ResourceKind, text: String, library: Long? = null) = store.read { resourceMatches(it, kind, text, library) }
        assertEquals(setOf(1L), matches(ResourceKind.Series, "Messiah"), "a Book's title")
        assertEquals(setOf(1L), matches(ResourceKind.Series, "Herbert"), "a Book's author")
        assertEquals(setOf(1L), matches(ResourceKind.Series, "Saga", 1), "another name")
        assertEquals(emptySet(), matches(ResourceKind.Series, "Saga", 2), "in another Library")
        assertEquals(setOf(1L), matches(ResourceKind.Person, "herb"))
        assertEquals(setOf(1L), matches(ResourceKind.Genre, "SF"))
        assertEquals(emptySet(), matches(ResourceKind.Genre, "ience"), "the start of a word, not its middle")
        assertEquals(setOf(1L), matches(ResourceKind.Tag, "Des"))
        assertEquals(emptySet(), matches(ResourceKind.Tag, " "), "nothing to search for")
    }

    /**
     * Search reads the device's own index, built as the server builds its
     * own, so it finds Books by title, author, alias, narrator, and Series.
     */
    @Test
    fun searchesOffline() = runBlocking {
        val store = CatalogFixture.dune()
        assertEquals(listOf("Dune Messiah"), store.find("Messi").books.map { it.title }, "a prefix of a title word")
        assertEquals(setOf(1L, 2L), store.find("herbert").books.map { it.id }.toSet(), "an author, ignoring case")
        assertEquals(setOf(1L, 2L), store.find("F. P.").books.map { it.id }.toSet(), "an author's alias")
        assertEquals(setOf(1L, 2L), store.find("Scott").books.map { it.id }.toSet(), "a narrator")
        assertEquals(listOf("Dune Chronicles"), store.find("Dune Saga").series.map { it.name }, "a Series' alias")
        assertEquals(listOf("Frank Herbert"), store.find("Frank").persons.map { it.name })
        assertEquals(listOf("Science Fiction"), store.find("SF").genres.map { it.name })
        assertEquals(listOf("Dune Messiah"), store.find("978-0441013592").books.map { it.title }, "an ISBN as typed with hyphens")
        assertEquals(listOf("Dune Messiah"), store.find("ISBN: 978 0441013592").books.map { it.title })
        assertTrue(store.find("\"OR NOT").isEmpty, "operators are literal")

        // An edit replaces the old words.
        store.apply(page(listOf(book(2, "Children of Dune")), 11))
        assertEquals(emptyList(), store.find("Messiah").books)
        assertEquals(listOf(2L), store.find("Children").books.map { it.id })
        // A deleted Book leaves the index.
        store.apply(page(listOf("""{"kind":"book","id":2,"deleted":true,"library_id":1}"""), 12))
        assertEquals(emptyList(), store.find("Children").books)
    }

    /** As the web's search does, a Book is found by its folder and by the paths of its Files, supplements included. */
    @Test
    fun searchesFileNamesAndFolders() = runBlocking {
        fun located(folder: String, file: String) = book(1, "Dune", extra = ""","filepath":"$folder"""")
            .replace(""""display_name":"Dune.epub",""", """"display_name":"Dune.epub","filepath":"$folder/$file",""")
            .replace("""}]}],"cover_version"""", """}]},{"id":11,"file_type":"pdf","file_role":"supplement","size_bytes":1,"display_name":"Maps","filepath":"$folder/maps-of-caladan.pdf"}],"cover_version"""")
        val store = CatalogFixture.dune()
        store.apply(page(listOf(located("/library/Frank Herbert/Dune Deluxe Edition", "arrakeen-copy.epub")), 10))
        assertEquals(listOf(1L), store.find("Deluxe").books.map { it.id }, "a word of the Book's folder")
        assertEquals(listOf(1L), store.find("arrakeen").books.map { it.id }, "a word of a File's name")
        assertEquals(listOf(1L), store.find("caladan").books.map { it.id }, "a supplement's name")

        // A Book moved on the server is found where it is now.
        store.apply(page(listOf(located("/library/Herbert/Dune", "sietch-tabr.epub")), 11))
        assertEquals(emptyList(), store.find("Deluxe").books)
        assertEquals(emptyList(), store.find("arrakeen").books)
        assertEquals(listOf(1L), store.find("sietch").books.map { it.id })
    }

    @Test
    fun readingStatusAndRating() = runBlocking {
        val store = CatalogFixture.dune()
        suspend fun standing() = store.read { standing(it, 1) }
        assertEquals(BookStanding(null, null), standing())
        store.apply(page(listOf("""{"kind":"user_book","id":1,"user_book":{"book_id":1,"rating":18,"to_read_position":1,"reference":false}}"""), 10))
        assertEquals(BookStanding("to_read", 18), standing())
        store.apply(page(listOf("""{"kind":"read_through","id":5,"read_through":{"id":5,"book_id":1,"outcome":"underway","paused":true}}"""), 11))
        assertEquals("paused", standing().status, "a Read-through underway comes first")
        store.apply(
            page(
                listOf(
                    """{"kind":"read_through","id":5,"read_through":{"id":5,"book_id":1,"outcome":"finished","paused":false,"end_day":"2026-02-01"}}""",
                    """{"kind":"user_book","id":1,"deleted":true}""",
                ),
                12,
            ),
        )
        assertEquals(BookStanding("read", null), standing())
    }

    /**
     * Title sorts read the numbers in sort titles by value, as the server's
     * do: v2 before v10, and a sort title stored padded with unpadded ones.
     */
    @Test
    fun titleSortsReadNumbersByValue() = runBlocking {
        val list = """
            {"kind":"list","id":7,"list":{"id":7,"name":"Saga","is_ordered":false,"default_sort":"title_asc","owner":{"id":1,"username":"me"},
             "permission":"owner","books":[{"book_id":1,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"},
             {"book_id":2,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"},{"book_id":3,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"}]}}
        """
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(
            page(listOf(library(1, "Fiction"), book(1, "Saga v10"), book(2, "Saga v2"), book(3, "Saga v001"), list) + CatalogFixture.resources, 9),
            access = access(listOf(1), lists = listOf(7)),
        )
        val ascending = listOf("Saga v001", "Saga v2", "Saga v10")
        assertEquals(ascending, store.read { books(it, null, sort = "title:asc") }.map { it.title })
        assertEquals(ascending.reversed(), store.read { books(it, null, sort = "title:desc") }.map { it.title })
        assertEquals(ascending, store.read { listBooks(it, 7) }.map { it.title })
    }

    @Test
    fun theAuthorsBooksTieOnTitleNumbersByValue() = runBlocking {
        fun unnumbered(id: Int, title: String) = book(id, title).replace(Regex("\"series\":\\[[^\\]]*\\]"), "\"series\":[]")
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Fiction"), unnumbered(1, "Saga v10"), unnumbered(2, "Saga v2")) + CatalogFixture.resources, 9), access = access(listOf(1)))
        val related = assertNotNull(store.read { related(it, 1) })
        assertEquals(listOf("Saga v2", "Saga v10"), related.author?.lines?.map { it.book.title }, "undated and unnumbered, so by title")
    }

    private val favorites = """
        {"kind":"list","id":7,"list":{"id":7,"name":"Favorites","is_ordered":true,"default_sort":"manual","owner":{"id":3,"username":"ann"},
         "permission":"viewer","shares":[{"user":{"id":4,"username":"bob"},"permission":"editor"}],
         "books":[{"book_id":2,"sort_order":1,"added_at":"2026-01-02T00:00:00Z"},{"book_id":1,"sort_order":2,"added_at":"2026-01-01T00:00:00Z"},
         {"book_id":99,"sort_order":3,"added_at":"2026-01-01T00:00:00Z"}]}}
    """

    @Test
    fun listsInTheirOrder() = runBlocking {
        val store = CatalogFixture.dune(access(listOf(1), lists = listOf(7)))
        store.apply(page(listOf(favorites), 10))
        val list = store.read(::lists).single()
        assertEquals("Favorites", list.name)
        assertEquals(2, list.bookCount, "a Book the device doesn't have isn't counted")
        assertEquals("ann", list.ownerName)
        assertEquals(listOf(ListShare(4, "bob", "editor")), list.shares)
        assertEquals(listOf(2L, 1L), store.read { listBooks(it, 7) }.map { it.id })

        store.apply(page(listOf("""{"kind":"list","id":7,"deleted":true}"""), 11))
        assertEquals(emptyList(), store.read(::lists))
    }

    /** Books a sort can't tell apart keep the List's own order, the server's for Books added at the same moment. */
    @Test
    fun booksASortTiesKeepTheListsOrder() = runBlocking {
        val store = CatalogFixture.dune(access(listOf(1), lists = listOf(8, 9)))
        val atOnce = """
            {"kind":"list","id":8,"list":{"id":8,"name":"At once","is_ordered":false,"default_sort":"added_at_desc","owner":{"id":1,"username":"me"},
             "permission":"owner","books":[{"book_id":2,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"},{"book_id":1,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"}]}}
        """
        val unrated = """
            {"kind":"list","id":9,"list":{"id":9,"name":"Unrated","is_ordered":false,"default_sort":"rating_desc","owner":{"id":1,"username":"me"},
             "permission":"owner","books":[{"book_id":2,"sort_order":null,"added_at":"2026-01-02T00:00:00Z"},{"book_id":1,"sort_order":null,"added_at":"2026-01-01T00:00:00Z"}]}}
        """
        store.apply(page(listOf(atOnce, unrated), 10))
        assertEquals(listOf(2L, 1L), store.read { listBooks(it, 8) }.map { it.id })
        assertEquals(listOf(2L, 1L), store.read { listBooks(it, 9) }.map { it.id })
        store.record(ReadingChange.RemoveFromList(8, 2), nowSeconds())
        store.record(ReadingChange.AddToList(8, 2), 1_767_225_600.0)
        assertEquals(listOf(1L, 2L), store.read { listBooks(it, 8) }.map { it.id }, "added back at the same moment, after the Book already there")
    }

    /** Access is answered outside the cursor (ADR 0023): a Library lost goes with everything in it, and one gained waits to be fetched whole. */
    @Test
    fun accessChanges() = runBlocking {
        val store = CatalogFixture.dune(access(listOf(1, 2), lists = listOf(7)))
        store.apply(page(listOf(library(2, "Other"), book(3, "Emma", library = 2)), 10))
        assertEquals(emptyList(), store.pendingAccess().libraries, "a download from the start brings everything")

        store.reconcileAccess(access(listOf(2, 4)))
        assertEquals(listOf(3L), store.ids())
        assertEquals(emptyList(), store.read { resources(it, ResourceKind.Series) })
        assertEquals(emptyList(), store.find("Messiah").books)
        assertEquals(listOf(4L), store.pendingAccess().libraries.map { it.id })

        store.applyScoped(page(listOf(library(4, "Gained"), book(5, "Persuasion", library = 4)), 30), libraryId = 4)
        assertEquals(emptyList(), store.pendingAccess().libraries)
        assertEquals(setOf(3L, 5L), store.ids().toSet())
        assertEquals(10, store.syncState().cursor, "the feed's cursor stays where it was")
    }

    /** A Book moved into a Library the user can't access leaves; one that arrived in a Library they can stays. */
    @Test
    fun aBookThatLeftItsLibrary() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(page(listOf("""{"kind":"book_left","id":1,"deleted":true,"library_id":1}"""), 10))
        assertEquals(listOf(2L), store.ids())
        store.apply(page(listOf(library(3, "New"), book(2, "Dune Messiah", library = 3), """{"kind":"book_left","id":2,"deleted":true,"library_id":1}"""), 11))
        assertEquals(listOf(2L), store.ids())
    }

    /** A server from before access was sent says nothing about it, which must never read as access to nothing. */
    @Test
    fun aPageWithoutAccessSaysNothing() {
        assertNull(ApiClient.feedAccess("""{"entries":[],"cursor":0,"has_more":false,"start_over":false}""".encodeToByteArray()))
        assertEquals(listOf(1L), ApiClient.feedAccess("""{"access":{"library_ids":[1],"list_ids":[]}}""".encodeToByteArray())?.libraryIds)
    }

    @Test
    fun sortsByTheReadersOwnData() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(
            page(
                listOf(
                    """{"kind":"user_book","id":2,"user_book":{"book_id":2,"rating":20,"reference":false}}""",
                    """{"kind":"user_book","id":1,"user_book":{"book_id":1,"rating":4,"reference":false}}""",
                ),
                10,
            ),
        )
        assertEquals(listOf(2L, 1L), store.read { books(it, null, sort = "rating:desc") }.map { it.id })
    }

    /** A Library gained while a download from the start runs has records behind its cursor, so it's fetched whole once the download ends. */
    @Test
    fun accessGainedDuringADownloadIsFetched() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Fiction")), 5, hasMore = true), after = 0, access = access(listOf(1)))
        store.apply(page(listOf(book(1, "Dune")), 9), after = 5, access = access(listOf(1, 2), behind = listOf(2)))
        assertEquals(listOf(2L), store.pendingAccess().libraries.map { it.id })
    }

    /** A Library's own record can come after its Books, as when it was renamed, so its Books say it's on the device too. */
    @Test
    fun aDownloadStartedAgainDropsTheBooksOfALibraryLost() = runBlocking {
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Fiction"), book(5, "Saga", library = 2)), 5, hasMore = true), after = 0, access = access(listOf(1, 2)))
        store.startOverIfNeeded(serverSaidSo = true, at = 5)
        store.apply(page(listOf(book(1, "Dune")), 3, hasMore = true), after = 0, access = access(listOf(1)))
        assertEquals(listOf(1L), store.ids())
    }

    /** A role that can't read Books anymore leaves nothing on the device. */
    @Test
    fun losingEveryLibraryDropsTheCatalog() = runBlocking {
        val store = CatalogFixture.dune()
        store.reconcileAccess(access(emptyList()), force = true)
        assertEquals(emptyList(), store.ids())
        assertEquals(emptyList(), store.read(::libraries))
        assertTrue(store.find("Dune").isEmpty)
    }

    /** A List holds only the Books the user can access, so a Library gained or lost fetches every List again. */
    @Test
    fun aLibraryAccessChangeFetchesListsAgain() = runBlocking {
        val store = CatalogFixture.dune(access(listOf(1), lists = listOf(7)))
        assertEquals(emptyList(), store.pendingAccess().lists)
        store.reconcileAccess(access(listOf(1, 2), lists = listOf(7)))
        assertEquals(listOf(7L), store.pendingAccess().lists)
    }

    /** A Book that leaves a Series, or its Library, leaves the Series' search row too. */
    @Test
    fun seriesSearchForgetsABookThatLeft() = runBlocking {
        val alone = """
            {"kind":"book","id":2,"library_id":1,"book":{"id":2,"library_id":1,"title":"Dune Messiah","sort_title":"Dune Messiah",
             "created_at":"2026-01-01T00:00:00Z","authors":[],"series":[],"files":[],"cover_version":""}}
        """
        for (entry in listOf(alone, """{"kind":"book_left","id":2,"deleted":true,"library_id":1}""")) {
            val store = CatalogFixture.dune()
            store.apply(page(listOf(entry), 10))
            assertEquals(emptyList(), store.find("Messiah").series)
        }
    }

    /** A Library granted and renamed at once arrives in the feed before its Books, which are behind the cursor: it still counts as gained. */
    @Test
    fun aLibraryThatArrivedIsStillGained() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(page(listOf(library(2, "Renamed")), 10))
        store.reconcileAccess(access(listOf(1, 2)))
        assertEquals(listOf(2L), store.pendingAccess().libraries.map { it.id })
    }

    /** A Library gained that has nothing behind the feed's cursor, such as one just made, arrives in the feed, so it isn't fetched whole too. */
    @Test
    fun aLibraryNotBehindTheCursorIsntFetchedAgain() = runBlocking {
        val store = CatalogFixture.dune()
        store.reconcileAccess(access(listOf(1, 2, 3), behind = listOf(1, 3)), fromFeed = true)
        assertEquals(listOf(3L), store.pendingAccess().libraries.map { it.id })
    }

    /** The grid names each creator once, and for a comic only its writers and pencillers, as the web gallery does. */
    @Test
    fun theGridNamesCreatorsAsTheWebDoes() = runBlocking {
        val comic = """
            {"kind":"book","id":7,"library_id":1,"book":{"id":7,"library_id":1,"title":"Saga","sort_title":"Saga","created_at":"2026-01-01T00:00:00Z",
             "authors":[{"person_id":1,"name":"Fujita","sort_name":"Fujita","role":"writer"},{"person_id":1,"name":"Fujita","sort_name":"Fujita","role":"penciller"},
               {"person_id":2,"name":"AndWorld Design","sort_name":"AndWorld Design","role":"letterer"},{"person_id":3,"name":"Phil","sort_name":"Phil","role":"cover_artist"}],
             "files":[{"id":70,"file_type":"cbz","file_role":"main","size_bytes":10}],"cover_version":""}}
        """
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Comics"), comic), 2))
        assertEquals("Fujita", store.read { books(it, null) }.first().authors)
    }

    @Test
    fun filtersAndReadingOnSummaries() = runBlocking {
        val store = CatalogFixture.dune()
        store.apply(
            page(
                listOf(
                    """{"kind":"user_book","id":1,"user_book":{"book_id":1,"rating":16,"to_read_position":1,"reference":false}}""",
                    """{"kind":"read_through","id":5,"read_through":{"id":5,"book_id":2,"outcome":"underway","paused":false}}""",
                    """{"kind":"reading_position","id":20,"reading_position":{"file_id":20,"percentage":0.4,"occurred_at":"2026-01-01T00:00:00Z","source":"web_reader"}}""",
                ),
                10,
            ),
        )
        val all = store.read { books(it, null) }.associateBy { it.id }
        assertEquals("to_read", all[1]?.status)
        assertEquals(16, all[1]?.rating)
        assertEquals("currently_reading", all[2]?.status)
        assertEquals(0.4, all[2]?.progress)
        assertEquals(0.4, store.read { book(it, 2) }?.files?.first()?.progress)
        suspend fun filtered(filter: LibraryFilter) = store.read { books(it, null, filter) }.map { it.id }.sorted()
        assertEquals(listOf(1L), filtered(LibraryFilter(statuses = setOf("to_read"))))
        assertEquals(listOf(1L), filtered(LibraryFilter(minRating = 12)))
        assertEquals(emptyList(), filtered(LibraryFilter(maxRating = 12)), "a range leaves out unrated Books")
        assertEquals(listOf(1L), filtered(LibraryFilter(minRating = 16, maxRating = 16)))
        assertEquals(listOf(1L, 2L), filtered(LibraryFilter(genres = setOf("science fiction"))), "by name, ignoring case")
        assertEquals(listOf(1L, 2L), filtered(LibraryFilter(tags = setOf("desert"))))
        assertEquals(emptyList(), filtered(LibraryFilter(fileTypes = setOf("m4b"))))
        assertEquals(listOf("Dune Messiah", "Dune"), store.read { books(it, null, sort = "title:desc") }.map { it.title })
        assertEquals(listOf(FilterOption("Desert", 2)), store.read { filterOptions(it, null) }.tags)
        assertEquals(listOf("epub"), store.read { filterOptions(it, null) }.fileTypes)
    }

    @Test
    fun theSortSheetWorksOnLevelsAsTheWebDoes() {
        assertEquals(
            listOf(SortLevel("title", descending = false), SortLevel("rating", descending = true)),
            LibrarySort.levels("title:asc,rating:desc,title:desc,bogus:asc,author"),
        )
        assertEquals("series:asc,rating:desc", LibrarySort.spec(listOf(SortLevel("series", descending = false), SortLevel("rating", descending = true))))

        val saved = GallerySort(saved = "title:asc", device = null)
        assertEquals(listOf(SortLevel("title", descending = false)), saved.levels)
        assertFalse(saved.isDirty)
        assertEquals(LibrarySort.builtInDefault, GallerySort(saved = "", device = null).levels)

        val picked = GallerySort(saved = "title:asc", device = "rating:desc")
        assertEquals(listOf(SortLevel("rating", descending = true)), picked.levels)
        assertTrue(picked.isDirty)
        assertEquals("author:asc", picked.deviceSpec(listOf(SortLevel("author", descending = false))))
        assertNull(picked.deviceSpec(listOf(SortLevel("title", descending = false))), "the saved sort isn't kept as a pick")
        assertNull(picked.deviceSpec(emptyList()), "no levels goes back to the saved sort")
        assertTrue(LibrarySort.initiallyDescending("rating"))
        assertFalse(LibrarySort.initiallyDescending("title"))
    }

    @Test
    fun aFilesChaptersNestAsItsTableOfContents() = runBlocking {
        val file = """
            {"id":30,"file_type":"epub","file_role":"main","size_bytes":10,"display_name":"Book.epub","narrators":[],"identifiers":[],
             "chapters":[{"id":1,"title":"Part One"},{"id":2,"parent_id":1,"title":"Prologue","href":"p.xhtml"},
               {"id":3,"parent_id":2,"title":"Deeper"},{"id":4,"title":"Part Two","start_page":4,"start_timestamp_ms":61000}]}
        """
        val store = CatalogFixture.dune()
        store.apply(page(listOf(bookWithFiles(3, file)), 10))
        val chapters = store.read { fileChapters(it, 30) }
        assertEquals(listOf("Part One", "Prologue", "Deeper", "Part Two"), chapters.map { it.title })
        assertEquals(listOf(0, 1, 2, 0), chapters.map { it.depth })
        assertEquals(4, chapters.last().startPage)
        assertEquals(61.0, chapters.last().startSeconds)
    }

    @Test
    fun theBooksRelatedToABookAsTheWebsPanelGroupsThem() = runBlocking {
        val store = CatalogFixture.dune(access(listOf(1), lists = listOf(7)))
        store.apply(page(listOf(favorites, """{"kind":"user_book","id":1,"user_book":{"book_id":1,"to_read_position":1,"reference":false}}"""), 10))
        val related = assertNotNull(store.read { related(it, 1) })

        val series = related.series.single()
        assertEquals(BookRelated.Source.Series(1, "Dune Chronicles"), series.source)
        assertEquals(2, series.total)
        assertEquals(listOf("Dune", "Dune Messiah"), series.lines.map { it.book.title })
        assertEquals(listOf<BookRelated.Meta?>(BookRelated.Meta.Number("1", null, false), BookRelated.Meta.Number("2", null, false)), series.lines.map { it.meta })

        assertEquals(BookRelated.Source.Person(1, "Frank Herbert"), related.author?.source)
        assertEquals(listOf("Dune", "Dune Messiah"), related.author?.lines?.map { it.book.title }, "undated, so in series order")

        assertEquals(listOf(BookRelated.Source.ToRead, BookRelated.Source.List(7, "Favorites")), related.lists.map { it.source }, "To Read leads, as on the web")
        assertEquals(listOf<BookRelated.Meta?>(BookRelated.Meta.Place(1)), related.lists.first().lines.map { it.meta })
        assertEquals(listOf("Dune Messiah", "Dune"), related.lists.last().lines.map { it.book.title })
        assertEquals(listOf<BookRelated.Meta?>(BookRelated.Meta.Place(1), BookRelated.Meta.Place(2)), related.lists.last().lines.map { it.meta }, "an ordered List numbers its Books")

        val other = assertNotNull(store.read { related(it, 2) })
        assertEquals(listOf<BookRelated.Source>(BookRelated.Source.List(7, "Favorites")), other.lists.map { it.source }, "To Read only when this Book is on it")
    }

    /** By the server's time for each Read-through underway. */
    @Test
    fun lastReadSortsBooksBeingReadByTheirLatestPlace() = runBlocking {
        val store = CatalogFixture.dune()
        fun underway(id: Int, book: Int, at: String) =
            """{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":$book,"outcome":"underway","paused":false,"last_read_at":"$at"}}"""
        store.apply(page(listOf(underway(5, 1, "2026-01-01T00:00:00Z"), underway(6, 2, "2026-02-01T00:00:00Z")), 10))
        suspend fun titles(sort: String) = store.read { books(it, null, sort = sort) }.map { it.title }
        assertEquals(listOf("Dune Messiah", "Dune"), titles("last_read:desc"))
        assertEquals(listOf("Dune", "Dune Messiah"), titles("last_read:asc"))

        // A finished Book isn't being read, so it sorts last.
        store.apply(page(listOf("""{"kind":"read_through","id":6,"read_through":{"id":6,"book_id":2,"outcome":"finished","paused":false,"end_day":"2026-02-02"}}"""), 11))
        assertEquals(listOf("Dune", "Dune Messiah"), titles("last_read:asc"))
        assertEquals(listOf("Dune", "Dune Messiah"), titles("last_read:desc"))
    }

    @Test
    fun languagesGroupAndMatchAsTheWebDoes() = runBlocking {
        fun spoken(id: Int, language: String) = bookWithFiles(id, """{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":10,"language":"$language"}""")
        val store = CatalogFixture.store()
        store.startOverIfNeeded()
        store.apply(page(listOf(library(1, "Fiction"), spoken(5, "en"), spoken(6, "en-US"), spoken(7, "fr-CA"), spoken(8, "fr-FR")), 9))
        assertEquals(setOf("en", "fr-CA", "fr-FR"), store.read { filterOptions(it, null) }.languages.toSet(), "a bare tag takes in its variants; without one each variant stays")
        suspend fun filtered(language: String) = store.read { books(it, null, LibraryFilter(language = language)) }.map { it.id }.sorted()
        assertEquals(listOf(5L, 6L), filtered("en"), "a tag matches its variants, as the server's filter does")
        assertEquals(listOf(7L), filtered("fr-CA"))
        assertEquals(emptyList(), languageOptions(listOf("en")), "one language is nothing to filter by")
        assertEquals(listOf("en"), languageOptions(listOf("en", "en-GB")))
    }

    @Test
    fun filesCarryWhatTheirPageShows() = runBlocking {
        val file = """
            {"id":90,"file_type":"m4b","file_role":"main","size_bytes":10,"display_name":"Audio","word_count":80321,
             "audiobook_codec":"AAC-LC","audiobook_bitrate_bps":64000,"abridged":false,"filepath":"/books/a.m4b",
             "release_date":"2020-05-01T00:00:00Z","file_modified_at":"2026-01-02T00:00:00Z","created_at":"2026-01-03T00:00:00Z"}
        """
        val store = CatalogFixture.dune()
        store.apply(page(listOf(bookWithFiles(9, file)), 10))
        val book = assertNotNull(store.read { book(it, 9) })
        val detail = book.files.single()
        assertEquals("2020", book.publishedYear)
        assertEquals("AAC-LC", detail.codec)
        assertEquals(64000, detail.bitrate)
        assertEquals(false, detail.abridged)
        assertEquals("/books/a.m4b", detail.filepath)
        assertEquals(80321, detail.wordCount)
        assertNotNull(detail.modifiedAt)
        assertNotNull(detail.addedAt)
        Unit
    }

    @Test
    fun namesFoldCaseAsSqliteDoes() {
        assertEquals(nocase("Sci-Fi"), nocase("sci-fi"))
        assertNotEquals(nocase("Épique"), nocase("épique"), "NOCASE folds ASCII only")
    }
}
