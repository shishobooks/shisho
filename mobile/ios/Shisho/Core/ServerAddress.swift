import Foundation

/// A Shisho server's address, as typed on the sign-in screen.
struct ServerAddress: Equatable {
    let url: URL

    enum Problem: Error, Equatable {
        case empty
        case invalid
        /// Plain HTTP to a host on the internet, which would send the
        /// password unencrypted.
        case insecureHTTP
    }

    /// Reads what someone typed: a scheme is optional, and a host on the
    /// local network without one gets http, anything else https. Plain
    /// HTTP is allowed only to the local network.
    init(_ text: String) throws {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { throw Problem.empty }
        var candidate = trimmed
        if !candidate.contains("://") {
            let host = candidate.split(separator: "/").first.map(String.init) ?? candidate
            candidate = (ServerAddress.isLocal(host: ServerAddress.bareHost(host)) ? "http://" : "https://") + candidate
        }
        guard var components = URLComponents(string: candidate),
              let scheme = components.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              let host = components.host, !host.isEmpty
        else { throw Problem.invalid }
        if scheme == "http" && !ServerAddress.isLocal(host: host) {
            throw Problem.insecureHTTP
        }
        components.scheme = scheme
        components.query = nil
        components.fragment = nil
        while components.path.hasSuffix("/") {
            components.path.removeLast()
        }
        guard let url = components.url else { throw Problem.invalid }
        self.url = url
    }

    /// The host in host and port as typed: a bracketed IPv6 address whole,
    /// an unbracketed one as it is, and anything else before its port.
    private static func bareHost(_ hostAndPort: String) -> String {
        if hostAndPort.hasPrefix("[") {
            return String(hostAndPort.dropFirst().prefix { $0 != "]" })
        }
        if hostAndPort.filter({ $0 == ":" }).count > 1 { return hostAndPort }
        return hostAndPort.split(separator: ":").first.map(String.init) ?? hostAndPort
    }

    /// Whether host is on the local network: localhost, a .local or
    /// single-label name, or a private, loopback, or link-local address.
    static func isLocal(host: String) -> Bool {
        let host = host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        if host == "localhost" || host.hasSuffix(".local") || host.hasSuffix(".localhost") {
            return true
        }
        let octets = host.split(separator: ".").compactMap { Int($0) }
        if octets.count == 4 && host.split(separator: ".").count == 4 {
            switch (octets[0], octets[1]) {
            case (10, _), (127, _), (192, 168), (169, 254): return true
            case (172, 16...31): return true
            case (100, 64...127): return true // carrier-grade NAT, as Tailscale uses
            default: return false
            }
        }
        if host.contains(":") {
            return host == "::1" || host.hasPrefix("fe80:") || host.hasPrefix("fc") || host.hasPrefix("fd")
        }
        // A name with no dots, such as "nas", only resolves on the LAN.
        return !host.contains(".")
    }
}

/// The rules for an account's Server Addresses: the addresses it reaches its
/// server at, in order of preference, of which it uses the most preferred
/// one that answers as the same server.
enum ServerAddresses {
    /// How an address answered a check of `/mobile/server`.
    enum Answer: Equatable, Sendable {
        /// As the account's server.
        case same
        /// As another Shisho server.
        case other
        /// Not at all, or not as Shisho.
        case none
    }

    /// Which address to use after a check.
    enum Choice: Equatable, Sendable {
        case use(URL)
        /// None answered as the account's server. replaced says another
        /// server answered where the account's must have been set up again.
        case none(replaced: Bool)
    }

    /// What adding an address does, by how it answered.
    enum Adding: Equatable {
        case saved
        /// Kept, to use whenever it answers.
        case savedUnreachable
        /// It's another server's.
        case refused
    }

    /// How an address that answered with instance answered for an account
    /// made on account: any instance counts for an account from before
    /// servers had one.
    static func answer(instance: String?, account: String) -> Answer {
        guard let instance, !instance.isEmpty else { return .none }
        return account.isEmpty || instance == account ? .same : .other
    }

    /// The most preferred address that answered as the account's server.
    /// With none, another server at an address on the internet means the
    /// account's was set up again from scratch. At a local address it's only
    /// skipped, since that can be someone else's server on someone else's
    /// network, unless every address is local, as an account with one home
    /// address has always been told.
    static func choose(_ addresses: [URL], answers: [URL: Answer]) -> Choice {
        if let first = addresses.first(where: { answers[$0] == .same }) {
            return .use(first)
        }
        let replaced = addresses.contains { answers[$0] == .other && replacedAt($0, addresses: addresses) }
        return .none(replaced: replaced)
    }

    /// Whether a sync that couldn't reach the address in use as it started
    /// goes again at once: another address took over while it failed, which
    /// the check after an unreachable failure can finish before the failure
    /// is recorded.
    static func syncAgain(failedAt: URL?, inUse: URL?) -> Bool {
        inUse != nil && inUse != failedAt
    }

    /// Whether a stream that failed while playing from the address
    /// failedPlayingAt plays on, from where it was: another address took
    /// over since. The addresses are compared whole, since one can sit
    /// under another's path.
    static func playAgain(failedPlayingAt: URL?, inUse: URL?) -> Bool {
        failedPlayingAt != nil && inUse != nil && inUse != failedPlayingAt
    }

    /// Whether a paused stream loaded from the address loadedFrom loads
    /// again before it plays: another address took over since, as after a
    /// switch while it was paused, and the old one may not answer for the
    /// rest. The addresses are compared whole, since one can sit under
    /// another's path.
    static func loadAgain(loadedFrom: URL?, inUse: URL?) -> Bool {
        loadedFrom != nil && inUse != nil && inUse != loadedFrom
    }

    /// Whether another server answering at address means the account's
    /// server was set up again, rather than that address being someone
    /// else's server on another network.
    static func replacedAt(_ address: URL, addresses: [URL]) -> Bool {
        !isLocal(address) || addresses.allSatisfy(isLocal)
    }

    /// Whether answers so far settle the choice: one answered as the server
    /// with every address before it heard from, or every address heard from.
    /// Once waitedForPreferred, the addresses before one that answered as
    /// the server have had their time, and it's used without them.
    static func settled(_ addresses: [URL], answers: [URL: Answer], waitedForPreferred: Bool = false) -> Bool {
        if waitedForPreferred, answers.values.contains(.same) {
            return true
        }
        for address in addresses {
            guard let answer = answers[address] else { return false }
            if answer == .same { return true }
        }
        return true
    }

    static func adding(_ answer: Answer) -> Adding {
        switch answer {
        case .same: .saved
        case .other: .refused
        case .none: .savedUnreachable
        }
    }

    /// addresses with the one at index moved by offset places, as far as the
    /// list goes.
    static func moved(_ addresses: [URL], from index: Int, by offset: Int) -> [URL] {
        let target = min(max(index + offset, 0), addresses.count - 1)
        guard addresses.indices.contains(index), target != index else { return addresses }
        var moved = addresses
        moved.insert(moved.remove(at: index), at: target)
        return moved
    }

    /// The account as named by its server: its first address on the
    /// internet, or its first, with the port unless it's the scheme's
    /// default.
    static func name(_ addresses: [URL]) -> String {
        guard let address = addresses.first(where: { !isLocal($0) }) ?? addresses.first else { return "" }
        return display(address)
    }

    /// A name for text that wraps: it can break after a dot and before its
    /// port, rather than partway through a word when it doesn't fit a line.
    static func wrapping(_ name: String) -> String {
        name.replacingOccurrences(of: ".", with: ".\u{200B}").replacingOccurrences(of: ":", with: "\u{200B}:")
    }

    /// An address for a row it may not fit on one line of: it can break
    /// between any two characters, since a long host has no other place to,
    /// so its lines fill rather than leaving the scheme on a line of its own.
    /// Give its text the address itself as its accessibility label, or
    /// VoiceOver reads it letter by letter and flows can't find it by its
    /// text.
    static func breakingAnywhere(_ address: String) -> String {
        address.map(String.init).joined(separator: "\u{200B}")
    }

    /// An address's host, and its port unless it's the scheme's default.
    static func display(_ address: URL) -> String {
        guard let host = address.host(percentEncoded: false), !host.isEmpty else { return address.absoluteString }
        let bare = host.trimmingCharacters(in: CharacterSet(charactersIn: "[]"))
        let defaultPort = address.scheme == "http" ? 80 : 443
        guard let port = address.port, port != defaultPort else { return bare }
        return (bare.contains(":") ? "[\(bare)]" : bare) + ":\(port)"
    }

    static func isLocal(_ address: URL) -> Bool {
        ServerAddress.isLocal(host: address.host(percentEncoded: false) ?? "")
    }
}

/// The address the Account sheet shows in use. A network change stops using a
/// plain HTTP home address until a check finds it answering again, which on
/// the same network it does at once, and a phone reports several changes as
/// it joins Wi-Fi. While the check after a change runs, the sheet keeps
/// showing the address it last used rather than flashing None answering, and
/// shows what the check found once it's done.
struct ShownAddress {
    private(set) var address: URL?
    private var changes = 0
    /// The change whose check is running, or nil with none.
    private var settling: Int?

    /// The address in use changed to inUse.
    mutating func inUse(_ inUse: URL?) {
        if inUse != nil || settling == nil {
            address = inUse
        }
    }

    /// The device's network changed. Returns the change, to pass to
    /// checked(_:inUse:) once its check is done.
    mutating func networkChanged(available: Bool) -> Int {
        changes += 1
        settling = available ? changes : nil
        if !available {
            address = nil
        }
        return changes
    }

    /// The check after change found inUse.
    mutating func checked(_ change: Int, inUse: URL?) {
        guard settling == change else { return }
        settling = nil
        address = inUse
    }
}
