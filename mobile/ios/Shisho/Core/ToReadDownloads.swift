import Foundation

/// Downloading the top of To Read: the first few Books on it download, so
/// what's next is on the device before it's needed. A Book downloads each
/// time it comes into the top: one whose Download the user removed isn't
/// downloaded again while it stays there, and nothing is removed when a
/// Book moves down or the count goes down.
enum ToReadDownloads {
    struct Plan: Equatable {
        /// The Books to download now, in their order on To Read.
        let download: [Int]
        /// The Books in the top now, downloaded since they came into it, to
        /// remember for next time.
        let handled: Set<Int>
    }

    /// What to download for To Read, in its order, with the top count Books
    /// wanted, given the Books handled before. A count of 0 is off.
    static func plan(toRead: [Int], count: Int, handled: Set<Int>) -> Plan {
        guard count > 0 else { return Plan(download: [], handled: []) }
        let top = toRead.prefix(count)
        // A Book that left the top is forgotten, so it downloads again when
        // it comes back.
        return Plan(download: top.filter { !handled.contains($0) }, handled: Set(top))
    }

    /// The Books to remember after a plan's downloads were queued, or
    /// couldn't be: then only those remembered before and still in the top,
    /// so the rest are tried again.
    static func remembered(previous: Set<Int>, plan: Plan, queued: Bool) -> Set<Int> {
        queued ? plan.handled : previous.intersection(plan.handled)
    }
}

/// Downloading what's being read: the File each Book on Currently Reading
/// goes on in, the one Home's card opens, downloads unless it's on the
/// device already. Only that File, since it's the one being read, where To
/// Read downloads every File of a Book. A File downloads each time it
/// becomes the one its Book is read in: one whose Download the user removed
/// isn't downloaded again while it stays that.
enum CurrentlyReadingDownloads {
    /// What to download for the Files being read, given the Files handled
    /// before. One no longer being read, as when its Book is finished or
    /// read in another File, is forgotten, so it downloads again if it's
    /// read again.
    static func plan(files: [Int], handled: Set<Int>) -> ToReadDownloads.Plan {
        ToReadDownloads.plan(toRead: files, count: files.count, handled: handled)
    }
}
