/// How far a pull of the change feed has got: the entries applied, out of
/// those plus the ones the server says remain.
struct FeedProgress: Equatable, Sendable {
    let done: Int
    let total: Int

    /// How far through, 0 to 1.
    var fraction: Double {
        guard total > 0 else { return 0 }
        return min(1, Double(done) / Double(total))
    }
}

/// Counts one pull's pages into progress worth showing. Only a pull longer
/// than a page shows any, so the syncs that fit on one page, as most do,
/// never flash a bar; the first download after signing in, and one started
/// over, do.
struct FeedProgressCounter: Sendable {
    private var applied = 0

    /// Counts a page applied, returning the progress to show, or nil once
    /// the pull is at its end or the server doesn't say what remains.
    mutating func page(entries: Int, remaining: Int?, hasMore: Bool) -> FeedProgress? {
        applied += entries
        guard hasMore, let remaining else { return nil }
        return FeedProgress(done: applied, total: applied + remaining)
    }

    /// The server asked to download again from the start.
    mutating func startOver() {
        applied = 0
    }
}
