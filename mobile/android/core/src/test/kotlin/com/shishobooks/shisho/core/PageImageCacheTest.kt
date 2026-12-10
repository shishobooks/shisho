package com.shishobooks.shisho.core

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue

/**
 * Decoded pages held up to a memory cap (#927, as #921 on iOS): the pages
 * near the reader's place stay while they fit, a decode is shared by every
 * request for it and stops once none wants it, and the page on screen
 * decodes ahead of pages further off.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class PageImageCacheTest {
    /** A decoded page: which page, at what size. */
    data class Image(val page: Int, val pixel: Int)

    /** Decodes that wait until released, counting each. */
    private class Decoder {
        val started = mutableListOf<Pair<Int, Int>>()
        val gates = mutableMapOf<Pair<Int, Int>, CompletableDeferred<Unit>>()
        var cancelled = 0

        suspend fun decode(page: Int, pixel: Int): Image {
            started += page to pixel
            val gate = gates.getOrPut(page to pixel) { CompletableDeferred() }
            try {
                gate.await()
            } catch (error: kotlinx.coroutines.CancellationException) {
                cancelled += 1
                throw error
            }
            return Image(page, pixel)
        }

        fun release(page: Int, pixel: Int) = gates.getOrPut(page to pixel) { CompletableDeferred() }.complete(Unit)
    }

    private fun TestScope.cache(decoder: Decoder, limit: Long = 100_000_000) =
        PageImageCache<Image>(limit, backgroundScope, { page, pixel, _ -> decoder.decode(page, pixel) }) { it.pixel.toLong() * it.pixel }

    @Test
    fun aPageIsDecodedOnceForEveryoneWaiting() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        val first = async { cache.image(3, 1000, PageImageCache.Need.Now) }
        val second = async { cache.image(3, 1000, PageImageCache.Need.Soon) }
        runCurrent()
        decoder.release(3, 1024)
        assertSame(first.await(), second.await())
        assertEquals(listOf(3 to 1024), decoder.started)
        // Kept: asked again, or smaller, it's there at once.
        assertEquals(Image(3, 1024), cache.cached(3, 900))
        assertNull(cache.cached(3, 2000))
    }

    /** Once no request waits on a decode, as a preview the scrubber moved past, it stops, so it doesn't hold up the page landed on. */
    @Test
    fun aDecodeNobodyWaitsForStops() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        val asked = launch { cache.image(5, 300, PageImageCache.Need.Now) }
        runCurrent()
        asked.cancel()
        runCurrent()
        assertEquals(1, decoder.cancelled)
        assertNull(cache.cached(5, 300))
    }

    /** The least recently used pages go first, keeping what's kept under the cap. */
    @Test
    fun theOldestPagesGoPastTheCap() = runTest {
        val decoder = Decoder()
        // Room for two 1024-pixel pages.
        val cache = cache(decoder, limit = 2L * 1024 * 1024)
        for (page in 0..2) {
            val image = async { cache.image(page, 1024, PageImageCache.Need.Now) }
            runCurrent()
            decoder.release(page, 1024)
            image.await()
            // Page 0 is used again before page 2 arrives, so page 1 is the oldest.
            if (page == 1) cache.cached(0, 1024)
        }
        assertTrue(cache.cost <= cache.limit)
        assertEquals(Image(0, 1024), cache.cached(0, 1024))
        assertNull(cache.cached(1, 1024))
        assertEquals(Image(2, 1024), cache.cached(2, 1024))
    }

    /** A zoomed page's full resolution is held by its view alone, never kept. */
    @Test
    fun aPageNotToKeepIsntKept() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        val image = async { cache.image(1, 4000, PageImageCache.Need.Now, keep = false) }
        runCurrent()
        decoder.release(1, 4032)
        assertEquals(Image(1, 4032), image.await())
        assertNull(cache.cached(1, 4000))
        assertEquals(0, cache.cost)
    }

    /** Prefetches of pages the reader moved away from stop; the page on screen and thumbnails finish. */
    @Test
    fun movingAwayStopsPrefetches() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        cache.prefetch(8, 1000, PageImageCache.Need.Soon)
        cache.prefetch(9, 1000, PageImageCache.Need.Soon)
        cache.prefetch(20, 300, PageImageCache.Need.Later)
        runCurrent()
        cache.cancel(except = setOf(9))
        runCurrent()
        assertEquals(1, decoder.cancelled)
        decoder.release(9, 1024)
        decoder.release(20, 320)
        runCurrent()
        assertEquals(Image(9, 1024), cache.cached(9, 1000))
        assertEquals(Image(20, 320), cache.cached(20, 300))
        assertNull(cache.cached(8, 1000))
    }

    /** A page on screen that joined a neighbor's prefetch and then left, as after a jump, leaves it a prefetch that moving away stops. */
    @Test
    fun aPrefetchThePageOnScreenLeftStillStops() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        cache.prefetch(8, 1000, PageImageCache.Need.Soon)
        runCurrent()
        val shown = launch { cache.image(8, 1000, PageImageCache.Need.Now) }
        runCurrent()
        // As the reader does on a jump: in one turn, before the request has left.
        shown.cancel()
        cache.cancel(except = emptySet())
        runCurrent()
        assertEquals(1, decoder.cancelled)
    }

    @Test
    fun purgingLetsEveryPageGo() = runTest {
        val decoder = Decoder()
        val cache = cache(decoder)
        val image = async { cache.image(1, 100, PageImageCache.Need.Now) }
        runCurrent()
        decoder.release(1, 128)
        image.await()
        cache.purge()
        assertNull(cache.cached(1, 100))
        assertEquals(0, cache.cost)
    }

    /** With every slot busy, the page on screen goes ahead of a neighbor, and a neighbor ahead of a thumbnail, whatever order they came in. */
    @Test
    fun thePageOnScreenDecodesFirst() = runTest {
        val queue = DecodeQueue(slots = 1)
        val order = mutableListOf<String>()
        val hold = CompletableDeferred<Unit>()
        launch { queue.run(PageImageCache.Need.Now) { hold.await(); order += "first" } }
        runCurrent()
        launch { queue.run(PageImageCache.Need.Later) { order += "thumbnail" } }
        launch { queue.run(PageImageCache.Need.Soon) { order += "neighbor" } }
        launch { queue.run(PageImageCache.Need.Now) { order += "on screen" } }
        runCurrent()
        hold.complete(Unit)
        runCurrent()
        assertEquals(listOf("first", "on screen", "neighbor", "thumbnail"), order)
    }

    /** A request that gives up before its turn takes no slot. */
    @Test
    fun aRequestCancelledWhileWaitingTakesNoSlot() = runTest {
        val queue = DecodeQueue(slots = 1)
        val order = mutableListOf<String>()
        val hold = CompletableDeferred<Unit>()
        launch { queue.run(PageImageCache.Need.Now) { hold.await(); order += "first" } }
        runCurrent()
        val gone = launch { queue.run(PageImageCache.Need.Now) { order += "gone" } }
        launch { queue.run(PageImageCache.Need.Later) { order += "later" } }
        runCurrent()
        gone.cancel()
        hold.complete(Unit)
        runCurrent()
        assertEquals(listOf("first", "later"), order)
    }
}
