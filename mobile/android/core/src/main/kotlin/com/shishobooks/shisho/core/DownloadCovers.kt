package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Fetches the covers of the Books and Files the user downloads, so the
 * Downloads tab and the Books in it look the same offline. Other covers are
 * kept only once they're seen, or all of them when the user asks for that.
 */
class DownloadCovers(
    private val client: ApiClient,
    private val store: CatalogStore,
    private val covers: CoverFiles,
    /** The size of a Book's cover in the grid, which stands in offline for its other sizes. */
    private val gridSize: Int,
    private val log: (String) -> Unit = {},
    private val now: () -> Long = System::currentTimeMillis,
) {
    private class Failure(val count: Int, val retryAt: Long)

    private val again = AtomicBoolean(false)
    private val running = Mutex()

    /** The covers a server that could be reached didn't give, and when each is asked for again. Held by [running]. */
    private val failures = mutableMapOf<CoverKey, Failure>()

    /**
     * Fetches the cover of each Download that isn't on the device, whatever
     * the network: they're small, and load on any as they're seen. One that
     * can't be fetched now is tried at a later call, as after the next sync,
     * and doesn't hold up the rest; only losing the server stops it. Asked
     * while a run is under way, the run starts over from the newest Download
     * rather than another going alongside it, and both callers wait for it.
     */
    suspend fun fetchMissing() {
        again.set(true)
        running.withLock {
            while (again.getAndSet(false)) fetchEach()
        }
    }

    private suspend fun fetchEach() {
        val keys = try {
            store.read(::downloadCoverKeys)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("covers to fetch not read: ${describe(error)}")
            return
        }
        for (key in keys) {
            val size = CoverFiles.sizeAhead(key.owner, gridSize)
            val failure = failures[key]
            if (covers.isKept(key, size) || (failure != null && failure.retryAt > now())) continue
            // What was just asked for comes before the rest of these.
            if (again.get()) return
            // Last heard not to answer, a request fails without being sent,
            // which says nothing of the cover, so the server is asked first.
            if (!client.reachability.allowsRequests && !client.checkServer()) return
            covers.bytes(key, size)
            if (covers.isKept(key, size)) {
                failures.remove(key)
                continue
            }
            // A cover that timed out marks the server unreachable, so it's
            // asked whether it's still there before giving up on the rest.
            if (!client.reachability.allowsRequests && !client.checkServer()) return
            // It is, and finding it back syncs, which calls this again: a
            // cover that times out every time would have the app syncing
            // without end, so each try waits longer than the last.
            val count = (failure?.count ?: 0) + 1
            failures[key] = Failure(count, now() + count * count * 60_000L)
        }
    }
}
