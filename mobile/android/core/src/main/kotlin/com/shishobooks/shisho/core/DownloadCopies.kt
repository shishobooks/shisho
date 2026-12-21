package com.shishobooks.shisho.core

import java.io.File
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

/**
 * The Downloads of an account on the device as files: a File downloaded
 * whole is one file, and an audiobook File of several Tracks (ADR 0035) is a
 * folder of them, gathered a Track at a time and a Download only once every
 * Track is there, as on iOS.
 *
 * Each step that puts files in a File's place does so in the write that
 * records it, so a Download is never marked done without its files, and a
 * write that doesn't commit puts back the copy it replaced.
 */
class DownloadCopies(private val store: CatalogStore, private val folder: File) {
    /** How much of a File of several Tracks is on the device, in bytes. */
    data class Gathered(val done: Long, val total: Long)

    /**
     * A transfer brought other bytes than it asked for: a Track's that aren't
     * the Track it's named for, or a zip of the Tracks of a File the catalog
     * has as one file. A sync brings the File as it is, and it tries again.
     */
    class StaleTracks : IOException("the catalog's Tracks are out of date")

    /** What a queued Download needs next. */
    sealed interface Next {
        /** Its File downloads whole, at the File's own route: every File but an audiobook of several Tracks. */
        data object Whole : Next

        /** The Tracks still to download, from a File of several, in play order, and how much of it is here. */
        data class Tracks(val missing: List<AudioTrack>, val gathered: Gathered) : Next

        /** Every Track is here, and the folder is in the File's place now. */
        data object Placed : Next

        /** Nothing: the Download isn't queued anymore. */
        data object Nothing : Next
    }

    /** The File's Download on the device, a file or a folder of its Tracks. */
    fun location(fileId: Long, fileType: String): File = File(folder, DownloadRules.fileName(fileId, fileType))

    /**
     * Where a multi-Track File's Tracks gather as each arrives, until every
     * one is there and the folder becomes its Download. Named apart from
     * every File's place, and kept by the launch's sweep while its Download
     * is on its way.
     */
    fun staging(fileId: Long, fileType: String): File = File(folder, DownloadRules.stagingName(fileId, fileType))

    /** What a Track's interrupted transfer carries on from, beside the Tracks gathered. */
    fun part(fileId: Long, fileType: String, track: AudioTrack): File =
        File(staging(fileId, fileType), TrackList.fileName(track, fileType) + PART)

    /**
     * For a queued Download of a File of several Tracks, deletes what was
     * gathered for Tracks the File doesn't have anymore, and returns the
     * ones still to download, or puts the Download in place once every Track
     * is here.
     */
    suspend fun next(fileId: Long): Next {
        reuseUnchanged(fileId)
        return keepingReplaced { db, replaced -> advance(db, fileId, replaced) }
    }

    /**
     * Puts a Track's transfer with the others gathered for its File, then
     * returns what its Download needs next, as [next] does. The transfer is
     * the Track named name ([TrackList.name]), whatever its id is now; one
     * the File doesn't have anymore, as after a Scan found it changed, is
     * left where it is for the caller to delete. Bytes other than the
     * Track's throw [StaleTracks].
     */
    suspend fun publishTrack(fileId: Long, name: String, file: File): Next {
        // Kept first, so copies stopped partway don't cost the Track just
        // downloaded. The catalog may have changed since the last Track,
        // giving back one the old copy holds.
        val kept = keepTrack(fileId, name, file)
        return if (kept is Next.Tracks) next(fileId) else kept
    }

    private suspend fun keepTrack(fileId: Long, name: String, file: File): Next = keepingReplaced { db, replaced ->
        val row = queued(db, fileId) ?: return@keepingReplaced Next.Nothing
        val tracks = fileTracks(db, fileId)
        val track = tracks.takeIf { it.size > 1 }?.firstOrNull { TrackList.name(it) == name }
        if (track != null) {
            if (file.length() != track.sizeBytes) throw StaleTracks()
            val staging = staging(fileId, row.fileType)
            staging.mkdirs()
            val destination = File(staging, TrackList.fileName(track, row.fileType))
            destination.delete()
            if (!file.renameTo(destination)) throw IOException("couldn't keep a Track of file $fileId")
            // Whole now, nothing carries on from it: gone before the last
            // Track puts the folder in place.
            ApiClient.validatorFile(file).delete()
        }
        advance(db, fileId, replaced)
    }

    /**
     * Records a File downloaded whole and puts file in its place, in place of
     * a folder of Tracks too, in the write that records it, along with
     * alsoInWrite; or returns false, leaving file for the caller to delete,
     * when the Download isn't on its way: removed meanwhile, finished by
     * another transfer, or of a File this version can't open now. A File that has several Tracks now, as
     * after a Scan, takes only its Tracks: a whole-File transfer of it brings
     * a zip of them. An audiobook served as a zip (contentType) has gained
     * Tracks since the last sync, and throws [StaleTracks].
     */
    suspend fun publish(fileId: Long, file: File, sizeBytes: Long, contentType: String?, alsoInWrite: () -> Unit = {}): Boolean =
        keepingReplaced { db, replaced ->
            val row = queued(db, fileId) ?: return@keepingReplaced false
            if (fileTracks(db, fileId).size > 1) return@keepingReplaced false
            if (isTrackZip(row.fileType, contentType)) throw StaleTracks()
            val kept = markDownloaded(db, fileId, sizeBytes) {
                place(file, location(fileId, row.fileType), replaced)
                alsoInWrite()
            }
            // Queued as Tracks that are one file now, as after a Scan, it
            // downloaded that file: what's on the device is the File as it
            // is now, which a sync doesn't replace again.
            if (kept) {
                db.execute(
                    """
                    UPDATE downloads SET catalog_tracks = (SELECT track_key FROM book_files WHERE id = ?),
                        catalog_size = (SELECT size_bytes FROM book_files WHERE id = ?)
                    WHERE file_id = ? AND catalog_tracks != (SELECT track_key FROM book_files WHERE id = ?)
                    """,
                    fileId, fileId, fileId, fileId,
                )
            }
            kept
        }

    /** How much of a File of several Tracks is on the device, for progress before its transfer reports. Null for any other File. */
    suspend fun gathered(fileId: Long): Gathered? {
        val (tracks, fileType) = store.read { db -> fileTracks(db, fileId) to download(db, fileId)?.fileType }
        if (fileType == null || tracks.size <= 1) return null
        val staging = staging(fileId, fileType)
        return gathered(tracks, tracks.filter { !File(staging, TrackList.fileName(it, fileType)).isFile })
    }

    /**
     * How much of a File of several Tracks its next transfer carries on
     * from, as for a paused one's progress: the Tracks gathered, and what a
     * part fetched against a validator ([ApiClient.validatorFile]) holds. A
     * part without one starts over. Null for any other File.
     */
    suspend fun kept(fileId: Long): Gathered? {
        val (tracks, fileType) = store.read { db -> fileTracks(db, fileId) to download(db, fileId)?.fileType }
        if (fileType == null || tracks.size <= 1) return null
        val staging = staging(fileId, fileType)
        val missing = tracks.filter { !File(staging, TrackList.fileName(it, fileType)).isFile }
        val partway = missing.sumOf { carriesOn(part(fileId, fileType, it), it) }
        return gathered(tracks, missing).let { it.copy(done = it.done + partway) }
    }

    /**
     * The finished Downloads of several Tracks whose folder doesn't hold
     * every Track, whole: one played closed up would put every time after
     * the gap in the wrong place, and sync it. Queued again, only what's
     * gone downloads, and the File streams meanwhile.
     */
    suspend fun incomplete(): List<Long> {
        val rows = store.read { db ->
            db.query("SELECT file_id, file_type, catalog_tracks FROM downloads WHERE state = 'done' AND catalog_tracks != ''") {
                Triple(it.long("file_id"), it.string("file_type"), it.string("catalog_tracks"))
            }
        }
        return rows.filter { (fileId, fileType, key) ->
            val stored = TrackList.stored(location(fileId, fileType))
            TrackList.key(stored.map { it.first }) != key || stored.any { (track, file) -> file.length() != track.sizeBytes }
        }.map { it.first }
    }

    /** Deletes a File's Download and the Tracks gathered for it. */
    fun delete(fileId: Long, fileType: String) {
        location(fileId, fileType).deleteRecursively()
        staging(fileId, fileType).deleteRecursively()
    }

    /**
     * The File's Download, while it's on its way and its File is one this
     * version can open: one that requires something it doesn't know now
     * (ADR 0037) stops where it is, and the sync's cleanup removes it.
     */
    private fun queued(db: Db, fileId: Long): DownloadRow? {
        val row = download(db, fileId)?.takeIf { it.state == DownloadState.Queued } ?: return null
        val unopenable = db.first("SELECT 1 FROM book_files WHERE id = ? AND NOT ${openableFile("")}", fileId) { true } ?: false
        return row.takeUnless { unopenable }
    }

    /**
     * Copies a replaced Download's Tracks that didn't change from its old
     * copy, which plays meanwhile, so only the changed ones download. Copied
     * rather than linked, since Android refuses an app's hard links, and
     * outside the write, which a long copy would hold up. Each goes in under
     * a name of its own that the gathering deletes, until it's whole, so a
     * copy cut short isn't taken for a Track, and one stopped with its
     * transfer stops at once.
     */
    private suspend fun reuseUnchanged(fileId: Long) {
        val (row, tracks) = store.read { db -> queued(db, fileId) to fileTracks(db, fileId) }
        if (row == null || tracks.size <= 1) return
        val old = location(fileId, row.fileType)
        if (!old.isDirectory) return
        val staging = staging(fileId, row.fileType)
        for (track in tracks) {
            val name = TrackList.fileName(track, row.fileType)
            val source = File(old, name)
            val destination = File(staging, name)
            // One cut short downloads again.
            if (destination.isFile || !source.isFile || source.length() != track.sizeBytes) continue
            var copy: File? = null
            try {
                staging.mkdirs()
                copy = File.createTempFile("$name.", COPY, staging)
                copyStoppably(source, copy)
                if (!copy.renameTo(destination)) copy.delete()
            } catch (_: IOException) {
                // Downloaded again instead.
                copy?.delete()
            } catch (error: CancellationException) {
                copy?.delete()
                throw error
            }
        }
    }

    /** Copies source to target a buffer at a time, stopping when the coroutine is. */
    private suspend fun copyStoppably(source: File, target: File) = withContext(Dispatchers.IO) {
        source.inputStream().use { input ->
            target.outputStream().use { output ->
                val buffer = ByteArray(COPY_BUFFER)
                while (true) {
                    currentCoroutineContext().ensureActive()
                    val read = input.read(buffer)
                    if (read < 0) break
                    output.write(buffer, 0, read)
                }
            }
        }
    }

    private fun advance(db: Db, fileId: Long, replaced: Replaced): Next {
        val row = queued(db, fileId) ?: return Next.Nothing
        val tracks = fileTracks(db, fileId)
        val staging = staging(fileId, row.fileType)
        if (tracks.size <= 1) {
            staging.deleteRecursively()
            return Next.Whole
        }
        val names = tracks.map { TrackList.fileName(it, row.fileType) }
        val wanted = names.toSet()
        val gathered = mutableSetOf<String>()
        for (file in staging.listFiles().orEmpty()) {
            // A wanted Track's part, and what it was fetched against, stay,
            // so its transfer carries on from them.
            val track = file.name.removeSuffix(VALIDATOR).removeSuffix(PART)
            when {
                track !in wanted -> file.deleteRecursively()
                track == file.name -> gathered += track
            }
        }
        val old = location(fileId, row.fileType)
        val missing = tracks.filterIndexed { index, _ -> names[index] !in gathered }
        if (missing.isNotEmpty()) return Next.Tracks(missing, gathered(tracks, missing))
        val size = names.sumOf { File(staging, it).length() }
        val kept = markDownloaded(db, fileId, size) { place(staging, old, replaced) }
        if (!kept) return Next.Nothing
        // What's on the device is the File's Tracks as they are now, which
        // may have changed since it was queued.
        db.execute(
            "UPDATE downloads SET catalog_tracks = ?, catalog_size = (SELECT size_bytes FROM book_files WHERE id = ?) WHERE file_id = ?",
            TrackList.key(tracks), fileId, fileId,
        )
        return Next.Placed
    }

    /**
     * Moves staging, a file or a folder of Tracks, into the File's place, a
     * copy already there aside first, to put back if the write doesn't
     * commit: a folder can't be renamed over another, nor a file over a
     * folder. A move that fails puts it back. A crash between the two moves
     * leaves the aside copy for the launch's sweep, and the Download missing,
     * which the launch queues again.
     */
    private fun place(staging: File, destination: File, replaced: Replaced) {
        var aside: File? = null
        if (destination.exists()) {
            // Named apart from every File's place, so the launch's sweep
            // deletes one a crash leaves behind.
            aside = File(folder, destination.name + REPLACED).also { it.deleteRecursively() }
            if (!destination.renameTo(aside)) throw IOException("couldn't move ${destination.name} aside")
        }
        if (!staging.renameTo(destination)) {
            aside?.renameTo(destination)
            throw IOException("couldn't keep ${destination.name}")
        }
        replaced.placed = Placed(staging, destination, aside)
    }

    /** A copy put in a File's place in a write not committed yet, with the one it replaced. */
    private class Placed(val staging: File, val destination: File, val aside: File?)

    private class Replaced {
        var placed: Placed? = null
    }

    /**
     * Runs block in a write, then deletes the copy it replaced, or puts that
     * copy back when the write doesn't commit. The write can't be stopped
     * partway: a transfer stopped as the write returns would otherwise throw
     * after it committed, and put back a copy the database no longer has.
     */
    private suspend fun <T> keepingReplaced(block: (Db, Replaced) -> T): T {
        val replaced = Replaced()
        val result = try {
            withContext(NonCancellable) { store.write { db -> block(db, replaced) } }
        } catch (error: Throwable) {
            replaced.placed?.let { placed ->
                placed.destination.renameTo(placed.staging)
                placed.aside?.renameTo(placed.destination)
            }
            throw error
        }
        replaced.placed?.aside?.deleteRecursively()
        return result
    }

    companion object {
        /** A Track's transfer before it's whole. */
        const val PART = ".part"

        /**
         * How many of track's bytes its next transfer into part carries on
         * from: what part holds when fetched against a validator
         * ([ApiClient.validatorFile]), and none without one, as it starts over.
         */
        fun carriesOn(part: File, track: AudioTrack): Long =
            if (part.isFile && ApiClient.validatorFile(part).isFile) minOf(part.length(), maxOf(0L, track.sizeBytes)) else 0L

        /** Beside a part, what it was fetched against ([ApiClient.validatorFile]). */
        private const val VALIDATOR = ".validator"

        /** A Track copied from a replaced Download, until it's whole. */
        private const val COPY = ".copy"

        /** How much of a Track a copy moves before checking it wasn't stopped. */
        private const val COPY_BUFFER = 1 shl 16

        /** A copy moved aside for the one replacing it. */
        private const val REPLACED = ".replaced"

        /** What the server serves a File of several Tracks as at its whole-File route. */
        const val TRACK_ZIP_TYPE = "application/zip"

        /** Whether a transfer of an audiobook File of type fileType, served as contentType, is a zip of its Tracks. */
        fun isTrackZip(fileType: String, contentType: String?): Boolean =
            FileTypes.isAudiobook(fileType) && contentType?.substringBefore(';')?.trim()?.lowercase() == TRACK_ZIP_TYPE

        private fun gathered(tracks: List<AudioTrack>, missing: List<AudioTrack>): Gathered {
            val total = tracks.sumOf { maxOf(0L, it.sizeBytes) }
            return Gathered(total - missing.sumOf { maxOf(0L, it.sizeBytes) }, total)
        }
    }
}
