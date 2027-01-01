import BackgroundTasks
import Foundation
import Network
import Observation
import os
import ShishoAPI
import UIKit

/// The signed-in account and everything that works on it: its HTTP layer,
/// its copy of the catalog, its sync, and its covers.
final class AccountSession {
    let account: Account
    let client: APIClient
    let store: CatalogStore
    let sync: SyncEngine
    let pageLists: PageLists
    let covers: CoverCache
    let downloadCovers: DownloadCovers
    let downloads: DownloadManager

    /// The capabilities the server listed in its last response, which any
    /// thread may read.
    let capabilities: OSAllocatedUnfairLock<[String]>

    @MainActor
    init(account: Account, credential: String, onCapabilities: @escaping @Sendable ([String]) -> Void,
         onFeedProgress: @escaping @MainActor @Sendable (FeedProgress?) -> Void = { _ in },
         onServerReplaced: (@Sendable () -> Void)? = nil, protocolClasses: [AnyClass] = []) throws {
        self.account = account
        let capabilities = OSAllocatedUnfairLock(initialState: account.capabilities)
        self.capabilities = capabilities
        // None of its addresses is used until a check finds which answers as
        // its server.
        client = APIClient(
            addresses: account.addresses, credential: credential, instanceID: account.instanceID, appProtocol: account.appProtocol,
            onCapabilities: { listed in
                capabilities.withLock { $0 = listed }
                onCapabilities(listed)
            },
            onServerReplaced: onServerReplaced, protocolClasses: protocolClasses
        )
        try FileManager.default.createDirectory(at: account.folder, withIntermediateDirectories: true)
        store = try CatalogStore(path: AccountData(accountID: account.id).catalogPath)
        let pageLists = PageLists(client: client, store: store) { capabilities.withLock { $0 } }
        self.pageLists = pageLists
        sync = SyncEngine(client: client, store: store, deviceID: account.deviceID, capabilities: { capabilities.withLock { $0 } },
                          pageLists: pageLists, onProgress: onFeedProgress)
        covers = CoverCache(client: client, accountID: account.id, renderKey: account.thumbnailRenderKey)
        downloadCovers = DownloadCovers(client: client, store: store, covers: covers, gridSize: CoverCache.gridSize)
        downloads = DownloadManager(account: account, client: client, store: store)
        // A File queued gets its covers, and a CBZ its pages, while the
        // connection that queued it is likely still there, and again once it
        // arrives if that failed, so it shows and opens offline.
        downloads.onQueuedOrArrived = { [weak self] in
            Task { await pageLists.fetchMissing() }
            self?.fetchDownloadCovers()
        }
        downloads.onFetchedToOpen = { [weak self] in self?.fetchDownloadCovers() }
    }

    @MainActor private var coverFetches: [UUID: UIBackgroundTaskIdentifier] = [:]

    /// Fetches the covers of Downloads that aren't on the device. In the
    /// background, as when iOS wakes the app for a Download that arrived, it
    /// gets the time to finish rather than being suspended partway.
    @MainActor
    func fetchDownloadCovers() {
        let key = UUID()
        coverFetches[key] = UIApplication.shared.beginBackgroundTask(withName: "Covers") { [weak self] in
            self?.endCoverFetch(key)
        }
        Task {
            await downloadCovers.fetchMissing()
            endCoverFetch(key)
        }
    }

    @MainActor
    private func endCoverFetch(_ key: UUID) {
        guard let task = coverFetches.removeValue(forKey: key), task != .invalid else { return }
        UIApplication.shared.endBackgroundTask(task)
    }
}

/// What the last sync found, shown above the Library until the next one
/// finishes.
enum SyncStatus: Equatable {
    case idle
    /// The device has no network, or the server couldn't be reached; the
    /// copy on the device still works.
    case offline
    /// iOS keeps the app off the local network, where the server is.
    case localNetworkDenied
    /// The server and the app don't share a protocol. Syncing waits for an
    /// update; everything on the device keeps working (ADR 0020).
    /// appTooOld says the update is the app's.
    case versionGap(String, appTooOld: Bool)
    case failed(String)
}

@MainActor
@Observable
final class AppModel {
    /// The one model, which the phone's screen and CarPlay share. CarPlay
    /// can launch the app with no screen, so whichever comes first makes it.
    static let shared = AppModel()

    private let accounts = AccountStore()
    /// Each account's color and icon on this device.
    let looks = AccountLooks()

    private(set) var session: AccountSession? {
        didSet { sessionChanged(from: oldValue) }
    }
    private(set) var syncStatus: SyncStatus = .idle
    /// The capabilities the signed-in account's server listed last, so a
    /// feature that needs one stays hidden on a server that doesn't list it
    /// (ADR 0020). Protocol 1 has none beyond its baseline.
    private(set) var capabilities: Set<String> = []
    /// The signed-in account's audiobook player.
    private(set) var player: AudioPlayer?
    /// Now Playing is open.
    var showingPlayer = false {
        didSet {
            nowPlayingOnScreen(phoneInFront)
            bookOpenChanged(wasOpen: reader != nil || oldValue)
        }
    }
    /// A keyboard is up, whatever its height, with or without the bar of
    /// next, previous, and Done above it: the mini player sits on it rather
    /// than above the tab bar it covers (MainTabs).
    var keyboardShowing = false
    /// The ebook open in the reader, which records reading whatever the
    /// screen does, as the player records listening.
    private(set) var reader: OpenReader? {
        didSet { bookOpenChanged(wasOpen: oldValue != nil || showingPlayer) }
    }
    /// The tab showing, and each tab's navigation: the pages pushed on it.
    var tab: AppTab = .home
    /// The Related tab a Book opened from the Related panel starts on, as
    /// the web carries its tab along the panel's links. The Book's page takes
    /// it when it opens.
    var relatedTabForNextBook: String?
    /// Each tab's pages, and which tabs' searches are active.
    var navigation = TabNavigation()
    var libraryPath: [Route] {
        get { navigation.path(.library) }
        set { navigation.setPath(newValue, on: .library) }
    }
    var homePath: [Route] {
        get { navigation.path(.home) }
        set { navigation.setPath(newValue, on: .home) }
    }
    var listsPath: [Route] {
        get { navigation.path(.lists) }
        set { navigation.setPath(newValue, on: .lists) }
    }
    var downloadsPath: [Route] {
        get { navigation.path(.downloads) }
        set { navigation.setPath(newValue, on: .downloads) }
    }
    /// The Account sheet is open.
    var showingAccount = false
    /// The sign-in sheet for adding another account is open.
    var addingAccount = false
    /// The Library picked in the Library, kept for each account, or 0 for
    /// every Library. An account with none picked on this device opens on
    /// the user's default Library once its first copy arrives
    /// (`LibraryChoice`).
    var libraryID = 0 {
        didSet {
            guard let session, libraryID != oldValue else { return }
            if !restoringLibrary {
                UserDefaults.standard.set(libraryID, forKey: AccountData(accountID: session.account.id).libraryIDKey)
            }
            loadSort()
            // Filters belong to the Library they were picked in, as the web
            // drops them with the Library's address: another Library's
            // genres and tags would match nothing here.
            filter = LibraryFilter()
        }
    }
    /// Set while an account's kept Library is put back, which isn't a pick.
    @ObservationIgnored private var restoringLibrary = false
    /// What the Library grid is narrowed to, for the account showing.
    var filter = LibraryFilter()
    /// The order picked on this device for the Library showing, in the sort
    /// parameter form, or nil for the one the user saved on the web. It's
    /// kept for each account and Library.
    var sortSpec: String? {
        didSet {
            guard let session else { return }
            UserDefaults.standard.set(sortSpec, forKey: sortKey(session))
        }
    }

    private func sortKey(_ session: AccountSession) -> String {
        AccountData(accountID: session.account.id).sortKey(libraryID: libraryID)
    }

    /// The order picked on this device for a Library of the account showing,
    /// or nil for the one saved on the web.
    func sortSpec(libraryID: Int) -> String? {
        session.flatMap { AccountData(accountID: $0.account.id).pickedSort(libraryID: libraryID) }
    }

    private func loadSort() {
        let spec = sortSpec(libraryID: libraryID)
        if spec != sortSpec { sortSpec = spec }
    }
    private let syncs = SyncRunner()
    var isSyncing: Bool { syncs.isRunning || isSigningOut }
    /// How far the sync running has got through a download longer than a
    /// page of the feed, as the first one after signing in is.
    private var feedProgress: FeedProgress?
    /// The download's progress while its sync runs; a sync stopped, as by
    /// the network going, shows none.
    var downloadProgress: FeedProgress? { syncs.isRunning ? feedProgress : nil }
    /// The account showing is being signed out, sending its unsent changes.
    var isSigningOut: Bool { session.map { signingOut.contains($0.account.id) } == true }
    /// False while the device has no network at all, as in airplane mode
    /// without Wi-Fi, so a sync says so at once instead of waiting on a
    /// request that can't go anywhere.
    private var networkAvailable = true
    /// The network the device was last on, nil before the first update.
    @ObservationIgnored private var network: DeviceNetwork?
    /// Set when the server ended this installation's sign-in, for the
    /// sign-in screen to explain.
    private(set) var signedOutAccount: Account?
    /// The account signed out because the server at its address is no longer
    /// the one it was made on, which the sign-in screen explains instead.
    private(set) var serverReplacedAccountID: String?
    /// An account the server signed out while another took over, which the
    /// tabs' notices say until dismissed or it signs in again.
    private(set) var endedSignIn: Account?

    init() {
        ReaderPagePool.loadPreviewSupport()
        // The primary account opens before anything shows, so the one the
        // app was on when it ended never does.
        if let current = accounts.launching(hasCredential: { Keychain.credential(for: $0) != nil }) {
            if current.signedOut {
                signedOutAccount = current
            } else if let credential = Keychain.credential(for: current.id) {
                session = try? openSession(account: current, credential: credential)
            }
        }
        Task { [weak self] in
            for await path in NWPathMonitor() {
                self?.networkChanged(available: path.status != .unsatisfied,
                                     wifi: (path.usesInterfaceType(.wifi) || path.usesInterfaceType(.wiredEthernet))
                                         && !path.isExpensive && !path.isConstrained,
                                     network: DeviceNetwork(path))
            }
        }
        // Read at launch, so an install from before the Keychain kept them
        // puts its id there, and notes where its credentials came from,
        // before the app can be deleted and installed again.
        _ = Installation.id
        let kept = Dictionary(Keychain.keptCredentials().map { ($0.accountID, $0) }, uniquingKeysWith: { first, _ in first })
        for account in accounts.accounts {
            if let credential = kept[account.id], let origin = Self.credentialOrigin(of: account), credential.origin != origin {
                Keychain.noteOrigin(origin, for: account.id)
            }
        }
        // Observers don't run for what init sets.
        sessionChanged(from: nil)
        let device = Installation.deviceName
        Task {
            await Diagnostics.shared.log(.app, "launched \(Installation.appVersion) on \(device), iOS \(UIDevice.current.systemVersion)")
        }
        #if DEBUG
        if session == nil, let harness = HarnessSignIn.launched {
            Task { [weak self] in
                do {
                    try await self?.signIn(server: harness.server, username: harness.username, password: harness.password)
                } catch {
                    await Diagnostics.shared.log(.app, "the harness's sign-in failed: \(Diagnostics.describe(error))")
                }
            }
        }
        #endif
    }

    /// A new session gets its own player, which picks up where the last
    /// launch left off; the old one stops, recording what was listened.
    private func sessionChanged(from old: AccountSession?) {
        guard old !== session else { return }
        player?.stop()
        player = nil
        showingPlayer = false
        closeReader()
        // Another account's transfers stop where they are, and carry on
        // when it's back.
        old?.downloads.stop()
        if let old { Task { await old.downloadCovers.stop() } }
        navigation = TabNavigation()
        // The last tab tap's pages were the old account's.
        tabTaps.forget()
        showingAccount = false
        stopPrefetching()
        stopChecking()
        preferredAddressChecks?.cancel()
        preferredAddressChecks = nil
        feedProgress = nil
        restoringLibrary = true
        libraryID = session.map { UserDefaults.standard.integer(forKey: AccountData(accountID: $0.account.id).libraryIDKey) } ?? 0
        restoringLibrary = false
        capabilities = Set(session?.capabilities.withLock { $0 } ?? [])
        filter = LibraryFilter()
        loadSort()
        if let session {
            let player = AudioPlayer(session: session) { [weak self] in
                Task { await self?.syncNow() }
            }
            self.player = player
            player.restore()
            session.downloads.onChange = { [weak self] fileID in
                self?.player?.downloadChanged(fileID: fileID)
            }
            let accountID = session.account.id
            let needsSync = { [weak self] (recheckProtocol: Bool) in
                if recheckProtocol { self?.protocolCheckedAt[accountID] = nil }
                Task { await self?.syncNow() }
            }
            session.downloads.onNeedsSync = needsSync
            player.onNeedsSync = needsSync
            // Now Playing closes rather than showing nothing.
            player.onFileGone = { [weak self] in self?.showingPlayer = false }
            session.downloads.networkChanged(to: downloadNetwork)
            // The account's server: reachable until a request or a check
            // says not, on whatever network the device has.
            session.client.reachability.networkChanged(available: networkAvailable)
            let opened = ObjectIdentifier(session)
            session.client.reachability.observe { [weak self] connection in
                Task { @MainActor in
                    // Not for an account since switched away from.
                    guard let self, let current = self.session, ObjectIdentifier(current) == opened else { return }
                    self.connectionChanged(to: connection)
                }
            }
            connection = session.client.reachability.connection
            session.client.observeAddress { [weak self] _ in
                Task { @MainActor in
                    guard let self, let current = self.session, ObjectIdentifier(current) == opened else { return }
                    // As it is now: changes from different threads can
                    // arrive out of order.
                    self.addressChanged(to: current.client.addressInUse, in: current)
                }
            }
            session.client.observeOtherServer { [weak self] address in
                Task { @MainActor in
                    guard let self, let current = self.session, ObjectIdentifier(current) == opened else { return }
                    let reason = "another server answered at its address"
                    current.downloads.stopTransfers(where: { APIClient.url($0, isAt: address) }, because: reason)
                    self.player?.stopStream(where: { APIClient.url($0, isAt: address) }, because: reason)
                }
            }
            addressInUse = session.client.addressInUse
            addressShown = ShownAddress()
            addressShown.inUse(addressInUse)
            // Which address answers is found at once, so the first requests
            // don't wait on it.
            if networkAvailable { checkServer() }
        } else {
            connection = networkAvailable ? .online : .offline
            addressInUse = nil
            addressShown = ShownAddress()
        }
        updatePreferredAddressChecks()
    }

    // MARK: - Server Addresses

    /// The address the account showing uses now, or nil while none answers
    /// as its server, as the Account sheet shows.
    private(set) var addressInUse: URL?
    /// The address the Account sheet shows in use, which stays through the
    /// check after a network change.
    private(set) var addressShown = ShownAddress()
    /// Checks again now and then while a less preferred address is in use,
    /// so a moment without the preferred one doesn't keep the app on another
    /// until the network next changes.
    @ObservationIgnored private var preferredAddressChecks: Task<Void, Never>?
    static let preferredAddressCheckInterval: Duration = .seconds(3 * 60)

    /// The account showing, as last saved, which a session's copy may not be.
    var currentAccount: Account? {
        _ = accountsChanged
        return session.flatMap { stored($0.account.id) }
    }

    private func addressChanged(to address: URL?, in session: AccountSession) {
        addressShown.inUse(address)
        guard address != addressInUse else { return }
        addressInUse = address
        // A sync that failed at the address before goes again at this one.
        if address != nil, syncStatus == .offline {
            Task { await syncNow() }
        }
        if let address {
            Task { await Diagnostics.shared.log(.app, "using address \(currentAccount?.addresses.firstIndex(of: address).map { $0 + 1 } ?? 0)") }
        }
        // What waited for an address starts at the one in use.
        session.downloads.addressChanged()
        player?.addressChanged(to: address)
        updatePreferredAddressChecks()
    }

    private func updatePreferredAddressChecks() {
        guard let session, let addressInUse, let first = currentAccount?.addresses.first, addressInUse != first else {
            preferredAddressChecks?.cancel()
            preferredAddressChecks = nil
            return
        }
        guard preferredAddressChecks == nil else { return }
        let client = session.client
        preferredAddressChecks = Task {
            while !Task.isCancelled {
                do {
                    try await Task.sleep(for: AppModel.preferredAddressCheckInterval)
                } catch {
                    return
                }
                await client.checkServer()
            }
        }
    }

    /// What adding an address to the account showing did.
    enum AddedAddress: Equatable {
        case saved
        /// Kept, though it didn't answer now.
        case savedUnreachable
        /// It's another Shisho server's address.
        case refused
        case alreadyListed
        /// It isn't an address, as the message says.
        case invalid(String)
    }

    /// Adds an address to the account showing, after asking it which server
    /// it is: another server's is refused, and one that doesn't answer is
    /// kept, to use whenever it does. Nil when it was canceled, or the
    /// account closed, while the address was asked.
    func addAddress(_ text: String) async -> AddedAddress? {
        guard let session, let account = currentAccount else { return nil }
        let address: URL
        do {
            address = try ServerAddress(text).url
        } catch let problem as ServerAddress.Problem {
            return .invalid(Messages.address(problem))
        } catch {
            return .invalid(error.localizedDescription)
        }
        guard !account.addresses.contains(address) else { return .alreadyListed }
        let probe = await session.client.probe(address)
        let adding = ServerAddresses.adding(ServerAddresses.answer(instance: probe.instance, account: account.instanceID))
        if adding == .refused {
            return .refused
        }
        // As saved now, which may have changed while it was asked.
        guard !Task.isCancelled, self.session === session, let latest = currentAccount else { return nil }
        guard !latest.addresses.contains(address) else { return .alreadyListed }
        saveAddresses(latest.addresses + [address])
        return adding == .saved ? .saved : .savedUnreachable
    }

    /// Removes one of the account showing's addresses, unless it's the last.
    func removeAddress(_ address: URL) {
        guard let account = currentAccount, account.addresses.count > 1 else { return }
        saveAddresses(account.addresses.filter { $0 != address })
    }

    /// Moves one of the account showing's addresses up (-1) or down (1) the
    /// order of preference.
    func moveAddress(_ address: URL, by offset: Int) {
        guard let account = currentAccount, let index = account.addresses.firstIndex(of: address) else { return }
        saveAddresses(ServerAddresses.moved(account.addresses, from: index, by: offset))
    }

    private func saveAddresses(_ list: [URL]) {
        guard let session, var account = currentAccount, !list.isEmpty, list != account.addresses else { return }
        account.addresses = list
        guard accounts.save(account, makeCurrent: false) else { return }
        if let origin = Self.credentialOrigin(of: account) { Keychain.noteOrigin(origin, for: account.id) }
        accountsChanged += 1
        session.client.setAddresses(list)
        session.downloads.addressesListed()
        addressInUse = session.client.addressInUse
        addressShown.inUse(addressInUse)
        updatePreferredAddressChecks()
        checkServer()
    }

    // MARK: - Connection

    /// Whether the account's server can be reached, which every screen
    /// shows: things not on the device say at once that they need a
    /// connection rather than trying and waiting.
    private(set) var connection: Connection = .online
    /// Checks the server every so often while it can't be reached.
    @ObservationIgnored private var checking: Task<Void, Never>?
    @ObservationIgnored private var active = true
    /// CarPlay is showing, which, like the app being in front, keeps
    /// checking a server that can't be reached.
    @ObservationIgnored private var carPlayShowing = false

    private func connectionChanged(to new: Connection) {
        let old = connection
        connection = new
        player?.connectionChanged(new)
        reader?.connectionChanged(new)
        switch new {
        case .online:
            stopChecking()
            // Back: what waited goes now.
            if old != .online { Task { await syncNow() } }
        case .offline:
            stopChecking()
            // A sync in flight can't finish; it would only time out.
            syncs.stop()
            syncStatus = .offline
        case .unreachable:
            syncs.stop()
            syncStatus = .offline
            startChecking()
        }
    }

    /// Whether a File can be listened to or read now: it's on the device, or
    /// the server can be reached, or it's already playing.
    func canOpen(fileID: Int) -> Bool {
        ConnectionRules.canOpen(connection: connection,
                                downloaded: connection != .online && session?.downloads.localFile(fileID: fileID) != nil,
                                playing: player?.file?.fileID == fileID && player?.isPlaying == true)
    }

    /// Asks the server whether it answers now, quickly.
    private func checkServer() {
        guard let session else { return }
        Task { await session.client.checkServer() }
    }

    /// While the server can't be reached and the app is in front, asks it
    /// again every so often, so the app notices it's back without anyone
    /// waiting on a request.
    private func startChecking() {
        guard checking == nil, active || carPlayShowing, let session else { return }
        checking = Task { [weak self] in
            while !Task.isCancelled {
                if await session.client.checkServer() { break }
                try? await Task.sleep(for: .seconds(20))
            }
            self?.checking = nil
        }
    }

    private func stopChecking() {
        checking?.cancel()
        checking = nil
    }

    /// Audio was playing when the app went to the background.
    @ObservationIgnored private var playingInBackground = false

    func didEnterBackground() {
        playingInBackground = player?.isPlaying == true
        reader?.background()
        active = false
        session?.downloads.handOver()
        stopOpenBookSyncs()
        nowPlayingOnScreen(false)
        if !carPlayShowing { stopChecking() }
    }

    // MARK: - CarPlay

    /// CarPlay connected, perhaps launching the app with no screen: the
    /// server is checked as it is with the app in front, and synced, since
    /// nothing else has asked for the places of other devices yet.
    func carPlayConnected() {
        carPlayShowing = true
        checkConnection()
        Task { await syncNow() }
    }

    /// CarPlay went, as when the car turns off, with the app perhaps never
    /// on screen: what was listened goes now, and the background refresh
    /// sends it later if the server can't be reached from the car.
    func carPlayDisconnected() {
        carPlayShowing = false
        if !active { stopChecking() }
        scheduleBackgroundRefresh()
        Task { await syncNow() }
    }

    /// Asks the server now, and keeps asking while it can't be reached, as
    /// when CarPlay is asked to stream with the server out of reach.
    func checkConnection() {
        guard connection != .online else { return }
        checkServer()
        if connection == .unreachable { startChecking() }
    }

    /// The app is leaving the screen, perhaps to be swiped away, which skips
    /// the background: reading time ends here, and goes on if the reader is
    /// back within 30 seconds.
    func didResignActive() {
        reader?.background()
    }

    /// Coming back while the audio played on, as by tapping it on the lock
    /// screen or in Control Center, opens Now Playing, where its controls
    /// are. iOS doesn't say which of those brought the app back.
    func didBecomeActive() {
        reader?.foreground()
        session?.downloads.resume()
        active = true
        // Counted again from now: a place sent as the app came back may
        // still be on its way.
        startOpenBookSyncs()
        checkConnection()
        // The network may have changed while the app was away, and with it
        // which address answers.
        if connection == .online, (currentAccount?.addresses.count ?? 0) > 1 {
            checkServer()
        }
        // Not over the reader, which was open as the audio played on.
        if playingInBackground, reader == nil, player?.isPlaying == true, player?.file != nil {
            showingPlayer = true
        }
        playingInBackground = false
        nowPlayingOnScreen(true)
    }

    /// Closes Now Playing onto book's page in the tab showing, pushing it
    /// unless it's showing.
    func showBook(_ book: BookSummary) {
        showFromPlayer(.book(book))
    }

    /// Opens a Book from one of its own pages, such as a File's: back to it
    /// when it's the screen before, rather than a second copy on top.
    func returnToBook(_ book: BookSummary) {
        let path = navigation.path(tab)
        if path.count >= 2, case .book(let previous) = path[path.count - 2], previous.id == book.id {
            navigation.popLast(tab)
        } else {
            push(.book(book))
        }
    }

    /// Goes back to tab's first screen.
    func popToRoot(_ tab: AppTab) {
        navigation.popToRoot(tab)
    }

    /// Away from the page of a List just deleted.
    func leaveDeletedList() {
        navigation.leaveDeletedList(on: tab)
    }

    /// Asks a tab's first screen to scroll to its top; each ask is a new
    /// number, which the screen watches.
    private(set) var scrollToTop: [AppTab: Int] = [:]

    /// Taps on the tab bar that came with swiping out of the app or back in.
    @ObservationIgnored private var tabTaps = TabTapGuard()

    private var tabState: TabTapGuard.State {
        TabTapGuard.State(tab: tab, navigation: navigation)
    }

    /// A tab tapped on the tab bar: shown, or, already showing, back to its
    /// first screen or its top, unless the tap came with a swipe out of the
    /// app or back into it.
    func tapTab(_ tab: AppTab) {
        let now = ProcessInfo.processInfo.systemUptime
        guard tabTaps.allows(at: now) else { return }
        let before = tabState
        if self.tab == tab {
            reselect(tab)
        } else {
            self.tab = tab
        }
        tabTaps.tapped(from: before, to: tabState, at: now)
    }

    /// The phone's screen is leaving: a tab tapped by the swipe away is
    /// undone. MainTabs says so from the phone's own scene, since CarPlay
    /// keeps the app active with the phone's screen gone.
    func tabBarLeaving(background: Bool) {
        if let before = tabTaps.resigned(at: ProcessInfo.processInfo.systemUptime, showing: tabState) {
            tab = before.tab
            navigation = before.navigation
        }
        if background { tabTaps.enteredBackground() }
    }

    /// The phone's screen is back in front.
    func tabBarBack() {
        tabTaps.becameActive(at: ProcessInfo.processInfo.systemUptime)
    }

    /// The tab showing, tapped again: back to its first screen, or on it,
    /// back to its top, as a native tab bar does.
    private func reselect(_ tab: AppTab) {
        if navigation.path(tab).isEmpty {
            scrollToTop[tab, default: 0] += 1
        } else {
            popToRoot(tab)
        }
    }

    /// Closes Now Playing onto route's page in the tab showing, pushing it
    /// unless it's the page under the player.
    func showFromPlayer(_ route: Route) {
        showingPlayer = false
        if navigation.path(tab).last.map({ !$0.isSamePage(as: route) }) ?? true {
            push(route)
        }
    }

    /// Opens route on the tab showing.
    func push(_ route: Route) {
        navigation.push(route, on: tab)
    }

    // MARK: - Accounts

    /// Counts changes to the accounts that change neither the account showing
    /// nor the sign-in screen's, such as removing one from the Account sheet
    /// or changing which is primary.
    private var accountsChanged = 0

    /// Every account this installation signed in to, the current one first.
    var allAccounts: [Account] {
        // The account store isn't observable; reading these makes this
        // update whenever the list changes.
        _ = session
        _ = signedOutAccount
        _ = accountsChanged
        let current = accounts.current?.id
        return accounts.accounts.sorted { ($0.id == current ? 0 : 1) < ($1.id == current ? 0 : 1) }
    }

    /// The account the app opens each time it starts, or nil for the one it
    /// was on when it ended.
    var primaryAccountID: String? {
        // A sign-in that replaces the primary account passes it on.
        _ = session
        _ = accountsChanged
        return accounts.primary?.id
    }

    /// What pressing and holding account in a list of accountCount offers for
    /// being primary.
    func primaryAction(for account: Account, primaryID: String?, accountCount: Int) -> PrimaryAction? {
        AccountSwitching.primaryAction(for: account, primaryID: primaryID, accountCount: accountCount,
                                       hasCredential: { Keychain.credential(for: $0) != nil })
    }

    /// Makes an account the one the app opens each time it starts, or with
    /// nil, leaves none.
    func setPrimaryAccount(_ id: String?) {
        guard accounts.setPrimary(id) else {
            Task { await Diagnostics.shared.log(.app, "couldn't change the primary account") }
            return
        }
        accountsChanged += 1
    }

    /// Opens another account at once: each has its own database, so what
    /// shows is that account's copy, and a sync brings it up to date. One
    /// whose sign-in ended opens the sign-in screen for it.
    func switchAccount(to id: String) {
        guard id != session?.account.id, let account = accounts.accounts.first(where: { $0.id == id }) else { return }
        syncs.stop()
        syncStatus = .idle
        accounts.save(account)
        guard !account.signedOut, let credential = Keychain.credential(for: account.id),
              let opened = try? openSession(account: account, credential: credential)
        else {
            signedOutAccount = account
            session = nil
            return
        }
        signedOutAccount = nil
        session = opened
        Task { await syncNow() }
    }

    /// Opens an audiobook File in the player and shows Now Playing.
    func listen(fileID: Int) {
        player?.open(fileID: fileID, autoplay: true)
        showingPlayer = true
        noteOpened(fileID: fileID)
    }

    /// Notes the File's Book as opened on this device, for Home's Recent
    /// Reference.
    private func noteOpened(fileID: Int) {
        try? session?.store.noteOpened(fileID: fileID)
    }

    /// Plays an audiobook File from seconds in, such as a chapter's start.
    func listen(fileID: Int, from seconds: Double) {
        guard let player else { return }
        player.open(fileID: fileID, autoplay: false)
        noteOpened(fileID: fileID)
        // A File that couldn't be opened, such as one a sync just removed,
        // leaves the one before it loaded, whose place mustn't move.
        guard player.file?.fileID == fileID else { return }
        player.seek(to: seconds)
        player.play()
        showingPlayer = true
    }

    /// Opens an ebook File in the reader: foliate's for a Reflowable File,
    /// the image pager for a Page-based one. page opens a Page-based File
    /// there, as a tile of its page grid does, rather than at its place.
    func read(fileID: Int, page: Int? = nil) {
        guard let session else { return }
        noteOpened(fileID: fileID)
        let file: ReadingFile?
        do {
            file = try session.store.pool.read { try CatalogStore.readingFile($0, fileID: fileID) }
        } catch {
            Task { await Diagnostics.shared.log(.reader, "file \(fileID): couldn't read it from the catalog: \(Diagnostics.describe(error))") }
            return
        }
        guard let file else { return }
        closeReader()
        showingPlayer = false
        let requestSync: @MainActor () -> Void = { [weak self] in Task { await self?.syncNow() } }
        let onGone: @MainActor () -> Void = { [weak self] in self?.closeReader() }
        reader = file.isPageBased
            ? .pages(PageReaderModel(file: file, session: session, page: page, requestSync: requestSync, onGone: onGone))
            : .reflowable(ReaderModel(file: file, session: session, requestSync: requestSync, onGone: onGone))
    }

    /// Closes the reader, recording what was read.
    func closeReader() {
        guard let open = reader else { return }
        open.close()
        reader = nil
        // A Book finished while it was open here keeps its Downloads until
        // a sync after it closes.
        if session?.downloads.waitingForReader == true {
            Task { await syncNow() }
        }
    }

    /// The diagnostics export, for the user to read before sharing it: the
    /// log with every server address and credential removed, and titles
    /// only when includeTitles.
    func diagnosticsText(includeTitles: Bool) async -> String {
        var summaries: [Diagnostics.AccountSummary] = []
        var titles: [String: String]?
        if let session {
            let pending = (try? await session.store.pool.read(CatalogStore.pendingCount)) ?? 0
            summaries.append(Diagnostics.AccountSummary(
                serverVersion: session.account.serverVersion,
                appProtocol: session.client.speaks,
                capabilities: session.capabilities.withLock { $0 },
                pendingEvents: pending,
                addresses: Diagnostics.AddressSummary(addresses: currentAccount?.addresses ?? session.account.addresses,
                                                      showing: true, inUse: session.client.addressInUse)
            ))
            if includeTitles {
                let ids = await Diagnostics.shared.mentionedIDs()
                titles = try? await session.store.pool.read { db in
                    try CatalogStore.titles(db, books: ids.books, files: ids.files)
                }
            }
        }
        return await Diagnostics.shared.export(
            accounts: summaries, servers: accounts.accounts.flatMap(\.addresses), titles: titles,
            device: Installation.deviceName, system: "iOS \(UIDevice.current.systemVersion)"
        )
    }

    func dismissJournalNotes() {
        try? session?.store.dismissJournalNotes()
    }

    // MARK: - The reading record

    /// Fetches Reading Stats for a year, or all time, that the device has
    /// no copy of yet. Offline, the page says it needs a connection.
    func loadStats(year: Int?) async {
        guard let session, networkAvailable else { return }
        if let year { session.sync.want(year: year) }
        await syncNow()
    }

    /// The account's server lists capability, by the name the server
    /// lists it under. Nothing calls it yet: the first capability added after
    /// protocol 1's baseline will, to hide its feature on a server that
    /// doesn't list it.
    func offers(_ capability: String) -> Bool {
        capabilities.contains(capability)
    }

    /// Records a change to the user's reading record: it shows at once, and
    /// goes to the server now when it can, or at the next sync (ADR 0024).
    /// A List it makes returns its id here.
    @discardableResult
    func change(_ change: ReadingChange) -> Int? {
        guard let session else { return nil }
        do {
            let recorded = try session.store.recordChange(change)
            for fileID in recorded.resetFiles {
                player?.positionCleared(fileID: fileID)
            }
            Task { await syncNow() }
            return recorded.made
        } catch {
            Task { await Diagnostics.shared.log(.app, "reading change not saved: \(Diagnostics.describe(error))") }
            return nil
        }
    }

    // MARK: - Signing in and out

    /// What signing in did.
    enum SignInOutcome: Equatable {
        case signedIn
        /// The address is a new one of an account on this device, for the
        /// same user, which is offered the address instead of signing in.
        case offersAddress(AddressOffer)
        /// The password is a temporary one an admin set, which signs in only
        /// once it's replaced: the screen asks for a new one and signs in
        /// again with it (`PasswordReset`).
        case needsNewPassword
    }

    /// Signs in, and downloads the catalog. Throws a message to show. At an
    /// address an account on this device doesn't have, of that account's
    /// server and for its username, it offers the address to that account
    /// instead, unless offeringAddress is false. A newPassword replaces a
    /// temporary password, which the sign-in that answered
    /// `.needsNewPassword` asked for.
    @discardableResult
    func signIn(server: String, username: String, password: String, newPassword: String? = nil,
                offeringAddress: Bool = true) async throws -> SignInOutcome {
        let address: ServerAddress
        do {
            address = try ServerAddress(server)
        } catch let problem as ServerAddress.Problem {
            throw SignInError(message: Messages.address(problem))
        }
        let client = APIClient(baseURL: address.url, credential: nil)
        let startedAt = accountsOpened
        // Closing Add Server cancels a sign-in started there.
        let addServerClosingsAtStart = addingAccount ? addServerClosings : nil
        // Asked only when an account here could take the address, so a
        // first sign-in doesn't wait on it.
        if offeringAddress, accounts.mayOfferAddress(address.url, username: username) {
            let instance = await client.probe(address.url).instance
            // Closing Add Server while the address was asked cancels the
            // sign-in before the password goes.
            if let start = addServerClosingsAtStart, start != addServerClosings {
                throw SignInError(message: String(localized: "Signing in was canceled."))
            }
            if let instance, let account = accounts.addressOffer(address: address.url, instanceID: instance, username: username) {
                return .offersAddress(AddressOffer(account: account, address: address.url))
            }
        }
        let response: Shishoapp.SignInResponse
        var earlier: [Keychain.KeptCredential] = []
        do {
            // Signs in with the newest protocol both sides accept, from the
            // server info (ADR 0037). One that can't be read signs in with
            // protocol 1, as released apps do, and the sign-in itself says
            // what's wrong.
            if let info = try? await client.serverInfo() {
                client.speak(AppProtocol.choose(serverMin: info.protocolMin, serverMax: info.protocolMax))
                earlier = await earlierCredentials(from: info.instanceId, at: address.url, asking: client)
            }
            response = try await client.signIn(username: username, password: password, deviceName: Installation.deviceName,
                                               earlierCredentials: earlier.map(\.credential), newPassword: newPassword)
        } catch APIError.passwordResetRequired where newPassword == nil {
            let offered: Bool
            do {
                offered = try await offersPasswordReset(client)
            } catch let error as APIError {
                throw signInError(error)
            }
            guard offered else {
                throw SignInError(message: Messages.signIn(.passwordResetRequired))
            }
            return .needsNewPassword
        } catch let error as APIError {
            throw signInError(error)
        }
        await beginAccountChange()
        do {
            try await open(response, at: address, startedAt: startedAt, addServerClosingsAtStart: addServerClosingsAtStart)
        } catch {
            endAccountChange()
            throw error
        }
        // The earlier credential the server took the Device back by stopped
        // working when it did.
        for kept in earlier where kept.origin?.deviceID == response.deviceId {
            Keychain.removeCredential(for: kept.accountID)
        }
        endAccountChange()
        await syncNow()
        return .signedIn
    }

    /// Adds the address a sign-in offered to its account, without signing
    /// in, so the server makes no new Device, and opens that account.
    func acceptAddressOffer(_ offer: AddressOffer) {
        guard var account = stored(offer.account.id), !isSignedOut(account) else { return }
        if !account.addresses.contains(offer.address) {
            account.addresses.append(offer.address)
            guard accounts.save(account, makeCurrent: false) else { return }
            if let origin = Self.credentialOrigin(of: account) { Keychain.noteOrigin(origin, for: account.id) }
            accountsChanged += 1
        }
        addingAccount = false
        if let session, session.account.id == account.id {
            session.client.setAddresses(account.addresses)
            checkServer()
        } else {
            switchAccount(to: account.id)
        }
    }

    /// How many times the Add Server sheet closed, so a sign-in started in it
    /// can tell it was canceled. It also counts the close that follows a
    /// sign-in's own success, after which nothing checks.
    private var addServerClosings = 0

    func addServerClosed() {
        addServerClosings += 1
    }

    /// Where account's credential came from, noted with it in the Keychain
    /// (`Keychain.CredentialOrigin`), or nil for an account from before the
    /// app kept its server's instance id.
    private static func credentialOrigin(of account: Account) -> Keychain.CredentialOrigin? {
        guard !account.instanceID.isEmpty else { return nil }
        return Keychain.CredentialOrigin(instanceID: account.instanceID, deviceID: account.deviceID, addresses: account.addresses)
    }

    /// The credentials an earlier copy of the app kept from the server with
    /// instanceID (`EarlierCredentials`), when it takes them. Only when
    /// there are some is the server asked again, in the protocol the
    /// sign-in speaks, which it lists them for.
    private func earlierCredentials(from instanceID: String, at address: URL,
                                    asking client: APIClient) async -> [Keychain.KeptCredential] {
        let earlier = EarlierCredentials.toSend(Keychain.keptCredentials(), instanceID: instanceID, address: address,
                                                accountIDs: Set(accounts.accounts.map(\.id)))
        guard !earlier.isEmpty, let info = try? await client.serverInfo(),
              info.capabilities.contains(EarlierCredentials.capability)
        else { return [] }
        return earlier
    }

    /// The server takes a new password at sign-in (`PasswordReset`). One
    /// from before has the user change it on the web. The server lists the
    /// capabilities of the protocol it's asked in, so it's asked in the
    /// newest both accept, which the sign-in spoke unless it couldn't read
    /// the server info and fell back to protocol 1. A server that can't be
    /// asked says why, rather than being taken for one from before.
    private func offersPasswordReset(_ client: APIClient) async throws -> Bool {
        let info = try await client.serverInfo()
        client.speak(AppProtocol.choose(serverMin: info.protocolMin, serverMax: info.protocolMax))
        return try await client.serverInfo().capabilities.contains(PasswordReset.capability)
    }

    private func signInError(_ error: APIError) -> SignInError {
        SignInError(
            message: Messages.signIn(error), offersUpdate: Messages.isAppTooOld(error),
            offersSettings: error == .localNetworkDenied, retriesWhenActive: Messages.isUnreachable(error)
        )
    }

    /// Ends a sign-in that won't open its account by signing its credential
    /// out. A Device that sign-in made recorded nothing, so the server
    /// deletes it; one it took back is signed out again.
    private func abandon(_ response: Shishoapp.SignInResponse, at address: ServerAddress, saying message: String) -> SignInError {
        let device = APIClient(baseURL: address.url, credential: response.credential)
        Task { await device.signOut() }
        return SignInError(message: message)
    }

    /// How many accounts sign-ins have opened, and when each last was, so a
    /// sign-in answered late can tell what opened while it waited.
    private var accountsOpened = 0
    private var openedAt: [String: Int] = [:]

    /// Opens the account a sign-in is for, replacing the one for a server
    /// that was here before, and shows it. Each sign-in matches accounts
    /// only once those before it have finished, so two can't both replace
    /// the same account.
    private func open(_ response: Shishoapp.SignInResponse, at address: ServerAddress, startedAt: Int,
                      addServerClosingsAtStart: Int?) async throws {
        // A sign-in from Add Server, canceled since, mustn't replace an
        // account once the user has turned away from it. Checked again after
        // the last wait below, before anything is kept.
        let canceled = { [unowned self] in addServerClosingsAtStart.map { $0 != addServerClosings } ?? false }
        if canceled() {
            throw abandon(response, at: address, saying: String(localized: "Signing in was canceled."))
        }
        let instanceID = response.server.instanceId
        let known: Account?
        var replaced: Account?
        switch accounts.match(address: address.url, userID: response.user.id, instanceID: instanceID) {
        case .new: known = nil
        case .same(let account): known = account
        case .replaced(let account):
            known = nil
            replaced = account
        }
        // An account a sign-in opened while this one waited for its answer
        // is newer than that answer, which may be from a server since
        // replaced again, so it isn't removed on that answer's word.
        if let replaced, openedAt[replaced.id, default: 0] > startedAt {
            throw abandon(response, at: address, saying: String(localized: "Another sign-in to this server finished first. Sign in again to use this one."))
        }
        var account = known ?? Account(
            id: UUID().uuidString.lowercased(), addresses: [address.url], username: response.user.username,
            userID: response.user.id, deviceID: response.deviceId, serverVersion: response.serverVersion,
            thumbnailRenderKey: response.server.thumbnailRenderKey, capabilities: response.server.capabilities,
            signedOut: false, instanceID: instanceID
        )
        account.username = response.user.username
        account.deviceID = response.deviceId
        account.serverVersion = response.serverVersion
        account.thumbnailRenderKey = response.server.thumbnailRenderKey
        account.protocolMin = response.server.protocolMin
        account.protocolMax = response.server.protocolMax
        account.capabilities = AppProtocol.capabilities(response.server.capabilities, protocol: account.appProtocol)
        protocolCheckedAt[account.id] = Date()
        account.signedOut = false
        // The server was set up again from scratch at this address, so the
        // account signed in to before is for a server that's gone: its
        // unsent changes would land on whatever has the same ids here. It's
        // removed once the new account opens, and the user told what was
        // lost. If it's still open, what its player and reader hold is
        // recorded, and its sync stopped, before its changes are counted.
        if let replaced, session?.account.id == replaced.id {
            player?.stop()
            closeReader()
            syncs.stop()
        }
        let removedChanges = if let replaced { await unsentChanges(replaced) } else { 0 }
        if canceled() {
            throw abandon(response, at: address, saying: String(localized: "Signing in was canceled."))
        }
        do {
            try Keychain.setCredential(response.credential, for: account.id,
                                       from: Keychain.CredentialOrigin(instanceID: instanceID, deviceID: response.deviceId,
                                                                       addresses: account.addresses))
        } catch {
            // The Device exists on the server, but this installation couldn't
            // keep its credential, so it signs that Device out again.
            throw abandon(response, at: address, saying: String(localized: "The app couldn't save your sign-in on this device. Try again."))
        }
        let opened: AccountSession
        do {
            opened = try openSession(account: account, credential: response.credential)
            // A copy kept from an earlier sign-in may be from a server since
            // reinstalled or restored at the same address, whose log has
            // reused its cursor. It downloads again from the start, and stays
            // on screen until that finishes.
            if known != nil {
                try opened.store.startOverIfNeeded(serverSaidSo: true)
            }
        } catch {
            // A new account that couldn't open leaves nothing behind, and an
            // account it would replace stays until a sign-in succeeds.
            if known == nil {
                AccountData(accountID: account.id).remove()
            }
            throw SignInError(message: String(localized: "The app couldn't open its storage on this device. \(error.localizedDescription)"))
        }
        if let replaced {
            // Unsaved, the account it replaces is still the one on disk, so
            // this sign-in leaves nothing behind.
            guard accounts.save(account, replacing: replaced) else {
                AccountData(accountID: account.id).remove()
                throw abandon(response, at: address, saying: String(localized: "The app couldn't save your sign-in on this device. Try again."))
            }
        } else {
            accounts.save(account)
        }
        accountsOpened += 1
        openedAt[account.id] = accountsOpened
        // A sync of the account showing until now must not land on this
        // one, nor sign it out.
        syncs.stop()
        syncStatus = .idle
        session = opened
        signedOutAccount = nil
        serverReplacedAccountID = nil
        // Signed in again, or in its place on a server set up again.
        if endedSignIn.map({ $0.id == account.id || $0.id == replaced?.id }) == true {
            endedSignIn = nil
        }
        addingAccount = false
        tab = .home
        // Changes that couldn't be counted are said too. Without a
        // replacement, a notice from an earlier sign-in stays until it's
        // dismissed, shown only on its own account.
        if replaced != nil, removedChanges != 0 {
            replacedAccountNotice = ReplacedAccountNotice(accountID: account.id, removedChanges: removedChanges)
            // The notice is on the Library, and Add Server opens from any tab.
            tab = .library
        }
        if replaced != nil {
            await Diagnostics.shared.log(.app, "removed an account whose server was set up again, with \(removedChanges.map(String.init) ?? "an unknown number of") unsent changes")
        }
    }

    /// How many changes an account hasn't sent, or nil when its journal
    /// can't be read: what's lost when it's replaced or removed.
    func unsentChanges(_ account: Account) async -> Int? {
        do {
            if let session, session.account.id == account.id {
                return try await session.store.pool.read(CatalogStore.pendingCount)
            }
            return try await CatalogStore.unsentChanges(atPath: AccountData(accountID: account.id).catalogPath)
        } catch {
            await Diagnostics.shared.log(.app, "couldn't count an account's unsent changes: \(Diagnostics.describe(error))")
            return nil
        }
    }

    /// Said after signing in to a server set up again from scratch, when
    /// the account it replaced had changes it never sent.
    private(set) var replacedAccountNotice: ReplacedAccountNotice?

    func dismissReplacedAccountNotice() {
        replacedAccountNotice = nil
    }

    /// The accounts being signed out while their unsent changes go, during
    /// which they start no sync.
    private(set) var signingOut: Set<String> = []

    /// Signs this installation out of the current account: it first sends
    /// what the account hasn't sent, waiting at most signOutSendLimit, then
    /// the app forgets the credential and the server ends it. The
    /// account's copy of the catalog, and anything not sent, stay for signing
    /// in again. It takes its turn with sign-ins (beginAccountChange).
    func signOut() async {
        guard let requested = session, !signingOut.contains(requested.account.id) else { return }
        let accountID = requested.account.id
        signingOut.insert(accountID)
        // A sign-in still opening its account finishes first; one started
        // meanwhile waits, so it isn't undone below. A sign-in that opened the
        // same account again meanwhile isn't what was signed out of.
        await beginAccountChange()
        guard let session, session === requested else {
            signingOut.remove(accountID)
            endAccountChange()
            return
        }
        // What the player and reader hold is recorded first, so it's sent
        // too.
        player?.stop()
        closeReader()
        // Unsent changes go first, so signing in again after the server was
        // set up from scratch rarely has any to lose. Offline, or with a
        // server that doesn't answer, the account keeps them.
        await sendBeforeSigningOut(session)
        signingOut.remove(accountID)
        // Until the server says the credential ended, the Device is still
        // signed in there, and a sign-in takes back only one that signed
        // out. So the credential is kept as an earlier one first, which the
        // next sign-in to that server sends to get the Device back
        // (EarlierCredentials), even if the app is closed before the server
        // answers.
        let earlier = EarlierCredentials.keychainAccount(for: accountID)
        if let credential = Keychain.credential(for: accountID), let origin = stored(accountID).flatMap(Self.credentialOrigin(of:)) {
            try? Keychain.setCredential(credential, for: earlier, from: origin)
        }
        // The account signs out even if another was opened meanwhile.
        Keychain.removeCredential(for: accountID)
        // The account stays in the list, with its data, marked signed out.
        if var account = stored(accountID) {
            account.signedOut = true
            accounts.save(account, makeCurrent: false)
        }
        if self.session?.account.id == accountID {
            // All of this before the turn ends and the server is told, which
            // can take a while.
            syncs.stop()
            accounts.leaveCurrent()
            self.session = nil
            signedOutAccount = nil
            syncStatus = .idle
            // Another account still signed in takes over.
            if let next = AccountSwitching.next(after: accountID, in: accounts.accounts, primaryID: accounts.primary?.id, hasCredential: { Keychain.credential(for: $0) != nil }) {
                switchAccount(to: next.id)
            }
        }
        endAccountChange()
        if await session.client.signOut() {
            Keychain.removeCredential(for: earlier)
        }
    }

    /// Whether a sign-in or sign-out is changing the accounts. Each awaits
    /// the server or the journal partway, and one that ran in between could
    /// undo the other's work, so they take turns.
    private var changingAccounts = false
    private var accountChangeWaiters: [CheckedContinuation<Void, Never>] = []

    private func beginAccountChange() async {
        guard changingAccounts else {
            changingAccounts = true
            return
        }
        // endAccountChange hands its turn straight to this one.
        await withCheckedContinuation { accountChangeWaiters.append($0) }
    }

    private func endAccountChange() {
        if accountChangeWaiters.isEmpty {
            changingAccounts = false
        } else {
            accountChangeWaiters.removeFirst().resume()
        }
    }

    /// How long signing out waits for unsent changes to reach the server. A
    /// debug build the harness launched waits longer, since a CI simulator
    /// can stall for about ten seconds and the flow checks the send.
    static var signOutSendLimit: Duration {
        #if DEBUG
        if HarnessSignIn.launched != nil {
            return .seconds(30)
        }
        #endif
        return .seconds(8)
    }

    /// Sends session's journal once, giving up after signOutSendLimit.
    private func sendBeforeSigningOut(_ session: AccountSession) async {
        guard networkAvailable else { return }
        let pending: Int
        do {
            pending = try await session.store.pool.read(CatalogStore.pendingCount)
        } catch {
            await Diagnostics.shared.log(.sync, "couldn't count changes before signing out: \(Diagnostics.describe(error))")
            return
        }
        guard pending > 0 else { return }
        // A sync in flight may be pulling a long feed; only the journal
        // matters now. Events sent twice are taken once, by their ids.
        if self.session?.account.id == session.account.id {
            syncs.stop()
        }
        let sync = session.sync
        let limit = AppModel.signOutSendLimit
        await withTaskGroup(of: Void.self) { group in
            group.addTask {
                do {
                    try await sync.sendJournalCheckingFirst()
                } catch {
                    await Diagnostics.shared.log(.sync, "changes not sent before signing out: \(Diagnostics.describe(error))")
                }
            }
            group.addTask { try? await Task.sleep(for: limit) }
            await group.next()
            group.cancelAll()
        }
    }

    /// The server ended the sign-in of session's account. Its data stays,
    /// waiting for the same user to sign in again. Another account still
    /// signed in takes over, as when the user signs out, with a notice
    /// saying so; with none, the sign-in screen opens for it.
    private func handleSignedOut(_ ended: AccountSession, serverReplaced: Bool = false) {
        guard ended === session else { return }
        syncs.stop()
        guard var account = stored(ended.account.id) else { return }
        account.signedOut = true
        Keychain.removeCredential(for: account.id)
        serverReplacedAccountID = serverReplaced ? account.id : nil
        syncStatus = .idle
        if let next = AccountSwitching.next(after: account.id, in: accounts.accounts, primaryID: accounts.primary?.id, hasCredential: { Keychain.credential(for: $0) != nil }) {
            accounts.save(account, makeCurrent: false)
            endedSignIn = account
            switchAccount(to: next.id)
            return
        }
        accounts.save(account)
        signedOutAccount = account
        session = nil
    }

    /// The accounts the sign-in screen offers instead: signed in, to open,
    /// then signed out, to sign in to again or remove.
    var signInScreenAccounts: [Account] {
        AccountSwitching.onSignInScreen(in: allAccounts, except: signedOutAccount?.id, hasCredential: { Keychain.credential(for: $0) != nil })
    }

    /// Whether account is signed out on this device, and so can be removed
    /// from it.
    func isSignedOut(_ account: Account) -> Bool {
        AccountSwitching.isSignedOut(account, hasCredential: { Keychain.credential(for: $0) != nil })
    }

    /// Removes a signed-out account from this device, with everything kept
    /// for it, unsent changes included. It takes its turn with sign-ins and
    /// sign-outs, one of which may have signed it in again meanwhile.
    /// Removed while its sign-in screen showed, the plain one shows. Its
    /// Downloads' transfers stopped when its session closed.
    func removeAccount(_ id: String) async {
        await beginAccountChange()
        defer { endAccountChange() }
        guard id != session?.account.id, accounts.remove(id) else {
            await Diagnostics.shared.log(.app, "didn't remove an account: it's signed in, gone, or the list couldn't be saved")
            return
        }
        if signedOutAccount?.id == id {
            signedOutAccount = nil
        }
        if serverReplacedAccountID == id {
            serverReplacedAccountID = nil
        }
        if endedSignIn?.id == id {
            endedSignIn = nil
        }
        accountsChanged += 1
        await Diagnostics.shared.log(.app, "removed a signed-out account")
    }

    func dismissEndedSignIn() {
        endedSignIn = nil
    }

    // MARK: - Syncing

    /// Brings the catalog up to date. Failing to reach the server leaves the
    /// copy on the device as it is.
    func syncNow() async {
        guard let session, !signingOut.contains(session.account.id) else { return }
        guard networkAvailable else {
            syncStatus = .offline
            return
        }
        // A sync asked for as playback pauses, with the phone locked, gets
        // the time to finish.
        // Each call has its own, since calls that overlap wait on one run.
        let key = UUID()
        backgroundSyncs[key] = UIApplication.shared.beginBackgroundTask(withName: "Sync") { [weak self] in
            // Out of time: the sync stops, keeping what it hadn't sent.
            self?.endBackgroundSync(key, stopping: true)
        }
        await syncs.run { [weak self] isCurrent in
            await self?.sync(session, isCurrent: isCurrent)
        }
        endBackgroundSync(key, stopping: false)
    }

    /// A pull to refresh. It doesn't wait out a long download already
    /// running, whose banner says how far it has got: the spinner would turn
    /// for minutes, and the sync queued after it would find nothing new.
    func refresh() async {
        guard downloadProgress == nil else { return }
        // Nor the first copy's, before its first page says how far it has
        // got, or from a server that doesn't count.
        if syncs.isRunning, let session, (try? await session.store.pool.read(CatalogStore.downloadingFirstCopy)) == true {
            return
        }
        // Asked for by the user, so the server's protocols are asked again
        // too, as after it upgraded.
        if let session { protocolCheckedAt[session.account.id] = nil }
        await syncNow()
    }

    @ObservationIgnored private var backgroundSyncs: [UUID: UIBackgroundTaskIdentifier] = [:]

    private func endBackgroundSync(_ key: UUID, stopping: Bool) {
        guard let task = backgroundSyncs.removeValue(forKey: key) else { return }
        if stopping { syncs.stop() }
        if task != .invalid {
            UIApplication.shared.endBackgroundTask(task)
        }
    }

    // MARK: - Syncing while a book is open

    /// When a reader or the player opened, or the app came back in front
    /// with one open: the syncs on `OpenBookSyncRules`' schedule count from
    /// it. Nil while none is open, or the app is in the background.
    @ObservationIgnored private var bookOpenedAt: Date?
    @ObservationIgnored private var openBookSyncs: Task<Void, Never>?

    private var bookOpen: Bool { reader != nil || showingPlayer }

    /// Starts the schedule when a book opens and stops it when none is
    /// open. Now Playing opened or closed over the reader keeps it as it is.
    private func bookOpenChanged(wasOpen: Bool) {
        guard bookOpen != wasOpen else { return }
        if bookOpen {
            startOpenBookSyncs()
        } else {
            stopOpenBookSyncs()
        }
    }

    /// Syncs on `OpenBookSyncRules`' schedule while a reader or the player
    /// is open with the phone's screen in front, so a place another device
    /// sends arrives as the reader's or player's offer without leaving the
    /// app.
    private func startOpenBookSyncs() {
        stopOpenBookSyncs()
        guard bookOpen else { return }
        bookOpenedAt = Date()
        openBookSyncs = Task { [weak self] in
            while let next = self?.nextOpenBookSync() {
                do {
                    try await Task.sleep(for: .seconds(max(0, next.timeIntervalSinceNow)))
                } catch {
                    return
                }
                // Checked again as it wakes: the phone may have gone to the
                // background before didEnterBackground stopped this.
                guard self?.nextOpenBookSync() != nil else { return }
                await self?.syncNow()
            }
        }
    }

    private func nextOpenBookSync() -> Date? {
        OpenBookSyncRules.nextSync(openedAt: bookOpenedAt, foreground: phoneInFront, after: Date())
    }

    /// The phone's own screen is in front. Asked of the phone's scenes
    /// rather than the app, which CarPlay keeps active with the phone
    /// locked, and rather than `active`, which is true before the first
    /// scene event and with the app launched in the background.
    private var phoneInFront: Bool {
        UIApplication.shared.connectedScenes.contains { $0.session.role == .windowApplication && $0.activationState != .background }
    }

    /// Tells the player whether Now Playing is on the phone's screen, where
    /// its offers show. Locked, or behind CarPlay, a paused File not played
    /// lately moves to another device's newer place instead, so play from
    /// the lock screen or the car starts there.
    private func nowPlayingOnScreen(_ inFront: Bool) {
        player?.onScreen = showingPlayer && inFront
    }

    private func stopOpenBookSyncs() {
        openBookSyncs?.cancel()
        openBookSyncs = nil
        bookOpenedAt = nil
    }

    // MARK: - Background refresh

    /// The background refresh task's identifier, listed in Info.plist.
    nonisolated static var refreshTaskID: String {
        (Bundle.main.bundleIdentifier ?? "com.shishobooks.shisho") + ".refresh"
    }

    /// Asks iOS to wake the app now and then to sync, so listening done
    /// offline reaches the server without opening the app.
    func scheduleBackgroundRefresh() {
        let request = BGAppRefreshTaskRequest(identifier: AppModel.refreshTaskID)
        request.earliestBeginDate = Date(timeIntervalSinceNow: 30 * 60)
        do {
            try BGTaskScheduler.shared.submit(request)
        } catch {
            Task { await Diagnostics.shared.log(.app, "background refresh not scheduled: \(Diagnostics.describe(error))") }
        }
    }

    /// iOS launched the app in the background for Downloads' transfers:
    /// the session they belong to is made again to take their events.
    /// Another account's wait until it's showing.
    func backgroundDownloads(identifier: String) async {
        guard let session, DownloadManager.isSession(identifier, accountID: session.account.id) else { return }
        await session.downloads.backgroundEvents(identifier: identifier)
    }

    /// A background refresh: sync once, and ask for the next.
    func backgroundRefresh() async {
        scheduleBackgroundRefresh()
        await syncNow()
    }

    /// One sync of session's catalog. A result the runner has since
    /// dropped, after a sign-out or the network going, changes nothing.
    private func sync(_ session: AccountSession, isCurrent: @MainActor () -> Bool) async {
        feedProgress = nil
        guard networkAvailable else {
            syncStatus = .offline
            return
        }
        // Last heard not to answer: asked once first, since a sync from a
        // pause or a background refresh may be what finds it back, with
        // nothing else checking.
        if !session.client.reachability.allowsRequests {
            _ = await session.client.checkServer()
        }
        // A pull that failed partway leaves no progress showing.
        defer { if isCurrent() { feedProgress = nil } }
        await checkProtocol(session)
        let startedAt = addressInUse
        do {
            do {
                try await session.sync.run()
            } catch let error as APIError where error.isVersionGap {
                // Turned away for its protocol: the server may have changed
                // what it accepts, so the account asks, and syncs again on
                // the protocol that fits now.
                guard await checkProtocol(session, force: true) else { throw error }
                try await session.sync.run()
            }
            guard isCurrent() else { return }
            syncStatus = .idle
            pickLibraryIfUnpicked(session)
            // Caught up, so a File missing from the copy has left the library,
            // and one with a new size was replaced.
            session.downloads.dropOrphans()
            session.downloads.removeFinished(reading: reader?.bookID, playing: player?.isPlaying == true ? player?.file?.book.id : nil)
            session.downloads.refreshReplaced()
            // Covers edited since, or that couldn't be fetched before.
            session.fetchDownloadCovers()
            prefetchCoversIfWanted(session)
        } catch {
            await Diagnostics.shared.log(.sync, "sync failed: \(Diagnostics.describe(error))")
            guard isCurrent() else { return }
            if case .unreachable? = error as? APIError,
               ServerAddresses.syncAgain(failedAt: startedAt, inUse: addressInUse) {
                return await sync(session, isCurrent: isCurrent)
            }
            record(error, for: session)
        }
    }

    /// Settles the Library an account with none picked on this device opens
    /// on (`LibraryChoice`), and keeps it as the device's pick.
    private func pickLibraryIfUnpicked(_ session: AccountSession) {
        let firstCopy = (try? session.store.takeFirstCopyFinished()) ?? false
        let key = AccountData(accountID: session.account.id).libraryIDKey
        let picked = UserDefaults.standard.object(forKey: key) == nil ? nil : libraryID
        let defaultLibrary = try? session.store.pool.read(CatalogStore.defaultLibrary)
        guard let id = LibraryChoice.afterSync(picked: picked, showing: libraryID, firstCopy: firstCopy,
                                               defaultLibrary: defaultLibrary) else { return }
        libraryID = id
        UserDefaults.standard.set(id, forKey: key)
    }

    /// What a failed sync tells the user. Only the server's own refusal of
    /// the credential signs the device out.
    private func record(_ error: Error, for session: AccountSession) {
        guard let error = error as? APIError else {
            syncStatus = .failed(error.localizedDescription)
            return
        }
        switch error {
        case .signedOut:
            handleSignedOut(session)
        case .serverReplaced:
            // The journal holds ids from the server that was here before, so
            // nothing more goes to this one.
            handleSignedOut(session, serverReplaced: true)
        case .noAccess:
            // The user's role can't read Books anymore: nothing in the copy
            // is theirs to see. The journal stays, to send if that changes.
            try? session.store.reconcileAccess(Shishoapp.FeedAccess(libraryIds: [], listIds: []), force: true)
            session.downloads.dropOrphans()
            syncStatus = .failed(Messages.signIn(error))
        case .unreachable:
            syncStatus = .offline
        case .localNetworkDenied:
            syncStatus = .localNetworkDenied
        case .appTooOld, .serverTooOld, .serverPredatesApp:
            syncStatus = .versionGap(Messages.signIn(error, serverVersion: session.account.serverVersion),
                                     appTooOld: Messages.isAppTooOld(error))
        default:
            syncStatus = .failed(Messages.signIn(error))
        }
    }

    /// The account's session, whose responses keep its capabilities current.
    private func openSession(account: Account, credential: String) throws -> AccountSession {
        let accountID = account.id
        return try AccountSession(account: account, credential: credential, onCapabilities: { [weak self] listed in
            Task { @MainActor in self?.recordCapabilities(listed, accountID: accountID) }
        }, onFeedProgress: { [weak self] progress in
            guard let self, session?.account.id == accountID, feedProgress != progress else { return }
            feedProgress = progress
        }, onServerReplaced: { [weak self] in
            // Another server answered where the account's was, as it does
            // when it's set up again: nothing more goes to it.
            Task { @MainActor in
                guard let self, let session = self.session, session.account.id == accountID else { return }
                await Diagnostics.shared.log(.app, "another server answered at the account's address")
                self.handleSignedOut(session, serverReplaced: true)
            }
        })
    }

    // MARK: - Covers

    /// Whether to download every cover on Wi-Fi, for every account on this
    /// device. Off until the user turns it on.
    var prefetchesCovers = UserDefaults.standard.bool(forKey: AppModel.prefetchCoversKey) {
        didSet {
            guard prefetchesCovers != oldValue else { return }
            UserDefaults.standard.set(prefetchesCovers, forKey: AppModel.prefetchCoversKey)
            if prefetchesCovers, let session {
                prefetchCoversIfWanted(session)
            } else {
                stopPrefetching()
            }
        }
    }

    private static let prefetchCoversKey = "prefetchCovers"

    @ObservationIgnored private var onWiFi = false
    /// The network as Downloads weigh it.
    @ObservationIgnored private var downloadNetwork: DownloadNetwork = .wifi
    @ObservationIgnored private var prefetching: Task<Void, Never>?
    /// Which prefetch is current, so one that ends late doesn't clear a newer
    /// one's handle.
    @ObservationIgnored private var prefetchRun = 0
    /// A sync finished while a prefetch ran, perhaps bringing Books its list
    /// of covers predates: it goes over them again when it ends.
    @ObservationIgnored private var prefetchAgain = false

    private func stopPrefetching() {
        prefetching?.cancel()
        prefetching = nil
        prefetchRun += 1
    }

    /// Downloads every cover that isn't on the device yet while on Wi-Fi, so
    /// browsing and listening offline show them all: each Book's at the
    /// grid's size, and each File's own, at the size Now Playing shows it.
    /// Other sizes of a cover kept show offline in their place.
    private func prefetchCoversIfWanted(_ session: AccountSession) {
        guard prefetchesCovers, onWiFi else { return }
        guard prefetching == nil else {
            prefetchAgain = true
            return
        }
        prefetchAgain = false
        let size = CoverCache.gridSize
        prefetchRun += 1
        let run = prefetchRun
        prefetching = Task { [weak self] in
            let versions = (try? session.store.coverVersions()) ?? []
            // Every sync runs this, every couple of minutes with a book open,
            // so covers already here are passed over unread, and looked for
            // off the main actor, since a library can have thousands.
            let covers = session.covers
            let missing = await Task.detached {
                versions.compactMap { cover -> (owner: CoverCache.Owner, version: String, size: Int)? in
                    let coverSize = cover.owner.sizeAhead(gridSize: size)
                    return covers.isKept(cover.owner, version: cover.version, size: coverSize) ? nil : (cover.owner, cover.version, coverSize)
                }
            }.value
            for cover in missing {
                guard !Task.isCancelled, self?.session === session, self?.onWiFi == true else { break }
                _ = await session.covers.image(cover.owner, version: cover.version, size: cover.size)
            }
            guard let self, prefetchRun == run else { return }
            prefetching = nil
            if prefetchAgain, !Task.isCancelled {
                prefetchCoversIfWanted(session)
            }
        }
    }

    /// Coming back online syncs; going offline says so without waiting for
    /// a request to fail.
    private func networkChanged(available: Bool, wifi: Bool = false, network: DeviceNetwork) {
        // iOS tells of many updates that leave the device on the same
        // network, as cellular coming and going beside Wi-Fi, which say
        // nothing of whose server answers at a home address.
        let newNetwork = network != self.network
        self.network = network
        let change = newNetwork ? addressShown.networkChanged(available: available) : nil
        // A home address that answered on the last network may be someone
        // else's server on this one, and with no network none answers. This
        // goes first, so a Download woken below doesn't start there.
        if newNetwork {
            session?.client.networkChanged(available: available)
        }
        downloadNetwork = !available ? .offline : wifi ? .wifi : .cellular
        session?.downloads.networkChanged(to: downloadNetwork)
        let wasOnWiFi = onWiFi
        onWiFi = wifi
        if !wifi {
            stopPrefetching()
        } else if !wasOnWiFi, let session {
            prefetchCoversIfWanted(session)
        }
        if available != networkAvailable {
            networkAvailable = available
            session?.client.reachability.networkChanged(available: available)
            if session == nil {
                connection = available ? .online : .offline
            }
        }
        guard available, let session else { return }
        if newNetwork {
            // Transfers to a plain HTTP home address stop too, even one no
            // longer listed or in use that a transfer kept going at. After
            // the connection says there's a network, so a stream stopped
            // here plays on once an address answers, rather than saying it
            // needs a connection.
            let reason = "the network changed under its address"
            session.downloads.stopTransfers(where: { !APIClient.trusted($0) }, because: reason)
            player?.stopStream(where: { !APIClient.trusted($0) }, because: reason)
        } else {
            // Another Wi-Fi network can look the same as far as a path
            // says, through the same gateway: a check finds another server
            // answering at the address in use, if one does, and transfers
            // there stop (observeOtherServer).
            Task { _ = await session.client.checkServer() }
        }
        // A quick check says at once whether this network reaches the
        // server, rather than the first request finding out the slow way,
        // and another network, as from Wi-Fi to cellular, may reach it
        // where the last one didn't, or not.
        if let change { settleAddress(after: change) }
    }

    /// Checks which address answers after a network change, and then shows
    /// what it found.
    private func settleAddress(after change: Int) {
        guard let session else { return }
        Task { [weak self] in
            await session.client.checkServer()
            guard let self, self.session === session else { return }
            self.addressShown.checked(change, inUse: session.client.addressInUse)
        }
    }

    /// rechecksProtocol is false for the list the server gives the
    /// protocol the account just moved to, whose range was just asked.
    private func recordCapabilities(_ listed: [String], accountID: String, rechecksProtocol: Bool = true) {
        guard session?.account.id == accountID, var account = stored(accountID) else { return }
        if capabilities != Set(listed) {
            capabilities = Set(listed)
        }
        guard account.capabilities != listed else { return }
        account.capabilities = listed
        accounts.save(account, makeCurrent: false)
        // A server that changed what it lists may accept other protocols
        // now, as after an upgrade or a rollback: the next sync asks.
        if rechecksProtocol { protocolCheckedAt[accountID] = nil }
    }

    /// When each account last asked its server which app protocols it
    /// accepts, this launch. Each asks at its first sync of a launch, after
    /// an hour (`AppProtocol.recheckAfter`), after its capabilities change,
    /// and when the user refreshes.
    @ObservationIgnored private var protocolCheckedAt: [String: Date] = [:]

    /// Asks session's server which app protocols it accepts, when that's due
    /// or forced, keeps the range with the account, and switches the
    /// account to the protocol that fits it now. Returns whether the
    /// protocol changed. A server that can't say keeps the account as it is.
    @discardableResult
    private func checkProtocol(_ session: AccountSession, force: Bool = false) async -> Bool {
        let accountID = session.account.id
        if !force, let checked = protocolCheckedAt[accountID], Date().timeIntervalSince(checked) < AppProtocol.recheckAfter {
            return false
        }
        let info: Shishoapp.ServerInfo
        do {
            info = try await session.client.serverInfo()
        } catch {
            await Diagnostics.shared.log(.sync, "server info not read: \(Diagnostics.describe(error))")
            return false
        }
        protocolCheckedAt[accountID] = Date()
        guard var account = stored(accountID) else { return false }
        let was = session.client.speaks
        if account.protocolMin != info.protocolMin || account.protocolMax != info.protocolMax {
            account.protocolMin = info.protocolMin
            account.protocolMax = info.protocolMax
            accounts.save(account, makeCurrent: false)
        }
        let now = account.appProtocol
        guard now != was else { return false }
        session.client.speak(now)
        await Diagnostics.shared.log(.sync, "the server accepts app protocols \(info.protocolMin) to \(info.protocolMax), so the account speaks \(now), not \(was)")
        // What the server offers the new protocol, before the sync's first
        // change goes out under it. Without it, the next response says.
        if let offered = try? await session.client.serverInfo().capabilities {
            let listed = AppProtocol.capabilities(offered, protocol: now)
            session.capabilities.withLock { $0 = listed }
            recordCapabilities(listed, accountID: accountID, rechecksProtocol: false)
        }
        return true
    }

    /// The account as last saved. A session's account is as it was when the
    /// session opened, so saving it would undo what's been saved since.
    private func stored(_ accountID: String) -> Account? {
        accounts.accounts.first { $0.id == accountID }
    }
}

/// An address a sign-in found to be a new one of an account on this device.
struct AddressOffer: Equatable {
    let account: Account
    let address: URL
}

/// An account removed at sign-in because its server was set up again from
/// scratch, and how many of its changes were never sent.
struct ReplacedAccountNotice: Equatable {
    /// The new account, which the notice shows on.
    let accountID: String
    /// Nil when the replaced account's journal couldn't be read.
    let removedChanges: Int?
}

struct SignInError: LocalizedError {
    let message: String
    /// The fix is updating the app, so the screen links to the update.
    var offersUpdate = false
    /// The fix is a permission in Settings, so the screen links there.
    var offersSettings = false
    /// The request couldn't get through, perhaps because iOS was asking for
    /// the Local Network permission: try again when the app is back in
    /// front.
    var retriesWhenActive = false
    var errorDescription: String? { message }
}

/// The words for each problem, in one place.
enum Messages {
    static func address(_ problem: ServerAddress.Problem) -> String {
        switch problem {
        case .empty:
            return String(localized: "Enter your Shisho server's address.")
        case .invalid:
            return String(localized: "That doesn't look like a server address. Try something like https://shisho.example.com.")
        case .insecureHTTP:
            return String(localized: "Plain HTTP only works for servers on your local network. Use the server's https:// address.")
        }
    }

    static func signIn(_ error: APIError, serverVersion: String? = nil) -> String {
        let app = Installation.appVersion
        let needed = Installation.minimumServerVersion
        switch error {
        case .serverPredatesApp:
            return String(localized: "This server's Shisho is too old for this version of the app (\(app)). The app needs Shisho \(needed) or newer. Ask the server's owner to update Shisho, or, if an authentication proxy guards the server, to let the app through it.")
        case .serverTooOld(let version):
            let running = version ?? serverVersion ?? String(localized: "an older release")
            return String(localized: "This server runs Shisho \(running), which is too old for this version of the app (\(app)). Ask the server's owner to update Shisho.")
        case .appTooOld(let version):
            let running = version ?? serverVersion ?? String(localized: "a newer release")
            return String(localized: "This version of the app (\(app)) is too old for this server, which runs Shisho \(running). Update the Shisho app to keep syncing.")
        case .demoMode:
            return String(localized: "This is a Shisho demo server. The Shisho app doesn't connect to demo servers; sign in to your own Shisho server instead.")
        case .wrongPassword:
            return String(localized: "Wrong username or password.")
        case .passwordResetRequired:
            return String(localized: "Your password has to be changed before you can sign in, and this server's Shisho is too old to change it in the app. Sign in on the web to change it, then try again.")
        case .noAccess:
            return String(localized: "Your account can't read Books on this server. Ask the server's owner for access.")
        case .signedOut:
            return String(localized: "This device was signed out of your account. Sign in again.")
        case .serverReplaced:
            return String(localized: "The server at this address was set up again since you signed in, so it's a different server now. Sign in again.")
        case .unreachable(let detail):
            return String(localized: "Couldn't reach the server. Check the address and your connection. (\(detail))")
        case .localNetworkDenied:
            return localNetworkDenied
        case .untrustedCertificate:
            return String(localized: "This device doesn't trust the server's certificate. If the server uses its own certificate, install its root certificate in the device's settings, then try again.")
        case .blockedByProxy:
            return String(localized: "Something in front of your Shisho server, such as an authentication proxy, turned the app away. Its owner can let the app through; Shisho's documentation on the Shisho app explains how.")
        case .server(_, let message):
            return message
        }
    }

    static let localNetworkDenied = String(localized: "Shisho isn't allowed on your local network, where this server is. Turn on Local Network for Shisho in Settings.")

    static func isUnreachable(_ error: APIError) -> Bool {
        switch error {
        case .unreachable, .localNetworkDenied: true
        default: false
        }
    }

    static func isAppTooOld(_ error: APIError) -> Bool {
        if case .appTooOld = error { return true }
        return false
    }
}

/// The app's tabs.
enum AppTab: Hashable {
    case home, library, lists, downloads
}

/// Each tab's pages, and which tabs' searches are active. Every change to a
/// tab's pages through it closes that tab's search in the same update: on
/// iOS 26 a stack with a page over an active search ignores being emptied,
/// as tapping the tab again does, and keeps showing its pages while its path
/// says it's back at the first screen. A screen with `.searchable` binds its
/// `isPresented` to `searchActive` and opens pages with `AppModel.push`,
/// never `NavigationLink(value:)`, which changes the path behind its back.
struct TabNavigation: Equatable {
    /// A tab at its first screen has no entry, so it equals one never left.
    private var paths: [AppTab: [Route]] = [:] {
        didSet { paths = paths.filter { !$0.value.isEmpty } }
    }
    var searchActive: Set<AppTab> = []

    /// The pages pushed on tab.
    func path(_ tab: AppTab) -> [Route] {
        paths[tab] ?? []
    }

    /// Sets tab's pages, as its NavigationStack does when going back, which
    /// closes the search as popLast does.
    mutating func setPath(_ path: [Route], on tab: AppTab) {
        if path.count < self.path(tab).count {
            searchActive.remove(tab)
        }
        paths[tab] = path
    }

    mutating func push(_ route: Route, on tab: AppTab) {
        searchActive.remove(tab)
        paths[tab, default: []].append(route)
    }

    mutating func popLast(_ tab: AppTab) {
        searchActive.remove(tab)
        paths[tab]?.removeLast()
    }

    mutating func popToRoot(_ tab: AppTab) {
        searchActive.remove(tab)
        paths[tab] = []
    }

    /// Away from the page of a List just deleted, on tab: to the Lists
    /// tab's first screen there, or else back to the page it was opened
    /// from, such as a Book's.
    mutating func leaveDeletedList(on tab: AppTab) {
        if tab == .lists {
            popToRoot(.lists)
        } else {
            popLast(tab)
        }
    }
}

/// A page pushed on a tab's navigation.
enum Route: Hashable {
    /// Whether two routes open the same page: the same Book or resource by
    /// id, though the copy a route holds, such as a Book's progress or a
    /// Person's name, may have changed since, and a List made here by the
    /// local id it was made under, once the feed brings the server's id.
    func isSamePage(as other: Route) -> Bool {
        switch (self, other) {
        case let (.book(a), .book(b)): a.id == b.id
        case let (.resource(kindA, idA, _), .resource(kindB, idB, _)): kindA == kindB && idA == idB
        case let (.list(idA, _, localA), .list(idB, _, localB)): idA == idB || localA != nil && localA == localB
        default: self == other
        }
    }

    case book(BookSummary)
    /// Every Series, Person, Genre, Tag, or Publisher of the Library picked.
    case browse(ResourceKind)
    /// One Series, Person, Genre, Tag, or Publisher, and its Books.
    case resource(ResourceKind, id: Int, name: String)
    /// localID is the one a List made on this device was made under, known
    /// where the page is opened from, which the page follows to the server's
    /// id once the feed brings it.
    case list(id: Int, name: String, localID: String? = nil)
    /// One of a Book's Files, on its own page.
    case file(bookID: Int, fileID: Int)
    /// Search over the device's copy, opened from a tab's toolbar.
    case search
    /// The Download settings, from the Downloads tab's toolbar.
    case downloadSettings
    /// Home's pages: every Book underway, the Reference Books opened
    /// lately, To Read, Reading History, and Reading Stats.
    case currentlyReading
    case recentReference
    case toRead
    case history
    case stats
    /// The finished Books a Reading Stats breakdown row counts, in the
    /// year it showed, or all time for nil.
    case statsFinished(StatsFinishedFilter, year: Int?)
}

/// The File open in a reader, which records reading whatever the screen
/// does: a Reflowable File in foliate's reader, or a Page-based one in the
/// image pager.
@MainActor
enum OpenReader {
    case reflowable(ReaderModel)
    case pages(PageReaderModel)

    var id: Int {
        switch self {
        case .reflowable(let model): model.id
        case .pages(let model): model.id
        }
    }

    @MainActor var bookID: Int {
        switch self {
        case .reflowable(let model): model.file.book.id
        case .pages(let model): model.file.book.id
        }
    }

    func background() {
        switch self {
        case .reflowable(let model): model.background()
        case .pages(let model): model.background()
        }
    }

    func foreground() {
        switch self {
        case .reflowable(let model): model.foreground()
        case .pages(let model): model.foreground()
        }
    }

    func close() {
        switch self {
        case .reflowable(let model): model.close()
        case .pages(let model): model.close()
        }
    }

    func connectionChanged(_ connection: Connection) {
        switch self {
        case .reflowable(let model): model.connectionChanged(connection)
        case .pages(let model): model.connectionChanged(connection)
        }
    }
}

/// Which network the device is on, as far as a path says: whether there is
/// one, the interface it goes out on, and the gateways it goes through.
/// Another network changes at least one of these, as joining Wi-Fi, leaving
/// it, or a VPN coming up does.
struct DeviceNetwork: Equatable {
    let status: NWPath.Status
    let interface: String?
    let gateways: Set<NWEndpoint>

    init(_ path: NWPath) {
        status = path.status
        interface = path.availableInterfaces.first?.name
        gateways = Set(path.gateways)
    }
}
