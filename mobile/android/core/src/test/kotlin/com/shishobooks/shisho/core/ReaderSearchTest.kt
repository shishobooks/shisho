package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest

/**
 * Search inside the Book, as the web reader's search works
 * (app/hooks/useBookSearch.ts): a query searches once typing pauses, a new
 * one cancels the last, results come a section at a time, and stepping
 * through them wraps.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ReaderSearchTest {
    private class Engine : ReaderSearch.Engine {
        val started = mutableListOf<Pair<String, Int>>()
        var cancels = 0
        val marks = mutableListOf<String?>()
        val moves = mutableListOf<Pair<String, Int>>()
        private var tokens = 0
        var opened = true

        override fun startSearch(query: String): Int? {
            if (!opened) return null
            tokens += 1
            started += query to tokens
            return tokens
        }

        override fun cancelSearch() {
            cancels += 1
        }

        override fun markResult(cfi: String?) {
            marks += cfi
        }

        override fun goToResult(cfi: String, group: Int) {
            moves += cfi to group
        }
    }

    private fun result(cfi: String, chapter: String) = ReaderSearch.Result(cfi, "before ", "word", " after", chapter)

    private fun TestScope.search(engine: Engine) = ReaderSearch(engine, this)

    @Test
    fun aQuerySearchesOnceTypingPauses() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("l")
        search.changeQuery("la")
        search.changeQuery("lam")
        advanceTimeBy(ReaderSearch.DELAY_MILLIS - 1)
        runCurrent()
        assertEquals(emptyList(), engine.started)
        advanceUntilIdle()
        assertEquals(listOf("lam"), engine.started.map { it.first })
        assertTrue(search.state.value.searching)
    }

    /** A single character matches nearly everywhere, so it waits to be asked; one is still a word in Chinese or Japanese. */
    @Test
    fun oneCharacterWaitsToBeAsked() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("a")
        advanceUntilIdle()
        assertEquals(0, engine.started.size)
        assertTrue(search.state.value.waiting)
        search.submit()
        assertEquals(listOf("a"), engine.started.map { it.first })
        assertFalse(search.state.value.waiting)
    }

    /** Results from a search that a new query replaced are dropped, and spaces typed between words don't search again. */
    @Test
    fun onlyTheLatestSearchsResultsCount() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("harbor")
        advanceUntilIdle()
        val first = engine.started[0].second
        search.changeQuery("harbor ")
        advanceUntilIdle()
        assertEquals(1, engine.started.size)
        search.changeQuery("harbor wall")
        advanceUntilIdle()
        val second = engine.started[1].second
        search.received(listOf(result("a", "One")), first)
        search.received(listOf(result("b", "One")), second)
        assertEquals(listOf("b"), search.state.value.results.map { it.cfi })
        search.finished(first)
        assertTrue(search.state.value.searching)
        search.finished(second)
        assertFalse(search.state.value.searching)
    }

    /** Neighbouring results in one chapter share a heading. */
    @Test
    fun resultsGroupByChapter() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        val token = engine.started[0].second
        search.received(listOf(result("a", "One"), result("b", "One")), token)
        search.received(listOf(result("c", "Two")), token)
        assertEquals(listOf("One", "Two"), search.state.value.groups.map { it.chapter })
        assertEquals(listOf(listOf(0, 1), listOf(2)), search.state.value.groups.map { group -> group.results.map { it.index } })
    }

    /**
     * Going to a result marks it and moves there; one search's moves share a
     * group, one jump in the reader's history, and stepping wraps at the ends.
     */
    @Test
    fun steppingMovesThroughTheResultsAsOneJump() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        val token = engine.started[0].second
        search.received(listOf(result("a", "One"), result("b", "One"), result("c", "Two")), token)
        search.goToResult(1)
        assertEquals(1, search.state.value.current)
        search.next()
        search.next()
        search.previous()
        assertEquals(listOf("b", "c", "a", "c"), engine.moves.map { it.first })
        assertEquals(1, engine.moves.map { it.second }.toSet().size)
        assertEquals("c", engine.marks.last())
        assertEquals(2, search.state.value.current)

        // A new query is a new jump.
        val firstGroup = engine.moves[0].second
        search.changeQuery("other")
        advanceUntilIdle()
        search.received(listOf(result("d", "One")), engine.started[1].second)
        search.next()
        assertEquals("d", engine.moves.last().first)
        assertNotEquals(firstGroup, engine.moves.last().second)
    }

    /** Next before any result is found goes to the first one found. */
    @Test
    fun nextBeforeResultsGoesToTheFirstFound() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        search.next()
        assertTrue(engine.moves.isEmpty())
        search.received(listOf(result("a", "One"), result("b", "One")), engine.started[0].second)
        assertEquals(listOf("a"), engine.moves.map { it.first })
        assertEquals(0, search.state.value.current)
    }

    /** Next while typing hasn't paused searches now and goes to the first result found. */
    @Test
    fun nextWhileTypingSearchesAtOnce() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        search.next()
        assertEquals(listOf("word"), engine.started.map { it.first })
        search.received(listOf(result("a", "One")), engine.started[0].second)
        assertEquals(listOf("a"), engine.moves.map { it.first })
        advanceUntilIdle()
        assertEquals(1, engine.started.size, "the pause that was waiting doesn't search again")
    }

    /** Closing the search stops it and takes its mark off the page. */
    @Test
    fun closingStopsTheSearchAndUnmarks() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        search.received(listOf(result("a", "One")), engine.started[0].second)
        search.goToResult(0)
        val cancels = engine.cancels
        search.close()
        assertTrue(engine.cancels > cancels)
        assertNull(engine.marks.last())
        assertEquals("", search.state.value.query)
        assertTrue(search.state.value.results.isEmpty())
        assertNull(search.state.value.current)
        assertFalse(search.state.value.active)
    }

    /** What the status line says, as the web's panel does: the app words it. */
    @Test
    fun theStatusSaysWhereTheSearchIs() = runTest {
        val engine = Engine()
        val search = search(engine)
        assertNull(search.state.value.status)
        search.changeQuery("a")
        assertEquals(ReaderSearch.Status.Waiting, search.state.value.status)
        search.changeQuery("word")
        advanceUntilIdle()
        assertEquals(ReaderSearch.Status.Searching, search.state.value.status)
        val token = engine.started[0].second
        search.received(listOf(result("a", "One"), result("b", "One")), token)
        assertEquals(ReaderSearch.Status.Found(2), search.state.value.status)
        search.goToResult(0)
        assertEquals(ReaderSearch.Status.At(1, 2), search.state.value.status)
        search.changeQuery("nothing")
        advanceUntilIdle()
        search.finished(engine.started[1].second)
        assertEquals(ReaderSearch.Status.NoResults, search.state.value.status)
    }

    /** A page that ends mid-search, as when the system ends the WebView's process, runs the search again from the start rather than calling it done. */
    @Test
    fun anInterruptedSearchRunsAgain() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        val first = engine.started[0].second
        search.received(listOf(result("a", "One")), first)
        search.goToResult(0)
        search.interrupted(first)
        assertEquals(listOf("word", "word"), engine.started.map { it.first })
        assertTrue(search.state.value.results.isEmpty())
        assertNull(search.state.value.current)
        assertNull(engine.marks.last())
        assertTrue(search.state.value.searching)
        // The first run's answers no longer count.
        search.finished(first)
        assertTrue(search.state.value.searching)
    }

    /** With no book open to search, nothing waits on an answer. */
    @Test
    fun noBookToSearchLeavesNothingSearching() = runTest {
        val engine = Engine().apply { opened = false }
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        assertFalse(search.state.value.searching)
        assertEquals(ReaderSearch.Status.NoResults, search.state.value.status)
    }

    /** A second interruption, as when searching the book is what ends the page, stops with what was found, and the keyboard's Search tries again. */
    @Test
    fun aSecondInterruptionStopsAndCanBeTriedAgain() = runTest {
        val engine = Engine()
        val search = search(engine)
        search.changeQuery("word")
        advanceUntilIdle()
        search.interrupted(engine.started[0].second)
        search.received(listOf(result("a", "One")), engine.started[1].second)
        search.interrupted(engine.started[1].second)
        assertEquals(2, engine.started.size)
        assertFalse(search.state.value.searching)
        assertEquals(listOf("a"), search.state.value.results.map { it.cfi })
        search.submit()
        assertEquals(3, engine.started.size)
    }

    /** The engine can be set once the reader has its pages. */
    @Test
    fun theEngineCanComeLater() = runTest {
        val engine = Engine()
        val search = ReaderSearch(null, this)
        search.engine = engine
        search.changeQuery("word")
        advanceUntilIdle()
        assertEquals(listOf("word"), engine.started.map { it.first })
    }
}
