import Foundation
import GRDB
import Observation
import os
import UIKit

/// The network a Download would use, as `DownloadRules` weighs it.
enum DownloadNetwork: Equatable, Sendable {
    case offline
    case wifi
    /// Cellular, or any network iOS calls expensive or constrained, such as
    /// a personal hotspot or Low Data Mode.
    case cellular
}

/// What a File's Download is doing, as its button and the Downloads tab say.
enum DownloadStatus: Equatable, Sendable {
    case notDownloaded
    /// Queued, and waiting for why.
    case waiting(DownloadRules.Wait)
    /// Transferring, with how far it's got from 0 to 1, or nil before the
    /// size is known.
    case running(Double?)
    /// Queued, and paused by the user until resumed, with how far it had
    /// got, or nil when that isn't known.
    case paused(Double?)
    case downloaded
    case failed(String)

    /// Paused by the user, however far it had got.
    var isPaused: Bool {
        if case .paused = self { true } else { false }
    }

    /// Queued, whether waiting, transferring or paused.
    var isOnItsWay: Bool {
        switch self {
        case .waiting, .running, .paused: true
        default: false
        }
    }

    /// How far it has got from 0 to 1, transferring or paused, or nil when
    /// that isn't known.
    var fraction: Double? {
        switch self {
        case .running(let fraction), .paused(let fraction): fraction
        default: nil
        }
    }
}

/// When Downloads may transfer, as pure rules.
enum DownloadRules {
    enum Wait: Equatable, Sendable {
        /// Wi-Fi only is on and the device isn't on Wi-Fi.
        case wifi
        /// No network at all.
        case connection
        /// About to start.
        case turn
    }

    /// Whether the reader waits for a File's transfer in the background
    /// rather than download it itself: only one that can move now, since
    /// the reader downloads on any network, Wi-Fi only or not.
    static func joinsTransfer(running: Bool, wait: Wait?) -> Bool {
        running && wait == nil
    }

    /// How many transfers iOS runs at once to a server
    /// (`APIClient.backgroundSession`).
    static let maxTransfers = 2

    /// The transfers to hand iOS now, from those still to start by File in
    /// the order asked for, each saying whether the File has one running,
    /// with how many are running in all. With the
    /// app in front, only as many as run at once: iOS starts any beyond
    /// them when it chooses, which on a device can be long after a place
    /// frees, while the next one started here goes at once. Each File gets
    /// one before any gets a second. Away from the screen, every one, so
    /// iOS carries them all on with the app suspended.
    static func starts<Key>(_ files: [(keys: [Key], running: Bool)], running: Int, inFront: Bool) -> [Key] {
        guard inFront else { return files.flatMap(\.keys) }
        var places = max(0, maxTransfers - running)
        var taken = files.map { _ in 0 }
        for (index, file) in files.enumerated() where places > 0 && !file.running && !file.keys.isEmpty {
            taken[index] = 1
            places -= 1
        }
        for (index, file) in files.enumerated() where places > 0 {
            let more = min(places, file.keys.count - taken[index])
            taken[index] += more
            places -= more
        }
        return zip(files, taken).flatMap { file, count in file.keys.prefix(count) }
    }

    /// Why queued Downloads can't transfer now, or nil when they can.
    static func wait(wifiOnly: Bool, network: DownloadNetwork) -> Wait? {
        switch network {
        case .offline: .connection
        case .cellular where wifiOnly: .wifi
        default: nil
        }
    }

    /// A row's status, given what's running and how far each has got. A
    /// transfer iOS holds until there's a network it may use is waiting,
    /// not running. One pausing was just paused here, before its row says
    /// so, with progress how far it had got: its transfer has stopped by
    /// then, which would read as waiting its turn.
    static func status(_ row: DownloadRow?, running: Bool, progress: Double?, wait: Wait?, pausing: Bool = false) -> DownloadStatus {
        guard let row else { return .notDownloaded }
        switch row.state {
        case .done: return .downloaded
        case .failed: return .failed(row.error ?? String(localized: "Try again."))
        case .queued:
            if row.paused { return .paused(row.pausedFraction) }
            if pausing { return .paused(progress) }
            if let wait { return .waiting(wait) }
            return running ? .running(progress) : .waiting(.turn)
        }
    }

    /// Which of the account's addresses a transfer goes to.
    enum TransferAddress: Equatable, Sendable {
        case inUse
        /// Another the account lists, which may have stopped answering.
        case listed(URL)
        /// One the account no longer lists.
        case unlisted
    }

    /// Which address a transfer to url goes to: the one whose path it's
    /// under most closely, so one at a path on another's host is told apart
    /// from it.
    static func transferAddress(_ url: URL, inUse: URL, listed: [URL]) -> TransferAddress {
        let address = (listed + [inUse]).filter { APIClient.url(url, isAt: $0) }.max { $0.path().count < $1.path().count }
        guard let address else { return .unlisted }
        return address == inUse ? .inUse : .listed(address)
    }

    /// Why a transfer at another of the account's addresses moves to the one
    /// in use, or nil when it stays there: at once when another server
    /// answers at its address, and otherwise only when its address didn't
    /// answer as the account's server and no bytes came, counting while it
    /// was asked, so a slow answer never moves one getting through. answer
    /// is nil when the address wasn't asked.
    static func leaves(answer: ServerAddresses.Answer?, bytesCame: Bool) -> String? {
        switch answer {
        case .other: "another server answered at its address"
        // Spelled out: a bare .none would be the Optional's, no answer.
        case .some(ServerAddresses.Answer.none) where !bytesCame: "its address stopped answering and nothing came"
        default: nil
        }
    }

    /// Whether a server's answer is worth trying again later, as while a
    /// reverse proxy waits for Shisho to restart, rather than a refusal.
    static func retries(_ error: APIError) -> Bool {
        switch error {
        // The server turned the app's protocol away: the next sync finds the
        // one that fits (`AppModel.checkProtocol`), and the transfer tries
        // again with it.
        case .unreachable, .localNetworkDenied, .appTooOld, .serverTooOld: true
        case .server(let status, _): status >= 500 || status == 408 || status == 429
        default: false
        }
    }

    /// Whether a transfer failed because the catalog's Tracks are out of
    /// date: the server has no Track by its id, as after a Scan found its
    /// Book's folder renamed, or sent other bytes than asked for, as a zip of
    /// the Tracks a File has gained since the last sync. A sync brings them
    /// as they are, and it tries again.
    static func catalogStale(_ key: TransferKey, _ error: Error) -> Bool {
        if error is DownloadCopies.StaleTracks { return true }
        if key.track != nil, case .server(404, _)? = error as? APIError { return true }
        return false
    }
}

/// Which transfer is each File's own, or each of its Tracks' (`TransferKey`).
/// An event from a transfer that was replaced, as by removing a Download and
/// downloading it again before the first one's end arrives, never changes
/// the one that replaced it.
struct Transfers<Key: Hashable, ID: Hashable> {
    /// How a transfer's end relates to its File.
    enum Ending: Equatable {
        /// The File's running transfer.
        case current
        /// One stopped on purpose, to carry on later.
        case paused
        /// One with nothing running for its File, as when iOS ended it
        /// because the app was force-quit and says so at the next launch.
        case orphan
        /// One replaced by the File's running transfer.
        case stale
    }

    private var running: [Key: ID] = [:]
    private var pausing: [ID: Key] = [:]

    var runningKeys: [Key] { Array(running.keys) }

    mutating func started(key: Key, id: ID) {
        running[key] = id
    }

    func isCurrent(key: Key, id: ID) -> Bool {
        running[key] == id
    }

    func id(key: Key) -> ID? {
        running[key]
    }

    /// Running, or stopped on purpose and not ended yet: either way, not to
    /// be started again.
    func busy(key: Key) -> Bool {
        busy { $0 == key }
    }

    /// Whether any key matching it is running or stopping.
    func busy(where matches: (Key) -> Bool) -> Bool {
        running.keys.contains(where: matches) || pausing.values.contains(where: matches)
    }

    /// Forgets the transfer, to cancel it for good.
    mutating func drop(key: Key) -> ID? {
        running.removeValue(forKey: key)
    }

    /// Stops the transfer, to carry on once its end arrives.
    mutating func pause(key: Key) -> ID? {
        guard let id = running.removeValue(forKey: key) else { return nil }
        pausing[id] = key
        return id
    }

    mutating func ended(key: Key, id: ID) -> Ending {
        if pausing.removeValue(forKey: id) != nil { return .paused }
        if running[key] == id {
            running[key] = nil
            return .current
        }
        return running[key] == nil ? .orphan : .stale
    }
}

/// What one background transfer fetches: a whole File, or one of a
/// multi-Track File's Tracks, by its name in the Download (`TrackList.name`),
/// never its id, which a Scan can change meanwhile. Kept in the task's
/// description, which lasts across launches, and names what it carries on
/// from (`DownloadResume`).
struct TransferKey: Hashable, Sendable {
    let fileID: Int
    let track: String?

    init(fileID: Int, track: String? = nil) {
        self.fileID = fileID
        self.track = track
    }

    init?(tag: String?) {
        guard let tag else { return nil }
        let parts = tag.split(separator: " ", maxSplits: 1)
        guard let first = parts.first, let fileID = Int(first) else { return nil }
        self.init(fileID: fileID, track: parts.count > 1 ? String(parts[1]) : nil)
    }

    var tag: String { track.map { "\(fileID) \($0)" } ?? String(fileID) }

    /// The Track's size, from its name.
    var trackSize: Int? { track.flatMap(TrackList.parse)?.sizeBytes }
}

/// One transfer, by its session and its task's identifier there, which
/// stay the same for the task's life, across launches too. A task object's
/// address can be reused once it's freed, while its last event is still on
/// its way.
struct TransferID: Hashable, Sendable {
    let session: String
    let task: Int

    init(_ task: URLSessionTask, in session: URLSession) {
        self.session = session.configuration.identifier ?? ""
        self.task = task.taskIdentifier
    }
}

/// The Download settings, for every account on this installation. Each is
/// off until the user turns it on.
enum DownloadSettings {
    private static let wifiOnlyKey = "downloads.wifiOnly"
    private static let removeWhenFinishedKey = "downloads.removeWhenFinished"
    private static let removeWhenFinishedSinceKey = "downloads.removeWhenFinishedSince"
    private static let toReadCountKey = "downloads.toReadCount"
    private static let currentlyReadingKey = "downloads.currentlyReading"

    /// The most Books from the top of To Read that download by themselves.
    static let toReadCountRange = 1...20

    /// How many Books from the top of To Read download by themselves, or 0
    /// for none (`ToReadDownloads`).
    static var toReadCount: Int {
        get { UserDefaults.standard.integer(forKey: toReadCountKey) }
        set { UserDefaults.standard.set(newValue, forKey: toReadCountKey) }
    }

    /// Whether the File each Book on Currently Reading is read in downloads
    /// by itself (`CurrentlyReadingDownloads`).
    static var currentlyReading: Bool {
        get { UserDefaults.standard.bool(forKey: currentlyReadingKey) }
        set { UserDefaults.standard.set(newValue, forKey: currentlyReadingKey) }
    }

    static var wifiOnly: Bool {
        get { UserDefaults.standard.bool(forKey: wifiOnlyKey) }
        set { UserDefaults.standard.set(newValue, forKey: wifiOnlyKey) }
    }

    static var removeWhenFinished: Bool {
        get { UserDefaults.standard.bool(forKey: removeWhenFinishedKey) }
        set { UserDefaults.standard.set(newValue, forKey: removeWhenFinishedKey) }
    }

    /// When Remove when finished was last turned on, so turning it on
    /// removes nothing finished before then. 0 when it was turned on before
    /// this was kept.
    static var removeWhenFinishedSince: Double {
        get { UserDefaults.standard.double(forKey: removeWhenFinishedSinceKey) }
        set { UserDefaults.standard.set(newValue, forKey: removeWhenFinishedSinceKey) }
    }
}

/// One account's Downloads (ADR 0022): Original Files kept on the device
/// until removed, so audiobooks play and ebooks open offline.
///
/// Transfers run in background URLSessions, so they go on outside the app,
/// carry on from where they stopped after an interruption, and are found
/// again after a relaunch. There are two: one that may use any network, and
/// one iOS keeps off cellular, so Wi-Fi only holds while the app is
/// suspended. The account's database says what's wanted and what's done;
/// how far a running transfer has got is kept here. Files, and what an
/// interrupted transfer carries on from, live in the account's folder in
/// Application Support, which iOS never clears, excluded from iCloud
/// backup, since each can be downloaded again.
@MainActor
@Observable
final class DownloadManager {
    /// How far each running transfer has got, from 0 to 1, by File.
    private(set) var progress: [Int: Double] = [:]
    /// The Files transferring now.
    private(set) var running: Set<Int> = []
    /// Files paused here, with how far each had got, so one reads as
    /// paused before its row, which a screen sees a moment later, says so.
    private var pausing: [Int: Double?] = [:]
    var wifiOnly = DownloadSettings.wifiOnly {
        didSet {
            guard wifiOnly != oldValue else { return }
            DownloadSettings.wifiOnly = wifiOnly
            moveToPolicySession()
        }
    }
    var removeWhenFinished = DownloadSettings.removeWhenFinished {
        didSet {
            guard removeWhenFinished != oldValue else { return }
            DownloadSettings.removeWhenFinished = removeWhenFinished
            if removeWhenFinished { DownloadSettings.removeWhenFinishedSince = Date().timeIntervalSince1970 }
        }
    }
    /// How many Books from the top of To Read download by themselves, or 0
    /// for none.
    var toReadCount = DownloadSettings.toReadCount {
        didSet {
            guard toReadCount != oldValue else { return }
            DownloadSettings.toReadCount = toReadCount
            watchToRead()
        }
    }
    /// Follows To Read while its top downloads by itself.
    @ObservationIgnored private var toReadWatch: Task<Void, Never>?
    /// Whether the Files Currently Reading's Books are read in download by
    /// themselves.
    var currentlyReading = DownloadSettings.currentlyReading {
        didSet {
            guard currentlyReading != oldValue else { return }
            DownloadSettings.currentlyReading = currentlyReading
            watchCurrentlyReading()
        }
    }
    /// Follows Currently Reading while its Files download by themselves.
    @ObservationIgnored private var currentlyReadingWatch: Task<Void, Never>?
    private(set) var network: DownloadNetwork = .wifi

    /// Why queued Downloads aren't transferring, or nil when they may.
    var wait: DownloadRules.Wait? { DownloadRules.wait(wifiOnly: wifiOnly, network: network) }

    nonisolated let folder: URL
    /// Each File's copy in the folder, put there and taken away one at a
    /// time with the transfers' delegate.
    nonisolated let copies: DownloadCopies
    @ObservationIgnored nonisolated private let store: CatalogStore
    @ObservationIgnored private let client: APIClient
    @ObservationIgnored private let accountID: String
    /// A finished Book's Downloads stayed because it was open in the reader
    /// (`removeFinished`), so they go at a sync after it closes.
    @ObservationIgnored private(set) var waitingForReader = false
    /// The session for any network, under false, and the one kept off
    /// cellular, under true.
    @ObservationIgnored private var sessions: [Bool: URLSession] = [:]
    /// Both sessions' transfers from before this launch have been found,
    /// so a File isn't started twice.
    @ObservationIgnored private var attached = false
    @ObservationIgnored private var foundTasks: [Bool: [URLSessionDownloadTask]] = [:]
    /// Events that arrived before then, handled once it's done.
    @ObservationIgnored private var early: [DownloadSessionDelegate.Event] = []
    @ObservationIgnored private var transfers = Transfers<TransferKey, TransferID>()
    @ObservationIgnored private var tasks: [TransferID: URLSessionDownloadTask] = [:]
    /// Which session each transfer is in: true for the one kept off
    /// cellular.
    @ObservationIgnored private var keptOffCellular: [TransferID: Bool] = [:]
    /// Transfers carried on from what an earlier one left, which start over
    /// if the server turns them down.
    @ObservationIgnored private var resumed: Set<TransferID> = []
    /// When each transfer this launch started began, so a late stop's resume
    /// data replaces only one that has barely started.
    @ObservationIgnored private var startedAt: [TransferID: Date] = [:]
    /// How far a File's transfer had got when it stopped other than by a
    /// pause, as on a network Wi-Fi only won't use, so a pause meanwhile
    /// still shows it. Forgotten as it starts over or the Download goes.
    @ObservationIgnored private var stoppedAt: [Int: Double] = [:]
    /// How far each running transfer of a Track has got, from 0 to 1.
    @ObservationIgnored private var trackFractions: [TransferKey: Double] = [:]
    /// For each File of several Tracks on its way, the bytes of its Tracks
    /// already on the device and of all of them, so its progress counts
    /// every Track.
    @ObservationIgnored private var gathered: [Int: DownloadCopies.Gathered] = [:]
    private static let freshTransfer: TimeInterval = 10
    /// How often transfers at an address other than the one in use are
    /// checked for bytes (`leaveSilentAddresses`), at first, and at most
    /// while one there gets nothing but its address answers.
    private static let silence: Duration = .seconds(10)
    private static let longestSilence: Duration = .seconds(80)
    /// Watches transfers at an address other than the one in use while
    /// there are any (`leaveSilentAddresses`).
    @ObservationIgnored private var addressWatch: Task<Void, Never>?
    /// Transfers that failed in a row without finishing, by File, so one
    /// that keeps failing stops being tried.
    @ObservationIgnored private var failures: [Int: Int] = [:]
    @ObservationIgnored private var retry: Task<Void, Never>?
    /// When a File that stopped may be tried again, so nothing that asks
    /// the queue to go on cuts its wait short.
    @ObservationIgnored private var notBefore: [Int: Date] = [:]
    /// Files with a transfer that failed since their transfers last
    /// started, whose round of tries is counted.
    @ObservationIgnored private var failedThisRound: Set<Int> = []
    /// Transfers paused on purpose whose resume data hasn't been kept yet,
    /// so they aren't started over meanwhile.
    @ObservationIgnored private var awaitingResume: Set<TransferKey> = []
    /// Background launches waiting for their session's events, by session.
    @ObservationIgnored private var backgroundEventsDone: [String: [CheckedContinuation<Void, Never>]] = [:]
    /// Sessions whose background events were all handed over before
    /// anything waited for them.
    @ObservationIgnored private var backgroundEventsArrived: Set<String> = []
    @ObservationIgnored private var stopped = false
    /// The app hasn't left the screen since it last came to the front, so
    /// iOS is handed only as many transfers as run at once
    /// (`DownloadRules.starts`).
    @ObservationIgnored private var front = true
    /// Events from before the transfers were found are being handled.
    @ObservationIgnored private var replaying = false
    /// Called when a File's Download arrives or goes, so the player can
    /// switch to it or back to streaming.
    @ObservationIgnored var onChange: ((Int) -> Void)?
    /// Told when Files are newly queued or a Download arrives, so they get
    /// their covers, and the CBZs among them their page lists.
    @ObservationIgnored var onQueuedOrArrived: (() -> Void)?
    /// Told when a File downloaded to open it arrives, so it gets its
    /// covers. The reader asks for a CBZ's page list itself.
    @ObservationIgnored var onFetchedToOpen: (() -> Void)?
    /// Told when a transfer finds the catalog out of date
    /// (`DownloadRules.catalogStale`), so a sync brings it as it is and the
    /// transfer tries again with it, or that the server turned the app's
    /// protocol away, when recheckProtocol is true, so the sync asks which
    /// it accepts first.
    @ObservationIgnored var onNeedsSync: ((_ recheckProtocol: Bool) -> Void)?

    /// The background session identifiers of an account: for any network,
    /// and kept off cellular.
    nonisolated static func sessionIdentifier(accountID: String, wifiOnly: Bool) -> String {
        (Bundle.main.bundleIdentifier ?? "com.shishobooks.shisho") + ".downloads." + accountID + (wifiOnly ? ".wifi" : "")
    }

    /// Whether identifier is one of an account's sessions.
    nonisolated static func isSession(_ identifier: String, accountID: String) -> Bool {
        identifier == sessionIdentifier(accountID: accountID, wifiOnly: false)
            || identifier == sessionIdentifier(accountID: accountID, wifiOnly: true)
    }

    init(account: Account, client: APIClient, store: CatalogStore) {
        self.client = client
        self.store = store
        accountID = account.id
        folder = AccountData(accountID: account.id).downloadsFolder
        copies = DownloadCopies(store: store, folder: folder)
        watchCurrentlyReading()
        watchToRead()
        // One whose file is gone, as after restoring a backup, which leaves
        // Downloads out, downloads again. A read that fails leaves
        // everything as it is: an empty list would sweep every file away.
        guard let rows = try? store.pool.read({ try CatalogStore.downloads($0) }) else { return }
        // So does a File of several Tracks missing one, which streams meanwhile.
        let incomplete = Set((try? copies.incomplete()) ?? [])
        if !incomplete.isEmpty {
            log("files \(incomplete.sorted().map(String.init).joined(separator: ", ")): a Track is gone, so they download again")
        }
        let missing = rows.filter {
            $0.state == .done && (incomplete.contains($0.fileID)
                || !FileManager.default.fileExists(atPath: location(fileID: $0.fileID, fileType: $0.fileType).path))
        }
        try? store.requeueDownloads(missing.map(\.fileID))
        sweep(keeping: rows)
        // Transfers from before this launch are found again, and any still
        // wanted go on.
        if rows.contains(where: { $0.state == .queued }) || !missing.isEmpty {
            ensureSessions()
        }
    }

    /// Deletes files in the Downloads folder no row accounts for, as one
    /// whose removal was cut short, so their space isn't lost for good.
    private func sweep(keeping rows: [DownloadRow]) {
        let fileManager = FileManager.default
        // A queued Download of several Tracks keeps those gathered so far.
        let kept = Set(rows.map { "\($0.fileID).\($0.fileType)" })
            .union(rows.filter { $0.state == .queued }.map { copies.staging(fileID: $0.fileID, fileType: $0.fileType).lastPathComponent })
        for name in (try? fileManager.contentsOfDirectory(atPath: folder.path)) ?? [] where name != "Resume" && !kept.contains(name) {
            try? fileManager.removeItem(at: folder.appendingPathComponent(name))
        }
        let queued = Set(rows.filter { $0.state == .queued }.map(\.fileID))
        DownloadResume.prune(in: folder) { key in !(key.map { queued.contains($0.fileID) } ?? false) }
    }

    // MARK: - Where Files are

    /// Where a File's Download is kept, whether or not it's there.
    nonisolated func location(fileID: Int, fileType: String) -> URL {
        copies.location(fileID: fileID, fileType: fileType)
    }

    /// The File's Download on the device, or nil without a finished one.
    /// A File the server replaced is queued again with its old copy still
    /// here, which is used until the new one arrives. A File of several
    /// Tracks has a folder of them (`TrackList.stored`).
    nonisolated func localFile(fileID: Int) -> URL? {
        guard let row = try? store.pool.read({ try CatalogStore.download($0, fileID: fileID) }), row.state == .done || row.replacing else {
            return nil
        }
        let url = location(fileID: fileID, fileType: row.fileType)
        return FileManager.default.fileExists(atPath: url.path) ? url : nil
    }

    func status(_ row: DownloadRow?) -> DownloadStatus {
        if let row, let fraction = pausing[row.fileID] {
            return DownloadRules.status(row, running: false, progress: fraction, wait: wait, pausing: true)
        }
        return DownloadRules.status(row, running: row.map { running.contains($0.fileID) } ?? false,
                                    progress: row.flatMap { progress[$0.fileID] }, wait: wait)
    }

    // MARK: - Asking

    /// Downloads fileIDs, skipping any already downloaded or on their way,
    /// and whether they could be queued.
    @discardableResult
    func download(_ fileIDs: [Int]) -> Bool {
        defer { pump() }
        do {
            let queued = try store.queueDownloads(fileIDs)
            for fileID in queued { failures[fileID] = nil }
            if !queued.isEmpty {
                log("queued \(queued.map { "file \($0)" }.joined(separator: ", "))")
                onQueuedOrArrived?()
            }
            return true
        } catch {
            log("couldn't queue \(fileIDs): \(Diagnostics.describe(error))")
            return false
        }
    }

    /// Downloads a File now, in front of the user, as opening an ebook that
    /// isn't on the device does: the reader needs all of it before it can
    /// show a page. It becomes a Download like any other, listed, removed by
    /// the user, and by Remove when finished. A background transfer of it
    /// already under way isn't needed after this. fetched is the copy this
    /// call put there, which only it may discard (`discard`), or nil for one
    /// it found on the device. report hears how far it has got, from 0
    /// to 1, for the screen waiting on it. Cancelled, as when the reader
    /// closes first, the File is queued as a Download instead. One already
    /// transferring in the background, as after the reader closed partway,
    /// is waited for rather than started over.
    func fetchNow(fileID: Int, reporting report: (@Sendable (Double) -> Void)? = nil) async throws -> (url: URL, fetched: UUID?) {
        if let local = localFile(fileID: fileID) { return (local, nil) }
        if DownloadRules.joinsTransfer(running: running.contains(fileID), wait: wait),
           let url = try await awaitTransfer(fileID: fileID, reporting: report) {
            return (url, nil)
        }
        let downloaded: URL
        do {
            downloaded = try await client.download(fileID: fileID, progress: report)
        } catch {
            // The reader closed before the File arrived: it carries on as a
            // Download in the background, so the wait isn't lost. It starts
            // over there, as this transfer can't be handed to iOS partway.
            if Task.isCancelled {
                log("file \(fileID): the reader closed while it downloaded, so it carries on as a Download")
                download([fileID])
            }
            throw error
        }
        defer { try? FileManager.default.removeItem(at: downloaded) }
        switch try copies.publishFetched(fileID: fileID, from: downloaded) {
        case .found(let url):
            // A background transfer of it finished meanwhile.
            return (url, nil)
        case .unknown:
            throw APIError.server(status: 404, message: String(localized: "The server doesn't have this File anymore."))
        case .published(let url, let copy):
            dropTransfers(of: fileID)
            log("file \(fileID): downloaded to open it")
            onChange?(fileID)
            onFetchedToOpen?()
            return (url, copy)
        }
    }

    /// Waits for a background transfer of fileID, reporting how far it has
    /// got, and returns its Download once it's on the device, or nil when it
    /// stopped without one, to fetch it here. Cancelling leaves it going.
    private func awaitTransfer(fileID: Int, reporting report: (@Sendable (Double) -> Void)?) async throws -> URL? {
        log("file \(fileID): already downloading, so the reader waits for it")
        while true {
            if let local = localFile(fileID: fileID) { return local }
            // Stopped, or the network changed so it can't move now.
            guard DownloadRules.joinsTransfer(running: running.contains(fileID), wait: wait) else { return nil }
            if let fraction = progress[fileID] { report?(fraction) }
            try await Task.sleep(for: .milliseconds(250))
        }
    }

    /// Stops a transfer and removes Downloads, freeing their space.
    func remove(_ fileIDs: [Int]) {
        remove(fileIDs, onlyOnItsWay: false)
    }

    /// Stops Downloads still on their way, a replacement's with the copy it
    /// replaces, leaving any that arrived meanwhile.
    func stop(_ fileIDs: [Int]) {
        remove(fileIDs, onlyOnItsWay: true)
    }

    private func remove(_ asked: [Int], onlyOnItsWay: Bool) {
        guard !asked.isEmpty else { return }
        let rows = (try? store.pool.read { try CatalogStore.downloads($0) }) ?? []
        let fileIDs: [Int]
        do {
            if onlyOnItsWay {
                fileIDs = try store.deleteQueuedDownloads(asked)
            } else {
                try store.deleteDownloads(asked)
                fileIDs = asked
            }
        } catch {
            log("couldn't remove \(asked): \(Diagnostics.describe(error))")
            return
        }
        for fileID in fileIDs {
            if let row = rows.first(where: { $0.fileID == fileID }) {
                try? FileManager.default.removeItem(at: location(fileID: fileID, fileType: row.fileType))
                try? FileManager.default.removeItem(at: copies.staging(fileID: fileID, fileType: row.fileType))
            }
            forget(fileID)
        }
        log("removed \(fileIDs.map { "file \($0)" }.joined(separator: ", "))")
    }

    /// Stops a removed Download's transfer and forgets what it had done.
    private func forget(_ fileID: Int) {
        dropTransfers(of: fileID)
        failures[fileID] = nil
        onChange?(fileID)
    }

    /// Cancels every transfer of a File for good, with what any would carry
    /// on from.
    private func dropTransfers(of fileID: Int) {
        for key in transfers.runningKeys where key.fileID == fileID {
            if let id = transfers.drop(key: key) {
                tasks.removeValue(forKey: id)?.cancel()
            }
        }
        running.remove(fileID)
        progress[fileID] = nil
        stoppedAt[fileID] = nil
        // A pause shown before its row said so ends with the Download: one
        // finished or failed another way, as by opening it, isn't shown
        // paused when it's queued again.
        pausing[fileID] = nil
        trackFractions = trackFractions.filter { $0.key.fileID != fileID }
        gathered[fileID] = nil
        failedThisRound.remove(fileID)
        DownloadResume.prune(fileID: fileID, keeping: [], in: folder)
    }

    /// Removes a copy an open downloaded (`fetchNow`) that won't open, so
    /// Try Again downloads it again. Only that copy: a newer one a transfer
    /// put in its place meanwhile stays, and a replacement on its way keeps
    /// going.
    func discard(fileID: Int, copy: UUID) {
        let discarded: DownloadCopies.Discarded
        do {
            discarded = try copies.discard(fileID: fileID, copy: copy)
        } catch {
            log("couldn't remove file \(fileID)'s copy: \(Diagnostics.describe(error))")
            return
        }
        switch discarded {
        case .download:
            log("file \(fileID): its copy won't open, so its Download is removed")
            forget(fileID)
        case .copy:
            log("file \(fileID): its copy won't open, so it's removed and the Download stays as it is")
            onChange?(fileID)
        case .nothing:
            break
        }
    }

    func removeAll() {
        let all = (try? store.pool.read { try CatalogStore.downloads($0) })?.map(\.fileID) ?? []
        remove(all)
    }

    // MARK: - A whole Book

    /// A Book's Downloads as they stand now, read when asked rather than
    /// from what a screen last showed.
    private func book(_ bookID: Int) -> BookDownloads? {
        try? store.pool.read { try CatalogStore.bookDownloads($0, bookID: bookID) }
    }

    /// Downloads a Book's Files, supplements included, that aren't
    /// downloaded or on their way.
    func downloadBook(_ bookID: Int) {
        guard let book = book(bookID) else { return }
        download(book.missing.map(\.fileID))
    }

    /// Stops what a Book has on its way, keeping what's downloaded.
    func cancelBook(_ bookID: Int) {
        guard let book = book(bookID) else { return }
        stop(book.cancellable)
    }

    /// Removes every Download of a Book's Files, freeing their space.
    func removeBook(_ bookID: Int) {
        guard let book = book(bookID) else { return }
        remove(book.removable)
    }

    // MARK: - Currently Reading

    /// Downloads the File each Book on Currently Reading is read in, as
    /// they change, here, on the web, or on another device, while it's on.
    private func watchCurrentlyReading() {
        currentlyReadingWatch?.cancel()
        currentlyReadingWatch = nil
        guard !stopped else { return }
        guard currentlyReading else {
            // Turned on again, it downloads what's being read then, in
            // every account, since the setting is the same for all of them.
            let defaults = UserDefaults.standard
            for key in defaults.dictionaryRepresentation().keys where key.hasPrefix(AccountData.currentlyReadingDownloadsPrefix) {
                defaults.removeObject(forKey: key)
            }
            return
        }
        let pool = store.pool
        currentlyReadingWatch = Task { [weak self] in
            // Not while the catalog is being copied, when Currently Reading
            // holds only the Books copied so far.
            let files = ValueObservation.tracking { db -> [Int]? in
                guard try !CatalogStore.syncState(db).startingOver else { return nil }
                return try CatalogStore.currentlyReadingFiles(db)
            }.removeDuplicates()
            do {
                for try await files in files.values(in: pool) {
                    if let files { self?.downloadCurrentlyReading(files) }
                }
            } catch {}
        }
    }

    private func downloadCurrentlyReading(_ files: [Int]) {
        guard currentlyReading, !stopped else { return }
        let key = AccountData(accountID: accountID).currentlyReadingDownloadsKey
        let handled = Set(UserDefaults.standard.array(forKey: key) as? [Int] ?? [])
        let plan = CurrentlyReadingDownloads.plan(files: files, handled: handled)
        if !plan.download.isEmpty {
            log("Currently Reading: \(plan.download.map { "file \($0)" }.joined(separator: ", "))")
        }
        // One on the device or on its way already isn't queued again
        // (`queueDownloads`). Remembered only once queued, so Files that
        // couldn't be are tried again the next time Currently Reading
        // changes, or at the next launch.
        let queued = plan.download.isEmpty || download(plan.download)
        let remembered = ToReadDownloads.remembered(previous: handled, plan: plan, queued: queued)
        UserDefaults.standard.set(Array(remembered).sorted(), forKey: key)
    }

    // MARK: - The top of To Read

    /// Downloads the top of To Read as it changes, here, on the web, or on
    /// another device, while the count is above 0.
    private func watchToRead() {
        toReadWatch?.cancel()
        toReadWatch = nil
        guard !stopped else { return }
        guard toReadCount > 0 else {
            // Turned on again, it downloads the top as it is then, in every
            // account, since the count is the same for all of them.
            let defaults = UserDefaults.standard
            for key in defaults.dictionaryRepresentation().keys where key.hasPrefix(AccountData.toReadDownloadsPrefix) {
                defaults.removeObject(forKey: key)
            }
            return
        }
        let pool = store.pool
        toReadWatch = Task { [weak self] in
            // Not while the catalog is being copied, when To Read holds only
            // the Books copied so far and its top isn't yet the real one.
            let toRead = ValueObservation.tracking { db -> [ToReadEntry]? in
                guard try !CatalogStore.syncState(db).startingOver else { return nil }
                return try CatalogStore.toReadDownloadables(db).map { ToReadEntry(bookID: $0.bookID, files: $0.files) }
            }.removeDuplicates()
            do {
                for try await entries in toRead.values(in: pool) {
                    if let entries { self?.downloadTopOfToRead(entries) }
                }
            } catch {}
        }
    }

    private struct ToReadEntry: Equatable, Sendable {
        let bookID: Int
        let files: Int
    }

    private func downloadTopOfToRead(_ entries: [ToReadEntry]) {
        guard toReadCount > 0, !stopped else { return }
        let key = AccountData(accountID: accountID).toReadDownloadsKey
        let handled = Set(UserDefaults.standard.array(forKey: key) as? [Int] ?? [])
        let plan = ToReadDownloads.plan(toRead: entries.map(\.bookID), count: toReadCount, handled: handled)
        // A Book whose Files haven't synced yet downloads once they have.
        let waiting = Set(entries.filter { $0.files == 0 }.map(\.bookID))
        let wanted = plan.download.filter { !waiting.contains($0) }
        let fileIDs = wanted.flatMap { book($0)?.missing.map(\.fileID) ?? [] }
        if !wanted.isEmpty {
            log("the top of To Read: \(wanted.map { "book \($0)" }.joined(separator: ", "))")
        }
        // Remembered only once queued, so Books that couldn't be are tried
        // again the next time To Read changes, or at the next launch.
        let queued = fileIDs.isEmpty || download(fileIDs)
        let remembered = ToReadDownloads.remembered(previous: handled, plan: plan, queued: queued)
        UserDefaults.standard.set(Array(remembered.subtracting(waiting)).sorted(), forKey: key)
    }

    /// Removes the Downloads of finished Books, when the user asked for that
    /// (`CatalogStore.finishedDownloads`). It runs only once a sync has
    /// caught up, so a Book finished offline keeps its Downloads until the
    /// device is back online, still there to look something up in. reading
    /// is the Book open in the reader, whose pages read the File as they
    /// open, and where going back from the end undoes an automatic finish.
    /// playing is the one being listened to, whose later Tracks open as they
    /// play: pausing it, or its end, syncs, and it goes then.
    func removeFinished(reading: Int?, playing: Int?) {
        waitingForReader = false
        guard removeWhenFinished, let finished = try? store.pool.read({ db in
            try CatalogStore.finishedDownloads(db, since: DownloadSettings.removeWhenFinishedSince)
        }) else { return }
        waitingForReader = finished.contains { $0.bookID == reading }
        let fileIDs = finished.filter { $0.bookID != reading && $0.bookID != playing }.map(\.fileID)
        guard !fileIDs.isEmpty else { return }
        log("\(fileIDs.map { "file \($0)" }.joined(separator: ", ")): Book finished, so removed")
        remove(fileIDs)
    }

    // MARK: - Pausing

    /// Pauses Downloads on their way until `resumeDownloads`: a transfer
    /// running stops where it is, keeping what to carry on from, and the
    /// queue passes them over. Not Wi-Fi only's stopping or an address
    /// change's (`pause(_:)`), which carry on at once and never mark a
    /// Download paused.
    func pauseDownloads(_ fileIDs: [Int]) {
        let paused: [Int]
        // How far each got, which the ring shows while paused: a running
        // one's progress, or how far one that stopped meanwhile had got.
        let fractions = stoppedAt.merging(progress) { $1 }.filter { fileIDs.contains($0.key) }
        do {
            paused = try store.pauseDownloads(fileIDs, fractions: fractions)
        } catch {
            log("couldn't pause \(fileIDs): \(Diagnostics.describe(error))")
            return
        }
        guard !paused.isEmpty else { return }
        for fileID in paused {
            pausing[fileID] = .some(fractions[fileID])
            for key in transfers.runningKeys where key.fileID == fileID {
                pause(key)
            }
            failures[fileID] = nil
            notBefore[fileID] = nil
        }
        log("paused \(paused.map { "file \($0)" }.joined(separator: ", "))")
        pump()
    }

    /// Resumes paused Downloads at the address in use. Each carries on from
    /// where it was while that's the address it was paused at, and starts
    /// over at another, since what it carries on from works only at the URL
    /// it came from (`DownloadResume.take`).
    func resumeDownloads(_ fileIDs: [Int]) {
        // One whose row isn't paused anymore doesn't show as paused either.
        for fileID in fileIDs { pausing[fileID] = nil }
        let resumed: [Int]
        do {
            resumed = try store.resumeDownloads(fileIDs)
        } catch {
            log("couldn't resume \(fileIDs): \(Diagnostics.describe(error))")
            return
        }
        guard !resumed.isEmpty else { return }
        for fileID in resumed {
            failures[fileID] = nil
            notBefore[fileID] = nil
        }
        log("resumed \(resumed.map { "file \($0)" }.joined(separator: ", "))")
        pump()
    }

    /// Removes Downloads whose File left the catalog copy: deleted on the
    /// server, or in a Library the user can't access anymore. It runs once
    /// a sync has caught up, never between its pages, where a File moving
    /// between Books can be out of both for a moment.
    func dropOrphans() {
        // A Library gained and not fetched yet may hold a File that moved.
        guard let pending = try? store.pendingAccess(), pending.libraries.isEmpty, pending.lists.isEmpty,
              let (gone, unsupported, hidden) = try? store.pool.read({ [speaks = client.speaks] db in
                  try (CatalogStore.orphanedDownloads(db), CatalogStore.unsupportedDownloads(db),
                       CatalogStore.protocolHiddenDownloads(db, speaks: speaks))
              }), !gone.isEmpty
        else { return }
        let left = gone.filter { !unsupported.contains($0) && !hidden.contains($0) }
        if !left.isEmpty {
            log("\(left.map { "file \($0)" }.joined(separator: ", ")) left the library")
        }
        if !hidden.isEmpty {
            let verb = hidden.count == 1
                ? "needs app protocol \(AppProtocol.tracks), which the server doesn't accept now, so it's"
                : "need app protocol \(AppProtocol.tracks), which the server doesn't accept now, so they're"
            log("\(hidden.map { "file \($0)" }.joined(separator: ", ")) \(verb) removed")
        }
        if !unsupported.isEmpty {
            let verb = unsupported.count == 1 ? "needs a newer version of the app, so it's" : "need a newer version of the app, so they're"
            log("\(unsupported.map { "file \($0)" }.joined(separator: ", ")) \(verb) removed")
        }
        remove(gone)
    }

    /// Downloads a File again once the server's copy was replaced, which the
    /// catalog shows as a new size, so the device doesn't keep a stale one.
    /// Until the new one arrives, the File streams or opens from the
    /// server, as one not downloaded does.
    func refreshReplaced() {
        guard let replaced = try? store.requeueReplaced(), !replaced.isEmpty else { return }
        log("\(replaced.map { "file \($0)" }.joined(separator: ", ")) changed on the server, so it downloads again")
        for fileID in replaced {
            // Queued again, not paused, whatever it was before.
            pausing[fileID] = nil
            failures[fileID] = nil
            onChange?(fileID)
        }
        pump()
    }

    // MARK: - Network

    /// The device's network changed. Transfers are left to iOS, which holds
    /// one kept off cellular until there's Wi-Fi, and any until there's a
    /// network, then carries on from where it stopped; queued ones start
    /// once the network allows.
    func networkChanged(to network: DownloadNetwork) {
        guard network != self.network else { return }
        self.network = network
        // A new network is a fresh start for transfers that kept stopping
        // on the last one.
        failures = [:]
        notBefore = [:]
        pump()
    }

    /// Another of the account's addresses is in use, or one is again: what
    /// waited for one starts there, at once, as a failure at the address
    /// before says nothing of this one. Transfers running stay where they
    /// are while that keeps working (`leaveSilentAddresses`).
    func addressChanged() {
        failures = [:]
        notBefore = [:]
        pump()
        leaveSilentAddresses()
    }

    /// iOS holds a background transfer whose address stops answering until
    /// it answers again, so the app never hears that it should move. The
    /// transfers running at an address other than the one in use go on at
    /// the one in use, starting over there, as a resumed one does: those at
    /// an address the account no longer lists at once, those at one another
    /// server answers at once that's found, and the rest once they get no
    /// bytes for a while and their address doesn't answer. Watched while
    /// the app runs and any is at another address, so one that stalls later
    /// moves too, and a check slow to answer never throws away one getting
    /// through.
    private func leaveSilentAddresses() {
        guard let inUse = client.addressInUse else { return }
        let listed = client.listedAddresses
        stopTransfers(where: { DownloadRules.transferAddress($0, inUse: inUse, listed: listed) == .unlisted },
                      because: "the account no longer lists its address", so: "it starts again at the address in use")
        // Started afresh, so a change never waits out a long quiet spell.
        addressWatch?.cancel()
        addressWatch = nil
        guard !transfersElsewhere().isEmpty else { return }
        let client = client
        addressWatch = Task { [weak self] in
            var wait = DownloadManager.silence
            var asking = true
            while let self, !stopped, !Task.isCancelled {
                var watched = transfersElsewhere()
                if watched.isEmpty { break }
                if asking {
                    // Whether another server answers there, acted on at once.
                    asking = false
                    var answers: [URL: ServerAddresses.Answer] = [:]
                    for address in Set(watched.map(\.address)) { answers[address] = await client.answer(at: address) }
                    if Task.isCancelled { break }
                    moveElsewhere(watched, answers: answers, bytesCame: { _ in true })
                    watched = transfersElsewhere()
                }
                try? await Task.sleep(for: wait)
                if stopped || Task.isCancelled { break }
                let quiet = Set(transfersElsewhere().filter { now in watched.contains { $0.id == now.id && $0.bytes == now.bytes } }.map(\.id))
                var answers: [URL: ServerAddresses.Answer] = [:]
                for address in Set(watched.filter { quiet.contains($0.id) }.map(\.address)) {
                    answers[address] = await client.answer(at: address)
                }
                if Task.isCancelled { break }
                // Bytes that came while it asked count too.
                moveElsewhere(watched, answers: answers) { before in
                    self.transfersElsewhere().first { $0.id == before.id }.map { $0.bytes != before.bytes } ?? true
                }
                // An address that answers while nothing comes is asked less
                // often, until something changes.
                wait = answers.values.contains(.same) ? min(wait * 2, DownloadManager.longestSilence) : DownloadManager.silence
            }
            // A watch started in its place keeps its own.
            if !Task.isCancelled { self?.addressWatch = nil }
        }
    }

    /// Moves the watched transfers that `DownloadRules.leaves` says leave
    /// their address to the one in use, given the answers there and whether
    /// bytes came for each since it was watched.
    private func moveElsewhere(_ watched: [TransferElsewhere], answers: [URL: ServerAddresses.Answer],
                              bytesCame: (TransferElsewhere) -> Bool) {
        var stops: [TransferID: String] = [:]
        // Only one still at the address asked about: one whose address is
        // the one in use now, as after a slow answer, stays.
        let still = transfersElsewhere()
        for transfer in watched where still.contains(where: { $0.id == transfer.id && $0.address == transfer.address }) {
            if let reason = DownloadRules.leaves(answer: answers[transfer.address], bytesCame: bytesCame(transfer)) {
                stops[transfer.id] = reason
            }
        }
        for key in transfers.runningKeys {
            guard let id = transfers.id(key: key), let reason = stops[id] else { continue }
            log("file \(key.fileID): \(reason), so it starts again at the address in use")
            pause(key)
        }
    }

    /// A running transfer at an address the account lists other than the
    /// one in use, with the bytes it has got.
    private struct TransferElsewhere {
        let id: TransferID
        let address: URL
        let bytes: Int64
    }

    /// The running transfers at an address the account lists other than the
    /// one in use, or none while none is in use.
    private func transfersElsewhere() -> [TransferElsewhere] {
        guard let inUse = client.addressInUse else { return [] }
        let listed = client.listedAddresses
        return transfers.runningKeys.compactMap { key in
            guard let id = transfers.id(key: key), let task = tasks[id], let url = task.originalRequest?.url,
                  case .listed(let address) = DownloadRules.transferAddress(url, inUse: inUse, listed: listed) else { return nil }
            return TransferElsewhere(id: id, address: address, bytes: task.countOfBytesReceived)
        }
    }

    /// The account's addresses changed: a transfer at one removed goes on
    /// at the one in use.
    func addressesListed() {
        leaveSilentAddresses()
    }

    /// Transfers going to a URL that matches stop before they ask there for
    /// more, keeping what to carry on from, and go on at the address in use
    /// once one answers, starting over at another: on a new network, those
    /// at plain HTTP home addresses, which may be someone else's server on
    /// it, and those at an address another server answered at.
    ///
    /// Only while the app runs: iOS carries on a transfer itself while the
    /// app is suspended, on whatever network the device joins meanwhile,
    /// until the app next hears of the change. One found at launch is
    /// stopped the same way when its address isn't confirmed (attach).
    func stopTransfers(where matches: (URL) -> Bool, because reason: String, so outcome: String = "it stops until an address answers") {
        for key in transfers.runningKeys {
            guard let id = transfers.id(key: key), let url = tasks[id]?.originalRequest?.url, matches(url) else { continue }
            log("file \(key.fileID): \(reason), so \(outcome)")
            pause(key)
        }
    }

    /// Tries the queue again, as when the app comes back to the front, and
    /// moves transfers off an address that stopped answering meanwhile.
    func resume() {
        backgroundEventsArrived = []
        front = true
        pump()
        leaveSilentAddresses()
    }

    /// The app left the screen: iOS is handed every queued transfer, so it
    /// carries them all on with the app suspended.
    func handOver() {
        front = false
        pump()
    }

    // MARK: - Transfers

    private func ensureSessions() {
        guard sessions.isEmpty, !stopped else { return }
        let sink = DownloadSessionDelegate.Sink(owner: ObjectIdentifier(self), copies: copies) { [weak self] event in
            Task { @MainActor in self?.receive(event) }
        }
        for wifiOnly in [false, true] {
            let session = DownloadSessions.shared.session(
                identifier: DownloadManager.sessionIdentifier(accountID: accountID, wifiOnly: wifiOnly), sink: sink
            ) { [client] identifier, delegate in
                client.backgroundSession(identifier: identifier, wifiOnly: wifiOnly, delegate: delegate)
            }
            sessions[wifiOnly] = session
            session.getAllTasks { [weak self] tasks in
                let downloads = tasks.compactMap { $0 as? URLSessionDownloadTask }
                Task { @MainActor in self?.found(downloads, keptOffCellular: wifiOnly) }
            }
        }
    }

    /// One session's transfers from before this launch; both are taken in
    /// once both are known.
    private func found(_ downloads: [URLSessionDownloadTask], keptOffCellular: Bool) {
        foundTasks[keptOffCellular] = downloads
        if foundTasks.count == 2 {
            attach(foundTasks)
            foundTasks = [:]
        }
    }

    /// Takes in the transfers iOS kept running from before this launch, and
    /// handles what arrived meanwhile.
    private func attach(_ found: [Bool: [URLSessionDownloadTask]]) {
        // A read that fails keeps every transfer, rather than cancelling
        // them all as unwanted.
        let rows = try? store.pool.read { try CatalogStore.transferable($0) }
        let queued = rows.map { Set($0.map(\.fileID)) }
        let paused = Set((rows ?? []).filter(\.paused).map(\.fileID))
        for (offCellular, task) in found.flatMap({ kind, tasks in tasks.map { (kind, $0) } }) {
            guard let key = TransferKey(tag: task.taskDescription), queued?.contains(key.fileID) ?? true,
                  !transfers.busy(key: key), let session = sessions[offCellular] else {
                task.cancel()
                continue
            }
            let id = TransferID(task, in: session)
            transfers.started(key: key, id: id)
            tasks[id] = task
            keptOffCellular[id] = offCellular
            running.insert(key.fileID)
            if key.track != nil, gathered[key.fileID] == nil {
                gathered[key.fileID] = copies.gathered(fileID: key.fileID)
            }
            if task.countOfBytesExpectedToReceive > 0 {
                moved(key, Double(task.countOfBytesReceived) / Double(task.countOfBytesExpectedToReceive))
            }
        }
        let count = found.values.reduce(0) { $0 + $1.count }
        if count > 0 { log("found \(count) transfers from before") }
        attached = true
        let waiting = early
        early = []
        // A force-quit's transfers end at this launch, each with what to
        // carry on from. They're all kept before any starts again: one
        // started early starts over, its resume data arriving stale.
        replaying = true
        for event in waiting { handle(event) }
        replaying = false
        // One the user paused before iOS ended it stops, keeping what to
        // carry on from.
        for key in transfers.runningKeys where paused.contains(key.fileID) {
            pause(key)
        }
        // One in the session the setting doesn't ask for moves.
        moveToPolicySession()
        // One going to a plain HTTP home address waits until that address
        // answers as the server on this network, which it may not be.
        let confirmed = client.addressInUse
        for key in transfers.runningKeys {
            guard let id = transfers.id(key: key), let url = tasks[id]?.originalRequest?.url,
                  !APIClient.trusted(url), !(confirmed.map { APIClient.url(url, isAt: $0) } ?? false) else { continue }
            log("file \(key.fileID): found going to an address not yet confirmed on this network, so it stops until an address answers")
            pause(key)
        }
        // The address in use may have changed before these were known.
        leaveSilentAddresses()
    }

    /// Hands iOS queued Downloads' transfers, when the network allows, from
    /// what an interrupted transfer left when there is some: with the app
    /// in front, only as many as run at once, the next starting as one
    /// ends or pauses, and away from the screen every one
    /// (`DownloadRules.starts`).
    private func pump() {
        guard !stopped, !replaying else { return }
        // One the user paused waits until it's resumed.
        let rows = ((try? store.pool.read { try CatalogStore.transferable($0) }) ?? []).filter { !$0.paused }
        guard !rows.isEmpty else { return }
        // A Download goes to iOS even while it waits for Wi-Fi or a
        // connection, so it starts once there's one, with the app suspended.
        ensureSessions()
        guard attached, let session = sessions[wifiOnly] else { return }
        let now = Date()
        // The queue goes on when the soonest File waiting to try again may.
        let waits = rows.compactMap { notBefore[$0.fileID] }.filter { $0 > now }
        if let soonest = waits.min() {
            scheduleRetry(after: soonest.timeIntervalSince(now))
        }
        // `front` follows the app leaving the screen and coming back
        // (`handOver`, `resume`); a launch by iOS in the background, to
        // hand over transfers' events, never came to the front at all.
        let inFront = front && UIApplication.shared.applicationState != .background
        let running = transfers.runningKeys
        // In front, Files past those that can get a place aren't looked at.
        let places = DownloadRules.maxTransfers - running.count
        if inFront, places <= 0 { return }
        var files: [(row: DownloadRow, keys: [TransferKey], tracks: [AudioTrack], wanted: Set<TransferKey>, gathered: DownloadCopies.Gathered?)] = []
        var fresh = 0
        // A File stopping a transfer waits for what it keeps. One of several
        // Tracks starts one for each Track still missing and not on its way.
        for row in rows where !awaitingResume.contains(where: { $0.fileID == row.fileID })
            && (notBefore[row.fileID].map { $0 <= now } ?? true) {
            if inFront, fresh >= places { break }
            let next: DownloadCopies.Next
            do {
                next = FileTypes.isAudiobook(row.fileType) ? try copies.next(fileID: row.fileID) : .whole
            } catch {
                log("file \(row.fileID): couldn't gather its Tracks: \(Diagnostics.describe(error))")
                continue
            }
            let whole = TransferKey(fileID: row.fileID)
            switch next {
            case .whole:
                guard !transfers.busy(where: { $0.fileID == row.fileID }) else { continue }
                files.append((row, [whole], [], [whole], nil))
            case .tracks(let missing, let gathered):
                guard !transfers.busy(key: whole) else { continue }
                let keyed = missing.map { (key: TransferKey(fileID: row.fileID, track: TrackList.name($0)), track: $0) }
                let waiting = keyed.filter { !transfers.busy(key: $0.key) }
                guard !waiting.isEmpty else { continue }
                files.append((row, waiting.map(\.key), waiting.map(\.track), Set(keyed.map(\.key)), gathered))
            case .placed:
                arrived(row.fileID)
                continue
            case .nothing:
                continue
            }
            if !running.contains(where: { $0.fileID == row.fileID }) { fresh += 1 }
        }
        // Only to an address that answers as the server now: with none, the
        // queue waits for one (`addressChanged`).
        guard let address = client.addressInUse else { return }
        let starting = Set(DownloadRules.starts(
            files.map { file in (file.keys, running.contains { $0.fileID == file.row.fileID }) },
            running: running.count, inFront: inFront
        ))
        for file in files {
            let fileID = file.row.fileID
            let keys = file.keys.filter(starting.contains)
            guard !keys.isEmpty else { continue }
            // Its transfers start again from here, as a round of tries.
            failedThisRound.remove(fileID)
            guard let gathered = file.gathered else {
                // What a transfer of a Track left, from when the File had
                // several, isn't wanted.
                DownloadResume.prune(fileID: fileID, keeping: file.wanted, in: folder)
                start(keys[0], expecting: file.row.sizeBytes, in: session, at: address) { $0.downloadRequest(fileID: fileID, at: $1) }
                continue
            }
            // Nor is what a whole File's transfer left, from when it was one
            // file, or a Track's it doesn't have anymore.
            DownloadResume.prune(fileID: fileID, keeping: file.wanted, in: folder)
            self.gathered[fileID] = gathered
            // Only Tracks still missing count as on their way.
            trackFractions = trackFractions.filter { $0.key.fileID != fileID || file.wanted.contains($0.key) }
            for (key, track) in zip(file.keys, file.tracks) {
                guard starting.contains(key) else {
                    // One waiting for a place still has the bytes kept for
                    // it, so its File's progress doesn't drop meanwhile.
                    if track.sizeBytes > 0, trackFractions[key] == nil, let kept = DownloadResume.keptBytes(key, in: folder) {
                        trackFractions[key] = min(1, Double(kept) / Double(track.sizeBytes))
                    }
                    continue
                }
                start(key, expecting: track.sizeBytes, in: session, at: address) {
                    $0.trackDownloadRequest(fileID: fileID, trackID: track.id, at: $1)
                }
            }
            updateProgress(fileID)
        }
    }

    /// Hands a transfer to iOS, at address, carrying on from what an
    /// interrupted one left when there is some.
    private func start(_ key: TransferKey, expecting bytes: Int, in session: URLSession, at address: URL,
                       request: (APIClient, URL) -> URLRequest) {
        let fresh = request(client, address)
        let task: URLSessionDownloadTask
        // What it carries on from holds the address it started at, so it's
        // used only while that's the address in use; at another, the
        // transfer starts over.
        if let url = fresh.url, let resumeData = DownloadResume.take(key, in: folder, at: url) {
            // A Track carried on from has those bytes already, as its first
            // report will say, so its File's progress doesn't drop to the
            // Tracks gathered meanwhile. Read before the task is made, which
            // hands the bytes to iOS.
            if let size = key.trackSize, size > 0, let kept = DownloadResume.keptBytes(resumeData) {
                trackFractions[key] = min(1, Double(kept) / Double(size))
            }
            task = session.downloadTask(withResumeData: resumeData)
            resumed.insert(TransferID(task, in: session))
        } else {
            task = session.downloadTask(with: fresh)
            // Starting over, it has got nowhere yet. A File of several
            // Tracks keeps those it has, but not what this one had.
            if key.track == nil {
                stoppedAt[key.fileID] = nil
                try? store.forgetPausedFraction(fileID: key.fileID)
            } else {
                trackFractions[key] = nil
            }
        }
        task.taskDescription = key.tag
        task.countOfBytesClientExpectsToReceive = Int64(bytes)
        let id = TransferID(task, in: session)
        startedAt[id] = Date()
        transfers.started(key: key, id: id)
        tasks[id] = task
        keptOffCellular[id] = wifiOnly
        running.insert(key.fileID)
        task.resume()
    }

    /// A transfer got fraction of the way.
    private func moved(_ key: TransferKey, _ fraction: Double) {
        guard key.track != nil else {
            progress[key.fileID] = fraction
            return
        }
        trackFractions[key] = fraction
        updateProgress(key.fileID)
    }

    /// How far a File of several Tracks has got: the Tracks on the device,
    /// and how far each one on its way is.
    private func updateProgress(_ fileID: Int) {
        guard let gathered = gathered[fileID], gathered.total > 0 else { return }
        let moving = trackFractions.reduce(0.0) { sum, entry in
            entry.key.fileID == fileID ? sum + entry.value * Double(entry.key.trackSize ?? 0) : sum
        }
        progress[fileID] = min(1, (Double(gathered.done) + moving) / Double(gathered.total))
    }

    /// A Download is on the device now.
    private func arrived(_ fileID: Int) {
        log("file \(fileID): downloaded")
        // A replaced transfer finished first: the File is here, so
        // its replacement isn't needed.
        dropTransfers(of: fileID)
        onChange?(fileID)
        onQueuedOrArrived?()
    }

    /// Stops transfers in the session the setting doesn't ask for, to carry
    /// on from where they are in the one it does: one that may use cellular
    /// would otherwise go on doing so after Wi-Fi only is turned on.
    private func moveToPolicySession() {
        if attached {
            for key in transfers.runningKeys {
                guard let id = transfers.id(key: key), keptOffCellular[id] != wifiOnly else { continue }
                pause(key)
            }
        }
        pump()
    }

    /// Whether a File's Download is still on its way, so what a transfer
    /// stopped with is worth keeping: one removed meanwhile, as just after
    /// a pause, leaves nothing behind. A read that fails keeps it.
    private func stillWanted(_ fileID: Int) -> Bool {
        do {
            return try store.pool.read { try CatalogStore.download($0, fileID: fileID) }?.state == .queued
        } catch {
            return true
        }
    }

    /// Stops a transfer where it is, keeping what to carry on from.
    private func pause(_ key: TransferKey) {
        guard let id = transfers.pause(key: key), let task = tasks[id] else { return }
        trackFractions[key] = nil
        if !transfers.runningKeys.contains(where: { $0.fileID == key.fileID }) {
            running.remove(key.fileID)
            progress[key.fileID] = nil
        }
        awaitingResume.insert(key)
        let folder = folder
        let made = task.originalRequest?.url
        task.cancel(byProducingResumeData: { [weak self] data in
            Task { @MainActor in
                guard let self else {
                    if let data { DownloadResume.save(data, key, madeAt: made, in: folder) }
                    return
                }
                if let data {
                    if self.stillWanted(key.fileID) {
                        DownloadResume.save(data, key, madeAt: made, in: folder)
                    } else {
                        DownloadResume.discard(data)
                    }
                }
                self.awaitingResume.remove(key)
                self.pump()
            }
        })
    }

    /// Events wait until the transfers from before this launch are known,
    /// so the end of a background launch is acknowledged after them.
    private func receive(_ event: DownloadSessionDelegate.Event) {
        if attached {
            handle(event)
        } else {
            early.append(event)
        }
    }

    private func handle(_ event: DownloadSessionDelegate.Event) {
        switch event {
        case .progress(let key, let id, let fraction):
            guard transfers.isCurrent(key: key, id: id) else { return }
            moved(key, fraction)
        case .finished(let key, let id, let kept):
            let ending = transfers.ended(key: key, id: id)
            settle(key, id: id, ending: ending)
            failures[key.fileID] = nil
            notBefore[key.fileID] = nil
            if kept {
                arrived(key.fileID)
            }
            pump()
        case .trackArrived(let key, let id):
            // The File's other Tracks carry on, and the next transfer takes
            // its place (`pump`).
            let ending = transfers.ended(key: key, id: id)
            settle(key, id: id, ending: ending)
            failures[key.fileID] = nil
            if let gathered = copies.gathered(fileID: key.fileID) {
                self.gathered[key.fileID] = gathered
                updateProgress(key.fileID)
            }
            pump()
        case .refused(let key, let id, let error):
            let ending = transfers.ended(key: key, id: id)
            let wasResumed = resumed.contains(id)
            settle(key, id: id, ending: ending)
            guard ending == .current || ending == .orphan else { return }
            if wasResumed {
                // What it carried on from holds the sign-in it started with,
                // which may have ended since; a fresh start uses today's.
                log("file \(key.fileID): the server refused carrying on, so it starts over: \(Diagnostics.describe(error))")
                pump()
                return
            }
            log("file \(key.fileID): the server refused the download: \(Diagnostics.describe(error))")
            dropTransfers(of: key.fileID)
            try? store.markDownloadFailed(fileID: key.fileID, message: DownloadManager.refusal(error))
            // Its place goes to the next one queued.
            pump()
        case .stopped(let key, let id, let error, let resumeData, let made):
            let fileID = key.fileID
            let ending = transfers.ended(key: key, id: id)
            settle(key, id: id, ending: ending)
            if ending == .stale {
                // A transfer from before this launch, ended late, after
                // one started over from nothing moments ago: it carries on
                // from here instead. One that has had longer may be further
                // along, and goes on.
                if let resumeData, let current = transfers.id(key: key), !resumed.contains(current),
                   startedAt[current].map({ Date().timeIntervalSince($0) < DownloadManager.freshTransfer }) == true {
                    _ = transfers.drop(key: key)
                    tasks.removeValue(forKey: current)?.cancel()
                    settle(key, id: current, ending: .current)
                    DownloadResume.save(resumeData, key, madeAt: made, in: folder)
                    pump()
                } else if let resumeData {
                    DownloadResume.discard(resumeData)
                }
                return
            }
            if let resumeData {
                if ending == .paused {
                    // One paused keeps what the pause handed over (`pause`),
                    // which a transfer may have carried on from already: a
                    // second copy could later be dropped with the bytes that
                    // one is using. This is kept only when the pause got
                    // none, as when the transfer failed just before it.
                    if transfers.id(key: key) == nil, !DownloadResume.has(key, in: folder) {
                        if stillWanted(fileID) {
                            DownloadResume.save(resumeData, key, madeAt: made, in: folder)
                        } else {
                            DownloadResume.discard(resumeData)
                        }
                    }
                } else if stillWanted(fileID) {
                    DownloadResume.save(resumeData, key, madeAt: made, in: folder)
                } else {
                    DownloadResume.discard(resumeData)
                }
            } else if key.track == nil {
                // Nothing to carry on from, so it starts over: a pause later
                // shows no progress.
                stoppedAt[fileID] = nil
            }
            guard ending == .current else {
                // Paused on purpose, or ended by iOS before this launch.
                pump()
                return
            }
            // Failed at an address since left for another, which says
            // nothing of the server: it goes on at the one in use.
            if let made, let inUse = client.addressInUse, !APIClient.url(made, isAt: inUse) {
                log("file \(fileID): stopped at an address no longer in use, going on at the one in use: \(Diagnostics.describe(error))")
                pump()
                return
            }
            // The server may have stopped answering at the address the
            // download went to, and another may answer.
            if let made, ConnectionRules.meansUnreachable(error) {
                client.transferFailed(at: made)
            }
            if DownloadRules.catalogStale(key, error) {
                log("file \(fileID): the server's Tracks aren't the catalog's, so the next sync brings them as they are")
                onNeedsSync?(false)
            } else if (error as? APIError)?.isVersionGap == true {
                onNeedsSync?(true)
            }
            // A File's Tracks transfer together, and fail together when the
            // cause is the File's, as a stale catalog: each round of them
            // counts as one try.
            let counted = failedThisRound.insert(fileID).inserted
            let count = (failures[fileID] ?? 0) + (counted ? 1 : 0)
            failures[fileID] = count
            log("file \(fileID): stopped after \(count) tries, \(resumeData == nil ? "from the start" : "resumable"): \(Diagnostics.describe(error))")
            if count >= 5 {
                dropTransfers(of: fileID)
                try? store.markDownloadFailed(fileID: fileID, message: String(localized: "It kept stopping. Check your connection and try again."))
                pump()
            } else {
                if counted {
                    notBefore[fileID] = Date().addingTimeInterval(Double(count * count) * 5)
                }
                pump()
            }
        case .backgroundEventsFinished(let identifier):
            let waiting = backgroundEventsDone.removeValue(forKey: identifier) ?? []
            if waiting.isEmpty { backgroundEventsArrived.insert(identifier) }
            for continuation in waiting { continuation.resume() }
        }
    }

    /// Forgets a transfer that ended.
    private func settle(_ key: TransferKey, id: TransferID, ending: Transfers<TransferKey, TransferID>.Ending) {
        tasks[id] = nil
        startedAt[id] = nil
        keptOffCellular[id] = nil
        resumed.remove(id)
        guard ending == .current else { return }
        trackFractions[key] = nil
        if transfers.runningKeys.contains(where: { $0.fileID == key.fileID }) {
            updateProgress(key.fileID)
        } else {
            running.remove(key.fileID)
            if let fraction = progress.removeValue(forKey: key.fileID) { stoppedAt[key.fileID] = fraction }
        }
    }

    /// Why the server turned a Download down, as its File says.
    private static func refusal(_ error: APIError) -> String {
        switch error {
        case .server(let status, _) where status == 404:
            String(localized: "The server doesn't have this File anymore.")
        case .server(let status, _) where (300..<400).contains(status):
            String(localized: "The server sent it to another address, which the app doesn't follow with your sign-in.")
        default:
            Messages.signIn(error)
        }
    }

    private func scheduleRetry(after seconds: Double) {
        retry?.cancel()
        retry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(seconds))
            guard !Task.isCancelled else { return }
            self?.pump()
        }
    }

    // MARK: - Relaunches and switching

    /// Waits until iOS has handed over every event of a background launch
    /// for this account's sessions.
    func backgroundEvents(identifier: String) async {
        ensureSessions()
        if backgroundEventsArrived.remove(identifier) != nil || stopped {
            return
        }
        await withCheckedContinuation { backgroundEventsDone[identifier, default: []].append($0) }
    }

    /// Another account takes over: every transfer stops where it is, to
    /// carry on when this account is back. The sessions stay open for the
    /// process (`DownloadSessions`), so coming back never makes a second one
    /// with the same identifier.
    func stop() {
        stopped = true
        retry?.cancel()
        addressWatch?.cancel()
        toReadWatch?.cancel()
        currentlyReadingWatch?.cancel()
        for continuation in backgroundEventsDone.values.joined() { continuation.resume() }
        backgroundEventsDone = [:]
        // Signed in to the same account again, whose new manager has taken
        // the sessions over: its transfers are its own.
        let owner = ObjectIdentifier(self)
        guard sessions.keys.allSatisfy({
            DownloadSessions.shared.owner(of: DownloadManager.sessionIdentifier(accountID: accountID, wifiOnly: $0)) == owner
        }) else { return }
        for key in transfers.runningKeys {
            pause(key)
        }
        let folder = folder
        // Transfers not taken in yet, and any iOS started meanwhile, unless
        // a new manager has taken the session over by the time they're known.
        for session in sessions.values {
            let identifier = session.configuration.identifier ?? ""
            session.getAllTasks { tasks in
                guard DownloadSessions.shared.owner(of: identifier) == owner else { return }
                for task in tasks {
                    guard let download = task as? URLSessionDownloadTask, let key = TransferKey(tag: task.taskDescription) else {
                        task.cancel()
                        continue
                    }
                    let made = download.originalRequest?.url
                    download.cancel(byProducingResumeData: { data in
                        if let data { DownloadResume.save(data, key, madeAt: made, in: folder) }
                    })
                }
            }
        }
    }

    // MARK: - Space

    /// The bytes every finished Download takes.
    nonisolated static func totalSize(_ downloads: [StoredDownload]) -> Int {
        downloads.filter { $0.state == .done }.reduce(0) { $0 + $1.sizeBytes }
    }

    private func log(_ message: String) {
        Task { await Diagnostics.shared.log(.downloads, message) }
    }
}

/// Each File's copy in an account's Downloads folder, at one place per
/// File. A copy is put there, and an open's copy that won't open is taken
/// away, inside a write to the account's database, whose writes run one at
/// a time: an open discarding the copy it downloaded can't take a newer one
/// a transfer puts there between its check and its delete. That rests on
/// each check and file change sharing one `pool.write`. Removing a Download
/// (`DownloadManager.remove`) deletes its row first, so nothing is put in
/// its place after. Used from the main actor and from the transfers'
/// delegate.
struct DownloadCopies: Sendable {
    let store: CatalogStore
    let folder: URL

    /// What discarding a copy did.
    enum Discarded: Equatable, Sendable {
        /// The Download went with it.
        case download
        /// Only the copy went: the Download isn't finished, as for a File
        /// the server replaced, and stays as it is, its transfer going on.
        case copy
        /// Another copy is there now, or none, and it stays.
        case nothing
    }

    /// Where a File's copy is kept, whether or not it's there.
    func location(fileID: Int, fileType: String) -> URL {
        folder.appendingPathComponent("\(fileID).\(fileType)")
    }

    /// Moves a transfer's file into the File's place as its new copy, and
    /// returns which copy it is. Nil, leaving the file where it is, when the
    /// Download isn't on its way: removed meanwhile, finished by another
    /// transfer, whose copy of the same File stays, or of a File this
    /// version can't open now.
    /// A File that has several Tracks now, as after a Scan, takes only its
    /// Tracks: a whole-File transfer of it, started before or carried on
    /// from then, brings a zip of them. An audiobook served as a zip
    /// (mimeType) has gained Tracks since the last sync, and throws
    /// `StaleTracks`.
    func publish(fileID: Int, from file: URL, mimeType: String? = nil) throws -> UUID? {
        try keepingReplaced { db, replaced in
            guard let row = try queued(db, fileID: fileID),
                  try CatalogStore.fileTracks(db, fileID: fileID).count <= 1 else { return nil }
            if FileTypes.isAudiobook(row.fileType), mimeType == DownloadCopies.trackZipType {
                throw StaleTracks()
            }
            guard let copy = try place(file, row: row, in: db, replaced: &replaced) else { return nil }
            // Queued as Tracks that are one file now, as after a Scan, it
            // downloaded that file: what's on the device is the File as it
            // is now, which a sync doesn't replace again.
            try db.execute(sql: """
                UPDATE downloads SET catalog_tracks = (SELECT track_key FROM book_files WHERE id = ?),
                    catalog_size = (SELECT size_bytes FROM book_files WHERE id = ?)
                WHERE file_id = ? AND catalog_tracks != (SELECT track_key FROM book_files WHERE id = ?)
                """, arguments: [fileID, fileID, fileID, fileID])
            return copy
        }
    }

    /// What an open's download found when it went to put its copy in place.
    enum Fetched: Equatable, Sendable {
        /// Its copy is in place now.
        case published(URL, copy: UUID)
        /// A transfer put a copy there first, which it uses instead.
        case found(URL)
        /// Not a File in the catalog that this version can download.
        case unknown
    }

    /// Puts a file an open downloaded (`DownloadManager.fetchNow`) in the
    /// File's place as a Download, unless a transfer put a copy there first,
    /// which leaves its Download as it is. One that failed, or whose file is
    /// gone, takes it. A File that left the catalog meanwhile gets nothing,
    /// even while its Download's row waits to be removed.
    func publishFetched(fileID: Int, from file: URL) throws -> Fetched {
        try keepingReplaced { db, replaced in
            // A File of several Tracks downloads Track by Track, in the
            // background; its whole-File route is a zip of them.
            guard try CatalogStore.isDownloadable(db, fileID: fileID),
                  try CatalogStore.fileTracks(db, fileID: fileID).count <= 1 else { return .unknown }
            if let row = try CatalogStore.download(db, fileID: fileID), row.state == .done || row.replacing {
                let destination = location(fileID: fileID, fileType: row.fileType)
                if FileManager.default.fileExists(atPath: destination.path) { return .found(destination) }
            }
            _ = try CatalogStore.queueDownloads(db, [fileID])
            try CatalogStore.requeueDownloads(db, [fileID])
            guard let row = try CatalogStore.download(db, fileID: fileID),
                  let copy = try place(file, row: row, in: db, replaced: &replaced)
            else { return .unknown }
            return .published(location(fileID: fileID, fileType: row.fileType), copy: copy)
        }
    }

    /// A copy moved out of its place by a new one, kept aside until the
    /// write that put the new one there commits.
    private struct Replaced {
        let copy: URL
        let place: URL
    }

    /// Runs a write that may put a copy in place. The copy it replaces goes
    /// back if the write doesn't commit, as on a full disk, so the bytes in
    /// place stay the copy the row names.
    private func keepingReplaced<T>(_ update: (Database, inout Replaced?) throws -> T) throws -> T {
        var replaced: Replaced?
        do {
            let result = try store.pool.write { db in try update(db, &replaced) }
            if let replaced { try? FileManager.default.removeItem(at: replaced.copy) }
            return result
        } catch {
            if let replaced {
                DownloadCopies.putBack(replaced)
            }
            throw error
        }
    }

    /// Puts back a copy a new one replaced, when the write that put the new
    /// one there doesn't commit.
    private static func putBack(_ replaced: Replaced) {
        if DownloadCopies.isFolder(replaced.place) || DownloadCopies.isFolder(replaced.copy) {
            try? FileManager.default.removeItem(at: replaced.place)
            try? FileManager.default.moveItem(at: replaced.copy, to: replaced.place)
        } else {
            _ = try? FileManager.default.replaceItemAt(replaced.place, withItemAt: replaced.copy, options: .usingNewMetadataOnly)
        }
    }

    static func isFolder(_ url: URL) -> Bool {
        var folder: ObjCBool = false
        return FileManager.default.fileExists(atPath: url.path, isDirectory: &folder) && folder.boolValue
    }

    /// Records the new copy, then moves file over whatever is in its place
    /// in one step, keeping the copy that was there aside (`keepingReplaced`):
    /// a move that fails rolls the row back and leaves that copy in place.
    /// A multi-Track File's copy is a folder of its Tracks, which takes two
    /// steps: the old copy moves aside, then the new one into its place.
    private func place(_ file: URL, row: DownloadRow, sizeBytes: Int? = nil, in db: Database,
                       replaced: inout Replaced?) throws -> UUID? {
        let size = sizeBytes ?? (try? FileManager.default.attributesOfItem(atPath: file.path)[.size] as? Int) ?? row.sizeBytes
        guard let copy = try CatalogStore.markDownloaded(db, fileID: row.fileID, sizeBytes: size) else { return nil }
        try DownloadSessionDelegate.prepare(folder)
        let destination = location(fileID: row.fileID, fileType: row.fileType)
        if FileManager.default.fileExists(atPath: destination.path) {
            // Named apart from every File's place, so the launch's sweep
            // deletes one a crash leaves behind.
            let aside = folder.appendingPathComponent("\(destination.lastPathComponent).replaced")
            try? FileManager.default.removeItem(at: aside)
            if DownloadCopies.isFolder(file) || DownloadCopies.isFolder(destination) {
                try FileManager.default.moveItem(at: destination, to: aside)
                do {
                    try FileManager.default.moveItem(at: file, to: destination)
                } catch {
                    try? FileManager.default.moveItem(at: aside, to: destination)
                    throw error
                }
            } else {
                _ = try FileManager.default.replaceItemAt(destination, withItemAt: file, backupItemName: aside.lastPathComponent,
                                                          options: [.usingNewMetadataOnly, .withoutDeletingBackupItem])
            }
            replaced = Replaced(copy: aside, place: destination)
        } else {
            try FileManager.default.moveItem(at: file, to: destination)
        }
        return copy
    }

    // MARK: - Multi-Track Files

    /// Where a multi-Track File's Tracks gather as each arrives, until
    /// every one is there and the folder becomes its Download. Named apart
    /// from every File's place, and kept by the launch's sweep while its
    /// Download is queued.
    func staging(fileID: Int, fileType: String) -> URL {
        folder.appendingPathComponent("\(fileID).\(fileType).partial", isDirectory: true)
    }

    /// How much of a File of several Tracks is on the device, in bytes.
    struct Gathered: Equatable, Sendable {
        let done: Int
        let total: Int
    }

    /// A transfer brought other bytes than it asked for: a Track's that
    /// aren't the Track it's named for, or a zip of the Tracks of a File the
    /// catalog has as one file.
    struct StaleTracks: Error {}

    /// What the server serves a File of several Tracks as at its whole-File
    /// route.
    static let trackZipType = "application/zip"

    /// What a queued Download needs next.
    enum Next: Equatable, Sendable {
        /// Its File downloads whole, at the File's own route: every File but
        /// an audiobook of several Tracks.
        case whole
        /// The Tracks still to download, from a File of several, in play
        /// order, and how much of it is here.
        case tracks([AudioTrack], Gathered)
        /// Every Track is here, and the folder is in the File's place now.
        case placed
        /// Nothing: the Download isn't queued anymore.
        case nothing
    }

    /// The finished Downloads of several Tracks whose folder doesn't hold
    /// every Track, whole: one played closed up would put every time after
    /// the gap in the wrong place, and sync it. Queued again, only what's
    /// gone downloads, and the File streams meanwhile.
    func incomplete() throws -> [Int] {
        let rows = try store.pool.read { db in
            try Row.fetchAll(db, sql: "SELECT file_id, file_type, catalog_tracks FROM downloads WHERE state = 'done' AND catalog_tracks != ''")
                .map { (fileID: $0["file_id"] as Int, fileType: $0["file_type"] as String, key: $0["catalog_tracks"] as String) }
        }
        return rows.filter { row in
            let stored = TrackList.stored(in: location(fileID: row.fileID, fileType: row.fileType))
            return TrackList.key(stored.map(\.track)) != row.key || stored.contains { DownloadCopies.size(of: $0.url) != $0.track.sizeBytes }
        }.map(\.fileID)
    }

    private static func size(of url: URL) -> Int {
        (try? FileManager.default.attributesOfItem(atPath: url.path)[.size] as? Int) ?? -1
    }

    /// For a queued Download of a File of several Tracks, deletes Tracks
    /// gathered that the File doesn't have anymore, and returns the ones
    /// still to download, or puts the Download in place once every Track is
    /// here.
    func next(fileID: Int) throws -> Next {
        try keepingReplaced { db, replaced in
            try advance(db, fileID: fileID, replaced: &replaced)
        }
    }

    /// Puts a Track's transfer with the others gathered for its File, then
    /// returns what its Download needs next, as `next` does. The transfer
    /// is the Track named name (`TrackList.name`), whatever its id is now;
    /// one the File doesn't have anymore, as after a Scan found it changed,
    /// is dropped. Bytes other than the Track's throw `StaleTracks`.
    func publishTrack(fileID: Int, name: String, from file: URL) throws -> Next {
        try keepingReplaced { db, replaced in
            guard let row = try queued(db, fileID: fileID) else { return .nothing }
            let tracks = try CatalogStore.fileTracks(db, fileID: fileID)
            if tracks.count > 1, let track = tracks.first(where: { TrackList.name($0) == name }) {
                let size = (try? FileManager.default.attributesOfItem(atPath: file.path)[.size] as? Int) ?? -1
                guard size == track.sizeBytes else { throw StaleTracks() }
                let staging = staging(fileID: fileID, fileType: row.fileType)
                try DownloadSessionDelegate.prepare(folder)
                try FileManager.default.createDirectory(at: staging, withIntermediateDirectories: true)
                let destination = staging.appendingPathComponent(TrackList.fileName(track, fileType: row.fileType))
                try? FileManager.default.removeItem(at: destination)
                try FileManager.default.moveItem(at: file, to: destination)
            }
            return try advance(db, fileID: fileID, replaced: &replaced)
        }
    }

    /// The File's Download, while it's on its way and its File is one this
    /// version can open: one that requires something it doesn't know now
    /// (ADR 0037) stops where it is, and the sync's cleanup removes it.
    private func queued(_ db: Database, fileID: Int) throws -> DownloadRow? {
        guard let row = try CatalogStore.download(db, fileID: fileID), row.state == .queued else { return nil }
        let unopenable = try Bool.fetchOne(db, sql: "SELECT 1 FROM book_files WHERE id = ? AND NOT \(CatalogStore.openableFile(""))",
                                           arguments: [fileID]) ?? false
        return unopenable ? nil : row
    }

    private func advance(_ db: Database, fileID: Int, replaced: inout Replaced?) throws -> Next {
        guard let row = try queued(db, fileID: fileID) else { return .nothing }
        let tracks = try CatalogStore.fileTracks(db, fileID: fileID)
        let staging = staging(fileID: fileID, fileType: row.fileType)
        guard tracks.count > 1 else {
            try? FileManager.default.removeItem(at: staging)
            return .whole
        }
        let names = tracks.map { TrackList.fileName($0, fileType: row.fileType) }
        let wanted = Set(names)
        var gathered = Set((try? FileManager.default.contentsOfDirectory(atPath: staging.path)) ?? [])
        for name in gathered where !wanted.contains(name) {
            try? FileManager.default.removeItem(at: staging.appendingPathComponent(name))
            gathered.remove(name)
        }
        // A replaced Download's Tracks that didn't change come from its old
        // copy, linked rather than copied, so only the changed ones download.
        let old = location(fileID: fileID, fileType: row.fileType)
        if DownloadCopies.isFolder(old) {
            for (track, name) in zip(tracks, names) where !gathered.contains(name) {
                let source = old.appendingPathComponent(name)
                // One cut short downloads again.
                guard DownloadCopies.size(of: source) == track.sizeBytes else { continue }
                try? FileManager.default.createDirectory(at: staging, withIntermediateDirectories: true)
                if (try? FileManager.default.linkItem(at: source, to: staging.appendingPathComponent(name))) != nil {
                    gathered.insert(name)
                }
            }
        }
        let missing = zip(tracks, names).filter { !gathered.contains($0.1) }.map(\.0)
        guard missing.isEmpty else {
            return .tracks(missing, DownloadCopies.gathered(tracks, missing: missing))
        }
        let size = names.reduce(0) { sum, name in
            sum + ((try? FileManager.default.attributesOfItem(atPath: staging.appendingPathComponent(name).path)[.size] as? Int) ?? 0)
        }
        guard try place(staging, row: row, sizeBytes: size, in: db, replaced: &replaced) != nil else { return .nothing }
        // What's on the device is the File's Tracks as they are now, which
        // may have changed since it was queued.
        try db.execute(sql: """
            UPDATE downloads SET catalog_tracks = ?, catalog_size = (SELECT size_bytes FROM book_files WHERE id = ?)
            WHERE file_id = ?
            """, arguments: [TrackList.key(tracks), fileID, fileID])
        return .placed
    }

    private static func gathered(_ tracks: [AudioTrack], missing: [AudioTrack]) -> Gathered {
        let total = tracks.reduce(0) { $0 + max(0, $1.sizeBytes) }
        return Gathered(done: total - missing.reduce(0) { $0 + max(0, $1.sizeBytes) }, total: total)
    }

    /// How much of a File of several Tracks is on the device, for transfers
    /// found from before this launch. Nil for any other File.
    func gathered(fileID: Int) -> Gathered? {
        guard let (tracks, fileType) = try? store.pool.read({ db -> ([AudioTrack], String?) in
            (try CatalogStore.fileTracks(db, fileID: fileID), try CatalogStore.download(db, fileID: fileID)?.fileType)
        }), let fileType, tracks.count > 1 else { return nil }
        let staging = staging(fileID: fileID, fileType: fileType)
        let missing = tracks.filter {
            !FileManager.default.fileExists(atPath: staging.appendingPathComponent(TrackList.fileName($0, fileType: fileType)).path)
        }
        return DownloadCopies.gathered(tracks, missing: missing)
    }

    /// Deletes copy if it's still the one in the File's place. A finished
    /// Download goes with it; one on its way, as a File's replacement, stays
    /// on its way without the copy.
    func discard(fileID: Int, copy: UUID) throws -> Discarded {
        try store.pool.write { db in
            guard let row = try CatalogStore.download(db, fileID: fileID), row.copy == copy else { return .nothing }
            try CatalogStore.discardCopy(db, fileID: fileID, finished: row.state == .done)
            try? FileManager.default.removeItem(at: location(fileID: fileID, fileType: row.fileType))
            return row.state == .done ? .download : .copy
        }
    }
}

/// What an interrupted transfer carries on from, one file per transfer
/// (`TransferKey`) in the Downloads folder, beside the request's URL it was
/// made for. It holds the request, sign-in included, so it stays out of the
/// database and out of backups.
enum DownloadResume {
    private static func resumeFolder(_ folder: URL) -> URL {
        folder.appendingPathComponent("Resume", isDirectory: true)
    }

    private static func url(_ key: TransferKey, in folder: URL) -> URL {
        resumeFolder(folder).appendingPathComponent("\(key.tag).resume")
    }

    private static func requestURL(_ key: TransferKey, in folder: URL) -> URL {
        url(key, in: folder).appendingPathExtension("request")
    }

    /// The transfer a file in the Resume folder is for, what it carries on
    /// from or the URL that was made for.
    static func key(name: String) -> TransferKey? {
        let name = name.hasSuffix(".request") ? String(name.dropLast(".request".count)) : name
        guard name.hasSuffix(".resume") else { return nil }
        return TransferKey(tag: String(name.dropLast(".resume".count)))
    }

    /// Keeps data, made for a request to made.
    static func save(_ data: Data, _ key: TransferKey, madeAt made: URL?, in folder: URL) {
        let url = url(key, in: folder)
        // Data saved before for another transfer goes with its bytes.
        if let old = try? Data(contentsOf: url), partialFile(old) != partialFile(data) { discard(old) }
        try? DownloadSessionDelegate.prepare(folder)
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: false)
        try? data.write(to: url, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        let request = requestURL(key, in: folder)
        if let made {
            try? Data(made.absoluteString.utf8).write(to: request, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
        } else {
            try? FileManager.default.removeItem(at: request)
        }
    }

    /// Whether a transfer's data is kept.
    static func has(_ key: TransferKey, in folder: URL) -> Bool {
        FileManager.default.fileExists(atPath: url(key, in: folder).path)
    }

    /// The transfer's, used once: if it's no good, the next try starts over.
    /// Only when it was made for a request to the same URL as request: iOS
    /// carries a transfer on at the address it was made against, which may
    /// not be the address in use, or may be another server now.
    static func take(_ key: TransferKey, in folder: URL, at request: URL) -> Data? {
        let url = url(key, in: folder)
        let made = requestURL(key, in: folder)
        defer {
            try? FileManager.default.removeItem(at: url)
            try? FileManager.default.removeItem(at: made)
        }
        guard let data = try? Data(contentsOf: url) else { return nil }
        guard let madeFor = try? String(contentsOf: made, encoding: .utf8), madeFor == request.absoluteString else {
            discard(data)
            return nil
        }
        return data
    }

    /// Deletes what fileID's transfers left, but keeping's.
    static func prune(fileID: Int, keeping: Set<TransferKey>, in folder: URL) {
        prune(in: folder) { key in key.map { $0.fileID == fileID && !keeping.contains($0) } ?? false }
    }

    /// Deletes what the transfers unwanted picks left, with the bytes they
    /// received. A name that isn't a transfer's comes as nil.
    static func prune(in folder: URL, where unwanted: (TransferKey?) -> Bool) {
        let resume = resumeFolder(folder)
        for name in (try? FileManager.default.contentsOfDirectory(atPath: resume.path)) ?? [] where unwanted(key(name: name)) {
            let url = resume.appendingPathComponent(name)
            if name.hasSuffix(".resume"), let data = try? Data(contentsOf: url) { discard(data) }
            try? FileManager.default.removeItem(at: url)
        }
    }

    /// How many bytes data carries on from, which iOS kept for its
    /// transfer, or nil when they're gone or it doesn't say.
    static func keptBytes(_ data: Data) -> Int64? {
        guard let partial = partialFile(data),
              let size = (try? FileManager.default.attributesOfItem(atPath: partial.path))?[.size] as? NSNumber else { return nil }
        return size.int64Value
    }

    /// How many bytes the transfer's kept data carries on from, leaving it
    /// there, or nil with none.
    static func keptBytes(_ key: TransferKey, in folder: URL) -> Int64? {
        (try? Data(contentsOf: url(key, in: folder))).flatMap(keptBytes)
    }

    /// Drops data a transfer stopped with, deleting the bytes it received:
    /// iOS keeps them in the app's temporary folder for the data to carry
    /// on from, and leaves them there when the data goes unused.
    static func discard(_ data: Data) {
        guard let partial = partialFile(data) else { return }
        try? FileManager.default.removeItem(at: partial)
    }

    /// The file in the app's temporary folder that data carries on from,
    /// where iOS keeps a stopped background transfer's bytes. Only one iOS
    /// named for a transfer, whatever the data says.
    private static func partialFile(_ data: Data) -> URL? {
        var info: [String: Any]?
        if let unarchiver = try? NSKeyedUnarchiver(forReadingFrom: data) {
            let classes = [NSDictionary.self, NSArray.self, NSString.self, NSNumber.self, NSData.self, NSDate.self]
            info = (unarchiver.decodeObject(of: classes, forKey: "NSKeyedArchiveRootObjectKey")
                ?? unarchiver.decodeObject(of: classes, forKey: NSKeyedArchiveRootObjectKey)) as? [String: Any]
            unarchiver.finishDecoding()
        }
        if info == nil {
            info = (try? PropertyListSerialization.propertyList(from: data, format: nil)) as? [String: Any]
        }
        let named = (info?["NSURLSessionResumeInfoTempFileName"] as? String)
            ?? (info?["NSURLSessionResumeInfoLocalPath"] as? String).map { ($0 as NSString).lastPathComponent }
        guard let name = named, name.hasPrefix("CFNetworkDownload_"), !name.contains("/") else { return nil }
        return FileManager.default.temporaryDirectory.appendingPathComponent(name)
    }
}

/// Every background session this process opened, by identifier, kept open
/// for its life. iOS allows one session per identifier, so an account
/// switched away from and back to, or signed in to again, reuses its
/// sessions, pointed at its current manager.
final class DownloadSessions: Sendable {
    static let shared = DownloadSessions()

    private struct Entry: Sendable {
        let session: URLSession
        let delegate: DownloadSessionDelegate
    }

    private let open = OSAllocatedUnfairLock<[String: Entry]>(initialState: [:])

    func session(identifier: String, sink: DownloadSessionDelegate.Sink,
                 make: @escaping @Sendable (String, DownloadSessionDelegate) -> URLSession) -> URLSession {
        open.withLock { open in
            if let entry = open[identifier] {
                entry.delegate.point(at: sink)
                return entry.session
            }
            let delegate = DownloadSessionDelegate(sink: sink)
            let session = make(identifier, delegate)
            open[identifier] = Entry(session: session, delegate: delegate)
            return session
        }
    }

    /// The manager a session's events go to now.
    func owner(of identifier: String) -> ObjectIdentifier? {
        open.withLock { $0[identifier]?.delegate.owner }
    }

}

/// Receives a background session's events, off the main actor. A finished
/// transfer has to be moved before this returns, since iOS deletes it
/// after, so that part happens here; the rest goes to the manager.
final class DownloadSessionDelegate: NSObject, URLSessionDownloadDelegate, Sendable {
    enum Event: Sendable {
        case progress(TransferKey, TransferID, Double)
        /// kept is false when the Download was removed while it ran.
        case finished(TransferKey, TransferID, kept: Bool)
        /// One of a multi-Track File's Tracks arrived, with more to come.
        case trackArrived(TransferKey, TransferID)
        /// The server answered with an error that trying again won't fix.
        case refused(TransferKey, TransferID, APIError)
        /// The transfer stopped before it finished, with what to carry on
        /// from and the request's address, which it holds.
        case stopped(TransferKey, TransferID, Error, Data?, URL?)
        /// iOS handed over every event of a background launch for the
        /// session named.
        case backgroundEventsFinished(String)
    }

    /// Where events go: the account's Downloads, and its manager.
    struct Sink: Sendable {
        let owner: ObjectIdentifier
        let copies: DownloadCopies
        let send: @Sendable (Event) -> Void
    }

    private let sink: OSAllocatedUnfairLock<Sink>

    init(sink: Sink) {
        self.sink = OSAllocatedUnfairLock(initialState: sink)
    }

    func point(at sink: Sink) {
        self.sink.withLock { $0 = sink }
    }

    var owner: ObjectIdentifier { current.owner }

    private var current: Sink { sink.withLock { $0 } }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didFinishDownloadingTo location: URL) {
        guard let key = TransferKey(tag: downloadTask.taskDescription) else { return }
        let id = TransferID(downloadTask, in: session)
        let sink = current
        do {
            try DownloadSessionDelegate.checkOrigin(downloadTask)
            try APIClient.checkDownloaded(location, response: downloadTask.response)
        } catch let error as APIError {
            // A Track the server doesn't have by its id may have a new one
            // after a Scan, which the next sync brings: it's tried again.
            sink.send(DownloadRules.retries(error) || DownloadRules.catalogStale(key, error)
                      ? .stopped(key, id, error, nil, nil) : .refused(key, id, error))
            return
        } catch {
            sink.send(.stopped(key, id, error, nil, nil))
            return
        }
        do {
            if let track = key.track {
                switch try sink.copies.publishTrack(fileID: key.fileID, name: track, from: location) {
                case .placed:
                    sink.send(.finished(key, id, kept: true))
                case .tracks:
                    sink.send(.trackArrived(key, id))
                case .whole, .nothing:
                    sink.send(.finished(key, id, kept: false))
                }
                return
            }
            // Not kept when it was removed meanwhile, or finished another
            // way, as by opening it in the reader.
            let kept = try sink.copies.publish(fileID: key.fileID, from: location,
                                               mimeType: downloadTask.response?.mimeType) != nil
            sink.send(.finished(key, id, kept: kept))
        } catch {
            sink.send(.stopped(key, id, error, nil, nil))
        }
    }

    /// A background session follows every redirect itself, without asking
    /// its delegate, so a download that ended up anywhere `RedirectPolicy`
    /// wouldn't follow isn't the File.
    static func checkOrigin(_ task: URLSessionTask) throws {
        guard let asked = task.originalRequest?.url, let answered = task.response?.url,
              asked.host() != answered.host() || asked.scheme != answered.scheme || asked.port != answered.port,
              !RedirectPolicy.allows(from: asked, to: answered)
        else { return }
        throw APIError.server(status: 307, message: "redirected to \(answered.host() ?? "another server")")
    }

    /// Makes the Downloads folder, kept out of iCloud backup: its Files can
    /// all be downloaded again. Only inside the account's folder: an account
    /// removed while a transfer ended, as for a server set up again, has its
    /// folder deleted, and this mustn't make it again.
    static func prepare(_ folder: URL) throws {
        guard !FileManager.default.fileExists(atPath: folder.path) else { return }
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: false)
        var values = URLResourceValues()
        values.isExcludedFromBackup = true
        var folder = folder
        try folder.setResourceValues(values)
    }

    func urlSession(_ session: URLSession, downloadTask: URLSessionDownloadTask, didWriteData bytesWritten: Int64,
                    totalBytesWritten: Int64, totalBytesExpectedToWrite: Int64) {
        guard let key = TransferKey(tag: downloadTask.taskDescription), totalBytesExpectedToWrite > 0 else { return }
        // Only each whole percent, so a fast transfer doesn't flood the
        // main actor.
        let before = (totalBytesWritten - bytesWritten) * 100 / totalBytesExpectedToWrite
        let now = totalBytesWritten * 100 / totalBytesExpectedToWrite
        guard now != before else { return }
        current.send(.progress(key, TransferID(downloadTask, in: session), Double(totalBytesWritten) / Double(totalBytesExpectedToWrite)))
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard let error, let key = TransferKey(tag: task.taskDescription) else { return }
        let resumeData = (error as NSError).userInfo[NSURLSessionDownloadTaskResumeData] as? Data
        current.send(.stopped(key, TransferID(task, in: session), error, resumeData, task.originalRequest?.url))
    }

    func urlSessionDidFinishEvents(forBackgroundURLSession session: URLSession) {
        current.send(.backgroundEventsFinished(session.configuration.identifier ?? ""))
    }
}
