package com.shishobooks.shisho.core

import java.time.LocalDate

/** A Reading History entry's days, for the app to word as the web does. */
sealed interface HistoryDays {
    /** "Started Mar 1, 2026", for one underway. */
    data class Started(val begin: LocalDate) : HistoryDays

    /** "Start date unknown", for one underway. */
    data object StartUnknown : HistoryDays

    /** "Mar 1, 2026 to Mar 9, 2026". */
    data class Between(val begin: LocalDate, val end: LocalDate) : HistoryDays

    /** "Ended Mar 9, 2026, start date unknown". */
    data class Ended(val end: LocalDate) : HistoryDays

    /** "Started Mar 1, 2026, end date unknown". */
    data class StartedEndUnknown(val begin: LocalDate) : HistoryDays

    /** "Dates unknown". */
    data object Unknown : HistoryDays
}

/** What deleting a Read-through takes with it, as the web's `readThroughDeleteDescription` says. */
enum class ReadThroughDeletion {
    /** Its Book is gone: it leaves the reading history, and its reading time goes too. */
    Detached,

    /** Underway: as Ended, and every File opens at the start again, and it goes back to its place on To Read if starting it took it off. */
    Underway,

    /** It no longer counts toward the Book's history or its Reading Status, and its reading time goes too. */
    Ended,
}

/** Reading History's rules, as the web's. */
object HistoryRules {
    /** The Reading Status an entry's badge shows, by the server's name. */
    fun status(entry: HistoryEntry): String = when (entry.outcome) {
        "underway" -> if (entry.paused) "paused" else "currently_reading"
        "finished" -> "read"
        else -> "did_not_finish"
    }

    fun deletion(entry: HistoryEntry): ReadThroughDeletion = when {
        entry.book == null -> ReadThroughDeletion.Detached
        entry.outcome == "underway" -> ReadThroughDeletion.Underway
        else -> ReadThroughDeletion.Ended
    }

    fun days(entry: HistoryEntry): HistoryDays {
        val begin = entry.beginDay?.let(CalendarLayout::date)
        val end = entry.endDay?.let(CalendarLayout::date)
        return when {
            entry.outcome == "underway" -> begin?.let { HistoryDays.Started(it) } ?: HistoryDays.StartUnknown
            begin != null && end != null -> HistoryDays.Between(begin, end)
            end != null -> HistoryDays.Ended(end)
            begin != null -> HistoryDays.StartedEndUnknown(begin)
            else -> HistoryDays.Unknown
        }
    }
}
