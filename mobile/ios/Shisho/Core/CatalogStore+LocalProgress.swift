import GRDB

extension CatalogStore {
    /// This device's place in each File to the whole percent covers and
    /// lists show, kept by triggers on local_positions. The player saves its
    /// place every few seconds; a list that reads local_progress instead of
    /// local_positions runs again only when the percent it shows changes.
    /// A File's row goes while another device's newer place is where it
    /// opens (`dropOutdatedProgress`), and comes back when it's read here
    /// or the user stays here instead (`resolveOffer`).
    static func createLocalProgress(_ db: Database) throws {
        try db.create(table: "local_progress") { t in
            t.primaryKey("file_id", .integer)
            t.column("percentage", .double).notNull()
        }
        try db.execute(sql: """
            -- Each trigger deletes, then inserts: an OR REPLACE in a trigger
            -- yields to the conflict clause of the statement that fired it.

            CREATE TRIGGER local_progress_insert AFTER INSERT ON local_positions BEGIN
                DELETE FROM local_progress WHERE file_id = new.file_id;
                INSERT INTO local_progress (file_id, percentage) VALUES (new.file_id, ROUND(new.percentage, 2));
            END;

            -- Only a change in the whole percent writes, so a move within
            -- one percent tells no one.
            CREATE TRIGGER local_progress_update AFTER UPDATE OF percentage ON local_positions
            WHEN ROUND(new.percentage, 2) IS NOT (SELECT percentage FROM local_progress WHERE file_id = new.file_id)
            BEGIN
                DELETE FROM local_progress WHERE file_id = new.file_id;
                INSERT INTO local_progress (file_id, percentage) VALUES (new.file_id, ROUND(new.percentage, 2));
            END;

            CREATE TRIGGER local_progress_delete AFTER DELETE ON local_positions BEGIN
                DELETE FROM local_progress WHERE file_id = old.file_id;
            END;
            """)
    }

    /// A File's length changed to now, as when a Scan adds or takes away a
    /// Track: its places here and the server's place copied here show their
    /// seconds as a share of the new length, as the server rescales its own
    /// (MergeAudioFiles in pkg/reading), so covers and lists agree with the
    /// Listen card, which works from seconds. The server sends its rescaled
    /// place too, which may come first: a share of seconds comes out the
    /// same either way, so a place given only as a percentage waits for the
    /// server's. The triggers keep local_progress.
    static func rescalePlaces(fileID: Int, to now: Double, in db: Database) throws {
        try db.execute(
            sql: """
            UPDATE local_positions SET
                percentage = MIN(1, seconds / ?),
                offer_percentage = CASE WHEN offer_seconds IS NOT NULL THEN MIN(1, offer_seconds / ?) ELSE offer_percentage END
            WHERE file_id = ?
            """,
            arguments: [now, now, fileID]
        )
        try db.execute(
            sql: "UPDATE reading_positions SET percentage = MIN(1, seconds / ?) WHERE file_id = ? AND seconds IS NOT NULL",
            arguments: [now, fileID]
        )
    }
}
