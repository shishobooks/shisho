package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.models.ReadingSource
import com.shishobooks.shisho.api.shishoapp.StatsPace
import com.shishobooks.shisho.api.shishoapp.StatsPlace
import com.shishobooks.shisho.core.ReadingTransitions.Transition
import java.time.LocalDate
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The status menu, Reading History, and Reading Stats follow the web's rules.
 * The words themselves are the app's; these are what they're chosen from.
 */
class ReadingWordingTest {
    @Test
    fun theStatusMenuOffersTheWebsTransitions() {
        assertEquals(listOf(Transition.Pause, Transition.Finish, Transition.Abandon), ReadingTransitions.available("currently_reading"))
        assertEquals(listOf(Transition.Resume, Transition.Finish, Transition.Abandon), ReadingTransitions.available("paused"))
        assertEquals(listOf(Transition.Start, Transition.Finish), ReadingTransitions.available(null))
        // "Read again" rather than "Start reading".
        assertTrue(ReadingTransitions.startsAgain("read", readBefore = true))
        assertFalse(ReadingTransitions.startsAgain("reference", readBefore = false))
        assertTrue(ReadingTransitions.startsAgain("reference", readBefore = true))
        assertFalse(ReadingTransitions.canQueue("paused"))
        assertTrue(ReadingTransitions.canQueue("read"))
    }

    private fun entry(outcome: String, begin: String?, end: String?, paused: Boolean = false, unlinked: Boolean = false) = HistoryEntry(
        id = 1, book = if (unlinked) null else BookSummary(1, 1, "Book", "", coverVersion = "", coverAspectRatio = "book", fileTypes = emptyList()), title = "", authors = "", outcome = outcome, paused = paused,
        beginDay = begin, endDay = end, pending = false,
    )

    @Test
    fun historyDatesReadAsTheWebsDo() {
        val march1 = LocalDate.of(2026, 3, 1)
        val march9 = LocalDate.of(2026, 3, 9)
        assertEquals(HistoryDays.Started(march1), HistoryRules.days(entry("underway", "2026-03-01", null)))
        assertEquals(HistoryDays.StartUnknown, HistoryRules.days(entry("underway", null, null)))
        assertEquals(HistoryDays.Between(march1, march9), HistoryRules.days(entry("finished", "2026-03-01", "2026-03-09")))
        assertEquals(HistoryDays.Ended(march9), HistoryRules.days(entry("finished", null, "2026-03-09")))
        assertEquals(HistoryDays.StartedEndUnknown(march1), HistoryRules.days(entry("abandoned", "2026-03-01", null)))
        assertEquals(HistoryDays.Unknown, HistoryRules.days(entry("abandoned", null, null)))
        assertEquals(HistoryDays.Unknown, HistoryRules.days(entry("abandoned", "nonsense", null)), "a day it can't read is unknown")
    }

    @Test
    fun historyStatusesAndDeletesAreTheWebs() {
        assertEquals("currently_reading", HistoryRules.status(entry("underway", null, null)))
        assertEquals("paused", HistoryRules.status(entry("underway", null, null, paused = true)))
        assertEquals("read", HistoryRules.status(entry("finished", null, null)))
        assertEquals("did_not_finish", HistoryRules.status(entry("abandoned", null, null)))
        assertEquals(ReadThroughDeletion.Unlinked, HistoryRules.deletion(entry("underway", null, null, unlinked = true)))
        assertEquals(ReadThroughDeletion.Underway, HistoryRules.deletion(entry("underway", null, null)))
        assertEquals(ReadThroughDeletion.Ended, HistoryRules.deletion(entry("finished", null, null)))
    }

    @Test
    fun aListsPermissionSaysWhatTheUserMayDoWithIt() {
        val owner = ListAbilities(ordered = true, permission = "owner")
        assertTrue(owner.canEditBooks && owner.canRename && owner.canDelete)
        val manager = ListAbilities(ordered = false, permission = "manager")
        assertTrue(manager.canEditBooks && manager.canRename)
        assertFalse(manager.canDelete, "only its owner deletes it")
        val editor = ListAbilities(ordered = false, permission = "editor")
        assertTrue(editor.canEditBooks)
        assertFalse(editor.canRename || editor.canDelete)
        val viewer = ListAbilities(ordered = false, permission = "viewer")
        assertFalse(viewer.canEditBooks || viewer.canRename || viewer.canDelete)
    }

    @Test
    fun aDragIsAMoveAfterItsNewNeighbor() {
        assertNull(ReadingLayer.move(listOf(1L, 2L, 3L), 1, 1))
        assertEquals(ReadingLayer.Move(3, null), ReadingLayer.move(listOf(1L, 2L, 3L), 2, 0))
        assertEquals(ReadingLayer.Move(1, 3), ReadingLayer.move(listOf(1L, 2L, 3L), 0, 2))
    }

    @Test
    fun movesFollowTheWebsRule() {
        val order = mutableListOf(1L, 2L, 3L, 4L)
        ReadingLayer.move(4, null, order)
        assertEquals(listOf(4L, 1L, 2L, 3L), order)
        ReadingLayer.move(4, 2, order)
        assertEquals(listOf(1L, 2L, 4L, 3L), order)
        ReadingLayer.move(1, 9, order)
        assertEquals(listOf(1L, 2L, 4L, 3L), order, "a Book whose neighbor is gone stays where it is")
    }

    @Test
    fun placesAreNamedAsTheWebNamesThem() {
        val places = StatsRules.places(
            listOf(
                StatsPlace(source = ReadingSource.WebReader, readingSeconds = 600, listeningSeconds = 120),
                StatsPlace(source = ReadingSource.ShishoApp, deviceId = "me", deviceName = "Pixel", listeningSeconds = 900),
                StatsPlace(source = ReadingSource.Kobo, deviceId = "k", deviceName = "Kobo Libra", readingSeconds = 60),
                StatsPlace(source = ReadingSource.ShishoApp, deviceId = "me", readingSeconds = 30),
                StatsPlace(source = ReadingSource.Koreader, listeningSeconds = 0, readingSeconds = 20),
            ),
            ownDeviceId = "me",
        )
        assertEquals(
            listOf(
                PlaceName.Device("Pixel", thisDevice = true), PlaceName.Reader(ReadingSource.WebReader), PlaceName.Player(ReadingSource.WebReader),
                PlaceName.Device("Kobo Libra", thisDevice = false), PlaceName.ThisDevice, PlaceName.Reader(ReadingSource.Koreader),
            ),
            places.map { it.name },
        )
        assertEquals(listOf(900L, 600L, 120L, 60L, 30L, 20L), places.map { it.seconds })
    }

    @Test
    fun chartTicksMatchTheWebs() {
        assertEquals(listOf(0.0, 5000.0, 10000.0, 15000.0, 20000.0), ChartTicks.nice(18319.0))
        assertEquals(listOf(0.0, 1.0), ChartTicks.nice(0.0))
        val hours = ChartTicks.duration(7.2 * 3600)
        assertEquals(listOf(0.0, 7200.0, 14400.0, 21600.0, 28800.0), hours.ticks.map { it * hours.unit })
        assertEquals("2h", hours.label(2.0))
        val minutes = ChartTicks.duration(25.0 * 60)
        assertEquals(60.0, minutes.unit)
        assertEquals("10m", minutes.label(10.0))
        assertEquals("0", minutes.label(0.0))
        assertEquals("2.5h", inLocale("en-US") { hours.label(2.5) })
        assertEquals("2,5h", inLocale("de-DE") { hours.label(2.5) }, "as the device's locale writes it")
        assertEquals(listOf(0.0, 1.0, 2.0), ChartTicks.roomy(1.0), "a step more when the most is exactly the top tick")
        assertEquals(listOf(0.0, 2.0, 4.0, 6.0), ChartTicks.roomy(5.0))
        assertEquals(listOf(0.0, 1.0, 2.0, 3.0, 4.0, 5.0), ChartTicks.duration(4.0 * 3600, roomy = true).ticks)
    }

    @Test
    fun theRatingSheetsStarsSetQuarterStars() {
        assertEquals(1, RatingRules.units(0.0), "the start of the stars is a quarter star, never none")
        assertEquals(1, RatingRules.units(-0.2), "nor is a drag back past them")
        assertEquals(5, RatingRules.units(0.21), "into the second star")
        assertEquals(20, RatingRules.units(1.3))
        assertEquals(1, RatingRules.step(0, 1))
        assertEquals(0, RatingRules.step(1, -1), "below a quarter is none")
        assertEquals(0, RatingRules.step(0, -1))
        assertEquals(20, RatingRules.step(20, 1), "five stars is the most")
    }

    @Test
    fun aBreakdownRowIsAShareOfTheBooksFinished() {
        val three = BreakdownTotal(finished = 3, largest = 2)
        assertTrue(three.showsShare)
        assertEquals(2.0 / 3, three.share(2))
        assertEquals("67%", Format.share(three.share(2)), "2 mysteries of 3 books")
        assertEquals("33%", Format.share(three.share(1)))
        assertEquals(1.0, BreakdownTotal(finished = 2, largest = 5).share(5), "never past a whole")
        val older = BreakdownTotal(finished = null, largest = 4)
        assertFalse(older.showsShare, "no percent without the books to measure by")
        assertEquals(0.5, older.share(2), "the bar against the largest row, as before")
        assertEquals("<1%", Format.share(0.004))
        assertEquals("26%", Format.share(0.256))
        assertEquals("0%", Format.share(0.0))
    }

    @Test
    fun totalsGoToDaysAsTheWebs() {
        assertEquals("6d 2h 20m", Format.totalDuration(526_800))
        assertEquals("146h 20m", Format.totalHours(526_800))
        assertEquals("1h 1m", Format.totalDuration(3661))
        assertNull(Format.totalHours(3661))
    }

    @Test
    fun paceIsEachKindThatHasOne() {
        assertEquals(emptyList(), StatsRules.pace(StatsPace()))
        assertEquals(
            listOf(PaceRow.WordsPerMinute(251), PaceRow.ComicPagesPerHour(40), PaceRow.PdfPagesPerHour(12), PaceRow.ListeningSpeed(1.5)),
            StatsRules.pace(StatsPace(wordsPerMinute = 250.6, comicPagesPerHour = 40.2, pdfPagesPerHour = 11.5, listeningSpeed = 1.5)),
        )
        // One that rounds to 0 isn't none.
        assertTrue(PaceRow.ListeningSpeed(0.001).underSmallest)
        assertFalse(PaceRow.ListeningSpeed(0.005).underSmallest)
        // Halves go up, as the web's do.
        assertEquals(listOf(PaceRow.ListeningSpeed(1.13)), StatsRules.pace(StatsPace(listeningSpeed = 1.125)))
        assertEquals(listOf(PaceRow.ListeningSpeed(0.01)), StatsRules.pace(StatsPace(listeningSpeed = 0.005)))
        assertTrue((StatsRules.pace(StatsPace(listeningSpeed = 0.004)).single() as PaceRow.ListeningSpeed).underSmallest)
    }
}
