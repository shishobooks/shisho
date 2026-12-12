import Foundation

/// Fetches the pages of the CBZs the user downloads, from a server that
/// lists them apart from the feed (`page_lists`), so the reader can open a
/// downloaded copy offline. The feed then leaves them out, and a sync never
/// has the server open every archive in a library of comics. A server
/// without it sends them in the feed, which the reader uses instead.
final class PageLists: Sendable {
    static let capability = "page_lists"

    private let client: APIClient
    private let store: CatalogStore
    private let capabilities: @Sendable () -> [String]

    init(client: APIClient, store: CatalogStore, capabilities: @escaping @Sendable () -> [String]) {
        self.client = client
        self.store = store
        self.capabilities = capabilities
    }

    /// The server lists CBZs' pages apart from the feed.
    var offered: Bool { capabilities().contains(Self.capability) }

    /// Fetches the list of each CBZ downloaded or on its way that has none
    /// for its copy. One that can't be fetched now, such as a File the
    /// server can't read, is tried at the next call, as after the next sync,
    /// and doesn't hold up the rest; only losing the server stops it. A File
    /// that timed out marks the server unreachable, so it's asked whether
    /// it's still there before giving up on the rest.
    func fetchMissing() async {
        guard offered, let wants = try? await store.pool.read(CatalogStore.filesNeedingPageLists) else { return }
        for want in wants {
            if await !fetch(want), !client.reachability.allowsRequests, await !client.checkServer() { return }
        }
    }

    /// Whether fileID is waiting for its list from a server that lists them,
    /// as opposed to having one, if empty.
    func needs(fileID: Int) async -> Bool {
        guard offered, let wants = try? await store.pool.read(CatalogStore.filesNeedingPageLists) else { return false }
        return wants.contains { $0.fileID == fileID }
    }

    /// Fetches fileID's list now when it needs one, as opening it does.
    func ensure(fileID: Int) async {
        guard offered, let wants = try? await store.pool.read(CatalogStore.filesNeedingPageLists),
              let want = wants.first(where: { $0.fileID == fileID })
        else { return }
        _ = await fetch(want)
    }

    /// Fetches and keeps one list, and whether it could.
    private func fetch(_ want: PageListWant) async -> Bool {
        do {
            let pages = try await client.pageList(fileID: want.fileID)
            try store.savePageList(fileID: want.fileID, sizeBytes: want.sizeBytes, pages: pages)
            return true
        } catch {
            await Diagnostics.shared.log(.downloads, "file \(want.fileID): pages not fetched: \(Diagnostics.describe(error))")
            return false
        }
    }
}
