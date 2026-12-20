package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.JournalEventType

// This device's place in each File to the whole percent covers and lists
// show (the local_progress table). iOS keeps it with triggers on
// local_positions; here each write to local_positions keeps it itself, since
// the Database's observation sees only the tables a statement names. Each
// helper checks first and writes only on a difference: a statement run counts
// as a change, and lists reading local_progress run again on every change.

/**
 * After a write of fileId's place: its row follows the place to two decimal
 * places, and comes back when dropOutdatedProgress had taken it.
 */
internal fun keepLocalProgress(db: Db, fileId: Long) {
    val place = db.first(
        "SELECT ROUND(l.percentage, 2), lp.percentage FROM local_positions l LEFT JOIN local_progress lp ON lp.file_id = l.file_id WHERE l.file_id = ?",
        fileId,
    ) { it.double(0) to it.doubleOrNull(1) } ?: return dropLocalProgressWithoutPlace(db, fileId)
    if (place.first == place.second) return
    db.execute("INSERT OR REPLACE INTO local_progress (file_id, percentage) VALUES (?, ?)", fileId, place.first)
}

/** Drops the rows of Files whose place here went: fileId's, or every File's. */
internal fun dropLocalProgressWithoutPlace(db: Db, fileId: Long? = null) {
    val gone = if (fileId != null) {
        db.longs("SELECT file_id FROM local_progress WHERE file_id = ? AND file_id NOT IN (SELECT file_id FROM local_positions)", fileId)
    } else {
        db.longs("SELECT file_id FROM local_progress WHERE file_id NOT IN (SELECT file_id FROM local_positions)")
    }
    if (gone.isNotEmpty()) db.execute("DELETE FROM local_progress WHERE file_id IN (${idList(gone)})")
}

/**
 * This device's place in fileId is the one shown again, as when the user
 * stays here instead of going to another device's place.
 */
internal fun restoreLocalProgress(db: Db, fileId: Long) {
    val missing = db.first(
        "SELECT EXISTS (SELECT 1 FROM local_positions WHERE file_id = ?) AND NOT EXISTS (SELECT 1 FROM local_progress WHERE file_id = ?)",
        fileId, fileId,
    ) { it.long(0) != 0L } ?: false
    if (!missing) return
    db.execute(
        "INSERT INTO local_progress (file_id, percentage) SELECT file_id, ROUND(percentage, 2) FROM local_positions WHERE file_id = ?",
        fileId,
    )
}

/**
 * Another device's place, newer than the one this device last moved from,
 * is where a File opens when nothing here is waiting to be sent or offered
 * instead (PlaceRules). This device's place then stops being the one covers
 * and lists show, so they show the server's, as the Book page's cards do;
 * reading here again, or staying here when it's offered, shows this
 * device's again. Run after each feed page for every File, so a place a
 * device already had when it updated catches up too.
 */
internal fun dropOutdatedProgress(db: Db, ownDeviceId: String) {
    if (ownDeviceId.isEmpty()) return
    val outdated = db.longs(
        """
        SELECT lp.file_id FROM local_progress lp JOIN local_positions l ON l.file_id = lp.file_id
        JOIN reading_positions p ON p.file_id = l.file_id
        WHERE l.offer_seconds IS NULL AND p.device_id IS NOT ?
            AND p.occurred_at > COALESCE(l.base_occurred_at, 0)
            AND NOT EXISTS (SELECT 1 FROM journal j WHERE j.type = ? AND j.file_id = l.file_id AND j.held_for IS NULL)
        """,
        ownDeviceId, JournalEventType.ReadingPosition.raw,
    )
    if (outdated.isNotEmpty()) db.execute("DELETE FROM local_progress WHERE file_id IN (${idList(outdated)})")
}

/**
 * A File's length changed, from was to now, as when a Scan adds or takes
 * away a Track: its places here and the server's place copied here show
 * their seconds as a share of the new length, as the server rescales its own
 * (MergeAudioFiles in pkg/reading), so covers and lists agree with the
 * Listen card, which works from seconds. A place given only as a
 * percentage is scaled by the old length over the new.
 */
internal fun rescalePlaces(db: Db, fileId: Long, was: Double, now: Double) {
    val scale = was / now
    db.execute(
        """
        UPDATE local_positions SET
            percentage = MIN(1, seconds / ?),
            offer_percentage = CASE WHEN offer_seconds IS NOT NULL THEN MIN(1, offer_seconds / ?) ELSE offer_percentage END
        WHERE file_id = ?
        """,
        now, now, fileId,
    )
    db.execute(
        "UPDATE reading_positions SET percentage = CASE WHEN seconds IS NOT NULL THEN MIN(1, seconds / ?) ELSE MIN(1, percentage * ?) END WHERE file_id = ?",
        now, scale, fileId,
    )
    keepLocalProgress(db, fileId)
}
