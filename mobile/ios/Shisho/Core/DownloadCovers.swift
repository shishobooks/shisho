import Foundation

/// Fetches the covers of the Books and Files the user downloads, so the
/// Downloads tab and the Books in it look the same offline. Other covers are
/// kept only once they're seen, or all of them when the user asks for that.
actor DownloadCovers {
    private struct Cover: Hashable {
        let owner: CoverCache.Owner
        let version: String
    }

    private let client: APIClient
    private let store: CatalogStore
    private let covers: CoverCache
    /// The size of a Book's cover in the grid, which the rest of the app
    /// shows offline in place of other sizes.
    private let gridSize: Int
    private let now: @Sendable () -> Date
    private var run: Task<Void, Never>?
    /// Asked during a run, which starts over.
    private(set) var again = false
    private var stopped = false
    /// The covers a server that could be reached didn't give, and when each
    /// is asked for again.
    private var failures: [Cover: (count: Int, retryAt: Date)] = [:]

    init(client: APIClient, store: CatalogStore, covers: CoverCache, gridSize: Int, now: @escaping @Sendable () -> Date = { Date() }) {
        self.client = client
        self.store = store
        self.covers = covers
        self.gridSize = gridSize
        self.now = now
    }

    /// Fetches the cover of each Download that isn't on the device, whatever
    /// the network: they're small, and load on any as they're seen. One that
    /// can't be fetched now is tried at a later call, as after the next sync,
    /// and doesn't hold up the rest; only losing the server stops it. Asked
    /// while a run is under way, the run starts over from the newest
    /// Download rather than another going alongside it, and both callers
    /// wait for it.
    func fetchMissing() async {
        guard !stopped else { return }
        again = true
        if run == nil {
            run = Task { await fetchUntilCaughtUp() }
        }
        await run?.value
    }

    private func fetchUntilCaughtUp() async {
        while again, !stopped {
            again = false
            await fetchEach()
        }
        run = nil
    }

    private func fetchEach() async {
        guard let wanted = try? await store.pool.read(CatalogStore.downloadCovers) else { return }
        for (owner, version) in wanted {
            let size = owner.sizeAhead(gridSize: gridSize)
            let cover = Cover(owner: owner, version: version)
            guard !covers.isKept(owner, version: version, size: size), failures[cover].map({ $0.retryAt <= now() }) ?? true else { continue }
            // What was just asked for comes before the rest of these.
            guard !stopped, !again else { return }
            // Last heard not to answer, a request fails without being sent,
            // which says nothing of the cover, so the server is asked first.
            if !client.reachability.allowsRequests, await !client.checkServer() { return }
            await covers.keep(owner, version: version, size: size)
            guard !stopped else { return }
            if covers.isKept(owner, version: version, size: size) {
                failures[cover] = nil
                continue
            }
            // A cover that timed out marks the server unreachable, so it's
            // asked whether it's still there before giving up on the rest.
            if !client.reachability.allowsRequests, await !client.checkServer() { return }
            // It is, and finding it back syncs, which calls this again: a
            // cover that times out every time would have the app syncing
            // without end, so each try waits longer than the last.
            let count = (failures[cover]?.count ?? 0) + 1
            failures[cover] = (count, now().addingTimeInterval(Double(count * count) * 60))
        }
    }

    /// Another account takes over: nothing more is fetched for this one, and
    /// a cover on its way isn't kept, since the account's folders may be
    /// about to go.
    func stop() {
        stopped = true
        run?.cancel()
    }
}
