package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedAccess
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import java.nio.file.Files
import kotlin.io.path.absolutePathString

/** A fresh copy of a catalog, and feed entries to put in it. */
internal object CatalogFixture {
    fun store(): CatalogStore = CatalogStore(Files.createTempDirectory("catalog").resolve("catalog.sqlite").absolutePathString())

    fun page(json: String): FeedResponse = ShishoJson.decodeFromString(FeedResponse.serializer(), json)

    fun page(entries: List<String>, cursor: Long, hasMore: Boolean = false): FeedResponse =
        page("""{"entries":[${entries.joinToString(",")}],"cursor":$cursor,"has_more":$hasMore}""")

    fun library(id: Int, name: String, sort: String = "", namespaces: List<String> = emptyList()): String =
        """{"kind":"library","id":$id,"library_id":$id,"library":{"id":$id,"name":"$name","cover_aspect_ratio":"book","sort_spec":"$sort","tag_namespaces":${namesJson(namespaces)}}}"""

    fun book(id: Int, title: String, library: Int = 1, extra: String = ""): String = """
        {"kind":"book","id":$id,"library_id":$library,"book":{"id":$id,"library_id":$library,"title":"$title","sort_title":"$title",
         "created_at":"2026-01-01T00:00:00Z","description":"About $title.",
         "authors":[{"person_id":1,"name":"Frank Herbert","sort_name":"Herbert, Frank"}],
         "series":[{"series_id":1,"name":"Dune Chronicles","sort_name":"Dune Chronicles","number":$id}],
         "genres":[{"genre_id":1,"name":"Science Fiction"}],"tags":[{"tag_id":1,"name":"Desert"}],
         "files":[{"id":${id * 10},"file_type":"epub","file_role":"main","size_bytes":10,"display_name":"$title.epub",
           "publisher":{"publisher_id":1,"name":"Chilton"},"identifiers":[{"type":"isbn_13","value":"978044101359$id"}],
           "narrators":[{"person_id":2,"name":"Scott Brick","sort_name":"Brick, Scott"}]}],"cover_version":"$id-1"$extra}}
    """

    /** A Book whose Files are given as JSON. */
    fun bookWithFiles(id: Int, files: String): String = """
        {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
         "created_at":"2026-01-01T00:00:00Z","authors":[],"series":[],"genres":[],"tags":[],"files":[$files],"cover_version":""}}
    """

    val resources = listOf(
        """{"kind":"series","id":1,"library_id":1,"series":{"id":1,"library_id":1,"name":"Dune Chronicles","sort_name":"Dune Chronicles","description":"Arrakis.","aliases":["Dune Saga"]}}""",
        """{"kind":"person","id":1,"library_id":1,"person":{"id":1,"library_id":1,"name":"Frank Herbert","sort_name":"Herbert, Frank","aliases":["F. P. Herbert"]}}""",
        """{"kind":"person","id":2,"library_id":1,"person":{"id":2,"library_id":1,"name":"Scott Brick","sort_name":"Brick, Scott","aliases":[]}}""",
        """{"kind":"genre","id":1,"library_id":1,"genre":{"id":1,"library_id":1,"name":"Science Fiction","aliases":["SF"]}}""",
        """{"kind":"tag","id":1,"library_id":1,"tag":{"id":1,"library_id":1,"name":"Desert","aliases":[]}}""",
    )

    fun access(libraries: List<Long>, lists: List<Long> = emptyList(), behind: List<Long> = emptyList()) =
        FeedAccess(libraryIds = libraries, listIds = lists, behindLibraryIds = behind)

    /** A store holding two Dune Books and what they name. */
    suspend fun dune(access: FeedAccess? = access(listOf(1))): CatalogStore = store().apply {
        startOverIfNeeded()
        apply(page(listOf(library(1, "Fiction"), book(1, "Dune"), book(2, "Dune Messiah")) + resources, cursor = 9), access = access)
    }
}
