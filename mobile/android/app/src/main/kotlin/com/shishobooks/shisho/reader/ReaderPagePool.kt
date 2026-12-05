package com.shishobooks.shisho.reader

import android.content.ComponentCallbacks2
import android.content.Context
import android.content.MutableContextWrapper
import android.content.res.Configuration
import com.shishobooks.shisho.core.ImportedFontStore
import kotlinx.coroutines.Job
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * Reader pages booted before a book opens (ADR 0026). A WebView takes a
 * moment to start its renderer and load the reader's page; done while the
 * user looks at a Book's page, the reader opens on pages that are already
 * up, and only lays out the book. It lives on the main thread.
 */
class ReaderPagePool(private val context: Context, private val fonts: ImportedFontStore) {
    /** One reader's pages and what serves them their book. */
    class Pages(val assets: ReaderAssets, val back: ReaderPage, val current: ReaderPage, val forward: ReaderPage) {
        val all get() = listOf(back, current, forward)
    }

    private val scope = MainScope()
    private var ready: Pages? = null

    /** Lets waiting pages go once no Book with an ebook has shown for a while, so browsing on doesn't keep three WebViews up. */
    private var idle: Job? = null

    init {
        context.registerComponentCallbacks(object : ComponentCallbacks2 {
            override fun onTrimMemory(level: Int) {
                if (level >= ComponentCallbacks2.TRIM_MEMORY_UI_HIDDEN) drain()
            }

            override fun onConfigurationChanged(configuration: Configuration) {}

            @Deprecated("Deprecated in Java")
            override fun onLowMemory() = drain()
        })
    }

    /** Boots a reader's pages if none are waiting, as when a Book with an ebook shows. */
    fun prewarm() {
        idle?.cancel()
        idle = scope.launch {
            delay(IDLE_DRAIN_MS)
            drain()
        }
        if (ready != null) return
        val pages = makePages()
        // A waiting page whose renderer ended is no use; boot again next time.
        pages.all.forEach { it.onTerminate = ::drain }
        ready = pages
    }

    /** The waiting pages, or new ones when there are none. */
    fun take(): Pages {
        idle?.cancel()
        val pages = ready ?: makePages()
        ready = null
        pages.all.forEach { it.onTerminate = null }
        return pages
    }

    /** Lets the waiting pages go, as under memory pressure or in the background. */
    fun drain() {
        ready?.all?.forEach(ReaderPage::destroy)
        ready = null
    }

    private fun makePages(): Pages {
        val assets = ReaderAssets(context, fonts)
        // Each on a context the reader swaps for its activity's once it shows, which a selection's menu needs.
        fun page() = ReaderPage(MutableContextWrapper(context), assets)
        return Pages(assets, page(), page(), page())
    }

    private companion object {
        const val IDLE_DRAIN_MS = 90_000L
    }
}
