import Foundation
import Network
import os
import ShishoAPI

/// Why a request to a Shisho server didn't succeed, in the terms the app
/// explains to the user.
enum APIError: Error, Equatable {
    /// The server's Shisho predates the Shisho app.
    case serverPredatesApp
    /// The server needs a newer app. serverVersion is known once signed in.
    case appTooOld(serverVersion: String?)
    /// The app needs a newer server.
    case serverTooOld(serverVersion: String?)
    /// A Demo Mode server, which the app doesn't connect to.
    case demoMode
    /// The username or password is wrong.
    case wrongPassword
    /// The account's password must be changed on the web first.
    case passwordResetRequired
    /// The account can't read Books.
    case noAccess
    /// The Device was revoked, or its user deactivated: sign in again.
    case signedOut
    /// The server at the account's address isn't the one the account was
    /// made on, such as one set up again from scratch: sign in again.
    case serverReplaced
    /// Something in front of the server, such as an authentication proxy,
    /// refused the request. The credential is still good.
    case blockedByProxy
    /// The server couldn't be reached.
    case unreachable(String)
    /// iOS keeps the app off the local network, where the server is: its
    /// Local Network permission is off, or still being asked for.
    case localNetworkDenied
    /// The server's certificate isn't one the device trusts.
    case untrustedCertificate
    /// Anything else the server said.
    case server(status: Int, message: String)
}

extension APIError {
    /// Whether the server turned the request away for the app protocol it
    /// named (426), either side being too old.
    var isVersionGap: Bool {
        switch self {
        case .appTooOld, .serverTooOld: true
        default: false
        }
    }
}

/// A request that failed before any of it reached the server, so the server
/// can't have acted on it, with why. Only the journal asks to tell these apart
/// (APIClient.journal).
struct RequestNotSent: Error {
    let error: APIError
}

/// The one HTTP layer every request of one account goes through. Requests
/// skip the URL cache, so every response the app reads capabilities from
/// came from the server (ADR 0020). The system's trust store, including
/// root certificates the user installed and trusted, checks HTTPS.
///
/// An account has one or more Server Addresses, in order of preference, and
/// requests go to the address in use: the most preferred one that last
/// answered as the account's server (`checkServer`). The credential never
/// goes to an address before it has answered so.
final class APIClient: Sendable {
    private let credential: String?
    private let session: URLSession
    /// Called with each capability list a server response carries. It's
    /// fixed at creation, since requests on any thread read it.
    private let onCapabilities: (@Sendable ([String]) -> Void)?
    /// The server instance the account was made on, which every request
    /// names so a server set up again refuses to sync it. Empty for an
    /// account from before servers had one, until a response says.
    private let instance: OSAllocatedUnfairLock<String>
    /// Called once with the instance an account without one learns.
    private let onInstance: (@Sendable (String) -> Void)?
    /// Called when a check finds the account's server was set up again from
    /// scratch (`ServerAddresses.choose`).
    private let onServerReplaced: (@Sendable () -> Void)?
    /// Whether the server can be reached, which every request reads and
    /// updates.
    let reachability = ServerReachability()
    /// The app protocol every request names (ADR 0020), the account's
    /// choice for its server (`AppProtocol.choose`), which changes when the
    /// server's range does.
    private let appProtocol: OSAllocatedUnfairLock<Int>

    private struct Addresses: Sendable {
        var list: [URL]
        var inUse: URL?
        /// Counts changes to the list and to the device's network, so a check
        /// of an older list, or made on the network before, changes nothing.
        var generation = 0
        /// The check running, which another joins, and the list it's of.
        var checking: Task<Bool, Never>?
        var checkingGeneration = -1
        /// Why the most preferred address didn't answer, while none does,
        /// so a request says that rather than only that it couldn't.
        var failure: APIError?
    }

    private let addresses: OSAllocatedUnfairLock<Addresses>
    private let onAddress: OSAllocatedUnfairLock<(@Sendable (URL?) -> Void)?> = OSAllocatedUnfairLock(initialState: nil)
    private let onOtherServer: OSAllocatedUnfairLock<(@Sendable (URL) -> Void)?> = OSAllocatedUnfairLock(initialState: nil)

    /// A client for one address that's known to answer as the server, as a
    /// sign-in's is, and the tests'.
    /// protocolClasses answer requests before the network, for tests.
    convenience init(baseURL: URL, credential: String?, instanceID: String = "", appProtocol: Int = AppProtocol.first,
                     onCapabilities: (@Sendable ([String]) -> Void)? = nil, onInstance: (@Sendable (String) -> Void)? = nil,
                     protocolClasses: [AnyClass] = []) {
        self.init(addresses: [baseURL], inUse: baseURL, credential: credential, instanceID: instanceID, appProtocol: appProtocol,
                  onCapabilities: onCapabilities, onInstance: onInstance, protocolClasses: protocolClasses)
    }

    /// An account's client, which uses none of addresses until a check finds
    /// which answers, unless inUse is one known to have just answered.
    init(addresses: [URL], inUse: URL? = nil, credential: String?, instanceID: String = "", appProtocol: Int = AppProtocol.first,
         onCapabilities: (@Sendable ([String]) -> Void)? = nil, onInstance: (@Sendable (String) -> Void)? = nil,
         onServerReplaced: (@Sendable () -> Void)? = nil, protocolClasses: [AnyClass] = []) {
        self.addresses = OSAllocatedUnfairLock(initialState: Addresses(list: addresses, inUse: inUse))
        self.credential = credential
        self.appProtocol = OSAllocatedUnfairLock(initialState: appProtocol)
        self.onCapabilities = onCapabilities
        instance = OSAllocatedUnfairLock(initialState: instanceID)
        self.onInstance = onInstance
        self.onServerReplaced = onServerReplaced
        let configuration = URLSessionConfiguration.ephemeral
        configuration.urlCache = nil
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.httpCookieStorage = nil
        configuration.timeoutIntervalForRequest = 30
        configuration.waitsForConnectivity = false
        configuration.protocolClasses = protocolClasses + (configuration.protocolClasses ?? [])
        session = URLSession(configuration: configuration, delegate: RedirectPolicy(), delegateQueue: nil)
    }

    deinit {
        // The session holds its delegate until it's invalidated.
        session.finishTasksAndInvalidate()
    }

    /// The app protocol requests name now.
    var speaks: Int {
        appProtocol.withLock { $0 }
    }

    /// Names appProtocol on every request from now on, streams included.
    func speak(_ appProtocol: Int) {
        self.appProtocol.withLock { $0 = appProtocol }
    }

    // MARK: - Server Addresses

    /// The address requests go to now, or nil while none answers as the
    /// account's server.
    var addressInUse: URL? {
        addresses.withLock { $0.inUse }
    }

    /// Called with the address in use whenever it changes, from any thread.
    func observeAddress(_ handler: @escaping @Sendable (URL?) -> Void) {
        onAddress.withLock { $0 = handler }
    }

    private func notifyAddress(_ address: URL?) {
        onAddress.withLock { $0 }?(address)
    }

    /// Called with an address that a check or a request heard another
    /// server answer at, from any thread: transfers made outside the client,
    /// as background downloads and streams, stop going there.
    func observeOtherServer(_ handler: @escaping @Sendable (URL) -> Void) {
        onOtherServer.withLock { $0 = handler }
    }

    private func notifyOtherServer(_ address: URL) {
        onOtherServer.withLock { $0 }?(address)
    }

    /// Replaces the account's addresses. The one in use stays while it's
    /// listed; the caller checks again to settle which is used.
    func setAddresses(_ list: [URL]) {
        let (changed, inUse) = addresses.withLock { state -> (Bool, URL?) in
            state.list = list
            state.generation += 1
            let before = state.inUse
            if let current = state.inUse, !list.contains(current) {
                state.inUse = nil
            }
            return (before != state.inUse, state.inUse)
        }
        if changed {
            notifyAddress(inUse)
        }
    }

    /// How one address answered a check: the instance it named, or why it
    /// didn't answer as a Shisho server. answered says something did answer,
    /// such as a proxy in front of the server, or with a certificate the
    /// device doesn't trust, rather than nothing at all.
    struct Probe: Sendable {
        let instance: String?
        let failure: APIError?
        var answered = true
    }

    /// Asks address which Shisho server it is, quickly, carrying neither the
    /// credential nor the account's instance, since it may be another
    /// server.
    func probe(_ address: URL) async -> Probe {
        var request = URLRequest(url: address.appendingPathComponent("mobile/server"))
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        for field in identity where field.header != "Authorization" && field.header != "X-Shisho-Instance" {
            request.setValue(field.headerValue, forHTTPHeaderField: field.header)
        }
        request.timeoutInterval = APIClient.probeTimeout
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            return Probe(instance: nil, failure: APIClient.transportError(error),
                         answered: !ConnectionRules.meansUnreachable(error))
        }
        guard let http = response as? HTTPURLResponse else {
            return Probe(instance: nil, failure: .unreachable("No response"), answered: false)
        }
        guard (200..<300).contains(http.statusCode) else {
            return Probe(instance: nil, failure: APIClient.probeError(status: http.statusCode, response: http, body: data))
        }
        struct Shape: Decodable {
            let instance_id: String
        }
        guard let shape = try? JSONDecoder().decode(Shape.self, from: data), !shape.instance_id.isEmpty else {
            return Probe(instance: nil, failure: http.mimeType == "text/html" ? .blockedByProxy : .serverPredatesApp)
        }
        return Probe(instance: shape.instance_id, failure: nil)
    }

    /// Why an address refused a check. Shisho answers it without a
    /// credential, so a refusal that would end the account's sign-in, or say
    /// it was set up again, came from whatever is at the address, which
    /// hasn't said it's the account's server: it says only that something
    /// is in the way.
    static func probeError(status: Int, response: HTTPURLResponse, body: Data) -> APIError {
        switch error(status: status, response: response, body: body) {
        case .signedOut, .serverReplaced, .noAccess, .passwordResetRequired, .wrongPassword:
            return .blockedByProxy
        case let other:
            return other
        }
    }

    /// How long a check waits for each address, long enough that a slow
    /// connection, or a busy phone, isn't taken for none.
    static let probeTimeout: TimeInterval = 5
    /// How long from the start of a check more preferred addresses get
    /// before a less preferred one that answered as the server is used: a
    /// home address away from home may never answer, and the check goes on
    /// without it.
    static let preferredWait: Duration = .seconds(2)

    /// Checks every address at once and uses the most preferred that answers
    /// as the account's server, or none, and whether one does. A check while
    /// one runs joins it, unless the addresses changed since it started.
    ///
    /// The address is picked by which answers as the same server, not by
    /// the Wi-Fi network's name, as some apps do. Reading the network's name
    /// needs the Access WiFi Information entitlement and precise location,
    /// and NEHotspotNetwork.fetchCurrent can still return nil, and gives
    /// nothing in the background, as when an audiobook plays on leaving
    /// home. Asking each address needs no permission, works in the
    /// background, and treats a VPN's address as just another address. The
    /// cost: after a network change, an address that no longer answers holds
    /// up a less preferred one that does for up to preferredWait, and a check
    /// where none answers lasts probeTimeout.
    @discardableResult
    func checkServer() async -> Bool {
        while true {
            let (task, generation) = addresses.withLock { state -> (Task<Bool, Never>, Int) in
                if let running = state.checking, state.checkingGeneration == state.generation {
                    return (running, state.generation)
                }
                let generation = state.generation
                let list = state.list
                let task = Task { await self.choose(from: list, generation: generation) }
                state.checking = task
                state.checkingGeneration = generation
                return (task, generation)
            }
            let found = await task.value
            // The addresses changed while it ran: the new ones are checked.
            if addresses.withLock({ $0.generation }) == generation {
                return found
            }
        }
    }

    private func choose(from list: [URL], generation: Int) async -> Bool {
        let account = instance.withLock { $0 }
        var answers: [URL: ServerAddresses.Answer] = [:]
        var probes: [URL: Probe] = [:]
        // An address's answer, or nil once the more preferred addresses have
        // had their wait.
        await withTaskGroup(of: (URL, Probe)?.self) { group in
            for address in list {
                group.addTask { (address, await self.probe(address)) }
            }
            if list.count > 1 {
                group.addTask {
                    try? await Task.sleep(for: APIClient.preferredWait)
                    return nil
                }
            }
            var waited = false
            // Settled at the latest once every address is heard from, so the
            // wait never outlasts the check.
            for await next in group {
                if let (address, probe) = next {
                    answers[address] = ServerAddresses.answer(instance: probe.instance, account: account)
                    probes[address] = probe
                } else {
                    waited = true
                }
                if ServerAddresses.settled(list, answers: answers, waitedForPreferred: waited) {
                    group.cancelAll()
                    break
                }
            }
        }
        let choice = ServerAddresses.choose(list, answers: answers)
        let chosen: URL? = if case .use(let address) = choice { address } else { nil }
        let replaced = choice == .none(replaced: true)
        // Why none answers: as the most preferred address that answered
        // with anything says it, or else the most preferred's failure.
        let failed = list.compactMap { probes[$0] }.filter { $0.failure != nil }
        let failure = chosen == nil ? (failed.first(where: \.answered) ?? failed.first)?.failure : nil
        // An answer that isn't the server's, as from a proxy in front of
        // it, is said as a request would say it, not as no answer.
        let answered = chosen != nil || (!replaced && failed.contains(where: \.answered))
        let (current, changed) = addresses.withLock { state -> (Bool, Bool) in
            if state.checkingGeneration == generation {
                state.checking = nil
            }
            guard state.generation == generation else { return (false, false) }
            let changed = state.inUse != chosen
            state.inUse = chosen
            state.failure = failure
            return (true, changed)
        }
        // Whatever this check decides, nothing more goes where another
        // server answered.
        for address in list where answers[address] == .other {
            notifyOtherServer(address)
        }
        // A check of addresses since changed decides nothing.
        guard current else { return chosen != nil }
        if answered {
            reachability.answered()
        } else {
            reachability.noneAnswer()
        }
        if changed {
            notifyAddress(chosen)
        }
        if replaced {
            onServerReplaced?()
        }
        return chosen != nil
    }

    /// The address a request goes to: the one in use, or, with none, the
    /// one a check finds. Nil when none answers as the server.
    private func addressForRequest() async -> URL? {
        if let inUse = addressInUse {
            return inUse
        }
        await checkServer()
        return addressInUse
    }

    /// Why a request found no address to go to.
    private var noAddress: APIError {
        addresses.withLock { $0.failure } ?? .unreachable("offline")
    }

    /// A request to address got no answer. Only one to the address in use
    /// says the server can't be reached: a stream or download still on an
    /// address used before says nothing about the one in use now. One that
    /// says so looks for an address that answers.
    /// With other addresses, the check says whether the server can be
    /// reached, so switching to another doesn't first say it can't.
    private func requestFailed(_ error: Error, at address: URL) {
        let (current, only) = addresses.withLock { state -> (Bool, Bool) in
            guard state.inUse == address else { return (false, false) }
            if ConnectionRules.meansUnreachable(error) {
                state.failure = APIClient.transportError(error)
            }
            return (true, state.list.count == 1)
        }
        guard current, ConnectionRules.meansUnreachable(error) else { return }
        if only {
            reachability.failed(error)
        }
        Task { await self.checkServer() }
    }

    /// What a request at address does about an answer from another server
    /// there. At a local address of an account with one on the internet,
    /// that's someone else's server on this network: the address stops being
    /// used, and another is looked for. Elsewhere, the account's server was
    /// set up again.
    /// An answer from an address no longer in use, as one removed, or left
    /// for another while the request waited, says nothing of the account's
    /// server.
    private func anotherServer(at address: URL) -> APIError {
        notifyOtherServer(address)
        let (replaced, dropped) = addresses.withLock { state -> (Bool, Bool) in
            guard state.inUse == address else { return (false, false) }
            if ServerAddresses.replacedAt(address, addresses: state.list) {
                return (true, false)
            }
            state.inUse = nil
            // A check running may have heard it answer as the account's
            // server, before this.
            state.generation += 1
            return (false, true)
        }
        if replaced {
            return .serverReplaced
        }
        if dropped {
            notifyAddress(nil)
        }
        Task { await self.checkServer() }
        return .unreachable("another server answers at this address")
    }

    /// The device's network changed, to none when available is false. A
    /// plain HTTP local address in use answered on the network before, and
    /// on this one can be someone else's server, so it isn't used again
    /// until it answers again; the caller checks. An HTTPS address stays,
    /// its certificate saying whose it is, unless there's no network at
    /// all. A check running was made on the network before, so it decides
    /// nothing.
    ///
    /// Transfers the client doesn't make, as background downloads and
    /// streams, are the caller's to stop.
    func networkChanged(available: Bool = true) {
        let dropped = addresses.withLock { state -> Bool in
            state.generation += 1
            guard let inUse = state.inUse, !available || !APIClient.trusted(inUse) else { return false }
            state.inUse = nil
            return true
        }
        if dropped {
            notifyAddress(nil)
        }
    }

    /// Whether address says whose server answers there on any network: one
    /// on the internet, or one with a certificate.
    static func trusted(_ address: URL) -> Bool {
        address.scheme != "http" || !ServerAddresses.isLocal(address)
    }

    /// A transfer made outside the client, as a background download or a
    /// stream, failed at url. At the address in use, another address may
    /// answer, so a check looks; one at an address used before says nothing
    /// of the one in use now.
    func transferFailed(at url: URL) {
        guard let inUse = addressInUse, APIClient.url(url, isAt: inUse) else { return }
        Task { await self.checkServer() }
    }

    /// The account's addresses, in order of preference.
    var listedAddresses: [URL] { addresses.withLock { $0.list } }

    /// How address answers now, as a check asks it, for a transfer made
    /// outside the client: a background download, which iOS holds while
    /// its address doesn't answer.
    func answer(at address: URL) async -> ServerAddresses.Answer {
        let answer = await probe(address)
        return ServerAddresses.answer(instance: answer.instance, account: instance.withLock { $0 })
    }

    /// Whether url goes to address.
    static func url(_ url: URL, isAt address: URL) -> Bool {
        let base = address.path().hasSuffix("/") ? String(address.path().dropLast()) : address.path()
        return url.scheme == address.scheme && url.host() == address.host() && url.port == address.port
            && (url.path() == base || url.path().hasPrefix(base + "/"))
    }

    /// A request to address got an answer, with anything.
    private func requestAnswered(at address: URL) {
        guard addressInUse == address else { return }
        reachability.answered()
    }

    // MARK: - Requests

    /// The server info: the app protocols the server accepts, and what it
    /// offers the protocol this request names. It needs no sign-in, so a
    /// sign-in reads it first to pick the protocol to sign in with.
    func serverInfo() async throws -> Shishoapp.ServerInfo {
        let body = try await data("mobile/server", readsCapabilities: false)
        guard let info = try? makeShishoDecoder().decode(Shishoapp.ServerInfo.self, from: body), info.protocolMax > 0 else {
            throw APIError.serverPredatesApp
        }
        return info
    }

    /// Signs in, sending earlierCredentials (`EarlierCredentials`) only when
    /// there are some, and newPassword (`PasswordReset`) only when there's
    /// one, since a server that doesn't list them refuses the fields.
    func signIn(username: String, password: String, deviceName: String,
                earlierCredentials: [String] = [], newPassword: String? = nil) async throws -> Shishoapp.SignInResponse {
        let payload = Shishoapp.SignInPayload(
            username: username, password: password, installationId: Installation.id,
            deviceName: deviceName, appVersion: Installation.appVersion,
            earlierCredentials: earlierCredentials.isEmpty ? nil : earlierCredentials,
            newPassword: newPassword
        )
        do {
            return try APIClient.signInResponse(await data("mobile/sign-in", method: "POST", body: try JSONEncoder().encode(payload)))
        } catch APIError.server(let status, _) where status == 404 || status == 405 {
            throw APIError.serverPredatesApp
        } catch APIError.signedOut {
            throw APIError.wrongPassword
        }
    }

    /// Signs the Device out on the server, so its credential stops working.
    /// It's best effort: a sign-out offline still forgets the credential.
    /// It's tried whatever was last heard of the server, which may be out of
    /// date, since a credential left valid on a server that's back is worse
    /// than a request that fails. It says whether the credential stopped
    /// working, or had already.
    @discardableResult
    func signOut() async -> Bool {
        do {
            _ = try await data("mobile/device", method: "DELETE", check: true)
            return true
        } catch APIError.signedOut {
            return true
        } catch {
            return false
        }
    }

    /// One page of the feed, and what the user can access now, when the
    /// server says (ADR 0023).
    struct FeedPage: Sendable {
        let response: Shishoapp.FeedResponse
        let access: Shishoapp.FeedAccess?
    }

    /// The changes after cursor. expiredThrough is the last page's, so the
    /// server can tell a cursor that missed expired deletions from one that
    /// was downloading from the start when they expired.
    /// withoutPages leaves CBZs' pages out, for a server listing
    /// `page_lists`, where PageLists fetches them for the Files downloaded.
    func changes(cursor: Int, expiredThrough: Int, limit: Int = 500, withoutPages: Bool = false) async throws -> FeedPage {
        var query = [
            URLQueryItem(name: "cursor", value: String(cursor)),
            URLQueryItem(name: "expired_through", value: String(expiredThrough)),
            URLQueryItem(name: "limit", value: String(limit)),
        ]
        if withoutPages {
            query.append(URLQueryItem(name: "without_pages", value: "true"))
        }
        let body = try await data("mobile/changes", query: query)
        return FeedPage(response: try APIClient.feedPage(body), access: APIClient.feedAccess(body))
    }

    /// One page of a Library's or List's whole fetch, for one the user just
    /// gained access to. withoutPages is as for `changes`.
    func scopedChanges(libraryID: Int? = nil, listID: Int? = nil, cursor: Int, limit: Int = 500,
                       withoutPages: Bool = false) async throws -> FeedPage {
        var query = [URLQueryItem(name: "cursor", value: String(cursor)), URLQueryItem(name: "limit", value: String(limit))]
        if withoutPages {
            query.append(URLQueryItem(name: "without_pages", value: "true"))
        }
        if let libraryID {
            query.append(URLQueryItem(name: "library_id", value: String(libraryID)))
        }
        if let listID {
            query.append(URLQueryItem(name: "list_id", value: String(listID)))
        }
        let body = try await data("mobile/changes", query: query)
        return FeedPage(response: try APIClient.feedPage(body), access: APIClient.feedAccess(body))
    }

    // The API types decode leniently (ADR 0020), so any JSON decodes as
    // one, with every field at its zero value. A response that changes what's
    // on the device must have the fields only Shisho sends: an empty page
    // from something else would end a download from the start and drop
    // every Book it hadn't reached.

    /// A feed page, which always has its cursor, entries, and paging flags.
    /// A server from
    /// before the app answers with the web app's page, which isn't JSON.
    static func feedPage(_ data: Data) throws -> Shishoapp.FeedResponse {
        struct Shape: Decodable {
            struct Anything: Decodable {
                init(from decoder: Decoder) throws {}
            }

            let cursor: Int64
            let entries: [Anything]
            let hasMore: Bool
            let startOver: Bool

            enum CodingKeys: String, CodingKey {
                case cursor, entries
                case hasMore = "has_more"
                case startOver = "start_over"
            }
        }
        guard (try? JSONDecoder().decode(Shape.self, from: data)) != nil,
              let page = try? makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: data)
        else { throw APIError.serverPredatesApp }
        return page
    }

    /// What a feed page says the user can access, or nil when it doesn't
    /// say. A page decodes leniently, so without this a server from before
    /// access was sent would read as access to nothing, and the app would
    /// drop every Library.
    static func feedAccess(_ data: Data) -> Shishoapp.FeedAccess? {
        struct Shape: Decodable {
            struct Access: Decodable {
                let libraryIds: [Int]
                let listIds: [Int]

                enum CodingKeys: String, CodingKey {
                    case libraryIds = "library_ids"
                    case listIds = "list_ids"
                }
            }

            let access: Access
        }
        guard (try? JSONDecoder().decode(Shape.self, from: data)) != nil else { return nil }
        return try? makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: data).access
    }

    /// A sign-in, which always names its credential, Device, and user.
    static func signInResponse(_ data: Data) throws -> Shishoapp.SignInResponse {
        guard let response = try? makeShishoDecoder().decode(Shishoapp.SignInResponse.self, from: data),
              !response.credential.isEmpty, !response.deviceId.isEmpty, response.user.id > 0
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// Sends a batch of the journal (ADR 0024), answered with one result per
    /// event. A response without them, from something other than Shisho,
    /// is an error, so the app keeps every event. A batch none of which
    /// reached the server fails with RequestNotSent.
    func journal(_ rows: [JournalRow], clock: Date = Date()) async throws -> Shishoapp.JournalResponse {
        let decoder = JSONDecoder()
        let events = try rows.map { row in
            Shishoapp.JournalEvent(
                id: row.eventID, type: Shishoapp.JournalEventType(rawValue: row.type), at: JournalTime.string(row.at),
                payload: try decoder.decode(JSONValue.self, from: row.wirePayload ?? row.payload)
            )
        }
        let payload = Shishoapp.JournalPayload(clock: JournalTime.string(clock), events: try events.map {
            try decoder.decode(JSONValue.self, from: JSONEncoder().encode($0))
        })
        let body = try JSONEncoder().encode(payload)
        return try APIClient.journalResponse(await data("mobile/journal", method: "POST", body: body, flagsUnsent: true),
                                             sent: rows.count)
    }

    static func journalResponse(_ data: Data, sent: Int) throws -> Shishoapp.JournalResponse {
        struct Shape: Decodable {
            struct Result: Decodable {
                let id: String
                let result: String
            }

            let results: [Result]
        }
        guard let shape = try? JSONDecoder().decode(Shape.self, from: data), shape.results.count == sent,
              let response = try? makeShishoDecoder().decode(Shishoapp.JournalResponse.self, from: data)
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// A CBZ's pages, the names of its archive entries in the server's
    /// order (ADR 0025), from a server listing `page_lists`. An answer
    /// without them, from something other than Shisho, is an error. It
    /// waits less than other requests, as opening a downloaded CBZ waits on
    /// it.
    func pageList(fileID: Int) async throws -> [String] {
        let body = try await data("mobile/files/\(fileID)/pages", timeout: 10)
        struct Shape: Decodable { let pages: [String] }
        guard (try? JSONDecoder().decode(Shape.self, from: body)) != nil,
              let response = try? makeShishoDecoder().decode(Shishoapp.PageList.self, from: body)
        else { throw APIError.serverPredatesApp }
        return response.pages
    }

    /// The user's Reading Stats for year, or all time. A response without
    /// its time zone, from something other than Shisho, is an error, so the
    /// copy on the device stays.
    func stats(year: Int?) async throws -> Shishoapp.StatsResponse {
        let query = year.map { [URLQueryItem(name: "year", value: String($0))] } ?? []
        let body = try await data("mobile/stats", query: query)
        struct Shape: Decodable {
            let time_zone: String
            let totals: [String: Double?]
        }
        guard (try? JSONDecoder().decode(Shape.self, from: body)) != nil,
              let response = try? makeShishoDecoder().decode(Shishoapp.StatsResponse.self, from: body)
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// The user's reading a day at a time for year, or the last 12 months,
    /// for Reading Stats' Calendar. A response without its days, from
    /// something other than Shisho, is an error, so the copy on the device
    /// stays.
    func statsHeatmap(year: Int?) async throws -> Shishoapp.StatsHeatmapResponse {
        let query = year.map { [URLQueryItem(name: "year", value: String($0))] } ?? []
        let body = try await data("mobile/stats/heatmap", query: query)
        struct Shape: Decodable {
            let today: String
            let from: String
            let to: String
            let days: [Shishoapp.StatsDay]
        }
        guard (try? JSONDecoder().decode(Shape.self, from: body)) != nil,
              let response = try? makeShishoDecoder().decode(Shishoapp.StatsHeatmapResponse.self, from: body)
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// One month, 1 to 12, of the user's Reading Stats calendar.
    func statsCalendar(year: Int, month: Int) async throws -> Shishoapp.StatsCalendarResponse {
        let body = try await data("mobile/stats/calendar", query: [
            URLQueryItem(name: "year", value: String(year)),
            URLQueryItem(name: "month", value: String(month)),
        ])
        struct Shape: Decodable {
            let year: Int
            let month: Int
            let books: [Shishoapp.StatsBookRef]
        }
        guard (try? JSONDecoder().decode(Shape.self, from: body)) != nil,
              let response = try? makeShishoDecoder().decode(Shishoapp.StatsCalendarResponse.self, from: body)
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// One day's Reading Sessions and finishes, day as YYYY-MM-DD.
    func statsDay(day: String) async throws -> Shishoapp.StatsDayResponse {
        let body = try await data("mobile/stats/day", query: [URLQueryItem(name: "day", value: day)])
        struct Shape: Decodable {
            let day: String
            let time_zone: String
            let sessions: [Shishoapp.StatsDaySession]
        }
        guard (try? JSONDecoder().decode(Shape.self, from: body)) != nil,
              let response = try? makeShishoDecoder().decode(Shishoapp.StatsDayResponse.self, from: body)
        else { throw APIError.serverPredatesApp }
        return response
    }

    /// A File's own cover at size pixels, keyed by its cover version.
    func fileCover(fileID: Int, version: String, size: Int, renderKey: String) async throws -> Data {
        try await data("mobile/files/\(fileID)/cover", query: [
            URLQueryItem(name: "v", value: version),
            URLQueryItem(name: "size", value: String(size)),
            URLQueryItem(name: "r", value: renderKey),
        ], readsCapabilities: false)
    }

    /// A CBZ's or PDF's page, 0-based, as a thumbnail at size pixels, for
    /// the page grid of a File that isn't downloaded.
    func pageThumbnail(fileID: Int, page: Int, size: Int) async throws -> Data {
        try await data("mobile/files/\(fileID)/pages/\(page)", query: [
            URLQueryItem(name: "size", value: String(size)),
        ], readsCapabilities: false)
    }

    /// Where an audiobook File streams from at address, with Range support.
    /// A stream stays on the address in use when it starts while that keeps
    /// working, with the cookies for it (`streamCookies`).
    func streamURL(fileID: Int, at address: URL) -> URL {
        address.appendingPathComponent("mobile/files/\(fileID)/stream")
    }

    /// Where one of an audiobook File's Tracks streams from at address, with
    /// Range support, from a server speaking app protocol 2 (ADR 0037).
    func trackStreamURL(fileID: Int, trackID: Int, at address: URL) -> URL {
        address.appendingPathComponent("mobile/files/\(fileID)/tracks/\(trackID)/stream")
    }

    /// One field that says who's asking, sent with every request: as a
    /// header, and as a cookie for the system player's streams, which take
    /// cookies but no headers.
    struct IdentityField: Equatable {
        let header: String
        let headerValue: String
        let cookie: String
        let cookieValue: String
    }

    /// Everything every request carries to say who's asking. Requests send
    /// it as headers and streams as cookies (`streamCookies`), both from
    /// here, so a field added later reaches the stream too. The server reads
    /// the cookies it needs on the stream route only (`streamCookies` in
    /// pkg/shishoapp/files.go); the others are ignored there.
    var identity: [IdentityField] {
        var fields = [
            IdentityField(header: "X-Shisho-App-Protocol", headerValue: String(speaks),
                          cookie: "shisho_app_protocol", cookieValue: String(speaks)),
            // For the server's access log.
            IdentityField(header: "X-Shisho-App-Version", headerValue: Installation.appVersion,
                          cookie: "shisho_app_version", cookieValue: Installation.appVersion),
            // For the Device list, which names the app's platform.
            IdentityField(header: "X-Shisho-App-Platform", headerValue: Installation.platform,
                          cookie: "shisho_app_platform", cookieValue: Installation.platform),
        ]
        if let credential {
            fields.append(IdentityField(header: "Authorization", headerValue: "Bearer \(credential)",
                                        cookie: "shisho_app_credential", cookieValue: credential))
        }
        let instance = instance.withLock { $0 }
        if !instance.isEmpty {
            fields.append(IdentityField(header: "X-Shisho-Instance", headerValue: instance,
                                        cookie: "shisho_app_instance", cookieValue: instance))
        }
        return fields
    }

    /// The identity as cookies, for the system player, which makes its own
    /// requests and takes cookies but no headers. They go only with requests
    /// for Files, so a redirect elsewhere on the host doesn't carry the
    /// credential.
    func streamCookies(at address: URL) -> [HTTPCookie] {
        // As the stream's URL spells it, so a path with spaces still matches.
        let files = address.appendingPathComponent("mobile/files")
        let path = (URLComponents(url: files, resolvingAgainstBaseURL: false)?.percentEncodedPath ?? files.path) + "/"
        return identity.compactMap { field in
            var properties: [HTTPCookiePropertyKey: Any] = [
                .name: field.cookie, .value: field.cookieValue, .path: path, .originURL: address,
            ]
            if address.scheme == "https" {
                properties[.secure] = "TRUE"
            }
            return HTTPCookie(properties: properties)
        }
    }

    /// A Book's cover at size pixels, keyed by its cover version so the
    /// server sends it as immutable.
    func cover(bookID: Int, version: String, size: Int, renderKey: String) async throws -> Data {
        try await data("mobile/books/\(bookID)/cover", query: [
            URLQueryItem(name: "v", value: version),
            URLQueryItem(name: "size", value: String(size)),
            URLQueryItem(name: "r", value: renderKey),
        ], readsCapabilities: false)
    }

    // MARK: - Plumbing

    /// A File's Original File (ADR 0022), downloaded to a temporary file
    /// the caller moves where it keeps it.
    /// progress hears how far it has got, from 0 to 1, when the server
    /// says how big the File is.
    func download(fileID: Int, progress: (@Sendable (Double) -> Void)? = nil) async throws -> URL {
        try await fetchFile("mobile/files/\(fileID)/download", progress: progress.map(TransferProgress.init(report:))).0
    }

    /// A File's Generated File, which carries Shisho's current metadata, for
    /// sharing out of the app (ADR 0022), downloaded to a temporary file.
    /// The server builds it before it answers, which can take minutes for a
    /// large audiobook, so the wait for the first byte is long.
    /// It's named as the server names it, in a folder of its own the
    /// caller deletes when done.
    func shareFile(fileID: Int) async throws -> URL {
        let (file, response) = try await fetchFile("mobile/files/\(fileID)/share", timeout: 15 * 60)
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("Share-\(UUID().uuidString)", isDirectory: true)
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let name = response.suggestedFilename.flatMap { $0.isEmpty ? nil : $0 } ?? "File \(fileID)"
            let named = folder.appendingPathComponent(name.replacingOccurrences(of: "/", with: "-"))
            try FileManager.default.moveItem(at: file, to: named)
            return named
        } catch {
            try? FileManager.default.removeItem(at: file)
            try? FileManager.default.removeItem(at: folder)
            throw error
        }
    }

    private func fetchFile(_ path: String, timeout: TimeInterval? = nil,
                           progress: TransferProgress? = nil) async throws -> (URL, URLResponse) {
        defer { progress?.stop() }
        guard reachability.allowsRequests else { throw noAddress }
        guard let address = await addressForRequest() else { throw noAddress }
        var request = request(path, at: address, accept: "*/*")
        if let timeout { request.timeoutInterval = timeout }
        let file: URL
        let response: URLResponse
        do {
            (file, response) = try await session.download(for: request, delegate: progress)
        } catch {
            requestFailed(error, at: address)
            throw APIClient.transportError(error)
        }
        requestAnswered(at: address)
        do {
            try APIClient.checkDownloaded(file, response: response)
        } catch {
            try? FileManager.default.removeItem(at: file)
            throw error
        }
        return (file, response)
    }

    /// Checks that a finished transfer is the file asked for: a success, not
    /// a login page from something in front of the server, and not cut off
    /// partway. A failure's body, which the server sends as JSON, says why.
    static func checkDownloaded(_ file: URL, response: URLResponse?) throws {
        guard let http = response as? HTTPURLResponse else {
            throw APIError.unreachable("No response")
        }
        guard (200..<300).contains(http.statusCode) else {
            let body = (try? Data(contentsOf: file)) ?? Data()
            throw APIClient.error(status: http.statusCode, response: http, body: body)
        }
        let size = (try? FileManager.default.attributesOfItem(atPath: file.path)[.size] as? Int64) ?? -1
        if http.mimeType == "text/html" {
            throw APIError.blockedByProxy
        }
        // A resumed transfer's response is the 206 for the rest, whose
        // length is less than the whole file.
        if http.statusCode == 200, http.expectedContentLength >= 0, size != http.expectedContentLength {
            throw APIError.unreachable("The download stopped partway")
        }
    }

    // MARK: - Downloads

    /// A session that transfers Downloads in the background, outside the app
    /// and across its relaunches (ADR 0022). It's configured as this
    /// client's is, and its requests come from `downloadRequest`, so they
    /// carry the same headers. iOS hands its events to delegate, and on a
    /// relaunch to the session made again with the same identifier. One
    /// that's wifiOnly is kept off cellular and any network iOS calls
    /// expensive or constrained, even while the app is suspended, and so is
    /// a transfer carried on in it from one that started in another.
    func backgroundSession(identifier: String, wifiOnly: Bool, delegate: URLSessionDelegate) -> URLSession {
        let configuration = URLSessionConfiguration.background(withIdentifier: identifier)
        configuration.allowsCellularAccess = !wifiOnly
        configuration.allowsExpensiveNetworkAccess = !wifiOnly
        configuration.allowsConstrainedNetworkAccess = !wifiOnly
        configuration.urlCache = nil
        configuration.requestCachePolicy = .reloadIgnoringLocalCacheData
        configuration.httpCookieStorage = nil
        configuration.sessionSendsLaunchEvents = true
        // Not left for when iOS finds it convenient: the user asked for it.
        configuration.isDiscretionary = false
        configuration.httpMaximumConnectionsPerHost = DownloadRules.maxTransfers
        return URLSession(configuration: configuration, delegate: delegate, delegateQueue: nil)
    }

    /// The request for a File's Original File in a background session at
    /// address, whose own configuration says which networks it may use.
    func downloadRequest(fileID: Int, at address: URL) -> URLRequest {
        request("mobile/files/\(fileID)/download", at: address, accept: "*/*")
    }

    /// The request for one of an audiobook File's Tracks, for a background
    /// transfer at address, from a server speaking app protocol 2 (ADR 0037).
    func trackDownloadRequest(fileID: Int, trackID: Int, at address: URL) -> URLRequest {
        request("mobile/files/\(fileID)/tracks/\(trackID)/download", at: address, accept: "*/*")
    }

    private func request(_ path: String, at address: URL, method: String = "GET", query: [URLQueryItem] = [], body: Data? = nil,
                         accept: String = "application/json") -> URLRequest {
        var components = URLComponents(url: address.appendingPathComponent(path), resolvingAgainstBaseURL: false)!
        if !query.isEmpty {
            components.queryItems = query
        }
        var request = URLRequest(url: components.url!)
        request.httpMethod = method
        request.setValue(accept, forHTTPHeaderField: "Accept")
        for field in identity {
            request.setValue(field.headerValue, forHTTPHeaderField: field.header)
        }
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        return request
    }

    /// With flagsUnsent, a failure before any of the request reached the
    /// server comes as RequestNotSent.
    private func data(_ path: String, method: String = "GET", query: [URLQueryItem] = [], body: Data? = nil,
                      readsCapabilities: Bool = true, timeout: TimeInterval? = nil, check: Bool = false,
                      flagsUnsent: Bool = false) async throws -> Data {
        // Known not to answer: fail at once rather than wait out a timeout.
        // A check is how it's found again.
        guard check || reachability.allowsRequests, let address = await addressForRequest() else {
            let error = noAddress
            throw flagsUnsent ? RequestNotSent(error: error) : error
        }
        var request = self.request(path, at: address, method: method, query: query, body: body)
        if let timeout { request.timeoutInterval = timeout }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch {
            requestFailed(error, at: address)
            let failure = APIClient.transportError(error)
            throw flagsUnsent && APIClient.neverSent(error) ? RequestNotSent(error: failure) : failure
        }
        requestAnswered(at: address)
        guard let http = response as? HTTPURLResponse else {
            throw APIError.unreachable("No response")
        }
        if readsCapabilities, let listed = http.value(forHTTPHeaderField: "X-Shisho-Capabilities") {
            // What the list means depends on the protocol this request named,
            // which may have changed since.
            let named = request.value(forHTTPHeaderField: "X-Shisho-App-Protocol").flatMap(Int.init) ?? AppProtocol.first
            onCapabilities?(AppProtocol.capabilities(listed.split(separator: ",").map(String.init), protocol: named))
        }
        if let served = http.value(forHTTPHeaderField: "X-Shisho-Instance"), !served.isEmpty {
            // The server refuses a request naming another instance, but
            // something in front of it may drop the header, so an answer
            // from another instance is refused here too, before anything
            // reads it.
            let ok = (200..<300).contains(http.statusCode)
            let (other, adopted) = instance.withLock { known -> (Bool, Bool) in
                if !known.isEmpty {
                    return (known != served, false)
                }
                // Only an answer that took the credential is from the
                // account's server: one set up again refuses it.
                guard ok else { return (false, false) }
                known = served
                return (false, true)
            }
            if other {
                throw anotherServer(at: address)
            }
            if adopted {
                onInstance?(served)
            }
        }
        if (200..<300).contains(http.statusCode) {
            return data
        }
        let error = APIClient.error(status: http.statusCode, response: http, body: data)
        if error == .serverReplaced {
            throw anotherServer(at: address)
        }
        throw error
    }

    private struct ErrorBody: Decodable {
        struct Inner: Decodable {
            let code: String?
            let message: String?
        }

        let error: Inner?
    }

    /// Why a request never got a response. URLSession says the local
    /// network was refused only in the path it attaches to the error.
    static func transportError(_ error: Error) -> APIError {
        if let path = (error as NSError).userInfo["_NSURLErrorNWPathKey"] as? NWPath,
           path.unsatisfiedReason == .localNetworkDenied {
            return .localNetworkDenied
        }
        if let error = error as? URLError {
            switch error.code {
            case .serverCertificateUntrusted, .serverCertificateHasUnknownRoot, .serverCertificateHasBadDate,
                 .serverCertificateNotYetValid:
                return .untrustedCertificate
            default:
                break
            }
        }
        return .unreachable(error.localizedDescription)
    }

    /// Whether a request that failed with error never reached the server:
    /// no connection to the server was made. A timeout or a connection lost
    /// can come after the server read it, and so can the network going
    /// away (notConnectedToInternet, dataNotAllowed and the like), which
    /// URLSession also reports for a request already on its way. One made
    /// while the device was known to have no network never went
    /// (allowsRequests).
    static func neverSent(_ error: Error) -> Bool {
        guard let error = error as? URLError else { return false }
        switch error.code {
        case .cannotFindHost, .dnsLookupFailed,
             .cannotConnectToHost, .appTransportSecurityRequiresSecureConnection, .serverCertificateUntrusted,
             .serverCertificateHasBadDate, .serverCertificateNotYetValid, .serverCertificateHasUnknownRoot:
            return true
        default:
            return false
        }
    }

    static func error(status: Int, response: HTTPURLResponse, body: Data) -> APIError {
        let parsed = try? JSONDecoder().decode(ErrorBody.self, from: body)
        let code = parsed?.error?.code ?? ""
        let message = parsed?.error?.message ?? HTTPURLResponse.localizedString(forStatusCode: status)
        let serverVersion = response.value(forHTTPHeaderField: "X-Shisho-Server-Version").flatMap { $0.isEmpty ? nil : $0 }
        // Shisho answers every refusal with its error body, and every 401
        // with the code unauthorized. A 401 or 403 that isn't Shisho's came
        // from something in front of it, and must not sign the device out.
        if (status == 401 && code != "unauthorized") || (status == 403 && code.isEmpty) {
            return .blockedByProxy
        }
        // A redirect RedirectPolicy refused to follow, to another server. Its
        // address is the part before the app's paths, as the address field
        // takes it.
        if (300..<400).contains(status) {
            var server = response.value(forHTTPHeaderField: "Location") ?? ""
            if let paths = server.range(of: "/mobile/") {
                server = String(server[..<paths.lowerBound])
            }
            return .server(status: status, message: String(localized: "The server sends the app to another server (\(server)), which it doesn't follow with your sign-in. Sign in with that address instead."))
        }
        switch (status, code) {
        case (403, "demo_mode"):
            return .demoMode
        case (409, "server_replaced"):
            return .serverReplaced
        case (426, "server_update_required"):
            return .serverTooOld(serverVersion: serverVersion)
        case (426, _):
            return .appTooOld(serverVersion: serverVersion)
        case (403, "password_reset_required"):
            return .passwordResetRequired
        case (403, _):
            return .noAccess
        case (401, _):
            return .signedOut
        default:
            return .server(status: status, message: message)
        }
    }
}
