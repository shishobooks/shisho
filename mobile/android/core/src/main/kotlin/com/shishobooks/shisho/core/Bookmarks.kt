package com.shishobooks.shisho.core

import com.shishobooks.shisho.api.shishoapp.FeedBookmark
import com.shishobooks.shisho.api.shishoapp.JournalBookmarkCreatePayload
import com.shishobooks.shisho.api.shishoapp.JournalBookmarkNotePayload
import com.shishobooks.shisho.api.shishoapp.JournalBookmarkRef
import com.shishobooks.shisho.api.shishoapp.JournalEventType
import java.util.UUID

/**
 * A moment in an audiobook File the user marked to come back to, with an
 * optional note (see "Bookmark" in CONTEXT.md).
 */
data class Bookmark(
    /** The id this installation made it under, or "server-<id>" for one made on the web or another installation. */
    val id: String,
    /** The server's id, once the feed brought it. */
    val serverId: Long?,
    /** The id an installation made it under, which its journal events name it by until the server's id is known. */
    val localId: String?,
    val fileId: Long,
    val seconds: Double,
    val note: String?,
    /** When it was made, in seconds since 1970. */
    val createdAt: Double,
)

/**
 * Bookmarks, from the feed and made on the device. A Bookmark's journal
 * events name it, so deleting one not yet sent drops them, and a note
 * edited here shows until its edit is sent.
 */
internal fun createBookmarks(db: Db) {
    db.run(
        """
        CREATE TABLE bookmarks (
            -- The id this installation made it under, or "server-<id>" for
            -- one made elsewhere.
            id TEXT PRIMARY KEY,
            server_id INTEGER UNIQUE,
            local_id TEXT,
            file_id INTEGER NOT NULL,
            seconds REAL NOT NULL,
            -- The server's note, and one edited here, shown while its edit
            -- waits in the journal.
            note TEXT,
            local_note TEXT,
            created_at REAL NOT NULL,
            -- Deleted here, until the server's delete arrives.
            deleted INTEGER NOT NULL DEFAULT 0,
            generation INTEGER NOT NULL
        )
        """,
    )
    db.run("CREATE INDEX bookmarks_by_file ON bookmarks (file_id)")
}

/**
 * A Bookmark's columns as shown: its note is the one edited here while that
 * edit waits to be sent, and the server's otherwise.
 */
private const val SHOWN_COLUMNS = """
    b.id, b.server_id, b.local_id, b.file_id, b.seconds, b.created_at,
    CASE WHEN EXISTS (SELECT 1 FROM journal j WHERE j.bookmark_id = b.id AND j.type = 'bookmark_note')
        THEN b.local_note ELSE b.note END AS note
"""

private fun bookmarkFrom(row: Row) = Bookmark(
    id = row.string("id"), serverId = row.longOrNull("server_id"), localId = row.stringOrNull("local_id"), fileId = row.long("file_id"),
    seconds = row.double("seconds"), note = row.stringOrNull("note"), createdAt = row.double("created_at"),
)

/** The File's Bookmarks in time order, leaving out those deleted here. */
fun bookmarks(db: Db, fileId: Long): List<Bookmark> = db.query(
    "SELECT $SHOWN_COLUMNS FROM bookmarks b WHERE b.file_id = ? AND NOT b.deleted ORDER BY b.seconds, b.created_at", fileId, read = ::bookmarkFrom,
)

private fun bookmark(db: Db, id: String): Bookmark? = db.first("SELECT $SHOWN_COLUMNS FROM bookmarks b WHERE b.id = ?", id, read = ::bookmarkFrom)

/** A note as the server keeps it: trimmed, and none when blank. */
fun bookmarkNote(note: String?): String? = note?.trim()?.ifEmpty { null }

/**
 * How events name a Bookmark: by the id an installation made it under,
 * which works before the feed brings it and can never name another
 * Bookmark, or else by the server's id.
 */
private fun reference(bookmark: Bookmark): Pair<Long?, String?> =
    if (bookmark.localId != null) null to bookmark.localId else bookmark.serverId to null

/** Makes a Bookmark at seconds into fileId, and queues it for the server, in one transaction. */
suspend fun CatalogStore.addBookmark(fileId: Long, seconds: Double, note: String?, at: Double): Bookmark {
    val id = UUID.randomUUID().toString().lowercase()
    val trimmed = bookmarkNote(note)
    val payload = journalJson.encodeToString(
        JournalBookmarkCreatePayload.serializer(), JournalBookmarkCreatePayload(localId = id, fileId = fileId, seconds = seconds, note = trimmed),
    )
    return write { db ->
        val generation = syncState(db).generation
        db.execute(
            "INSERT INTO bookmarks (id, local_id, file_id, seconds, note, created_at, generation) VALUES (?, ?, ?, ?, ?, ?, ?)",
            id, id, fileId, seconds, trimmed, at, generation,
        )
        append(db, JournalEventType.BookmarkCreate, at, payload, fileId, null, bookmarkId = id)
        Bookmark(id, null, id, fileId, seconds, trimmed, at)
    }
}

/** Replaces the Bookmark's note, a blank one clearing it, and queues the edit. A later edit replaces one not yet sent. */
suspend fun CatalogStore.editBookmarkNote(id: String, note: String, at: Double) = write { db ->
    val bookmark = bookmark(db, id) ?: return@write
    val trimmed = bookmarkNote(note)
    val (serverId, localId) = reference(bookmark)
    val payload = journalJson.encodeToString(
        JournalBookmarkNotePayload.serializer(), JournalBookmarkNotePayload(bookmarkId = serverId, localId = localId, note = trimmed ?: ""),
    )
    db.execute("UPDATE bookmarks SET local_note = ? WHERE id = ?", trimmed, id)
    val key = "bookmark-note:$id"
    db.execute("DELETE FROM journal WHERE coalesce_key = ? AND held_for IS NULL", key)
    append(db, JournalEventType.BookmarkNote, at, payload, bookmark.fileId, key, bookmarkId = id)
}

/**
 * Deletes the Bookmark: it's hidden at once, and the delete is queued.
 * Changes not yet sent are dropped, since a delete wins over them. The
 * delete goes even when the create was still queued, since it may be in a
 * batch being sent; the server takes a delete of a Bookmark it never had as
 * done.
 */
suspend fun CatalogStore.deleteBookmark(id: String, at: Double) = write { db ->
    val bookmark = bookmark(db, id) ?: return@write
    db.execute("DELETE FROM journal WHERE bookmark_id = ?", id)
    val (serverId, localId) = reference(bookmark)
    val payload = journalJson.encodeToString(JournalBookmarkRef.serializer(), JournalBookmarkRef(bookmarkId = serverId, localId = localId))
    db.execute("UPDATE bookmarks SET deleted = 1 WHERE id = ?", id)
    append(db, JournalEventType.BookmarkDelete, at, payload, bookmark.fileId, null, bookmarkId = id)
}

// The feed and the journal

/**
 * Applies a Bookmark from the feed: the one this installation made under
 * its local id, or one made elsewhere. A delete waiting to go keeps it
 * hidden, and a note edited here shows until its edit is sent.
 */
internal fun upsertBookmark(db: Db, bookmark: FeedBookmark, generation: Long) {
    val createdAt = timestamp(bookmark.createdAt) ?: 0.0
    // One made in the app is known by its local id. A server id alone
    // matches only a Bookmark made on the web: after a restore from a
    // backup, the server can give an id to another Bookmark.
    val local = bookmark.localId
    val existing = if (local != null) {
        db.first("SELECT id FROM bookmarks WHERE local_id = ?", local) { it.string(0) }
    } else {
        db.first("SELECT id FROM bookmarks WHERE server_id = ? AND local_id IS NULL", bookmark.id) { it.string(0) }
    }
    // A Bookmark here that had the id before is another one. One made on the
    // web is gone from the server, and its changes waiting here name it by
    // that id, so they would change this one: they go with it. One made in
    // the app keeps its changes, which name it by its own id.
    db.execute(
        "DELETE FROM journal WHERE bookmark_id IN (SELECT id FROM bookmarks WHERE server_id = ? AND id IS NOT ? AND local_id IS NULL)",
        bookmark.id, existing,
    )
    db.execute("DELETE FROM bookmarks WHERE server_id = ? AND id IS NOT ? AND local_id IS NULL", bookmark.id, existing)
    db.execute("UPDATE bookmarks SET server_id = NULL WHERE server_id = ? AND id IS NOT ?", bookmark.id, existing)
    if (existing == null) {
        // The id it was made under, or one from the server's. A row from
        // before a restore can hold that one, so a new one then.
        var id = bookmark.localId ?: "server-${bookmark.id}"
        if (db.first("SELECT 1 FROM bookmarks WHERE id = ?", id) { true } == true) id = "server-${bookmark.id}-${UUID.randomUUID().toString().lowercase()}"
        db.execute(
            "INSERT INTO bookmarks (id, server_id, local_id, file_id, seconds, note, created_at, generation) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
            id, bookmark.id, bookmark.localId, bookmark.fileId, bookmark.seconds, bookmark.note, createdAt, generation,
        )
        return
    }
    db.execute(
        "UPDATE bookmarks SET server_id = ?, file_id = ?, seconds = ?, note = ?, created_at = ?, generation = ? WHERE id = ?",
        bookmark.id, bookmark.fileId, bookmark.seconds, bookmark.note, createdAt, generation, existing,
    )
}

/**
 * Drops Bookmarks the server has deleted that the device knows only by the
 * id it made them under: with the feed caught up, one with nothing left to
 * send that never came back was deleted before the feed brought it, and the
 * feed's deletion named only its server id.
 */
internal fun dropBookmarksTheServerDeleted(db: Db) = db.execute(
    "DELETE FROM bookmarks WHERE server_id IS NULL AND id NOT IN (SELECT bookmark_id FROM journal WHERE bookmark_id IS NOT NULL)",
)

/**
 * Downloading the catalog again finished: Bookmarks the server hasn't had
 * yet stay, with their changes. One it had and didn't send is deleted
 * there, and its changes waiting here are moot.
 */
internal fun dropGoneBookmarks(db: Db, generation: Long) {
    val gone = """
        SELECT id FROM bookmarks WHERE generation < ? AND (server_id IS NOT NULL
            OR id NOT IN (SELECT bookmark_id FROM journal WHERE bookmark_id IS NOT NULL))
    """
    db.execute("DELETE FROM journal WHERE bookmark_id IN ($gone)", generation)
    db.execute("DELETE FROM bookmarks WHERE id IN ($gone)", generation)
}

/**
 * The server took in a Bookmark event: a deleted Bookmark is gone for good,
 * whether or not the feed ever brought its server id. A note just taken in
 * shows until the feed says otherwise; the server sends a Bookmark again
 * when it kept a later note than the edit. One taken in before, a
 * duplicate, isn't news: the feed has had the server's note since, which
 * may be a later edit.
 */
internal fun finishBookmarkChange(db: Db, eventId: String, duplicate: Boolean) {
    val (type, id) = journalBookmark(db, eventId) ?: return
    when (type) {
        JournalEventType.BookmarkDelete.raw -> db.execute("DELETE FROM bookmarks WHERE id = ?", id)
        JournalEventType.BookmarkNote.raw -> if (!duplicate) db.execute("UPDATE bookmarks SET note = local_note WHERE id = ?", id)
    }
}

/**
 * Puts back what a refused Bookmark event changed here: a create the server
 * can't take goes, and a delete it can't take shows the Bookmark again. A
 * refused note needs nothing: with its edit gone, the server's note shows.
 */
internal fun undoRefusedBookmarkChange(db: Db, eventId: String) {
    val (type, id) = journalBookmark(db, eventId) ?: return
    when (type) {
        JournalEventType.BookmarkCreate.raw -> {
            db.execute("DELETE FROM journal WHERE bookmark_id = ? AND event_id != ?", id, eventId)
            db.execute("DELETE FROM bookmarks WHERE id = ?", id)
        }
        JournalEventType.BookmarkDelete.raw -> db.execute("UPDATE bookmarks SET deleted = 0 WHERE id = ?", id)
    }
}

private fun journalBookmark(db: Db, eventId: String): Pair<String, String>? =
    db.first("SELECT type, bookmark_id FROM journal WHERE event_id = ?", eventId) { row ->
        row.stringOrNull("bookmark_id")?.let { row.string("type") to it }
    }
