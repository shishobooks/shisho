package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.FeedResponse
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

/**
 * Bookmarks in one account's database: made, edited, and deleted offline
 * through the journal (ADR 0024), and brought in by the feed, including
 * those made on the web.
 */
class BookmarkStoreTest {
    private val now = 1_800_000_000.0

    private suspend fun harbor(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(
            CatalogFixture.page(
                """
                {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
                 {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],
                  "files":[{"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600,"chapters":[]}]}}],
                 "cursor":2}
                """,
            ),
        )
    }

    private suspend fun CatalogStore.bookmarks() = read { bookmarks(it, 5) }

    private suspend fun CatalogStore.journal(): List<Pair<String, JsonObject>> = read { db ->
        db.query("SELECT type, payload FROM journal ORDER BY seq") { it.string("type") to ShishoJson.parseToJsonElement(it.string("payload")).jsonObject }
    }

    private suspend fun CatalogStore.rows() = pendingJournal("", 100)

    private suspend fun CatalogStore.answer(rows: List<JournalRow>, kind: JournalResultKind) =
        applyJournalResults(rows.map { JournalResult(id = it.eventId, result = kind, reason = "gone") }, rows, "")

    private suspend fun CatalogStore.count() = read { db -> db.first("SELECT COUNT(*) FROM bookmarks") { it.int(0) } }

    private fun feedBookmark(id: Int, seconds: Double = 83.5, note: String? = null, localId: String? = null, deleted: Boolean = false, cursor: Int): FeedResponse {
        if (deleted) return CatalogFixture.page("""{"entries":[{"kind":"bookmark","id":$id,"deleted":true}],"cursor":$cursor}""")
        val noteJson = note?.let { "\"$it\"" } ?: "null"
        val localJson = localId?.let { "\"$it\"" } ?: "null"
        return CatalogFixture.page(
            """{"entries":[{"kind":"bookmark","id":$id,"bookmark":{"id":$id,"file_id":5,"seconds":$seconds,"note":$noteJson,
              "created_at":"2026-05-01T10:00:00Z","local_id":$localJson}}],"cursor":$cursor}""",
        )
    }

    private fun JsonObject.string(key: String) = get(key)?.jsonPrimitive?.content

    @Test
    fun aBookmarkMadeHereIsTheSameOneWhenTheFeedBringsItBack() = runTest {
        val store = harbor()
        val made = store.addBookmark(5, 83.5, "  the twist  ", now)
        assertEquals(listOf<String?>("the twist"), store.bookmarks().map { it.note })
        assertNull(made.serverId)
        val events = store.journal()
        assertEquals(listOf("bookmark_create"), events.map { it.first })
        assertEquals(made.id, events[0].second.string("local_id"))
        assertEquals(83.5, events[0].second["seconds"]?.jsonPrimitive?.double)
        assertEquals("the twist", events[0].second.string("note"))

        store.answer(store.rows(), JournalResultKind.Accepted)
        store.apply(feedBookmark(42, note = "the twist", localId = made.id, cursor = 3))
        val listed = store.bookmarks()
        assertEquals(1, listed.size)
        assertEquals(made.id, listed[0].id)
        assertEquals(42L, listed[0].serverId)

        // It's still named by the id it was made under, which can't name
        // another Bookmark, even after the server is restored from a backup.
        store.editBookmarkNote(made.id, "the real twist", now)
        val edit = store.journal()
        assertEquals(listOf("bookmark_note"), edit.map { it.first })
        assertEquals(made.id, edit[0].second.string("local_id"))
        assertNull(edit[0].second["bookmark_id"])
        assertEquals(listOf<String?>("the real twist"), store.bookmarks().map { it.note })
    }

    @Test
    fun aBookmarkFromTheWebIsEditedAndDeletedByItsServerId() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, seconds = 12.0, note = "web", cursor = 3))
        assertEquals(listOf(12.0), store.bookmarks().map { it.seconds })

        val id = assertNotNull(store.bookmarks().firstOrNull()).id
        store.editBookmarkNote(id, "", now)
        assertEquals(listOf<String?>(null), store.bookmarks().map { it.note })
        store.deleteBookmark(id, now)
        assertEquals(emptyList(), store.bookmarks())
        // The note edit is moot once deleted.
        val events = store.journal()
        assertEquals(listOf("bookmark_delete"), events.map { it.first })
        assertEquals(43L, events[0].second["bookmark_id"]?.jsonPrimitive?.long)

        // The feed bringing it again before the delete is sent doesn't bring
        // it back; the feed's delete removes it for good.
        store.apply(feedBookmark(43, seconds = 12.0, note = "web", cursor = 4))
        assertEquals(emptyList(), store.bookmarks())
        store.answer(store.rows(), JournalResultKind.Accepted)
        store.apply(feedBookmark(43, deleted = true, cursor = 5))
        assertEquals(0, store.count())
    }

    @Test
    fun deletingABookmarkNotYetSentStillSendsADelete() = runTest {
        val store = harbor()
        val made = store.addBookmark(5, 10.0, null, now)
        val inFlight = store.rows()
        store.editBookmarkNote(made.id, "note", now)
        store.deleteBookmark(made.id, now)
        assertEquals(emptyList(), store.bookmarks())
        val events = store.journal()
        assertEquals(listOf("bookmark_delete"), events.map { it.first })
        assertEquals(made.id, events[0].second.string("local_id"))

        // The create in flight lands, and the feed brings it before the
        // delete is sent: it stays hidden.
        store.answer(inFlight, JournalResultKind.Accepted)
        store.apply(feedBookmark(42, seconds = 10.0, localId = made.id, cursor = 3))
        assertEquals(emptyList(), store.bookmarks())
        // Once the delete is taken in, the Bookmark is gone for good.
        store.answer(store.rows(), JournalResultKind.Accepted)
        assertEquals(0, store.count())
    }

    @Test
    fun aBookmarkDeletedElsewhereBeforeTheFeedBroughtItGoes() = runTest {
        val store = harbor()
        store.addBookmark(5, 10.0, null, now)
        store.apply(CatalogFixture.page("""{"entries":[],"cursor":3,"has_more":false}"""))
        assertEquals(1, store.bookmarks().size, "still waiting to be sent")
        store.answer(store.rows(), JournalResultKind.Accepted)
        store.apply(feedBookmark(42, deleted = true, cursor = 4))
        assertEquals(emptyList(), store.bookmarks())
    }

    @Test
    fun anUnsentNoteStaysOverTheFeeds() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, note = "web", cursor = 3))
        val id = assertNotNull(store.bookmarks().firstOrNull()).id
        store.editBookmarkNote(id, "first", now)
        store.editBookmarkNote(id, "mine", now)
        assertEquals(listOf("bookmark_note"), store.journal().map { it.first }, "a later edit replaces an unsent one")
        store.apply(feedBookmark(43, note = "web", cursor = 4))
        assertEquals(listOf<String?>("mine"), store.bookmarks().map { it.note })

        store.answer(store.rows(), JournalResultKind.Accepted)
        store.apply(feedBookmark(43, note = "newer on the web", cursor = 5))
        assertEquals(listOf<String?>("newer on the web"), store.bookmarks().map { it.note })
    }

    @Test
    fun anOlderEditTakenInShowsTheServersNote() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, note = "web", cursor = 3))
        val id = assertNotNull(store.bookmarks().firstOrNull()).id
        store.editBookmarkNote(id, "offline", now)
        store.apply(feedBookmark(43, note = "later on the web", cursor = 4))
        assertEquals(listOf<String?>("offline"), store.bookmarks().map { it.note })
        // Taken in, the edit shows until the feed says otherwise: the server
        // sends the Bookmark again when it kept a later note.
        store.answer(store.rows(), JournalResultKind.Accepted)
        assertEquals(listOf<String?>("offline"), store.bookmarks().map { it.note })
        store.apply(feedBookmark(43, note = "later on the web", cursor = 5))
        assertEquals(listOf<String?>("later on the web"), store.bookmarks().map { it.note })
    }

    @Test
    fun aServerIdReusedAfterARestoreIsAnotherBookmark() = runTest {
        val store = harbor()
        val made = store.addBookmark(5, 10.0, "mine", now)
        store.answer(store.rows(), JournalResultKind.Accepted)
        store.apply(feedBookmark(42, seconds = 10.0, note = "mine", localId = made.id, cursor = 3))
        store.deleteBookmark(made.id, now)
        store.startOverIfNeeded(serverSaidSo = true)
        store.apply(feedBookmark(42, seconds = 99.0, note = "theirs", cursor = 5))
        assertEquals(listOf<String?>("theirs"), store.bookmarks().map { it.note })
        val events = store.journal()
        assertEquals(listOf("bookmark_delete"), events.map { it.first })
        assertEquals(made.id, events[0].second.string("local_id"))
    }

    @Test
    fun aRefusedCreateDropsTheBookmark() = runTest {
        val store = harbor()
        store.addBookmark(5, 10.0, null, now)
        store.answer(store.rows(), JournalResultKind.Refused)
        assertEquals(emptyList(), store.bookmarks())
    }

    @Test
    fun aRefusedDeleteShowsTheBookmarkAgain() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, note = "web", cursor = 3))
        store.deleteBookmark("server-43", now)
        assertEquals(emptyList(), store.bookmarks())
        store.answer(store.rows(), JournalResultKind.Refused)
        assertEquals(listOf<String?>("web"), store.bookmarks().map { it.note })
    }

    @Test
    fun startingOverKeepsOnlyWhatTheServerHasOrIsPending() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, cursor = 3))
        store.apply(feedBookmark(44, seconds = 20.0, cursor = 4))
        val pending = store.addBookmark(5, 30.0, null, now)
        // An edit waiting to go doesn't keep one the server no longer has.
        store.editBookmarkNote("server-43", "edited", now)
        store.startOverIfNeeded(serverSaidSo = true)
        store.apply(feedBookmark(44, seconds = 20.0, cursor = 6))
        assertEquals(listOf(20.0, 30.0), store.bookmarks().map { it.seconds })
        assertEquals(pending.id, store.bookmarks().last().id)
    }

    @Test
    fun aServerIdReusedForAnotherPhonesBookmarkApplies() = runTest {
        val store = harbor()
        store.apply(feedBookmark(42, seconds = 10.0, note = "web", cursor = 3))
        store.apply(feedBookmark(42, seconds = 99.0, note = "other phone", localId = "other-phone-uuid", cursor = 4))
        val listed = store.bookmarks()
        assertEquals(listOf<String?>("other phone"), listed.map { it.note })
        assertEquals(42L, listed.first().serverId)
    }

    @Test
    fun aResentEditDoesntReplaceTheFeedsNote() = runTest {
        val store = harbor()
        store.apply(feedBookmark(43, note = "web", cursor = 3))
        val id = assertNotNull(store.bookmarks().firstOrNull()).id
        store.editBookmarkNote(id, "mine", now)
        store.apply(feedBookmark(43, note = "later on the web", cursor = 4))
        store.answer(store.rows(), JournalResultKind.Duplicate)
        assertEquals(listOf<String?>("later on the web"), store.bookmarks().map { it.note })
    }

    @Test
    fun aDeleteByAServerIdReusedAfterARestoreIsDropped() = runTest {
        val store = harbor()
        store.apply(feedBookmark(42, seconds = 10.0, note = "web", cursor = 3))
        store.deleteBookmark("server-42", now)
        assertEquals(listOf("bookmark_delete"), store.journal().map { it.first })
        store.apply(feedBookmark(42, seconds = 99.0, note = "other phone", localId = "other-phone-uuid", cursor = 4))
        assertEquals(0, store.journal().size)
        assertEquals(listOf<String?>("other phone"), store.bookmarks().map { it.note })
    }

    @Test
    fun aListeningFileNamesItsPersons() = runTest {
        val store = harbor()
        store.apply(
            CatalogFixture.page(
                """
                {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[{"person_id":7,"name":"Ann Author","sort_name":"Author, Ann"}],
                  "series":[],"genres":[],"tags":[],
                  "files":[{"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600,"chapters":[],
                  "narrators":[{"person_id":8,"name":"Ned Narrator","sort_name":"Narrator, Ned"},{"person_id":9,"name":"Nia Voice","sort_name":"Voice, Nia"}]}]}}],
                 "cursor":3}
                """,
            ),
        )
        val file = assertNotNull(store.read { listeningFile(it, 5) })
        assertEquals(listOf(7L), file.authors.map { it.personId })
        assertEquals(listOf("Ned Narrator", "Nia Voice"), file.narrators)
        assertEquals(listOf(8L, 9L), file.narratorIds)
    }
}
