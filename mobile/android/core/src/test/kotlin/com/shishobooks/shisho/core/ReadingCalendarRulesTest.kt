package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.StatsDay
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** What Reading Stats' Calendar offers and opens, as the iOS app's ReadingCalendarView decides it. */
class ReadingCalendarRulesTest {
    // The heatmap's years

    @Test
    fun yearsRunFromThisOneBackToTheFirstWithReading() {
        assertEquals(listOf(2026, 2025, 2024), CalendarRules.years("2026-12-03", listOf("2024-03-01", null), picked = null))
    }

    @Test
    fun theEarliestFirstDayKnownCounts() {
        // A heatmap shown from this device alone has no first day; one the
        // server sent before still offers the years before it.
        assertEquals(listOf(2026, 2025, 2024, 2023), CalendarRules.years("2026-12-03", listOf("2025-06-01", "2023-01-09"), picked = null))
    }

    @Test
    fun withNoReadingOnlyThisYearIsOffered() {
        assertEquals(listOf(2026), CalendarRules.years("2026-12-03", listOf(null, null), picked = null))
    }

    @Test
    fun aPickedYearOutsideTheRangeStaysOffered() {
        assertEquals(listOf(2026, 2025, 2019), CalendarRules.years("2026-12-03", listOf("2025-02-01"), picked = 2019))
        assertEquals(listOf(2026, 2025), CalendarRules.years("2026-12-03", listOf("2025-02-01"), picked = 2025))
    }

    // The months

    @Test
    fun monthsGoBackToTheFirstWithReadingAndAsFarAsTheHeatmap() {
        assertEquals(
            CalendarRules.Months(YearMonth(2024, 3), YearMonth(2026, 12)),
            CalendarRules.months(today = "2026-12-03", from = "2025-12-04", firstDay = "2024-03-15"),
        )
        // A heatmap reaching back past the first reading.
        assertEquals(
            CalendarRules.Months(YearMonth(2025, 12), YearMonth(2026, 12)),
            CalendarRules.months(today = "2026-12-03", from = "2025-12-04", firstDay = "2026-05-01"),
        )
        // A past year's heatmap.
        assertEquals(
            CalendarRules.Months(YearMonth(2024, 1), YearMonth(2026, 12)),
            CalendarRules.months(today = "2026-12-03", from = "2024-01-01", firstDay = null),
        )
    }

    @Test
    fun theMonthShownStaysInRange() {
        val months = CalendarRules.Months(YearMonth(2025, 3), YearMonth(2026, 12))
        assertEquals(YearMonth(2025, 3), months.clamp(YearMonth(2024, 7)))
        assertEquals(YearMonth(2026, 12), months.clamp(YearMonth(2027, 1)))
        assertEquals(YearMonth(2026, 2), months.clamp(YearMonth(2026, 2)))
    }

    @Test
    fun movingToTheLastMonthFollowsThisOne() {
        val last = YearMonth(2026, 12)
        assertEquals(YearMonth(2026, 10), CalendarRules.move(YearMonth(2026, 11), by = -1, last = last))
        assertEquals(YearMonth(2026, 1), CalendarRules.move(YearMonth(2025, 12), by = 1, last = last))
        assertNull(CalendarRules.move(YearMonth(2026, 11), by = 1, last = last))
    }

    // Picking a day

    @Test
    fun aDayOpensItsMonth() {
        assertEquals(
            CalendarRules.Pick(month = YearMonth(2026, 9), heatmapYear = null),
            CalendarRules.pick("2026-09-14", today = "2026-12-03", from = "2025-12-04", to = "2026-12-03"),
        )
    }

    @Test
    fun aDayInThisMonthFollowsThisOne() {
        assertEquals(
            CalendarRules.Pick(month = null, heatmapYear = null),
            CalendarRules.pick("2026-12-01", today = "2026-12-03", from = "2025-12-04", to = "2026-12-03"),
        )
    }

    @Test
    fun aDayTheHeatmapDoesntShowBringsUpItsYear() {
        assertEquals(
            CalendarRules.Pick(month = YearMonth(2024, 5), heatmapYear = 2024),
            CalendarRules.pick("2024-05-02", today = "2026-12-03", from = "2025-12-04", to = "2026-12-03"),
        )
        assertEquals(
            CalendarRules.Pick(month = YearMonth(2026, 2), heatmapYear = 2026),
            CalendarRules.pick("2026-02-02", today = "2026-12-03", from = "2025-01-01", to = "2025-12-31"),
        )
    }

    // The heatmap's figures

    @Test
    fun aDaysTimeAddsReadingAndListening() {
        val days = listOf(StatsDay("2026-11-02", 600, 300), StatsDay("2026-11-03", 0, 60), StatsDay("2026-11-02", 30, 0))
        assertEquals(mapOf("2026-11-02" to 930L, "2026-11-03" to 60L), CalendarRules.byDay(days))
        assertEquals(CalendarRules.DayTime(630, 300), CalendarRules.dayTime(days, "2026-11-02"))
        assertEquals(CalendarRules.DayTime(0, 0), CalendarRules.dayTime(days, "2026-11-04"))
    }

    @Test
    fun theBusiestDayIsTheEarliestOfTheMost() {
        assertEquals("2026-11-01" to 900L, CalendarRules.busiest(mapOf("2026-11-03" to 900L, "2026-11-01" to 900L, "2026-11-02" to 100L)))
        assertNull(CalendarRules.busiest(emptyMap()))
    }

    @Test
    fun monthLabelsSitOnTheWeekAMonthStartsAtLeastThreeWeeksApart() {
        val weeks = CalendarLayout.heatmapWeeks("2026-01-01", "2026-04-30")
        // Jan 1 starts the first week; Feb 1 is a Sunday, five weeks on;
        // March 1, four on; April 1 sits in the next to last week.
        assertEquals(
            listOf(0 to YearMonth(2026, 1), 5 to YearMonth(2026, 2), 9 to YearMonth(2026, 3), 13 to YearMonth(2026, 4)),
            CalendarRules.monthLabels(weeks),
        )
    }

    @Test
    fun aMonthLabelTooCloseToTheLastOrInTheLastWeekIsLeftOut() {
        // Dec 1 2025 is a Monday; Jan 1 2026 is four weeks later, too close
        // for a gap of five, and the last week's Feb 1 would run past the grid.
        val weeks = CalendarLayout.heatmapWeeks("2025-12-01", "2026-02-01")
        assertEquals(listOf(0 to YearMonth(2025, 12)), CalendarRules.monthLabels(weeks, gap = 5))
    }

    @Test
    fun theHeatmapOpensOnTheSelectedDayOrTheLatest() {
        val weeks = CalendarLayout.heatmapWeeks("2025-12-04", "2026-12-03")
        val last = weeks.lastIndex
        assertEquals(last, CalendarRules.focusWeek(weeks, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = null))
        assertEquals(0, CalendarRules.focusWeek(weeks, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = "2025-12-05"))
        // A day it doesn't show goes to the latest.
        assertEquals(last, CalendarRules.focusWeek(weeks, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = "2024-01-01"))
        // A year still under way opens on today, not its end.
        val year = CalendarLayout.heatmapWeeks("2026-01-01", "2026-12-31")
        assertEquals(
            year.indexOfFirst { "2026-12-03" in it },
            CalendarRules.focusWeek(year, today = "2026-12-03", from = "2026-01-01", to = "2026-12-31", selected = null),
        )
    }

    @Test
    fun browsingTheHeatmapMovesByDaysAndStaysInsideIt() {
        // From nothing yet, it starts on the selected day, or the latest.
        assertEquals("2026-12-03", CalendarRules.browse(null, by = -1, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = null))
        assertEquals("2026-05-01", CalendarRules.browse(null, by = 7, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = "2026-05-01"))
        assertEquals("2026-11-26", CalendarRules.browse("2026-12-03", by = -7, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = null))
        assertEquals("2025-12-04", CalendarRules.browse("2025-12-06", by = -7, today = "2026-12-03", from = "2025-12-04", to = "2026-12-03", selected = null))
        assertEquals("2026-12-31", CalendarRules.browse("2026-12-30", by = 7, today = "2026-12-03", from = "2026-01-01", to = "2026-12-31", selected = null))
    }

    @Test
    fun anEmptyCopyShowsOnlyOnceNoFetchIsUnderWay() {
        assertFalse(CalendarRules.waitsOnEmpty(empty = false, waiting = true), "a copy with reading shows while it's fetched again")
        assertTrue(CalendarRules.waitsOnEmpty(empty = true, waiting = true), "an empty one waits for the fetch")
        assertFalse(CalendarRules.waitsOnEmpty(empty = true, waiting = false), "and shows empty once none is under way")

        assertTrue(CalendarRules.showsEmptyMonth(deviceOnly = true, waiting = false), "a month never fetched, under this device's own heatmap")
        assertFalse(CalendarRules.showsEmptyMonth(deviceOnly = true, waiting = true))
        assertFalse(CalendarRules.showsEmptyMonth(deviceOnly = false, waiting = false), "the server's heatmap waits for the server's month")

        assertTrue(CalendarRules.showsDay(empty = false, waiting = true, monthDeviceOnly = false))
        assertTrue(CalendarRules.showsDay(empty = true, waiting = false, monthDeviceOnly = true), "an empty day under a month of this device's own")
        assertFalse(CalendarRules.showsDay(empty = true, waiting = true, monthDeviceOnly = true), "not while its fetch runs")
        assertFalse(CalendarRules.showsDay(empty = true, waiting = false, monthDeviceOnly = false), "nor under the server's month")
    }

    // Fetching

    private fun fetches(day: String?, online: Boolean = true, syncing: Boolean = false, daysOpened: Int) =
        CalendarRules.fetches(CalendarCacheKey.Heatmap(null), CalendarCacheKey.Month(2026, 12), day?.let(CalendarCacheKey::Day), online, syncing, daysOpened)

    @Test
    fun openingADayFetchesTheHeatmapAndMonthWithIt() {
        // Reading another device synced since the month was fetched shows on
        // the day, its square, and the heatmap alike.
        val before = fetches("2026-12-18", daysOpened = 1)
        val after = fetches("2026-12-19", daysOpened = 2)
        assertNotEquals(before.heatmap, after.heatmap)
        assertNotEquals(before.month, after.month)
        assertNotEquals(before.day, after.day)
    }

    @Test
    fun openingTheDayAlreadyOpenFetchesAllThreeAgain() {
        val before = fetches("2026-12-19", daysOpened = 1)
        val after = fetches("2026-12-19", daysOpened = 2)
        assertNotEquals(before.heatmap, after.heatmap)
        assertNotEquals(before.month, after.month)
        assertNotEquals(before.day, after.day)
    }

    @Test
    fun closingADayFetchesNothingAgain() {
        val open = fetches("2026-12-19", daysOpened = 1)
        val closed = fetches(null, daysOpened = 1)
        assertEquals(open.heatmap, closed.heatmap)
        assertEquals(open.month, closed.month)
        assertNull(closed.day)
    }

    @Test
    fun theServerComingBackOrASyncEndingFetchesEveryCopyAgain() {
        val online = fetches("2026-12-19", daysOpened = 1)
        for (other in listOf(fetches("2026-12-19", online = false, daysOpened = 1), fetches("2026-12-19", syncing = true, daysOpened = 1))) {
            assertNotEquals(other.heatmap, online.heatmap)
            assertNotEquals(other.month, online.month)
            assertNotEquals(other.day, online.day)
        }
    }
}
