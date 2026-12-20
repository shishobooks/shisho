import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

/// Audiobook Files of several Tracks (ADR 0035, ADR 0037): where each
/// starts in the File, what a Download of them is checked against, and
/// what a File's `requires` lets this version do.
final class TrackListTests: XCTestCase {
    private let tracks = [
        AudioTrack(id: 7, sortOrder: 2, duration: 20, sizeBytes: 200),
        AudioTrack(id: 5, sortOrder: 1, duration: 10, sizeBytes: 100),
        AudioTrack(id: 9, sortOrder: 3, duration: 30.5, sizeBytes: 300),
    ]

    /// Each Track's audio is laid where the server says it starts: cut to
    /// its server length, or followed by silence when it's shorter.
    func testTracksAreLaidWhereTheServerSaysTheyStart() {
        let parts = TrackComposition.parts(tracks.map { ($0, URL(fileURLWithPath: "/\($0.id)")) })
        XCTAssertEqual(parts.map(\.url.lastPathComponent), ["5", "7", "9"], "in play order, whatever order they came in")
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
        let big = AudioTrack(id: 1, sortOrder: 12345, duration: 1, sizeBytes: 5_000_000_000)
        XCTAssertEqual(TrackList.name(big), "12345-5000000000-1000", "a size past 32 bits, and an order past 4 digits")
        XCTAssertEqual(TrackList.parse(TrackList.name(big)), AudioTrack(id: 0, sortOrder: 12345, duration: 1, sizeBytes: 5_000_000_000))
        XCTAssertNil(TrackList.parse("cover"))
    }

    /// A chapter names the Track it starts in, as the web's chapter rows
    /// do. Chapters are stored in whole milliseconds, so one that starts a
    /// hair before a Track's exact start is in that Track.
    func testAChapterIsInTheTrackItStartsIn() {
        XCTAssertEqual(TrackList.index(at: 0, in: tracks), 0)
        XCTAssertEqual(TrackList.index(at: 9.5, in: tracks), 0)
        XCTAssertEqual(TrackList.index(at: 10, in: tracks), 1, "the Tracks in play order, whatever order they came in")
        XCTAssertEqual(TrackList.index(at: 9.9995, in: tracks), 1, "a millisecond before its start")
        XCTAssertEqual(TrackList.index(at: 30, in: tracks), 2)
        XCTAssertEqual(TrackList.index(at: 999, in: tracks), 2, "past the end, in the last")
        XCTAssertEqual(TrackList.index(at: -1, in: tracks), 0)
    }

    /// A File of Tracks is in its Book folder, above any disc folder: its
    /// path is its first Track's, as the web's On disk section reads it.
    func testAFileOfTracksIsInItsBookFolder() {
        let discs = [
            AudioTrack(id: 1, sortOrder: 1, duration: 1, sizeBytes: 1, relativePath: "CD1/01.mp3"),
            AudioTrack(id: 2, sortOrder: 2, duration: 1, sizeBytes: 1, relativePath: "CD2/01.mp3"),
        ]
        XCTAssertEqual(TrackList.folder(filepath: "/books/Emma/CD1/01.mp3", tracks: discs), "/books/Emma")
        XCTAssertEqual(TrackList.folder(filepath: "/books/Emma/CD1/01.mp3", tracks: [discs[0]]), "/books/Emma/CD1",
                       "a File of one Track is where its file is, as its File row names it")
        XCTAssertEqual(TrackList.folder(filepath: "/books/Emma.m4b", tracks: []), "/books")
        XCTAssertEqual(TrackList.folder(filepath: "/Emma.m4b", tracks: []), "/")
    }

    /// A stream is built from its Tracks' ids, order, sizes and lengths, so
    /// a new path or title tag leaves it as it is, and anything else
    /// builds it again.
    func testAStreamIsBuiltFromWhatItPlays() {
        let renamed = tracks.map { AudioTrack(id: $0.id, sortOrder: $0.sortOrder, duration: $0.duration, sizeBytes: $0.sizeBytes,
                                              relativePath: "moved/\($0.id).mp3", title: "Retitled") }
        XCTAssertEqual(TrackList.stream(tracks), TrackList.stream(renamed))
        let rescanned = tracks.map { AudioTrack(id: $0.id + 100, sortOrder: $0.sortOrder, duration: $0.duration, sizeBytes: $0.sizeBytes) }
        XCTAssertNotEqual(TrackList.stream(tracks), TrackList.stream(rescanned), "new ids are new routes")
        var longer = tracks
        longer[0] = AudioTrack(id: 7, sortOrder: 2, duration: 21, sizeBytes: 200)
        XCTAssertNotEqual(TrackList.stream(tracks), TrackList.stream(longer))
        let close = [AudioTrack(id: 1, sortOrder: 1, duration: 10.0001, sizeBytes: 1)]
        let closer = [AudioTrack(id: 1, sortOrder: 1, duration: 10.0004, sizeBytes: 1)]
        XCTAssertNotEqual(TrackList.stream(close), TrackList.stream(closer), "lengths as the timeline lays them, not to the millisecond")
    }

    /// A catalog kept before the feed sent each Track's path and title
    /// still reads its Tracks.
    func testTracksKeptBeforeTheirPathsStillRead() {
        let kept = CatalogStore.tracks(#"[{"id":5,"sort_order":1,"duration":10,"size_bytes":100}]"#)
        XCTAssertEqual(kept, [AudioTrack(id: 5, sortOrder: 1, duration: 10, sizeBytes: 100)])
        XCTAssertEqual(kept.first?.relativePath, "")
        XCTAssertNil(kept.first?.title)
    }

    /// A File of several Tracks says how many, as the web's facts do; one
    /// of a single Track says nothing.
    func testAFileSaysHowManyTracksItHas() {
        XCTAssertEqual(FileFacts.tracks(3), "3 Tracks")
        XCTAssertNil(FileFacts.tracks(1))
        XCTAssertNil(FileFacts.tracks(0))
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
        var upgraded = Account(id: "a", addresses: [URL(string: "https://a.example")!], username: "u", userID: 1, deviceID: "d",
                               serverVersion: "v", thumbnailRenderKey: "", capabilities: [], signedOut: false, instanceID: "")
        var older = upgraded
        upgraded.protocolMin = 1
        upgraded.protocolMax = 2
        older.protocolMin = 1
        older.protocolMax = 1
        XCTAssertEqual(upgraded.appProtocol, 2)
        XCTAssertEqual(older.appProtocol, 1)

        // A saved account keeps its range, so a launch away from the
        // server speaks the protocol it last spoke.
        let kept = try JSONDecoder().decode(Account.self, from: JSONEncoder().encode(upgraded))
        XCTAssertEqual(kept.protocolMin, 1)
        XCTAssertEqual(kept.protocolMax, 2)
        XCTAssertEqual(kept.appProtocol, 2)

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
        XCTAssertTrue(client.streamCookies(at: URL(string: "https://a.example")!).contains { $0.value == "2" })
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
            let title = index == 0 ? #""Opening""# : "null"
            return #"{"id":\#(track.0),"sort_order":\#(index + 1),"duration_seconds":\#(Double(index + 1) * 10),"size_bytes":\#(track.1),"relative_path":"CD1/0\#(index + 1).mp3","title":\#(title)}"#
        }.joined(separator: ",")
    }

    private func book(tracks: String, requires: String = "[]", size: Int = 600, fileType: String = "mp3") -> String {
        """
        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Lantern Road","sort_title":"Lantern Road",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[
           {"id":10,"file_type":"\(fileType)","file_role":"main","size_bytes":\(size),"display_name":"MP3","duration_seconds":60,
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

    /// The Book's page lists each Track by its path in the Book folder and
    /// its title tag.
    func testTheBooksPageHasEachTracksPathAndTitle() throws {
        let book = try XCTUnwrap(store.pool.read { try CatalogStore.book($0, id: 1) })
        let file = try XCTUnwrap(book.files.first { $0.id == 10 })
        XCTAssertEqual(file.tracks.map(\.relativePath), ["CD1/01.mp3", "CD1/02.mp3", "CD1/03.mp3"])
        XCTAssertEqual(file.tracks.map(\.title), ["Opening", nil, nil])
        XCTAssertEqual(book.files.first { $0.id == 11 }?.tracks, [])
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

    /// A server that drops to protocol 1, as after a rollback, leaves out
    /// Files of several Tracks, so their Downloads go with the rest that
    /// left the catalog, but the log can say it's for the protocol. A
    /// single-Track MP3 is still sent, so one gone left the library, as did
    /// anything else, and one still listed that needs a newer app says so
    /// itself.
    func testADownloadTheProtocolLeavesOutIsToldApart() throws {
        let withoutEither = """
        {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Lantern Road","sort_title":"Lantern Road",
         "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[]}}
        """
        let severalTracks = tracks(ids: [101, 102, 103])
        struct Removed: Equatable {
            var gone: [Int]
            var hidden: [Int]
            var hiddenFromTracksApps: [Int]
        }
        // The Downloads that go when then arrives, and those of them the
        // protocol leaves out, speaking 1 and 2.
        func removed(_ file: String, then: String? = nil) throws -> Removed {
            let store = try temporaryStore()
            try store.startOverIfNeeded()
            try store.apply(page(entries: [library, file], cursor: 3))
            try store.queueDownloads([10, 11])
            XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 600))
            XCTAssertNotNil(try store.markDownloaded(fileID: 11, sizeBytes: 3))
            try store.apply(page(entries: [then ?? withoutEither], cursor: 4))
            return try store.pool.read { db in
                try Removed(gone: CatalogStore.orphanedDownloads(db).sorted(),
                            hidden: CatalogStore.protocolHiddenDownloads(db, speaks: 1),
                            hiddenFromTracksApps: CatalogStore.protocolHiddenDownloads(db, speaks: AppProtocol.tracks))
            }
        }
        XCTAssertEqual(try removed(book(tracks: severalTracks, fileType: "m4b")), Removed(gone: [10, 11], hidden: [10], hiddenFromTracksApps: []),
                       "an M4B of several Tracks")
        XCTAssertEqual(try removed(book(tracks: severalTracks)), Removed(gone: [10, 11], hidden: [10], hiddenFromTracksApps: []),
                       "an MP3 of several Tracks")
        XCTAssertEqual(try removed(book(tracks: tracks(ids: [101]))), Removed(gone: [10, 11], hidden: [], hiddenFromTracksApps: []),
                       "a single-Track MP3 left the library")
        XCTAssertEqual(try removed(book(tracks: severalTracks), then: book(tracks: severalTracks, requires: #"["something-new"]"#)),
                       Removed(gone: [10], hidden: [], hiddenFromTracksApps: []), "still listed, needing a newer app")
    }

    /// A File that comes to require something this version doesn't know
    /// can't be queued, and its Download is removed.
    func testAFileRequiringSomethingUnknownLosesItsDownload() throws {
        try store.queueDownloads([10])
        XCTAssertNotNil(try store.markDownloaded(fileID: 10, sizeBytes: 600))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads), [])
        try store.apply(page(entries: [book(tracks: tracks(ids: [101, 102, 103]), requires: #"["something-new"]"#)], cursor: 4))
        XCTAssertEqual(try store.pool.read(CatalogStore.orphanedDownloads), [10])
        XCTAssertEqual(try store.pool.read(CatalogStore.unsupportedDownloads), [10], "still in the library, so the log says why it goes")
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
        let account = Account(id: "test-\(UUID().uuidString)", addresses: [missing], username: "u", userID: 1,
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

    private func apply(ids: [Int], sizes: [Int] = [1, 2, 3], cursor: Int, requires: String = "") throws {
        let tracks = zip(ids, sizes).enumerated().map { index, track in
            #"{"id":\#(track.0),"sort_order":\#(index + 1),"duration_seconds":\#(index + 1),"size_bytes":\#(track.1)}"#
        }.joined(separator: ",")
        try session.store.apply(makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Fiction","cover_aspect_ratio":"book"}},
         {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Book","sort_title":"Book","created_at":"2026-01-01T00:00:00Z",
          "cover_version":"1-1","files":[{"id":10,"file_type":"mp3","file_role":"main","size_bytes":\(sizes.reduce(0, +)),
            "tracks":[\(tracks)],"requires":[\(requires)]}]}}],
         "cursor":\(cursor)}
        """.utf8)))
    }

    private func transferred(_ text: String) throws -> URL {
        let url = try temporaryFolder().appendingPathComponent("transferred")
        try Data(text.utf8).write(to: url)
        return url
    }

    private var copies: DownloadCopies { session.downloads.copies }

    private func missing() throws -> [Int] {
        guard case .tracks(let tracks, _) = try copies.next(fileID: 10) else { return [] }
        return tracks.map(\.id)
    }

    private func name(_ sortOrder: Int, size: Int) -> String {
        TrackList.name(AudioTrack(id: 0, sortOrder: sortOrder, duration: Double(sortOrder), sizeBytes: size))
    }

    @discardableResult
    private func publish(_ sortOrder: Int, _ text: String) throws -> DownloadCopies.Next {
        try copies.publishTrack(fileID: 10, name: name(sortOrder, size: text.utf8.count), from: transferred(text))
    }

    func testADownloadIsCompleteOnlyWithEveryTrack() throws {
        try session.store.queueDownloads([10])
        XCTAssertEqual(try copies.next(fileID: 10), .tracks([AudioTrack(id: 101, sortOrder: 1, duration: 1, sizeBytes: 1),
                                                             AudioTrack(id: 102, sortOrder: 2, duration: 2, sizeBytes: 2),
                                                             AudioTrack(id: 103, sortOrder: 3, duration: 3, sizeBytes: 3)],
                                                            .init(done: 0, total: 6)), "every Track at once")

        XCTAssertEqual(try publish(2, "bb"), .tracks([AudioTrack(id: 101, sortOrder: 1, duration: 1, sizeBytes: 1),
                                                     AudioTrack(id: 103, sortOrder: 3, duration: 3, sizeBytes: 3)],
                                                    .init(done: 2, total: 6)), "in whatever order they arrive")
        XCTAssertEqual(copies.gathered(fileID: 10), .init(done: 2, total: 6))
        XCTAssertNil(session.downloads.localFile(fileID: 10), "not a Download until every Track is here")
        XCTAssertEqual(try session.store.pool.read { try CatalogStore.download($0, fileID: 10) }?.state, .queued)

        // The same Track again, as after a transfer started over, changes
        // nothing.
        try publish(2, "bb")
        XCTAssertEqual(try missing(), [101, 103])
        try publish(3, "ccc")
        XCTAssertEqual(try publish(1, "a"), .placed)

        let folder = try XCTUnwrap(session.downloads.localFile(fileID: 10))
        XCTAssertTrue(DownloadCopies.isFolder(folder))
        XCTAssertEqual(TrackList.stored(in: folder).map(\.track.sortOrder), [1, 2, 3])
        let row = try XCTUnwrap(session.store.pool.read { try CatalogStore.download($0, fileID: 10) })
        XCTAssertEqual(row.state, .done)
        XCTAssertEqual(row.sizeBytes, 6, "the Tracks' total")
        XCTAssertFalse(FileManager.default.fileExists(atPath: copies.staging(fileID: 10, fileType: "mp3").path))
        XCTAssertEqual(try session.store.pool.read(CatalogStore.replacedDownloads), [])
    }

    /// A Track's transfer is the Track it's named for, so one that ends
    /// after a Scan gave every Track a new id, as when the Book's folder was
    /// renamed, is kept.
    func testATrackIsKeptWhenItsIdChanged() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
        try apply(ids: [201, 202, 203], cursor: 3)
        try publish(2, "bb")
        XCTAssertEqual(try missing(), [203], "the Tracks gathered under their old ids are the same audio")
    }

    /// One the File doesn't have anymore isn't kept.
    func testATrackThatLeftTheFileIsntKept() throws {
        try session.store.queueDownloads([10])
        try apply(ids: [101, 102, 104], sizes: [1, 2, 4], cursor: 3)
        try publish(3, "ccc")
        XCTAssertEqual(try missing(), [101, 102, 104])
    }

    /// Bytes other than the Track's, as when the server's Track changed
    /// after the transfer started, aren't kept, and say the catalog is out
    /// of date.
    func testOtherBytesThanTheTracksArentKept() throws {
        try session.store.queueDownloads([10])
        XCTAssertThrowsError(try copies.publishTrack(fileID: 10, name: name(2, size: 2), from: transferred("bbbb"))) { error in
            XCTAssertTrue(DownloadRules.catalogStale(TransferKey(fileID: 10, track: name(2, size: 2)), error))
        }
        XCTAssertEqual(try missing(), [101, 102, 103])
    }

    /// A File that has several Tracks now takes none of a whole-File
    /// transfer, whose bytes are a zip of them.
    func testAWholeFileTransferIsntKeptForAFileOfTracks() throws {
        try session.store.queueDownloads([10])
        XCTAssertNil(try copies.publish(fileID: 10, from: transferred("zip")))
        XCTAssertNil(session.downloads.localFile(fileID: 10))
    }

    /// An audiobook the catalog has as one file, served as a zip, gained
    /// Tracks since the last sync: it isn't kept, and says the catalog is
    /// out of date.
    func testAZipOfTracksIsntKeptForAFileOfOne() throws {
        try apply(ids: [101], sizes: [3], cursor: 3)
        try session.store.queueDownloads([10])
        XCTAssertThrowsError(try copies.publish(fileID: 10, from: transferred("zip"), mimeType: "application/zip")) { error in
            XCTAssertTrue(DownloadRules.catalogStale(TransferKey(fileID: 10), error))
        }
        XCTAssertNil(session.downloads.localFile(fileID: 10))
        XCTAssertNotNil(try copies.publish(fileID: 10, from: transferred("mp3"), mimeType: "audio/mpeg"))
    }

    /// A File whose Tracks changed downloads again, keeping the Tracks that
    /// didn't change, and its old copy plays until the new one is in place.
    func testAReplacedDownloadKeepsTheTracksThatDidntChange() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
        try publish(2, "bb")
        XCTAssertEqual(try publish(3, "ccc"), .placed)

        try apply(ids: [101, 102, 104], sizes: [1, 2, 4], cursor: 3)
        XCTAssertEqual(try session.store.requeueReplaced(), [10])
        XCTAssertNotNil(session.downloads.localFile(fileID: 10), "the old copy plays meanwhile")
        XCTAssertEqual(try missing(), [104], "only the Track that changed downloads")
        XCTAssertEqual(try publish(3, "dddd"), .placed)

        let folder = try XCTUnwrap(session.downloads.localFile(fileID: 10))
        XCTAssertEqual(TrackList.stored(in: folder).map(\.track.sizeBytes), [1, 2, 4])
        XCTAssertEqual(try String(contentsOf: TrackList.stored(in: folder)[0].url, encoding: .utf8), "a")
    }

    /// A Download of several Tracks still on its way when its File became
    /// one file is of that file, which a sync doesn't replace again.
    func testAQueuedFolderThatBecameOneFileKeepsTheFilesTracks() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
        try apply(ids: [105], sizes: [3], cursor: 3)
        XCTAssertEqual(try copies.next(fileID: 10), .whole)
        XCTAssertNotNil(try copies.publish(fileID: 10, from: transferred("xyz"), mimeType: "audio/mpeg"))
        XCTAssertEqual(try session.store.pool.read(CatalogStore.replacedDownloads), [])
    }

    /// A File that requires something this version doesn't know (ADR 0037)
    /// isn't downloaded, even when its Download was already on its way: no
    /// transfer starts for it, and what arrives isn't kept.
    func testADownloadStopsWhenItsFileRequiresSomethingUnknown() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
        try apply(ids: [101, 102, 103], cursor: 3, requires: #""something-new""#)
        XCTAssertEqual(try copies.next(fileID: 10), .nothing)
        XCTAssertEqual(try session.store.pool.read(CatalogStore.transferable), [], "no transfer starts for it")
        let arrived = try transferred("bb")
        XCTAssertEqual(try copies.publishTrack(fileID: 10, name: name(2, size: 2), from: arrived), .nothing)
        XCTAssertTrue(FileManager.default.fileExists(atPath: arrived.path), "a Track that arrives meanwhile isn't kept")
        XCTAssertNil(session.downloads.localFile(fileID: 10))

        try apply(ids: [101], sizes: [3], cursor: 4, requires: #""something-new""#)
        XCTAssertNil(try copies.publish(fileID: 10, from: transferred("abc"), mimeType: "audio/mpeg"))
    }

    /// A finished Download of several Tracks that lost one, or holds one
    /// cut short, would play the rest closed up, every time after it wrong:
    /// it downloads again, only what's gone.
    func testADownloadMissingATrackIsIncomplete() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
        try publish(2, "bb")
        XCTAssertEqual(try publish(3, "ccc"), .placed)
        XCTAssertEqual(try copies.incomplete(), [])

        let stored = TrackList.stored(in: copies.location(fileID: 10, fileType: "mp3")).map(\.url)
        try Data("c".utf8).write(to: stored[2])
        XCTAssertEqual(try copies.incomplete(), [10], "a Track cut short")
        try FileManager.default.removeItem(at: stored[1])
        XCTAssertEqual(try copies.incomplete(), [10], "a Track gone")

        try session.store.requeueDownloads([10])
        XCTAssertEqual(try missing(), [102, 103], "the Tracks still whole are kept")
        XCTAssertEqual(try String(contentsOf: stored[0], encoding: .utf8), "a")
    }

    func testRemovingADownloadDeletesItsTracks() throws {
        try session.store.queueDownloads([10])
        try publish(1, "a")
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
