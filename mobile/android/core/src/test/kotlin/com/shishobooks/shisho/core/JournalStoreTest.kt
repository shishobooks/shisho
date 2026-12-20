package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.double
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The journal of changes made on the device (ADR 0024) and the user's own
 * records from the feed, in one account's database.
 */
class JournalStoreTest {
    private val now = 1_800_000_000.0

    private suspend fun harbor(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        apply(harborPage())
    }

    private fun harborPage(duration: Int? = 600, cursor: Int = 2) =
            CatalogFixture.page(
                """
                {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
                 {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],
                  "files":[{"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,
                  "audiobook_duration_seconds":$duration,"chapters":[{"id":10,"title":"One","start_timestamp_ms":0},
                  {"id":12,"parent_id":11,"title":"Two, part one","start_timestamp_ms":300000},{"id":11,"title":"Two","start_timestamp_ms":300000}]}]}}],
                 "cursor":$cursor}
                """,
            )

    private fun position(seconds: Int, at: String, source: String = "web_reader", device: String = "null", name: String = "null", cursor: Int) =
        CatalogFixture.page(
            """{"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":$seconds,"percentage":0.6,
              "occurred_at":"$at","source":"$source","device_id":$device,"device_name":$name}}],"cursor":$cursor}""",
        )

    private suspend fun CatalogStore.journal() = read { db ->
        db.query("SELECT type, payload, held_for FROM journal ORDER BY seq") { it.string("type") to it.string("payload") }
    }

    private fun payload(json: String): JsonObject = ShishoJson.parseToJsonElement(json).jsonObject

    private suspend fun CatalogStore.acceptAll() {
        val sent = pendingJournal("", 10)
        applyJournalResults(sent.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted) }, sent, "")
    }

    private suspend fun CatalogStore.choice() = read { db -> PlaceRules.open(localPlace(db, 5), serverPlace(db, 5), "me") }

    /**
     * A File whose length changes, as when a Scan adds a Track, keeps its
     * places' seconds and shows them as a share of the new length, as the
     * server rescales its own (MergeAudioFiles): the cover's percent agrees
     * with the Listen card's.
     */
    @Test
    fun aFileThatGrowsShowsItsPlacesByTheNewLength() = runTest {
        val store = harbor()
        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"read_through","id":3,"read_through":{"id":3,"book_id":1,"begin_day":"2026-05-01","outcome":"underway","paused":false}},
                 {"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":300,"percentage":0.5,
                  "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}}],"cursor":3}""",
            ),
        )
        assertEquals(0.5, store.read { books(it, null) }.single().progress)
        store.recordPosition(5, 300.0, 0.5, now, atEnd = false, sitting = null)

        store.apply(harborPage(duration = 1200, cursor = 4))
        assertEquals(0.25, store.read { books(it, null) }.single().progress, "this device's place")
        assertEquals(0.25, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
        assertEquals(0.25, store.read { db -> db.first("SELECT percentage FROM reading_positions WHERE file_id = 5") { it.double(0) } }, "the server's, which may come before its own rescaled one")

        // The server's place rescaled for a longer File, arriving before
        // the File, stays as the server put it, even given only as a
        // percentage.
        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"percentage":0.125,
                  "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}}],"cursor":5}""",
            ),
        )
        store.apply(harborPage(duration = 2400, cursor = 6))
        assertEquals(0.125, store.read { db -> db.first("SELECT percentage FROM reading_positions WHERE file_id = 5") { it.double(0) } })

        // The same length again changes nothing, as a place at the very end
        // stays finished.
        store.recordPosition(5, 2399.5, 1.0, now + 1, atEnd = true, sitting = null)
        store.apply(harborPage(duration = 2400, cursor = 7))
        assertEquals(1.0, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
    }

    /**
     * A File whose length a Scan didn't record shows its places by its
     * length once one does, as the server works out its own then.
     */
    @Test
    fun aFileWhoseLengthBecomesKnownShowsItsPlacesByIt() = runTest {
        val store = CatalogFixture.store().apply {
            startOverIfNeeded()
            apply(harborPage(duration = null))
        }
        store.recordPosition(5, 300.0, 0.0, now, atEnd = false, sitting = null)
        store.apply(harborPage(duration = 1200, cursor = 3))
        assertEquals(0.25, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
    }

    /**
     * A File that comes back with a new length, as after a server's app
     * protocol left it out for a while, shows the places kept here by it.
     */
    @Test
    fun aFileThatComesBackShowsItsPlacesByItsLength() = runTest {
        val store = harbor()
        store.recordPosition(5, 300.0, 0.5, now, atEnd = false, sitting = null)
        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights",
                 "sort_title":"Harbor Lights","created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],
                 "genres":[],"tags":[],"files":[]}}],"cursor":3}""",
            ),
        )
        store.apply(harborPage(duration = 1200, cursor = 4))
        assertEquals(0.25, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
    }

    /**
     * A place saved by a player still holding the length it opened with,
     * which a Scan has just changed, is a share of the length the catalog
     * has, here and in its event. One at the end stays at the end.
     */
    @Test
    fun aPlaceIsAShareOfTheCatalogsLength() = runTest {
        val store = harbor()
        store.apply(harborPage(duration = 1200, cursor = 3))
        store.recordPosition(5, 300.0, 0.5, now, atEnd = false, sitting = null)
        assertEquals(0.25, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
        assertEquals(0.25, payload(store.journal().last().second)["percentage"]?.jsonPrimitive?.double, "its event")

        store.recordPosition(5, 1199.0, 1.0, now + 1, atEnd = true, sitting = null)
        assertEquals(1.0, store.read { db -> db.first("SELECT percentage FROM local_positions WHERE file_id = 5") { it.double(0) } })
    }

    @Test
    fun theFeedCarriesChaptersAndPositions() = runTest {
        val store = harbor()
        val file = assertNotNull(store.read { listeningFile(it, 5) })
        assertEquals(600.0, file.duration)
        assertEquals(listOf(AudioChapter("One", 0.0), AudioChapter("Two", 300.0)), file.chapters)

        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":120,"percentage":0.2,
                  "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}},
                 {"kind":"read_through","id":3,"read_through":{"id":3,"book_id":1,"begin_day":"2026-05-01","outcome":"underway","paused":false}}],
                 "cursor":4}""",
            ),
        )
        val place = assertNotNull(store.read { serverPlace(it, 5) })
        assertEquals(120.0, place.seconds)
        assertEquals("web_reader", place.source)
        val progress = assertNotNull(store.read { listenProgress(it, 1, ownDeviceId = "me") })
        assertEquals(120.0, progress.seconds)
        assertTrue(progress.underway)

        store.apply(CatalogFixture.page("""{"entries":[{"kind":"reading_position","id":5,"deleted":true},{"kind":"read_through","id":3,"deleted":true}],"cursor":6}"""))
        assertNull(store.read { serverPlace(it, 5) })
        assertFalse(assertNotNull(store.read { listenProgress(it, 1, ownDeviceId = "me") }).underway)
    }

    /**
     * Starting over from the server's first page drops a place the server
     * reset meanwhile, unless this device still has moves to send.
     */
    @Test
    fun startingOverDropsAPlaceTheServerReset() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.acceptAll()
        val places = suspend { store.read { db -> db.longs("SELECT file_id FROM local_positions") } }
        assertEquals(listOf(5L), places())

        store.startOverIfNeeded(serverSaidSo = true, at = 2)
        store.recordPosition(5, 40.0, 0.06, now + 1, atEnd = false, sitting = null)
        store.apply(harborPage())
        assertEquals(listOf(5L), places(), "a move still to send keeps it")

        store.acceptAll()
        store.startOverIfNeeded(serverSaidSo = true, at = 2)
        store.apply(harborPage())
        assertEquals(emptyList(), places())
    }

    /**
     * An event the server didn't understand waits for its capabilities to
     * change, so trying again in the background has nothing to send.
     */
    @Test
    fun heldEventsArentWaitingToBeSent() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        assertEquals(1, store.read(::sendableCount))
        val sent = store.pendingJournal("a", 10)
        store.applyJournalResults(sent.map { JournalResult(id = it.eventId, result = JournalResultKind.NotUnderstood) }, sent, "a")
        assertEquals(1, store.read(::pendingCount))
        assertEquals(0, store.read(::sendableCount))
    }

    /** Only an audiobook is listened to, even when its File is named. */
    @Test
    fun anEbookIsntListenedTo() = runTest {
        val store = harbor()
        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"book","id":2,"library_id":1,"book":{"id":2,"library_id":1,"title":"Tide Tables","sort_title":"Tide Tables",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","authors":[],"series":[],"genres":[],"tags":[],
                  "files":[{"id":7,"file_type":"epub","file_role":"main","size_bytes":10}]}}],"cursor":3}""",
            ),
        )
        assertNull(store.read { listeningFile(it, 7) })
        assertNull(store.read { listenProgress(it, 2, fileId = 7, ownDeviceId = "me") })
        assertNotNull(store.read { listeningFile(it, 5) })
    }

    /** Moves of one sitting replace each other until sent; reaching the end is always sent, and so is every session. */
    @Test
    fun movesOfOneSittingReplaceEachOther() = runTest {
        val store = harbor()
        val sitting = ListeningRules.play(null, 5, now, 0.0).first
        store.recordPosition(5, 5.0, 0.01, now + 5, atEnd = false, sitting = sitting)
        store.recordPosition(5, 10.0, 0.02, now + 10, atEnd = false, sitting = sitting)
        store.recordPosition(5, 600.0, 1.0, now + 20, atEnd = true, sitting = sitting)
        store.saveSitting(null, FinishedSession("sit-1", 5, now, now + 20, 0.0, 1.0, 20))

        val rows = store.journal()
        assertEquals(listOf("reading_position", "reading_position", "reading_session"), rows.map { it.first })
        val first = payload(rows[0].second)
        assertEquals(10.0, first["seconds"]?.jsonPrimitive?.double)
        assertEquals(10.0, first["listened_seconds"]?.jsonPrimitive?.double)
        assertNotNull(first["listening_since"])
        assertEquals(false, first["at_end"]?.jsonPrimitive?.boolean)
        assertEquals(true, payload(rows[1].second)["at_end"]?.jsonPrimitive?.boolean)
        assertEquals(20L, payload(rows[2].second)["duration"]?.jsonPrimitive?.long)
        assertEquals("sit-1", payload(rows[2].second)["session_id"]?.jsonPrimitive?.content)

        val local = assertNotNull(store.read { localPlace(it, 5) })
        assertEquals(600.0, local.seconds)
        assertTrue(local.pending)
    }

    /**
     * The server's answer: taken in and repeated events are done, refused
     * ones are dropped with a note, and ones it didn't understand wait until
     * its capabilities change.
     */
    @Test
    fun applyingTheServersResults() = runTest {
        val store = harbor()
        for (seconds in listOf(5.0, 10.0, 15.0, 20.0)) store.recordPosition(5, seconds, 0.1, now, atEnd = true, sitting = null)
        val sent = store.pendingJournal("", 10)
        assertEquals(4, sent.size)
        val kinds = listOf(JournalResultKind.Accepted, JournalResultKind.Duplicate, JournalResultKind.Refused, JournalResultKind.NotUnderstood)
        val results = sent.zip(kinds).map { (row, kind) ->
            JournalResult(id = row.eventId, result = kind, reason = if (kind == JournalResultKind.Refused) "The File was deleted." else "")
        }
        store.applyJournalResults(results, sent, "")

        assertEquals(1, store.journal().size)
        assertTrue(store.pendingJournal("", 10).isEmpty())
        assertEquals(listOf(sent[3].eventId), store.pendingJournal("highlights", 10).map { it.eventId })
        assertEquals(listOf("The File was deleted."), store.read(::journalNotes).map { it.reason })
        store.dismissJournalNotes()
        assertTrue(store.read(::journalNotes).isEmpty())
    }

    /** The server's place when the device first moved since its last sync is kept. */
    @Test
    fun theBaseIsTheServersPlaceWhenTheDeviceFirstMoved() = runTest {
        val store = harbor()
        store.apply(position(120, "2026-05-01T10:00:00Z", cursor = 4))
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2026-05-02T10:00:00Z", cursor = 6))
        store.recordPosition(5, 40.0, 0.06, now + 10, atEnd = false, sitting = null)

        val choice = store.choice()
        assertEquals(40.0, choice.start)
        assertEquals(400.0, choice.offer?.seconds)
    }

    /** Another device's place that arrives while this one has moves to send is kept as an offer until the user picks. */
    @Test
    fun anotherDevicesPlaceIsKeptAsAnOfferUntilResolved() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2026-05-02T10:00:00Z", cursor = 4), ownDeviceId = "me")
        // This device's move reached the server, and replaced the web's.
        store.acceptAll()
        store.apply(position(30, "2027-01-15T08:00:00Z", source = "shisho_app", device = "\"me\"", cursor = 6), ownDeviceId = "me")

        val choice = store.choice()
        assertEquals(30.0, choice.start)
        assertEquals(400.0, choice.offer?.seconds)
        store.resolveOffer(5)
        assertNull(store.read { localPlace(it, 5) }?.offer)
    }

    /** A place cleared on the server isn't offered again; this device's moves stay its place. */
    @Test
    fun aResetDropsAnOfferKeptFromTheServersPlace() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2026-05-02T10:00:00Z", cursor = 4), ownDeviceId = "me")
        assertNotNull(store.read { localPlace(it, 5) }?.offer)

        store.apply(CatalogFixture.page("""{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":6}"""), ownDeviceId = "me")

        val local = assertNotNull(store.read { localPlace(it, 5) })
        assertNull(local.offer)
        assertEquals(30.0, local.seconds)
        assertTrue(local.pending)
    }

    /** A place from a Device names it, and an offer kept from it keeps the name; a renamed Device's name follows. */
    @Test
    fun anotherDevicesPlaceKeepsItsName() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2030-05-02T10:00:00Z", "kobo", "\"kobo-1\"", "\"Robin's Kobo\"", 4), ownDeviceId = "me")
        assertEquals("Robin's Kobo", store.read { serverPlace(it, 5) }?.deviceName)
        assertEquals("Robin's Kobo", store.read { localPlace(it, 5) }?.offer?.deviceName)

        store.apply(position(400, "2030-05-02T10:00:00Z", "kobo", "\"kobo-1\"", "\"Study Kobo\"", 6), ownDeviceId = "me")
        assertEquals("Study Kobo", store.read { localPlace(it, 5) }?.offer?.deviceName)

        // The Device was deleted: its place stays, with no name.
        store.apply(position(400, "2030-05-02T10:00:00Z", "kobo", cursor = 8), ownDeviceId = "me")
        assertNull(store.read { serverPlace(it, 5) }?.deviceName)
        assertNull(assertNotNull(store.read { localPlace(it, 5) }?.offer).deviceName)
    }

    /** Another Device's move at the same moment is a different move: the offer kept stays the first. */
    @Test
    fun aMoveAtTheSameMomentFromAnotherDeviceKeepsTheOffersName() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2030-05-02T10:00:00Z", "kobo", "\"kobo-1\"", "\"Kobo One\"", 4), ownDeviceId = "me")
        store.apply(position(800, "2030-05-02T10:00:00Z", "kobo", "\"kobo-2\"", "\"Kobo Two\"", 6), ownDeviceId = "me")
        val offer = assertNotNull(store.read { localPlace(it, 5) }?.offer)
        assertEquals(400.0, offer.seconds)
        assertEquals("Kobo One", offer.deviceName)
    }

    /** Staying put dismisses the offer for good. */
    @Test
    fun stayingPutIsRemembered() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(position(400, "2030-05-02T10:00:00Z", cursor = 4), ownDeviceId = "me")
        store.acceptAll()
        store.resolveOffer(5)
        assertEquals(PlaceRules.Choice(30.0, null), store.choice())
    }

    /** The server resetting the place resets this device's synced place too, but not moves still to send. */
    @Test
    fun aResetPlaceIsForgottenUnlessMovesWait() = runTest {
        val store = harbor()
        store.recordPosition(5, 30.0, 0.05, now, atEnd = false, sitting = null)
        store.apply(CatalogFixture.page("""{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":4}"""))
        assertNotNull(store.read { localPlace(it, 5) })

        store.acceptAll()
        store.apply(CatalogFixture.page("""{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":6}"""))
        assertNull(store.read { localPlace(it, 5) })
    }

    /** Each pause queues the sitting's session so far; one not yet sent is replaced by the next. */
    @Test
    fun snapshotsOfASittingReplaceEachOtherUntilSent() = runTest {
        val store = harbor()
        var sitting = ListeningRules.play(null, 5, now, 0.0).first
        sitting = ListeningRules.pause(sitting, now + 60, 0.1)
        store.saveSitting(sitting, ListeningRules.finish(sitting))
        sitting = ListeningRules.play(sitting, 5, now + 90, 0.1).first
        sitting = ListeningRules.pause(sitting, now + 150, 0.2)
        store.saveSitting(sitting, ListeningRules.finish(sitting))

        val rows = store.journal()
        assertEquals(1, rows.size)
        val snapshot = payload(rows[0].second)
        assertEquals(sitting.id, snapshot["session_id"]?.jsonPrimitive?.content)
        assertEquals(120L, snapshot["duration"]?.jsonPrimitive?.long)
        assertEquals(sitting, store.read(::openSitting))

        store.acceptAll()
        store.saveSitting(null, ListeningRules.finish(sitting))
        assertEquals(1, store.journal().size)
        assertNull(store.read(::openSitting))
    }

    /** With two audiobooks the Listen button plays the one listened to last. */
    @Test
    fun aBookWithTwoAudiobooks() = runTest {
        val store = harbor()
        store.apply(
            CatalogFixture.page(
                """{"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
                  "created_at":"2026-01-01T00:00:00Z","cover_version":"9-1","authors":[],"series":[],"genres":[],"tags":[],"files":[
                  {"id":9,"file_type":"epub","file_role":"main","size_bytes":10,"cover_version":"9-1"},
                  {"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,"display_name":"Unabridged","audiobook_duration_seconds":600,
                   "cover_version":"5-2","narrators":[{"person_id":1,"name":"Ann Reader"},{"person_id":2,"name":"Ned Narrator"}]},
                  {"id":6,"file_type":"m4b","file_role":"main","size_bytes":10,"display_name":"Abridged","audiobook_duration_seconds":300,
                   "cover_version":"","narrators":[{"person_id":2,"name":"Ned Narrator"}]}]}}],"cursor":4}""",
            ),
        )
        val unabridged = assertNotNull(store.read { listeningFile(it, 5) })
        assertEquals("5-2", unabridged.coverVersion)
        assertEquals(listOf("Ann Reader", "Ned Narrator"), unabridged.narrators)

        var progress = assertNotNull(store.read { listenProgress(it, 1, ownDeviceId = "me") })
        assertEquals(5L, progress.fileId, "the first audiobook, before any listening")
        assertEquals(2, progress.audiobookCount)
        store.recordPosition(6, 30.0, 0.1, now, atEnd = false, sitting = null)
        progress = assertNotNull(store.read { listenProgress(it, 1, ownDeviceId = "me") })
        assertEquals(6L, progress.fileId)
        assertEquals("Abridged", progress.fileName)
        assertEquals(6L, store.read(::lastListenedFile))
    }

    @Test
    fun journalTimesHaveMilliseconds() {
        assertEquals("2027-01-15T08:00:00.000Z", JournalTime.string(1_800_000_000.0 + 0 - 1_800_000_000.0 + 1_800_000_000.0).let {
            JournalTime.string(java.time.Instant.parse("2027-01-15T08:00:00Z").epochSecond.toDouble())
        })
        assertEquals("2027-01-15T08:00:00.250Z", JournalTime.string(java.time.Instant.parse("2027-01-15T08:00:00Z").epochSecond + 0.25))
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
