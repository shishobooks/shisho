import Foundation
import os
import ShishoAPI

/// Syncs an account both ways: brings the copy of the catalog up to date
/// from the change feed (ADR 0023), every page after the stored cursor,
/// each applied in one transaction, and sends the journal of changes made
/// on the device (ADR 0024).
final class SyncEngine: Sendable {
    /// The most events one batch carries.
    static let batchSize = 200

    private let client: APIClient
    private let store: CatalogStore
    /// The capabilities the server listed last, which decide when events it
    /// didn't understand are sent again.
    private let capabilities: @Sendable () -> [String]
    /// This installation's Device, which tells its own places from others'.
    private let deviceID: String
    /// Years of Reading Stats a screen asked for that have no copy yet,
    /// fetched with the next sync's.
    private let wantedYears = OSAllocatedUnfairLock<Set<Int>>(initialState: [])
    /// Told how far a pull longer than a page has got after each page, and
    /// nil when it ends. Awaited, so what it's told arrives in order.
    private let onProgress: @MainActor @Sendable (FeedProgress?) -> Void
    /// Fetches the pages of downloaded CBZs, which the feed leaves out for
    /// a server that lists them apart.
    private let pageLists: PageLists?

    init(client: APIClient, store: CatalogStore, deviceID: String = "", capabilities: @escaping @Sendable () -> [String] = { [] },
         pageLists: PageLists? = nil, onProgress: @escaping @MainActor @Sendable (FeedProgress?) -> Void = { _ in }) {
        self.client = client
        self.store = store
        self.deviceID = deviceID
        self.capabilities = capabilities
        self.pageLists = pageLists
        self.onProgress = onProgress
    }

    /// Syncs until the feed has nothing more, sends the journal, then syncs
    /// again for what the journal changed. The feed comes first so another
    /// device's place is seen, and kept as an offer, before this device's
    /// moves replace it on the server. A "start over" answer starts a fresh
    /// download from the start, keeping the current copy on screen until
    /// it's done.
    func run() async throws {
        // A feed that fails doesn't keep the journal from being sent.
        var feedError: Error?
        do {
            try await pullFeedAndConfirm()
        } catch let error as APIError where error == .noAccess || error == .signedOut || error == .serverReplaced {
            // The server refused the account itself; the journal would be
            // refused too, and a failure sending it mustn't hide why.
            throw error
        } catch {
            feedError = error
        }
        let pending = try await store.pool.read(CatalogStore.pendingCount)
        // Counted too when made since: Remove when finished goes by a copy
        // that holds what was sent.
        let sent = try await sendJournal()
        if let feedError {
            throw feedError
        }
        // A Read-through delete that got its id from that pull goes now,
        // with the changes waiting behind it, rather than next sync, and so
        // on while each pull lets more go.
        var released = pending > 0 || sent ? try await pullFeedAndConfirm() : false
        for _ in 0..<5 where released {
            try await sendJournal()
            released = try await pullFeedAndConfirm()
        }
        // Downloaded CBZs the feed left the pages out of, or whose File was
        // replaced. One that fails is tried again next sync.
        await pageLists?.fetchMissing()
        // Stats that fail to come keep the copy, which still counts this
        // device's reading on top; the rest of the sync stands.
        do {
            try await fetchStats()
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            await Diagnostics.shared.log(.sync, "reading stats not fetched: \(Diagnostics.describe(error))")
        }
    }

    /// Asks the next sync to fetch Reading Stats for year too, which a
    /// screen shows but the device has no copy of. It's fetched in the sync
    /// rather than beside it, so it never runs while the journal is sent
    /// and counts a session the copy then counts again.
    func want(year: Int) {
        _ = wantedYears.withLock { $0.insert(year) }
    }

    /// Pulls the feed, then stops laying the changes the server took in
    /// before it began over the synced copy, which now holds them. It
    /// returns whether a Read-through delete got the id it waited for, or
    /// went (CatalogStore.settlePendingDeletes).
    @discardableResult
    private func pullFeedAndConfirm() async throws -> Bool {
        let began = Date()
        // A pull another sync overtook leaves confirming to that one.
        guard try await pullFeed() else { return false }
        return try store.feedCaughtUp(since: began)
    }

    /// Fetches Reading Stats again for every range kept, and all time and
    /// this year always, so they count what the journal just sent (ADR
    /// 0024).
    func fetchStats() async throws {
        var ranges = Set(try store.statsRanges())
        ranges.insert(nil)
        for year in wantedYears.withLock({ $0 }) { ranges.insert(year) }
        for year in ranges.sorted(by: { ($0 ?? 0) < ($1 ?? 0) }) {
            try await fetchStats(year: year)
        }
        // This year as the server dates reading, in the zone the copies
        // just fetched name, so even the first sync has the year the
        // Overview opens on.
        let thisYear = try store.thisYear()
        if !ranges.contains(thisYear) {
            try await fetchStats(year: thisYear)
        }
        try await refreshCalendar()
        try store.statsCaughtUp()
    }

    private func fetchStats(year: Int?) async throws {
        let began = Date()
        let stats = try await client.stats(year: year)
        try Task.checkCancellation()
        try store.saveStats(stats, year: year, fetchedAt: began)
        if let year { _ = wantedYears.withLock { $0.remove(year) } }
    }

    /// Fetches every copy of Reading Stats' Calendar again once this device
    /// sent changes that can alter it (markCalendarStale), one request a
    /// copy, so each counts what the server took in before statsCaughtUp
    /// stops laying that over it. A copy the server refuses for good goes;
    /// one that can't come now stays as it was, and holds back what it
    /// doesn't count, until a later sync fetches it.
    private func refreshCalendar() async throws {
        let began = Date()
        var current = true
        for key in try store.calendarCopiesToRefresh() {
            let fetchedAt = Date()
            do {
                switch key {
                case .heatmap(let year):
                    let response = try await client.statsHeatmap(year: year)
                    try Task.checkCancellation()
                    try store.saveCalendar(response, key: key, fetchedAt: fetchedAt, viewed: false)
                case .month(let year, let month):
                    let response = try await client.statsCalendar(year: year, month: month)
                    try Task.checkCancellation()
                    try store.saveCalendar(response, key: key, fetchedAt: fetchedAt, viewed: false)
                case .day(let day):
                    let response = try await client.statsDay(day: day)
                    try Task.checkCancellation()
                    try store.saveCalendar(response, key: key, fetchedAt: fetchedAt, zone: response.timeZone.isEmpty ? nil : response.timeZone, viewed: false)
                }
            } catch {
                if error is CancellationError || Task.isCancelled { throw CancellationError() }
                if case APIError.server(let status, _) = error, (400..<500).contains(status), status != 429 {
                    await Diagnostics.shared.log(.sync, "reading calendar copy \(key.raw) dropped: \(Diagnostics.describe(error))")
                    try store.deleteCalendar(key)
                } else {
                    await Diagnostics.shared.log(.sync, "reading calendar copy \(key.raw) kept, not fetched again: \(Diagnostics.describe(error))")
                    current = false
                }
            }
        }
        if current { try store.calendarRefreshed(before: began) }
    }

    /// Sends the journal now, as signing out does, asking the server first
    /// when it was last heard not to answer: it may be back with nothing
    /// having noticed yet, and requests fail at once until something asks.
    func sendJournalCheckingFirst() async throws {
        if !client.reachability.allowsRequests {
            _ = await client.checkServer()
        }
        try await sendJournal()
    }

    /// Sends the journal in batches until nothing sendable is left. Any
    /// failure keeps the whole batch, to send again. It returns whether it
    /// sent anything.
    @discardableResult
    func sendJournal() async throws -> Bool {
        var sent = false
        // Each round takes at least one event off the sendable list, so this
        // ends; the cap only guards against a server that answers oddly.
        for _ in 0..<50 {
            let listed = capabilities().sorted().joined(separator: ",")
            let rows = try store.pendingJournal(capabilities: listed, limit: SyncEngine.batchSize)
            guard !rows.isEmpty else { return sent }
            // Noted first, so a sync that stops once the server has them
            // still leaves the calendar's copies to fetch again.
            try store.markCalendarStale(rows)
            let response: Shishoapp.JournalResponse
            do {
                response = try await client.journal(rows)
            } catch let failure as RequestNotSent {
                // None of it reached the server, so a Start deleted before
                // the next sync can go with it unsent.
                try store.unsend(rows)
                await Diagnostics.shared.log(.sync, "journal batch of \(rows.count) not sent: \(Diagnostics.describe(failure.error))")
                throw failure.error
            } catch {
                await Diagnostics.shared.log(.sync, "journal batch of \(rows.count) not sent: \(Diagnostics.describe(error))")
                throw error
            }
            // The answer's own capabilities are the ones it was judged by.
            let judgedBy = capabilities().sorted().joined(separator: ",")
            try store.applyJournalResults(response.results, sent: rows, capabilities: judgedBy)
            await Diagnostics.shared.logJournal(response, sent: rows)
            sent = true
        }
        return sent
    }

    /// Pulls the feed to its end, reporting false when another sync moved
    /// the copy on first and this one stopped.
    @discardableResult
    private func pullFeed() async throws -> Bool {
        let withoutPages = pageLists?.offered == true
        try store.feedPagesLeftOut(withoutPages)
        try store.startOverIfNeeded()
        // A copy fetched on another app protocol is fetched again, as when
        // the account moves up to one whose feed says more (ADR 0037).
        try store.useFeedProtocol(client.speaks)
        var restarts = 0
        var progress = FeedProgressCounter()
        while true {
            let state = try store.syncState()
            let fetched = try await client.changes(cursor: state.cursor, expiredThrough: state.expiredThrough,
                                                   withoutPages: withoutPages)
            let page = fetched.response
            if page.startOver {
                restarts += 1
                // A server that keeps answering "start over" can't be synced
                // with; say so rather than look up to date.
                guard restarts <= 2 else {
                    throw APIError.server(status: 0, message: String(localized: "The server kept asking to download the library again. Try syncing later."))
                }
                try store.startOverIfNeeded(serverSaidSo: true, at: state.cursor)
                progress.startOver()
                continue
            }
            // Another sync moved the copy on while this one waited, so this
            // one's answer is stale.
            try Task.checkCancellation()
            guard try store.apply(page, after: state.cursor, ownDeviceID: deviceID, access: fetched.access) else {
                await onProgress(nil)
                return false
            }
            await onProgress(progress.page(entries: page.entries.count, remaining: page.remaining, hasMore: page.hasMore))
            // Every page's access counts: a Library lost and gained again
            // between two pages had its records skipped meanwhile.
            if let access = fetched.access {
                try store.reconcileAccess(access, fromFeed: true)
            }
            if !page.hasMore {
                if fetched.access != nil {
                    try await fetchGained(withoutPages: withoutPages)
                }
                return true
            }
        }
    }

    /// Fetches each Library and List the user gained whole, since their
    /// records are behind the cursor (ADR 0023). A fetch cut short goes on
    /// from where it got to next time.
    ///
    /// Each answer says what the user can access too, so a change seen
    /// meanwhile, such as a Library lost and gained again while a List was
    /// fetched, queues what it affects for another round.
    /// withoutPages is what the pull recorded asking the feed
    /// (`feedPagesLeftOut`), so a rollback finds every page left out.
    private func fetchGained(withoutPages: Bool) async throws {
        for _ in 0..<3 {
            let pending = try store.pendingAccess()
            guard !pending.libraries.isEmpty || !pending.lists.isEmpty else { return }
            for library in pending.libraries {
                var cursor = library.cursor
                while true {
                    let fetched: APIClient.FeedPage
                    do {
                        fetched = try await client.scopedChanges(libraryID: library.id, cursor: cursor,
                                                                 withoutPages: withoutPages)
                    } catch APIError.server(let status, _) where status == 404 {
                        // Lost again since; the next page's access drops it.
                        break
                    }
                    // A sync stopped meanwhile, as by switching accounts,
                    // writes nothing.
                    try Task.checkCancellation()
                    try store.applyScoped(fetched.response, libraryID: library.id, ownDeviceID: deviceID)
                    if let access = fetched.access {
                        try store.reconcileAccess(access)
                    }
                    await Diagnostics.shared.log(.sync, "fetched \(fetched.response.entries.count) records of a Library gained")
                    guard fetched.response.hasMore else { break }
                    cursor = fetched.response.cursor
                }
            }
            for listID in pending.lists {
                let fetched: APIClient.FeedPage
                do {
                    fetched = try await client.scopedChanges(listID: listID, cursor: 0)
                } catch APIError.server(let status, _) where status == 404 {
                    continue
                }
                try Task.checkCancellation()
                try store.applyScoped(fetched.response, listID: listID, ownDeviceID: deviceID)
                if let access = fetched.access {
                    try store.reconcileAccess(access)
                }
            }
        }
    }
}
