import Foundation

/// When the app syncs while a reader or the player is open in front
/// (#997). Nothing pushes a place from another device to the app, and an
/// e-reader takes several seconds from sleep until its place reaches the
/// server, so a book opened right after misses it. Syncing on this schedule
/// brings it, and the reader's or player's offer shows it without jumping.
enum OpenBookSyncRules {
    /// The first sync after opening, long enough for an e-reader just put
    /// down to have sent its place.
    static let first: TimeInterval = 30
    /// Then one this often.
    static let every: TimeInterval = 120

    /// When the next sync is due after now, or nil for none. openedAt is
    /// when a reader or the player opened, or when the app came back in
    /// front with one open; nil when none is. A wake that's late, as after
    /// the phone was busy, catches up with one sync, not one for each missed.
    static func nextSync(openedAt: Date?, foreground: Bool, after now: Date) -> Date? {
        guard let openedAt, foreground else { return nil }
        let elapsed = now.timeIntervalSince(openedAt)
        guard elapsed >= first else { return openedAt.addingTimeInterval(first) }
        let done = ((elapsed - first) / every).rounded(.down)
        return openedAt.addingTimeInterval(first + (done + 1) * every)
    }
}
