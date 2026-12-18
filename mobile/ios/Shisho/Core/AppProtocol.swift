import Foundation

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
