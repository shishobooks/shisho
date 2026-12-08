package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalBookPayload
import com.shishobooks.shisho.api.shishoapp.JournalReadThroughDeletePayload
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.coroutines.test.runTest
import java.nio.file.Files
import java.time.ZoneOffset
import java.util.TimeZone
import kotlin.io.path.absolutePathString
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The reading record while the journal is being sent: deleting a
 * Read-through the server hasn't confirmed, whose making events were sent,
 * are being sent, or came from reading, and events the server takes in whose
 * journal row a later one replaced meanwhile.
 */
class ReadingRecordSyncTest {
    private val now = 1_800_000_000.0
    private val path = Files.createTempDirectory("catalog").resolve("catalog.sqlite").absolutePathString()
    private var store = CatalogStore(path)
    private var cursor = 2L
    private val today = day(now)

    private suspend fun setUp() {
        store.startOverIfNeeded()
        bringCatalog()
    }

    /** The library and its three Books, a File each. */
    private suspend fun bringCatalog() {
        val books = (1..3).map { id ->
            """
            {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":${id * 10},"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":600}]}}
            """
        }
        bring(listOf("""{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""") + books)
    }

    /** Opens the account's database again, as a relaunch does. */
    private fun relaunch() {
        store = CatalogStore(path)
    }

    /** A feed page with entries. */
    private suspend fun bring(entries: List<String>) {
        cursor += 1
        store.apply(CatalogFixture.page(entries, cursor))
    }

    private fun readThrough(id: Long, begin: String?, end: String? = null, outcome: String, book: Long = 1): String {
        val beginDay = begin?.let { "\"begin_day\":\"$it\"," } ?: ""
        val endDay = end?.let { "\"end_day\":\"$it\"," } ?: ""
        return """{"kind":"read_through","id":$id,"read_through":{"id":$id,"book_id":$book,$beginDay$endDay"outcome":"$outcome","paused":false}}"""
    }

    private fun deleted(id: Long) = """{"kind":"read_through","id":$id,"deleted":true}"""

    /** The server's answer to the batch sent. */
    private suspend fun answer(sent: List<JournalRow>, result: JournalResultKind) =
        store.applyJournalResults(sent.map { JournalResult(id = it.eventId, result = result, reason = "") }, sent, "")

    /** Sends what the journal would send now, and the server takes it in. */
    private suspend fun sync(result: JournalResultKind = JournalResultKind.Accepted): List<JournalRow> {
        val sent = store.pendingJournal("", 500)
        answer(sent, result)
        return sent
    }

    /** The feed caught up after everything taken in so far. */
    private suspend fun caughtUp() = store.feedCaughtUp(nowSeconds() + 1)

    private suspend fun history() = store.read(::history)

    private suspend fun journalTypes() = store.read { db -> db.query("SELECT type FROM journal ORDER BY seq") { it.string(0) } }

    private suspend fun count(table: String) = store.read { db -> db.first("SELECT COUNT(*) FROM $table") { it.long(0) } }

    /** The Read-through deletes waiting in the journal, by what they name. */
    private suspend fun deletes() = store.read { db ->
        db.query("SELECT payload FROM journal WHERE type = 'read_through_delete' ORDER BY seq") { it.string(0) }
    }.map { ShishoJson.decodeFromString(JournalReadThroughDeletePayload.serializer(), it) }

    private suspend fun status(book: Long) = store.read { standing(it, book) }.status

    /**
     * Listens to Book 1 offline from its start: past the few seconds that
     * start it, and on to its end, which finishes it, unless finish is false.
     */
    private suspend fun listen(finish: Boolean = true, start: Double = now) {
        val (sitting, _) = ListeningRules.play(null, 10, start, 0.0)
        store.recordPosition(10, 12.0, 0.02, start + 12, false, sitting)
        if (finish) store.recordPosition(10, 590.0, 0.98, start + 20, true, sitting)
    }

    // A Read-through whose start is being sent

    @Test
    fun deletingAReadThroughWhileItsStartIsSentDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        val sent = store.pendingJournal("", 500)
        val id = history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)
        assertTrue(history().isEmpty(), "gone at once")
        assertNull(status(1))

        relaunch()
        answer(sent, JournalResultKind.Accepted)
        assertTrue(history().isEmpty())
        bring(listOf(readThrough(7, today, outcome = "underway")))
        caughtUp()
        assertTrue(history().isEmpty(), "the server's Read-through doesn't come back")
        assertEquals(listOf<Long?>(7), deletes().map { it.readThroughId }, "deleted by the id the feed brought")
        assertEquals(listOf<Long?>(null), deletes().map { it.bookId })

        sync()
        bring(listOf(deleted(7)))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun deletingAnOfflineMarkAsReadWhileItsSentDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        store.record(ReadingChange.Finish(1), now)
        val sent = store.pendingJournal("", 500)
        val id = history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)
        assertTrue(history().isEmpty())

        answer(sent, JournalResultKind.Accepted)
        relaunch()
        bring(listOf(readThrough(9, null, today, "finished")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(9), deletes().map { it.readThroughId })
    }

    @Test
    fun deletingAReadThroughWhoseStartsAnswerWasLostDeletesItWhenTheResendIsADuplicate() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        // Sent, and the server makes the Read-through, but its answer never
        // comes.
        store.pendingJournal("", 500)
        val id = history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)

        // The next sync pulls first, then sends the start again.
        bring(listOf(readThrough(7, today, outcome = "underway")))
        assertTrue(history().isEmpty(), "hidden while the start's answer is awaited")
        sync(JournalResultKind.Duplicate)
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(7), deletes().map { it.readThroughId }, "the server took the start in before the pull brought 7")
    }

    @Test
    fun anOlderReadThroughsPlacesTakenInDontLetAnotherDevicesStartBeDeleted() = runTest {
        setUp()
        // A listen the server took in, which the feed hasn't brought yet.
        listen()
        sync()
        store.record(ReadingChange.Start(1), now + 60)
        // The start is sent, and its answer never comes.
        store.pendingJournal("", 500)
        val id = history().first { it.outcome == "underway" }.id
        store.record(ReadingChange.DeleteReadThrough(id), now + 70)

        // The web started the Book meanwhile, so the server starts none for
        // the start sent again, and takes it in.
        bring(listOf(readThrough(11, today, today, "finished"), readThrough(30, today, outcome = "underway")))
        sync()
        caughtUp()
        assertEquals(setOf(11L, 30L), history().map { it.id }.toSet(), "the web's start stays")
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun aStartRefusedAfterItsReadThroughWasDeletedLeavesNothing() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        val sent = store.pendingJournal("", 500)
        val id = history().first().id
        store.record(ReadingChange.DeleteReadThrough(id), now)
        answer(sent, JournalResultKind.Refused)
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes(), "nothing left to delete")
        assertEquals(0, count("pending_read_through_deletes"))
    }

    @Test
    fun deletingAReadThroughWhoseStartWasTakenInDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        sync()
        val id = history().first().id
        assertTrue(id < 0, "the feed hasn't brought it yet")
        store.record(ReadingChange.DeleteReadThrough(id), now)
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(null), deletes().map { it.bookId }, "never by its Book")

        bring(listOf(readThrough(7, today, outcome = "underway")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(7), deletes().map { it.readThroughId })
    }

    // A Read-through reading made

    @Test
    fun deletingAnOfflineListenFinishedByItsPositionsDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        listen()
        val entry = history().first()
        assertEquals("finished", entry.outcome)
        store.record(ReadingChange.DeleteReadThrough(entry.id), now + 30)
        assertTrue(history().isEmpty(), "gone at once")
        assertNull(status(1))

        relaunch()
        assertTrue(history().isEmpty(), "and after a relaunch")
        // The places are sent; the delete waits for the id.
        val sent = sync()
        assertEquals(listOf("reading_position", "reading_position"), sent.map { it.type })
        assertEquals(listOf("read_through_delete"), journalTypes())
        assertTrue(history().isEmpty())

        relaunch()
        bring(listOf(readThrough(11, today, today, "finished")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })

        sync()
        bring(listOf(deleted(11)))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes())
        assertEquals(0, count("journal_applied"))
    }

    @Test
    fun deletingAListenUnderwayDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        listen(finish = false)
        val entry = history().first()
        assertEquals("underway", entry.outcome)
        store.record(ReadingChange.DeleteReadThrough(entry.id), now + 30)
        assertTrue(history().isEmpty())
        assertNull(status(1), "not underway any more")
        assertEquals(listOf<Long?>(null), deletes().map { it.bookId }, "never by its Book")

        sync()
        bring(listOf(readThrough(12, today, outcome = "underway")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(12), deletes().map { it.readThroughId })
    }

    @Test
    fun deletingAListenWhosePositionsWereTakenInDeletesItOnceTheFeedBringsIt() = runTest {
        setUp()
        listen()
        sync()
        val entry = history().first()
        assertTrue(entry.id < 0, "the feed hasn't brought it yet")
        store.record(ReadingChange.DeleteReadThrough(entry.id), now + 30)
        assertTrue(history().isEmpty())

        relaunch()
        bring(listOf(readThrough(11, today, today, "finished")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
    }

    @Test
    fun aDeleteWhoseEventsMadeNoReadThroughIsDropped() = runTest {
        setUp()
        // As when the Book was marked Reference on the web first, where
        // reading starts and finishes nothing (ADR 0028).
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes(), "nothing to delete")
        assertEquals(0, count("pending_read_through_deletes"))
    }

    @Test
    fun anotherDevicesReadThroughOfTheBookIsntTheOneDeleted() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        // The web started the Book on another day meanwhile.
        bring(listOf(readThrough(30, "2027-03-01", outcome = "underway"), readThrough(11, today, today, "finished")))
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id })
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
    }

    @Test
    fun twoReadThroughsThatBothMatchAreLeftForTheUser() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        bring(listOf(readThrough(30, today, today, "finished"), readThrough(11, today, today, "finished")))
        caughtUp()
        assertEquals(setOf(11L, 30L), history().map { it.id }.toSet(), "neither is surely the one deleted")
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun theOnlyReadThroughTheFeedBringsIsDeletedOnlyOnTheDeletedOnesDays() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        bring(listOf(readThrough(11, today, "2027-03-02", "finished")))
        caughtUp()
        assertEquals(listOf(11L), history().map { it.id }, "it ended on another day, so it may not be the one deleted")
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun aWebFinishBeforeTheListenIsTakenInIsntDeleted() = runTest {
        setUp()
        // The web marks the Book read before the phone syncs, so the server
        // takes the places in without making a Read-through of them.
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        bring(listOf(readThrough(30, null, today, "finished")))
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id }, "the web's finish stays")
        assertEquals(emptyList(), journalTypes())
        assertEquals(0, count("pending_read_through_deletes"))
    }

    @Test
    fun aWebStartTheFeedBroughtBeforeTheListenIsTakenInIsntDeleted() = runTest {
        setUp()
        // The web starts the Book the same day; the sync pulls it before it
        // sends the places, which carry on the web's Read-through.
        listen(finish = false)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        bring(listOf(readThrough(30, today, outcome = "underway")))
        sync()
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id }, "the web's start stays")
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun aWebStartAfterTheListenIsTakenInLeavesTheListenToDelete() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        // The web starts the Book again the same day once the places made
        // their Read-through.
        bring(listOf(readThrough(11, today, today, "finished"), readThrough(30, today, outcome = "underway")))
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id })
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
    }

    @Test
    fun aReadThroughTheFeedBringsWhileItsDeleteWaitsForItsIdStaysHidden() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        // The sync's pull brings the Read-through, a page before the one that ends it.
        bring(listOf(readThrough(11, today, today, "finished")))
        assertTrue(history().isEmpty(), "hidden while the sync runs")
        assertNull(status(1))
        bring(listOf(readThrough(30, "2027-03-01", outcome = "underway")))
        assertEquals(listOf(30L), history().map { it.id }, "one on other days can't be the one deleted")
        assertEquals("currently_reading", status(1))

        caughtUp()
        assertEquals(listOf(30L), history().map { it.id })
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
    }

    @Test
    fun readThroughsHiddenForADeleteShowAgainWhenItsDropped() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        sync()
        bring(listOf(readThrough(30, today, today, "finished")))
        bring(listOf(readThrough(11, today, today, "finished")))
        assertTrue(history().isEmpty(), "either could be the one deleted")

        caughtUp()
        assertEquals(setOf(11L, 30L), history().map { it.id }.toSet(), "neither is surely the one deleted")
        assertEquals(emptyList(), journalTypes())
    }

    // A phone in another time zone than the server's days

    /** Runs block with the phone set to zone, as its days are worked out. */
    private inline fun <T> inZone(zone: String, block: () -> T): T {
        val before = TimeZone.getDefault()
        TimeZone.setDefault(TimeZone.getTimeZone(zone))
        try {
            return block()
        } finally {
            TimeZone.setDefault(before)
        }
    }

    /** 22:30 on 2027-01-14 in Chicago, which is 2027-01-15 in UTC. */
    private val chicagoEvening = 1_799_987_400.0

    @Test
    fun deletingAnEveningListenDeletesTheReadThroughTheServerDatedInUtc() = runTest {
        setUp()
        // A user with no time zone set, whose days the server keeps in UTC.
        inZone("America/Chicago") {
            assertEquals("2027-01-14", day(chicagoEvening))
            listen(start = chicagoEvening)
            val entry = history().first()
            store.record(ReadingChange.DeleteReadThrough(entry.id), chicagoEvening + 30)
            sync()
            bring(listOf(readThrough(11, "2027-01-15", "2027-01-15", "finished")))
            assertTrue(history().isEmpty(), "hidden while the sync runs")
            caughtUp()
            assertTrue(history().isEmpty(), "it doesn't come back")
            assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
        }
    }

    @Test
    fun deletingAListenDeletesTheReadThroughTheServerDatedInTheUsersTimeZone() = runTest {
        setUp()
        // The user's setting is Tokyo, where 10:00 in Chicago is the next day.
        saveEmptyStats("Asia/Tokyo")
        val morning = 1_800_028_800.0
        inZone("America/Chicago") {
            assertEquals("2027-01-15", day(morning))
            listen(start = morning)
            val entry = history().first()
            store.record(ReadingChange.DeleteReadThrough(entry.id), morning + 30)
            sync()
            bring(listOf(readThrough(11, "2027-01-16", "2027-01-16", "finished")))
            assertTrue(history().isEmpty(), "hidden while the sync runs")
            caughtUp()
            assertTrue(history().isEmpty(), "it doesn't come back")
            assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
        }
    }

    @Test
    fun aWebFinishOnTheServersDayIsntDeletedForAnEveningListen() = runTest {
        setUp()
        inZone("America/Chicago") {
            listen(start = chicagoEvening)
            val entry = history().first()
            store.record(ReadingChange.DeleteReadThrough(entry.id), chicagoEvening + 30)
            sync()
            bring(listOf(readThrough(30, null, "2027-01-15", "finished")))
            assertEquals(listOf(30L), history().map { it.id }, "a finish with no begin day isn't the listen")
            caughtUp()
            assertEquals(listOf(30L), history().map { it.id }, "the web's finish stays")
            assertEquals(emptyList(), journalTypes())
        }
    }

    /** 10:00 on 2027-01-15 in Chicago, which is 2027-01-16 in Tokyo. */
    private val chicagoMorning = 1_800_028_800.0

    /** The day each status event in the journal carries. */
    private suspend fun eventDays() = store.read { db ->
        db.query("SELECT payload FROM journal WHERE type IN ('read_through_start', 'read_through_finish') ORDER BY seq") { it.string(0) }
    }.map { ShishoJson.decodeFromString(JournalBookPayload.serializer(), it).day }

    @Test
    fun aStatusChangeNotSentYetShowsTheDayTheServerWillDateItInTheUsersZone() = runTest {
        setUp()
        saveEmptyStats("Asia/Tokyo", set = true)
        inZone("America/Chicago") {
            assertEquals("2027-01-15", day(chicagoMorning))
            store.record(ReadingChange.Start(1), chicagoMorning)
            assertEquals("2027-01-16", history().first().beginDay)
            store.record(ReadingChange.Finish(1), chicagoMorning + 60)
            assertEquals("2027-01-16", history().first().endDay)
            assertEquals(listOf("2027-01-15", "2027-01-15"), eventDays(), "the events still carry the phone's own day")
        }
    }

    @Test
    fun withNoZoneSetAStatusChangeNotSentYetShowsThePhonesDay() = runTest {
        setUp()
        saveEmptyStats("UTC", set = false)
        inZone("America/Chicago") {
            assertEquals("2027-01-14", day(chicagoEvening))
            store.record(ReadingChange.Start(1), chicagoEvening)
            assertEquals("2027-01-14", history().first().beginDay)
        }
    }

    @Test
    fun withNoZoneSetAListenNotSentYetShowsTheServersUtcDay() = runTest {
        setUp()
        saveEmptyStats("UTC", set = false)
        inZone("America/Chicago") {
            listen(start = chicagoEvening)
            assertEquals("2027-01-15", history().first().beginDay)
            assertEquals("2027-01-15", history().first().endDay)
        }
    }

    @Test
    fun aStatusChangeShowsItsNewDayOnceStatsBringTheUsersZone() = runTest {
        setUp()
        inZone("America/Chicago") {
            store.record(ReadingChange.Start(1), chicagoMorning)
            assertEquals("2027-01-15", history().first().beginDay, "before any Stats, the phone's own day")
            saveEmptyStats("Asia/Tokyo", set = true)
            assertEquals("2027-01-16", history().first().beginDay)
            saveEmptyStats("Asia/Tokyo", set = false)
            assertEquals("2027-01-15", history().first().beginDay, "a zone no longer chosen")
        }
    }

    @Test
    fun aServerThatDoesntSayWhetherTheZoneWasChosenHadAnyZoneButUtcChosen() = runTest {
        setUp()
        saveEmptyStats("Asia/Tokyo", set = null)
        inZone("America/Chicago") {
            store.record(ReadingChange.Start(1), chicagoMorning)
            assertEquals("2027-01-16", history().first().beginDay)
            saveEmptyStats("UTC", set = null)
            assertEquals("2027-01-15", history().first().beginDay, "such a server answered UTC when the user chose none")
        }
    }

    @Test
    fun aStatusChangeFollowsTheZoneTheNewestCopyOfStatsBrings() = runTest {
        setUp()
        saveEmptyStats("UTC", nowSeconds() - 120, set = false)
        saveEmptyStats("Asia/Tokyo", set = true, year = 2027)
        inZone("America/Chicago") {
            store.record(ReadingChange.Start(1), chicagoMorning)
            assertEquals("2027-01-16", history().first().beginDay, "the user chose Tokyo between the two copies")
        }
    }

    @Test
    fun aStatusEventThatCarriesNoDayShowsTheDayTheServerGivesIt() {
        val days = ServerDays(null, ZoneOffset.UTC)
        inZone("America/Chicago") {
            assertEquals("2027-01-15", days.status(chicagoEvening, ""), "the server dates it in UTC")
            assertEquals("2027-01-14", days.status(chicagoEvening, "2027-01-14"))
        }
    }

    @Test
    fun aFinishDatedBeforeListeningBeganShowsTheEarlierPassTheServerRecords() = runTest {
        endBeforeListeningBegan(ReadingChange.Finish(1), "finished")
    }

    @Test
    fun aDidNotFinishDatedBeforeListeningBeganShowsTheEarlierPassTheServerRecords() = runTest {
        endBeforeListeningBegan(ReadingChange.Abandon(1), "abandoned")
    }

    @Test
    fun anEndOfFilePlaceFromBeforeAStartThatDayFinishesNothing() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        val (sitting, _) = ListeningRules.play(null, 10, now - 60, 0.9)
        store.recordPosition(10, 590.0, 0.98, now - 50, true, sitting)
        assertEquals(listOf("underway"), history().map { it.outcome }, "the server's position update ends nothing begun since")
    }

    /**
     * With no zone chosen, listening from a Chicago evening begins a
     * Read-through on the next UTC day, so ending it minutes later on the
     * phone's day ends an earlier pass, as the server's LateEnd does.
     */
    private suspend fun endBeforeListeningBegan(change: ReadingChange, outcome: String) {
        setUp()
        saveEmptyStats("UTC", set = false)
        inZone("America/Chicago") {
            listen(finish = false, start = chicagoEvening)
            store.record(change, chicagoEvening + 600)
            val entries = history()
            assertEquals(2, entries.size)
            val underway = entries.single { it.outcome == "underway" }
            assertEquals("2027-01-15", underway.beginDay, "listening's stays underway")
            val ended = entries.single { it.outcome == outcome }
            assertNull(ended.beginDay)
            assertEquals("2027-01-14", ended.endDay)
        }
    }

    // A Read-through a status choice not sent yet made, which reading carried on

    @Test
    fun deletingAReadThroughAnUnsentStartBeganAndListeningFinishedStaysDeleted() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        listen(start = now + 5)
        val entry = history().first()
        assertEquals("finished", entry.outcome)
        store.record(ReadingChange.DeleteReadThrough(entry.id), now + 60)
        assertTrue(history().isEmpty(), "its places don't start it again")
        assertNull(status(1))
        assertEquals(
            listOf("read_through_start", "reading_position", "reading_position", "read_through_delete"), journalTypes(),
            "the start goes, so the server makes the Read-through the delete then names",
        )

        val sent = sync()
        assertEquals(listOf("read_through_start", "reading_position", "reading_position"), sent.map { it.type })
        bring(listOf(readThrough(11, today, today, "finished")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(11), deletes().map { it.readThroughId })
    }

    @Test
    fun deletingAnUnsentMarkAsReadListenedToAfterStaysDeleted() = runTest {
        setUp()
        store.record(ReadingChange.Finish(1), now)
        listen(start = now + 5)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 60)
        assertTrue(history().isEmpty(), "its places don't start a Read-through of their own")
        assertEquals(listOf("read_through_finish", "reading_position", "reading_position", "read_through_delete"), journalTypes())

        sync()
        bring(listOf(readThrough(9, null, today, "finished")))
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(listOf<Long?>(9), deletes().map { it.readThroughId })
    }

    @Test
    fun deletingAnUnsentStartsReadThroughBeforeListeningStillDropsIt() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 1)
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes(), "never sent, so nothing to delete")
    }

    @Test
    fun readingAgainAfterDeletingAListenUnderwayIsAReadThroughOfItsOwn() = runTest {
        setUp()
        listen(finish = false)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        store.record(ReadingChange.Start(1), now + 40)
        assertEquals(listOf("underway"), history().map { it.outcome })
        assertEquals("currently_reading", status(1))

        // Only the place goes first: the start waits behind the delete, so
        // the server doesn't take it for the Read-through it already has underway.
        val sent = sync()
        assertEquals(listOf("reading_position"), sent.map { it.type })
        assertEquals(listOf("read_through_delete", "read_through_start"), journalTypes())
        relaunch()
        bring(listOf(readThrough(12, today, outcome = "underway")))
        caughtUp()
        assertEquals(listOf("underway"), history().map { it.outcome })
        assertEquals(listOf<Long?>(12), deletes().map { it.readThroughId })

        val next = sync()
        assertEquals(listOf("read_through_delete", "read_through_start"), next.map { it.type })
        bring(listOf(deleted(12), readThrough(13, today, outcome = "underway")))
        caughtUp()
        assertEquals(listOf(13L), history().map { it.id })
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun readingAgainAfterDeletingAFinishedListenKeepsTheNewReadThrough() = runTest {
        setUp()
        listen()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        store.record(ReadingChange.Start(1), now + 40)
        assertEquals(listOf("underway"), history().map { it.outcome })
        sync()
        bring(listOf(readThrough(11, today, today, "finished")))
        caughtUp()
        sync()
        bring(listOf(deleted(11), readThrough(12, today, outcome = "underway")))
        caughtUp()
        assertEquals(listOf(12L), history().map { it.id })
    }

    /** A copy of Reading Stats with nothing in it, fetched a minute ago, from a server that keeps the user's days in zone. */
    private suspend fun saveEmptyStats(
        zone: String = "UTC",
        fetchedAt: Double = nowSeconds() - 60,
        set: Boolean? = false,
        year: Long? = null,
    ) = store.saveStats(
        ShishoJson.decodeFromString(
            StatsResponse.serializer(),
            """
            {"year":$year,"years":[],"time_zone":"$zone",${set?.let { "\"time_zone_set\":$it," } ?: ""}"totals":{"finished":0,"rereads":0,
              "did_not_finish":0,"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],
              "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]}
            """,
        ),
        year, fetchedAt,
    )

    private suspend fun stats() = store.read { stats(it, null, "me") }!!.stats

    /** The seconds of each unsynced Calendar session, by Book. */
    private suspend fun calendarSeconds() = store.read { unsyncedCalendarSessions(it, null) }
        .groupBy { it.book.bookId ?: 0 }.mapValues { (_, sessions) -> sessions.sumOf { it.seconds } }

    @Test
    fun aDeletedListensReadingLeavesReadingStatsAndTheCalendar() = runTest {
        setUp()
        saveEmptyStats()
        listen()
        store.saveSitting(null, FinishedSession("sit-1", 10, now, now + 20, 0.0, 0.98, 20))
        assertEquals(20, stats().totals.listeningSeconds)
        assertEquals(1, stats().totals.finished)

        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        assertEquals(0, stats().totals.listeningSeconds, "the server deletes its sessions with it")
        assertEquals(0, stats().totals.finished)
        assertTrue(store.read { unsyncedCalendarSessions(it, null) }.isEmpty())

        // Still hidden once the session is taken in and the delete has its id.
        relaunch()
        sync()
        bring(listOf(readThrough(11, today, today, "finished")))
        caughtUp()
        assertEquals(0, stats().totals.listeningSeconds)
        assertTrue(store.read { unsyncedCalendarSessions(it, null) }.isEmpty())
    }

    @Test
    fun deletingASyncedReadThroughLeavesItsUnsentListeningOutOfReadingStatsAndTheCalendar() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, outcome = "underway")))
        store.saveSitting(null, FinishedSession("sit-1", 10, now, now + 20, 0.0, 0.1, 20))
        store.saveSitting(null, FinishedSession("sit-2", 20, now, now + 15, 0.0, 0.1, 15))
        assertEquals(35, stats().totals.listeningSeconds)
        assertEquals(mapOf(1L to 20.0, 2L to 15.0), calendarSeconds())

        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        assertEquals(15, stats().totals.listeningSeconds, "the server deletes its sessions with it")
        assertEquals(mapOf(2L to 15.0), calendarSeconds())

        relaunch()
        sync()
        assertEquals(15, stats().totals.listeningSeconds, "taken in")
        assertEquals(mapOf(2L to 15.0), calendarSeconds())
        bring(listOf(deleted(11)))
        caughtUp()
        assertEquals(15, stats().totals.listeningSeconds, "and once the feed confirms it")
        assertEquals(mapOf(2L to 15.0), calendarSeconds())
    }

    @Test
    fun aRefusedDeleteOfASyncedReadThroughLeavesItsListeningCounted() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, outcome = "underway")))
        store.saveSitting(null, FinishedSession("sit-1", 10, now, now + 20, 0.0, 0.1, 20))
        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        assertEquals(0, stats().totals.listeningSeconds)

        val sent = store.pendingJournal("", 500)
        store.applyJournalResults(
            sent.map {
                JournalResult(id = it.eventId, result = if (it.type == "read_through_delete") JournalResultKind.Refused else JournalResultKind.Accepted, reason = "")
            },
            sent, "",
        )
        assertEquals(20, stats().totals.listeningSeconds)
        assertEquals(mapOf(1L to 20.0), calendarSeconds())
    }

    // A synced Read-through deleted here, in the counts the copies made

    /** A period of a copy of Reading Stats, with its finishes. */
    private data class Period(val year: Int, val month: Int?, val finished: Int)

    /**
     * A copy of Reading Stats for year, or all time, in UTC, with these counts
     * and each period's finishes, fetched at fetchedAt, a minute ago unless
     * given.
     */
    private suspend fun saveStats(
        year: Long? = null, finished: Int, rereads: Int = 0, didNotFinish: Int = 0, periods: List<Period>, fetchedAt: Double = nowSeconds() - 60,
        feedCursor: Long? = null,
    ) {
        val rows = periods.joinToString(",") {
            """{"year":${it.year},"month":${it.month ?: "null"},"finished":${it.finished},"reading_seconds":0,"listening_seconds":0}"""
        }
        store.saveStats(
            ShishoJson.decodeFromString(
                StatsResponse.serializer(),
                """
                {"year":${year ?: "null"},"years":[],"time_zone":"UTC","totals":{"finished":$finished,"rereads":$rereads,
                  "did_not_finish":$didNotFinish,"reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},
                  "periods":[$rows],"genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[]${feedCursor?.let { ",\"feed_cursor\":$it" } ?: ""}}
                """,
            ),
            year, fetchedAt,
        )
    }

    private suspend fun stats(year: Long?) = store.read { stats(it, year, "me") }!!.stats

    /**
     * Copies of the Calendar's January 2027 and its 10th, with finished's
     * Books, and detached's Read-throughs whose Books were deleted, finished
     * on the 10th, fetched at fetchedAt, a minute ago unless given.
     */
    private suspend fun saveCalendar(
        finished: List<Int>, detached: List<Int> = emptyList(), fetchedAt: Double = nowSeconds() - 60, feedCursor: Long? = null,
    ) {
        val keys = finished.map { "book-$it" } + detached.map { "read-through-$it" }
        val refs = (
            finished.map { """{"key":"book-$it","title":"Book $it","removed":false,"book_id":$it}""" } +
                detached.map { """{"key":"read-through-$it","title":"Gone $it","removed":true}""" }
            ).joinToString(",")
        val books = keys.joinToString(",") { """{"key":"$it","seconds":0,"finished":true}""" }
        val days = if (keys.isEmpty()) "" else """{"day":"2027-01-10","books":[$books]}"""
        store.saveCalendar(
            ShishoJson.decodeFromString(StatsCalendarResponse.serializer(), """{"year":2027,"month":1,"books":[$refs],"days":[$days],"feed_cursor":${feedCursor ?: "null"}}"""),
            CalendarCacheKey.Month(2027, 1), fetchedAt, "UTC",
        )
        store.saveCalendar(
            ShishoJson.decodeFromString(
                StatsDayResponse.serializer(), """{"day":"2027-01-10","time_zone":"UTC","sessions":[],"finished":[$refs],"feed_cursor":${feedCursor ?: "null"}}""",
            ),
            CalendarCacheKey.Day("2027-01-10"), fetchedAt, "UTC",
        )
    }

    /** The Books the Calendar shows finished on January 10, 2027, in the month, the Books the month names, and in the day's detail. */
    private data class CalendarFinished(val month: List<String>, val books: List<String>, val day: List<String>)

    private suspend fun calendarFinished() = store.read { db ->
        val month = calendarMonth(db, 2027, 1)!!.value
        val day = calendarDay(db, "2027-01-10", "me", null).value
        CalendarFinished(
            month.days.filter { it.day == "2027-01-10" }.flatMap { it.books }.filter { it.finished }.map { it.key },
            month.books.map { it.key }, day.response.finished.map { it.key },
        )
    }

    @Test
    fun deletingASyncedFinishTakesItOutOfReadingStatsAndTheCalendarAtOnce() = runTest {
        setUp()
        // Marked read on the web, and counted by every copy, fetched after it.
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)))
        saveStats(finished = 6, periods = listOf(Period(2026, null, 5), Period(2027, null, 1)), fetchedAt = nowSeconds())
        saveStats(2027, finished = 1, periods = listOf(Period(2027, 1, 1)), fetchedAt = nowSeconds())
        saveCalendar(listOf(2), fetchedAt = nowSeconds())
        suspend fun check(moment: String) {
            assertEquals(5, stats().totals.finished, moment)
            assertEquals(listOf(5L, 0L), stats().periods.map { it.finished }, moment)
            assertEquals(0, stats(2027).totals.finished, moment)
            assertEquals(listOf(0L), stats(2027).periods.map { it.finished }, moment)
            assertEquals(CalendarFinished(emptyList(), emptyList(), emptyList()), calendarFinished(), moment)
        }

        store.record(ReadingChange.DeleteReadThrough(11), now)
        check("at once")

        relaunch()
        sync()
        check("taken in")
        bring(listOf(deleted(11)))
        caughtUp()
        check("once the feed brings the delete")

        // Fetched again, the copies leave it out themselves.
        val fetched = nowSeconds() + 1
        saveStats(finished = 5, periods = listOf(Period(2026, null, 5), Period(2027, null, 0)), fetchedAt = fetched)
        saveStats(2027, finished = 0, periods = listOf(Period(2027, 1, 0)), fetchedAt = fetched)
        saveCalendar(emptyList(), fetchedAt = fetched)
        check("fetched again")
        store.statsCaughtUp()
        check("caught up")
    }

    @Test
    fun deletingAFinishPulledAfterReadingStatsWereFetchedLeavesWhatTheyCount() = runTest {
        setUp()
        // The copy counts another Book's finish. Book 2 is then marked read
        // on the web, and a sync pulls it but fetches no Reading Stats.
        saveStats(finished = 1, periods = listOf(Period(2027, null, 1)), fetchedAt = nowSeconds() - 60)
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)))
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(1, stats().totals.finished, "the copy never counted it")
        assertEquals(listOf(1L), stats().periods.map { it.finished })
    }

    @Test
    fun deletingASyncedFinishOutsideTheRangeChangesNothing() = runTest {
        setUp()
        bring(listOf(readThrough(11, null, "2026-06-10", "finished", book = 2), readThrough(12, null, "2027-01-10", "finished", book = 3)))
        saveStats(2027, finished = 1, periods = listOf(Period(2027, 1, 1)))
        saveCalendar(listOf(3))

        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(1, stats(2027).totals.finished)
        assertEquals(listOf(1L), stats(2027).periods.map { it.finished })
        assertEquals(listOf("book-3"), calendarFinished().month)
        assertEquals(listOf("book-3"), calendarFinished().day)
    }

    @Test
    fun deletingTheFirstOfTwoFinishesLeavesTheSecondNoReread() = runTest {
        setUp()
        bring(listOf(readThrough(11, null, "2026-06-10", "finished", book = 2), readThrough(12, null, "2027-01-10", "finished", book = 2)))
        saveStats(finished = 2, rereads = 1, periods = listOf(Period(2026, null, 1), Period(2027, null, 1)), fetchedAt = nowSeconds())
        saveStats(2027, finished = 1, rereads = 1, periods = listOf(Period(2027, 1, 1)), fetchedAt = nowSeconds())
        suspend fun check(moment: String) {
            assertEquals(1, stats().totals.finished, moment)
            assertEquals(0, stats().totals.rereads, moment)
            assertEquals(listOf(0L, 1L), stats().periods.map { it.finished }, moment)
            assertEquals(1, stats(2027).totals.finished, "the finish deleted is outside 2027: $moment")
            assertEquals(0, stats(2027).totals.rereads, "but 2027's is no longer a reread: $moment")
        }

        store.record(ReadingChange.DeleteReadThrough(11), now)
        check("at once")
        relaunch()
        sync()
        bring(listOf(deleted(11)))
        caughtUp()
        check("once the feed brings the delete")
    }

    @Test
    fun deletingAFinishWhoseBookWasDeletedTakesItOutOfReadingStatsAndTheCalendar() = runTest {
        setUp()
        bring(
            listOf(
                """{"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished",""" +
                    """"paused":false,"book_title":"Gone 11"}}""",
            ),
        )
        saveStats(finished = 1, periods = listOf(Period(2027, null, 1)), fetchedAt = nowSeconds())
        saveCalendar(emptyList(), detached = listOf(11), fetchedAt = nowSeconds())
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(0, stats().totals.finished)
        assertEquals(listOf(0L), stats().periods.map { it.finished })
        assertEquals(CalendarFinished(emptyList(), emptyList(), emptyList()), calendarFinished())
    }

    @Test
    fun deletingASyncedAbandonedReadThroughTakesItOutOfDidNotFinish() = runTest {
        setUp()
        bring(listOf(readThrough(11, "2027-01-02", "2027-01-10", "abandoned", book = 2)))
        saveStats(finished = 0, didNotFinish = 1, periods = emptyList(), fetchedAt = nowSeconds())
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(0, stats().totals.didNotFinish)
    }

    // Which Read-through a deleted Read-through's sessions are, by the server's rule

    /** Listening in Book 1 today, not sent yet. */
    private suspend fun sitting(start: Double) = store.saveSitting(null, FinishedSession("sit-1", 10, start, start + 20, 0.0, 0.1, 20))

    @Test
    fun deletingAMarkAsReadWithNoBeginDayLeavesThatDaysListeningOut() = runTest {
        setUp()
        saveEmptyStats()
        // Marked read on the web, with nothing underway.
        bring(listOf(readThrough(11, null, today, "finished")))
        sitting(now)
        assertEquals(20, stats().totals.listeningSeconds)

        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        assertEquals(0, stats().totals.listeningSeconds, "the server puts the session in it, and deletes it with it")
        assertEquals(emptyMap(), calendarSeconds())
    }

    @Test
    fun deletingAnOlderReadThroughLeavesANewerSameDayReadThroughsListening() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, today, "finished"), readThrough(12, today, outcome = "underway")))
        sitting(now)

        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        assertEquals(20, stats().totals.listeningSeconds, "the server puts the session in the newer Read-through")
        assertEquals(mapOf(1L to 20.0), calendarSeconds())
    }

    @Test
    fun deletingTheReadThroughBeforeReadingAgainHereLeavesTheNewReadThroughsListening() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, today, "finished")))
        store.record(ReadingChange.Start(1), now + 10)
        sitting(now + 20)

        store.record(ReadingChange.DeleteReadThrough(11), now + 60)
        assertEquals(20, stats().totals.listeningSeconds)
        assertEquals(mapOf(1L to 20.0), calendarSeconds())
    }

    @Test
    fun startingAgainTheDayADeletedReadThroughHadListeningLeavesThatListeningOut() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, null, "underway")))
        sitting(now)
        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        store.record(ReadingChange.Start(1), now + 40)
        assertEquals(0, stats().totals.listeningSeconds, "the server puts the session in 11 before the new one exists")
        assertEquals(emptyMap(), calendarSeconds())

        sync()
        assertEquals(0, stats().totals.listeningSeconds, "taken in")
        assertEquals(emptyMap(), calendarSeconds(), "taken in")
    }

    @Test
    fun listeningAgainTheDayADeletedReadThroughFinishedLeavesItsEarlierListeningOut() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, today, today, "finished")))
        sitting(now)
        store.record(ReadingChange.AddToRead(1), now + 30)
        // Enough listening to start the Book again.
        listen(finish = false, start = now + 40)
        assertEquals(listOf("underway", "finished"), history().map { it.outcome })

        store.record(ReadingChange.DeleteReadThrough(11), now + 100)
        assertEquals(0, stats().totals.listeningSeconds, "the server puts the session in 11, before the new one began")
        assertEquals(emptyMap(), calendarSeconds())
    }

    /** Listens on in the sitting that began at now, after a pause: its later snapshot, up to 80 seconds in. */
    private suspend fun resumeSitting() = store.saveSitting(null, FinishedSession("sit-1", 10, now, now + 80, 0.0, 0.2, 80))

    @Test
    fun resumingASittingWhoseReadThroughWasDeletedLeavesItsListeningOut() = runTest {
        setUp()
        saveEmptyStats()
        bring(listOf(readThrough(11, null, today, "finished")))
        sitting(now)
        sync()
        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        resumeSitting()
        assertEquals(0, stats().totals.listeningSeconds, "the server keeps the sitting in 11, deleted with it")
        assertEquals(emptyMap(), calendarSeconds())
    }

    @Test
    fun resumingACountedSittingWhoseReadThroughWasDeletedLeavesItsListeningOut() = runTest {
        setUp()
        bring(listOf(readThrough(11, null, today, "finished")))
        sitting(now)
        sync()
        saveEmptyStats(fetchedAt = nowSeconds() + 1)
        store.statsCaughtUp()
        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        resumeSitting()
        assertEquals(0, stats().totals.listeningSeconds, "the server keeps the sitting in 11, deleted with it")
        assertEquals(emptyMap(), calendarSeconds())
    }

    @Test
    fun deletingAnOfflineListenBeforeReadingAgainLeavesTheNewReadThroughsListening() = runTest {
        setUp()
        saveEmptyStats()
        listen()
        val first = history().first()
        store.record(ReadingChange.Start(1), now + 40)
        sitting(now + 50)

        store.record(ReadingChange.DeleteReadThrough(first.id), now + 100)
        assertEquals(listOf("underway"), history().map { it.outcome })
        assertEquals(20, stats().totals.listeningSeconds)
        assertEquals(mapOf(1L to 20.0), calendarSeconds())
    }

    @Test
    fun aDeletedReadThroughTakesTheListeningOnItsDayInTheUsersTimeZone() = runTest {
        setUp()
        // 08:00 UTC is the evening before in Honolulu, the day the server
        // gives the session.
        saveEmptyStats("Pacific/Honolulu")
        bring(listOf(readThrough(11, null, "2027-01-14", "finished")))
        sitting(now)

        store.record(ReadingChange.DeleteReadThrough(11), now + 30)
        assertEquals(0, stats().totals.listeningSeconds)
        assertEquals(emptyMap(), calendarSeconds())
    }

    // Events taken in after a later one replaced their row

    @Test
    fun aSessionTakenInWhileALaterSnapshotReplacedItStaysCounted() = runTest {
        setUp()
        suspend fun snapshot(seconds: Long) = store.saveSitting(null, FinishedSession("sit-1", 10, now, now + seconds, 0.0, 0.1, seconds))
        snapshot(60)
        val sent = store.pendingJournal("", 500)
        // Paused again before the server answered.
        snapshot(90)
        answer(sent, JournalResultKind.Accepted)

        // A copy fetched now counts the 60 seconds the server took in.
        val fetchedAt = nowSeconds() + 1
        val uncounted = store.read { UnsyncedReading.uncounted(sessionSnapshots(it), countedSessions(it), fetchedAt) }
        assertEquals(listOf(30.0), uncounted.map { it.seconds - it.counted })

        // The next batch fails; the 90 seconds wait to be sent again.
        relaunch()
        assertEquals(1, store.pendingJournal("", 500).size)
    }

    @Test
    fun aPlaceTakenInWhileALaterOneReplacedItIsKeptUntilTheFeedBringsIt() = runTest {
        setUp()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        val sent = store.pendingJournal("", 500)
        store.recordPosition(10, 20.0, 0.03, now + 20, false, sitting)
        answer(sent, JournalResultKind.Accepted)
        val kept = store.read { db -> db.query("SELECT seq FROM journal_applied WHERE type = 'reading_position'") { it.long(0) } }
        assertEquals(sent.map { it.seq }, kept)
        assertEquals(listOf("reading_position"), journalTypes())
    }

    // A server that keeps what each event made (ADR 0033)

    private val outcomes = "journal_outcomes"

    /**
     * Sends what the journal would send now to a server listing outcomes,
     * which takes it in, answering reset for the events in it that can reset
     * places.
     */
    private suspend fun syncWithOutcomes(result: JournalResultKind = JournalResultKind.Accepted, reset: Boolean? = null): List<JournalRow> {
        val sent = store.pendingJournal(outcomes, 500)
        store.applyJournalResults(
            sent.map { JournalResult(id = it.eventId, result = result, reason = "", resetPositions = reset) }, sent, outcomes,
        )
        return sent
    }

    /** What a delete in rows says to the server. */
    private fun sentDeletes(rows: List<JournalRow>) = rows.filter { it.type == "read_through_delete" }.map {
        ShishoJson.decodeFromString(JournalReadThroughDeletePayload.serializer(), it.wirePayload ?: it.payload)
    }

    @Test
    fun withOutcomesADeleteNamesTheStartThatMadeItAndGoesAtOnce() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        val start = syncWithOutcomes()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        store.record(ReadingChange.AddToRead(2), now + 20)
        assertTrue(history().isEmpty())

        val sent = store.pendingJournal(outcomes, 500)
        assertEquals(listOf("read_through_delete", "to_read_add"), sent.map { it.type }, "nothing waits for the feed")
        assertEquals(listOf<String?>(start.first().eventId), sentDeletes(sent).map { it.madeBy })
        assertEquals(listOf<Long?>(null), sentDeletes(sent).map { it.readThroughId })
        store.applyJournalResults(sent.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted, reason = "") }, sent, outcomes)
        assertTrue(history().isEmpty(), "still hidden until the feed brings what the server did")
        caughtUp()
        assertTrue(history().isEmpty())
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun withOutcomesAnotherDevicesStartIsntDeletedForAStartWhoseAnswerWasLost() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        // Sent, and its answer never comes.
        store.pendingJournal(outcomes, 500)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)

        // The web started the Book first, so the server's Start made none.
        bring(listOf(readThrough(30, today, outcome = "underway")))
        val sent = syncWithOutcomes()
        assertEquals(listOf("read_through_start", "read_through_delete"), sent.map { it.type })
        assertEquals(listOf<String?>(sent.first().eventId), sentDeletes(sent).map { it.madeBy })
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id }, "the web's Read-through stays")
        assertEquals(emptyList(), journalTypes())
    }

    @Test
    fun withOutcomesAListenNotSentYetIsDeletedByItsFirstPlace() = runTest {
        setUp()
        listen(finish = false)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 30)
        val sent = store.pendingJournal(outcomes, 500)
        assertEquals(listOf("reading_position", "read_through_delete"), sent.map { it.type })
        assertEquals(listOf<String?>(sent.first().eventId), sentDeletes(sent).map { it.madeBy })
    }

    @Test
    fun aStartSentToAServerWithoutOutcomesIsStillMatchedByTheFeed() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        sync()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        // The server was upgraded since, but it took the Start in without
        // keeping what it made.
        assertEquals(emptyList(), store.pendingJournal(outcomes, 500), "the delete waits for the id")
        bring(listOf(readThrough(7, today, outcome = "underway")))
        caughtUp()
        val sent = store.pendingJournal(outcomes, 500)
        assertEquals(listOf<Long?>(7), sentDeletes(sent).map { it.readThroughId })
        assertEquals(listOf<String?>(null), sentDeletes(sent).map { it.madeBy })
    }

    // Changes behind a delete waiting for its id

    @Test
    fun changesBehindAWaitingDeleteWaitInTheJournalsOrder() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        sync()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        store.record(ReadingChange.AddToRead(2), now + 20)
        store.record(ReadingChange.AddToRead(3), now + 30)
        assertEquals(emptyList(), store.pendingJournal("", 500), "other Books' changes wait too")

        bring(listOf(readThrough(7, today, outcome = "underway")))
        caughtUp()
        val sent = sync()
        assertEquals(listOf("read_through_delete", "to_read_add", "to_read_add"), sent.map { it.type })
        assertEquals(listOf(1L, 2L, 3L), sent.mapNotNull { it.bookId })
    }

    // Places a change reset, when the server didn't

    /** Book 1's File as the server last had it: two minutes in. */
    private suspend fun bringPlace() = bring(
        listOf(
            """{"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":120,"percentage":0.2,""" +
                """"occurred_at":"2026-03-01T00:00:00Z","source":"web_reader"}}""",
        ),
    )

    private suspend fun listenSeconds() = store.read { listenProgress(it, 1, null, "me") }?.seconds

    @Test
    fun droppingAnUnsentStartPutsBackThePlacesItReset() = runTest {
        setUp()
        bringPlace()
        assertEquals(120.0, listenSeconds())
        store.record(ReadingChange.Start(1), now)
        assertEquals(0.0, listenSeconds() ?: 0.0, "starting opens the Book at the start")
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        assertEquals(emptyList(), journalTypes())
        assertEquals(120.0, listenSeconds(), "the server never reset it")
    }

    @Test
    fun aStartTheServerDidntApplyPutsBackThePlacesItReset() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.Start(1), now)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        syncWithOutcomes(reset = false)
        assertEquals(120.0, listenSeconds(), "another device had started it, so the server reset nothing")
    }

    @Test
    fun anAddToReadTheServerDidntApplyPutsBackThePlacesItReset() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.AddToRead(1), now)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        relaunch()
        syncWithOutcomes(reset = false)
        assertEquals(120.0, listenSeconds())
    }

    @Test
    fun aStartTheServerAppliedKeepsThePlacesReset() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.Start(1), now)
        syncWithOutcomes(reset = true)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        // An older server doesn't say, and the place stays reset as before.
        store.record(ReadingChange.AddToRead(2), now)
        sync()
        assertEquals(0, count("reset_saves"))
    }

    // Finishes the copies count, by the feed's cursor

    /** A feed page with entries at seq, as a server naming each entry's place in its log sends them. */
    private suspend fun bring(entries: List<String>, seq: Long) {
        cursor = maxOf(cursor, seq)
        store.apply(CatalogFixture.page(entries.map { it.replaceFirst("{\"kind\"", "{\"seq\":$seq,\"kind\"") }, seq))
    }

    @Test
    fun aFeedWithoutEndSeqGivesTheEntrysPlaceToAReadThroughThatHadNone() = runTest {
        setUp()
        bring(listOf(readThrough(11, "2027-01-10", "2027-01-12", "finished")), 30)
        // As one synced before the app kept the place.
        store.write { it.execute("UPDATE synced_read_throughs SET ended_seen_seq = NULL") }
        bring(listOf(readThrough(11, "2027-01-10", "2027-01-12", "finished")), 40)
        assertEquals(
            40L,
            store.read { db -> db.first("SELECT ended_seen_seq FROM synced_read_throughs WHERE id = 11") { it.longOrNull(0) } },
            "as the server's own migration fills it",
        )
    }

    /** A copy of all time's Reading Stats counting finished, fetched a minute ago at the feed's cursor. */
    private suspend fun saveStats(finished: Int, feedCursor: Long) = store.saveStats(
        ShishoJson.decodeFromString(
            StatsResponse.serializer(),
            """
            {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":$finished,"rereads":0,"did_not_finish":0,
              "reading_seconds":0,"listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},
              "periods":[{"year":2027,"month":null,"finished":$finished,"reading_seconds":0,"listening_seconds":0}],
              "genres":[],"tags":[],"authors":[],"kinds":[],"ratings":[],"places":[],"feed_cursor":$feedCursor}
            """,
        ),
        null, nowSeconds() - 60,
    )

    @Test
    fun deletingAFinishTheCopysCursorCountsTakesItOutThoughTheFeedBroughtItAfter() = runTest {
        setUp()
        // Finished on the web after the phone's last page, and counted by
        // Reading Stats fetched then; a later sync's page brings it.
        saveStats(finished = 2, feedCursor = 40)
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)), seq = 35)
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(1, stats().totals.finished)
        assertEquals(listOf(1L), stats().periods.map { it.finished })
    }

    @Test
    fun deletingAFinishAfterTheCopysCursorLeavesWhatItCounts() = runTest {
        setUp()
        saveStats(finished = 1, feedCursor = 40)
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)), seq = 45)
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(1, stats().totals.finished, "the copy never counted it")
    }

    @Test
    fun deletingAFinishWhoseBookWasDeletedSinceTheCalendarWasFetchedTakesItOut() = runTest {
        setUp()
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)))
        saveCalendar(listOf(2), fetchedAt = nowSeconds())
        // The Book is deleted on the server, which keeps its Read-throughs.
        bring(
            listOf(
                """{"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished",""" +
                    """"paused":false,"book_title":"Book 2"}}""",
            ),
        )
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(CalendarFinished(emptyList(), emptyList(), emptyList()), calendarFinished())
    }

    @Test
    fun aFinishFirstSeenOnceItsBookWasDeletedCountsWhereItEnded() = runTest {
        setUp()
        // Finished on the web and counted by Reading Stats; its Book was
        // deleted before the phone's next page, which moved its entry past
        // the copy's cursor but not where it ended.
        saveStats(finished = 1, feedCursor = 40)
        bring(
            listOf(
                """{"kind":"read_through","id":11,"read_through":{"id":11,"book_id":null,"end_day":"2027-01-10","outcome":"finished",""" +
                    """"paused":false,"book_title":"Book 2","end_seq":38}}""",
            ),
            seq = 45,
        )
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(0, stats().totals.finished)
        assertEquals(listOf(0L), stats().periods.map { it.finished })
    }

    @Test
    fun aFinishTheCopyDoesntCountIsntTakenFromItsRereads() = runTest {
        setUp()
        bring(listOf(readThrough(11, null, "2026-06-10", "finished", book = 2)), seq = 35)
        saveStats(finished = 1, periods = listOf(Period(2026, null, 1)), feedCursor = 40)
        // Read again on the web after the copy.
        bring(listOf(readThrough(12, null, "2027-01-10", "finished", book = 2)), seq = 45)
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(0, stats().totals.finished)
        assertEquals(0, stats().totals.rereads, "the copy counted no reread to take away")
    }

    @Test
    fun aRereadTheCopyCountsStopsBeingOneThoughAFinishItDoesntCountCameBetween() = runTest {
        setUp()
        bring(
            listOf(readThrough(11, null, "2026-06-10", "finished", book = 2), readThrough(13, null, "2027-03-10", "finished", book = 2)),
            seq = 35,
        )
        saveStats(finished = 2, rereads = 1, periods = listOf(Period(2026, null, 1), Period(2027, null, 1)), feedCursor = 40)
        bring(listOf(readThrough(12, null, "2027-01-10", "finished", book = 2)), seq = 45)
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(1, stats().totals.finished)
        assertEquals(0, stats().totals.rereads, "of what the copy counts, 13 is now the first finish")
    }

    // The user's time zone, once Reading Stats bring it

    @Test
    fun readThroughsHiddenForAWaitingDeleteFollowTheTimeZoneReadingStatsBring() = runTest {
        setUp()
        // The user's setting is Tokyo, which the phone doesn't know yet.
        val morning = 1_800_028_800.0
        inZone("America/Chicago") {
            listen(start = morning)
            store.record(ReadingChange.DeleteReadThrough(history().first().id), morning + 30)
            sync()
            bring(listOf(readThrough(11, "2027-01-16", "2027-01-16", "finished")))
            assertEquals(listOf(11L), history().map { it.id }, "not on the phone's days, nor UTC's")
            saveEmptyStats("Asia/Tokyo")
            assertTrue(history().isEmpty(), "the Tokyo day it ended is the deleted one's")
        }
    }

    // Review follow-ups

    @Test
    fun withOutcomesTheFeedDoesntMatchAnotherDevicesStartBeforeTheDeleteIsSent() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        // The web started the Book first, so the server's Start made none.
        val start = syncWithOutcomes(reset = false)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        // The next sync pulls first.
        bring(listOf(readThrough(30, today, outcome = "underway")))
        caughtUp()
        val sent = syncWithOutcomes()
        assertEquals(listOf<String?>(start.first().eventId), sentDeletes(sent).map { it.madeBy })
        assertEquals(listOf<Long?>(null), sentDeletes(sent).map { it.readThroughId }, "not the web's")
        caughtUp()
        assertEquals(listOf(30L), history().map { it.id })
    }

    @Test
    fun withOutcomesAPlaceSentIsntReplacedSoTheDeleteNamesTheOneThatStartedIt() = runTest {
        setUp()
        val (sitting, _) = ListeningRules.play(null, 10, now, 0.0)
        store.recordPosition(10, 12.0, 0.02, now + 12, false, sitting)
        val first = store.pendingJournal(outcomes, 500)
        // Read on before the answer comes, then deleted.
        store.recordPosition(10, 30.0, 0.05, now + 30, false, sitting)
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 40)
        store.applyJournalResults(first.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted, reason = "") }, first, outcomes)
        val sent = store.pendingJournal(outcomes, 500)
        assertEquals(listOf<String?>(first.first().eventId), sentDeletes(sent).map { it.madeBy })
    }

    @Test
    fun aResetTheFeedBroughtIsntUndoneByAStartTheServerDidntApply() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.Start(1), now)
        // The web started the Book, resetting its places, before the sync.
        bring(listOf("""{"kind":"reading_position","id":10,"deleted":true}"""))
        syncWithOutcomes(reset = false)
        assertEquals(0.0, listenSeconds() ?: 0.0)
    }

    @Test
    fun aPlacePutBackIsTheSameToTheLastDigit() = runTest {
        setUp()
        bring(
            listOf(
                """{"kind":"reading_position","id":10,"reading_position":{"file_id":10,"seconds":120.12345678901234,"percentage":0.2,""" +
                    """"occurred_at":"2026-03-01T00:00:00Z","source":"web_reader"}}""",
            ),
        )
        suspend fun seconds() = store.read { db -> db.first("SELECT seconds FROM reading_positions WHERE file_id = 10") { it.double(0) } }
        val before = seconds()
        store.record(ReadingChange.Start(1), now)
        syncWithOutcomes(reset = false)
        assertEquals(before, seconds())
    }

    @Test
    fun droppingAWaitingDeleteLetsWhatWaitedBehindItGo() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        sync()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        store.record(ReadingChange.AddToRead(2), now + 20)
        // The feed never brings what the Start made, as when the Book was
        // marked Reference elsewhere first.
        assertTrue(store.feedCaughtUp(nowSeconds() + 1), "so the sync sends again")
        assertEquals(listOf("to_read_add"), store.pendingJournal("", 500).map { it.type })
    }

    @Test
    fun afterTheServerWentBackADeleteItDidntUnderstandWaitsForTheIdAgain() = runTest {
        setUp()
        store.record(ReadingChange.Start(1), now)
        syncWithOutcomes()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        val sent = store.pendingJournal(outcomes, 500)
        store.applyJournalResults(sent.map { JournalResult(id = it.eventId, result = JournalResultKind.NotUnderstood, reason = "") }, sent, outcomes)
        assertEquals(emptyList<JournalRow>(), store.pendingJournal("", 500), "it waits for the id")
        bring(listOf(readThrough(7, today, outcome = "underway")))
        caughtUp()
        val again = store.pendingJournal("", 500)
        assertEquals(listOf<Long?>(7), sentDeletes(again).map { it.readThroughId })
        assertEquals(listOf<String?>(null), sentDeletes(again).map { it.madeBy })
    }

    @Test
    fun deletingAFinishTheCalendarsCursorCountsTakesItOutThoughTheFeedBroughtItAfter() = runTest {
        setUp()
        saveCalendar(listOf(2), feedCursor = 40)
        bring(listOf(readThrough(11, null, "2027-01-10", "finished", book = 2)), seq = 35)
        store.record(ReadingChange.DeleteReadThrough(11), now)
        val shown = calendarFinished()
        assertEquals(emptyList(), shown.month)
        assertEquals(emptyList(), shown.day)
    }

    @Test
    fun deletingTheOneUnderwayTheServerHadFinishedPutsBackThePlaces() = runTest {
        setUp()
        bringPlace()
        bring(listOf(readThrough(11, today, outcome = "underway")))
        store.record(ReadingChange.DeleteReadThrough(11), now)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        // The web finished it meanwhile, so the server's delete reset nothing.
        syncWithOutcomes(reset = false)
        assertEquals(120.0, listenSeconds())
    }

    @Test
    fun aWaitingDeleteThatGoesPutsBackThePlacesItReset() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.Start(1), now)
        sync()
        // A place for the Book from before the Start, brought again.
        bringPlace()
        store.record(ReadingChange.DeleteReadThrough(history().first().id), now + 10)
        assertEquals(0.0, listenSeconds() ?: 0.0)
        // The feed never brings what the Start made, so the delete goes.
        caughtUp()
        assertEquals(120.0, listenSeconds())
    }

    @Test
    fun aFullCopyWithoutAPlaceKeepsItFromComingBack() = runTest {
        setUp()
        bringPlace()
        store.record(ReadingChange.Start(1), now)
        // The web reset the place, and its deletion expired: the server sends
        // everything again, without it.
        store.startOverIfNeeded(serverSaidSo = true)
        bringCatalog()
        syncWithOutcomes(reset = false)
        assertEquals(0.0, listenSeconds() ?: 0.0)
    }
}
