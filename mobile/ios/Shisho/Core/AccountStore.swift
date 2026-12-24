import Foundation

/// One account on one server that this installation signed in to.
struct Account: Codable, Identifiable, Hashable {
    /// The account's id on this installation, which names its folder.
    let id: String
    /// The account's Server Addresses, in order of preference: one or more,
    /// of which the app uses the most preferred that answers as the server.
    var addresses: [URL]
    var username: String
    var userID: Int
    var deviceID: String
    /// The Shisho release the server ran when it was last heard from.
    var serverVersion: String
    var thumbnailRenderKey: String
    var capabilities: [String]
    /// The server ended the Device's sign-in (revoked, or the user was
    /// deactivated). The account keeps its data until it signs in again.
    var signedOut: Bool
    /// The server's instance id, which tells it apart from another server
    /// set up again from scratch at the same address.
    var instanceID: String
    /// The app protocols the server accepts, from its server info, or nil
    /// for an account from before the app read them. The account speaks
    /// the highest both sides accept (`AppProtocol.choose`).
    var protocolMin: Int?
    var protocolMax: Int?

    /// The protocol the account speaks to its server.
    var appProtocol: Int {
        AppProtocol.choose(serverMin: protocolMin, serverMax: protocolMax)
    }

    /// The folder holding this account's database.
    var folder: URL {
        AccountData(accountID: id).folder
    }

    /// The account as named by its server (`ServerAddresses.name`).
    var serverName: String {
        ServerAddresses.name(addresses)
    }

    /// serverName for text that wraps, as in a dialog's title.
    var serverNameInText: String {
        ServerAddresses.wrapping(serverName)
    }
}

extension Account {
    private enum CodingKeys: String, CodingKey {
        case id, addresses, username, userID, deviceID, serverVersion, thumbnailRenderKey, capabilities, signedOut, instanceID
        case protocolMin, protocolMax
        /// The one address an account had before it could have several. It's
        /// still written, as the first address, so an older build reading the
        /// list finds every account.
        case serverURL
    }

    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        if let addresses = try container.decodeIfPresent([URL].self, forKey: .addresses), !addresses.isEmpty {
            self.addresses = addresses
        } else {
            addresses = [try container.decode(URL.self, forKey: .serverURL)]
        }
        username = try container.decode(String.self, forKey: .username)
        userID = try container.decode(Int.self, forKey: .userID)
        deviceID = try container.decode(String.self, forKey: .deviceID)
        serverVersion = try container.decode(String.self, forKey: .serverVersion)
        thumbnailRenderKey = try container.decode(String.self, forKey: .thumbnailRenderKey)
        capabilities = try container.decode([String].self, forKey: .capabilities)
        signedOut = try container.decode(Bool.self, forKey: .signedOut)
        instanceID = try container.decode(String.self, forKey: .instanceID)
        protocolMin = try container.decodeIfPresent(Int.self, forKey: .protocolMin)
        protocolMax = try container.decodeIfPresent(Int.self, forKey: .protocolMax)
    }

    func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(id, forKey: .id)
        try container.encode(addresses, forKey: .addresses)
        try container.encodeIfPresent(addresses.first, forKey: .serverURL)
        try container.encode(username, forKey: .username)
        try container.encode(userID, forKey: .userID)
        try container.encode(deviceID, forKey: .deviceID)
        try container.encode(serverVersion, forKey: .serverVersion)
        try container.encode(thumbnailRenderKey, forKey: .thumbnailRenderKey)
        try container.encode(capabilities, forKey: .capabilities)
        try container.encode(signedOut, forKey: .signedOut)
        try container.encode(instanceID, forKey: .instanceID)
        try container.encodeIfPresent(protocolMin, forKey: .protocolMin)
        try container.encodeIfPresent(protocolMax, forKey: .protocolMax)
    }
}

/// How a sign-in relates to the accounts already on this installation.
enum AccountMatch: Equatable {
    /// No account for this user on this server yet.
    case new
    /// The account signed in to before, to keep using with its journal.
    case same(Account)
    /// An account for the same address and user id on another server
    /// instance: the server was set up again from scratch, so this is a
    /// new account, and the old one's data is for a server that's gone.
    case replaced(Account)
}

/// Everything this installation keeps for one account, so removing the
/// account removes all of it. Something new kept per account adds its
/// location or settings key here, and removal follows.
struct AccountData {
    let accountID: String

    /// The folder holding the account's database.
    var folder: URL {
        AccountStore.accountsFolder.appendingPathComponent(accountID, isDirectory: true)
    }

    /// The account's database.
    var catalogPath: String {
        folder.appendingPathComponent("catalog.sqlite").path
    }

    /// The folder holding the account's Downloads.
    var downloadsFolder: URL {
        folder.appendingPathComponent("Downloads", isDirectory: true)
    }

    /// Every folder kept for the account: one, holding its database,
    /// Downloads, and covers.
    var folders: [URL] {
        [folder]
    }

    // The account's settings on this device, by key.

    /// The Library picked.
    var libraryIDKey: String { "libraryID.\(accountID)" }
    /// The order picked for a Library, or 0 for every Library.
    func sortKey(libraryID: Int) -> String { sortKeyPrefix + String(libraryID) }
    /// The order picked on this device for a Library, in the sort parameter
    /// form, or nil for the one the user saved on the web.
    func pickedSort(libraryID: Int) -> String? { UserDefaults.standard.string(forKey: sortKey(libraryID: libraryID)) }
    private var sortKeyPrefix: String { "sort.\(accountID)." }
    /// The audiobook File the player had open.
    var lastFileKey: String { "player.lastFile.\(accountID)" }
    /// The Books downloaded since they came into the top of To Read
    /// (`ToReadDownloads`).
    var toReadDownloadsKey: String { Self.toReadDownloadsPrefix + accountID }
    /// What each account's `toReadDownloadsKey` starts with.
    static let toReadDownloadsPrefix = "downloads.toRead."
    /// The Files downloaded since they became the ones Currently Reading's
    /// Books are read in (`CurrentlyReadingDownloads`).
    var currentlyReadingDownloadsKey: String { Self.currentlyReadingDownloadsPrefix + accountID }
    /// What each account's `currentlyReadingDownloadsKey` starts with.
    static let currentlyReadingDownloadsPrefix = "downloads.currentlyReading."
    /// The account's color and icon (`AccountLook`).
    var lookKey: String { "accountLook.\(accountID)" }
    /// The speed picked for an audiobook File.
    func speedKey(fileID: Int) -> String { speedKeyPrefix + String(fileID) }
    private var speedKeyPrefix: String { "player.speed.\(accountID).file." }

    /// Deletes the account's folders, its credential, and its settings on
    /// this device.
    func remove(defaults: UserDefaults = .standard) {
        removeFolders()
        removeCredentialAndSettings(defaults: defaults)
    }

    /// Deletes the account's folders, which can hold thousands of covers,
    /// and the bytes its paused Downloads kept in the app's temporary
    /// folder, outside them.
    func removeFolders() {
        DownloadResume.prune(in: downloadsFolder) { _ in true }
        for folder in folders {
            try? FileManager.default.removeItem(at: folder)
        }
    }

    func removeCredentialAndSettings(defaults: UserDefaults = .standard) {
        Keychain.removeCredential(for: accountID)
        Keychain.removeCredential(for: EarlierCredentials.keychainAccount(for: accountID))
        let exact: Set = [libraryIDKey, lastFileKey, toReadDownloadsKey, currentlyReadingDownloadsKey, lookKey]
        let prefixes = [sortKeyPrefix, speedKeyPrefix]
        for key in defaults.dictionaryRepresentation().keys
        where exact.contains(key) || prefixes.contains(where: { key.hasPrefix($0) }) {
            defaults.removeObject(forKey: key)
        }
    }
}

/// The accounts this installation signed in to, kept in Application
/// Support. Credentials stay in the Keychain, never here.
final class AccountStore {
    static var accountsFolder: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("Accounts", isDirectory: true)
    }

    private static var defaultIndexURL: URL {
        accountsFolder.appendingPathComponent("accounts.json")
    }

    /// Where the list is kept.
    private let indexURL: URL
    /// Where the accounts' settings are kept.
    private let defaults: UserDefaults
    /// Runs work that deletes a removed account's folders, off the main
    /// thread.
    private let inBackground: (@escaping @Sendable () -> Void) -> Void

    private struct Index: Codable {
        var accounts: [Account] = []
        var currentID: String?
        /// The account opened each time the app starts, while it's signed in.
        var primaryID: String?
        /// Accounts removed whose folders may not all be deleted yet.
        var removing: [String]?
    }

    private var index: Index

    /// The list in the app's Application Support, unless the tests keep it
    /// elsewhere.
    init(indexURL: URL? = nil, defaults: UserDefaults = .standard,
         inBackground: @escaping (@escaping @Sendable () -> Void) -> Void = { work in Task.detached(priority: .utility) { work() } }) {
        self.indexURL = indexURL ?? AccountStore.defaultIndexURL
        self.defaults = defaults
        self.inBackground = inBackground
        if let data = try? Data(contentsOf: self.indexURL),
           let decoded = try? JSONDecoder().decode(Index.self, from: data) {
            index = decoded
        } else {
            index = Index()
        }
        // Deleting a removed account's folders goes on in the background, so
        // quitting can cut it short. What's left is deleted now, and an
        // account stays listed until a launch finds its folders gone.
        if let removing = index.removing {
            let left = AccountStore.withFoldersLeft(removing)
            if left != removing {
                index.removing = left.isEmpty ? nil : left
                write()
            }
            if !left.isEmpty {
                inBackground {
                    for id in left {
                        AccountData(accountID: id).removeFolders()
                    }
                }
            }
        }
    }

    /// The accounts among ids with any of their folders still on disk.
    static func withFoldersLeft(_ ids: [String]) -> [String] {
        ids.filter { id in
            AccountData(accountID: id).folders.contains { FileManager.default.fileExists(atPath: $0.path) }
        }
    }

    var accounts: [Account] { index.accounts }

    var current: Account? {
        index.accounts.first { $0.id == index.currentID }
    }

    /// The account the app opens each time it starts, whichever it was on
    /// when it ended, so other accounts stay open only while the app is.
    var primary: Account? {
        index.accounts.first { $0.id == index.primaryID }
    }

    /// Makes the account with id the primary one, or with nil leaves none,
    /// and whether that reached the disk. Only an account on the list can be.
    @discardableResult
    func setPrimary(_ id: String?) -> Bool {
        if let id, !index.accounts.contains(where: { $0.id == id }) {
            return false
        }
        let before = index
        index.primaryID = id
        guard write() else {
            index = before
            return false
        }
        return true
    }

    /// The account to open as the app starts: the primary one while it's
    /// signed in, made current, or else the current one.
    func launching(hasCredential: (String) -> Bool) -> Account? {
        if let primary, primary.id != index.currentID,
           !AccountSwitching.isSignedOut(primary, hasCredential: hasCredential) {
            index.currentID = primary.id
            write()
        }
        return current
    }

    /// The account a sign-in to a user on a server is, so signing in again
    /// reuses its database.
    func match(address: URL, userID: Int, instanceID: String) -> AccountMatch {
        AccountStore.match(index.accounts, address: address, userID: userID, instanceID: instanceID)
    }

    /// The account for a user on a server: the one with the address among
    /// its addresses and the same user id, unless it was made on another
    /// instance of the server. Another instance at a local address of an
    /// account with one on the internet is someone else's server on this
    /// network, as it is for a check, so the sign-in makes another account.
    static func match(_ accounts: [Account], address: URL, userID: Int, instanceID: String) -> AccountMatch {
        let candidates = accounts.filter { $0.addresses.contains(address) && $0.userID == userID }
        // The account for this very instance wins over one it replaced.
        if let same = candidates.first(where: { $0.instanceID == instanceID }) {
            return .same(same)
        }
        guard let replaced = candidates.first(where: { ServerAddresses.replacedAt(address, addresses: $0.addresses) }) else {
            return .new
        }
        return .replaced(replaced)
    }

    /// The account a sign-in at address is offered the address for instead:
    /// one signed in on the server that answered there with instanceID, for
    /// the same username, that doesn't have the address yet.
    func addressOffer(address: URL, instanceID: String, username: String) -> Account? {
        AccountStore.addressOffer(index.accounts, address: address, instanceID: instanceID, username: username,
                                  hasCredential: { Keychain.credential(for: $0) != nil })
    }

    /// Whether a sign-in at address could be offered to an account, before
    /// asking the address which server it is, which a first sign-in skips.
    func mayOfferAddress(_ address: URL, username: String) -> Bool {
        !AccountStore.offerable(index.accounts, address: address, username: username,
                                hasCredential: { Keychain.credential(for: $0) != nil }).isEmpty
    }

    static func addressOffer(_ accounts: [Account], address: URL, instanceID: String, username: String,
                             hasCredential: (String) -> Bool) -> Account? {
        guard !instanceID.isEmpty else { return nil }
        return offerable(accounts, address: address, username: username, hasCredential: hasCredential)
            .first { $0.instanceID == instanceID }
    }

    /// The accounts signed in for username, its spelling told apart ignoring
    /// case, that could be offered address. None when one for the user
    /// already has it, even signed out, since the sign-in is to that one.
    static func offerable(_ accounts: [Account], address: URL, username: String, hasCredential: (String) -> Bool) -> [Account] {
        let users = accounts.filter {
            $0.username.caseInsensitiveCompare(username.trimmingCharacters(in: .whitespaces)) == .orderedSame
        }
        guard !users.contains(where: { $0.addresses.contains(address) }) else { return [] }
        return users.filter { !AccountSwitching.isSignedOut($0, hasCredential: hasCredential) }
    }

    /// Saves account, and whether that reached the disk.
    @discardableResult
    func save(_ account: Account, makeCurrent: Bool = true) -> Bool {
        if let position = index.accounts.firstIndex(where: { $0.id == account.id }) {
            index.accounts[position] = account
        } else {
            index.accounts.append(account)
        }
        if makeCurrent {
            index.currentID = account.id
        }
        return write()
    }

    /// Saves account as the current one in place of replaced, in one write,
    /// then deletes everything kept for replaced, unsent changes included.
    /// If the write fails, nothing changes, in memory or on disk, and it
    /// returns false.
    func save(_ account: Account, replacing replaced: Account) -> Bool {
        let before = index
        index.accounts.removeAll { $0.id == replaced.id }
        // The account in its place takes over as primary.
        if index.primaryID == replaced.id {
            index.primaryID = account.id
        }
        index.removing = (index.removing ?? []) + [replaced.id]
        guard save(account) else {
            index = before
            return false
        }
        deleteData(replaced.id)
        return true
    }

    /// Removes a signed-out account from this device: the list drops it, in
    /// one write, then everything kept for it is deleted, unsent changes
    /// included. A signed-in account isn't removed, since it's signed out
    /// first. If the write fails, nothing changes, in memory or on disk, and
    /// it returns false.
    func remove(_ id: String) -> Bool {
        guard let account = index.accounts.first(where: { $0.id == id }),
              AccountSwitching.isSignedOut(account, hasCredential: { Keychain.credential(for: $0) != nil })
        else { return false }
        let before = index
        index.accounts.removeAll { $0.id == id }
        if index.currentID == id {
            index.currentID = nil
        }
        if index.primaryID == id {
            index.primaryID = nil
        }
        index.removing = (index.removing ?? []) + [id]
        guard write() else {
            index = before
            return false
        }
        deleteData(id)
        return true
    }

    /// Deletes what's kept for an account the list no longer has. Nothing
    /// opens its folders again, and deleting what may be thousands of covers
    /// needn't hold anything up. It's listed as removing, so a quit before
    /// this finishes is caught on the next launch.
    private func deleteData(_ id: String) {
        let removed = AccountData(accountID: id)
        removed.removeCredentialAndSettings(defaults: defaults)
        inBackground { removed.removeFolders() }
    }

    /// Stops using the current account, keeping its data for signing in
    /// again.
    func leaveCurrent() {
        index.currentID = nil
        write()
    }

    @discardableResult
    private func write() -> Bool {
        do {
            try FileManager.default.createDirectory(at: indexURL.deletingLastPathComponent(), withIntermediateDirectories: true)
            let data = try JSONEncoder().encode(index)
            try data.write(to: indexURL, options: [.atomic, .completeFileProtectionUntilFirstUserAuthentication])
            return true
        } catch {
            Task { await Diagnostics.shared.log(.app, "couldn't save the accounts: \(Diagnostics.describe(error))") }
            return false
        }
    }
}

/// Which account takes over when one's sign-in ends, by the user signing
/// out or by the server ending it, so the user's other libraries stay in
/// reach, and which the sign-in screen offers instead of signing in.
enum AccountSwitching {
    /// The accounts signed in on this device, other than except, in order:
    /// not signed out, with their credential still in the Keychain.
    static func signedIn(in accounts: [Account], except: String?, hasCredential: (String) -> Bool) -> [Account] {
        accounts.filter { $0.id != except && !isSignedOut($0, hasCredential: hasCredential) }
    }

    /// The accounts the sign-in screen lists, other than except, whose own
    /// sign-in it's for: those signed in, to open, then those signed out, to
    /// sign in to again or remove. Once the last account is signed out of,
    /// the screen is the only way to reach them.
    static func onSignInScreen(in accounts: [Account], except: String?, hasCredential: (String) -> Bool) -> [Account] {
        let others = accounts.filter { $0.id != except }
        return others.filter { !isSignedOut($0, hasCredential: hasCredential) } + others.filter { isSignedOut($0, hasCredential: hasCredential) }
    }

    /// Whether account is signed out on this device: the server or the user
    /// ended its sign-in, or its credential is gone. Only such an account can
    /// be removed.
    static func isSignedOut(_ account: Account, hasCredential: (String) -> Bool) -> Bool {
        account.signedOut || !hasCredential(account.id)
    }

    /// The account to open after ended's sign-in ends, or nil for none: the
    /// primary one while it's signed in, or else the first signed in.
    static func next(after ended: String, in accounts: [Account], primaryID: String? = nil, hasCredential: (String) -> Bool) -> Account? {
        let others = signedIn(in: accounts, except: ended, hasCredential: hasCredential)
        return others.first { $0.id == primaryID } ?? others.first
    }

    /// What pressing and holding account offers for being primary: to stop
    /// being primary, or, with several accounts, to become it while signed
    /// in. Nil for neither, as with one account there's nothing else to open
    /// at launch.
    static func primaryAction(for account: Account, primaryID: String?, accountCount: Int, hasCredential: (String) -> Bool) -> PrimaryAction? {
        if account.id == primaryID {
            return .remove
        }
        if accountCount > 1, !isSignedOut(account, hasCredential: hasCredential) {
            return .make
        }
        return nil
    }
}

/// What pressing and holding an account offers for being primary.
enum PrimaryAction {
    case make
    case remove
}
