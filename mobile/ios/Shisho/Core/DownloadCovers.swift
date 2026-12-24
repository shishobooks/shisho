import Foundation

/// Fetches the covers of the Books and Files the user downloads, so the
/// Downloads tab and the Books in it look the same offline. Other covers are
/// kept only once they're seen, or all of them when the user asks for that.
actor DownloadCovers {
    private let client: APIClient
    private let store: CatalogStore
    private let covers: CoverCache
    /// The size of a Book's cover in the grid, which the rest of the app
    /// shows offline in place of other sizes.
    private let gridSize: Int
    private var running = false
    private var again = false
    private var stopped = false

    init(client: APIClient, store: CatalogStore, covers: CoverCache, gridSize: Int) {
        self.client = client
        self.store = store
        self.covers = covers
        self.gridSize = gridSize
    }

    /// Fetches each cover of what's downloaded or on its way that isn't on
    /// the device, whatever the network: they're small, and load on any as
    /// they're seen. One that can't be fetched now is tried at the next
    /// call, as after the next sync, and doesn't hold up the rest; only
    /// losing the server stops it. Asked while a run is under way, it runs
    /// once more after it rather than alongside it.
    func fetchMissing() async {
        again = true
        guard !running else { return }
        running = true
        defer { running = false }
        while again, !stopped {
            again = false
            await fetchEach()
        }
    }

    private func fetchEach() async {
        guard let wanted = try? await store.pool.read(CatalogStore.downloadCovers) else { return }
        for cover in wanted {
            let size = cover.owner.sizeAhead(gridSize: gridSize)
            guard !covers.isKept(cover.owner, version: cover.version, size: size) else { continue }
            guard !stopped else { return }
            _ = await covers.image(cover.owner, version: cover.version, size: size)
            if !covers.isKept(cover.owner, version: cover.version, size: size), !client.reachability.allowsRequests,
               await !client.checkServer() { return }
        }
    }

    /// Another account takes over: nothing more is fetched for this one.
    func stop() {
        stopped = true
    }
}
