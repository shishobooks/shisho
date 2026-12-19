package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.models.ReadingKind
import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsBookRef
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDay
import com.shishobooks.shisho.api.shishoapp.StatsCalendarDayBook
import com.shishobooks.shisho.api.shishoapp.StatsDaySession
import java.time.ZoneId
import kotlin.math.pow
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The calendar's layout helpers, ported from the web's
 * `app/utils/readingCalendar.ts`: the cases mirror its tests
 * (`readingCalendar.test.ts`), so a Book takes the same color and lane in the
 * app as on the web.
 */
class ReadingCalendarLayoutTest {
    private fun days(vararg entries: Pair<String, List<Triple<String, Long, Boolean>>>): Map<String, StatsCalendarDay> =
        entries.associate { (day, books) -> day to StatsCalendarDay(day, books.map { StatsCalendarDayBook(it.first, it.second, it.third) }) }

    private fun read(key: String, seconds: Long, finished: Boolean = false) = Triple(key, seconds, finished)

    // Book colors

    @Test
    fun aBookTakesTheWebsColor() {
        // The web's bookColor for each key, run through its own code.
        assertEquals("#23822b", CalendarLayout.bookColor("book-1"))
        assertEquals("#c22b2b", CalendarLayout.bookColor("book-2"))
        assertEquals("#7445b0", CalendarLayout.bookColor("book-12"))
        assertEquals("#facc15", CalendarLayout.bookColor("book-42"))
        assertEquals("#11808f", CalendarLayout.bookColor("read-through-7"))
        assertEquals("#38bdf8", CalendarLayout.bookColor("session-3"))
        // Hashed by UTF-16 code units, as charCodeAt reads them.
        assertEquals("#b8337f", CalendarLayout.bookColor("é-book"))
        assertEquals("#b8337f", CalendarLayout.bookColor("📚"))
    }

    @Test
    fun bookColorsSpreadOverThePalette() {
        assertEquals(CalendarLayout.bookColor("book-12"), CalendarLayout.bookColor("book-12"))
        val colors = (0 until 40).map { CalendarLayout.bookColor("book-$it") }.toSet()
        assertTrue(colors.size > CalendarLayout.bookColors.size / 2)
    }

    @Test
    fun everyBookColorCarriesTextThatMeets4_5To1() {
        fun luminance(hex: String): Double {
            val value = hex.drop(1).toIntOrNull(16) ?: 0
            val channels = listOf((value shr 16) and 0xFF, (value shr 8) and 0xFF, value and 0xFF).map { channel ->
                val c = channel / 255.0
                if (c <= 0.03928) c / 12.92 else ((c + 0.055) / 1.055).pow(2.4)
            }
            return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
        }
        for (color in CalendarLayout.bookColors) {
            val text = CalendarLayout.textOn(color)
            val pair = listOf(luminance(color), luminance(if (text == "white") "#ffffff" else text)).sortedDescending()
            assertTrue((pair[0] + 0.05) / (pair[1] + 0.05) >= 4.5, color)
        }
    }

    @Test
    fun booksShownTogetherTakeDifferentColorsAsOnTheWeb() {
        val keys = (0 until 12).map { "book-$it" }
        val colors = CalendarLayout.assignBookColors(keys)
        assertEquals(keys.size, keys.mapNotNull { colors[it] }.toSet().size)
        assertEquals(
            mapOf(
                "book-0" to "#c2570c", "book-1" to "#23822b", "book-2" to "#c22b2b", "book-3" to "#7445b0",
                "book-4" to "#facc15", "book-5" to "#b8337f", "book-6" to "#566570", "book-7" to "#84cc16",
                "book-8" to "#11808f", "book-9" to "#3445a6", "book-10" to "#38bdf8", "book-11" to "#1f6fb2",
            ),
            colors,
        )
    }

    @Test
    fun aBookKeepsItsColorUnlessAnotherHereHasIt() {
        // book-0 and book-11 share a color; book-1 doesn't.
        assertEquals(CalendarLayout.bookColor("book-0"), CalendarLayout.bookColor("book-11"))
        assertEquals(CalendarLayout.bookColor("book-0"), CalendarLayout.assignBookColors(listOf("book-0", "book-1"))["book-0"])
        assertEquals(CalendarLayout.bookColor("book-11"), CalendarLayout.assignBookColors(listOf("book-11", "book-1"))["book-11"])
        assertEquals(
            mapOf("book-0" to "#c2570c", "book-1" to "#23822b", "book-11" to "#c22b2b"),
            CalendarLayout.assignBookColors(listOf("book-11", "book-1", "book-0")),
        )
    }

    @Test
    fun colorsDontDependOnTheOrderOfBooks() {
        val keys = (0 until 12).map { "book-${it * 7}" }
        assertEquals(CalendarLayout.assignBookColors(keys), CalendarLayout.assignBookColors(keys.reversed()))
        // JavaScript's sort puts "book-10" before "book-100" before "book-9".
        assertEquals(
            mapOf("book-10" to "#23822b", "book-100" to "#b8337f", "book-9" to "#3445a6"),
            CalendarLayout.assignBookColors(listOf("book-9", "book-100", "book-10")),
        )
    }

    // Days and weeks

    @Test
    fun shiftDayStepsAcrossMonthAndYearEnds() {
        assertEquals("2026-03-01", CalendarLayout.shiftDay("2026-02-28", 1))
        assertEquals("2025-12-31", CalendarLayout.shiftDay("2026-01-01", -1))
    }

    @Test
    fun aMonthIsSundayFirstWeeksWithBlanksOutsideIt() {
        // April 2026 starts on a Wednesday and ends on a Thursday.
        val weeks = CalendarLayout.monthWeeks(2026, 4)
        assertEquals(5, weeks.size)
        assertEquals(listOf(null, null, null, "2026-04-01", "2026-04-02", "2026-04-03", "2026-04-04"), weeks[0])
        assertEquals(listOf("2026-04-26", "2026-04-27", "2026-04-28", "2026-04-29", "2026-04-30", null, null), weeks[4])
    }

    @Test
    fun theHeatmapCoversItsDaysInSundayFirstColumns() {
        // 2025-11-14 is a Friday and 2026-11-13 a Friday.
        val weeks = CalendarLayout.heatmapWeeks("2025-11-14", "2026-11-13")
        assertEquals(listOf(null, null, null, null, null, "2025-11-14", "2025-11-15"), weeks.first())
        assertEquals(365, weeks.flatten().filterNotNull().size)
        assertEquals(listOf("2026-11-08", "2026-11-09", "2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13", null), weeks.last())
    }

    // A week's bars

    private val week = CalendarLayout.monthWeeks(2026, 4)[1] // April 5 to 11

    @Test
    fun consecutiveDaysOfABookJoinIntoOneBar() {
        val layout = CalendarLayout.layoutWeek(
            week,
            days(
                "2026-04-06" to listOf(read("book-1", 600)),
                "2026-04-07" to listOf(read("book-1", 900)),
                "2026-04-08" to listOf(read("book-1", 300)),
                "2026-04-10" to listOf(read("book-1", 300)),
            ),
        )
        assertEquals(listOf(listOf(1, 3, 0), listOf(5, 5, 0)), layout.items.map { listOf(it.start, it.end, it.lane) })
        assertEquals(listOf("book-1", "book-1"), layout.items.map { it.key })
    }

    @Test
    fun aBarStaysOpenWhereItsRunCarriesIntoAnotherWeek() {
        val layout = CalendarLayout.layoutWeek(
            week,
            days(
                "2026-04-04" to listOf(read("book-1", 600)),
                "2026-04-05" to listOf(read("book-1", 600)),
                "2026-04-11" to listOf(read("book-1", 600)),
                "2026-04-12" to listOf(read("book-1", 600)),
            ),
        )
        assertEquals(0, layout.items[0].start)
        assertTrue(layout.items[0].continuesBefore)
        assertFalse(layout.items[0].continuesAfter)
        assertEquals(6, layout.items[1].start)
        assertTrue(layout.items[1].continuesAfter)
        assertFalse(layout.items[1].continuesBefore)
    }

    @Test
    fun overlappingBooksStackAndFinishesAreMarked() {
        val layout = CalendarLayout.layoutWeek(
            week,
            days(
                "2026-04-06" to listOf(read("book-1", 600), read("book-2", 600)),
                "2026-04-07" to listOf(read("book-1", 600, true), read("book-2", 600)),
                "2026-04-08" to listOf(read("book-3", 0, true)),
            ),
        )
        assertEquals(listOf("book-1", "book-2", "book-3"), layout.items.map { it.key })
        assertEquals(listOf(0, 1, 0), layout.items.map { it.lane })
        assertEquals(listOf(listOf(2), emptyList(), listOf(3)), layout.items.map { it.finishes })
        // A finish with no reading is a marker on its own.
        assertEquals(listOf(false, false, true), layout.items.map { it.markerOnly })
    }

    @Test
    fun whatDoesntFitInTheLanesIsCountedUnderEachDay() {
        val layout = CalendarLayout.layoutWeek(
            week, days("2026-04-06" to listOf("book-1", "book-2", "book-3", "book-4", "book-5").map { read(it, 60) }), maxLanes = 3,
        )
        assertEquals(3, layout.items.size)
        assertEquals(listOf(0, 2, 0, 0, 0, 0, 0), layout.hidden)
    }

    @Test
    fun aFinishIsNeverHiddenInTheOverflow() {
        val layout = CalendarLayout.layoutWeek(
            week,
            days(
                "2026-04-07" to listOf(read("book-9", 0, true)),
                "2026-04-06" to listOf("book-1", "book-2", "book-3", "book-4").map { read(it, 60) } + read("book-5", 60, true),
            ),
            maxLanes = 3,
        )
        assertTrue(layout.items.any { it.key == "book-5" })
        assertTrue(layout.items.any { it.key == "book-9" })
        assertEquals(2, layout.hidden[1])
    }

    // The heatmap

    @Test
    fun theDaysReadMostAreShadedDarkest() {
        val level = CalendarLayout.heatLevels(listOf(0, 60, 600, 1200, 3600, 7200))
        assertEquals(0, level(0))
        assertEquals(1, level(60))
        assertEquals(4, level(7200))
        assertTrue(level(3600) > level(600))
    }

    @Test
    fun everyDayIsAtTheTopLevelWhenTheyreAllTheSame() {
        assertEquals(4, CalendarLayout.heatLevels(listOf(600, 600))(600))
    }

    @Test
    fun aPointOnTheGridFindsItsDay() {
        val weeks = CalendarLayout.heatmapWeeks("2025-11-14", "2026-11-13")
        // Squares 19 points apart: column 0, row 5 is the first day.
        assertEquals("2025-11-14", CalendarLayout.heatmapDay(5f, 5f * 19 + 3, weeks, 19f))
        assertEquals("2025-11-16", CalendarLayout.heatmapDay(19f + 1, 1f, weeks, 19f))
        // A blank square, past the grid, or off its edges finds none.
        assertNull(CalendarLayout.heatmapDay(5f, 5f, weeks, 19f))
        assertNull(CalendarLayout.heatmapDay(weeks.size * 19f + 1, 5f, weeks, 19f))
        assertNull(CalendarLayout.heatmapDay(5f, 7f * 19 + 1, weeks, 19f))
        assertNull(CalendarLayout.heatmapDay(-1f, 5f, weeks, 19f))
        assertNull(CalendarLayout.heatmapDay(5f, 5f, weeks, 0f))
    }

    private val bounds = CalendarLayout.Box(0f, 0f, 300f, 200f)

    @Test
    fun aTooltipSitsAboveItsSquareWhenThereIsRoom() {
        val origin = CalendarLayout.tooltipOrigin(100f, 40f, CalendarLayout.Box(100f, 100f, 16f, 16f), bounds, 6f)
        assertEquals(58f to 54f, origin, "centered above, a gap clear of the square")
        // Near an edge it's held inside.
        val left = CalendarLayout.tooltipOrigin(100f, 40f, CalendarLayout.Box(2f, 100f, 16f, 16f), bounds, 6f)
        assertEquals(0f, left.first)
    }

    @Test
    fun aTooltipGoesBesideItsSquareOnTheRoomierSideWithoutRoomAbove() {
        assertEquals(62f to 10f, CalendarLayout.tooltipOrigin(100f, 40f, CalendarLayout.Box(40f, 10f, 16f, 16f), bounds, 6f))
        assertEquals(144f to 10f, CalendarLayout.tooltipOrigin(100f, 40f, CalendarLayout.Box(250f, 10f, 16f, 16f), bounds, 6f))
        // Held inside the bottom edge.
        val low = CalendarLayout.tooltipOrigin(100f, 300f, CalendarLayout.Box(40f, 10f, 16f, 16f), bounds, 6f)
        assertEquals(0f, low.second)
    }

    // A day's timeline

    private fun session(id: Long, key: String, start: String, end: String, seconds: Long) = StatsDaySession(
        id = id, book = StatsBookRef(key = key, title = key), startedAt = start, endedAt = end, seconds = seconds,
        kind = ReadingKind.Reading, source = ReadingSource.WebReader, measured = true,
    )

    private val chicago = ZoneId.of("America/Chicago")

    @Test
    fun eachBookGetsALaneInTheOrderFirstRead() {
        // Chicago is UTC-6 in November.
        val lanes = CalendarLayout.dayLanes(
            listOf(
                session(1, "book-1", "2026-11-08T13:15:00Z", "2026-11-08T13:40:00Z", 1500),
                session(2, "book-2", "2026-11-08T14:15:00Z", "2026-11-08T15:12:00Z", 3420),
                session(3, "book-1", "2026-11-08T21:30:00Z", "2026-11-08T22:20:00Z", 3000),
            ),
            "2026-11-08", chicago,
        )
        assertEquals(listOf("book-1", "book-2"), lanes.map { it.book.key })
        assertEquals(listOf(4500L, 3420L), lanes.map { it.seconds })
        assertEquals(listOf(1L, 3L), lanes[0].sessions.map { it.session.id })
        assertEquals(listOf(7.0 * 60 + 15, 15.0 * 60 + 30), lanes[0].sessions.map { it.from })
        assertEquals(listOf(7.0 * 60 + 40, 16.0 * 60 + 20), lanes[0].sessions.map { it.to })
        assertEquals(listOf(8.0 * 60 + 15), lanes[1].sessions.map { it.from })
        assertEquals(listOf(9.0 * 60 + 12), lanes[1].sessions.map { it.to })
    }

    @Test
    fun aSessionAcrossADaylightSavingChangeIsPlacedByTheTimeItTook() {
        // November 1, 2026 is 25 hours long in Chicago.
        val lanes = CalendarLayout.dayLanes(listOf(session(1, "book-1", "2026-11-01T06:50:00Z", "2026-11-01T07:10:00Z", 1200)), "2026-11-01", chicago)
        val placed = assertNotNull(lanes.firstOrNull()?.sessions?.firstOrNull())
        val scale = 1440.0 / (25 * 60)
        assertEquals(110 * scale, placed.from, 0.001)
        assertEquals(130 * scale, placed.to, 0.001)
    }

    @Test
    fun aSessionPastMidnightIsCutAtTheEdgeOfTheDay() {
        val night = session(1, "book-1", "2026-11-11T05:40:00Z", "2026-11-11T06:20:00Z", 1200)
        val before = assertNotNull(CalendarLayout.dayLanes(listOf(night), "2026-11-10", chicago).firstOrNull()?.sessions?.firstOrNull())
        assertEquals(23.0 * 60 + 40, before.from, 0.001)
        assertEquals(24.0 * 60, before.to, 0.001)
        val after = assertNotNull(CalendarLayout.dayLanes(listOf(night), "2026-11-11", chicago).firstOrNull()?.sessions?.firstOrNull())
        assertEquals(0.0, after.from, 0.001)
        assertEquals(20.0, after.to, 0.001)
    }

    // Sessions that know only their day

    /**
     * A Session imported from Audible, which knows only its day (ADR 0039):
     * the server still sends placeholder times on the day.
     */
    private fun dayOnly(id: Long, key: String, start: String, end: String, seconds: Long) = StatsDaySession(
        id = id, book = StatsBookRef(key = key, title = key), startedAt = start, endedAt = end, dayOnly = true, seconds = seconds,
        startPercentage = 0.07, endPercentage = 0.12, kind = ReadingKind.Listening, source = ReadingSource.Audible, measured = true,
    )

    @Test
    fun aDayOfOnlySessionsThatKnowTheirDayListsThemWithNoStrip() {
        val sessions = listOf(
            dayOnly(1, "book-1", "2026-11-08T18:00:00Z", "2026-11-08T18:21:00Z", 1260),
            dayOnly(2, "book-1", "2026-11-08T18:21:00Z", "2026-11-08T18:30:00Z", 540),
            dayOnly(3, "book-2", "2026-11-08T18:30:00Z", "2026-11-08T19:30:00Z", 3600),
        )
        val lanes = CalendarLayout.dayLanes(sessions, "2026-11-08", chicago)
        assertEquals(listOf("book-1", "book-2"), lanes.map { it.book.key })
        assertEquals(listOf(1800L, 3600L), lanes.map { it.seconds })
        assertEquals(listOf(1L, 2L, 3L), lanes.flatMap { it.sessions }.map { it.session.id })
        assertEquals(emptyList(), CalendarLayout.timedLanes(lanes))
    }

    @Test
    fun theStripHoldsOnlySessionsWithATimeOfDay() {
        val lanes = CalendarLayout.dayLanes(
            listOf(
                dayOnly(1, "book-1", "2026-11-08T18:00:00Z", "2026-11-08T18:21:00Z", 1260),
                session(2, "book-1", "2026-11-08T13:15:00Z", "2026-11-08T13:40:00Z", 1500),
                dayOnly(3, "book-2", "2026-11-08T18:21:00Z", "2026-11-08T18:30:00Z", 540),
            ),
            "2026-11-08", chicago,
        )
        // The day's list and its total keep every Session.
        assertEquals(listOf(2760L, 540L), lanes.map { it.seconds })
        assertEquals(listOf(2L, 1L, 3L), lanes.flatMap { it.sessions }.map { it.session.id })
        val timed = CalendarLayout.timedLanes(lanes)
        assertEquals(listOf("book-1"), timed.map { it.book.key })
        assertEquals(listOf(2L), timed.flatMap { it.sessions }.map { it.session.id })
    }

    @Test
    fun aSessionThatKnowsOnlyItsDayShowsNoTime() {
        val rest = listOf("21m", "7% to 12%", "Audible")
        val imported = dayOnly(1, "book-1", "2026-11-08T18:00:00Z", "2026-11-08T18:21:00Z", 1260)
        assertEquals("21m · 7% to 12% · Audible", CalendarLayout.sessionLine(imported, "12:00 PM to 12:21 PM", rest))
        val timed = session(2, "book-1", "2026-11-08T13:15:00Z", "2026-11-08T13:40:00Z", 1500)
        assertEquals("7:15 AM to 7:40 AM · 21m · 7% to 12% · Audible", CalendarLayout.sessionLine(timed, "7:15 AM to 7:40 AM", rest))
    }

    @Test
    fun aDayFromAServerWithoutTheFieldShowsItsSessionsAsBefore() {
        val body = """
            {"day":"2026-11-08","time_zone":"America/Chicago","finished":[],"sessions":[
              {"id":1,"book":{"key":"book-1","title":"Dune"},"started_at":"2026-11-08T13:15:00Z",
               "ended_at":"2026-11-08T13:40:00Z","seconds":1500,"start_percentage":0.1,"end_percentage":0.2,
               "kind":"listening","source":"web_reader","measured":true}]}
        """.trimIndent()
        val response = ApiClient.statsDayResponse(body.toByteArray())
        assertEquals(listOf(false), response.sessions.map { it.dayOnly })
        val lanes = CalendarLayout.dayLanes(response.sessions, "2026-11-08", chicago)
        assertEquals(lanes, CalendarLayout.timedLanes(lanes))
        assertEquals("7:15 AM to 7:40 AM · 25m", CalendarLayout.sessionLine(response.sessions[0], "7:15 AM to 7:40 AM", listOf("25m")))
    }
}
