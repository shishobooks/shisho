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
    /**
     * The capabilities the server listed last, which decide when events it
     * didn't understand are sent again.
     */
    private val capabilities: () -> Collection<String> = { emptyList() },
    /** This installation's Device, which tells its own places from others'. */
    private val deviceId: String = "",
    private val log: (String) -> Unit = {},
    /**
     * Told how far a pull longer than a page has got after each page, and
     * null when it ends.
     */
    private val onProgress: suspend (FeedProgress?) -> Unit = {},
) {
    /**
     * Syncs until the feed has nothing more, sends the journal (ADR 0024),
     * then syncs again for what the journal changed. The feed comes first so
     * another device's place is seen, and kept as an offer, before this
     * device's moves replace it on the server.
     */
    suspend fun run() {
        // A feed that fails doesn't keep the journal from being sent.
        var feedError: Throwable? = null
        try {
            pullFeed()
        } catch (error: ApiError) {
            // The server refused the account itself; the journal would be
            // refused too, and a failure sending it mustn't hide why.
            if (error is ApiError.NoAccess || error is ApiError.SignedOut || error is ApiError.ServerReplaced) throw error
            feedError = error
        }
        val pending = store.read(::pendingCount)
        sendJournal()
        feedError?.let { throw it }
        if (pending > 0) pullFeed()
    }

    /**
     * Sends the journal now, as signing out does, asking the server first
     * when it was last heard not to answer: it may be back with nothing
     * having noticed yet, and requests fail at once until something asks.
     */
    suspend fun sendJournalCheckingFirst() {
        if (!client.reachability.allowsRequests) client.checkServer()
        sendJournal()
    }

    /**
     * Sends the journal in batches until nothing sendable is left. Any
     * failure keeps the whole batch, to send again.
     */
    suspend fun sendJournal() {
        // Each round takes at least one event off the sendable list, so this
        // ends; the cap only guards against a server that answers oddly.
        repeat(50) {
            val listed = capabilities().sorted().joinToString(",")
            val rows = store.pendingJournal(listed, BATCH_SIZE)
            if (rows.isEmpty()) return
            val response = try {
                client.journal(rows)
            } catch (error: ApiError) {
                log("journal batch of ${rows.size} not sent: ${describe(error)}")
                throw error
            }
            // The answer's own capabilities are the ones it was judged by.
            store.applyJournalResults(response.results, rows, capabilities().sorted().joinToString(","))
            val byResult = response.results.groupingBy { it.result.raw }.eachCount()
            log("journal: sent ${rows.size}, " + byResult.entries.sortedBy { it.key }.joinToString(", ") { "${it.value} ${it.key}" })
            for (result in response.results.filter { it.reason.isNotEmpty() }) {
                log("journal event ${result.result.raw}: ${result.reason}")
            }
        }
    }

    /**
     * Pulls the feed to its end. A "start over" answer starts a fresh
     * download from the start, keeping the current copy on screen until it's
     * done. It stops when another sync moved the copy on first.
     */
    private suspend fun pullFeed() {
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
            if (!store.apply(page, after = state.cursor, access = fetched.access, ownDeviceId = deviceId)) {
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
        store.applyScoped(fetched.response, libraryId, listId, fetched.access, deviceId)
        return fetched
    }

    companion object {
        /** The most events one batch carries. */
        const val BATCH_SIZE = 200
    }
}
