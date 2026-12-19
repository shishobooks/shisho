package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.models.ReadingKind
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.JournalBookPayload
import com.shishobooks.shisho.api.shishoapp.JournalEventType
import com.shishobooks.shisho.api.shishoapp.JournalPositionPayload
import com.shishobooks.shisho.api.shishoapp.JournalRatingPayload
import com.shishobooks.shisho.api.shishoapp.JournalReadThroughDeletePayload
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.KSerializer
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** What makes a sync fetch the calendar's copies again, and how a session splits across days. */
class ReadingCalendarStaleTest {
    private fun <T> row(type: JournalEventType, serializer: KSerializer<T>, payload: T) =
        JournalRow(1, "e", type.raw, 0.0, journalJson.encodeToString(serializer, payload))

    @Test
    fun readingChangesCanChangeTheCalendar() {
        val session = row(
            JournalEventType.ReadingSession, JournalSessionPayload.serializer(),
            JournalSessionPayload(sessionId = "sit", fileId = 10, startedAt = "2026-11-11T05:40:00Z", endedAt = "2026-11-11T06:20:00Z", endPercentage = 0.5),
        )
        assertTrue(changesCalendar(session, emptyMap()))
        assertTrue(changesCalendar(row(JournalEventType.ReadThroughFinish, JournalBookPayload.serializer(), JournalBookPayload(2, "2026-11-12")), emptyMap()))
        assertTrue(changesCalendar(row(JournalEventType.ReadThroughDelete, JournalReadThroughDeletePayload.serializer(), JournalReadThroughDeletePayload(readThroughId = 7)), emptyMap()))
        assertTrue(changesCalendar(row(JournalEventType.ReferenceMark, JournalBookPayload.serializer(), JournalBookPayload(2)), emptyMap()))
        assertFalse(changesCalendar(row(JournalEventType.RatingSet, JournalRatingPayload.serializer(), JournalRatingPayload(2, 4)), emptyMap()))
    }

    private fun position(file: Long, seconds: Double? = null, page: Long? = null, percentage: Double, atEnd: Boolean = false) =
        row(JournalEventType.ReadingPosition, JournalPositionPayload.serializer(), JournalPositionPayload(file, page = page, seconds = seconds, percentage = percentage, atEnd = atEnd))

    @Test
    fun aPositionChangesTheCalendarWhereTheServerWouldCallItTheEnd() {
        val files = mapOf(
            10L to CalendarFile(LayerFile(1, supplement = false, duration = 120.0), finished = false),
            20L to CalendarFile(LayerFile(2, supplement = false, duration = 600.0), finished = false),
            30L to CalendarFile(LayerFile(3, supplement = false), finished = false),
            40L to CalendarFile(LayerFile(4, supplement = false, pageCount = 20), finished = false),
            50L to CalendarFile(LayerFile(5, supplement = false, duration = 60.0), finished = false),
            60L to CalendarFile(LayerFile(6, supplement = true, duration = 600.0), finished = false),
            70L to CalendarFile(LayerFile(7, supplement = false), finished = true),
        )
        fun changes(row: JournalRow) = changesCalendar(row, files)

        // A source reporting the end can finish a Read-through.
        assertTrue(changes(position(30, percentage = 0.4, atEnd = true)))
        // The last minute of a two-minute audiobook is its end, 58% in.
        assertTrue(changes(position(10, seconds = 70.0, percentage = 0.58)))
        assertTrue(changes(position(10, seconds = 60.0, percentage = 0.5)))
        assertFalse(changes(position(10, seconds = 59.5, percentage = 0.49)))
        // And of a ten-minute one, from 9:00.
        assertTrue(changes(position(20, seconds = 540.0, percentage = 0.9)))
        assertFalse(changes(position(20, seconds = 539.0, percentage = 0.89)))
        assertFalse(changes(position(20, seconds = 500.0, percentage = 0.83)))
        // An audiobook no longer than that minute ends only when playback does.
        assertFalse(changes(position(50, seconds = 59.0, percentage = 0.98)))
        // A Page-based File's last page.
        assertTrue(changes(position(40, page = 19, percentage = 0.95)))
        assertFalse(changes(position(40, page = 18, percentage = 0.9)))
        // An ebook's place says nothing of its end; only its reader can.
        assertFalse(changes(position(30, percentage = 0.99)))
        // A supplement isn't the Book.
        assertFalse(changes(position(60, seconds = 590.0, percentage = 0.98, atEnd = true)))
        // Any place in a Book finished with nothing underway can take back an
        // automatic finish.
        assertTrue(changes(position(70, percentage = 0.5)))
        // A File the catalog doesn't have can't be told.
        assertTrue(changes(position(99, percentage = 0.1)))
    }

    @Test
    fun aKeyReadsBackFromItsRaw() {
        for (key in listOf(CalendarCacheKey.Heatmap(null), CalendarCacheKey.Heatmap(2026), CalendarCacheKey.Month(2026, 3), CalendarCacheKey.Day("2026-03-04"))) {
            assertEquals(key, CalendarCacheKey.of(key.raw))
        }
        assertNull(CalendarCacheKey.of("nonsense"))
    }

    @Test
    fun aSessionAcrossADayThatBeginsAtOneSplitsAtTheNextMidnight() {
        // In Santiago, September 6, 2026 begins at 01:00: clocks skip midnight.
        // 11:30 PM that day to 12:30 AM on the 7th is half on each, as the
        // server splits it.
        val santiago = ZoneId.of("America/Santiago")
        val start = assertNotNull(timestamp("2026-09-07T02:30:00Z"))
        val parts = UnsyncedReading.splitByDay(start, start + 3600, 3600.0, santiago)
        assertEquals(listOf("2026-09-06", "2026-09-07"), parts.map { it.day })
        assertEquals(1800.0, parts[0].seconds, 0.001)
        assertEquals(1800.0, parts[1].seconds, 0.001)

        // And across the skipped midnight itself, 11:30 PM on the 5th to 1:30
        // AM on the 6th, an hour long.
        val before = assertNotNull(timestamp("2026-09-06T03:30:00Z"))
        val across = UnsyncedReading.splitByDay(before, before + 3600, 3600.0, santiago)
        assertEquals(listOf("2026-09-05", "2026-09-06"), across.map { it.day })
        assertEquals(1800.0, across[0].seconds, 0.001)
        assertEquals(1800.0, across[1].seconds, 0.001)
    }
}

/** The calendar's copies a sync fetches again, read from the account's database. */
class ReadingCalendarRefreshStoreTest {
    private val start = 1_800_000_000.0 // 2027-01-15T08:00:00Z

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        val books = (1..2).map { id ->
            """
            {"kind":"book","id":$id,"library_id":1,"book":{"id":$id,"library_id":1,"title":"Book $id","sort_title":"Book $id",
             "created_at":"2026-01-01T00:00:00Z","cover_version":"","files":[{"id":${id * 10},"file_type":"m4b","file_role":"main",
             "size_bytes":10,"audiobook_duration_seconds":${if (id == 1) 120 else 600}}]}}
            """
        }
        apply(
            CatalogFixture.page(
                listOf("""{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}}""") + books,
                cursor = 2,
            ),
        )
        saveStats(stats("UTC"), null, start)
    }

    private fun stats(zone: String) = ShishoJson.decodeFromString(
        StatsResponse.serializer(),
        """
        {"year":null,"years":[],"time_zone":"$zone","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
          "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
          "kinds":[],"ratings":[],"places":[]}
        """,
    )

    private suspend fun CatalogStore.listen(sitting: String, seconds: Long, from: Double) =
        saveSitting(null, FinishedSession(sitting, 10, from, from + seconds, 0.0, 0.5, seconds))

    private suspend fun CatalogStore.pending() = pendingJournal("", 500)

    private suspend fun CatalogStore.count(table: String) = read { db -> db.first("SELECT COUNT(*) FROM $table") { it.int(0) } ?: 0 }

    @Test
    fun everyCopyIsFetchedAgainOnceAChangeThatCanAlterItWasSent() = runTest {
        val store = store()
        store.saveCalendar(StatsHeatmapResponse(), CalendarCacheKey.Heatmap(null), start)
        store.saveCalendar(StatsCalendarResponse(year = 2026, month = 12), CalendarCacheKey.Month(2026, 12), start)
        store.saveCalendar(StatsDayResponse(day = "2020-01-01", timeZone = "UTC"), CalendarCacheKey.Day("2020-01-01"), start)
        assertEquals(emptyList(), store.calendarCopiesToRefresh(), "nothing sent, nothing stale")

        // The server decides which days a change lands on, so every copy goes
        // stale, a day years before the session included.
        store.listen("sit-1", 600, start)
        store.markCalendarStale(store.pending())
        assertEquals(
            setOf(CalendarCacheKey.Heatmap(null), CalendarCacheKey.Month(2026, 12), CalendarCacheKey.Day("2020-01-01")),
            store.calendarCopiesToRefresh().toSet(),
        )

        store.calendarRefreshed(nowSeconds() + 1)
        assertEquals(emptyList(), store.calendarCopiesToRefresh())
        assertEquals(3, store.count("calendar_cache"), "fetching again doesn't drop copies")
    }

    @Test
    fun aPlaceInAShortAudiobooksLastMinuteMarksTheCalendarStale() = runTest {
        val store = store()
        store.saveCalendar(StatsHeatmapResponse(), CalendarCacheKey.Heatmap(null), start)
        // Book 1's audiobook is two minutes long, and Book 2's ten.
        suspend fun marks(file: Long, seconds: Double): Boolean {
            store.calendarRefreshed(nowSeconds() + 1)
            assertEquals(emptyList(), store.calendarCopiesToRefresh())
            val payload = JournalPositionPayload(file, seconds = seconds, percentage = seconds / if (file == 10L) 120 else 600)
            store.markCalendarStale(
                listOf(JournalRow(1, "e", JournalEventType.ReadingPosition.raw, nowSeconds(), journalJson.encodeToString(JournalPositionPayload.serializer(), payload))),
            )
            return store.calendarCopiesToRefresh().isNotEmpty()
        }
        assertTrue(marks(10, 70.0), "1:10 of 2:00 is the server's end, though 58% in")
        assertFalse(marks(20, 70.0))
        assertTrue(marks(20, 540.0))

        // Once Book 2 is finished, any place in it can take the finish back.
        store.record(ReadingChange.Finish(2))
        assertTrue(marks(20, 70.0))
    }

    @Test
    fun theDeviceKeepsTheCopiesTheCalendarShowedLast() = runTest {
        val store = store()
        for (day in 1..12) {
            val key = "2026-03-%02d".format(day)
            store.saveCalendar(StatsDayResponse(day = key, timeZone = "UTC"), CalendarCacheKey.Day(key), start, now = start + day)
        }
        val kept = store.read { db -> db.query("SELECT cache_key FROM calendar_cache ORDER BY cache_key") { it.string(0) } }
        assertEquals((3..12).map { "day:2026-03-%02d".format(it) }, kept)

        // A sync's copy doesn't count as shown, nor replace a newer one.
        store.saveCalendar(StatsDayResponse(day = "2026-03-03", timeZone = "UTC"), CalendarCacheKey.Day("2026-03-03"), start - 60, viewed = false)
        val fetched = store.read { db -> db.first("SELECT fetched_at FROM calendar_cache WHERE cache_key = 'day:2026-03-03'") { it.double(0) } }
        assertEquals(start, fetched)
    }

    @Test
    fun aDayCopyLaysThisDevicesReadingInItsOwnTimeZone() = runTest {
        val store = store()
        // 11:40 PM in Chicago, the 14th, though 5:40 AM on the 15th in UTC,
        // which Reading Stats still say.
        store.saveCalendar(StatsDayResponse(day = "2027-01-14", timeZone = "America/Chicago"), CalendarCacheKey.Day("2027-01-14"), start)
        store.listen("sit-1", 600, assertNotNull(timestamp("2027-01-15T05:40:00Z")))
        val shown = store.read { calendarDay(it, "2027-01-14", "me", "Pixel") }
        assertEquals(1, shown.value.response.sessions.size)
    }

    @Test
    fun aDayCopyKeepsWhichSessionsKnowOnlyTheirDay() = runTest {
        // A Session imported from Audible knows only its day (ADR 0039), and
        // the day saved for offline use still says so.
        val store = store()
        val imported = StatsDaySession(
            id = 1, book = StatsBookRef(key = "book-1", title = "Dune"), startedAt = "2027-01-14T18:00:00Z", endedAt = "2027-01-14T18:21:00Z",
            dayOnly = true, seconds = 1260, kind = ReadingKind.Listening, source = ReadingSource.Audible, measured = true,
        )
        val timed = StatsDaySession(
            id = 2, book = StatsBookRef(key = "book-1", title = "Dune"), startedAt = "2027-01-14T14:00:00Z", endedAt = "2027-01-14T14:30:00Z",
            seconds = 1800, kind = ReadingKind.Listening, source = ReadingSource.WebReader, measured = true,
        )
        store.saveCalendar(StatsDayResponse(day = "2027-01-14", timeZone = "UTC", sessions = listOf(imported, timed)), CalendarCacheKey.Day("2027-01-14"), start)
        val shown = store.read { calendarDay(it, "2027-01-14", "me", "Pixel") }
        assertEquals(listOf(1L, 2L), shown.value.response.sessions.map { it.id })
        assertEquals(listOf(true, false), shown.value.response.sessions.map { it.dayOnly })
    }

    @Test
    fun aDayAnOlderAppSavedStillShowsAudiblesSessionsWithNoTime() = runTest {
        // An app from before day_only saved the day without the field, but
        // kept Audible as the source, and every Audible Session knows only
        // its day (ADR 0039).
        val store = store()
        val body = """
            {"day":"2027-01-14","time_zone":"UTC","finished":[],"sessions":[
              {"id":1,"book":{"key":"book-1","title":"Dune"},"started_at":"2027-01-14T12:00:00Z",
               "ended_at":"2027-01-14T12:21:00Z","seconds":1260,"start_percentage":0.07,"end_percentage":0.12,
               "kind":"listening","source":"audible","measured":true},
              {"id":2,"book":{"key":"book-1","title":"Dune"},"started_at":"2027-01-14T14:00:00Z",
               "ended_at":"2027-01-14T14:30:00Z","seconds":1800,"start_percentage":0.12,"end_percentage":0.2,
               "kind":"listening","source":"web_reader","measured":true}]}
        """.trimIndent()
        store.saveCalendar(ShishoJson.decodeFromString(StatsDayResponse.serializer(), body), CalendarCacheKey.Day("2027-01-14"), start)
        val sessions = store.read { calendarDay(it, "2027-01-14", "me", "Pixel") }.value.response.sessions
        assertEquals(listOf(true, false), sessions.map(CalendarLayout::knowsOnlyItsDay))
        val lanes = CalendarLayout.dayLanes(sessions, "2027-01-14", ZoneId.of("UTC"))
        assertEquals(listOf(2L), CalendarLayout.timedLanes(lanes).flatMap { it.sessions }.map { it.session.id })
        assertEquals("21m", CalendarLayout.sessionLine(sessions[0], "12:00 PM to 12:21 PM", listOf("21m")))
    }

    @Test
    fun readingStatsInAnotherTimeZoneDropEveryCopy() = runTest {
        val store = store()
        store.saveCalendar(StatsCalendarResponse(year = 2027, month = 1), CalendarCacheKey.Month(2027, 1), start)
        store.saveCalendar(StatsDayResponse(day = "2027-01-15", timeZone = "UTC"), CalendarCacheKey.Day("2027-01-15"), start)
        store.calendarCopiesToRefresh()
        assertEquals(2, store.count("calendar_cache"), "the same zone keeps them")

        store.saveStats(stats("America/Chicago"), null, nowSeconds())
        store.calendarCopiesToRefresh()
        assertEquals(0, store.count("calendar_cache"))

        // A copy fetched in the new zone stays.
        store.saveCalendar(StatsCalendarResponse(year = 2027, month = 1), CalendarCacheKey.Month(2027, 1), nowSeconds())
        store.calendarCopiesToRefresh()
        assertEquals(1, store.count("calendar_cache"))
    }

    @Test
    fun aCalendarCopyHoldsBackWhatItDoesntCount() = runTest {
        val store = store()
        store.saveCalendar(StatsDayResponse(day = "2026-01-01", timeZone = "UTC"), CalendarCacheKey.Day("2026-01-01"), nowSeconds() - 90 * 86400)
        store.listen("sit-1", 600, start)
        val rows = store.pending()
        store.applyJournalResults(rows.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted) }, rows, "")
        assertEquals(1, store.count("unstated_sessions"))
        store.saveStats(stats("UTC"), null, nowSeconds())
        store.statsCaughtUp()
        assertEquals(1, store.count("unstated_sessions"), "the copy, not fetched again, doesn't count it")
    }
}
