package com.shishobooks.shisho.core

/**
 * Where a Download stands on the device (ADR 0022). How far one that's
 * running has got is kept in memory by the app's download manager, not here.
 */
enum class DownloadState(val raw: String) {
    /**
     * Wanted and not on the device yet: running, or waiting for a connection
     * or for Wi-Fi, or paused by the user (`DownloadRow.paused`).
     */
    Queued("queued"),

    /** On the device, kept until removed. */
    Done("done"),

    /**
     * Stopped by something trying again won't fix, such as the File being
     * gone from the server. Download tries again.
     */
    Failed("failed"),
    ;

    companion object {
        fun of(raw: String?): DownloadState? = raw?.let { value -> entries.firstOrNull { it.raw == value } ?: Failed }
    }
}

/** One Download's row. */
data class DownloadRow(
    val fileId: Long,
    val fileType: String,
    val state: DownloadState,
    /** The File's size in the catalog while queued, and the bytes on the device once done. */
    val sizeBytes: Long,
    val error: String?,
    /**
     * Queued again because the server replaced its File, with the old copy
     * still on the device, used until the new one arrives.
     */
    val replacing: Boolean,
    /**
     * Queued, but paused by the user: what it has so far stays, and the
     * queue passes it over until it's resumed.
     */
    val paused: Boolean = false,
    /** How far a paused one had got when it was paused, from 0 to 1, or null when that wasn't known. */
    val pausedFraction: Double? = null,
) {
    /** On its way and not paused: the queue's to transfer. */
    val waitsToTransfer: Boolean get() = state == DownloadState.Queued && !paused
}

/** One Download, as the Downloads tab lists it. */
data class StoredDownload(
    val fileId: Long,
    val book: BookSummary,
    val fileType: String,
    /** The File's label among its Book's Files, or empty for its type's. */
    val displayName: String,
    val state: DownloadState,
    val sizeBytes: Long,
    val error: String?,
    /** Keys the File's own cover; empty when it has none and shows its Book's. */
    val coverVersion: String,
    /**
     * How far through the File the user is, from 0 to 1: this device's
     * place, or the server's; null when it hasn't been started.
     */
    val progress: Double?,
    val replacing: Boolean,
    /** The File's size in the catalog, which a queued Download counts against, though sizeBytes was taken when it was queued. */
    val fileSizeBytes: Long = 0,
    val paused: Boolean = false,
    /** How far a paused one had got ([DownloadRow.pausedFraction]). */
    val pausedFraction: Double? = null,
)

/** The network a Download would use, as [DownloadRules] weighs it. */
enum class DownloadNetwork {
    Offline,
    Wifi,

    /** Cellular, or any network Android calls metered, such as a hotspot. */
    Metered,
}

/** What a File's Download is doing, as its button and the Downloads tab say. */
sealed interface DownloadStatus {
    data object NotDownloaded : DownloadStatus

    /** Queued, and waiting for why. */
    data class Waiting(val wait: DownloadRules.Wait) : DownloadStatus

    /** Transferring, with how far it's got from 0 to 1, or null before the size is known. */
    data class Running(val fraction: Double?) : DownloadStatus

    /** Queued, and paused by the user until resumed, with how far it had got, or null when that isn't known. */
    data class Paused(val fraction: Double?) : DownloadStatus
    data object Downloaded : DownloadStatus

    /** Failed, with why, or null when nothing said. */
    data class Failed(val message: String?) : DownloadStatus
}

/** How far a Download has got from 0 to 1, transferring or paused, or null when that isn't known. */
val DownloadStatus.fractionSoFar: Double?
    get() = when (this) {
        is DownloadStatus.Running -> fraction
        is DownloadStatus.Paused -> fraction
        else -> null
    }

/** When Downloads may transfer, as pure rules. */
object DownloadRules {
    enum class Wait {
        /** Wi-Fi only is on and the device isn't on Wi-Fi. */
        Wifi,

        /** No network at all. */
        Connection,

        /** About to start. */
        Turn,
    }

    /** Why queued Downloads can't transfer now, or null when they can. */
    fun wait(wifiOnly: Boolean, network: DownloadNetwork): Wait? = when {
        network == DownloadNetwork.Offline -> Wait.Connection
        network == DownloadNetwork.Metered && wifiOnly -> Wait.Wifi
        else -> null
    }

    /**
     * A row's status, given what's running and how far each has got. One
     * pausing was just paused here, before its row says so, with progress
     * how far it had got: its transfer has stopped by then, which would read
     * as waiting its turn.
     */
    fun status(row: DownloadRow?, running: Boolean, progress: Double?, wait: Wait?, pausing: Boolean = false): DownloadStatus = when (row?.state) {
        null -> DownloadStatus.NotDownloaded
        DownloadState.Done -> DownloadStatus.Downloaded
        DownloadState.Failed -> DownloadStatus.Failed(row.error)
        DownloadState.Queued -> when {
            row.paused -> DownloadStatus.Paused(row.pausedFraction)
            pausing -> DownloadStatus.Paused(progress)
            wait != null -> DownloadStatus.Waiting(wait)
            running -> DownloadStatus.Running(progress)
            else -> DownloadStatus.Waiting(Wait.Turn)
        }
    }

    /**
     * Whether a server's answer is worth trying again later, as while a
     * reverse proxy waits for Shisho to restart, rather than a refusal.
     */
    fun retries(error: ApiError): Boolean = when (error) {
        // The server turned the app's protocol away: the next sync finds the
        // one that fits, and the transfer tries again with it.
        is ApiError.Unreachable, is ApiError.AppTooOld, is ApiError.ServerTooOld -> true
        is ApiError.Server -> error.status >= 500 || error.status == 408 || error.status == 429
        else -> false
    }

    /**
     * Whether a transfer failed because the catalog's Tracks are out of
     * date: the server has no Track by its id, as after a Scan found its
     * Book's folder renamed, or sent other bytes than asked for, as a zip of
     * the Tracks a File has gained since the last sync. A sync brings them
     * as they are, and it tries again. track says it was a Track's transfer.
     */
    fun catalogStale(error: Exception, track: Boolean): Boolean =
        error is DownloadCopies.StaleTracks || (track && error is ApiError.Server && error.status == 404)

    /**
     * Whether a transfer's failure counts as one of its tries, which it gets
     * again until they run out: the server's answer may pass ([retries]),
     * or the catalog was out of date ([catalogStale]), which a sync puts
     * right unless the server's copy is what's wrong, as a Track missing
     * from its disk. As iOS's.
     */
    fun countsAsTry(error: Exception, track: Boolean): Boolean =
        catalogStale(error, track) || (error is ApiError && retries(error))

    /** How many Files transfer at once, as iOS's background session runs two to a server. */
    const val MAX_TRANSFERS = 2

    /**
     * The queued Files to start now, in the order asked for, beside those
     * running, leaving out those skipped until the next try.
     */
    fun starts(queued: List<Long>, running: Set<Long>, skipped: Set<Long>): List<Long> =
        queued.filter { it !in running && it !in skipped }.take(maxOf(0, MAX_TRANSFERS - running.size))

    /** The file a Download keeps on the device, by its File and type. */
    fun fileName(fileId: Long, fileType: String): String = "$fileId.$fileType"

    /** What an interrupted transfer carries on from. */
    fun partialName(fileId: Long): String = "$fileId.partial"

    /** Where a File of several Tracks gathers them until every one is there ([DownloadCopies.staging]). */
    fun stagingName(fileId: Long, fileType: String): String = "$fileId.$fileType.partial"

    /**
     * How far a File's partial copy goes, from 0 to 1, or null when there's
     * none or it's empty, the next transfer starts over (carriesOn says it
     * won't), or the catalog doesn't know the File's size.
     */
    fun keptFraction(partialBytes: Long?, carriesOn: Boolean, sizeBytes: Long): Double? {
        if (partialBytes == null || partialBytes <= 0 || !carriesOn || sizeBytes <= 0) return null
        return minOf(1.0, partialBytes.toDouble() / sizeBytes)
    }

    /**
     * How far a paused Download got, for its ring: a running transfer's
     * progress (live), else what its partial copy holds, and nothing when
     * the next transfer starts over (carriesOn says it won't), however far
     * this one had got.
     */
    fun pausedFraction(live: Double?, partialBytes: Long?, carriesOn: Boolean, sizeBytes: Long): Double? =
        if (!carriesOn) null else live ?: keptFraction(partialBytes, true, sizeBytes)
}

/**
 * A Book's Downloads taken together, for its page's Download button. A
 * whole Book downloads every File of a type this version knows, its
 * supplements too, since they're usually small and go with it, as a Series'
 * Download All does.
 */
data class BookDownloads(val bookId: Long, val files: List<File>) {
    data class File(
        val fileId: Long,
        /** The File's size in the catalog, or the bytes on the device once it's downloaded. */
        val sizeBytes: Long,
        /** Null without a Download. */
        val state: DownloadState?,
        val supplement: Boolean,
        /** Queued again because the server replaced it, with the old copy still on the device. */
        val replacing: Boolean = false,
        /** Queued, and paused by the user. */
        val paused: Boolean = false,
        /** How far it had got when paused ([DownloadRow.pausedFraction]). */
        val pausedFraction: Double? = null,
    )

    /** Where the Book's Downloads stand, as its Download button shows it. */
    sealed interface Phase {
        /** Nothing it could download. */
        data object Unavailable : Phase

        /** Nothing downloaded or on its way: Download, with how many Files and bytes. */
        data class NotDownloaded(val files: Int, val bytes: Long) : Phase

        /**
         * Something on its way, with how far all of it has got from 0 to 1,
         * or null before anything is known, how many bytes that comes to
         * (what's here and what's on its way, 0 when no size is known), and
         * why it isn't moving, as when it waits for Wi-Fi, or null while it
         * may.
         */
        data class Downloading(val fraction: Double?, val bytes: Long = 0, val waiting: DownloadRules.Wait? = null) : Phase

        /** Everything on its way is paused, with how far all of it has got, or null before anything is known, and its size, as [Downloading]'s. */
        data class Paused(val fraction: Double?, val bytes: Long = 0) : Phase

        /** Some downloaded and the rest not: Download the rest. */
        data class PartlyDownloaded(val files: Int, val bytes: Long) : Phase

        /** Everything downloaded, with how many Files and bytes. */
        data class Downloaded(val files: Int, val bytes: Long) : Phase
    }

    /** Something is on its way. */
    val isDownloading: Boolean get() = files.any { it.state == DownloadState.Queued }

    /** A File is on the device: done, or queued again with its old copy still here. */
    val hasDownloaded: Boolean get() = files.any { it.state == DownloadState.Done || it.replacing }

    /** Files with no Download, or one that failed, supplements included: what Download starts. */
    val missing: List<File> get() = files.filter { it.state == null || it.state == DownloadState.Failed }

    /** What stopping stops: everything on its way except a replaced File's new copy. */
    val cancellable: List<Long> get() = files.filter { it.state == DownloadState.Queued && !it.replacing }.map { it.fileId }

    /** What Pause Download pauses: everything on its way and not paused. */
    val pausable: List<Long> get() = files.filter { it.state == DownloadState.Queued && !it.paused }.map { it.fileId }

    /** What Resume Download resumes: everything paused. */
    val resumable: List<Long> get() = files.filter { it.state == DownloadState.Queued && it.paused }.map { it.fileId }

    /** Something is on its way and all of it is paused. */
    val isPaused: Boolean get() = isDownloading && files.none { it.state == DownloadState.Queued && !it.paused }

    /** Every File with a Download of any kind, for removing them all. */
    val removable: List<Long> get() = files.filter { it.state != null }.map { it.fileId }

    /**
     * Just one File's Download, for a resume card, which is about the File it
     * opens rather than its whole Book. Null when it isn't one this version
     * can download.
     */
    fun only(fileId: Long): BookDownloads? = files.filter { it.fileId == fileId }.takeIf { it.isNotEmpty() }?.let { copy(files = it) }

    /** Where the Book's Downloads stand, given how far each has got and why queued Downloads wait (`DownloadManager.wait`). */
    fun phase(progress: Map<Long, Double>, wait: DownloadRules.Wait? = null): Phase {
        if (isDownloading) {
            val bytes = files.filter { it.state == DownloadState.Queued || it.state == DownloadState.Done }.sumOf { maxOf(0L, it.sizeBytes) }
            // Paused by the user, it says so whatever the network.
            if (isPaused) return Phase.Paused(fraction(progress), bytes)
            return Phase.Downloading(fraction(progress), bytes, wait)
        }
        val missing = missing
        if (missing.isEmpty()) {
            val onDevice = files.filter { it.state == DownloadState.Done }
            return if (onDevice.isEmpty()) Phase.Unavailable else Phase.Downloaded(onDevice.size, onDevice.sumOf { it.sizeBytes })
        }
        val bytes = missing.sumOf { it.sizeBytes }
        return if (hasDownloaded) Phase.PartlyDownloaded(missing.size, bytes) else Phase.NotDownloaded(missing.size, bytes)
    }

    /**
     * How far the Book's Downloads have got, from 0 to 1, by bytes: the Files
     * downloaded count whole, and each on its way by how far it has got. Null
     * while nothing is known yet.
     */
    fun fraction(progress: Map<Long, Double>): Double? {
        val counted = files.filter { it.state == DownloadState.Queued || it.state == DownloadState.Done }
        if (counted.isEmpty()) return null
        // Sizes can be missing from the catalog, so each File counts the same when none is known.
        val bySize = counted.any { it.sizeBytes > 0 }
        var known = false
        var got = 0.0
        var total = 0.0
        for (file in counted) {
            val weight = if (bySize) maxOf(0L, file.sizeBytes).toDouble() else 1.0
            total += weight
            if (file.state == DownloadState.Done) {
                got += weight
                known = true
            } else {
                (progress[file.fileId] ?: file.pausedFraction?.takeIf { file.paused })?.let {
                    got += weight * it.coerceIn(0.0, 1.0)
                    known = true
                }
            }
        }
        if (!known || total <= 0) return null
        return minOf(1.0, got / total)
    }
}

// The account's database

private fun downloadRow(row: Row) = DownloadRow(
    fileId = row.long("file_id"), fileType = row.string("file_type"), state = DownloadState.of(row.string("state")) ?: DownloadState.Failed,
    sizeBytes = row.long("size_bytes"), error = row.stringOrNull("error"), replacing = row.boolean("replacing"), paused = row.boolean("paused"),
    pausedFraction = row.doubleOrNull("paused_fraction"),
)

fun downloads(db: Db): List<DownloadRow> =
    db.query("SELECT file_id, file_type, state, size_bytes, error, replacing, paused, paused_fraction FROM downloads ORDER BY requested_at, file_id", read = ::downloadRow)

/**
 * The Downloads on their way that a transfer can start: not paused ones
 * ([DownloadRow.waitsToTransfer]), nor those of a File this version can't
 * open now (ADR 0037), which the sync's cleanup removes.
 */
fun transferable(db: Db): List<DownloadRow> = db.query(
    """
    SELECT file_id, file_type, state, size_bytes, error, replacing, paused, paused_fraction FROM downloads d
    WHERE state = 'queued' AND paused = 0 AND NOT EXISTS (SELECT 1 FROM book_files f WHERE f.id = d.file_id AND NOT ${openableFile("f")})
    ORDER BY requested_at, file_id
    """,
    read = ::downloadRow,
)

fun download(db: Db, fileId: Long): DownloadRow? =
    db.first("SELECT file_id, file_type, state, size_bytes, error, replacing, paused, paused_fraction FROM downloads WHERE file_id = ?", fileId, read = ::downloadRow)

/**
 * Finished Downloads whose File was replaced on the server, which the
 * catalog shows as a size other than the one they were queued at, or as
 * Tracks that differ in order, size, or duration ([TrackList.key]). Tracks
 * whose ids alone changed, as after their Book's folder was renamed, hold
 * the same audio, so their Download stays.
 */
fun replacedDownloads(db: Db): List<Long> = db.longs(
    """
    SELECT d.file_id FROM downloads d JOIN book_files f ON f.id = d.file_id
    WHERE d.state = 'done' AND (f.size_bytes != d.catalog_size OR f.track_key != d.catalog_tracks) ORDER BY d.file_id
    """,
)

/** How many Downloads are on their way, for the Downloads tab's badge. */
fun downloadingCount(db: Db): Int = db.first("SELECT COUNT(*) FROM downloads WHERE state = 'queued'") { it.int(0) } ?: 0

/**
 * Downloads whose File isn't in the catalog copy anymore: deleted on the
 * server, or in a Library the user lost. So is one whose File now requires
 * something this version doesn't know (ADR 0037), which it can't open.
 */
fun orphanedDownloads(db: Db): List<Long> =
    db.longs("SELECT file_id FROM downloads WHERE file_id NOT IN (SELECT id FROM book_files WHERE ${FileRequirements.sql("")})")

/**
 * Of the [orphanedDownloads], those whose File is still in the catalog copy
 * but requires something this version doesn't know (ADR 0037), so the log
 * can say they go for that rather than for leaving the library.
 */
fun unsupportedDownloads(db: Db): List<Long> =
    db.longs("SELECT file_id FROM downloads WHERE file_id IN (SELECT id FROM book_files WHERE NOT ${FileRequirements.sql("")}) ORDER BY file_id")

/**
 * Of the [orphanedDownloads], those a server speaking an older protocol than
 * [AppProtocol.TRACKS] leaves out of the catalog, as after it was rolled
 * back: a Download of several Tracks, so the log can say they go for the
 * protocol rather than for leaving the library. It still sends a File of one
 * Track, an MP3 included.
 */
fun protocolHiddenDownloads(db: Db, speaks: Int): List<Long> {
    if (speaks >= AppProtocol.TRACKS) return emptyList()
    return db.longs(
        "SELECT file_id FROM downloads WHERE file_id NOT IN (SELECT id FROM book_files) AND catalog_tracks != '' ORDER BY file_id",
    )
}

/** Every Download with its Book, the newest first, for the Downloads tab. */
fun storedDownloads(db: Db): List<StoredDownload> {
    data class Found(val row: DownloadRow, val bookId: Long, val name: String, val cover: String, val progress: Double?, val fileSize: Long)
    val found = db.query(
        """
        SELECT d.file_id, d.file_type, d.state, d.size_bytes, d.error, d.replacing, d.paused, d.paused_fraction, f.display_name, f.book_id, f.cover_version,
            f.size_bytes AS file_size,
            COALESCE((SELECT percentage FROM local_progress WHERE file_id = d.file_id),
                (SELECT percentage FROM reading_positions WHERE file_id = d.file_id)) AS progress
        FROM downloads d JOIN book_files f ON f.id = d.file_id
        ORDER BY d.requested_at DESC, d.file_id
        """,
    ) {
        Found(downloadRow(it), it.long("book_id"), it.string("display_name"), it.string("cover_version"), it.doubleOrNull("progress"), it.long("file_size"))
    }
    if (found.isEmpty()) return emptyList()
    val books = bookSummaries(db, found.map { it.bookId }.toSet())
    return found.mapNotNull { item ->
        val book = books[item.bookId] ?: return@mapNotNull null
        StoredDownload(
            fileId = item.row.fileId, book = book, fileType = item.row.fileType, displayName = item.name, state = item.row.state,
            sizeBytes = item.row.sizeBytes, error = item.row.error, coverVersion = item.cover, progress = item.progress,
            replacing = item.row.replacing, fileSizeBytes = item.fileSize, paused = item.row.paused, pausedFraction = item.row.pausedFraction,
        )
    }
}

/** The space finished Downloads take on the device. */
fun totalSize(downloads: List<StoredDownload>): Long = downloads.filter { it.state == DownloadState.Done }.sumOf { it.sizeBytes }

/**
 * To Read's Books in the user's order, each with how many of its Files a
 * Download can be made of, so one whose Files haven't synced yet isn't
 * taken as having nothing to download.
 */
fun toReadDownloadables(db: Db): List<Pair<Long, Int>> = db.query(
    """
    SELECT ub.book_id,
        (SELECT COUNT(*) FROM book_files f WHERE f.book_id = ub.book_id AND ${openableFile("f")}) AS files
    FROM user_books ub JOIN books b ON b.id = ub.book_id
    WHERE ub.to_read_position IS NOT NULL
    ORDER BY ub.to_read_position, b.id
    """,
) { it.long("book_id") to it.long("files").toInt() }

/**
 * Downloading the top of To Read: the first few Books on it download, so
 * what's next is on the device before it's needed. A Book downloads each
 * time it comes into the top: one whose Download the user removed isn't
 * downloaded again while it stays there, and nothing is removed when a
 * Book moves down or the count goes down.
 */
object ToReadDownloads {
    /** The fewest and most Books the setting downloads. */
    val COUNTS = 1..20

    /** The count the setting starts at when it's turned on. */
    const val DEFAULT_COUNT = 3

    /**
     * The Books to download now, in their order on To Read, and those in
     * the top now, downloaded since they came into it, to remember for next
     * time.
     */
    data class Plan(val download: List<Long>, val handled: Set<Long>)

    /** What to download with the top count Books wanted, given the Books handled before. A count of 0 is off. */
    fun plan(toRead: List<Long>, count: Int, handled: Set<Long>): Plan {
        if (count <= 0) return Plan(emptyList(), emptySet())
        val top = toRead.take(count)
        // A Book that left the top is forgotten, so it downloads again when
        // it comes back.
        return Plan(top.filter { it !in handled }, top.toSet())
    }

    /**
     * The Books to remember after a plan's downloads were queued, or
     * couldn't be: then only those remembered before and still in the top,
     * so the rest are tried again.
     */
    fun remembered(previous: Set<Long>, plan: Plan, queued: Boolean): Set<Long> =
        if (queued) plan.handled else previous intersect plan.handled
}

/**
 * Downloading what's being read: the File each Book on Currently Reading
 * goes on in, the one Home's card opens, downloads unless it's on the
 * device already. Only that File, since it's the one being read, where To
 * Read downloads every File of a Book. A File downloads each time it becomes
 * the one its Book is read in: one whose Download the user removed isn't
 * downloaded again while it stays that. As iOS's `CurrentlyReadingDownloads`.
 */
object CurrentlyReadingDownloads {
    /**
     * What to download for the Files being read, given the Files handled
     * before. One no longer being read, as when its Book is finished or read
     * in another File, is forgotten, so it downloads again if it's read again.
     */
    fun plan(files: List<Long>, handled: Set<Long>): ToReadDownloads.Plan = ToReadDownloads.plan(files, files.size, handled)
}

/**
 * Every File of a Series' Books, or a List's, that a Download can be made
 * of, for downloading them all at once: supplements too, each Book's main
 * Files first.
 */
fun downloadableFiles(db: Db, seriesId: Long? = null, listId: Long? = null): List<Long> {
    val books = when {
        seriesId != null -> "SELECT book_id FROM book_series WHERE series_id = $seriesId"
        listId != null -> "SELECT book_id FROM list_books WHERE list_id = $listId"
        else -> return emptyList()
    }
    return db.longs(
        """
        SELECT id FROM book_files WHERE book_id IN ($books) AND ${openableFile("")}
        ORDER BY book_id, file_role = 'supplement', position
        """,
    )
}

/** How many of fileIds have no Download, or one that failed: what Download All would start. */
fun notDownloaded(db: Db, fileIds: List<Long>): Int {
    if (fileIds.isEmpty()) return 0
    val wanted = db.first("SELECT COUNT(*) FROM downloads WHERE file_id IN (${idList(fileIds)}) AND state != 'failed'") { it.int(0) } ?: 0
    return fileIds.size - wanted
}

/** A finished Book's Download ([finishedDownloads]). */
data class FinishedDownload(val fileId: Long, val bookId: Long)

/**
 * The Downloads of Books finished since they were asked for, for Remove when
 * finished: every File's, supplements included, whether the Book was read to
 * its end or marked Read, here, on another Device, or on the web, and
 * whatever day it was finished. Only a finish the feed has brought counts,
 * after since, when the setting was turned on. A Book that isn't Read now,
 * as one being read again, on To Read, or a Reference, keeps its Downloads,
 * and so does one whose place still has to be sent, which may undo the
 * finish, as going back from the end does.
 */
fun finishedDownloads(db: Db, since: Double): List<FinishedDownload> = db.query(
    """
    SELECT d.file_id, f.book_id FROM downloads d JOIN book_files f ON f.id = d.file_id
    WHERE EXISTS (SELECT 1 FROM synced_read_throughs s
            WHERE s.book_id = f.book_id AND s.outcome = 'finished' AND s.finished_seen_at > MAX(d.requested_at, ?))
        AND ${statusExpression("f.book_id")} = 'read'
        AND NOT EXISTS (SELECT 1 FROM journal j JOIN book_files jf ON jf.id = j.file_id
            WHERE jf.book_id = f.book_id AND j.type = 'reading_position' AND j.held_for IS NULL)
    ORDER BY d.file_id
    """,
    since,
) { FinishedDownload(it.long("file_id"), it.long("book_id")) }

private const val BOOK_DOWNLOADS_SQL = """
    SELECT f.id, f.book_id, COALESCE(d.size_bytes, f.size_bytes) AS size_bytes, f.file_role, d.state, d.replacing, d.paused, d.paused_fraction
    FROM book_files f LEFT JOIN downloads d ON d.file_id = f.id
"""

private val bookDownloadsFilter get() = "(d.file_id IS NOT NULL OR ${openableFile("f")})"

private fun bookDownloadFile(row: Row) = BookDownloads.File(
    fileId = row.long("id"), sizeBytes = row.long("size_bytes"), state = DownloadState.of(row.stringOrNull("state")),
    supplement = row.string("file_role") == "supplement", replacing = row.booleanOrNull("replacing") ?: false,
    paused = row.booleanOrNull("paused") ?: false,
    pausedFraction = row.doubleOrNull("paused_fraction"),
)

/** The Files a Book's Downloads are about: its Files a Download can be made of, and any other File of it with a Download. */
fun bookDownloads(db: Db, bookId: Long): BookDownloads = BookDownloads(
    bookId,
    db.query("$BOOK_DOWNLOADS_SQL WHERE f.book_id = ? AND $bookDownloadsFilter ORDER BY f.position", bookId, read = ::bookDownloadFile),
)

/**
 * Every Book with a Download of any of its Files, by Book, for a grid's or
 * Home's marks and menus: one read for them all, rather than one per cover.
 * A Book missing from it has nothing downloaded or on its way.
 */
fun booksDownloads(db: Db): Map<Long, BookDownloads> = db.query(
    """
    $BOOK_DOWNLOADS_SQL
    WHERE f.book_id IN (SELECT b.book_id FROM downloads x JOIN book_files b ON b.id = x.file_id) AND $bookDownloadsFilter
    ORDER BY f.book_id, f.position
    """,
) { it.long("book_id") to bookDownloadFile(it) }
    .groupBy({ it.first }, { it.second })
    .mapValues { (bookId, files) -> BookDownloads(bookId, files) }

/**
 * Asks for Downloads of fileIds, skipping Files this version can't open
 * ([openableFile]), and ones already downloaded or on their way, paused ones
 * included, so an automatic rule never starts one the user paused. A failed
 * one is tried again from the start. Returns the Files newly queued.
 */
suspend fun CatalogStore.queueDownloads(fileIds: List<Long>, at: Double = nowSeconds()): List<Long> {
    if (fileIds.isEmpty()) return emptyList()
    return write { db ->
        fileIds.withIndex().mapNotNull { (offset, fileId) ->
            val file = db.first("SELECT file_type, size_bytes, track_key FROM book_files WHERE id = ? AND ${openableFile("")}", fileId) {
                Triple(it.string("file_type"), it.long("size_bytes"), it.string("track_key"))
            } ?: return@mapNotNull null
            val existing = db.first("SELECT state FROM downloads WHERE file_id = ?", fileId) { it.string(0) }
            if (existing != null && existing != DownloadState.Failed.raw) return@mapNotNull null
            // In the order asked for, so a Series downloads in order.
            db.execute(
                """
                INSERT INTO downloads (file_id, file_type, state, size_bytes, catalog_size, catalog_tracks, error, requested_at)
                VALUES (?, ?, 'queued', ?, ?, ?, NULL, ?)
                ON CONFLICT (file_id) DO UPDATE SET file_type = excluded.file_type, state = 'queued', size_bytes = excluded.size_bytes,
                    catalog_size = excluded.catalog_size, catalog_tracks = excluded.catalog_tracks, error = NULL,
                    paused = 0, paused_fraction = NULL, requested_at = excluded.requested_at
                """,
                fileId, file.first, file.second, file.second, file.third, at + offset / 1000.0,
            )
            fileId
        }
    }
}

/**
 * Records a finished transfer, in the transaction that keeps its file, or
 * false when the Download was removed meanwhile, so its file isn't wanted.
 */
suspend fun CatalogStore.markDownloaded(fileId: Long, sizeBytes: Long, keep: () -> Unit = {}): Boolean = write { db ->
    markDownloaded(db, fileId, sizeBytes, keep)
}

internal fun markDownloaded(db: Db, fileId: Long, sizeBytes: Long, keep: () -> Unit): Boolean {
    val queued = db.first("SELECT 1 FROM downloads WHERE file_id = ? AND state = 'queued'", fileId) { true } ?: false
    if (queued) {
        keep()
        db.execute(
            "UPDATE downloads SET state = 'done', size_bytes = ?, error = NULL, replacing = 0, paused = 0, paused_fraction = NULL WHERE file_id = ?",
            sizeBytes, fileId,
        )
    }
    return queued
}

suspend fun CatalogStore.markDownloadFailed(fileId: Long, message: String?) = write { db ->
    db.execute("UPDATE downloads SET state = 'failed', error = ?, paused = 0 WHERE file_id = ? AND state = 'queued'", message, fileId)
}

/**
 * Pauses the Downloads of fileIds on their way and not paused already, and
 * returns them. Each keeps what it has so far, and how far it got, from
 * fractions, null there when nothing is kept to carry on from, or as at its
 * last pause when fractions leaves it out, and the queue passes it over
 * until [resumeDownloads].
 */
suspend fun CatalogStore.pauseDownloads(fileIds: List<Long>, fractions: Map<Long, Double?> = emptyMap()): List<Long> =
    setPaused(fileIds, true, fractions)

/** Resumes the paused Downloads of fileIds, and returns them. */
suspend fun CatalogStore.resumeDownloads(fileIds: List<Long>): List<Long> = setPaused(fileIds, false)

private suspend fun CatalogStore.setPaused(fileIds: List<Long>, paused: Boolean, fractions: Map<Long, Double?> = emptyMap()): List<Long> {
    if (fileIds.isEmpty()) return emptyList()
    return write { db ->
        val flag = if (paused) 1 else 0
        val changed = db.longs(
            "SELECT file_id FROM downloads WHERE file_id IN (${idList(fileIds)}) AND state = 'queued' AND paused != $flag ORDER BY requested_at, file_id",
        )
        if (changed.isNotEmpty()) db.execute("UPDATE downloads SET paused = $flag WHERE file_id IN (${idList(changed)})")
        for (fileId in changed.filter(fractions::containsKey)) {
            db.execute("UPDATE downloads SET paused_fraction = ? WHERE file_id = ?", fractions[fileId], fileId)
        }
        changed
    }
}

/** Finished Downloads whose files aren't on the device go back in the queue. */
suspend fun CatalogStore.requeueDownloads(fileIds: List<Long>) {
    if (fileIds.isEmpty()) return
    write { db -> db.execute("UPDATE downloads SET state = 'queued', error = NULL WHERE file_id IN (${idList(fileIds)})") }
}

/**
 * Queues every replaced Download again at its File's new size and Tracks,
 * and returns them. Each keeps its file until the new one arrives.
 */
suspend fun CatalogStore.requeueReplaced(): List<Long> = write { db ->
    val replaced = replacedDownloads(db)
    for (fileId in replaced) {
        db.execute(
            """
            UPDATE downloads SET state = 'queued', error = NULL, replacing = 1,
                size_bytes = (SELECT size_bytes FROM book_files WHERE id = downloads.file_id),
                catalog_size = (SELECT size_bytes FROM book_files WHERE id = downloads.file_id),
                catalog_tracks = (SELECT track_key FROM book_files WHERE id = downloads.file_id)
            WHERE file_id = ?
            """,
            fileId,
        )
    }
    replaced
}

suspend fun CatalogStore.deleteDownloads(fileIds: List<Long>) {
    if (fileIds.isEmpty()) return
    write { db -> db.execute("DELETE FROM downloads WHERE file_id IN (${idList(fileIds)})") }
}

/**
 * Deletes the Downloads of fileIds still on their way, and returns them:
 * one that arrived as it was stopped stays.
 */
suspend fun CatalogStore.deleteQueuedDownloads(fileIds: List<Long>): List<Long> {
    if (fileIds.isEmpty()) return emptyList()
    return write { db ->
        val queued = db.longs("SELECT file_id FROM downloads WHERE file_id IN (${idList(fileIds)}) AND state = 'queued'")
        if (queued.isNotEmpty()) db.execute("DELETE FROM downloads WHERE file_id IN (${idList(queued)})")
        queued
    }
}

/** What discarding a copy that won't open did ([discardCopy]). */
enum class DiscardedCopy {
    /** The Download went with it. */
    Download,

    /**
     * Only the copy went: the Download isn't finished, as for a File the
     * server replaced, and stays as it is, its transfer going on.
     */
    Copy,

    /** Another copy is there now, or none, and it stays. */
    Nothing,
}

/**
 * Forgets a File's copy that won't open, if isCopy says it's still the one
 * in the File's place, calling delete with its file type to delete it. A
 * finished Download goes with it; one on its way, as a replacement queued
 * again ([requeueReplaced]) or failed, stays on its way without the copy.
 * Both are checked and changed in one write, so a transfer can't finish in
 * between.
 */
suspend fun CatalogStore.discardCopy(fileId: Long, isCopy: () -> Boolean, delete: (fileType: String) -> Unit): DiscardedCopy = write { db ->
    val row = download(db, fileId) ?: return@write DiscardedCopy.Nothing
    if (!isCopy()) return@write DiscardedCopy.Nothing
    val finished = row.state == DownloadState.Done
    if (finished) {
        db.execute("DELETE FROM downloads WHERE file_id = ?", fileId)
    } else {
        db.execute("UPDATE downloads SET replacing = 0 WHERE file_id = ?", fileId)
    }
    delete(row.fileType)
    if (finished) DiscardedCopy.Download else DiscardedCopy.Copy
}
