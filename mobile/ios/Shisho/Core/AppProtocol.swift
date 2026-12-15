import Foundation
import GRDB

/// Which Device surface protocol the app speaks to each server (ADR 0020,
/// ADR 0037). Each account keeps the range its server accepts, read from the
/// server info, and speaks the highest protocol both accept, so one server
/// that hasn't upgraded holds back only its own account.
enum AppProtocol {
    /// The protocols this version speaks.
    static let supported: ClosedRange<Int> = 1...2

    /// What released apps before protocol 2 speak, and what an account
    /// whose server hasn't said what it accepts speaks until it does.
    static let first = 1

    /// The first protocol whose feed lists a File's Tracks, and sends Files
    /// of several Tracks at all (ADR 0037).
    static let tracks = 2

    /// The capabilities protocol 1 lists that protocol 2 folds into its
    /// baseline, as every protocol bump does (ADR 0020): a server lists them
    /// only to an app speaking protocol 1.
    static let foldedIntoTracks = [PageLists.capability, CatalogStore.journalOutcomes]

    /// How long a server's accepted range is trusted before it's asked
    /// again, so a server that upgraded without changing what it lists is
    /// noticed.
    static let recheckAfter: TimeInterval = 60 * 60

    /// The protocol to speak to a server that accepts serverMin through
    /// serverMax: the highest both sides accept. An account that doesn't
    /// know its server's range yet speaks protocol 1, as released apps did.
    /// With none in common it speaks its newest, and the server's 426 says
    /// which side is too old.
    static func choose(serverMin: Int?, serverMax: Int?) -> Int {
        guard let serverMin, let serverMax else { return first }
        let low = max(serverMin, supported.lowerBound)
        let high = min(serverMax, supported.upperBound)
        return low <= high ? high : supported.upperBound
    }

    /// What a server offers an app speaking protocol, from the list it sent
    /// for that protocol: from protocol 2 on, what protocol 1 listed is part
    /// of the baseline, so it's offered without being listed.
    static func capabilities(_ listed: [String], protocol appProtocol: Int) -> [String] {
        guard appProtocol >= tracks else { return listed }
        return foldedIntoTracks.filter { !listed.contains($0) } + listed
    }
}

extension CatalogStore {
    /// Which protocol the catalog copy was fetched under. A protocol 1 feed
    /// leaves Files of several Tracks out of their Books (ADR 0037), so
    /// once the account speaks another protocol, the copy downloads again
    /// from the start, keeping the copy on screen until it's done. Downloads,
    /// places, and the journal stay as they are.
    static func addFeedProtocol(_ db: Database) throws {
        try db.alter(table: "sync_state") { t in
            t.add(column: "feed_protocol", .integer).notNull().defaults(to: AppProtocol.first)
        }
    }

    /// Notes that the feed is now asked for under appProtocol, and downloads
    /// the copy again from the start when it was fetched under another.
    /// Returns whether it starts over. A copy with nothing fetched yet has
    /// nothing to fetch again.
    @discardableResult
    func useFeedProtocol(_ appProtocol: Int) throws -> Bool {
        try pool.write { db in
            let was = try Int.fetchOne(db, sql: "SELECT feed_protocol FROM sync_state WHERE id = 1") ?? AppProtocol.first
            guard was != appProtocol else { return false }
            let state = try CatalogStore.syncState(db)
            if state.cursor > 0 {
                try CatalogStore.startOver(db)
            }
            try db.execute(sql: "UPDATE sync_state SET feed_protocol = ? WHERE id = 1", arguments: [appProtocol])
            return state.cursor > 0
        }
    }
}
