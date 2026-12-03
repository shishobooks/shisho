package com.shishobooks.shisho.core

import kotlinx.coroutines.ensureActive
import kotlin.coroutines.coroutineContext

/**
 * Brings an account's copy of the catalog up to date from the change feed
 * (ADR 0023): every page after the stored cursor, each applied in one
 * transaction.
 */
class SyncEngine(
    private val client: ApiClient,
    private val store: CatalogStore,
    /** The capabilities the server listed last. */
    private val capabilities: () -> Collection<String> = { emptyList() },
    private val log: (String) -> Unit = {},
    /**
     * Told how far a pull longer than a page has got after each page, and
     * null when it ends.
     */
    private val onProgress: suspend (FeedProgress?) -> Unit = {},
) {
    /**
     * Syncs until the feed has nothing more. A "start over" answer starts a
     * fresh download from the start, keeping the current copy on screen until
     * it's done. It stops when another sync moved the copy on first.
     */
    suspend fun run() {
        // The app keeps no CBZ's pages, so a server that can leaves them out.
        val withoutPages = "page_lists" in capabilities()
        store.startOverIfNeeded()
        var restarts = 0
        val progress = FeedProgressCounter()
        while (true) {
            val state = store.syncState()
            val fetched = client.changes(state.cursor, state.expiredThrough, withoutPages = withoutPages)
            val page = fetched.response
            if (page.startOver) {
                // A server that keeps answering "start over" can't be synced
                // with; say so rather than look up to date.
                if (++restarts > 2) throw ApiError.KeepsStartingOver
                store.startOverIfNeeded(serverSaidSo = true, at = state.cursor)
                progress.startOver()
                continue
            }
            // Another sync moved the copy on while this one waited, so this
            // one's answer is stale.
            coroutineContext.ensureActive()
            if (!store.apply(page, after = state.cursor, access = fetched.access)) {
                onProgress(null)
                return
            }
            onProgress(progress.page(page.entries.size, page.remaining, page.hasMore))
            if (!page.hasMore) {
                if (fetched.access != null) fetchGained(withoutPages)
                return
            }
        }
    }

    /**
     * Fetches each Library and List the user gained whole, since their
     * records are behind the cursor (ADR 0023). A fetch cut short goes on
     * from where it got to next time.
     *
     * Each answer says what the user can access too, so a change seen
     * meanwhile, such as a Library lost and gained again while a List was
     * fetched, queues what it affects for another round.
     */
    private suspend fun fetchGained(withoutPages: Boolean) {
        repeat(3) {
            val pending = store.pendingAccess()
            if (pending.libraries.isEmpty() && pending.lists.isEmpty()) return
            for (library in pending.libraries) {
                var cursor = library.cursor
                while (true) {
                    val fetched = scoped(libraryId = library.id, cursor = cursor, withoutPages = withoutPages) ?: break
                    log("fetched ${fetched.response.entries.size} records of a Library gained")
                    if (!fetched.response.hasMore) break
                    cursor = fetched.response.cursor
                }
            }
            for (listId in pending.lists) scoped(listId = listId, cursor = 0, withoutPages = false)
        }
    }

    /**
     * Fetches and applies one page of a Library or List gained, or null when
     * it was lost again since: the next page's access drops it.
     */
    private suspend fun scoped(libraryId: Long? = null, listId: Long? = null, cursor: Long, withoutPages: Boolean): ApiClient.FeedPage? {
        val fetched = try {
            client.scopedChanges(libraryId, listId, cursor, withoutPages = withoutPages)
        } catch (error: ApiError.Server) {
            if (error.status == 404) return null
            throw error
        }
        // A sync stopped meanwhile, as by switching accounts, writes nothing.
        coroutineContext.ensureActive()
        store.applyScoped(fetched.response, libraryId, listId, fetched.access)
        return fetched
    }
}
