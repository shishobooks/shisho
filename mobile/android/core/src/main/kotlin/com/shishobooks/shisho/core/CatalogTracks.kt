package com.shishobooks.shisho.core

/**
 * App protocol 2's Files (ADR 0037): an audiobook File's Tracks, as JSON in
 * play order, with their key ([TrackList.key]), and what each File requires
 * an app to understand. A Download keeps the key its File had when it was
 * queued, so a File whose Tracks change on the server downloads again
 * ([replacedDownloads]).
 */
internal fun addTracks(db: Db) {
    db.run("ALTER TABLE book_files ADD COLUMN tracks TEXT NOT NULL DEFAULT '[]'")
    db.run("ALTER TABLE book_files ADD COLUMN track_key TEXT NOT NULL DEFAULT ''")
    db.run("ALTER TABLE book_files ADD COLUMN requires TEXT NOT NULL DEFAULT '[]'")
    db.run("ALTER TABLE downloads ADD COLUMN catalog_tracks TEXT NOT NULL DEFAULT ''")
}

/**
 * Which protocol the catalog copy was fetched under. A protocol 1 feed
 * leaves Files of several Tracks out of their Books (ADR 0037), so once the
 * account speaks another protocol, the copy downloads again from the start
 * ([useFeedProtocol]).
 */
internal fun addFeedProtocol(db: Db) {
    db.run("ALTER TABLE sync_state ADD COLUMN feed_protocol INTEGER NOT NULL DEFAULT ${AppProtocol.FIRST}")
}

/**
 * A File's Tracks in play order, from a server speaking app protocol 2.
 * Empty for any other File, and for every File from a server speaking
 * protocol 1, whose audiobook is one Track at the File's own routes.
 */
fun fileTracks(db: Db, fileId: Long): List<AudioTrack> =
    TrackList.decode(db.first("SELECT tracks FROM book_files WHERE id = ?", fileId) { it.stringOrNull(0) })

/**
 * A SQL condition on a `book_files` row, aliased alias, that holds when this
 * version can open its File: it knows the File Type, and everything the File
 * requires (ADR 0037). A Download can be made of only these, and one of any
 * other File is removed.
 */
internal fun openableFile(alias: String): String {
    val column = if (alias.isEmpty()) "file_type" else "$alias.file_type"
    return "($column IN (${FileTypes.all.sorted().joinToString(",") { "'$it'" }}) AND ${FileRequirements.sql(alias)})"
}

/**
 * Notes that the feed is now asked for under appProtocol, and downloads the
 * copy again from the start when it was fetched under another, keeping the
 * copy on screen until it's done. Downloads, places, and the journal stay as
 * they are. Returns whether it starts over. A copy with nothing fetched yet
 * has nothing to fetch again.
 */
suspend fun CatalogStore.useFeedProtocol(appProtocol: Int): Boolean = write { db ->
    val was = db.first("SELECT feed_protocol FROM sync_state WHERE id = 1") { it.int(0) } ?: AppProtocol.FIRST
    if (was == appProtocol) return@write false
    val fetched = syncState(db).cursor > 0
    if (fetched) startOver(db)
    db.execute("UPDATE sync_state SET feed_protocol = ? WHERE id = 1", appProtocol)
    fetched
}
