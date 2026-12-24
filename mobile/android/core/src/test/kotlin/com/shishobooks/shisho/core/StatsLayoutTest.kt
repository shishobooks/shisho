package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.StatsRatingCount
import kotlin.test.Test
import kotlinx.serialization.json.Json
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Reading Stats lays out its range picker, charts, and breakdowns as iOS's does. */
class StatsLayoutTest {
    @Test
    fun oneOverflowStacksTheWholeCardIncludingRowsWithoutAnOverflow() {
        val rows = listOf("Kobo", "Phone", "Tablet")
        fun stacked(labels: List<String>, trailing: Int = 0) =
            StatsLayout.stackFigures(labels.asSequence().map { it to "10%" }, width = 11, gap = 2, trailing = trailing) { label, value ->
                label.length + value.length
            }

        assertFalse(stacked(rows))
        assertTrue(stacked(rows, trailing = 1))
        assertFalse(stacked(rows.take(2), trailing = 1))
        assertTrue(stacked(rows + "TV\n2"))
    }

    @Test
    fun theRangePickerListsEveryYearWithReadingThisYearAndTheOneShowingNewestFirst() {
        assertEquals(listOf(2026, 2024, 2023), StatsLayout.years(listOf(2024, 2023), current = 2026, shown = 2026))
        // A year picked before the copy names it stays on the list.
        assertEquals(listOf(2026, 2025, 2019), StatsLayout.years(listOf(2025), current = 2026, shown = 2019))
        assertEquals(listOf(2026), StatsLayout.years(emptyList(), current = 2026, shown = null))
        assertEquals(listOf(2026, 2025), StatsLayout.years(listOf(2026, 2025, 2026), current = 2026, shown = 2025))
    }

    @Test
    fun aBreakdownsSearchMatchesPartOfALabelIgnoringCase() {
        val rows = listOf("Mystery", "Science Fiction", "Fantasy")
        assertEquals(listOf("Science Fiction"), StatsLayout.matching(rows, " fic ") { it })
        assertEquals(rows, StatsLayout.matching(rows, "  ") { it })
        assertEquals(emptyList(), StatsLayout.matching(rows, "romance") { it })
        assertTrue(StatsLayout.showsAll(6))
        assertFalse(StatsLayout.showsAll(5))
    }

    @Test
    fun ratingsListTheHighestFirst() {
        val ratings = listOf(StatsRatingCount(3.0, 1), StatsRatingCount(4.5, 2), StatsRatingCount(1.0, 4))
        assertEquals(listOf(4.5, 3.0, 1.0), StatsLayout.ratings(ratings).map { it.rating })
    }

    @Test
    fun theAxisNamesEveryMonthButOnlyEveryFewYearsWhenTheyCrowdIt() {
        assertTrue((0 until 12).all { StatsLayout.labelsPeriod(it, 12) })
        // Twenty years: every third.
        assertEquals(listOf(0, 3, 6, 9, 12, 15, 18), (0 until 20).filter { StatsLayout.labelsPeriod(it, 20) })
        assertEquals(listOf(0, 2, 4, 6, 8, 10, 12), (0 until 13).filter { StatsLayout.labelsPeriod(it, 13) })
    }

    @Test
    fun aFingerPicksThePeriodUnderItAndTheNearestPastAnEnd() {
        assertEquals(0, StatsLayout.periodAt(5f, 120f, 12))
        assertEquals(1, StatsLayout.periodAt(10f, 120f, 12))
        assertEquals(11, StatsLayout.periodAt(119.9f, 120f, 12))
        assertEquals(0, StatsLayout.periodAt(-30f, 120f, 12))
        assertEquals(11, StatsLayout.periodAt(500f, 120f, 12))
        assertNull(StatsLayout.periodAt(10f, 120f, 0))
    }

    @Test
    fun aTooltipSitsBesideItsColumnOnTheSideWithMoreRoomInsideTheChart() {
        // The first half's go after the column, the rest's before it.
        assertTrue(StatsLayout.tooltipAfter(5, 12))
        assertFalse(StatsLayout.tooltipAfter(6, 12))
        // Plot from 30 to 270, twelve columns of 20; a tooltip 80 wide, 2 from the column.
        assertEquals(72f, StatsLayout.tooltipX(index = 1, count = 12, plotStart = 30f, plotWidth = 240f, width = 80f, chartWidth = 270f, gap = 2f))
        assertEquals(168f, StatsLayout.tooltipX(index = 11, count = 12, plotStart = 30f, plotWidth = 240f, width = 80f, chartWidth = 270f, gap = 2f))
        // Kept inside the chart when the side has too little room.
        assertEquals(120f, StatsLayout.tooltipX(index = 4, count = 12, plotStart = 30f, plotWidth = 240f, width = 150f, chartWidth = 270f, gap = 2f))
        assertEquals(0f, StatsLayout.tooltipX(index = 5, count = 6, plotStart = 30f, plotWidth = 240f, width = 300f, chartWidth = 270f, gap = 2f))
        assertEquals(0f, StatsLayout.tooltipX(index = 0, count = 1, plotStart = 0f, plotWidth = 100f, width = 300f, chartWidth = 100f, gap = 2f))
    }

    @Test
    fun talkBackStepsThroughThePeriodsAndStopsAtTheEnds() {
        assertEquals(0, StatsLayout.step(null, 1, 12))
        assertEquals(11, StatsLayout.step(null, -1, 12))
        assertEquals(4, StatsLayout.step(3, 1, 12))
        assertEquals(11, StatsLayout.step(11, 1, 12))
        assertEquals(0, StatsLayout.step(0, -1, 12))
        assertNull(StatsLayout.step(null, 1, 0))
    }

    @Test
    fun theWordsTileGivesTheExactCountOnlyWhenItShortensIt() {
        assertFalse(StatsLayout.wordsShortened(999))
        assertTrue(StatsLayout.wordsShortened(1000))
    }

    /** A Finished page comes back, with its filter and range, after Android ends the app. */
    @Test
    fun theFinishedPageSurvivesBeingSaved() {
        val navigation = TabNavigation().push(Route.ReadingStats)
            .push(Route.StatsFinished(StatsFinishedFilter.Rating(4.5), 2026))
            .push(Route.StatsFinished(StatsFinishedFilter.Genre("Mystery"), null))
        val saved = Json.encodeToString(TabNavigation.serializer(), navigation)
        assertEquals(navigation, Json.decodeFromString(TabNavigation.serializer(), saved))
    }
}
