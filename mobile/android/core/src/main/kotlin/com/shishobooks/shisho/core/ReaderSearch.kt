package com.shishobooks.shisho.core

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

/**
 * Search inside the Book, as the web reader's works (useBookSearch in
 * app/hooks/useBookSearch.ts): the query searches once typing pauses, a new
 * one cancels the last, results arrive a section at a time, and next and
 * previous wrap at the ends. One search's moves count as one jump in the
 * reader's history.
 *
 * Call it from one thread, the main one; scope runs the pause after typing,
 * so a scope on that thread keeps it there.
 */
class ReaderSearch(
    /** The pages it searches, set once the reader has them. */
    var engine: Engine?,
    private val scope: CoroutineScope,
    /** How long typing pauses before a search starts: each reads the whole book, so one per keystroke would mostly be thrown away. */
    private val delayMillis: Long = DELAY_MILLIS,
) {
    /** What a search inside the Book asks of the pages. */
    interface Engine {
        /** Starts searching the whole book, returning the token its answers come with, or null with no book open to search. */
        fun startSearch(query: String): Int?

        /** Stops any search under way. */
        fun cancelSearch()

        /** Marks the chosen result on the page, or none. */
        fun markResult(cfi: String?)

        /** Goes to a result. One search's moves share a group, one jump in the reader's history. */
        fun goToResult(cfi: String, group: Int)
    }

    /** A match of a search inside the Book, with the text around it, as the page's script sends it. */
    @Serializable
    data class Result(
        val cfi: String,
        val pre: String,
        val match: String,
        val post: String,
        /** The chapter it's in. */
        val chapter: String,
    )

    /** A result, and where it is among all of them. */
    data class Numbered(val result: Result, val index: Int)

    /** Neighboring results in one chapter, under one heading. A chapter split across several sections comes in pieces. */
    data class Group(val chapter: String, val results: List<Numbered>) {
        val id: Int get() = results.firstOrNull()?.index ?: 0
    }

    /** Where the search is, as the web's panel says it; the app words it. */
    sealed interface Status {
        /** A one-character query waits to be asked for: "Tap Search on the keyboard". */
        data object Waiting : Status

        data object Searching : Status

        data object NoResults : Status

        /** "N results". */
        data class Found(val count: Int) : Status

        /** "N of M", position from 1. */
        data class At(val position: Int, val count: Int) : Status
    }

    data class State(
        val query: String = "",
        val results: List<Result> = emptyList(),
        val groups: List<Group> = emptyList(),
        val searching: Boolean = false,
        /** A query that searches only when asked is waiting to be. */
        val waiting: Boolean = false,
        val current: Int? = null,
        /** Whether there's a search to show: a query, with or without results. */
        val active: Boolean = false,
        /** Where the search is, or null with no query. */
        val status: Status? = null,
    )

    private val mutableState = MutableStateFlow(State())
    val state: StateFlow<State> = mutableState.asStateFlow()

    // The search as it goes; state is made from these after each change.
    private var query = ""
    private var results: List<Result> = emptyList()

    /** The groups last made, and the results they were made from, kept while only the chosen result changes. */
    private var grouped: Pair<List<Result>, List<Group>>? = null
    private var searching = false
    private var waiting = false
    private var current: Int? = null

    /** The query typed, trimmed, and whether a search for it has started. */
    private var trimmed = ""
    private var started = false
    private var token: Int? = null
    private var pause: Job? = null

    /** The first result found is gone to, as when next came before any. */
    private var goToFirst = false

    /** This query's search was run again after a page ended mid-search. */
    private var retried = false

    /** This query's group of jumps, new for each query. */
    private var group = 0

    fun changeQuery(next: String) {
        query = next
        val trimmedNext = next.trim()
        // Spaces typed between words don't search again.
        if (trimmedNext == trimmed) return publish()
        trimmed = trimmedNext
        reset()
        if (trimmed.isEmpty()) return publish()
        // A single character matches nearly everywhere, so it searches only
        // when asked. One is still a word in Chinese or Japanese.
        if (trimmed.codePointCount(0, trimmed.length) <= 1) {
            waiting = true
            return publish()
        }
        searching = true
        pause = scope.launch {
            delay(delayMillis)
            pause = null
            run()
        }
        publish()
    }

    /** The keyboard's Search: a query waiting, or still in its pause, searches now. */
    fun submit() {
        if (trimmed.isEmpty() || started) return
        run()
    }

    /** Clears the query, the results, and the mark on the page. */
    fun close() {
        query = ""
        trimmed = ""
        reset()
        publish()
    }

    private fun reset() {
        pause?.cancel()
        pause = null
        engine?.cancelSearch()
        if (current != null) engine?.markResult(null)
        token = null
        started = false
        goToFirst = false
        retried = false
        group += 1
        current = null
        results = emptyList()
        searching = false
        waiting = false
    }

    private fun run() {
        pause?.cancel()
        pause = null
        val engine = engine
        if (engine == null || trimmed.isEmpty()) return
        engine.cancelSearch()
        started = true
        waiting = false
        searching = true
        results = emptyList()
        token = engine.startSearch(trimmed)
        // No book to search: nothing will answer.
        if (token == null) searching = false
        publish()
    }

    // From the pages

    fun received(found: List<Result>, token: Int) {
        if (token != this.token || found.isEmpty()) return
        val wasEmpty = results.isEmpty()
        results = results + found
        if (wasEmpty && goToFirst) {
            goToFirst = false
            goToResult(0)
        }
        publish()
    }

    fun finished(token: Int) {
        if (token != this.token) return
        searching = false
        goToFirst = false
        publish()
    }

    /**
     * The page searching ended part way, as when the system ends the
     * WebView's process: the search runs again from the start once, rather
     * than its first part passing for all of it. Searching a large book may
     * be what ended it, so a second time it stops with what it found, and
     * the keyboard's Search tries again.
     */
    fun interrupted(token: Int) {
        if (token != this.token) return
        if (retried) {
            searching = false
            started = false
            goToFirst = false
            return publish()
        }
        retried = true
        if (current != null) engine?.markResult(null)
        current = null
        run()
        publish()
    }

    // Moving

    fun goToResult(index: Int) {
        if (index !in results.indices) return
        current = index
        val cfi = results[index].cfi
        engine?.markResult(cfi)
        engine?.goToResult(cfi, group)
        publish()
    }

    fun next() = step(1)

    fun previous() = step(-1)

    /** Next or previous from the chosen result, wrapping at the ends. With none chosen yet, next is the first and previous the last. */
    private fun step(direction: Int) {
        if (trimmed.isNotEmpty() && !started) {
            // Typing hasn't paused yet, or the query waits to be asked:
            // search now, and go to the first result found.
            run()
            if (direction == 1) goToFirst = true
            return
        }
        if (results.isEmpty()) {
            if (searching && direction == 1) goToFirst = true
            return
        }
        val index = current?.let { (it + direction + results.size) % results.size } ?: if (direction == 1) 0 else results.size - 1
        goToResult(index)
    }

    private fun publish() {
        mutableState.update {
            State(
                query = query, results = results, groups = groups(), searching = searching, waiting = waiting, current = current,
                active = trimmed.isNotEmpty(), status = status(),
            )
        }
    }

    private fun groups(): List<Group> {
        grouped?.let { (from, groups) -> if (from === results) return groups }
        return group(results).also { grouped = results to it }
    }

    private fun status(): Status? {
        if (trimmed.isEmpty()) return null
        current?.let { return Status.At(it + 1, results.size) }
        if (results.isNotEmpty()) return Status.Found(results.size)
        if (waiting) return Status.Waiting
        return if (searching) Status.Searching else Status.NoResults
    }

    companion object {
        const val DELAY_MILLIS = 300L

        /** Results in a row from one chapter, in one pass: a common word can be found thousands of times in a chapter. */
        private fun group(results: List<Result>): List<Group> {
            val groups = mutableListOf<Group>()
            var chapter: String? = null
            var members = mutableListOf<Numbered>()
            for ((index, result) in results.withIndex()) {
                val open = chapter
                if (open != null && result.chapter != open) {
                    groups += Group(open, members)
                    members = mutableListOf()
                }
                chapter = result.chapter
                members += Numbered(result, index)
            }
            chapter?.let { groups += Group(it, members) }
            return groups
        }
    }
}
