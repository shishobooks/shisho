package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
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
) {
    private val pending = AtomicBoolean(false)
    private val running = AtomicBoolean(false)

    /**
     * Fetches each cover of what's downloaded or on its way that isn't on
     * the device, whatever the network: they're small, and load on any as
     * they're seen. One that can't be fetched now is tried at the next call,
     * as after the next sync, and doesn't hold up the rest; only losing the
     * server stops it. Asked while a run is under way, it runs once more
     * after it rather than alongside it.
     */
    suspend fun fetchMissing() {
        pending.set(true)
        while (pending.get() && running.compareAndSet(false, true)) {
            try {
                while (pending.getAndSet(false)) fetchEach()
            } finally {
                running.set(false)
            }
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
            if (covers.isKept(key, size)) continue
            covers.bytes(key, size)
            if (!covers.isKept(key, size) && !client.reachability.allowsRequests && !client.checkServer()) return
        }
    }
}
