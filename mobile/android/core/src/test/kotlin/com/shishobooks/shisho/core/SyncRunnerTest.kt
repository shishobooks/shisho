package com.shishobooks.shisho.core

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.test.fail

class SyncRunnerTest {
    /**
     * A sync asked for while one runs isn't dropped: the runner syncs once
     * more after it, and both callers wait for that.
     */
    @Test
    fun aRequestDuringASyncRunsOnceMoreAfterIt() = runTest {
        val runner = SyncRunner(this)
        var gate = CompletableDeferred<Unit>()
        var runs = 0
        launch { runner.run { runs++; gate.await() } }
        runCurrent()
        var secondDone = false
        launch { runner.run { fail("joins the sync in flight") }; secondDone = true }
        runCurrent()

        gate.also { gate = CompletableDeferred() }.complete(Unit)
        runCurrent()
        assertEquals(2, runs)
        assertFalse(secondDone, "waits for the sync after the one in flight")
        gate.complete(Unit)
        runCurrent()
        assertTrue(secondDone)
        assertFalse(runner.isRunning)
    }

    /**
     * Stopping (signing out, losing the network) drops the sync in flight:
     * its result is stale, and the next sync starts at once, without waiting
     * for it to unwind.
     */
    @Test
    fun stoppingDropsTheSyncInFlight() = runTest {
        val runner = SyncRunner(this)
        val gate = CompletableDeferred<Unit>()
        var stale: Boolean? = null
        launch { runner.run { isCurrent -> withContext(NonCancellable) { gate.await() }; stale = !isCurrent() } }
        runCurrent()

        runner.stop()
        assertFalse(runner.isRunning)
        var ran = false
        runner.run { isCurrent -> ran = isCurrent() }
        assertTrue(ran)

        gate.complete(Unit)
        runCurrent()
        assertFalse(runner.isRunning)
        assertTrue(stale != false)
    }
}
