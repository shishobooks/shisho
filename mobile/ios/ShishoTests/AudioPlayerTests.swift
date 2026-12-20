import ShishoAPI
import XCTest
@testable import Shisho

/// Answers the check of which server an address is, so the player streams,
/// and nothing else.
private final class StubServerCheck: URLProtocol {
    override class func canInit(with request: URLRequest) -> Bool {
        request.url?.path.hasSuffix("/mobile/server") == true
    }

    override class func canonicalRequest(for request: URLRequest) -> URLRequest { request }

    override func startLoading() {
        let response = HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: "HTTP/1.1",
                                       headerFields: ["Content-Type": "application/json"])!
        client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
        client?.urlProtocol(self, didLoad: Data(#"{"instance_id":"one"}"#.utf8))
        client?.urlProtocolDidFinishLoading(self)
    }

    override func stopLoading() {}
}

/// The player against a server that isn't there, so every stream fails. It's
/// a missing folder rather than a closed port, which fails at once without
/// depending on the network, where a firewall can leave a connection hanging.
/// Only the check of which server it is answers, so the player tries.
@MainActor
final class AudioPlayerTests: XCTestCase {
    private var session: AccountSession!
    private var player: AudioPlayer!
    private var syncs = 0
    private var filesGone = 0

    override func setUp() async throws {
        let missing = FileManager.default.temporaryDirectory.appendingPathComponent("no-server-\(UUID().uuidString)", isDirectory: true)
        let account = Account(id: "test-\(UUID().uuidString)", addresses: [missing], username: "u", userID: 1,
                              deviceID: "me", serverVersion: "dev", thumbnailRenderKey: "", capabilities: [], signedOut: false,
                              instanceID: "")
        session = try AccountSession(account: account, credential: "credential", onCapabilities: { _ in },
                                     protocolClasses: [StubServerCheck.self])
        await session.client.checkServer()
        try session.store.startOverIfNeeded()
        try session.store.apply(page("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
         {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
          "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[{"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,
          "audiobook_duration_seconds":600,"chapters":[{"id":10,"title":"The Harbor","start_timestamp_ms":0},
          {"id":11,"title":"The Lights","start_timestamp_ms":120000},{"id":12,"title":"The Keeper","start_timestamp_ms":300000}]},{"id":6,"file_type":"m4b","file_role":"main","size_bytes":10,
          "audiobook_duration_seconds":300,"chapters":[]}]}}],
         "cursor":2}
        """))
        player = AudioPlayer(session: session) { [weak self] in self?.syncs += 1 }
    }

    override func tearDown() async throws {
        player.stop()
        // Its folders, and the File last open and the speeds kept in the
        // app's defaults.
        AccountData(accountID: session.account.id).remove()
    }

    private func page(_ json: String) throws -> Shishoapp.FeedResponse {
        try makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8))
    }

    private func wait(_ what: String, timeout: TimeInterval = 15, until done: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while !done() {
            guard Date() < deadline else { return XCTFail("timed out waiting for \(what)") }
            try await Task.sleep(for: .milliseconds(100))
        }
    }

    /// Another device's later place, as a sync brings it.
    private func placeFromTheWeb(seconds: Double) throws {
        let at = ISO8601DateFormatter().string(from: Date())
        try session.store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":\(seconds),"percentage":\(seconds / 600),"occurred_at":"\(at)","source":"web_reader"}}],"cursor":3}
        """))
    }

    /// The server's place for the File, cleared, as on the web.
    private func placeCleared() throws {
        try session.store.apply(page(#"{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":4}"#))
    }

    /// Playing asks for a sync, as pausing does, so Tracks the server
    /// changed while the File was paused, as by a Scan finding one more,
    /// arrive while it plays and it plays on into them rather than ending
    /// where the old ones did.
    ///
    /// It asks once audio plays, not at the tap: a sync that fails while the
    /// stream is still starting, as against a server just gone, would stop
    /// it and say there's no connection, though what's loaded could play.
    /// This stream never starts, so it asks for none.
    func testPlayingAsksForASyncOnceAudioPlays() async throws {
        player.open(fileID: 5, autoplay: false)
        let before = syncs
        player.play()
        try await wait("the stream to fail") { player.error != nil }
        XCTAssertEqual(syncs, before, "nothing played")
    }

    /// Trying a failed stream again keeps following the File, so a File
    /// that leaves the catalog still closes the player.
    func testRetryingAFailedStreamKeepsFollowingTheFile() async throws {
        player.open(fileID: 5, autoplay: true)
        try await wait("the stream to fail") { player.error != nil }
        player.play()
        XCTAssertNil(player.error)

        try session.store.apply(page(#"{"entries":[{"kind":"book","id":1,"deleted":true}],"cursor":3}"#))
        try await wait("the player to close") { player.file == nil }
    }

    /// With Now Playing on screen, a paused File is offered another device's
    /// place rather than moved under the user, even with nothing played
    /// lately (#997): the app checks for places every couple of minutes
    /// while it's open.
    func testAPlaceArrivingWhileNowPlayingShowsIsOffered() async throws {
        player.open(fileID: 5, autoplay: false)
        player.onScreen = true
        try placeFromTheWeb(seconds: 240)
        try await wait("the offer") { player.offer != nil }
        XCTAssertEqual(player.offer?.seconds, 240)
        XCTAssertEqual(player.position, 0, "stays where it was")
    }

    /// Out of sight, a paused File that hasn't been played lately is as good
    /// as unopened, so it moves to the newest place.
    func testAPlaceArrivingOutOfSightMovesAPausedFile() async throws {
        player.open(fileID: 5, autoplay: false)
        try placeFromTheWeb(seconds: 240)
        try await wait("the move") { player.position == 240 }
        XCTAssertNil(player.offer)
    }

    /// An offer left showing goes once a newer place moves the File, out of
    /// sight: accepting it would take the user back to an older place.
    func testAnOfferGoesWhenANewerPlaceMovesTheFile() async throws {
        player.open(fileID: 5, autoplay: false)
        player.onScreen = true
        try placeFromTheWeb(seconds: 240)
        try await wait("the offer") { player.offer != nil }
        player.onScreen = false
        try placeFromTheWeb(seconds: 300)
        try await wait("the move") { player.position == 300 }
        XCTAssertNil(player.offer)
    }

    /// A place cleared on the server, as by starting over on the web, is no
    /// longer offered, and a paused File goes back to the start, as when
    /// Now Playing isn't showing.
    func testAClearedPlaceTakesAPausedFileBackToTheStart() async throws {
        player.open(fileID: 5, autoplay: false)
        player.onScreen = true
        try placeFromTheWeb(seconds: 240)
        try await wait("the offer") { player.offer != nil }
        player.onScreen = false
        try placeFromTheWeb(seconds: 300)
        try await wait("the move") { player.position == 300 }
        player.onScreen = true
        try placeCleared()
        try await wait("the start") { player.position == 0 }
        XCTAssertNil(player.offer)
    }

    /// A File that leaves the catalog, as when a sync removes it, says so,
    /// so Now Playing closes rather than showing nothing. Putting it away
    /// or opening another doesn't.
    func testAFileLeavingTheCatalogSaysSo() async throws {
        player.onFileGone = { [weak self] in self?.filesGone += 1 }
        player.open(fileID: 5, autoplay: false)
        player.open(fileID: 999, autoplay: false)
        player.dismiss()
        XCTAssertEqual(filesGone, 0)

        player.open(fileID: 5, autoplay: false)
        try session.store.apply(page(#"{"entries":[{"kind":"book","id":1,"deleted":true}],"cursor":3}"#))
        try await wait("the player to close") { player.file == nil }
        XCTAssertEqual(filesGone, 1)
    }

    /// Swiping the paused mini player away closes the File, and the next
    /// launch doesn't open it again; a playing one stays.
    func testDismissClosesAPausedFileForGood() throws {
        player.open(fileID: 5, autoplay: false)
        XCTAssertEqual(player.file?.fileID, 5)
        player.dismiss()
        XCTAssertNil(player.file)

        let next = AudioPlayer(session: session) {}
        next.restore()
        XCTAssertNil(next.file, "not opened again at the next launch")
        next.stop()
    }

    /// Opening a File that's gone leaves the one loaded alone, so a chapter
    /// tap on a File a sync just removed can't stop or move another.
    func testOpeningAMissingFileLeavesTheLoadedOne() throws {
        player.open(fileID: 5, autoplay: false)
        player.open(fileID: 999, autoplay: false)
        XCTAssertEqual(player.file?.fileID, 5)

        let next = AudioPlayer(session: session) {}
        next.restore()
        XCTAssertEqual(next.file?.fileID, 5, "still the one opened at the next launch")
        next.stop()
    }

    /// Speed is remembered per File on the device, since it suits the
    /// narrator, and a File never played starts at 1x.
    func testSpeedIsRememberedPerFile() {
        player.open(fileID: 5, autoplay: false)
        XCTAssertEqual(player.rate, 1)
        player.setRate(1.4)
        player.open(fileID: 6, autoplay: false)
        XCTAssertEqual(player.rate, 1)
        player.setRate(1.1)
        player.open(fileID: 5, autoplay: false)
        XCTAssertEqual(player.rate, 1.4, accuracy: 0.001)
        XCTAssertEqual(AudioPlayer.storedRate(accountID: session.account.id, fileID: 6), 1.1, accuracy: 0.001)
        XCTAssertEqual(AudioPlayer.storedRate(accountID: "another-account", fileID: 5), 1)
    }

    /// The speed buttons step it by 0.1, held to the range.
    func testSpeedSteps() {
        player.open(fileID: 5, autoplay: false)
        for _ in 0..<4 { player.stepRate(by: 1) }
        XCTAssertEqual(player.rate, 1.4)
        player.stepRate(by: -1)
        player.stepRate(by: -1)
        XCTAssertEqual(player.rate, 1.2)
        player.setRate(4)
        player.stepRate(by: 1)
        XCTAssertEqual(player.rate, 4)
    }

    /// A File's speed comes back with it at the next launch.
    func testAStoredSpeedIsRestored() {
        player.open(fileID: 5, autoplay: false)
        player.setRate(1.4)
        let next = AudioPlayer(session: session) {}
        next.restore()
        XCTAssertEqual(next.file?.fileID, 5)
        XCTAssertEqual(next.rate, 1.4, accuracy: 0.001)
        next.stop()
    }

    /// A Bookmark is made where playback is, through the player, so it's kept
    /// with no screen open.
    func testABookmarkIsMadeWherePlaybackIs() throws {
        player.open(fileID: 5, autoplay: false)
        player.seek(to: 83)
        player.addBookmark(note: "here")
        let bookmarks = try session.store.pool.read { try CatalogStore.bookmarks($0, fileID: 5) }
        XCTAssertEqual(bookmarks.map(\.seconds), [83])
        XCTAssertEqual(bookmarks.map(\.note), ["here"])
    }

    /// The chapter buttons move by the File's chapters from where playback
    /// is: Previous goes to the chapter's start, and to the one before just
    /// after a start; Next stops at the last.
    func testChapterButtonsMoveByTheFilesChapters() {
        player.open(fileID: 5, autoplay: false)
        player.seek(to: 150)
        player.previousChapter()
        XCTAssertEqual(player.position, 120)
        XCTAssertEqual(player.chapterTitle, "The Lights")
        player.previousChapter()
        XCTAssertEqual(player.position, 0)
        XCTAssertEqual(player.chapterTitle, "The Harbor")
        player.nextChapter()
        player.nextChapter()
        XCTAssertEqual(player.position, 300)
        XCTAssertEqual(player.chapterTitle, "The Keeper")
        player.nextChapter()
        XCTAssertEqual(player.position, 300, "Next in the last chapter stays")
    }
}
