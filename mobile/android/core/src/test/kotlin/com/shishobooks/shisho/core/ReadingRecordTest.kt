package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalListBookPayload
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import com.shishobooks.shisho.api.shishoapp.StatsPace
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.coroutines.test.runTest
import java.time.Instant
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The reading record offline (#925): changes made on the device show at once
 * over the feed's copy, until the server confirms or refuses them, and
 * Reading Stats count reading not yet synced exactly once.
 */
class ReadingRecordTest {
    private val now = 1_800_000_000.0

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        val books = (1..3).map { id ->
            """
            {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":${id * 10},"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":600}]}}
            """
        }
        apply(
            CatalogFixture.page(
                listOf("""{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""") + books,
                cursor = 2,
            ),
        )
    }

    private suspend fun CatalogStore.status(book: Long) = read { standing(it, book) }.status

    private suspend fun CatalogStore.journalTypes() = read { db -> db.query("SELECT type FROM journal ORDER BY seq") { it.string(0) } }

    private suspend fun CatalogStore.history() = read(::history)

    /** The server's answer to everything in the journal. */
    private suspend fun CatalogStore.answer(result: JournalResultKind, reason: String = "") {
        val rows = pendingJournal("", 500)
        applyJournalResults(rows.map { JournalResult(id = it.eventId, result = result, reason = reason) }, rows, "")
    }

    @Test
    fun aStartShowsAtOnceAndGivesWayToTheServersReadThrough() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        assertEquals("currently_reading", store.status(1))
        assertEquals(listOf("read_through_start"), store.journalTypes())
        val entry = store.history().first()
        assertTrue(entry.pending)
        assertTrue(entry.id < 0)

        // Taken in: it shows until the feed brings the server's Read-through,
        // which it doesn't start a second one beside.
        val began = nowSeconds()
        store.answer(JournalResultKind.Accepted)
        assertEquals("currently_reading", store.status(1))
        store.apply(
            CatalogFixture.page(
                listOf("""{"kind":"read_through","id":7,"read_through":{"id":7,"book_id":1,"begin_day":"2027-01-15","outcome":"underway","paused":false}}"""),
                cursor = 3,
            ),
        )
        assertEquals(1, store.history().size)
        store.feedCaughtUp(began + 1)
        val confirmed = store.history()
        assertEquals(listOf(7L), confirmed.map { it.id })
        assertFalse(confirmed[0].pending)
    }

    @Test
    fun historyShowsThePacesReadingStatsLastSaid() = runTest {
        val store = store()
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":7,"read_through":{"id":7,"book_id":1,"begin_day":"2027-01-01","end_day":"2027-01-09","outcome":"finished","paused":false}}""",
                    """{"kind":"read_through","id":8,"read_through":{"id":8,"book_id":2,"begin_day":"2027-01-10","outcome":"underway","paused":false}}""",
                ),
                cursor = 3,
            ),
        )
        suspend fun paces() = store.history().associate { it.id to it.pace }
        // A server too old to send paces leaves them out.
        store.cache("""{"time_zone":"UTC"}""", now)
        assertEquals(mapOf(7L to null, 8L to null), paces())

        store.cache("""{"time_zone":"UTC","read_through_paces":[{"read_through_id":7,"pace":{"listening_speed":1.35}}]}""", now)
        // A year's copy has none, and hides none.
        store.saveStats(ShishoJson.decodeFromString(StatsResponse.serializer(), """{"time_zone":"UTC","read_through_paces":null}"""), 2027, now)
        assertEquals(mapOf(7L to StatsPace(listeningSpeed = 1.35), 8L to null), paces())
    }

    @Test
    fun deletingAReadThroughNotYetSentDropsItsChoice() = runTest {
        val store = store()
        store.record(ReadingChange.Finish(1), now)
        val id = store.history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)
        assertTrue(store.history().isEmpty())
        assertEquals(emptyList(), store.journalTypes())
    }

    @Test
    fun aRefusedChangeFallsAway() = runTest {
        val store = store()
        store.record(ReadingChange.Rating(2, 18), now)
        assertEquals(18, store.read { standing(it, 2) }.rating)
        store.answer(JournalResultKind.Refused, "The Book doesn't exist, or you can no longer reach it.")
        assertNull(store.read { standing(it, 2) }.rating)
        assertEquals(1, store.read(::journalNotes).size)
    }

    @Test
    fun theTopOfToReadDownloadsInItsOrderWithItsFiles() = runTest {
        val store = store()
        for (id in listOf(1L, 2L)) store.record(ReadingChange.AddToRead(id), now)
        store.record(ReadingChange.MoveToRead(2, null), now)
        val entries = store.read(::toReadDownloadables)
        assertEquals(listOf(2L, 1L), entries.map { it.first })
        assertEquals(listOf(1, 1), entries.map { it.second }, "each Book's audiobook can be downloaded")
    }

    @Test
    fun currentlyReadingDownloadsTheFileEachBookIsReadIn() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Start(3), now)
        store.record(ReadingChange.Pause(3), now)
        store.record(ReadingChange.AddToRead(2), now)
        assertEquals(listOf(10L), store.read(::currentlyReadingFiles), "a paused Book and one on To Read wait")
    }

    @Test
    fun currentlyReadingWaitsToSeeWhichOfABooksFilesIsRead() = runTest {
        val store = store()
        store.apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"book","id":4,"library_id":1,"book":{"id":4,"library_id":1,"title":"Book 4","sort_title":"Book 4",
                     "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[
                      {"id":40,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600},
                      {"id":41,"file_type":"epub","file_role":"main","size_bytes":10}]}}
                    """,
                ),
                cursor = 3,
            ),
        )
        store.record(ReadingChange.Start(4), now)
        assertEquals(emptyList(), store.read(::currentlyReadingFiles), "either File could be the one read")
        store.apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"reading_position","id":41,"reading_position":{"file_id":41,"cfi":"epubcfi(/6/4!/4/2)","seconds":0,
                     "percentage":0.1,"occurred_at":"2027-01-15T07:00:00Z","source":"web_reader"}}
                    """,
                ),
                cursor = 4,
            ),
        )
        assertEquals(listOf(41L), store.read(::currentlyReadingFiles))
    }

    @Test
    fun toReadOrderFollowsMovesMadeOffline() = runTest {
        val store = store()
        for (id in listOf(1L, 2L, 3L)) store.record(ReadingChange.AddToRead(id), now)
        store.record(ReadingChange.MoveToRead(3, null), now)
        store.record(ReadingChange.MoveToRead(1, 2), now)
        assertEquals(listOf(3L, 2L, 1L), store.read(::toReadBooks).map { it.id })
        assertEquals("to_read", store.status(1))

        // Starting a Book takes it off To Read.
        store.record(ReadingChange.Start(2), now)
        assertEquals(listOf(3L, 1L), store.read(::toReadBooks).map { it.id })
    }

    @Test
    fun aListMadeOfflineIsNamedByItsLocalIdUntilTheFeedBringsIt() = runTest {
        val store = store()
        val id = assertNotNull(store.record(ReadingChange.CreateList("Trip", null, ordered = true), now))
        assertTrue(id < 0)
        store.record(ReadingChange.AddToList(id, 2), now)
        store.record(ReadingChange.AddToList(id, 1), now)
        store.record(ReadingChange.MoveInList(id, 1, null), now)
        assertEquals(listOf(1L, 2L), store.read { listOrder(it, id) })
        val payloads = store.read { db -> db.query("SELECT payload FROM journal WHERE type = 'list_add'") { it.string(0) } }
        val ref = ShishoJson.decodeFromString(JournalListBookPayload.serializer(), payloads[0])
        assertNull(ref.listId)
        val localId = assertNotNull(ref.localId)
        assertEquals(localId, store.read { listLocalId(it, id) })

        val began = nowSeconds()
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"list","id":40,"list":{"id":40,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":1,"username":"me"},
                      "permission":"owner","books":[{"book_id":1,"sort_order":1,"added_at":"2027-01-01T00:00:00Z"},
                      {"book_id":2,"sort_order":2,"added_at":"2027-01-01T00:00:00Z"}],"shares":[],"local_id":"$localId"}}
                    """,
                ),
                cursor = 3,
            ),
        )
        assertEquals(40L, store.read { currentListId(it, id, localId) })
        store.feedCaughtUp(began + 1)
        assertEquals(listOf(40L), store.read(::lists).map { it.id })
        // A screen still showing the List by its local id follows it.
        assertEquals(40L, store.read { currentListId(it, id, localId) })
    }

    @Test
    fun aListOpenedByItsLocalIdIsFoundAfterTheFeedReplacesIt() = runTest {
        val store = store()
        val create = ReadingChange.CreateList("Trip", null, ordered = true)
        val id = assertNotNull(store.record(create, now))
        store.record(ReadingChange.AddToList(id, 1), now)
        // The row that opens the List, and the Book's related Lists, know
        // the local id it was made under, so the page needn't look it up.
        assertEquals(create.localId, store.read(::lists).single().localId)
        val related = assertNotNull(store.read { related(it, 1) }).lists.map { it.source }.filterIsInstance<BookRelated.Source.List>().single()
        assertEquals(create.localId, related.localId)
        // So does the Book page's Add to List sheet, which changes it by that id.
        assertEquals(listOf(create.localId), store.read { listChoices(it, 1) }.map { it.localId })

        val began = nowSeconds()
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"list","id":40,"list":{"id":40,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":1,"username":"me"},
                      "permission":"owner","books":[{"book_id":1,"sort_order":1,"added_at":"2027-01-01T00:00:00Z"}],"shares":[],
                      "local_id":"${create.localId}"}}
                    """,
                ),
                cursor = 3,
            ),
        )
        store.feedCaughtUp(began + 1)
        // A page opened by the negative id only now couldn't look the local id up.
        assertNull(store.read { listLocalId(it, id) })
        assertEquals(40L, store.read { currentListId(it, id, create.localId) })
        assertEquals("Trip", store.read { list(it, 40) }?.name)
    }

    @Test
    fun aListChangeMadeAsTheFeedReplacesItsIdGoesToTheServersList() = runTest {
        val store = store()
        val create = ReadingChange.CreateList("Trip", null, ordered = true)
        val id = assertNotNull(store.record(create, now))
        store.record(ReadingChange.AddToList(id, 1), now)
        store.record(ReadingChange.AddToList(id, 2), now)
        val began = nowSeconds()
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"list","id":40,"list":{"id":40,"name":"Trip","is_ordered":true,"default_sort":"manual","owner":{"id":1,"username":"me"},
                      "permission":"owner","books":[{"book_id":1,"sort_order":1,"added_at":"2027-01-01T00:00:00Z"},
                      {"book_id":2,"sort_order":2,"added_at":"2027-01-01T00:00:00Z"}],"shares":[],"local_id":"${create.localId}"}}
                    """,
                ),
                cursor = 3,
            ),
        )
        store.feedCaughtUp(began + 1)

        // The page still holds the negative id the List had when it opened.
        store.record(ReadingChange.MoveInList(id, 2, null, madeAs = create.localId), now)
        store.record(ReadingChange.RemoveFromList(id, 1, madeAs = create.localId), now)
        store.record(ReadingChange.RenameList(id, "Holiday", madeAs = create.localId), now)
        store.record(ReadingChange.DeleteList(id, madeAs = create.localId), now)
        val refs = store.read { db ->
            db.query("SELECT json_extract(payload, '$.list_id'), json_extract(payload, '$.local_id') FROM journal ORDER BY seq") {
                it.longOrNull(0) to it.stringOrNull(1)
            }
        }
        assertEquals(List(4) { 40L to null }, refs)
    }

    @Test
    fun listeningOfflineStartsAndFinishesTheBook() = runTest {
        val store = store()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 3.0, 0.005, now + 3, false, sitting)
        assertNull(store.status(1), "a few seconds don't start a Book")
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        assertEquals("currently_reading", store.status(1))
        store.recordPosition(10, 560.0, 0.93, now + 20, false, sitting)
        assertEquals("read", store.status(1), "the last minute is the end")

        // A Reference Book never starts.
        store.record(ReadingChange.MarkReference(2), now)
        val (other, _) = ListeningRules.play(null, 20, now, 0.0)
        store.recordPosition(20, 30.0, 0.05, now + 30, false, other)
        assertEquals("reference", store.status(2))
    }

    @Test
    fun aStatusChangeThatDeletesTheReadThroughStillShowsItsNotSynced() = runTest {
        val store = store()
        suspend fun pending(book: Long) = store.read { ReadingControlsState.pendingStatus(it, book) }
        assertFalse(pending(2))
        store.record(ReadingChange.MarkReference(2), now)
        assertTrue(pending(2), "Mark as Reference, with no Read-through left to mark")
        store.answer(JournalResultKind.Accepted)
        assertTrue(pending(2), "until the feed brings it back")

        assertFalse(pending(3))
        store.record(ReadingChange.AddToRead(3), now)
        assertTrue(pending(3), "To Read is a status too")
    }

    @Test
    fun aReadThroughStartedByReadingKeepsItsIdSaveToSave() = runTest {
        val store = store()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        val first = store.history().first().id
        store.recordPosition(10, 20.0, 0.03, now + 20, false, sitting)
        assertEquals(listOf(first), store.history().map { it.id })
    }

    @Test
    fun anOfflineRereadIsAPassOfItsOwn() = runTest {
        val store = store()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        store.recordPosition(10, 590.0, 0.98, now + 20, true, sitting)
        store.record(ReadingChange.AddToRead(1), now + 30)
        val (again, _) = ListeningRules.play(null, 10, now + 40, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 52, false, again)
        assertEquals(listOf("underway", "finished"), store.history().map { it.outcome })
    }

    @Test
    fun deletingAnOfflinePassLeavesTheNextOne() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        store.record(ReadingChange.Start(1), now)
        val first = store.history().first { it.outcome == "finished" }.id
        store.record(ReadingChange.DeleteReadThrough(first), now)
        assertEquals(listOf("underway"), store.history().map { it.outcome })
        assertEquals(listOf("read_through_start"), store.journalTypes())
    }

    @Test
    fun deletingAnOfflineMarkAsReadLeavesTheOneMarkedAfterIt() = runTest {
        val store = store()
        store.record(ReadingChange.Finish(1), now)
        store.record(ReadingChange.Finish(1), now + 60)
        // The first made.
        val first = store.history().maxOf { it.id }
        store.record(ReadingChange.DeleteReadThrough(first), now + 120)
        assertEquals(listOf("finished"), store.history().map { it.outcome })
        assertEquals(listOf("read_through_finish"), store.journalTypes())
    }

    @Test
    fun deletingAnOfflineReadThroughLeavesAMarkAsReadAfterItsFinish() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        store.record(ReadingChange.Finish(1), now + 60)
        // The one the start made.
        val first = store.history().maxOf { it.id }
        store.record(ReadingChange.DeleteReadThrough(first), now + 120)
        assertEquals(listOf("finished"), store.history().map { it.outcome })
        assertEquals(listOf("read_through_finish"), store.journalTypes())
    }

    @Test
    fun clearingAPlaceKeepsTheMovesNotSent() = runTest {
        val store = store()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        store.record(ReadingChange.ClearPosition(10), now + 30)
        assertEquals(listOf("reading_position", "position_clear"), store.journalTypes())
        assertEquals("currently_reading", store.status(1))
        assertNull(store.read { localPlace(it, 10) })
        assertEquals(emptyList(), store.read { db -> db.longs("SELECT file_id FROM local_progress") }, "covers stop showing it")
    }

    // The places deleting the Read-through underway takes back

    /**
     * Book 4, with an audiobook and an EPUB to read and a supplement, and its
     * Read-through 7 with outcome, as the feed brings them with the server's
     * place in each File from before now; then this device listens to the
     * audiobook.
     */
    private suspend fun CatalogStore.placesInBook4(outcome: String) {
        val end = if (outcome == "underway") "" else """"end_day":"2027-01-15","""
        fun place(file: Long, cfi: String = "") =
            """{"kind":"reading_position","id":$file,"reading_position":{"file_id":$file,$cfi"seconds":60,"percentage":0.1,
              "occurred_at":"2027-01-15T07:00:00Z","source":"web_reader"}}"""
        apply(
            CatalogFixture.page(
                listOf(
                    """
                    {"kind":"book","id":4,"library_id":1,"book":{"id":4,"library_id":1,"title":"Book 4","sort_title":"Book 4",
                     "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[
                      {"id":40,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600},
                      {"id":41,"file_type":"epub","file_role":"main","size_bytes":10},
                      {"id":42,"file_type":"m4b","file_role":"supplement","size_bytes":10,"audiobook_duration_seconds":600}]}}
                    """,
                    """{"kind":"read_through","id":7,"read_through":{"id":7,"book_id":4,"begin_day":"2027-01-14",$end"outcome":"$outcome","paused":false}}""",
                    place(40), place(41, """"cfi":"epubcfi(/6/4!/4/2)","""), place(42),
                ),
                cursor = 3,
            ),
        )
        val (sitting, _) = ListeningRules.play(null, 40, now, 0.1)
        recordPosition(40, 72.0, 0.12, now + 12, false, sitting)
    }

    /** The Files with a place, this device's own or the server's. */
    private suspend fun CatalogStore.placed() =
        read { db -> db.longs("SELECT file_id FROM local_positions UNION SELECT file_id FROM reading_positions ORDER BY file_id") }

    /** Where Book 4's card and the player would start. */
    private suspend fun CatalogStore.book4Seconds() = read { listenProgress(it, 4, ownDeviceId = "me") }?.seconds

    @Test
    fun deletingTheReadThroughUnderwayOpensTheBookAtTheStartAtOnce() = runTest {
        val store = store()
        store.placesInBook4("underway")
        assertEquals(72.0, store.book4Seconds())
        store.record(ReadingChange.DeleteReadThrough(7), now + 30)
        assertEquals(0.0, store.book4Seconds(), "at once, as the server will")
        assertEquals(listOf(42L), store.placed(), "the ebook's place goes too, and the supplement's stays")
        assertEquals(listOf("reading_position", "read_through_delete"), store.journalTypes(), "the delete alone makes the server reset them")
        assertEquals(emptyList(), store.read { db -> db.longs("SELECT file_id FROM local_progress") }, "covers stop showing it")

        // The server takes the delete in: the Read-through goes, and with it
        // the places in the Book's main Files.
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":7,"deleted":true}""",
                    """{"kind":"reading_position","id":40,"deleted":true}""",
                    """{"kind":"reading_position","id":41,"deleted":true}""",
                ),
                cursor = 4,
            ),
        )
        assertEquals(0.0, store.book4Seconds())
        assertEquals(listOf(42L), store.placed())
    }

    @Test
    fun markingNotStartedOpensTheBookAtTheStartAtOnce() = runTest {
        val store = store()
        store.placesInBook4("underway")
        store.record(ReadingChange.NotStarted(4), now + 30)
        assertEquals(0.0, store.book4Seconds())
        assertEquals(listOf(42L), store.placed())
    }

    @Test
    fun deletingAFinishedReadThroughLeavesThePlaces() = runTest {
        val store = store()
        store.placesInBook4("finished")
        store.record(ReadingChange.DeleteReadThrough(7), now + 30)
        assertEquals(72.0, store.book4Seconds(), "the server resets places only for the one underway")
        assertEquals(listOf(40L, 41L, 42L), store.placed())
    }

    @Test
    fun aPlaceReachedAfterTheDeleteStays() = runTest {
        val store = store()
        store.placesInBook4("underway")
        store.record(ReadingChange.DeleteReadThrough(7), now + 30)
        assertEquals(0.0, store.book4Seconds())
        // Read again, and listen.
        store.record(ReadingChange.Start(4), now + 40)
        val (sitting, _) = ListeningRules.play(null, 40, now + 40, 0.0)
        store.recordPosition(40, 30.0, 0.05, now + 70, false, sitting)
        assertEquals(30.0, store.book4Seconds())

        // The server resets the places reached by the delete, and keeps the
        // one reached since.
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":7,"deleted":true}""",
                    """{"kind":"reading_position","id":41,"deleted":true}""",
                    """
                    {"kind":"reading_position","id":40,"reading_position":{"file_id":40,"seconds":30,"percentage":0.05,
                     "occurred_at":"2027-01-15T08:01:10Z","source":"shisho_app","device_id":"me"}}
                    """,
                ),
                cursor = 4,
            ),
        )
        assertEquals(30.0, store.book4Seconds())
        assertEquals(listOf(40L, 42L), store.placed())
    }

    // The places starting and adding to To Read take back

    @Test
    fun readingAgainOpensTheBookAtTheStartAtOnce() = runTest {
        val store = store()
        store.placesInBook4("finished")
        val recorded = store.recordChange(ReadingChange.Start(4), now + 30)
        assertEquals(setOf(40L, 41L), recorded.resetFiles, "the player goes back with them")
        assertEquals(0.0, store.book4Seconds(), "at once, as the server's start will")
        assertEquals(listOf(42L), store.placed(), "the ebook's place goes too, and the supplement's stays")
        assertEquals(listOf("reading_position", "read_through_start"), store.journalTypes(), "the start alone makes the server reset them")
    }

    @Test
    fun aPlaceReachedAfterReadingAgainStays() = runTest {
        val store = store()
        store.placesInBook4("finished")
        store.record(ReadingChange.Start(4), now + 30)
        val (sitting, _) = ListeningRules.play(null, 40, now + 40, 0.0)
        store.recordPosition(40, 30.0, 0.05, now + 70, false, sitting)
        assertEquals(30.0, store.book4Seconds())
        assertEquals(listOf(40L, 42L), store.placed())

        // The server starts the Read-through, resetting the places reached by then,
        // and keeps the one reached since.
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":8,"read_through":{"id":8,"book_id":4,"begin_day":"2027-01-15","outcome":"underway","paused":false}}""",
                    """{"kind":"reading_position","id":41,"deleted":true}""",
                    """
                    {"kind":"reading_position","id":40,"reading_position":{"file_id":40,"seconds":30,"percentage":0.05,
                     "occurred_at":"2027-01-15T08:01:10Z","source":"shisho_app","device_id":"me"}}
                    """,
                ),
                cursor = 4,
            ),
        )
        assertEquals(30.0, store.book4Seconds())
        assertEquals(listOf(40L, 42L), store.placed())
    }

    @Test
    fun addingAReadBookToToReadOpensItAtTheStartAtOnce() = runTest {
        val store = store()
        store.placesInBook4("finished")
        val recorded = store.recordChange(ReadingChange.AddToRead(4), now + 30)
        assertEquals(setOf(40L, 41L), recorded.resetFiles)
        assertEquals(0.0, store.book4Seconds(), "joining To Read plans a read from the start")
        assertEquals(listOf(42L), store.placed())
    }

    @Test
    fun addingToToReadWhileUnderwayLeavesThePlaces() = runTest {
        val store = store()
        store.placesInBook4("underway")
        val recorded = store.recordChange(ReadingChange.AddToRead(4), now + 30)
        assertEquals(emptySet(), recorded.resetFiles, "the server adds no Book with a Read-through underway")
        assertEquals(72.0, store.book4Seconds())
        assertEquals(listOf(40L, 41L, 42L), store.placed())
    }

    @Test
    fun markingReadLeavesThePlaces() = runTest {
        val store = store()
        store.placesInBook4("underway")
        val recorded = store.recordChange(ReadingChange.Finish(4), now + 30)
        assertEquals(emptySet(), recorded.resetFiles, "ending a Read-through resets nothing on the server")
        assertEquals(72.0, store.book4Seconds())
        assertEquals(listOf(40L, 41L, 42L), store.placed())
    }

    @Test
    fun deletingAReadThroughMadeOfflineDropsEveryChoiceAboutIt() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        val id = store.history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)
        assertTrue(store.history().isEmpty())
        assertEquals(emptyList(), store.journalTypes())
    }

    @Test
    fun aChangeIsConfirmedWhenTheFeedBringsItsBook() = runTest {
        val store = store()
        store.record(ReadingChange.Finish(1), now)
        store.answer(JournalResultKind.Accepted)
        // The server's day differs from the phone's, as with a time zone set.
        store.apply(
            CatalogFixture.page(
                listOf("""{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"end_day":"2000-01-02","outcome":"finished","paused":false}}"""),
                cursor = 3,
            ),
        )
        assertEquals(listOf(9L), store.history().map { it.id })
        assertEquals(0, store.read { db -> db.first("SELECT COUNT(*) FROM journal_applied") { it.int(0) } })
    }

    @Test
    fun aFinishTheFeedBroughtBackIsntShownTwice() = runTest {
        val store = store()
        store.record(ReadingChange.Finish(1), now)
        val day = day(now)
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf("""{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"end_day":"$day","outcome":"finished","paused":false}}"""),
                cursor = 3,
            ),
        )
        assertEquals(listOf(9L), store.history().map { it.id })
    }

    @Test
    fun markingReferenceDissolvesTheReadThroughUnderway() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.MarkReference(1), now)
        assertEquals("reference", store.status(1))
        assertTrue(store.history().isEmpty())
        store.record(ReadingChange.Finish(1), now)
        assertEquals("read", store.status(1))
    }

    @Test
    fun aRefusedListChangeFallsAwayAndTheOthersStay() = runTest {
        val store = store()
        store.record(ReadingChange.AddToRead(1), now)
        store.record(ReadingChange.Rating(2, 12), now)
        val rows = store.pendingJournal("", 10)
        store.applyJournalResults(
            listOf(
                JournalResult(id = rows[0].eventId, result = JournalResultKind.Accepted),
                JournalResult(id = rows[1].eventId, result = JournalResultKind.Refused, reason = "No"),
            ),
            rows, "",
        )
        assertEquals("to_read", store.status(1), "taken in, it shows until the feed brings it")
        assertNull(store.read { standing(it, 2) }.rating)
    }

    // Home

    @Test
    fun recentReferenceListsReferenceBooksOpenedHereLatestFirst() = runTest {
        val store = store()
        store.record(ReadingChange.MarkReference(1), now)
        store.record(ReadingChange.MarkReference(2), now)
        store.noteOpened(10, now)
        store.noteOpened(20, now + 60)
        store.noteOpened(30, now + 120)
        assertEquals(listOf(2L, 1L), store.read { recentReference(it) }.map { it.id }, "only Reference Books")

        store.noteOpened(10, now + 180)
        assertEquals(listOf(1L, 2L), store.read { recentReference(it) }.map { it.id })
        store.clearRecent(listOf(1L))
        assertEquals(listOf(2L), store.read { recentReference(it) }.map { it.id })
        store.record(ReadingChange.RemoveReference(2), now)
        assertTrue(store.read { recentReference(it) }.isEmpty(), "no longer Reference")
        store.record(ReadingChange.MarkReference(2), now)
        store.clearRecent(null)
        assertTrue(store.read { recentReference(it) }.isEmpty())
    }

    @Test
    fun continueCardsGoBackToTheFileUsedLast() = runTest {
        val store = store()
        store.record(ReadingChange.Start(1), now)
        val items = store.read(::continueItems)
        assertEquals(listOf(1L), items.map { it.book.id })
        assertEquals(10L, items.first().fileId)
        assertEquals(true, items.first().listens)

        store.record(ReadingChange.MarkReference(2), now)
        store.noteOpened(20, now)
        assertEquals(listOf(20L), store.read { recentReferenceItems(it) }.map { it.fileId })
    }

    /**
     * Every Book being read has a card, one the app can't open yet included,
     * which shows its progress but can't go on in it. A Book with a File the
     * app opens goes on in that one: an audiobook in the player, or an
     * ebook, comic or PDF in the reader.
     */
    @Test
    fun continueCardsKeepBooksTheAppCantOpenYet() = runTest {
        val store = store()
        // A File Type a plugin added, which this version doesn't open.
        val other = """{"id":40,"file_type":"djvu","file_role":"main","size_bytes":10}"""
        val both = """{"id":50,"file_type":"djvu","file_role":"main","size_bytes":10},{"id":51,"file_type":"m4b","file_role":"main","size_bytes":10}"""
        val epub = """{"id":60,"file_type":"djvu","file_role":"main","size_bytes":10},{"id":61,"file_type":"epub","file_role":"main","size_bytes":10}"""
        val comic = """{"id":70,"file_type":"cbz","file_role":"main","size_bytes":10}"""
        store.apply(
            CatalogFixture.page(
                listOf(
                    CatalogFixture.bookWithFiles(4, other), CatalogFixture.bookWithFiles(5, both), CatalogFixture.bookWithFiles(6, epub),
                    CatalogFixture.bookWithFiles(7, comic),
                ),
                cursor = 3,
            ),
        )
        for (book in listOf(4L, 5L, 6L, 7L, 1L)) store.record(ReadingChange.Start(book), now)
        val items = store.read(::continueItems).associateBy { it.book.id }
        assertEquals(setOf(1L, 4L, 5L, 6L, 7L), items.keys)
        assertEquals(40L, items.getValue(4).fileId)
        assertEquals(false, items.getValue(4).opens, "a File Type this version doesn't open")
        assertEquals(false, items.getValue(4).listens)
        assertEquals(51L, items.getValue(5).fileId, "the audiobook it can open, though the other File comes first")
        assertEquals(true, items.getValue(5).opens)
        assertEquals(61L, items.getValue(6).fileId, "the ebook it can open, though the other File comes first")
        assertEquals(true, items.getValue(6).opens)
        assertEquals(false, items.getValue(6).listens)
        assertEquals(true, items.getValue(7).opens, "a comic opens in the page reader")
        assertEquals(false, items.getValue(7).listens)
        assertEquals(true, items.getValue(1).opens)

        // Download Currently Reading leaves out a File the app can't open,
        // even one with a place.
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"reading_position","id":40,"reading_position":{"file_id":40,"seconds":0,"percentage":0.1,
                     "occurred_at":"2027-01-15T07:00:00Z","source":"web_reader"}}""",
                ),
                cursor = 4,
            ),
        )
        assertEquals(setOf(10L, 51L, 61L, 70L), store.read(::currentlyReadingFiles).toSet())
    }

    // Reading Stats

    private suspend fun CatalogStore.cache(json: String, fetchedAt: Double) =
        saveStats(ShishoJson.decodeFromString(StatsResponse.serializer(), json), null, fetchedAt)

    private suspend fun CatalogStore.allTime(): ReadingStats = assertNotNull(read { stats(it, null, "me") })

    @Test
    fun readingStatsCountUnsyncedReadingOnce() = runTest {
        val store = store()
        store.cache(
            """
            {"year":null,"years":[2027],"time_zone":"UTC","totals":{"finished":1,"rereads":0,"did_not_finish":0,"reading_seconds":0,
              "listening_seconds":600,"words_read":0,"average_rating":null},"pace":{},"periods":[{"year":2027,"month":null,"finished":1,
              "reading_seconds":0,"listening_seconds":600}],"genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],
              "places":[{"source":"shisho_app","device_id":"me","device_name":"iPhone","reading_seconds":0,"listening_seconds":600}]}
            """,
            now,
        )

        // Ten minutes listened offline, sent in two snapshots of one sitting.
        val start = 1_800_000_000.0
        store.saveSitting(null, FinishedSession("sit-1", 10, start, start + 300, 0.0, 0.5, 300))
        assertEquals(900, store.allTime().stats.totals.listeningSeconds)
        assertEquals(900, store.allTime().stats.places.first().listeningSeconds)

        // The first snapshot is taken in and Reading Stats fetched again,
        // counting it; the second adds only what's new.
        store.answer(JournalResultKind.Accepted)
        // A second on, as a fetch after the journal's answer always is.
        val refetched = nowSeconds() + 1
        store.cache(
            """
            {"year":null,"years":[2027],"time_zone":"UTC","totals":{"finished":1,"rereads":0,"did_not_finish":0,"reading_seconds":0,
              "listening_seconds":900,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
              "kinds":[],"ratings":[],"places":[]}
            """,
            refetched,
        )
        assertEquals(900, store.allTime().stats.totals.listeningSeconds, "not counted twice once the copy has it")
        store.statsCaughtUp()
        store.saveSitting(null, FinishedSession("sit-1", 10, start, start + 600, 0.0, 1.0, 600))
        assertEquals(1200, store.allTime().stats.totals.listeningSeconds)
        assertEquals(300, store.allTime().unsyncedSeconds)
    }

    @Test
    fun readingStatsSplitUnsyncedReadingAtMidnightAsTheServerDoes() = runTest {
        val store = store()
        store.cache(
            """
            {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
              "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
              "kinds":[],"ratings":[],"places":[]}
            """,
            now,
        )
        // An hour listened from 11:30pm on New Year's Eve, half in each year.
        val start = Instant.parse("2026-12-31T23:30:00Z").epochSecond.toDouble()
        store.saveSitting(null, FinishedSession("nye", 10, start, start + 3600, 0.0, 0.5, 3600))
        val stats = store.allTime().stats
        assertEquals(3600, stats.totals.listeningSeconds)
        assertEquals(1800, stats.periods.first { it.year == 2026L }.listeningSeconds)
        assertEquals(1800, stats.periods.first { it.year == 2027L }.listeningSeconds)
        assertEquals(listOf(2027L, 2026L), stats.years)
        assertEquals(3600, store.allTime().unsyncedSeconds)
    }

    @Test
    fun readingStatsCountFinishesMadeOffline() = runTest {
        val store = store()
        store.cache(
            """
            {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
              "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
              "kinds":[],"ratings":[],"places":[]}
            """,
            now,
        )
        store.record(ReadingChange.Finish(1), now)
        store.record(ReadingChange.Start(2), now)
        store.record(ReadingChange.Abandon(2), now)
        val totals = store.allTime().stats.totals
        assertEquals(1, totals.finished)
        assertEquals(1, totals.didNotFinish)
    }

    /** Reading Stats for year, or all time, fetched with finished Books finished and rereads of them. */
    private suspend fun CatalogStore.cacheStats(year: Long?, finished: Long = 0, rereads: Long = 0) = saveStats(
        ShishoJson.decodeFromString(
            StatsResponse.serializer(),
            """
            {"year":${year ?: "null"},"years":[],"time_zone":"UTC","totals":{"finished":$finished,"rereads":$rereads,
              "did_not_finish":0,"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],
              "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]}
            """,
        ),
        year, now,
    )

    private suspend fun CatalogStore.totals(year: Long?) = assertNotNull(read { stats(it, year, "me") }).stats.totals

    @Test
    fun readingStatsCountARereadMadeEntirelyOffline() = runTest {
        val store = store()
        store.cacheStats(null)
        store.record(ReadingChange.Finish(1), now)
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        assertEquals(2, store.totals(null).finished)
        assertEquals(1, store.totals(null).rereads)
    }

    @Test
    fun readingStatsCountAnOfflineRereadOfAFinishSynced() = runTest {
        val store = store()
        // Finished in June, as the copy counts.
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"begin_day":"2026-06-01","end_day":"2026-06-10",
                      "outcome":"finished","paused":false}}""",
                ),
                cursor = 3,
            ),
        )
        store.cacheStats(null, finished = 1)
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        assertEquals(2, store.totals(null).finished)
        assertEquals(1, store.totals(null).rereads)
    }

    @Test
    fun aFinishSyncedAfterAnOfflineOneIsTheReread() = runTest {
        val store = store()
        // Another device finished Book 1 on a later day than this one, as the
        // feed brings it; once both reach the server, its is the reread.
        store.record(ReadingChange.Finish(1), now)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"read_through","id":9,"read_through":{"id":9,"book_id":1,"begin_day":"2027-02-01","end_day":"2027-02-02",
                      "outcome":"finished","paused":false}}""",
                ),
                cursor = 3,
            ),
        )
        store.cacheStats(null, finished = 1)
        assertEquals(2, store.totals(null).finished)
        assertEquals(1, store.totals(null).rereads)
    }

    @Test
    fun aYearOnlyCountsTheRereadsFinishedInIt() = runTest {
        val store = store()
        store.cacheStats(2026)
        store.cacheStats(2027)
        val december = assertNotNull(timestamp("2026-12-20T18:00:00Z"))
        store.record(ReadingChange.Finish(1), december)
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.Finish(1), now)
        assertEquals(1, store.totals(2026).finished)
        assertEquals(0, store.totals(2026).rereads)
        assertEquals(1, store.totals(2027).finished)
        assertEquals(1, store.totals(2027).rereads)
    }

    /** A place is at the end of its File where the server's locatorAtEnd says so. */
    @Test
    fun aPlaceIsAtTheEndByTheServersRule() {
        val audio = LayerFile(1, supplement = false, duration = 120.0)
        assertTrue(ReadingLayer.reachesEnd(audio, 60.0, null))
        assertFalse(ReadingLayer.reachesEnd(audio, 59.9, null))
        assertFalse(ReadingLayer.reachesEnd(LayerFile(1, supplement = false, duration = 60.0), 59.0, null))
        val pages = LayerFile(1, supplement = false, pageCount = 20)
        assertTrue(ReadingLayer.reachesEnd(pages, null, 19))
        assertFalse(ReadingLayer.reachesEnd(pages, null, 18))
        // A page is judged by the page count alone: without one, the source
        // says when it's at the end, whatever seconds come with it.
        assertFalse(ReadingLayer.reachesEnd(audio, 70.0, 0))
    }

    // Local progress

    private suspend fun CatalogStore.localProgress() =
        read { db -> db.query("SELECT file_id, percentage FROM local_progress ORDER BY file_id") { it.long(0) to it.double(1) } }

    @Test
    fun localProgressKeepsThisDevicesPlaceToTheWholePercent() = runTest {
        val store = store()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 74.04, 0.1234, now + 12, false, sitting)
        assertEquals(listOf(10L to 0.12), store.localProgress())
        // The Book's cover shows it once a Read-through is underway.
        assertEquals(0.12, store.read { bookSummaries(it, listOf(1L)) }[1]?.progress)
        store.recordPosition(10, 60.0, 0.1, now + 60, false, sitting)
        assertEquals(listOf(10L to 0.1), store.localProgress())
    }

    private suspend fun CatalogStore.startReadThrough() = apply(
        CatalogFixture.page(
            listOf("""{"kind":"read_through","id":7,"read_through":{"id":7,"book_id":1,"begin_day":"2027-01-15","outcome":"underway","paused":false}}"""),
            cursor = 3,
        ),
        ownDeviceId = "me",
    )

    /** Another device's place for file 10, at the time at, as the feed brings it. */
    private suspend fun CatalogStore.serverPosition(percentage: Double, at: String, device: String) = apply(
        CatalogFixture.page(
            listOf(
                """{"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":${percentage * 600},"percentage":$percentage,
                  "occurred_at":"$at","source":"web_player","device_id":"$device"}}""",
            ),
            cursor = (3..1000).random().toLong(),
        ),
        ownDeviceId = "me",
    )

    private suspend fun CatalogStore.coverProgress() = read { bookSummaries(it, listOf(1L)) }[1L]?.progress

    /** Where the Book's card and the player would start. */
    private suspend fun CatalogStore.cardSeconds() = read { listenProgress(it, 1, ownDeviceId = "me") }?.seconds

    /** While this device has moves to send, its own place is the one shown, with the other device's offered. */
    @Test
    fun theCoverKeepsThisDevicesUnsentPlace() = runTest {
        val store = store()
        store.startReadThrough()
        store.recordPosition(10, 300.0, 0.5, now, false, null)
        store.serverPosition(0.33, "2027-01-15T09:00:00Z", "web")
        assertEquals(300.0, store.cardSeconds())
        assertEquals(0.5, store.coverProgress())
    }

    /** Another device's place kept as an offer while this one had moves to send leaves this device's shown once they're sent. */
    @Test
    fun theCoverKeepsThisDevicesPlaceWithAnOffer() = runTest {
        val store = store()
        store.startReadThrough()
        store.recordPosition(10, 300.0, 0.5, now, false, null)
        store.serverPosition(0.33, "2027-01-15T09:00:00Z", "web")
        store.answer(JournalResultKind.Accepted)
        store.apply(CatalogFixture.page(emptyList(), cursor = 900), ownDeviceId = "me")
        assertEquals(300.0, store.cardSeconds())
        assertEquals(0.5, store.coverProgress())
    }

    /** A place another device left before this one began moving is older than this device's, which stays the one shown. */
    @Test
    fun theCoverKeepsThisDevicesPlaceOverAnOlderOne() = runTest {
        val store = store()
        store.startReadThrough()
        store.serverPosition(0.33, "2027-01-15T09:00:00Z", "web")
        store.recordPosition(10, 300.0, 0.5, now, false, null)
        store.answer(JournalResultKind.Accepted)
        store.serverPosition(0.33, "2027-01-15T09:00:00Z", "web")
        assertEquals(0.5, store.coverProgress())
    }

    @Test
    fun anotherDevicesNewerPlaceTakesOverTheCoverUntilTheUserStaysHere() = runTest {
        val store = store()
        store.recordPosition(10, 12.0, 0.02, now, false, null)
        store.answer(JournalResultKind.Accepted)
        store.apply(
            CatalogFixture.page(
                listOf(
                    """{"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":300,"percentage":0.5,
                      "occurred_at":"2027-01-16T00:00:00Z","source":"kobo","device_id":"kobo","device_name":"Kobo"}}""",
                ),
                cursor = 3,
            ),
            ownDeviceId = "me",
        )
        assertEquals(emptyList(), store.localProgress(), "the server's newer place shows")
        store.resolveOffer(10)
        assertEquals(listOf(10L to 0.02), store.localProgress(), "staying here shows this device's again")
    }
}
