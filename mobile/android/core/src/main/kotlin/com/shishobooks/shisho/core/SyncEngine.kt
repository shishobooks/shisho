package com.shishobooks.shisho.core

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ensureActive
import java.util.Collections
import kotlin.coroutines.coroutineContext

/**
 * Syncs an account both ways: brings the copy of the catalog up to date from
 * the change feed (ADR 0023), every page after the stored cursor, each
 * applied in one transaction, and sends the journal of changes made on the
 * device (ADR 0024). Then it fetches Reading Stats and the Calendar copies
 * kept, so they count what the journal sent.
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
    /** This year as the server dates reading, for the Reading Stats every sync fetches. */
    private val thisYear: suspend () -> Long = { store.read { com.shishobooks.shisho.core.thisYear(it) }.toLong() },
    /**
     * Fetches the pages of downloaded CBZs from a server that lists them
     * apart from the feed, which then leaves them out.
     */
    private val pageLists: PageLists? = null,
) {
    /**
     * Years of Reading Stats a screen asked for that have no copy yet,
     * fetched with the next sync's.
     */
    private val wantedYears: MutableSet<Long> = Collections.synchronizedSet(mutableSetOf())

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
            pullFeedAndConfirm()
        } catch (error: ApiError) {
            // The server refused the account itself; the journal would be
            // refused too, and a failure sending it mustn't hide why.
            if (error is ApiError.NoAccess || error is ApiError.SignedOut || error is ApiError.ServerReplaced) throw error
            feedError = error
        }
        val pending = store.read(::pendingCount)
        // Counted too when made since: Remove when finished goes by a copy
        // that holds what was sent.
        val sent = sendJournal()
        feedError?.let { throw it }
        // A Read-through delete that got its id from that pull goes now,
        // with the changes waiting behind it, rather than next sync, and so
        // on while each pull lets more go.
        var released = (pending > 0 || sent) && pullFeedAndConfirm()
        var rounds = 0
        while (released && rounds++ < 5) {
            sendJournal()
            released = pullFeedAndConfirm()
        }
        // Downloaded CBZs the feed left the pages out of, or whose File was
        // replaced. One that fails is tried again next sync.
        pageLists?.fetchMissing()
        // Stats that fail to come keep the copy, which still counts this
        // device's reading on top; the rest of the sync stands.
        try {
            fetchStats()
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("reading stats not fetched: ${describe(error)}")
        }
    }

    /**
     * Asks the next sync to fetch Reading Stats for year too, which a screen
     * shows but the device has no copy of. It's fetched in the sync rather
     * than beside it, so it never runs while the journal is sent and counts a
     * session the copy then counts again.
     */
    fun want(year: Long) {
        wantedYears += year
    }

    /**
     * Pulls the feed, then stops laying the changes the server took in before
     * it began over the synced copy, which now holds them. It returns whether
     * a Read-through delete got the id it waited for, or went
     * ([settlePendingDeletes]).
     */
    private suspend fun pullFeedAndConfirm(): Boolean {
        val began = nowSeconds()
        // A pull another sync overtook leaves confirming to that one.
        return pullFeed() && store.feedCaughtUp(began)
    }

    /**
     * Fetches Reading Stats again for every range kept, and all time and this
     * year always, so they count what the journal just sent (ADR 0024).
     */
    suspend fun fetchStats() {
        val ranges = store.statsRanges().toMutableSet<Long?>()
        ranges += null
        ranges += synchronized(wantedYears) { wantedYears.toList() }
        for (year in ranges.sortedBy { it ?: 0 }) fetchStats(year)
        // This year as the server dates reading, in the zone the copies just
        // fetched name, so even the first sync has the year the Overview
        // opens on.
        val year = thisYear()
        if (year !in ranges) fetchStats(year)
        refreshCalendar()
        store.statsCaughtUp()
    }

    private suspend fun fetchStats(year: Long?) {
        val began = nowSeconds()
        val stats = client.stats(year)
        coroutineContext.ensureActive()
        store.saveStats(stats, year, began)
        if (year != null) wantedYears -= year
    }

    /**
     * Fetches every copy of Reading Stats' Calendar again once this device
     * sent changes that can alter it (markCalendarStale), one request a copy,
     * so each counts what the server took in before statsCaughtUp stops
     * laying that over it. A copy the server refuses for good goes; one that
     * can't come now stays as it was, and holds back what it doesn't count,
     * until a later sync fetches it.
     */
    private suspend fun refreshCalendar() {
        val began = nowSeconds()
        var current = true
        for (key in store.calendarCopiesToRefresh()) {
            val fetchedAt = nowSeconds()
            try {
                when (key) {
                    is CalendarCacheKey.Heatmap -> {
                        val response = client.statsHeatmap(key.year)
                        coroutineContext.ensureActive()
                        store.saveCalendar(response, key, fetchedAt, viewed = false)
                    }
                    is CalendarCacheKey.Month -> {
                        val response = client.statsCalendar(key.year, key.month)
                        coroutineContext.ensureActive()
                        store.saveCalendar(response, key, fetchedAt, viewed = false)
                    }
                    is CalendarCacheKey.Day -> {
                        val response = client.statsDay(key.day)
                        coroutineContext.ensureActive()
                        store.saveCalendar(response, key, fetchedAt, viewed = false)
                    }
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                if (error is ApiError.Server && error.status in 400..499 && error.status != 429) {
                    log("reading calendar copy ${key.raw} dropped: ${describe(error)}")
                    store.deleteCalendar(key)
                } else {
                    log("reading calendar copy ${key.raw} kept, not fetched again: ${describe(error)}")
                    current = false
                }
            }
        }
        if (current) store.calendarRefreshed(began)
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
     * failure keeps the whole batch, to send again. It returns whether it
     * sent anything.
     */
    suspend fun sendJournal(): Boolean {
        var sent = false
        // Each round takes at least one event off the sendable list, so this
        // ends; the cap only guards against a server that answers oddly.
        repeat(50) {
            val listed = capabilities().sorted().joinToString(",")
            val rows = store.pendingJournal(listed, BATCH_SIZE)
            if (rows.isEmpty()) return sent
            // Noted first, so a sync that stops once the server has them
            // still leaves the calendar's copies to fetch again.
            store.markCalendarStale(rows)
            val response = try {
                client.journal(rows)
            } catch (failure: RequestNotSent) {
                // None of it reached the server, so a Start deleted before the
                // next sync can go with it unsent.
                store.unsend(rows)
                log("journal batch of ${rows.size} not sent: ${describe(failure.error)}")
                throw failure.error
            } catch (error: ApiError) {
                log("journal batch of ${rows.size} not sent: ${describe(error)}")
                throw error
            }
            // The answer's own capabilities are the ones it was judged by.
            store.applyJournalResults(response.results, rows, capabilities().sorted().joinToString(","))
            val byResult = response.results.groupingBy { it.result.raw }.eachCount()
            // The server's clock minus the device's, as the iOS app logs it,
            // for a change whose time looks wrong.
            log(
                "journal: sent ${rows.size}, " + byResult.entries.sortedBy { it.key }.joinToString(", ") { "${it.value} ${it.key}" } +
                    "; clock offset ${response.clockOffsetSeconds.toInt()} s",
            )
            for (result in response.results.filter { it.reason.isNotEmpty() }) {
                log("journal event ${result.result.raw}: ${result.reason}")
            }
            sent = true
        }
        return sent
    }

    /**
     * Pulls the feed to its end. A "start over" answer starts a fresh
     * download from the start, keeping the current copy on screen until it's
     * done. It stops, reporting false, when another sync moved the copy on
     * first.
     */
    private suspend fun pullFeed(): Boolean {
        val withoutPages = pageLists?.offered == true
        store.feedPagesLeftOut(withoutPages)
        store.startOverIfNeeded()
        // A copy fetched on another app protocol is fetched again, as when
        // the account moves up to one whose feed says more (ADR 0037).
        store.useFeedProtocol(client.speaks)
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
                return false
            }
            onProgress(progress.page(page.entries.size, page.remaining, page.hasMore))
            if (!page.hasMore) {
                if (fetched.access != null) fetchGained(withoutPages)
                return true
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
