package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.async
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Decoded pages for the image pager, held up to a memory cap (ADR 0025), as
 * the iOS app's PageImageCache.
 *
 * Pages decode at the size they're shown. The ones on screen and their
 * neighbors stay while they fit under the cap, least recently used going
 * first; a full-resolution page for zooming isn't kept here at all, only by
 * the view showing it. A decode is shared by every request for it, and
 * stops once none waits on it any more, as a preview the scrubber passed.
 *
 * It lives on one thread, scope's, which runs the decodes' bookkeeping;
 * decode does its own work wherever it likes. Generic over the image, so
 * its rules run on the JVM; the app's is a Bitmap.
 */
class PageImageCache<T : Any>(
    /** The most bytes of decoded pages kept. */
    val limit: Long,
    private val scope: CoroutineScope,
    /** Decodes page at most pixel on its longer side, or null when it can't be read. */
    private val decode: suspend (page: Int, pixel: Int, need: Need) -> T?,
    /** The bytes an image holds. */
    private val costOf: (T) -> Long,
) {
    /** How soon a page is needed, which decides what decodes first ([DecodeQueue]) and what moving away stops. */
    enum class Need {
        /** On screen now. */
        Now,

        /** A neighbor, which a turn shows next. */
        Soon,

        /** A thumbnail, or a page further off. */
        Later,
    }

    private data class Key(val page: Int, val bucket: Int)

    private class Entry<T>(val image: T, val cost: Long, var used: Long)

    /** A decode under way, and how soon each request waiting on it needs it: the soonest decides what moving away stops. */
    private class Decode<T>(val task: Deferred<T?>, first: Need) {
        val needs = mutableListOf(first)
        val need: Need get() = needs.minOrNull() ?: Need.Later
    }

    private val images = mutableMapOf<Key, Entry<T>>()
    private val inFlight = mutableMapOf<Key, Decode<T>>()
    private var clock = 0L

    /** The pages the last cancel() kept: a prefetch of any other is one the reader moved away from. */
    private var wanted: Set<Int>? = null

    var cost = 0L
        private set

    /** The page at least maxPixel on its longer side, when it's kept. */
    fun cached(page: Int, maxPixel: Int): T? {
        val bucket = PageImages.bucket(maxPixel)
        val key = images.keys.filter { it.page == page && it.bucket >= bucket }.minByOrNull { it.bucket } ?: return null
        val entry = images[key] ?: return null
        entry.used = ++clock
        return entry.image
    }

    /** The page at maxPixel, decoding it when it isn't kept. keep is false for a full-resolution page, which its view holds only while zoomed. */
    suspend fun image(page: Int, maxPixel: Int, need: Need, keep: Boolean = true): T? {
        cached(page, maxPixel)?.let { return it }
        val key = Key(page, PageImages.bucket(maxPixel))
        val running = inFlight[key]
        val decoding = if (running != null) {
            running.needs += need
            running
        } else {
            val task = scope.async {
                try {
                    decode(page, key.bucket, need)
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    null
                }
            }
            Decode(task, need).also { inFlight[key] = it }
        }
        val decoded = try {
            decoding.task.await()
        } catch (error: CancellationException) {
            if (currentCoroutineContext().isActive) {
                // The decode was stopped, as moving away stops a prefetch; this request wasn't.
                if (inFlight[key] === decoding) inFlight.remove(key)
                return null
            }
            leave(key, decoding, need)
            throw error
        }
        if (inFlight[key] === decoding) inFlight.remove(key)
        decoded ?: return null
        images[key]?.let { return it.image }
        if (keep) store(key, decoded)
        return decoded
    }

    /** A request gave up, and its need with it: the decode stops too once no request waits on it. */
    private fun leave(key: Key, decoding: Decode<T>, need: Need) {
        if (inFlight[key] !== decoding) return
        decoding.needs.remove(need)
        // Left only to a prefetch of a page the reader has since moved away
        // from, as when the request leaves just after cancel(), it stops too.
        val movedAway = decoding.need == Need.Soon && wanted?.contains(key.page) == false
        if (decoding.needs.isEmpty() || movedAway) {
            decoding.task.cancel()
            inFlight.remove(key)
        }
    }

    /** Starts decoding a page that's about to be needed, without waiting. */
    fun prefetch(page: Int, maxPixel: Int, need: Need) {
        if (cached(page, maxPixel) != null) return
        scope.launch { image(page, maxPixel, need) }
    }

    /** Stops prefetches of pages other than these, which the reader moved away from. A page on screen, and thumbnails, are left to finish. */
    fun cancel(except: Set<Int>) {
        wanted = except
        val stopping = inFlight.filter { (key, decoding) -> key.page !in except && decoding.need == Need.Soon }
        for ((key, decoding) in stopping) {
            decoding.task.cancel()
            inFlight.remove(key)
        }
    }

    /** Lets every kept page go, as under memory pressure. The pages showing keep theirs in their views. */
    fun purge() {
        images.clear()
        cost = 0
    }

    private fun store(key: Key, image: T) {
        val cost = costOf(image)
        images[key] = Entry(image, cost, ++clock)
        this.cost += cost
        while (this.cost > limit && images.size > 1) {
            val oldest = images.minByOrNull { it.value.used } ?: break
            images.remove(oldest.key)
            this.cost -= oldest.value.cost
        }
    }

    companion object {
        /** A phone's screen-size page is around 14 MB, so this keeps the pages on screen and two either side. */
        const val DEFAULT_LIMIT = 120L * 1024 * 1024
    }
}

/**
 * Decodes a few pages at a time, the most needed first: the page on screen
 * ahead of a neighbor, and a neighbor ahead of a thumbnail, whatever order
 * they were asked for in. A request given up before its turn takes no slot.
 * Safe from any thread.
 */
class DecodeQueue(private val slots: Int) {
    private class Ticket(val need: PageImageCache.Need, val order: Long) {
        val gate = CompletableDeferred<Unit>()
    }

    private val lock = Any()
    private var running = 0
    private var counter = 0L
    private val waiting = mutableListOf<Ticket>()

    suspend fun <R> run(need: PageImageCache.Need, work: suspend () -> R): R {
        val ticket = synchronized(lock) {
            Ticket(need, counter++).also {
                if (running < slots) {
                    running += 1
                    it.gate.complete(Unit)
                } else {
                    waiting += it
                }
            }
        }
        try {
            ticket.gate.await()
        } catch (error: CancellationException) {
            synchronized(lock) {
                // Admitted as it gave up: its slot goes to the next.
                if (!waiting.remove(ticket)) {
                    running -= 1
                    admit()
                }
            }
            throw error
        }
        try {
            return work()
        } finally {
            synchronized(lock) {
                running -= 1
                admit()
            }
        }
    }

    private fun admit() {
        while (running < slots) {
            val next = waiting.minWithOrNull(compareBy({ it.need.ordinal }, { it.order })) ?: return
            waiting.remove(next)
            running += 1
            next.gate.complete(Unit)
        }
    }
}
