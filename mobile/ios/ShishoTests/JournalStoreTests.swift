import GRDB
import ShishoAPI
import XCTest
@testable import Shisho

/// The journal of changes made on the device (ADR 0024) and the user's own
/// records from the feed, in one account's database.
final class JournalStoreTests: XCTestCase {
    private var store: CatalogStore!
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUpWithError() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        try store.apply(harbor())
    }

    private func harbor(duration: Int? = 600, cursor: Int = 2) throws -> Shishoapp.FeedResponse {
        try page("""
        {"entries":[{"kind":"library","id":1,"library_id":1,"library":{"id":1,"name":"Audio","cover_aspect_ratio":"audiobook"}},
         {"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
          "created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[{"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,
          "audiobook_duration_seconds":\(duration.map(String.init) ?? "null"),"chapters":[{"id":10,"title":"One","start_timestamp_ms":0},
          {"id":12,"parent_id":11,"title":"Two, part one","start_timestamp_ms":300000},{"id":11,"title":"Two","start_timestamp_ms":300000}]}]}}],
         "cursor":\(cursor)}
        """)
    }

    private func percentage(in table: String) throws -> Double? {
        try store.pool.read { try Double.fetchOne($0, sql: "SELECT percentage FROM \(table) WHERE file_id = 5") }
    }

    /// A File whose length changes, as when a Scan adds a Track, keeps its
    /// places' seconds and shows them as a share of the new length, as the
    /// server rescales its own (MergeAudioFiles): the cover's percent agrees
    /// with the Listen card's.
    func testAFileThatGrowsShowsItsPlacesByTheNewLength() throws {
        try store.apply(page("""
        {"entries":[{"kind":"read_through","id":3,"read_through":{"id":3,"book_id":1,"begin_day":"2026-05-01","outcome":"underway","paused":false}},
         {"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":300,"percentage":0.5,
          "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}}],"cursor":3}
        """))
        XCTAssertEqual(try store.books(libraryID: nil).first?.progress, 0.5)
        try store.recordPosition(fileID: 5, seconds: 300, percentage: 0.5, at: now, atEnd: false, sitting: nil)

        try store.apply(harbor(duration: 1200, cursor: 4))
        XCTAssertEqual(try store.books(libraryID: nil).first?.progress, 0.25, "this device's place")
        XCTAssertEqual(try percentage(in: "local_positions"), 0.25)
        XCTAssertEqual(try percentage(in: "reading_positions"), 0.25, "the server's, which may come before its own rescaled one")

        // The server's place rescaled for a longer File, arriving before
        // the File, stays as the server put it, even given only as a
        // percentage.
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"percentage":0.125,
          "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}}],"cursor":5}
        """))
        try store.apply(harbor(duration: 2400, cursor: 6))
        XCTAssertEqual(try percentage(in: "reading_positions"), 0.125)

        // The same length again changes nothing, as a place at the very end
        // stays finished.
        try store.recordPosition(fileID: 5, seconds: 2399.5, percentage: 1, at: now.addingTimeInterval(1), atEnd: true, sitting: nil)
        try store.apply(harbor(duration: 2400, cursor: 7))
        XCTAssertEqual(try percentage(in: "local_positions"), 1)
    }

    /// A File whose length a Scan didn't record shows its places by its
    /// length once one does, as the server works out its own then.
    func testAFileWhoseLengthBecomesKnownShowsItsPlacesByIt() throws {
        store = try temporaryStore()
        try store.startOverIfNeeded()
        try store.apply(harbor(duration: nil))
        try store.recordPosition(fileID: 5, seconds: 300, percentage: 0, at: now, atEnd: false, sitting: nil)
        try store.apply(harbor(duration: 1200, cursor: 3))
        XCTAssertEqual(try percentage(in: "local_positions"), 0.25)
    }

    /// A File that comes back with a new length, as after a server's app
    /// protocol left it out for a while, shows the places kept here by it.
    func testAFileThatComesBackShowsItsPlacesByItsLength() throws {
        try store.recordPosition(fileID: 5, seconds: 300, percentage: 0.5, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights",
         "sort_title":"Harbor Lights","created_at":"2026-01-01T00:00:00Z","cover_version":"1-1","files":[]}}],"cursor":3}
        """))
        try store.apply(harbor(duration: 1200, cursor: 4))
        XCTAssertEqual(try percentage(in: "local_positions"), 0.25)
    }

    /// A place saved by a player still holding the length it opened with,
    /// which a Scan has just changed, is a share of the length the catalog
    /// has, here and in its event. One at the end stays at the end.
    func testAPlaceIsAShareOfTheCatalogsLength() throws {
        try store.apply(harbor(duration: 1200, cursor: 3))
        try store.recordPosition(fileID: 5, seconds: 300, percentage: 0.5, at: now, atEnd: false, sitting: nil)
        XCTAssertEqual(try percentage(in: "local_positions"), 0.25)
        XCTAssertEqual(try payload(XCTUnwrap(journal().last))["percentage"] as? Double, 0.25, "its event")

        try store.recordPosition(fileID: 5, seconds: 1199, percentage: 1, at: now.addingTimeInterval(1), atEnd: true, sitting: nil)
        XCTAssertEqual(try percentage(in: "local_positions"), 1)
    }

    private func page(_ json: String) throws -> Shishoapp.FeedResponse {
        try makeShishoDecoder().decode(Shishoapp.FeedResponse.self, from: Data(json.utf8))
    }

    private func journal() throws -> [Row] {
        try store.pool.read { try Row.fetchAll($0, sql: "SELECT type, payload, held_for FROM journal ORDER BY seq") }
    }

    private func payload(_ row: Row) throws -> [String: Any] {
        try XCTUnwrap(JSONSerialization.jsonObject(with: row["payload"] as Data) as? [String: Any])
    }

    func testTheFeedCarriesChaptersPositionsAndReadThroughs() throws {
        let file = try XCTUnwrap(store.pool.read { try CatalogStore.listeningFile($0, fileID: 5) })
        XCTAssertEqual(file.duration, 600)
        XCTAssertEqual(file.chapters, [AudioChapter(title: "One", start: 0), AudioChapter(title: "Two", start: 300)])

        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":120,"percentage":0.2,
          "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader","device_id":null}},
         {"kind":"read_through","id":3,"read_through":{"id":3,"book_id":1,"begin_day":"2026-05-01","outcome":"underway","paused":false}}],
         "cursor":4}
        """))
        let place = try XCTUnwrap(store.pool.read { try CatalogStore.serverPlace($0, fileID: 5) })
        XCTAssertEqual(place.seconds, 120)
        XCTAssertEqual(place.source, "web_reader")
        let progress = try XCTUnwrap(store.pool.read { try CatalogStore.listenProgress($0, bookID: 1, ownDeviceID: "me") })
        XCTAssertEqual(progress.seconds, 120)
        XCTAssertTrue(progress.underway)

        try store.apply(page(#"{"entries":[{"kind":"reading_position","id":5,"deleted":true},{"kind":"read_through","id":3,"deleted":true}],"cursor":6}"#))
        XCTAssertNil(try store.pool.read { try CatalogStore.serverPlace($0, fileID: 5) })
        XCTAssertFalse(try XCTUnwrap(store.pool.read { try CatalogStore.listenProgress($0, bookID: 1, ownDeviceID: "me") }).underway)
    }

    /// Moves of one sitting replace each other until sent; reaching the end
    /// is always sent, and so is every session.
    func testMovesOfOneSittingReplaceEachOther() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 5, at: now, percentage: 0)
        try store.recordPosition(fileID: 5, seconds: 5, percentage: 0.01, at: now.addingTimeInterval(5), atEnd: false, sitting: sitting)
        try store.recordPosition(fileID: 5, seconds: 10, percentage: 0.02, at: now.addingTimeInterval(10), atEnd: false, sitting: sitting)
        try store.recordPosition(fileID: 5, seconds: 600, percentage: 1, at: now.addingTimeInterval(20), atEnd: true, sitting: sitting)
        try store.saveSitting(nil, recording: FinishedSession(sittingID: "sit-1", fileID: 5, startedAt: now, endedAt: now.addingTimeInterval(20),
                                                              startPercentage: 0, endPercentage: 1, duration: 20))

        let rows = try journal()
        XCTAssertEqual(rows.map { $0["type"] as String }, ["reading_position", "reading_position", "reading_session"])
        let first = try payload(rows[0])
        XCTAssertEqual(first["seconds"] as? Double, 10)
        XCTAssertEqual(first["listened_seconds"] as? Double, 10)
        XCTAssertNotNil(first["listening_since"])
        XCTAssertEqual(try payload(rows[1])["at_end"] as? Bool, true)
        XCTAssertEqual(try payload(rows[2])["duration"] as? Int, 20)
        XCTAssertEqual(try payload(rows[2])["session_id"] as? String, "sit-1")

        let local = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) })
        XCTAssertEqual(local.seconds, 600)
        XCTAssertTrue(local.pending)
    }

    /// The server's answer: taken in and repeated events are done, refused
    /// ones are dropped with a note, and ones it didn't understand wait until
    /// its capabilities change.
    func testApplyingTheServersResults() throws {
        for seconds in [5.0, 10.0, 15.0, 20.0] {
            // No sitting, a different one each time, so none replace another.
            try store.recordPosition(fileID: 5, seconds: seconds, percentage: 0.1, at: now, atEnd: true, sitting: nil)
        }
        let sent = try store.pendingJournal(capabilities: "", limit: 10)
        XCTAssertEqual(sent.count, 4)
        let results = zip(sent, ["accepted", "duplicate", "refused", "not_understood"]).map { row, result in
            Shishoapp.JournalResult(id: row.eventID, result: Shishoapp.JournalResultKind(rawValue: result),
                                    reason: result == "refused" ? "The File was deleted." : "")
        }
        try store.applyJournalResults(results, sent: sent, capabilities: "")

        XCTAssertEqual(try journal().count, 1)
        XCTAssertTrue(try store.pendingJournal(capabilities: "", limit: 10).isEmpty)
        XCTAssertEqual(try store.pendingJournal(capabilities: "highlights", limit: 10).map(\.eventID), [sent[3].eventID])
        let notes = try store.pool.read(CatalogStore.journalNotes)
        XCTAssertEqual(notes.map(\.reason), ["The File was deleted."])
        try store.dismissJournalNotes()
        XCTAssertTrue(try store.pool.read(CatalogStore.journalNotes).isEmpty)
    }

    /// The server's place when the device first moved since its last sync is
    /// kept, so a later move elsewhere can be told from one before.
    func testTheBaseIsTheServersPlaceWhenTheDeviceFirstMoved() throws {
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":120,"percentage":0.2,
          "occurred_at":"2026-05-01T10:00:00Z","source":"web_reader"}}],"cursor":4}
        """))
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2026-05-02T10:00:00Z","source":"web_reader"}}],"cursor":6}
        """))
        try store.recordPosition(fileID: 5, seconds: 40, percentage: 0.06, at: now.addingTimeInterval(10), atEnd: false, sitting: nil)

        let choice = try store.pool.read { db in
            PlaceRules.open(local: try CatalogStore.localPlace(db, fileID: 5), server: try CatalogStore.serverPlace(db, fileID: 5), ownDeviceID: "me")
        }
        XCTAssertEqual(choice.start, 40)
        XCTAssertEqual(choice.offer?.seconds, 400)
    }

    /// Another device's place that arrives while this one has moves to send
    /// is kept as an offer, since sending them may replace it on the server,
    /// until the user picks.
    func testAnotherDevicesPlaceIsKeptAsAnOfferUntilResolved() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2026-05-02T10:00:00Z","source":"web_reader"}}],"cursor":4}
        """), ownDeviceID: "me")
        // This device's move reached the server, and replaced the web's.
        try store.applyJournalResults(try store.pendingJournal(capabilities: "", limit: 10).map {
            Shishoapp.JournalResult(id: $0.eventID, result: .accepted)
        }, sent: try store.pendingJournal(capabilities: "", limit: 10), capabilities: "")
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":30,"percentage":0.05,
          "occurred_at":"2027-01-15T08:00:00Z","source":"shisho_app","device_id":"me"}}],"cursor":6}
        """), ownDeviceID: "me")

        let choice = try store.pool.read { db in
            PlaceRules.open(local: try CatalogStore.localPlace(db, fileID: 5), server: try CatalogStore.serverPlace(db, fileID: 5), ownDeviceID: "me")
        }
        XCTAssertEqual(choice.start, 30)
        XCTAssertEqual(choice.offer?.seconds, 400)
        try store.resolveOffer(fileID: 5)
        XCTAssertNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
    }

    /// A place cleared on the server, as by starting over on the web, isn't
    /// offered again from the copy kept while this device had moves to send.
    /// Those moves stay this device's place.
    func testAResetDropsAnOfferKeptFromTheServersPlace() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2026-05-02T10:00:00Z","source":"web_reader"}}],"cursor":4}
        """), ownDeviceID: "me")
        XCTAssertNotNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)

        try store.apply(page(#"{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":6}"#), ownDeviceID: "me")

        let local = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) })
        XCTAssertNil(local.offer)
        XCTAssertEqual(local.seconds, 30)
        XCTAssertTrue(local.pending)
    }

    /// A place from a Device names it, and an offer kept from it keeps the
    /// name, so the banner can say where the place came from.
    func testAnotherDevicesPlaceKeepsItsName() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2030-05-02T10:00:00Z","source":"kobo","device_id":"kobo-1","device_name":"Robin's Kobo"}}],"cursor":4}
        """), ownDeviceID: "me")

        let server = try XCTUnwrap(store.pool.read { try CatalogStore.serverPlace($0, fileID: 5) })
        XCTAssertEqual(server.deviceName, "Robin's Kobo")
        let offer = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
        XCTAssertEqual(offer.deviceName, "Robin's Kobo")

        // The Device was deleted: its place stays, with no name.
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2030-05-02T10:00:00Z","source":"kobo","device_id":null,"device_name":null}}],"cursor":6}
        """), ownDeviceID: "me")
        XCTAssertNil(try XCTUnwrap(store.pool.read { try CatalogStore.serverPlace($0, fileID: 5) }).deviceName)
        XCTAssertNil(try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer).deviceName)

        try store.resolveOffer(fileID: 5)
        XCTAssertNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
    }

    /// A renamed Device sends its place again, the same move: an offer kept
    /// from it takes the new name.
    func testAKeptOfferTakesARenamedDevicesName() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        for (name, cursor) in [("Robin's Kobo", 4), ("Study Kobo", 6)] {
            try store.apply(page("""
            {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
              "occurred_at":"2030-05-02T10:00:00Z","source":"kobo","device_id":"kobo-1","device_name":"\(name)"}}],"cursor":\(cursor)}
            """), ownDeviceID: "me")
        }
        let offer = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
        XCTAssertEqual(offer.deviceName, "Study Kobo")
        XCTAssertEqual(offer.percentage, 0.6)
    }

    /// A KOReader place an older server sent without a CFI comes again with
    /// one: an offer kept from it takes the CFI, so going there opens at
    /// that reader's spot rather than its percentage.
    func testAKeptOfferTakesTheCFIItsMoveComesWithAgain() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        for (cfi, cursor) in [("null", 4), (#""epubcfi(/6/4!/4/2/1:7)""#, 6)] {
            try store.apply(page("""
            {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"cfi":\(cfi),"percentage":0.6,
              "occurred_at":"2030-05-02T10:00:00Z","source":"koreader","device_id":"kobo-1","device_name":"Kobo"}}],"cursor":\(cursor)}
            """), ownDeviceID: "me")
        }
        let offer = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
        XCTAssertEqual(offer.cfi, "epubcfi(/6/4!/4/2/1:7)")
        XCTAssertEqual(offer.percentage, 0.6)
    }

    /// Another Device's move at the same moment is a different move: the
    /// offer kept stays the first, with its own Device's name.
    func testAMoveAtTheSameMomentFromAnotherDeviceKeepsTheOffersName() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2030-05-02T10:00:00Z","source":"kobo","device_id":"kobo-1","device_name":"Kobo One"}}],"cursor":4}
        """), ownDeviceID: "me")
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":800,"percentage":0.8,
          "occurred_at":"2030-05-02T10:00:00Z","source":"kobo","device_id":"kobo-2","device_name":"Kobo Two"}}],"cursor":6}
        """), ownDeviceID: "me")
        let offer = try XCTUnwrap(store.pool.read { try CatalogStore.localPlace($0, fileID: 5) }?.offer)
        XCTAssertEqual(offer.percentage, 0.6)
        XCTAssertEqual(offer.deviceName, "Kobo One")
    }

    /// Staying put dismisses the offer for good: the next open doesn't jump
    /// to the place the user just declined, even though it's still the
    /// server's newest.
    func testStayingPutIsRemembered() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        try store.apply(page("""
        {"entries":[{"kind":"reading_position","id":5,"reading_position":{"file_id":5,"seconds":400,"percentage":0.6,
          "occurred_at":"2030-05-02T10:00:00Z","source":"web_reader"}}],"cursor":4}
        """), ownDeviceID: "me")
        let sent = try store.pendingJournal(capabilities: "", limit: 10)
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted) }, sent: sent, capabilities: "")
        try store.resolveOffer(fileID: 5)

        let choice = try store.pool.read { db in
            PlaceRules.open(local: try CatalogStore.localPlace(db, fileID: 5), server: try CatalogStore.serverPlace(db, fileID: 5), ownDeviceID: "me")
        }
        XCTAssertEqual(choice, PlaceRules.Choice(start: 30, offer: nil))
    }

    /// The server resetting the place, as reading again on the web does,
    /// resets this device's synced place too, but not moves still to send.
    func testAResetPlaceIsForgottenUnlessMovesWait() throws {
        try store.recordPosition(fileID: 5, seconds: 30, percentage: 0.05, at: now, atEnd: false, sitting: nil)
        let reset = try page(#"{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":4}"#)
        try store.apply(reset)
        XCTAssertNotNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 5) })

        let sent = try store.pendingJournal(capabilities: "", limit: 10)
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted) }, sent: sent, capabilities: "")
        try store.apply(try page(#"{"entries":[{"kind":"reading_position","id":5,"deleted":true}],"cursor":6}"#))
        XCTAssertNil(try store.pool.read { try CatalogStore.localPlace($0, fileID: 5) })
    }

    /// Each pause queues the sitting's session so far; one not yet sent is
    /// replaced by the next, and the sitting stays open beside it.
    func testSnapshotsOfASittingReplaceEachOtherUntilSent() throws {
        var (sitting, _) = ListeningRules.play(nil, fileID: 5, at: now, percentage: 0)
        sitting = ListeningRules.pause(sitting, at: now.addingTimeInterval(60), percentage: 0.1)
        try store.saveSitting(sitting, recording: ListeningRules.finish(sitting))
        (sitting, _) = ListeningRules.play(sitting, fileID: 5, at: now.addingTimeInterval(90), percentage: 0.1)
        sitting = ListeningRules.pause(sitting, at: now.addingTimeInterval(150), percentage: 0.2)
        try store.saveSitting(sitting, recording: ListeningRules.finish(sitting))

        let rows = try journal()
        XCTAssertEqual(rows.count, 1)
        let snapshot = try payload(rows[0])
        XCTAssertEqual(snapshot["session_id"] as? String, sitting.id)
        XCTAssertEqual(snapshot["duration"] as? Int, 120)
        XCTAssertEqual(try store.openSitting(), sitting)

        // Once sent, the next snapshot is queued anew.
        let sent = try store.pendingJournal(capabilities: "", limit: 10)
        try store.applyJournalResults(sent.map { Shishoapp.JournalResult(id: $0.eventID, result: .accepted) }, sent: sent, capabilities: "")
        try store.saveSitting(nil, recording: ListeningRules.finish(sitting))
        XCTAssertEqual(try journal().count, 1)
    }

    /// Each File keeps its own cover and narrators, and with two
    /// audiobooks the Listen button plays the one listened to last.
    func testABookWithTwoAudiobooks() throws {
        try store.apply(page("""
        {"entries":[{"kind":"book","id":1,"library_id":1,"book":{"id":1,"library_id":1,"title":"Harbor Lights","sort_title":"Harbor Lights",
          "created_at":"2026-01-01T00:00:00Z","cover_version":"9-1","files":[
          {"id":9,"file_type":"epub","file_role":"main","size_bytes":10,"cover_version":"9-1"},
          {"id":5,"file_type":"m4b","file_role":"main","size_bytes":10,"display_name":"Unabridged","audiobook_duration_seconds":600,
           "cover_version":"5-2","narrators":[{"person_id":1,"name":"Ann Reader"},{"person_id":2,"name":"Ned Narrator"}]},
          {"id":6,"file_type":"m4b","file_role":"main","size_bytes":10,"display_name":"Abridged","audiobook_duration_seconds":300,
           "cover_version":"","narrators":[{"person_id":2,"name":"Ned Narrator"}]}]}}],"cursor":4}
        """))
        let detail = try XCTUnwrap(store.book(id: 1))
        XCTAssertEqual(detail.files.map(\.coverVersion), ["9-1", "5-2", ""])
        XCTAssertEqual(detail.files[1].narrators, ["Ann Reader", "Ned Narrator"])
        let unabridged = try XCTUnwrap(store.pool.read { try CatalogStore.listeningFile($0, fileID: 5) })
        XCTAssertEqual(unabridged.coverVersion, "5-2")
        XCTAssertEqual(unabridged.narrators, ["Ann Reader", "Ned Narrator"])

        var progress = try XCTUnwrap(store.pool.read { try CatalogStore.listenProgress($0, bookID: 1, ownDeviceID: "me") })
        XCTAssertEqual(progress.fileID, 5, "the first audiobook, before any listening")
        XCTAssertEqual(progress.audiobookCount, 2)
        try store.recordPosition(fileID: 6, seconds: 30, percentage: 0.1, at: now, atEnd: false, sitting: nil)
        progress = try XCTUnwrap(store.pool.read { try CatalogStore.listenProgress($0, bookID: 1, ownDeviceID: "me") })
        XCTAssertEqual(progress.fileID, 6)
        XCTAssertEqual(progress.fileName, "Abridged")
    }

    func testTheOpenSittingIsKept() throws {
        let (sitting, _) = ListeningRules.play(nil, fileID: 5, at: now, percentage: 0)
        try store.saveSitting(sitting)
        XCTAssertEqual(try store.openSitting(), sitting)
        try store.saveSitting(nil)
        XCTAssertNil(try store.openSitting())
    }
}

final class DiagnosticsTests: XCTestCase {
    func testExportRemovesAddressesAndCredentials() {
        let text = """
        sync failed: unreachable("Could not connect to https://books.example.com/mobile/changes")
        GET http://192.168.1.20:3789/mobile/files/5/stream Authorization: Bearer abc.def-123
        server books.example.com said no; fe80::1:2:3:4 too, and fd12:3456::1 at 1:02:05
        file 12: couldn't play
        """
        let redacted = Diagnostics.redact(text, servers: [URL(string: "https://books.example.com")!])
        XCTAssertFalse(redacted.contains("books.example.com"))
        XCTAssertFalse(redacted.contains("192.168"))
        XCTAssertFalse(redacted.contains("abc.def"))
        XCTAssertFalse(redacted.contains("fe80"))
        XCTAssertFalse(redacted.contains("fd12"))
        XCTAssertTrue(redacted.contains("at 1:02:05"))
        XCTAssertTrue(redacted.contains("file 12: couldn't play"))
        XCTAssertTrue(redacted.contains("<server>"))
    }

    func testTheLogIsKeptAndNamesIDs() async throws {
        let diagnostics = try Diagnostics(folder: temporaryFolder())
        await diagnostics.log(.player, "file 12: couldn't play")
        await diagnostics.log(.sync, "book 3 moved")
        let ids = await diagnostics.mentionedIDs()
        XCTAssertEqual(ids.files, [12])
        XCTAssertEqual(ids.books, [3])
        let export = await diagnostics.export(accounts: [], servers: [], titles: ["file 12": "Harbor Lights"], device: "iPhone", system: "iOS 26")
        XCTAssertTrue(export.contains("[player] file 12: couldn't play"))
        XCTAssertTrue(export.contains("file 12: Harbor Lights"))
    }

    func testAJournalAnswerWithoutResultsKeepsTheBatch() {
        XCTAssertThrowsError(try APIClient.journalResponse(Data(#"{"items":[]}"#.utf8), sent: 2))
        XCTAssertThrowsError(try APIClient.journalResponse(Data(#"{"results":[{"id":"a","result":"accepted"}]}"#.utf8), sent: 2))
        XCTAssertNoThrow(try APIClient.journalResponse(Data(#"{"results":[{"id":"a","result":"accepted"}]}"#.utf8), sent: 1))
    }
}
