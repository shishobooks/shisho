package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull

/**
 * A feed page, and a change recorded here, rebuilds only the part of the
 * reading layer it names, and leaves exactly what rebuilding everything
 * would.
 */
class ReadingLayerScopeTest {
    private val now = 1_800_000_000.0

    private fun audiobook(id: Int, role: String = "main") = """
        {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":${id * 10},"file_type":"m4b","file_role":"$role",
         "size_bytes":10,"audiobook_duration_seconds":600}]}}
    """

    private fun userBook(id: Int, rating: Int? = null, toRead: Int? = null, reference: Boolean = false) =
        """{"kind":"user_book","id":$id,"user_book":{"book_id":$id,"rating":${rating ?: "null"},"to_read_position":${toRead ?: "null"},"reference":$reference}}"""

    private fun readThrough(id: Int, book: Int?, outcome: String, begin: String? = "2026-05-01", end: String? = null) =
        """{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":${book ?: "null"},"begin_day":${begin?.let { "\"$it\"" } ?: "null"},
        "end_day":${end?.let { "\"$it\"" } ?: "null"},"outcome":"$outcome","paused":false,"book_title":"Book","book_authors":[]}}"""

    private fun list(id: Int, name: String, ordered: Boolean, books: List<Int>, localId: String? = null): String {
        val members = books.mapIndexed { i, book ->
            """{"book_id":$book,"sort_order":${if (ordered) i + 1 else "null"},"added_at":"2026-0${i % 9 + 1}-01T00:00:00Z"}"""
        }.joinToString(",")
        return """{"kind":"list","id":$id,"list":{"id":$id,"name":"$name","is_ordered":$ordered,"default_sort":"${if (ordered) "manual" else "added_at_desc"}",
            "owner":{"id":1,"username":"me"},"permission":"owner","books":[$members],"shares":[]${localId?.let { ""","local_id":"$it"""" } ?: ""}}}"""
    }

    /**
     * A List as the server sends it, in its order: each member is a Book and
     * the hour after the start of 2026 it was added, given newest first for
     * an unordered List, and in place order for an ordered one.
     */
    private fun feedList(id: Int, ordered: Boolean, members: List<Pair<Int, Int>>, localId: String? = null): String {
        val books = members.withIndex().joinToString(",") { (index, member) ->
            val added = java.time.Instant.ofEpochSecond(1_767_225_600L + member.second * 3600L)
            """{"book_id":${member.first},"sort_order":${if (ordered) index + 1 else "null"},"added_at":"$added"}"""
        }
        return """{"kind":"list","id":$id,"list":{"id":$id,"name":"List $id","is_ordered":$ordered,"default_sort":"${if (ordered) "manual" else "added_at_desc"}",
            "owner":{"id":1,"username":"me"},"permission":"owner","books":[$books],"shares":[]${localId?.let { ""","local_id":"$it"""" } ?: ""}}}"""
    }

    /** The hour a Book was added at, as a moment to record a change at. */
    private fun hour(hour: Int) = 1_767_225_600.0 + hour * 3600

    /** Records every row written to a List's Books from here on, as table:book, for written. */
    private suspend fun CatalogStore.watchListWrites() = write { db ->
        db.run("CREATE TABLE written (row TEXT NOT NULL)")
        for (table in listOf("list_books", "synced_list_books")) {
            for ((event, row) in listOf("INSERT" to "NEW", "UPDATE" to "NEW", "DELETE" to "OLD")) {
                db.run("CREATE TRIGGER ${table}_${event.lowercase()} AFTER $event ON $table BEGIN INSERT INTO written VALUES ('$table:' || $row.book_id); END")
            }
        }
    }

    /** The rows written since the last call. */
    private suspend fun CatalogStore.written(): List<String> = write { db ->
        db.query("SELECT row FROM written ORDER BY row") { it.string(0) }.also { db.execute("DELETE FROM written") }
    }

    private var cursor = 1L

    private suspend fun CatalogStore.page(vararg entries: String) = apply(CatalogFixture.page(entries.toList(), cursor = ++cursor))

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        page(
            """{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""",
            *(1..14).map(::audiobook).toTypedArray(),
            userBook(1, rating = 12, toRead = 1), userBook(2, toRead = 2), userBook(3, toRead = 3), userBook(4, rating = 20),
            userBook(6, rating = 8),
            readThrough(70, 4, "finished", end = "2026-05-09"), readThrough(71, 5, "underway"), readThrough(72, null, "finished", end = "2026-01-02"),
            list(40, "Favorites", ordered = true, books = listOf(1, 2, 3, 4)), list(41, "Someday", ordered = false, books = listOf(5, 6)),
        )
    }

    /** What screens read of the reading record, row by row. */
    private suspend fun CatalogStore.layer(): List<List<String>> = read { db ->
        listOf(
            db.query("SELECT book_id, rating, to_read_position, reference, page_flow FROM user_books ORDER BY book_id") { it.columns(5) },
            db.query(
                """
                SELECT id, book_id, begin_day, end_day, outcome, paused, last_read_at, book_title, book_authors, pending, ended_here
                FROM read_throughs ORDER BY id
                """,
            ) { it.columns(11) },
            db.query(
                "SELECT id, local_id, name, description, is_ordered, default_sort, owner_id, owner_name, permission, shares, pending FROM lists ORDER BY id",
            ) { it.columns(11) },
            db.query("SELECT list_id, book_id, sort_order, added_at, tiebreak FROM list_books ORDER BY list_id, book_id") { it.columns(5) },
        )
    }

    private fun Row.columns(count: Int) = (0 until count).joinToString("|") { stringOrNull(it) ?: "∅" }

    /** The layer matches what rebuilding everything leaves. */
    private suspend fun CatalogStore.assertWhole(step: String) {
        val partial = layer()
        write { rebuildLayer(it) }
        assertEquals(layer(), partial, "after $step")
    }

    /** Records change and checks the layer against rebuilding everything. */
    private suspend fun CatalogStore.recordWhole(change: ReadingChange, at: Double = now): Long? {
        val made = record(change, at)
        assertWhole("recording $change")
        return made
    }

    private suspend fun CatalogStore.localReadThrough(book: Long): Long =
        assertNotNull(read { db -> db.first("SELECT id FROM read_throughs WHERE book_id = ? AND id < 0", book) { it.long(0) } })

    private suspend fun CatalogStore.acceptAll() {
        val rows = pendingJournal("", 500)
        applyJournalResults(rows.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted, reason = "") }, rows, "")
    }

    @Test
    fun aFeedPageRebuildsOnlyWhatItNames() = runTest {
        val store = store()
        // Rows the page has no business with, left stale on purpose.
        store.write { db ->
            db.execute("UPDATE lists SET name = 'Stale' WHERE id = 41")
            db.execute("UPDATE list_books SET added_at = 1 WHERE list_id = 41")
            db.execute("UPDATE user_books SET rating = 1 WHERE book_id = 6")
            db.execute("UPDATE read_throughs SET outcome = 'abandoned' WHERE id = 70")
        }
        store.page(userBook(5, rating = 5), readThrough(73, 5, "finished", end = "2026-06-01"), list(40, "Best", ordered = true, books = listOf(1)))

        assertEquals(5, store.read { standing(it, 5) }.rating)
        assertEquals("Best", store.read { list(it, 40) }?.name)
        assertEquals(listOf(73L, 71L).sorted(), store.read { db -> db.longs("SELECT id FROM read_throughs WHERE book_id = 5 ORDER BY id") })
        assertEquals("Stale", store.read { list(it, 41) }?.name, "a List the page doesn't name")
        assertEquals(listOf(1.0, 1.0), store.read { db -> db.query("SELECT added_at FROM list_books WHERE list_id = 41") { it.double(0) } })
        assertEquals(1, store.read { standing(it, 6) }.rating, "a Book the page doesn't name")
        assertEquals("abandoned", store.read { db -> db.first("SELECT outcome FROM read_throughs WHERE id = 70") { it.string(0) } })
    }

    @Test
    fun aRecordedChangeRebuildsOnlyWhatItTouches() = runTest {
        val store = store()
        store.write { db ->
            db.execute("UPDATE lists SET name = 'Stale' WHERE id = 41")
            db.execute("UPDATE user_books SET rating = 1 WHERE book_id = 6")
            db.execute("UPDATE read_throughs SET outcome = 'abandoned' WHERE id = 70")
        }
        store.record(ReadingChange.Rating(7, 10), now)
        store.record(ReadingChange.RenameList(40, "Best"), now)

        assertEquals(10, store.read { standing(it, 7) }.rating)
        assertEquals("Best", store.read { list(it, 40) }?.name)
        assertEquals("Stale", store.read { list(it, 41) }?.name, "a List the changes don't name")
        assertEquals(1, store.read { standing(it, 6) }.rating, "a Book the changes don't name")
        assertEquals("abandoned", store.read { db -> db.first("SELECT outcome FROM read_throughs WHERE id = 70") { it.string(0) } })
    }

    @Test
    fun aRefusedChangeLeavesWhatRebuildingEverythingWould() = runTest {
        val store = store()
        store.record(ReadingChange.MoveToRead(1, 3), now)
        store.record(ReadingChange.Start(2), now)
        store.record(ReadingChange.Rating(7, 10), now)
        store.record(ReadingChange.AddToList(41, 8), now)
        val refusedList = ReadingChange.CreateList("Refused", null, ordered = true)
        val made = assertNotNull(store.record(refusedList, now))
        store.record(ReadingChange.AddToList(made, 3, madeAs = refusedList.localId), now)
        store.record(ReadingChange.DeleteReadThrough(70), now)
        store.assertWhole("the changes")
        val rows = store.pendingJournal("", 500)
        val refused = setOf("to_read_move", "read_through_start", "list_add", "list_create", "read_through_delete")
        store.applyJournalResults(
            rows.map { JournalResult(id = it.eventId, result = if (it.type in refused) JournalResultKind.Refused else JournalResultKind.Accepted, reason = "") },
            rows, "",
        )
        store.assertWhole("the refusals")
        assertEquals(
            listOf(1L, 2L, 3L),
            store.read { db -> db.longs("SELECT book_id FROM user_books WHERE to_read_position IS NOT NULL ORDER BY to_read_position") },
        )
    }

    @Test
    fun aDeletedReadThroughTheFeedBringsWithoutItsBookStaysDeleted() = runTest {
        val store = store()
        store.record(ReadingChange.DeleteReadThrough(70), now)
        // Book 4 is deleted on the server, which keeps its Read-throughs
        // without it, and the feed brings 70 again after that.
        store.page(readThrough(70, null, "finished", end = "2026-05-09"))
        store.page(readThrough(70, null, "finished", end = "2026-05-09"))
        assertEquals(emptyList(), store.read { db -> db.longs("SELECT id FROM read_throughs WHERE id = 70") })
        store.assertWhole("the feed bringing it")
    }

    @Test
    fun aDeleteGivenItsIdOnCatchingUpLeavesWhatRebuildingEverythingWould() = runTest {
        val store = store()
        // A listen made offline and finished by its places, then deleted:
        // the delete waits for the id of the Read-through they make.
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        store.recordPosition(10, 590.0, 0.98, now + 20, true, sitting)
        val id = store.read { db -> db.first("SELECT id FROM read_throughs WHERE book_id = 1") { it.long(0) } }
        store.record(ReadingChange.DeleteReadThrough(assertNotNull(id)), now + 30)
        store.assertWhole("the delete")
        val began = nowSeconds()
        store.acceptAll()
        store.assertWhole("its places taken in")
        val today = day(now)
        store.page(readThrough(400, 1, "finished", begin = today, end = today))
        store.assertWhole("the feed bringing it")
        assertEquals(emptyList(), store.read { db -> db.longs("SELECT id FROM read_throughs WHERE book_id = 1") }, "hidden while the delete waits for its id")
        store.page(readThrough(401, 1, "abandoned", begin = "2026-05-01", end = "2026-05-02"))
        store.assertWhole("the feed bringing another")
        assertEquals(listOf(401L), store.read { db -> db.longs("SELECT id FROM read_throughs WHERE book_id = 1") })

        store.feedCaughtUp(began + 1)
        store.assertWhole("catching up")
        assertEquals(listOf(401L), store.read { db -> db.longs("SELECT id FROM read_throughs WHERE book_id = 1") }, "the delete hides it")
    }

    @Test
    fun aPageTakingOffAMovesAnchorLeavesWhatRebuildingEverythingWould() = runTest {
        val store = store()
        // To Read is 1, 2, 3. Book 1 moves after 3, then 3 starts, which
        // takes it off To Read here: 2, 1.
        store.record(ReadingChange.MoveToRead(1, 3), now)
        store.record(ReadingChange.Start(3), now)
        store.assertWhole("the changes")
        // The server takes 3 off To Read, so the move has no anchor.
        store.page(userBook(3))
        store.assertWhole("the anchor leaving To Read")
    }

    /** A Book with audiobook Files of its own, as a feed entry. */
    private fun book(id: Int, files: List<Int>): String {
        val list = files.joinToString(",") { """{"id":$it,"file_type":"m4b","file_role":"main","size_bytes":10,"audiobook_duration_seconds":600}""" }
        return """
            {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[$list]}}
        """
    }

    @Test
    fun aSessionTakenInAfterItsFileMovedLeavesTheBookItMovedToConfirmed() = runTest {
        val store = store()
        // A Reading Session in Book 11's File waits to be sent.
        store.saveSitting(null, FinishedSession("sit-1", 110, now, now + 300, 0.0, 0.5, 300))
        // On the web the File moves to Book 5, whose Read-through 71 is
        // underway, so the session holds reading 71 hasn't sent.
        store.page(book(5, listOf(50, 110)))
        store.page(book(11, emptyList()))
        suspend fun pending() = store.read { db -> db.first("SELECT pending FROM read_throughs WHERE id = 71") { it.long(0) != 0L } }
        assertEquals(true, pending())
        store.assertWhole("the File moving")
        val began = nowSeconds()
        store.acceptAll()
        store.feedCaughtUp(began + 1)
        assertEquals(false, pending(), "the feed has what the session holds")
        store.assertWhole("catching up")
    }

    @Test
    fun aSessionRefusedAfterItsFileMovedLeavesTheBookItMovedToConfirmed() = runTest {
        val store = store()
        store.saveSitting(null, FinishedSession("sit-1", 110, now, now + 300, 0.0, 0.5, 300))
        store.page(book(5, listOf(50, 110)))
        store.page(book(11, emptyList()))
        val rows = store.pendingJournal("", 500)
        store.applyJournalResults(rows.map { JournalResult(id = it.eventId, result = JournalResultKind.Refused, reason = "") }, rows, "")
        assertEquals(false, store.read { db -> db.first("SELECT pending FROM read_throughs WHERE id = 71") { it.long(0) != 0L } })
        store.assertWhole("the refusal")
    }

    @Test
    fun aFileMovedToAnotherBookLeavesWhatRebuildingEverythingWould() = runTest {
        val store = store()
        store.page(book(11, listOf(110, 111)))
        // Listened to offline in Book 11's second File, which starts it.
        val (sitting, _) = ListeningRules.play(null, 111, now, 0.0)
        store.recordPosition(111, 12.0, 0.02, now + 12, false, sitting)
        store.assertWhole("the place")
        // On the web the File moves to Book 12; each Book comes on a page of
        // its own.
        store.page(book(11, listOf(110)))
        store.assertWhole("the File leaving its Book")
        store.page(book(12, listOf(120, 111)))
        store.assertWhole("the File reaching another Book")
        assertEquals(listOf(12L), store.read { db -> db.longs("SELECT book_id FROM read_throughs WHERE id < 0") }, "the place starts the Book its File is in now")
    }

    @Test
    fun eachPageLeavesWhatRebuildingEverythingWould() = runTest {
        val store = store()
        store.assertWhole("the first page")

        // Changes the server took in, waiting for the feed to bring them back.
        store.recordWhole(ReadingChange.Rating(7, 10), now)
        store.recordWhole(ReadingChange.AddToRead(8), now)
        store.recordWhole(ReadingChange.Start(9), now)
        val trip = ReadingChange.CreateList("Trip", null, ordered = true)
        val tripId = assertNotNull(store.recordWhole(trip, now))
        store.recordWhole(ReadingChange.AddToList(tripId, 1), now)
        store.recordWhole(ReadingChange.AddToList(tripId, 2), now)
        store.recordWhole(ReadingChange.Finish(13), now)
        // Taken in, though the feed never brings them back.
        store.recordWhole(ReadingChange.Rating(3, 6), now)
        store.recordWhole(ReadingChange.RenameList(40, "Taken in"), now)
        val began = nowSeconds()
        store.acceptAll()

        // Changes not sent yet, of every kind.
        store.recordWhole(ReadingChange.MoveToRead(8, null), now)
        store.recordWhole(ReadingChange.MoveToRead(1, 3), now)
        store.recordWhole(ReadingChange.RemoveFromToRead(3), now)
        store.recordWhole(ReadingChange.Finish(5), now)
        store.recordWhole(ReadingChange.Pause(9), now)
        store.recordWhole(ReadingChange.Resume(9), now)
        store.recordWhole(ReadingChange.Pause(9), now)
        store.recordWhole(ReadingChange.MarkReference(6), now)
        store.recordWhole(ReadingChange.RemoveReference(6), now + 1)
        store.recordWhole(ReadingChange.MarkReference(14), now)
        store.recordWhole(ReadingChange.Rating(1, null), now)
        store.recordWhole(ReadingChange.Abandon(9), now + 2)
        store.recordWhole(ReadingChange.DeleteReadThrough(70), now)
        store.recordWhole(ReadingChange.RenameList(40, "Renamed"), now)
        store.recordWhole(ReadingChange.AddToList(40, 7), now)
        store.recordWhole(ReadingChange.RemoveFromList(40, 2), now)
        store.recordWhole(ReadingChange.MoveInList(40, 4, null), now)
        store.recordWhole(ReadingChange.AddToList(41, 8), now)
        store.recordWhole(ReadingChange.DeleteList(41), now)
        store.recordWhole(ReadingChange.MoveInList(tripId, 2, null, madeAs = trip.localId), now)
        val offline = ReadingChange.CreateList("Offline", "Made here", ordered = false)
        val offlineId = assertNotNull(store.recordWhole(offline, now))
        store.recordWhole(ReadingChange.AddToList(offlineId, 3, madeAs = offline.localId), now)
        store.recordWhole(ReadingChange.AddToRead(11), now)
        store.recordWhole(ReadingChange.DeleteReadThrough(72), now)
        // A start not sent yet, deleted with its Read-through, puts Book 2 back on To
        // Read; another taken back with Mark as not started.
        store.recordWhole(ReadingChange.Start(2), now)
        store.recordWhole(ReadingChange.DeleteReadThrough(store.localReadThrough(2)), now)
        store.recordWhole(ReadingChange.Start(12), now)
        store.recordWhole(ReadingChange.NotStarted(12), now)
        store.recordWhole(ReadingChange.ClearPosition(40), now)
        // A List the server made from its create, whose answer never came.
        val unanswered = ReadingChange.CreateList("Unanswered", null, ordered = true)
        val unansweredId = assertNotNull(store.recordWhole(unanswered, now))
        store.recordWhole(ReadingChange.AddToList(unansweredId, 5, madeAs = unanswered.localId), now)
        // Places that start a Read-through, and finish one.
        val (sitting, _) = ListeningRules.play(null, 100, now, 0.0)
        store.recordPosition(100, 12.0, 0.02, now + 12, false, sitting)
        val (again, _) = ListeningRules.play(null, 110, now, 0.0)
        store.recordPosition(110, 12.0, 0.02, now + 12, false, again)
        store.recordPosition(110, 590.0, 0.98, now + 30, true, again)
        store.assertWhole("the places")
        // The listen's Read-through, deleted: the delete waits for its id.
        store.recordWhole(ReadingChange.DeleteReadThrough(store.localReadThrough(11)), now + 40)
        store.assertWhole("the changes")

        // The server takes a Book off To Read, moving its neighbors up, and
        // brings a rating taken in.
        store.page(userBook(2), userBook(7, rating = 10))
        store.assertWhole("To Read losing a Book")
        // It brings the Read-through a start began, deletes one whose Book is
        // gone, and moves another off its Book.
        store.page(
            readThrough(300, 9, "underway", begin = "2026-06-01"),
            readThrough(72, null, "finished", end = "2026-01-03"),
            readThrough(70, null, "finished", end = "2026-05-09"),
            readThrough(301, 12, "finished", end = "2026-06-02"),
        )
        store.assertWhole("Read-throughs")
        // The List made offline arrives under the server's id.
        store.page(list(50, "Trip", ordered = true, books = listOf(1, 2), localId = trip.localId))
        store.assertWhole("the List made offline")
        // The server changes a List with changes laid over it, and deletes one.
        store.page(list(40, "Favorites", ordered = true, books = listOf(1, 2, 3, 4, 5)), """{"kind":"list","id":41,"deleted":true}""")
        store.assertWhole("the Lists")
        store.page(list(60, "Unanswered", ordered = true, books = listOf(5), localId = unanswered.localId))
        store.assertWhole("the List whose create had no answer")
        store.page("""{"kind":"list","id":60,"deleted":true}""")
        store.assertWhole("that List deleted")
        // To Read gains the Book added here, and the finish taken in arrives.
        store.page(userBook(8, toRead = 4), readThrough(302, 13, "finished", begin = null, end = "2027-01-15"), userBook(13))
        store.assertWhole("To Read gaining a Book")
        // A Book's own entry, whose File no longer starts it, and nothing else.
        store.page(audiobook(10, role = "supplement"))
        store.assertWhole("a Book")

        store.feedCaughtUp(began + 1)
        store.assertWhole("catching up")
    }

    @Test
    fun aListChangeWritesOnlyTheBooksItMoves() = runTest {
        val store = store()
        // Newest first, three Books at a time.
        val members = (101..140).map { it to (140 - it) / 3 }
        store.page(feedList(42, ordered = false, members), feedList(43, ordered = true, members))
        store.watchListWrites()

        store.recordWhole(ReadingChange.AddToList(42, 7))
        assertEquals(listOf("list_books:7"), store.written(), "the newest goes first")
        store.recordWhole(ReadingChange.AddToList(42, 8), hour(6))
        assertEquals(listOf("list_books:8"), store.written(), "added along with others, it goes after them")
        store.recordWhole(ReadingChange.AddToList(43, 7))
        assertEquals(listOf("list_books:7"), store.written())
        store.recordWhole(ReadingChange.MoveInList(43, 111, 112))
        assertEquals(listOf("list_books:111", "list_books:112"), store.written(), "only the Books whose place changed")
        store.recordWhole(ReadingChange.RemoveFromList(42, 101))
        assertEquals(listOf("list_books:101"), store.written())
        store.recordWhole(ReadingChange.RemoveFromList(43, 101))
        assertEquals(listOf("list_books:101"), store.written())

        // The server adds a Book first, one along with others, and one last,
        // and takes one out.
        val brought = members.filter { it.first != 119 }.toMutableList()
        brought.add(0, 151 to 20)
        brought.add(brought.indexOfLast { it.second == 5 } + 1, 150 to 5)
        brought.add(152 to -1)
        store.page(feedList(42, ordered = false, brought))
        store.assertWhole("the page")
        assertEquals(
            listOf(
                "list_books:119", "list_books:150", "list_books:151", "list_books:152",
                "synced_list_books:119", "synced_list_books:150", "synced_list_books:151", "synced_list_books:152",
            ),
            store.written(),
        )
    }

    @Test
    fun largeListsLeaveWhatRebuildingEverythingWould() = runTest {
        val store = store()
        val ordered = (201..500).map { it to it % 7 }
        val unordered = (501..800).map { it to (800 - it) / 3 }
        store.page(feedList(44, ordered = true, ordered), feedList(45, ordered = false, unordered))
        store.assertWhole("the Lists")

        // Unordered: first, among the others, along with others, and last.
        store.recordWhole(ReadingChange.AddToList(45, 1))
        store.recordWhole(ReadingChange.AddToList(45, 2), hour(50))
        store.recordWhole(ReadingChange.AddToList(45, 3), hour(50))
        store.recordWhole(ReadingChange.AddToList(45, 4), hour(-10))
        store.recordWhole(ReadingChange.RemoveFromList(45, 501))
        store.recordWhole(ReadingChange.RemoveFromList(45, 650))
        store.recordWhole(ReadingChange.RemoveFromList(45, 800))
        // Ordered: last, then moved first, last, and among the others.
        store.recordWhole(ReadingChange.AddToList(44, 1))
        store.recordWhole(ReadingChange.MoveInList(44, 1, null))
        store.recordWhole(ReadingChange.MoveInList(44, 201, 1))
        store.recordWhole(ReadingChange.MoveInList(44, 300, 500))
        store.recordWhole(ReadingChange.MoveInList(44, 499, 350))
        store.recordWhole(ReadingChange.RemoveFromList(44, 1))
        store.recordWhole(ReadingChange.RemoveFromList(44, 400))
        store.recordWhole(ReadingChange.RemoveFromList(44, 500))
        store.recordWhole(ReadingChange.AddToList(44, 2))

        // The server brings both changed: a Book moved and one added.
        val renumbered = ordered.filter { it.first != 250 }.toMutableList()
        renumbered.add(0, 250 to 0)
        renumbered.add(5 to 9)
        store.page(feedList(44, ordered = true, renumbered))
        store.assertWhole("the ordered List")
        val newer = unordered.filter { it.first != 700 }.toMutableList()
        newer.add(0, 6 to 200)
        newer.add(newer.indexOfLast { it.second == 50 } + 1, 7 to 50)
        newer.add(8 to -20)
        store.page(feedList(45, ordered = false, newer))
        store.assertWhole("the unordered List")

        // A large List made offline, which the feed brings under the server's
        // id.
        val create = ReadingChange.CreateList("Made here", null, ordered = true)
        val made = assertNotNull(store.recordWhole(create))
        for (book in 801L..900L) store.record(ReadingChange.AddToList(made, book), now)
        store.recordWhole(ReadingChange.MoveInList(made, 900, null))
        store.page(feedList(46, ordered = true, (801..900).map { it to 0 }, localId = create.localId))
        store.assertWhole("the List made offline")

        // One deleted, and one whose access is lost.
        store.page("""{"kind":"list","id":44,"deleted":true}""")
        store.assertWhole("a List deleted")
        store.reconcileAccess(CatalogFixture.access(listOf(1), lists = listOf(40, 41, 46)), force = true)
        store.assertWhole("a List's access lost")
        assertEquals(listOf(40L, 41L, 46L), store.read { db -> db.longs("SELECT DISTINCT list_id FROM list_books ORDER BY list_id") })
    }
}
