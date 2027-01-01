package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.ShishoJson
import com.shishobooks.shisho.api.models.ReadingKind
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.JournalResult
import com.shishobooks.shisho.api.shishoapp.JournalResultKind
import com.shishobooks.shisho.api.shishoapp.JournalSessionPayload
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDay
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDayBook
import com.shishobooks.shisho.api.shishoapp.StatsCalendarResponse
import com.shishobooks.shisho.api.shishoapp.StatsDay
import com.shishobooks.shisho.api.shishoapp.StatsDayResponse
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import com.shishobooks.shisho.api.shishoapp.StatsHeatmapResponse
import com.shishobooks.shisho.api.shishoapp.StatsResponse
import kotlinx.coroutines.test.runTest
import java.time.Instant
import java.time.ZoneId
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Reading Stats' Calendar counts reading done on this device that the server
 * hasn't counted yet, as the Overview does: on the days of the server's time
 * zone it fell on, once, and alone before a part was ever fetched
 * (CalendarLayering).
 */
class ReadingCalendarLayeringTest {
    private val utc = ZoneId.of("UTC")
    private val chicago = ZoneId.of("America/Chicago")

    private fun instant(value: String) = assertNotNull(timestamp(value))

    private fun ref(book: Long, title: String = "Book $book") = StatsBookRef(key = "book-$book", title = title, bookId = book)

    private fun session(
        book: Long, start: String, end: String, seconds: Double? = null, counted: Double = 0.0, listening: Boolean = false,
    ): UnsyncedCalendarSession {
        val started = instant(start)
        val ended = instant(end)
        return UnsyncedCalendarSession(
            book = ref(book), listening = listening, startedAt = started, endedAt = ended, seconds = seconds ?: (ended - started),
            counted = counted, startPercentage = 0.25, endPercentage = 0.5,
        )
    }

    private fun finish(book: Long, day: String) = UnsyncedFinish(ref(book), day)

    private fun heatmap(days: List<StatsDay>, today: String = "2026-11-20") =
        StatsHeatmapResponse(today = today, from = CalendarLayering.window(null, today).first, to = today, firstDay = "2026-01-02", days = days)

    // The heatmap

    @Test
    fun aSessionAddsItsTimeToItsDay() {
        val copy = heatmap(listOf(StatsDay("2026-11-20", 600, 0)))
        val shown = CalendarLayering.heatmap(
            copy, null, "2026-11-20",
            listOf(
                session(1, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z"),
                session(2, "2026-11-19T08:00:00Z", "2026-11-19T08:10:00Z", seconds = 500.0, listening = true),
            ),
            emptyList(), utc,
        )
        assertEquals(listOf(StatsDay("2026-11-19", 0, 500), StatsDay("2026-11-20", 2400, 0)), shown.days)
        assertEquals("2026-01-02", shown.firstDay)
    }

    @Test
    fun aSessionPastMidnightSplitsBetweenBothDaysInTheServersZone() {
        // 11:40 PM to 12:20 AM in Chicago, 1,200 seconds listened: split in
        // proportion to the time on each side of local midnight.
        val late = session(1, "2026-11-11T05:40:00Z", "2026-11-11T06:20:00Z", seconds = 1200.0, listening = true)
        val parts = CalendarLayering.days(late, chicago)
        assertEquals(listOf("2026-11-10", "2026-11-11"), parts.map { it.day })
        assertEquals(600.0, parts[0].seconds, 0.001)
        assertEquals(600.0, parts[1].seconds, 0.001)

        val shown = CalendarLayering.heatmap(heatmap(emptyList()), null, "2026-11-20", listOf(late), emptyList(), chicago)
        assertEquals(listOf("2026-11-10", "2026-11-11"), shown.days.map { it.day })
        assertEquals(listOf(600L, 600L), shown.days.map { it.listeningSeconds })

        // In UTC the same Session is all on one day.
        assertEquals(listOf("2026-11-11"), CalendarLayering.days(late, utc).map { it.day })
    }

    @Test
    fun aStaleCopyMovesOnToTodaySoTodaysReadingShows() {
        val copy = heatmap(listOf(StatsDay("2025-11-20", 60, 0), StatsDay("2026-11-01", 60, 0)), today = "2026-11-19")
        val shown = CalendarLayering.heatmap(
            copy, null, "2026-11-21", listOf(session(1, "2026-11-21T10:00:00Z", "2026-11-21T10:10:00Z")), emptyList(), utc,
        )
        assertEquals("2026-11-21", shown.today)
        assertEquals("2025-11-22", shown.from)
        assertEquals("2026-11-21", shown.to)
        assertEquals(listOf("2026-11-01", "2026-11-21"), shown.days.map { it.day }, "a day now outside the 12 months drops off")
    }

    @Test
    fun theLast12MonthsBeginAsTheServersDo() {
        assertEquals("2025-11-14", CalendarLayering.window(null, "2026-11-13").first)
        // A year back from February 29 is March 1, as Go's AddDate gives.
        assertEquals("2027-03-01", CalendarLayering.window(null, "2028-02-28").first)
        assertEquals("2026-01-01", CalendarLayering.window(2026, "2026-11-13").first)
        assertEquals("2026-12-31", CalendarLayering.window(2026, "2026-11-13").second)
    }

    // What the copy counts

    private fun snapshot(id: String, sitting: String, end: String, accepted: Double?) = SessionSnapshot(
        eventId = id,
        payload = JournalSessionPayload(
            sessionId = sitting, fileId = 10, startedAt = "2026-11-20T10:00:00Z", endedAt = end, startPercentage = 0.0, endPercentage = 0.5,
        ),
        acceptedAt = accepted,
    )

    @Test
    fun aSessionTheCopyCountsIsDropped() {
        val uncounted = UnsyncedReading.uncounted(
            listOf(
                // Taken in before the copy was fetched: the copy counts it.
                snapshot("e1", "counted", "2026-11-20T10:30:00Z", 900.0),
                // Taken in after, and still to send: not counted.
                snapshot("e2", "after", "2026-11-20T10:30:00Z", 1100.0),
                snapshot("e3", "unsent", "2026-11-20T10:30:00Z", null),
            ),
            emptyMap(), 1000.0,
        )
        assertEquals(listOf("after", "unsent"), uncounted.map { it.key })
        assertEquals(listOf(0.0, 0.0), uncounted.map { it.counted })
    }

    @Test
    fun aLaterSnapshotOfACountedSittingAddsOnlyWhatsNewAtItsEnd() {
        val uncounted = UnsyncedReading.uncounted(
            listOf(snapshot("e1", "sit", "2026-11-20T10:30:00Z", 900.0), snapshot("e2", "sit", "2026-11-20T11:00:00Z", null)),
            emptyMap(), 1000.0,
        )
        val sitting = assertNotNull(uncounted.firstOrNull())
        assertEquals(1800.0, sitting.counted)
        assertEquals(3600.0, sitting.seconds)

        // The half the copy counts stays out; the rest goes where it was
        // read, from 10:30 on.
        val late = session(1, "2026-11-20T10:00:00Z", "2026-11-20T11:00:00Z", counted = 1800.0)
        assertEquals(instant("2026-11-20T10:30:00Z"), late.uncountedStart)
        val shown = CalendarLayering.heatmap(heatmap(listOf(StatsDay("2026-11-20", 1800, 0))), null, "2026-11-20", listOf(late), emptyList(), utc)
        assertEquals(3600L, shown.days.first().readingSeconds)

        val day = CalendarLayering.day(null, "2026-11-20", listOf(late), emptyList(), utc, "me", "Pixel")
        assertEquals("2026-11-20T10:30:00Z", day.response.sessions.first().startedAt)
        assertEquals(1800L, day.response.sessions.first().seconds)
        assertEquals(
            0.375, day.response.sessions.first().startPercentage,
            "from where the counted half ended, halfway from 25% to 50%, so the rows don't overlap",
        )
    }

    @Test
    fun aFullyCountedSittingAddsNothing() {
        val counted = session(1, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z", counted = 1800.0)
        assertTrue(CalendarLayering.days(counted, utc).isEmpty())
        assertNull(CalendarLayering.month(null, 2026, 11, listOf(counted), emptyList(), utc))
    }

    @Test
    fun keysAndDaysKeepLatinDigitsInAnyLocale() = inArabicDigits {
        assertEquals("calendar:2026-12", CalendarCacheKey.Month(2026, 12).raw)
        assertEquals(CalendarCacheKey.Month(2026, 12), CalendarCacheKey.of("calendar:2026-12"))
        assertEquals("2026-01-01" to "2026-12-31", CalendarLayering.window(2026, "2026-12-03"))
        assertEquals("2025-12-04" to "2026-12-03", CalendarLayering.window(null, "2026-12-03"))
        assertEquals("2023-03-01" to "2024-02-28", CalendarLayering.window(null, "2024-02-28"))
        val month = assertNotNull(
            CalendarLayering.month(null, 2026, 11, listOf(session(1, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z")), emptyList(), utc),
        )
        assertEquals(listOf("2026-11-20"), month.days.map { it.day })
    }

    // The month and the day

    @Test
    fun aSessionAddsItsBookToItsDaysOfTheMonth() {
        val copy = StatsCalendarResponse(
            year = 2026, month = 11, books = listOf(ref(2, "Another")),
            days = listOf(StatsCalendarDay("2026-11-10", listOf(StatsCalendarDayBook("book-2", 300)))),
        )
        val shown = assertNotNull(
            CalendarLayering.month(
                copy, 2026, 11,
                listOf(
                    session(1, "2026-11-11T05:40:00Z", "2026-11-11T06:20:00Z"),
                    // October's reading stays out of November.
                    session(3, "2026-10-01T10:00:00Z", "2026-10-01T10:10:00Z"),
                ),
                emptyList(), chicago,
            ),
        )
        assertEquals(listOf("book-2", "book-1"), shown.books.map { it.key }, "sorted by title as the server sorts them")
        assertEquals(listOf("2026-11-10", "2026-11-11"), shown.days.map { it.day })
        assertEquals(listOf(StatsCalendarDayBook("book-2", 300), StatsCalendarDayBook("book-1", 1200)), shown.days[0].books)
        assertEquals(listOf(StatsCalendarDayBook("book-1", 1200)), shown.days[1].books)
    }

    @Test
    fun aFinishShowsOnItsDayInTheMonthAndTheDay() {
        val month = assertNotNull(
            CalendarLayering.month(
                StatsCalendarResponse(year = 2026, month = 11), 2026, 11,
                listOf(session(1, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z")),
                listOf(finish(1, "2026-11-20"), finish(4, "2026-11-21"), finish(5, "2026-12-01")), utc,
            ),
        )
        assertEquals(
            listOf(
                StatsCalendarDay("2026-11-20", listOf(StatsCalendarDayBook("book-1", 1800, finished = true))),
                StatsCalendarDay("2026-11-21", listOf(StatsCalendarDayBook("book-4", 0, finished = true))),
            ),
            month.days,
        )
        assertEquals(setOf("book-1", "book-4"), month.books.map { it.key }.toSet())
        // A finish with no reading that day is a marker on its own.
        val week = CalendarLayout.monthWeeks(2026, 11)[2]
        val layout = CalendarLayout.layoutWeek(week, month.days.associateBy { it.day })
        assertEquals(true, layout.items.firstOrNull { it.key == "book-4" }?.markerOnly)
        assertEquals(listOf(5), layout.items.firstOrNull { it.key == "book-1" }?.finishes)

        val copy = StatsDayResponse(day = "2026-11-21", timeZone = "UTC", finished = listOf(ref(9, "Synced")))
        val day = CalendarLayering.day(copy, "2026-11-21", emptyList(), listOf(finish(4, "2026-11-21"), finish(9, "2026-11-21")), utc, "me", null)
        assertEquals(listOf("book-9", "book-4"), day.response.finished.map { it.key }, "a finish the copy lists isn't listed twice")
        assertEquals(setOf("book-4"), day.pendingFinished)
    }

    @Test
    fun theDayListsASessionAsThisDevicesNotSyncedYet() {
        val copy = StatsDayResponse(
            day = "2026-11-20", timeZone = "America/Chicago",
            sessions = listOf(
                StatsDaySession(
                    id = 7, book = ref(2, "Another"), startedAt = "2026-11-20T20:00:00Z", endedAt = "2026-11-20T20:30:00Z", seconds = 1800,
                    kind = ReadingKind.Reading, source = ReadingSource.WebReader, measured = true,
                ),
            ),
        )
        val detail = CalendarLayering.day(
            copy, "2026-11-20",
            listOf(
                session(1, "2026-11-20T14:00:00Z", "2026-11-20T14:30:00Z", seconds = 1500.0, listening = true),
                // The next day in Chicago.
                session(1, "2026-11-21T07:00:00Z", "2026-11-21T07:30:00Z"),
            ),
            emptyList(), utc, "me", "Robin's Pixel",
        )
        assertEquals(listOf(-1L, 7L), detail.response.sessions.map { it.id }, "in the order they started")
        assertEquals(setOf(-1L), detail.pendingSessions)
        val added = detail.response.sessions[0]
        assertEquals("book-1", added.book.key)
        assertEquals("2026-11-20T14:00:00Z", added.startedAt)
        assertEquals("2026-11-20T14:30:00Z", added.endedAt)
        assertEquals(1500L, added.seconds)
        assertEquals(0.25, added.startPercentage)
        assertEquals(0.5, added.endPercentage)
        assertEquals(ReadingKind.Listening, added.kind)
        assertEquals(ReadingSource.ShishoApp, added.source)
        assertEquals("me", added.deviceId)
        assertEquals("Robin's Pixel", added.deviceName)
        assertTrue(added.measured)
    }

    @Test
    fun aBooksColorStaysAsItWillBeOnceTheServerCountsIt() {
        // book-0 and book-11 share a color; book-1 has its own.
        val copy = StatsCalendarResponse(
            year = 2026, month = 11, books = listOf(ref(0, "A"), ref(1, "B")),
            days = listOf(StatsCalendarDay("2026-11-02", listOf(StatsCalendarDayBook("book-0", 60), StatsCalendarDayBook("book-1", 60)))),
        )
        val before = CalendarLayout.assignBookColors(copy.books.map { it.key })
        val shown = assertNotNull(
            CalendarLayering.month(copy, 2026, 11, listOf(session(11, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z")), emptyList(), utc),
        )
        val colors = CalendarLayout.assignBookColors(shown.books.map { it.key })
        assertEquals(mapOf("book-0" to "#c2570c", "book-1" to "#23822b", "book-11" to "#c22b2b"), colors)
        assertEquals(before["book-0"], colors["book-0"])
        assertEquals(before["book-1"], colors["book-1"])
        // Once synced, the server names the Book by the same key, so its
        // color doesn't change.
        assertEquals(colors, CalendarLayout.assignBookColors(listOf("book-11", "book-1", "book-0")))
    }

    // Never fetched

    @Test
    fun aPartNeverFetchedShowsThisDevicesReadingAlone() {
        val reading = listOf(session(1, "2026-11-20T10:00:00Z", "2026-11-20T10:30:00Z"))
        val shown = CalendarLayering.heatmap(null, null, "2026-11-20", reading, emptyList(), utc)
        assertEquals("2025-11-21", shown.from)
        assertEquals("2026-11-20", shown.to)
        assertEquals("2026-11-20", shown.firstDay)
        assertEquals(listOf(StatsDay("2026-11-20", 1800, 0)), shown.days)
        val year = CalendarLayering.heatmap(null, 2025, "2026-11-20", reading, emptyList(), utc)
        assertEquals("2025-01-01", year.from)
        assertTrue(year.days.isEmpty(), "the year shows, empty, so the calendar can reach the reading")

        val month = assertNotNull(CalendarLayering.month(null, 2026, 11, reading, emptyList(), utc))
        assertEquals(listOf("Book 1"), month.books.map { it.title })
        val day = CalendarLayering.day(null, "2026-11-20", reading, emptyList(), utc, "me", "Pixel")
        assertEquals("UTC", day.response.timeZone)
        assertEquals(setOf(-1L), day.pendingSessions)

        // With nothing unsynced, a heatmap or a day never fetched shows
        // empty, so the Calendar opens on a phone that never reached it; a
        // month never fetched has nothing to show.
        val empty = CalendarLayering.heatmap(null, null, "2026-11-20", emptyList(), emptyList(), utc)
        assertEquals("2025-11-21", empty.from)
        assertEquals("2026-11-20", empty.to)
        assertNull(empty.firstDay)
        assertTrue(empty.days.isEmpty())
        assertNull(CalendarLayering.month(null, 2026, 10, reading, emptyList(), utc))
        val emptyDay = CalendarLayering.day(null, "2026-11-19", reading, emptyList(), utc, "me", null)
        assertEquals("2026-11-19", emptyDay.response.day)
        assertEquals("UTC", emptyDay.response.timeZone)
        assertTrue(emptyDay.response.sessions.isEmpty())
        assertTrue(emptyDay.response.finished.isEmpty())
        assertTrue(emptyDay.pendingSessions.isEmpty())
        assertTrue(emptyDay.pendingFinished.isEmpty())
    }
}

/**
 * The calendar read from the account's database: each part's copy with the
 * journal's sessions and finishes laid over it, by the copy's fetched_at.
 */
class ReadingCalendarStoreTest {
    private val start = 1_800_000_000.0 // 2027-01-15T08:00:00Z

    private suspend fun store(): CatalogStore = CatalogFixture.store().apply {
        startOverIfNeeded()
        val books = (1..2).map { id ->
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
        val stats = ShishoJson.decodeFromString(
            StatsResponse.serializer(),
            """
            {"year":null,"years":[],"time_zone":"UTC","totals":{"finished":0,"rereads":0,"did_not_finish":0,"reading_seconds":0,
              "listening_seconds":0,"words_read":0,"average_rating":null},"pace":{},"periods":[],"genres":[],"tags":[],"authors":[],
              "kinds":[],"ratings":[],"places":[{"source":"shisho_app","device_id":"me","device_name":"Kitchen Tablet",
              "reading_seconds":0,"listening_seconds":0}]}
            """,
        )
        saveStats(stats, null, start)
    }

    private suspend fun CatalogStore.answerAccepted() {
        val rows = pendingJournal("", 500)
        applyJournalResults(rows.map { JournalResult(id = it.eventId, result = JournalResultKind.Accepted) }, rows, "")
    }

    private suspend fun CatalogStore.listen(sitting: String, seconds: Long, from: Double) =
        saveSitting(null, FinishedSession(sitting, 10, from, from + seconds, 0.0, 0.5, seconds))

    private suspend fun CatalogStore.heatmap(now: Double) = read { calendarHeatmap(it, null, now) }

    @Test
    fun aCalendarNeverFetchedWithNothingUnsyncedIsAnEmptyOneOfThisDevicesOwn() = runTest {
        val shown = store().heatmap(start)
        assertTrue(shown.deviceOnly)
        assertTrue(shown.empty)
        assertEquals("2027-01-15", shown.value.today)
        assertTrue(shown.value.days.isEmpty())
    }

    @Test
    fun aDayNeverFetchedWithNothingUnsyncedIsAnEmptyOneOfThisDevicesOwn() = runTest {
        val day = store().read { calendarDay(it, "2027-01-15", "me", "Pixel") }
        assertTrue(day.deviceOnly)
        assertTrue(day.empty)
        assertEquals("2027-01-15", day.value.response.day)
        assertTrue(day.value.response.sessions.isEmpty())
        assertTrue(day.value.response.finished.isEmpty())
    }

    /**
     * Reading Stats open on this year in the server's zone, where this
     * device's reading counts: 9:30 PM on New Year's Eve in Chicago is
     * already 2027 in UTC.
     */
    @Test
    fun thisYearIsTheServersYear() = runTest {
        val store = store()
        val eve = Instant.parse("2027-01-01T03:30:00Z")
        assertEquals(2027, store.read { thisYear(it, eve) }, "the copy names UTC")
        val chicagoStats = assertNotNull(store.read { stats(it, null, "me") }).stats.copy(timeZone = "America/Chicago")
        store.saveStats(chicagoStats, null, nowSeconds())
        assertEquals(2026, store.read { thisYear(it, eve) })
    }

    @Test
    fun theCalendarCountsASessionOnceTheCopyHasIt() = runTest {
        val store = store()
        val copy = StatsHeatmapResponse(today = "2027-01-15", from = "2026-01-16", to = "2027-01-15", days = listOf(StatsDay("2027-01-15", 0, 600)))
        store.saveCalendar(copy, CalendarCacheKey.Heatmap(null), start)
        store.listen("sit-1", 300, start)
        var shown = store.heatmap(start)
        assertFalse(shown.deviceOnly)
        assertEquals(900L, shown.value.days.first().listeningSeconds)

        // Taken in, then fetched again: the new copy counts it.
        store.answerAccepted()
        val counted = copy.copy(days = listOf(StatsDay("2027-01-15", 0, 900)))
        // A second on, as a fetch after the journal's answer always is.
        store.saveCalendar(counted, CalendarCacheKey.Heatmap(null), nowSeconds() + 1)
        shown = store.heatmap(start)
        assertEquals(900L, shown.value.days.first().listeningSeconds, "not counted twice once the copy has it")
    }

    @Test
    fun anOldCalendarCopyIsFetchedAgainBeforeReadingStatsStopLayingASessionOverIt() = runTest {
        val store = store()
        // The month was fetched before the session synced.
        val month = StatsCalendarResponse(year = 2027, month = 1)
        store.saveCalendar(month, CalendarCacheKey.Month(2027, 1), nowSeconds() - 60)
        store.listen("sit-2", 600, start)
        // The sync notes, as it sends it, that the calendar can change.
        store.markCalendarStale(store.pendingJournal("", 500))
        store.answerAccepted()
        suspend fun shownSeconds() = assertNotNull(store.read { calendarMonth(it, 2027, 1) }).value.days.firstOrNull()?.books?.firstOrNull()?.seconds
        assertEquals(600L, shownSeconds(), "laid over the old copy until it's fetched again")

        val stats = assertNotNull(store.read { stats(it, null, "me") }).stats
        store.saveStats(stats, null, nowSeconds())
        assertEquals(listOf<CalendarCacheKey>(CalendarCacheKey.Month(2027, 1)), store.calendarCopiesToRefresh())
        // A sync that couldn't fetch it leaves the session laid over it.
        store.statsCaughtUp()
        assertEquals(600L, shownSeconds(), "still laid over the copy that doesn't count it")
        // Fetched again, the month counts the session itself.
        val fetched = month.copy(
            books = listOf(StatsBookRef(key = "book-1", title = "Book 1", bookId = 1)),
            days = listOf(StatsCalendarDay("2027-01-15", listOf(StatsCalendarDayBook("book-1", 600)))),
        )
        store.saveCalendar(fetched, CalendarCacheKey.Month(2027, 1), nowSeconds())
        store.calendarRefreshed(nowSeconds() + 1)
        store.statsCaughtUp()

        val unstated = store.read { db -> db.first("SELECT COUNT(*) FROM unstated_sessions") { it.int(0) } }
        assertEquals(0, unstated, "the calendar holds nothing back")
        assertEquals(600L, shownSeconds(), "counted once")
    }

    @Test
    fun aDayNeverFetchedShowsThisDevicesReadingAndFinishes() = runTest {
        val store = store()
        store.listen("sit-3", 600, start)
        store.record(ReadingChange.Finish(2), at = start)
        val endDay = assertNotNull(store.read { db -> db.first("SELECT end_day FROM read_throughs WHERE book_id = 2") { it.string(0) } })

        val shown = store.heatmap(start)
        assertTrue(shown.deviceOnly)
        assertEquals(listOf(StatsDay("2027-01-15", 0, 600)), shown.value.days)

        val day = store.read { calendarDay(it, "2027-01-15", "me", "Pixel") }
        assertTrue(day.deviceOnly)
        assertFalse(day.empty)
        assertEquals(listOf("Book 1"), day.value.response.sessions.map { it.book.title })
        assertEquals("Kitchen Tablet", day.value.response.sessions.first().deviceName, "the server's name for this Device")
        assertEquals(ReadingKind.Listening, day.value.response.sessions.first().kind)

        val finishDay = store.read { calendarDay(it, endDay, "me", "Pixel") }
        assertEquals(setOf("book-2"), finishDay.value.pendingFinished)
    }
}
