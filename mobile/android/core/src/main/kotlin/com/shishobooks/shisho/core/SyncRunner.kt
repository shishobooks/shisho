package com.shishobooks.shisho.core

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/**
 * Runs one sync at a time. A sync asked for while one runs isn't dropped: it
 * runs once more after the one in flight, and every caller waits for that.
 * Stopping, on sign-out or when the network goes, cancels the sync in flight
 * and marks its result stale, so a late answer never lands on another
 * account or hides that the device is offline.
 *
 * It's used from one thread, the main one, which [scope] runs on.
 */
class SyncRunner(private val scope: CoroutineScope, private val onRunning: (Boolean) -> Unit = {}) {
    var isRunning = false
        private set(value) {
            if (field == value) return
            field = value
            onRunning(value)
        }

    private var job: Job? = null
    private var again = false

    /** Which run is current; stopping moves it on. */
    private var generation = 0

    /**
     * Runs work, or joins the run in flight and has it run once more. work
     * gets isCurrent, false once the run was stopped: check it before
     * applying a result.
     */
    suspend fun run(work: suspend (isCurrent: () -> Boolean) -> Unit) {
        job?.let {
            again = true
            it.join()
            return
        }
        val mine = ++generation
        val isCurrent = { generation == mine }
        isRunning = true
        val started = scope.launch(start = CoroutineStart.LAZY) {
            try {
                do {
                    again = false
                    work(isCurrent)
                } while (again && isCurrent())
            } finally {
                // Cleared here, with no suspension after the last check of
                // again, so a request that arrives now starts a new run
                // rather than joining one that's ending.
                if (isCurrent()) {
                    job = null
                    isRunning = false
                }
            }
        }
        job = started
        started.join()
    }

    /** Cancels the run in flight and drops its result. */
    fun stop() {
        job?.cancel()
        job = null
        again = false
        generation++
        isRunning = false
    }
}
