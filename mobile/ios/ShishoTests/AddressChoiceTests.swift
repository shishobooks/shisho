import Foundation
import os
import XCTest
@testable import Shisho

/// Servers by host and port: each answers as a Shisho instance, or can't be
/// reached. Every request is kept, with the credential and instance it
/// carried.
private final class StubAddresses: URLProtocol {
    enum Behavior {
        case shisho(instance: String)
        /// Answers as shisho does, after a while.
        case slow(instance: String, seconds: Double)
        /// Answers every request with status and body.
        case refusing(status: Int, body: String)
        case down
    }

    struct Seen: Equatable {
        let address: String
        let path: String
        let credential: String?
        let instance: String?
    }

    private struct State {
        var behaviors: [String: Behavior] = [:]
        var seen: [Seen] = []
    }

    private static let state = OSAllocatedUnfairLock(initialState: State())

    static func reset(_ behaviors: [String: Behavior]) {
        state.withLock { $0 = State(behaviors: behaviors) }
    }

    static func set(_ address: String, _ behavior: Behavior) {
        state.withLock { $0.behaviors[address] = behavior }
    }

    static var seen: [Seen] { state.withLock { $0.seen } }

    static func key(_ url: URL) -> String {
        "\(url.scheme ?? "")://\(url.host() ?? "")" + (url.port.map { ":\($0)" } ?? "")
    }

    override class func canInit(with request: URLRequest) -> Bool { true }
    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let url = request.url!
        let address = Self.key(url)
        let seen = Seen(address: address, path: url.path,
                        credential: request.value(forHTTPHeaderField: "Authorization"),
                        instance: request.value(forHTTPHeaderField: "X-Shisho-Instance"))
        let behavior = Self.state.withLock { state -> Behavior? in
            state.seen.append(seen)
            return state.behaviors[address]
        }
        switch behavior {
        case .shisho(let instance):
            answer(url, instance: instance)
        case .slow(let instance, let seconds):
            // Answers later from this loader's own run loop, rather than
            // sleeping on it, which would hold up every other address's
            // answer behind this one.
            let loader = Loader(stub: self)
            let timer = Timer(timeInterval: seconds, repeats: false) { _ in
                loader.stub.answer(url, instance: instance)
            }
            RunLoop.current.add(timer, forMode: .common)
            pending = timer
        case .refusing(let status, let body):
            let response = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1",
                                           headerFields: ["Content-Type": "application/json"])!
            client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
            client?.urlProtocol(self, didLoad: Data(body.utf8))
            client?.urlProtocolDidFinishLoading(self)
        case .down, nil:
            client?.urlProtocol(self, didFailWithError: URLError(.cannotConnectToHost))
        }
    }

    private func answer(_ url: URL, instance: String) {
        let response = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: [
            "Content-Type": "application/json",
            "X-Shisho-Instance": instance,
        ])!
        let body = url.path.hasSuffix("/mobile/server")
            ? #"{"protocol_min":1,"protocol_max":1,"capabilities":[],"demo_mode":false,"thumbnail_render_key":"r","instance_id":"\#(instance)"}"#
            : #"{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}"#
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(body.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {
        pending?.invalidate()
    }

    /// An answer still to come, as for a slow address.
    private var pending: Timer?

    /// The stub, to answer from its loader's run loop.
    // concurrency-exception: the timer runs on the run loop of the thread
    // the stub loads on, the only thread that touches the stub.
    private struct Loader: @unchecked Sendable {
        let stub: StubAddresses
    }
}

/// An account's requests go to the most preferred of its Server Addresses
/// that answers as its server, and its credential goes nowhere else (#1127).
final class AddressChoiceTests: XCTestCase {
    private let home = URL(string: "http://192.168.1.20:8080")!
    private let other = URL(string: "http://10.0.0.5")!
    private let away = URL(string: "https://books.example.com")!

    private func client(_ addresses: [URL], onServerReplaced: (@Sendable () -> Void)? = nil) -> APIClient {
        APIClient(addresses: addresses, credential: "secret", instanceID: "one",
                  onServerReplaced: onServerReplaced, protocolClasses: [StubAddresses.self])
    }

    /// The acceptance check: nothing carrying the credential goes to an
    /// address that hasn't answered as the account's server, and the checks
    /// themselves carry neither the credential nor the instance.
    func testTheCredentialOnlyGoesToAnAddressThatAnsweredAsTheServer() async throws {
        StubAddresses.reset([
            StubAddresses.key(home): .down,
            StubAddresses.key(other): .shisho(instance: "two"),
            StubAddresses.key(away): .shisho(instance: "one"),
        ])
        let client = client([home, other, away])
        _ = try await client.changes(cursor: 0, expiredThrough: 0)

        XCTAssertEqual(client.addressInUse, away)
        let seen = StubAddresses.seen
        let carried = seen.filter { $0.credential != nil }
        XCTAssertFalse(carried.isEmpty)
        XCTAssertEqual(Set(carried.map(\.address)), [StubAddresses.key(away)])
        for check in seen where check.path.hasSuffix("/mobile/server") {
            XCTAssertNil(check.credential, check.address)
            XCTAssertNil(check.instance, check.address)
        }
        XCTAssertEqual(Set(seen.filter { $0.path.hasSuffix("/mobile/server") }.map(\.address)),
                       [StubAddresses.key(home), StubAddresses.key(other), StubAddresses.key(away)])
    }

    func testNothingIsSentWhenNoAddressAnswers() async {
        StubAddresses.reset([StubAddresses.key(home): .down, StubAddresses.key(away): .down])
        let client = client([home, away])
        do {
            _ = try await client.changes(cursor: 0, expiredThrough: 0)
            XCTFail("no address answered")
        } catch {
            XCTAssertTrue(Messages.isUnreachable(error as? APIError ?? .server(status: 0, message: "")), "\(error)")
        }
        XCTAssertNil(client.addressInUse)
        XCTAssertEqual(client.reachability.connection, .unreachable)
        XCTAssertTrue(StubAddresses.seen.allSatisfy { $0.credential == nil })
    }

    /// Checking again moves to a less preferred address while the first
    /// doesn't answer, and back once it does.
    func testTheAddressInUseFollowsWhichAnswers() async {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let changes = OSAllocatedUnfairLock<[URL?]>(initialState: [])
        let client = client([home, away])
        client.observeAddress { address in changes.withLock { $0.append(address) } }

        let found = await client.checkServer()
        XCTAssertTrue(found)
        XCTAssertEqual(client.addressInUse, home)

        StubAddresses.set(StubAddresses.key(home), .down)
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)

        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "one"))
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, home)
        XCTAssertEqual(changes.withLock { $0 }, [home, away, home])
    }

    /// A server that answers slowly is still used while no other address
    /// answers, rather than taken for none, as on a slow connection or a
    /// busy phone.
    func testASlowServerIsUsedWhileNoOtherAddressAnswers() async {
        StubAddresses.reset([StubAddresses.key(home): .down, StubAddresses.key(away): .slow(instance: "one", seconds: 3)])
        let client = client([home, away])
        let found = await client.checkServer()
        XCTAssertTrue(found)
        XCTAssertEqual(client.addressInUse, away)
    }

    /// A more preferred address that answers within its wait is used, though
    /// a less preferred one answered first.
    func testAPreferredAddressThatAnswersWithinItsWaitIsUsed() async {
        StubAddresses.reset([StubAddresses.key(home): .slow(instance: "one", seconds: 1), StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([home, away])
        let found = await client.checkServer()
        XCTAssertTrue(found)
        XCTAssertEqual(client.addressInUse, home)
    }

    /// A more preferred address that never answers, as a home address away
    /// from home, holds the check up only briefly once another answers.
    func testAPreferredAddressThatDoesntAnswerHoldsTheCheckUpBriefly() async {
        StubAddresses.reset([StubAddresses.key(home): .slow(instance: "one", seconds: 10), StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([home, away])
        let started = Date()
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        // Well short of the 5 seconds each address gets.
        XCTAssertLessThan(Date().timeIntervalSince(started), 4)
    }

    func testAnotherServerAtAnInternetAddressWasSetUpAgain() async {
        StubAddresses.reset([StubAddresses.key(home): .down, StubAddresses.key(away): .shisho(instance: "two")])
        let replaced = OSAllocatedUnfairLock(initialState: 0)
        let client = client([home, away]) { replaced.withLock { $0 += 1 } }
        let found = await client.checkServer()
        XCTAssertFalse(found)
        XCTAssertEqual(replaced.withLock { $0 }, 1)
    }

    func testAnotherServerAtALocalAddressIsOnlySkipped() async {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "two"), StubAddresses.key(away): .shisho(instance: "one")])
        let replaced = OSAllocatedUnfairLock(initialState: 0)
        let client = client([home, away]) { replaced.withLock { $0 += 1 } }
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        XCTAssertEqual(replaced.withLock { $0 }, 0)
    }

    /// An address removed while in use isn't used again; the next check
    /// picks from what's left.
    func testChangingTheAddressesDropsOneNoLongerListed() async {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([home, away])
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, home)
        client.setAddresses([away])
        XCTAssertNil(client.addressInUse)
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
    }

    func testCheckingOneAddressSaysHowItAnswered() async {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .down])
        let client = client([home])
        let answered = await client.probe(home)
        XCTAssertEqual(answered.instance, "one")
        let unanswered = await client.probe(away)
        XCTAssertNil(unanswered.instance)
    }

    /// After a network change, a plain HTTP home address may be someone
    /// else's server, so the credential waits until it answers again.
    func testANetworkChangeChecksAHomeAddressAgainBeforeTheCredentialGoes() async throws {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([home, away])
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, home)

        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "two"))
        client.networkChanged()
        XCTAssertNil(client.addressInUse)
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "two"), StubAddresses.key(away): .shisho(instance: "one")])
        _ = try await client.changes(cursor: 0, expiredThrough: 0)
        XCTAssertEqual(client.addressInUse, away)
        XCTAssertFalse(StubAddresses.seen.contains { $0.address == StubAddresses.key(home) && $0.credential != nil })

        // An HTTPS address in use stays: its certificate says whose it is.
        client.networkChanged()
        XCTAssertEqual(client.addressInUse, away)
    }

    /// Another server answering a request at a home address of an account
    /// with an internet address only stops that address being used.
    func testAnotherServerAnsweringARequestAtAHomeAddressIsSkipped() async throws {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let replaced = OSAllocatedUnfairLock(initialState: 0)
        let client = client([home, away]) { replaced.withLock { $0 += 1 } }
        _ = await client.checkServer()
        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "two"))
        do {
            _ = try await client.changes(cursor: 0, expiredThrough: 0)
            XCTFail("another server answered")
        } catch {
            XCTAssertNotEqual(error as? APIError, .serverReplaced)
        }
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        XCTAssertEqual(replaced.withLock { $0 }, 0)
    }

    /// A check or a request that hears another server at an address says
    /// so, for transfers made outside the client, still going there, to stop.
    func testAnotherServerHeardAtAnAddressIsSaid() async throws {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([home, away])
        let heard = OSAllocatedUnfairLock(initialState: [URL]())
        client.observeOtherServer { address in heard.withLock { $0.append(address) } }
        _ = await client.checkServer()
        XCTAssertEqual(heard.withLock { $0 }, [])

        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "two"))
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        XCTAssertEqual(heard.withLock { $0 }, [home])

        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "one"))
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, home)
        StubAddresses.set(StubAddresses.key(home), .shisho(instance: "two"))
        _ = try? await client.changes(cursor: 0, expiredThrough: 0)
        XCTAssertEqual(heard.withLock { $0 }.first, home)
        XCTAssertGreaterThan(heard.withLock { $0 }.count, 1, "the request's answer is said too")
    }

    /// A check asks before the credential goes, so whatever is at an address
    /// answers it, and a refusal from there can't end the account's sign-in:
    /// it says only that something is in the way, as a proxy's does.
    func testARefusalOfACheckNeverEndsTheSignIn() async {
        StubAddresses.reset([
            StubAddresses.key(home): .refusing(status: 401, body: #"{"error":{"code":"unauthorized","message":"no"}}"#),
            StubAddresses.key(away): .down,
        ])
        let client = client([home, away])
        do {
            _ = try await client.changes(cursor: 0, expiredThrough: 0)
            XCTFail("no address answered as the server")
        } catch {
            XCTAssertEqual(error as? APIError, .blockedByProxy)
        }
        // Something answered, as it would a request, so the server isn't
        // said to be out of reach.
        XCTAssertEqual(client.reachability.connection, .online)
    }

    /// A check made on the network before a change can't pick the address:
    /// what answered there may be someone else's server on this one.
    func testACheckFromTheNetworkBeforeDecidesNothing() async {
        StubAddresses.reset([
            StubAddresses.key(home): .slow(instance: "one", seconds: 0.5),
            StubAddresses.key(other): .shisho(instance: "one"),
            StubAddresses.key(away): .down,
        ])
        let client = client([home, other, away])
        let check = Task { await client.checkServer() }
        try? await Task.sleep(for: .milliseconds(100))
        StubAddresses.set(StubAddresses.key(home), .down)
        StubAddresses.set(StubAddresses.key(other), .shisho(instance: "two"))
        client.networkChanged()
        let found = await check.value
        XCTAssertFalse(found)
        XCTAssertNil(client.addressInUse)
    }

    /// With no network, no address answers, HTTPS or not.
    func testNoAddressIsInUseWithoutANetwork() async {
        StubAddresses.reset([StubAddresses.key(away): .shisho(instance: "one")])
        let client = client([away])
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        client.networkChanged(available: false)
        XCTAssertNil(client.addressInUse)
    }

    /// Another server answering at an address the account stopped using
    /// while the request waited, as one removed, says nothing of the
    /// account's server.
    func testAnotherServerAtAnAddressNoLongerInUseIsNotASetUpAgain() async {
        StubAddresses.reset([StubAddresses.key(home): .shisho(instance: "one"), StubAddresses.key(away): .shisho(instance: "one")])
        let replaced = OSAllocatedUnfairLock(initialState: 0)
        let client = client([away, home]) { replaced.withLock { $0 += 1 } }
        _ = await client.checkServer()
        XCTAssertEqual(client.addressInUse, away)
        StubAddresses.set(StubAddresses.key(away), .slow(instance: "two", seconds: 0.5))
        let request = Task { try await client.changes(cursor: 0, expiredThrough: 0) }
        try? await Task.sleep(for: .milliseconds(100))
        client.setAddresses([home])
        do {
            _ = try await request.value
            XCTFail("another server answered")
        } catch {
            XCTAssertNotEqual(error as? APIError, .serverReplaced)
        }
        XCTAssertEqual(replaced.withLock { $0 }, 0)
    }
}
