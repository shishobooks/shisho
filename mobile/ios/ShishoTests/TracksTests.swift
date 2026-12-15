import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

/// Audiobook Files of several Tracks (ADR 0035, ADR 0037): where a time in
/// the File falls among its Tracks, what a Download of them is checked
/// against, and what a File's `requires` lets this version do.
final class TrackTimelineTests: XCTestCase {
    private let tracks = [
        AudioTrack(id: 7, sortOrder: 2, duration: 20, sizeBytes: 200),
        AudioTrack(id: 5, sortOrder: 1, duration: 10, sizeBytes: 100),
        AudioTrack(id: 9, sortOrder: 3, duration: 30.5, sizeBytes: 300),
    ]

    func testATimeInTheFileIsATrackAndAnOffset() throws {
        let timeline = TrackTimeline(tracks)
        XCTAssertEqual(timeline.tracks.map(\.id), [5, 7, 9], "in play order, whatever order they came in")
        XCTAssertEqual(timeline.starts, [0, 10, 30])
        XCTAssertEqual(timeline.duration, 60.5)

        let start = try XCTUnwrap(timeline.locate(0))
        XCTAssertEqual(start.index, 0)
        XCTAssertEqual(start.offset, 0)
        let inSecond = try XCTUnwrap(timeline.locate(12.5))
        XCTAssertEqual(inSecond.index, 1)
        XCTAssertEqual(inSecond.offset, 2.5)
        let boundary = try XCTUnwrap(timeline.locate(30))
        XCTAssertEqual(boundary.index, 2, "a boundary is the start of the later Track")
        XCTAssertEqual(boundary.offset, 0)
        let past = try XCTUnwrap(timeline.locate(99))
        XCTAssertEqual(past.index, 2, "past the end is the last Track's end")
        XCTAssertEqual(past.offset, 30.5)
        let before = try XCTUnwrap(timeline.locate(-4))
        XCTAssertEqual(before.index, 0)
        XCTAssertEqual(before.offset, 0)
        XCTAssertNil(TrackTimeline([]).locate(5))
    }

    func testATrackAndOffsetIsATimeInTheFile() {
        let timeline = TrackTimeline(tracks)
        XCTAssertEqual(timeline.fileTime(track: 1, offset: 4), 14)
        XCTAssertEqual(timeline.fileTime(track: 2, offset: 99), 60.5, "an offset past its Track is its end")
        XCTAssertEqual(timeline.fileTime(track: 5, offset: 1), 0)
        for seconds in [0, 3.25, 10, 29.9, 45] {
            let place = timeline.locate(seconds)!
            XCTAssertEqual(timeline.fileTime(track: place.index, offset: place.offset), seconds, accuracy: 0.0001)
        }
    }

    /// A Track with no length doesn't take a time from the one after it.
    func testAnEmptyTrackIsSkipped() throws {
        let timeline = TrackTimeline([AudioTrack(id: 1, sortOrder: 1, duration: 10, sizeBytes: 1),
                                      AudioTrack(id: 2, sortOrder: 2, duration: 0, sizeBytes: 1),
                                      AudioTrack(id: 3, sortOrder: 3, duration: 5, sizeBytes: 1)])
        XCTAssertEqual(try XCTUnwrap(timeline.locate(10)).index, 2)
    }

    /// Each Track's audio is laid where the server says it starts: cut to
    /// its server length, or followed by silence when it's shorter.
    func testTracksAreLaidWhereTheServerSaysTheyStart() {
        let timeline = TrackTimeline(tracks)
        let parts = TrackComposition.parts(timeline) { URL(fileURLWithPath: "/\($0.id)") }
        XCTAssertEqual(parts.map(\.url.lastPathComponent), ["5", "7", "9"])
        XCTAssertEqual(parts.map(\.start), [0, 10, 30])
        let placed = TrackComposition.placements(parts, audio: [10.2, 19.5, 30.5])
        XCTAssertEqual(placed.map(\.start), [0, 10, 30])
        XCTAssertEqual(placed.map(\.take), [10, 19.5, 30.5])
        XCTAssertEqual(placed.map(\.pad), [0, 0.5, 0])
    }

    func testATrackListsKeyIgnoresIds() {
        let renamed = tracks.map { AudioTrack(id: $0.id + 100, sortOrder: $0.sortOrder, duration: $0.duration, sizeBytes: $0.sizeBytes) }
        XCTAssertEqual(TrackList.key(tracks), TrackList.key(renamed), "the same audio at new paths")
        XCTAssertEqual(TrackList.key(tracks), "0001-100-10000|0002-200-20000|0003-300-30500")

        var resized = tracks
        resized[0] = AudioTrack(id: 7, sortOrder: 2, duration: 20, sizeBytes: 201)
        XCTAssertNotEqual(TrackList.key(tracks), TrackList.key(resized))
        var longer = tracks
        longer[2] = AudioTrack(id: 9, sortOrder: 3, duration: 31, sizeBytes: 300)
        XCTAssertNotEqual(TrackList.key(tracks), TrackList.key(longer))
        XCTAssertNotEqual(TrackList.key(tracks), TrackList.key(Array(tracks.prefix(2))))
        XCTAssertEqual(TrackList.key([tracks[0]]), "", "one Track downloads as the File always has")
        XCTAssertEqual(TrackList.key([]), "")
    }

    func testAFolderOfTracksIsReadBack() throws {
        let folder = try temporaryFolder()
        for track in tracks {
            try Data().write(to: folder.appendingPathComponent(TrackList.fileName(track, fileType: "mp3")))
        }
        try Data().write(to: folder.appendingPathComponent("stray.txt"))
        let stored = TrackList.stored(in: folder)
        XCTAssertEqual(stored.map(\.track.sortOrder), [1, 2, 3])
        XCTAssertEqual(stored.map(\.track.duration), [10, 20, 30.5])
        XCTAssertEqual(stored.map(\.track.sizeBytes), [100, 200, 300])
        XCTAssertEqual(stored.first?.url.lastPathComponent, "0001-100-10000.mp3")
    }

    /// A File that requires something this version doesn't know says it's
    /// not supported, and offers no Download.
    func testAFileRequiringSomethingUnknownIsntSupported() {
        XCTAssertTrue(FileSupport(fileType: "mp3", requires: []).isSupported)
        let unknown = FileSupport(fileType: "m4b", requires: ["something-new"])
        XCTAssertFalse(unknown.isSupported)
        XCTAssertEqual(unknown.notice, String(localized: "Not supported in this version of the app"))
        XCTAssertFalse(unknown.canDownload(online: true))
    }
}

/// Which app protocol each account speaks (ADR 0020, ADR 0037).
final class AppProtocolTests: XCTestCase {
    func testTheHighestProtocolBothAccept() {
        XCTAssertEqual(AppProtocol.choose(serverMin: 1, serverMax: 2), 2)
        XCTAssertEqual(AppProtocol.choose(serverMin: 1, serverMax: 1), 1, "a server that hasn't upgraded")
        XCTAssertEqual(AppProtocol.choose(serverMin: 1, serverMax: 5), 2, "a newer server that still accepts this version's")
        XCTAssertEqual(AppProtocol.choose(serverMin: 2, serverMax: 3), 2)
        XCTAssertEqual(AppProtocol.choose(serverMin: nil, serverMax: nil), 1, "a range not known yet speaks protocol 1")
        XCTAssertEqual(AppProtocol.choose(serverMin: 3, serverMax: 4), 2, "none in common: the server's 426 says which is too old")
    }

    func testEachAccountKeepsItsOwnProtocol() throws {
        var upgraded = Account(id: "a", serverURL: URL(string: "https://a.example")!, username: "u", userID: 1, deviceID: "d",
                               serverVersion: "v", thumbnailRenderKey: "", capabilities: [], signedOut: false, instanceID: "")
        var older = upgraded
        upgraded.protocolMin = 1
        upgraded.protocolMax = 2
        older.protocolMin = 1
        older.protocolMax = 1
        XCTAssertEqual(upgraded.appProtocol, 2)
        XCTAssertEqual(older.appProtocol, 1)

        // An account saved by a version before protocol 2 has no range yet.
        var saved = try JSONSerialization.jsonObject(with: JSONEncoder().encode(upgraded)) as! [String: Any]
        saved.removeValue(forKey: "protocolMin")
        saved.removeValue(forKey: "protocolMax")
        let decoded = try JSONDecoder().decode(Account.self, from: JSONSerialization.data(withJSONObject: saved))
        XCTAssertEqual(decoded.appProtocol, 1)
    }

    /// Protocol 2 folds what protocol 1 listed into its baseline, so a
    /// server stops listing it to an app speaking 2.
    func testProtocolOnesCapabilitiesAreOfferedFromProtocolTwo() {
        let folded = Set(AppProtocol.foldedIntoTracks)
        XCTAssertEqual(Set(AppProtocol.capabilities([], protocol: 2)), folded)
        XCTAssertEqual(Set(AppProtocol.capabilities(["later"], protocol: 2)), folded.union(["later"]))
        XCTAssertEqual(AppProtocol.capabilities([], protocol: 1), [], "protocol 1 offers only what it lists")
    }

    func testTheProtocolGoesInTheHeaderAndTheStreamCookie() {
        let client = APIClient(baseURL: URL(string: "https://a.example")!, credential: "c", appProtocol: 1)
        XCTAssertEqual(client.speaks, 1)
        client.speak(2)
        XCTAssertEqual(client.speaks, 2)
        XCTAssertTrue(client.streamCookies.contains { $0.value == "2" })
    }
}

/// The catalog copy and Downloads of Files of several Tracks.
final class TrackCatalogTests: XCTestCase {
    private var store: CatalogStore!

    override func setUpWithError() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        try store.apply(page(entries: [library, book(tracks: tracks(ids: [101, 102, 103]))], cursor: 3))
    }

    private let library = #"{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}}"#

    private func page(entries: [String], cursor: Int) throws -> Shishoapp.FeedResponse {
        try makeShishoDecoder().decode(Shishoapp.FeedResponse.self,
                                       from: Data(#"{"entries":[\#(entries.joined(separator: ","))],"cursor":\#(cursor)}"#.utf8))
    }

    private func tracks(ids: [Int], sizes: [Int] = [100, 200, 300]) -> String {
        zip(ids, sizes).enumerated().map { index, track in
            #"{"id":\#(track.0),"sort_order":\#(index + 1),"duration_seconds":\#(Double(index + 1) * 10),"size_bytes":\#(track.1)}"#
        }.joined(separator: ",")
    }

    private func book(tracks: String, requires: String = "[]", size: Int = 600) -> String {
        """
        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Lantern Road","sort_title":"Lantern Road",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[
           {"id":10,"file_type":"mp3","file_role":"main","size_bytes":\(size),"display_name":"MP3","duration_seconds":60,
            "tracks":[\(tracks)],"requires":\(requires)},
           {"id":11,"file_type":"epub","file_role":"main","size_bytes":3,"display_name":"EPUB","tracks":[],"requires":[]}]}}
        """
    }

    func testAFilesTracksAreKeptInPlayOrder() throws {
        let file = try XCTUnwrap(store.pool.read { try CatalogStore.listeningFile($0, fileID: 10) })
        XCTAssertEqual(file.tracks.map(\.id), [101, 102, 103])
        XCTAssertEqual(file.tracks.map(\.duration), [10, 20, 30])
        XCTAssertTrue(file.isMultiTrack)
        XCTAssertEqual(try store.pool.read { try CatalogStore.fileTracks($0, fileID: 11) }, [])
    }

    /// The issue's case: a Scan after the Book's folder was renamed gives
    /// every Track a new id, with the same audio, and the Download stays.
    func testADownloadStaysWhenOnlyItsTracksIdsChange() throws {
        XCTAssertEqual(try store.queueDownloads([10]), [10])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 600))
        try store.apply(page(entries: [book(tracks: tracks(ids: [201, 202, 203]))], cursor: 4))
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [])
        XCTAssertEqual(try store.pool.read { try CatalogStore.fileTracks($0, fileID: 10) }.map(\.id), [201, 202, 203])
    }

    /// Tracks that change, even keeping the File's total size, replace it.
    func testADownloadIsReplacedWhenItsTracksChange() throws {
        try store.queueDownloads([10])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 600))
        try store.apply(page(entries: [book(tracks: tracks(ids: [101, 102, 103], sizes: [150, 150, 300]))], cursor: 4))
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [10])
        XCTAssertEqual(try store.requeueReplaced(), [10])
        XCTAssertEqual(try store.pool.read(CatalogStore.replacedDownloads), [], "queued at its new Tracks")
    }

    /// A File that comes to require something this version doesn't know
    /// can't be queued, and its Download is removed.
    func testAFileRequiringSomethingUnknownLosesItsDownload() throws {
        try store.queueDownloads([10])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 600))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads), [])
        try store.apply(page(entries: [book(tracks: tracks(ids: [101, 102, 103]), requires: #"["something-new"]"#)], cursor: 4))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads), [10])
        try store.deleteDownloads([10])
        XCTAssertEqual(try store.queueDownloads([10]), [], "never downloaded")
        XCTAssertNil(try store.pool.read { try CatalogStore.listeningFile($0, fileID: 10) }, "never played")
        let detail = try XCTUnwrap(store.pool.read { try CatalogStore.book($0, id: 1) })
        XCTAssertEqual(detail.files.first { $0.id == 10 }?.requires, ["something-new"])
    }

    /// Moving up to protocol 2 fetches the catalog again from the start, so
    /// Files of several Tracks show up, and leaves Downloads, places, and
    /// the journal as they are.
    func testMovingUpAProtocolFetchesTheCatalogAgain() throws {
        try store.queueDownloads([11])
        try store.recordPosition(fileID: 10, seconds: 12, percentage: 0.2, at: Date(), atEnd: false, sitting: nil)
        let pending = try store.pool.read(CatalogStore.pendingCount)
        XCTAssertGreaterThan(pending, 0)

        XCTAssertFalse(try store.useFeedProtocol(1), "the copy was fetched under protocol 1")
        XCTAssertEqual(try store.syncState().cursor, 3)
        XCTAssertTrue(try store.useFeedProtocol(2))
        XCTAssertEqual(try store.syncState().cursor, 0)
        XCTAssertFalse(try store.useFeedProtocol(2), "only once")

        XCTAssertEqual(try store.pool.read(CatalogStore.downloads).map(\.fileID), [11])
        XCTAssertEqual(try store.pool.read { try CatalogStore.localPlace($0, fileID: 10) }?.seconds, 12)
        XCTAssertEqual(try store.pool.read(CatalogStore.pendingCount), pending)
        XCTAssertNotNil(try store.pool.read { try CatalogStore.book($0, id: 1) }, "the copy stays on screen meanwhile")
    }
}

/// Downloads of Files of several Tracks on the device: gathered a Track at a
/// time, a Download only once every Track is there.
@MainActor
final class TrackDownloadTests: XCTestCase {
    private var session: AccountSession!

    override func setUp() async throws {
        let missing = FileManager.default.temporaryDirectory.appendingPathComponent("no-server-\(UUID().uuidString)", isDirectory: true)
        let account = Account(id: "test-\(UUID().uuidString)", serverURL: missing, username: "u", userID: 1,
                              deviceID: "me", serverVersion: "dev", thumbnailRenderKey: "", capabilities: [], signedOut: false,
                              instanceID: "")
        session = try AccountSession(account: account, credential: "credential") { _ in }
        try session.store.startOverIfNeeded()
        try apply(ids: [101, 102, 103], cursor: 2)
    }

    override func tearDown() async throws {
        session.downloads.stop()
        AccountData(accountID: session.account.id).remove()
    }

    private func apply(ids: [Int], sizes: [Int] = [1, 2, 3], cursor: Int) throws {
        let tracks = zip(ids, sizes).enumerated().map { index, track in
            #"{"id":\#(track.0),"sort_order":\#(index + 1),"duration_seconds":\#(index + 1),"size_bytes":\#(track.1)}"#
        }.joined(separator: ",")
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}},
         {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"mp3","file_role":"main","size_bytes":\(sizes.reduce(0, +)),
            "tracks":[\(tracks)],"requires":[]}]}}],
         "cursor":\(cursor)}
        """.utf8)))
    }

    private func transferred(_ text: String) throws -> URL {
        let url = try temporaryFolder().appendingPathComponent("transferred")
        try Data(text.utf8).write(to: url)
        return url
    }

    private var copies: DownloadCopies { session.downloads.copies }

    private func nextTrack() throws -> AudioTrack? {
        guard case .track(let track, _, _) = try copies.next(fileID: 10) else { return nil }
        return track
    }

    func testADownloadIsCompleteOnlyWithEveryTrack() throws {
        try session.store.queueDownloads([10])
        guard case .track(let first, let done, let share) = try copies.next(fileID: 10) else { return XCTFail("starts with a Track") }
        XCTAssertEqual(first.id, 101)
        XCTAssertEqual(done, 0)
        XCTAssertEqual(share, 1.0 / 6, accuracy: 0.0001)

        XCTAssertEqual(try copies.publishTrack(fileID: 10, trackID: 101, from: transferred("a")),
                       .track(AudioTrack(id: 102, sortOrder: 2, duration: 2, sizeBytes: 2), done: 1.0 / 6, share: 2.0 / 6))
        XCTAssertNil(session.downloads.localFile(fileID: 10), "not a Download until every Track is here")
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.download($0, fileID: 10) }?.state, .queued)

        // The same Track again, as after a transfer started over, changes
        // nothing.
        XCTAssertEqual(try nextTrack()?.id, 102)
        _ = try copies.publishTrack(fileID: 10, trackID: 102, from: transferred("bb"))
        XCTAssertEqual(try copies.publishTrack(fileID: 10, trackID: 103, from: transferred("ccc")), .placed)

        let folder = try XCTUnwrap(session.downloads.localFile(fileID: 10))
        XCTAssertTrue(DownloadCopies.isFolder(folder))
        XCTAssertEqual(TrackList.stored(in: folder).map(\.track.sortOrder), [1, 2, 3])
        let row = try XCTUnwrap(session.store.pool.read { try CatalogStore.download($0, fileID: 10) })
        XCTAssertEqual(row.state, .done)
        XCTAssertEqual(row.sizeBytes, 6, "the Tracks' total")
        XCTAssertFalse(FileManager.default.fileExists(atPath: copies.staging(fileID: 10, fileType: "mp3").path))
        XCTAssertEqual(try session.store.pool.read(CatalogStore.replacedDownloads), [])
    }

    /// A Track's transfer that ends after a Scan gave the Tracks new ids
    /// isn't kept, and the next Track to download is the new one.
    func testATrackThatLeftTheFileIsntKept() throws {
        try session.store.queueDownloads([10])
        _ = try copies.publishTrack(fileID: 10, trackID: 101, from: transferred("a"))
        try apply(ids: [201, 202, 203], cursor: 3)
        _ = try copies.publishTrack(fileID: 10, trackID: 102, from: transferred("bb"))
        XCTAssertEqual(try nextTrack()?.id, 202, "the first Track, gathered under its old id, is the same audio")
    }

    /// A File whose Tracks changed downloads again, keeping the Tracks that
    /// didn't change, and its old copy plays until the new one is in place.
    func testAReplacedDownloadKeepsTheTracksThatDidntChange() throws {
        try session.store.queueDownloads([10])
        _ = try copies.publishTrack(fileID: 10, trackID: 101, from: transferred("a"))
        _ = try copies.publishTrack(fileID: 10, trackID: 102, from: transferred("bb"))
        XCTAssertEqual(try copies.publishTrack(fileID: 10, trackID: 103, from: transferred("ccc")), .placed)

        try apply(ids: [101, 102, 104], sizes: [1, 2, 4], cursor: 3)
        XCTAssertEqual(try session.store.requeueReplaced(), [10])
        XCTAssertNotNil(session.downloads.localFile(fileID: 10), "the old copy plays meanwhile")
        XCTAssertEqual(try nextTrack()?.id, 104, "only the Track that changed downloads")
        XCTAssertEqual(try copies.publishTrack(fileID: 10, trackID: 104, from: transferred("dddd")), .placed)

        let folder = try XCTUnwrap(session.downloads.localFile(fileID: 10))
        XCTAssertEqual(TrackList.stored(in: folder).map(\.track.sizeBytes), [1, 2, 4])
        XCTAssertEqual(try String(contentsOf: TrackList.stored(in: folder)[0].url, encoding: .utf8), "a")
    }

    func testRemovingADownloadDeletesItsTracks() throws {
        try session.store.queueDownloads([10])
        _ = try copies.publishTrack(fileID: 10, trackID: 101, from: transferred("a"))
        let staging = copies.staging(fileID: 10, fileType: "mp3")
        XCTAssertTrue(FileManager.default.fileExists(atPath: staging.path))
        session.downloads.remove([10])
        XCTAssertFalse(FileManager.default.fileExists(atPath: staging.path))
    }

    /// An open never downloads a File of several Tracks whole, whose route
    /// for that is a zip of them.
    func testAnOpenDoesntDownloadAFileOfSeveralTracks() throws {
        XCTAssertEqual(try copies.publishFetched(fileID: 10, from: transferred("zip")), .unknown)
    }
}
