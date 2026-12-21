package com.shishobooks.shisho

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.WorkManager
import androidx.work.workDataOf
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.ApiError
import com.shishobooks.shisho.core.AppProtocol
import com.shishobooks.shisho.core.AudioTrack
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.CurrentlyReadingDownloads
import com.shishobooks.shisho.core.DiscardedCopy
import com.shishobooks.shisho.core.DownloadNetwork
import com.shishobooks.shisho.core.DownloadRow
import com.shishobooks.shisho.core.DownloadRules
import com.shishobooks.shisho.core.DownloadState
import com.shishobooks.shisho.core.DownloadStatus
import com.shishobooks.shisho.core.FileTypes
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.ToReadDownloads
import com.shishobooks.shisho.core.DownloadCopies
import com.shishobooks.shisho.core.TrackList
import com.shishobooks.shisho.core.bookDownloads
import com.shishobooks.shisho.core.clearRemovePending
import com.shishobooks.shisho.core.currentlyReadingFiles
import com.shishobooks.shisho.core.deleteDownloads
import com.shishobooks.shisho.core.deleteQueuedDownloads
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.discardCopy
import com.shishobooks.shisho.core.download
import com.shishobooks.shisho.core.downloads
import com.shishobooks.shisho.core.isSupplement
import com.shishobooks.shisho.core.markDownloadFailed
import com.shishobooks.shisho.core.markRemovePending
import com.shishobooks.shisho.core.orphanedDownloads
import com.shishobooks.shisho.core.pauseDownloads
import com.shishobooks.shisho.core.pendingAccess
import com.shishobooks.shisho.core.protocolHiddenDownloads
import com.shishobooks.shisho.core.queueDownloads
import com.shishobooks.shisho.core.removePending
import com.shishobooks.shisho.core.requeueDownloads
import com.shishobooks.shisho.core.requeueReplaced
import com.shishobooks.shisho.core.resumeDownloads
import com.shishobooks.shisho.core.syncState
import com.shishobooks.shisho.core.toReadDownloadables
import com.shishobooks.shisho.core.transferable
import com.shishobooks.shisho.core.unsupportedDownloads
import com.shishobooks.shisho.player.PlayerDownloads
import com.shishobooks.shisho.ui.message
import java.io.File
import java.io.IOException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineExceptionHandler
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.selects.select
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/**
 * The Download settings, for every account on the device: Wi-Fi only,
 * Remove when finished, Currently Reading, and the top of To Read, each off
 * until the user turns it on, as on iOS.
 */
class DownloadSettings(private val settings: Settings) {
    private val wifiOnlyState = mutableStateOf(settings.string(WIFI_ONLY) == "true")
    private val removeWhenFinishedState = mutableStateOf(settings.string(REMOVE_WHEN_FINISHED) == "true")
    private val toReadCountState = mutableStateOf(settings.long(TO_READ_COUNT)?.toInt() ?: 0)
    private val currentlyReadingState = mutableStateOf(settings.string(CURRENTLY_READING) == "true")

    var wifiOnly: Boolean
        get() = wifiOnlyState.value
        set(value) {
            wifiOnlyState.value = value
            settings.set(WIFI_ONLY, value.toString())
        }

    var removeWhenFinished: Boolean
        get() = removeWhenFinishedState.value
        set(value) {
            removeWhenFinishedState.value = value
            settings.set(REMOVE_WHEN_FINISHED, value.toString())
        }

    /** Whether the File each Book on Currently Reading is read in downloads by itself (`CurrentlyReadingDownloads`). */
    var currentlyReading: Boolean
        get() = currentlyReadingState.value
        set(value) {
            currentlyReadingState.value = value
            settings.set(CURRENTLY_READING, value.toString())
        }

    /** How many Books from the top of To Read download by themselves, or 0 for none (`ToReadDownloads`). */
    var toReadCount: Int
        get() = toReadCountState.value
        set(value) {
            toReadCountState.value = value
            settings.set(TO_READ_COUNT, value.takeIf { it > 0 }?.toString())
        }

    private companion object {
        const val WIFI_ONLY = "downloads.wifiOnly"
        const val REMOVE_WHEN_FINISHED = "downloads.removeWhenFinished"
        const val TO_READ_COUNT = "downloads.toReadCount"
        const val CURRENTLY_READING = "downloads.currentlyReading"
    }
}

/**
 * One account's Downloads: what's on the device, what's on its way, and the
 * transfers. Transfers run in a WorkManager worker (DownloadWorker), in the
 * foreground with a notification, so they go on with the app in the
 * background and start again where they stopped after the process is ended.
 * Its state is the main thread's.
 */
class DownloadManager(
    private val context: Context,
    private val accountId: String,
    private val client: ApiClient,
    private val store: CatalogStore,
    /** The account's Downloads folder (`AccountData.downloads`). */
    private val folder: File,
    val settings: DownloadSettings,
    /** Where the account's settings are kept, for the Books from To Read it downloaded. */
    private val kept: Settings,
    /** The key for them there (`AccountData.toReadDownloadsKey`). */
    private val toReadKey: String,
    /** The key there for the Files from Currently Reading it downloaded (`AccountData.currentlyReadingDownloadsKey`). */
    private val currentlyReadingKey: String,
    private val log: (String) -> Unit,
) : PlayerDownloads {
    // A store that fails, as with a full disk, is logged rather than
    // bringing the app down.
    private val scope = CoroutineScope(
        SupervisorJob() + Dispatchers.Main.immediate + CoroutineExceptionHandler { _, error -> log("couldn't change Downloads: ${describe(error)}") },
    )

    /** How far each running transfer has got, from 0 to 1, by File. */
    val progress = mutableStateMapOf<Long, Double>()

    /** The Files transferring now. */
    var running: Set<Long> by mutableStateOf(emptySet())
        private set

    /**
     * Files paused here, with how far each had got, so one reads as paused
     * before its row, which a screen sees a moment later, says so.
     */
    private val pausing = mutableStateMapOf<Long, Double?>()

    var network: DownloadNetwork by mutableStateOf(DownloadNetwork.Wifi)
        private set

    /** Why queued Downloads aren't transferring, or null when they may. */
    val wait: DownloadRules.Wait? get() = DownloadRules.wait(settings.wifiOnly, network)

    /** Told when a File's Download arrives or goes, so the player can switch to it or back to streaming. */
    var onChange: ((Long) -> Unit)? = null

    /** Told when Files are newly queued or a Download arrives, so the CBZs among them get their page lists. */
    var onQueuedOrArrived: (() -> Unit)? = null

    /**
     * Told when a transfer finds the catalog out of date
     * ([DownloadRules.catalogStale]), so a sync brings it as it is and the
     * transfer tries again with it, or that the server turned the app's
     * protocol away, when recheckProtocol is true, so the sync asks which it
     * accepts first.
     */
    var onNeedsSync: ((recheckProtocol: Boolean) -> Unit)? = null

    /** The Downloads as files, and a File of several Tracks gathered a Track at a time. */
    private val copies = DownloadCopies(store, folder)

    /** The Downloads finished, by File and type, kept current from the store, for [localFile]. */
    @Volatile
    private var done: Map<Long, String> = emptyMap()

    /** The transfers running, by File, so removing a File stops its transfer. */
    private val transfers = ConcurrentHashMap<Long, Job>()

    /**
     * Files whose removal is under way: queued again meanwhile, each waits
     * until its old files are gone, so a new transfer never writes where the
     * removal deletes.
     */
    private val removing: MutableSet<Long> = ConcurrentHashMap.newKeySet()

    /**
     * Taken in turn by a worker starting transfers, a removal deleting
     * rows, and the sweep, so a removal finds the transfer to stop or the
     * worker finds the Download gone, and the sweep sees every transfer's
     * row.
     */
    private val claims = Mutex()

    /** Wakes a worker waiting on its transfers to start what's newly queued. */
    private val wake = Channel<Unit>(Channel.CONFLATED)

    /** Transfers that failed in a row without finishing, by File, so one that keeps failing stops being tried. */
    private val failures = ConcurrentHashMap<Long, Int>()

    private val work = WorkManager.getInstance(context)

    /** Follows To Read while its top downloads by itself. */
    private var toReadWatch: Job? = null

    /** Follows Currently Reading while its Files download by themselves. */
    private var currentlyReadingWatch: Job? = null

    /** Counts asks to transfer, so a worker finishing as one comes reads the queue again. */
    @Volatile
    private var asked = 0

    /** Counts addresses taking over, each a fresh start for Files that stopped at the one before. */
    @Volatile private var addressesTaken = 0

    /** Files resumed since the worker last looked, which it no longer leaves for later. */
    private val resumedNow = ConcurrentHashMap.newKeySet<Long>()

    /** Finds the Downloads on the device and carries on with any on their way, once the account shows. */
    fun start() {
        folder.mkdirs()
        scope.launch {
            // One whose file is gone downloads again. A read that fails
            // leaves everything as it is: an empty list would sweep every
            // file away.
            val rows = try {
                store.read(::downloads)
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't read the Downloads: ${describe(error)}")
                watchCurrentlyReading()
                watchToRead()
                return@launch
            }
            // A book finished while the reader held it goes now.
            store.read(::removePending).takeIf { it.isNotEmpty() }?.let(::remove)
            // So does a File of several Tracks missing one, which streams meanwhile.
            val incomplete = try {
                copies.incomplete().toSet()
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                log("couldn't check the Downloads of several Tracks: ${describe(error)}")
                emptySet()
            }
            val missing = rows.filter {
                it.state == DownloadState.Done && (it.fileId in incomplete || !location(it.fileId, it.fileType).exists())
            }
            if (incomplete.isNotEmpty()) log("files ${incomplete.joinToString()}: a Track is gone, so they download again")
            store.requeueDownloads(missing.map { it.fileId })
            sweep()
            if (rows.any { it.waitsToTransfer } || missing.isNotEmpty()) pump()
            // After the sweep, so it doesn't take the part of a Book it
            // queues for one left over.
            watchCurrentlyReading()
            watchToRead()
        }
        scope.launch {
            store.observe(::downloads).collect { rows ->
                val before = done
                done = rows.filter { it.state == DownloadState.Done || it.replacing }.associate { it.fileId to it.fileType }
                (before.keys + done.keys).filter { before[it] != done[it] }.forEach { onChange?.invoke(it) }
                // A pause shown before its row said so ends with the
                // Download, as on arriving: one that failed, or that an
                // observation passed over on its way to queued again,
                // isn't shown paused while it transfers.
                pausing.keys.filter { id -> rows.none { it.fileId == id && it.state == DownloadState.Queued } }
                    .forEach(pausing::remove)
            }
        }
    }

    /** Deletes files in the folder no row accounts for, as one whose removal was cut short. */
    private suspend fun sweep() = claims.withLock {
        // Read again under claims, so a transfer started since the first
        // read has its row here. A read that fails sweeps nothing.
        val rows = try {
            store.read(::downloads)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't read the Downloads to sweep: ${describe(error)}")
            return@withLock
        }
        val kept = rows.flatMap { row ->
            val partial = File(folder, DownloadRules.partialName(row.fileId))
            listOf(DownloadRules.fileName(row.fileId, row.fileType)) +
                // A failed one's part stays, so trying again carries on from
                // it, as do the Tracks of a File of several gathered so far.
                if (row.state != DownloadState.Done) {
                    listOf(partial.name, ApiClient.validatorFile(partial).name, DownloadRules.stagingName(row.fileId, row.fileType))
                } else {
                    emptyList()
                }
        }.toSet()
        // A File of several Tracks is a folder of them.
        withContext(Dispatchers.IO) { folder.listFiles()?.filter { it.name !in kept }?.forEach { it.deleteRecursively() } }
    }

    // Where Files are

    private fun location(fileId: Long, fileType: String) = copies.location(fileId, fileType)

    /**
     * The File's Download on the device, or null without a finished one. A
     * File the server replaced is queued again with its old copy still here,
     * which is used until the new one arrives. A File of several Tracks has
     * a folder of them ([com.shishobooks.shisho.core.TrackList.stored]).
     */
    override fun localFile(fileId: Long): File? = done[fileId]?.let { location(fileId, it) }?.takeIf(File::exists)

    fun status(row: DownloadRow?): DownloadStatus =
        if (row != null && row.fileId in pausing) {
            DownloadRules.status(row, running = false, progress = pausing[row.fileId], wait = wait, pausing = true)
        } else {
            DownloadRules.status(row, row != null && row.fileId in running, row?.let { progress[it.fileId] }, wait)
        }

    // Asking for Downloads

    /** Queues Downloads of fileIds that aren't downloaded or on their way, and starts them. */
    fun download(fileIds: List<Long>) {
        if (fileIds.isEmpty()) return
        scope.launch { queue(fileIds) }
    }

    /** Queues Downloads and starts them. Returns whether they could be queued. */
    private suspend fun queue(fileIds: List<Long>): Boolean {
        val queued = try {
            store.queueDownloads(fileIds)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't queue ${files(fileIds)}: ${describe(error)}")
            return false
        }
        if (queued.isEmpty()) return true
        queued.forEach { failures.remove(it) }
        log("queued ${files(queued)}")
        onQueuedOrArrived?.invoke()
        pump()
        return true
    }

    /** Stops transfers and removes Downloads, freeing their space. */
    fun remove(fileIds: List<Long>) = remove(fileIds, onlyOnItsWay = false)

    /**
     * Stops Downloads still on their way, a replacement's with the copy it
     * replaces, leaving any that arrived meanwhile.
     */
    fun stop(fileIds: List<Long>) = remove(fileIds, onlyOnItsWay = true)

    private fun remove(fileIds: List<Long>, onlyOnItsWay: Boolean) {
        if (fileIds.isEmpty()) return
        scope.launch {
            removing += fileIds
            try {
                removeNow(fileIds, onlyOnItsWay)
            } finally {
                removing -= fileIds.toSet()
                // One queued again meanwhile starts now.
                wake.trySend(Unit)
            }
        }
    }

    private suspend fun removeNow(asked: List<Long>, onlyOnItsWay: Boolean) {
        val (rows, fileIds) = try {
            claims.withLock {
                val rows = store.read(::downloads)
                rows to if (onlyOnItsWay) store.deleteQueuedDownloads(asked) else asked.also { store.deleteDownloads(it) }
            }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't remove ${files(asked)}: ${describe(error)}")
            return
        }
        if (fileIds.isEmpty()) return
        for (fileId in fileIds) {
            // Its transfer has stopped writing before its files go.
            transfers[fileId]?.cancelAndJoin()
            progress.remove(fileId)
            pausing.remove(fileId)
            failures.remove(fileId)
            fetchedCopies.remove(fileId)
            val row = rows.firstOrNull { it.fileId == fileId }
            withContext(Dispatchers.IO) {
                row?.let { copies.delete(fileId, it.fileType) }
                val partial = File(folder, DownloadRules.partialName(fileId))
                partial.delete()
                ApiClient.validatorFile(partial).delete()
            }
            onChange?.invoke(fileId)
        }
        log("removed ${files(fileIds)}")
    }

    /**
     * Pauses Downloads on their way, until [resumeDownloads]: a transfer
     * running stops, keeping what it has so far, and the queue starts the
     * next in its place. Not Wi-Fi only's stopping, which moves transfers
     * between workers and is never the user's pause.
     */
    fun pauseDownloads(fileIds: List<Long>) {
        if (fileIds.isEmpty()) return
        scope.launch {
            // How far each got, which the ring shows while paused: a running
            // one's progress, or what the partial copy of one stopped
            // meanwhile holds, as by Wi-Fi only, or nothing when it would
            // start over.
            val live = fileIds.associateWith { progress[it] }
            val fractions = withContext(Dispatchers.IO) { fileIds.associateWith { pausedFraction(it, live[it]) } }
            // Under the lock the worker starts transfers under, so it never
            // starts one paused meanwhile.
            val paused = claims.withLock {
                store.pauseDownloads(fileIds, fractions).onEach {
                    // Before its transfer stops, which would otherwise read as waiting.
                    pausing[it] = fractions[it]
                    transfers[it]?.cancel()
                }
            }
            if (paused.isEmpty()) return@launch
            paused.forEach { failures.remove(it) }
            log("paused ${files(paused)}")
            // The worker reads the queue again for the next in its place.
            wake.trySend(Unit)
        }
    }

    /**
     * How far a File being paused got ([DownloadRules.pausedFraction]). One
     * of several Tracks goes by what's on the device ([DownloadCopies.kept]),
     * as the Track under way may start over.
     */
    private suspend fun pausedFraction(fileId: Long, live: Double?): Double? {
        val row = store.read { download(it, fileId) } ?: return null
        copies.kept(fileId)?.let { return DownloadRules.keptFraction(it.done, true, it.total) }
        val partial = File(folder, DownloadRules.partialName(fileId))
        return DownloadRules.pausedFraction(
            live, partial.takeIf(File::exists)?.length(), ApiClient.validatorFile(partial).exists(), row.sizeBytes,
        )
    }

    /**
     * Resumes paused Downloads at the address in use, carrying on from what
     * each has so far.
     */
    fun resumeDownloads(fileIds: List<Long>) {
        if (fileIds.isEmpty()) return
        // One whose row isn't paused anymore doesn't show as paused either.
        fileIds.forEach(pausing::remove)
        scope.launch {
            val resumed = store.resumeDownloads(fileIds)
            if (resumed.isEmpty()) return@launch
            resumed.forEach(failures::remove)
            resumedNow += resumed
            log("resumed ${files(resumed)}")
            // A worker waiting out a backoff is replaced, as when the app
            // comes back to the front (resume).
            pump(replace = !transferring.isLocked)
        }
    }

    fun removeAll() {
        scope.launch { remove(store.read(::downloads).map { it.fileId }) }
    }

    /** Downloads a Book's Files, supplements included, that aren't downloaded or on their way. */
    fun downloadBook(bookId: Long) {
        scope.launch { download(store.read { bookDownloads(it, bookId) }.missing.map { it.fileId }) }
    }

    /** Stops what a Book has on its way, keeping what's downloaded. */
    fun cancelBook(bookId: Long) {
        scope.launch { stop(store.read { bookDownloads(it, bookId) }.cancellable) }
    }

    /** Removes every Download of a Book's Files. */
    fun removeBook(bookId: Long) {
        scope.launch { remove(store.read { bookDownloads(it, bookId) }.removable) }
    }

    // Currently Reading

    /** The setting changed: what's being read downloads as it is now, or stops being followed. */
    fun currentlyReadingChanged() = watchCurrentlyReading()

    /** Downloads the File each Book on Currently Reading is read in, as they change, here, on the web, or on another device, while it's on. */
    private fun watchCurrentlyReading() {
        currentlyReadingWatch?.cancel()
        currentlyReadingWatch = null
        if (!settings.currentlyReading) {
            // Turned on again, it downloads what's being read then, for
            // every account, since the setting is every account's.
            kept.keys.filter { it.startsWith(AccountData.CURRENTLY_READING_DOWNLOADS_PREFIX) }.forEach(kept::remove)
            return
        }
        currentlyReadingWatch = scope.launch {
            // Not while the catalog is copied from the start, when Currently
            // Reading holds only the Books copied so far.
            store.observe { db -> if (syncState(db).startingOver) null else currentlyReadingFiles(db) }
                .distinctUntilChanged()
                .collect { fileIds -> if (fileIds != null) downloadCurrentlyReading(fileIds) }
        }
    }

    /** Downloads what [CurrentlyReadingDownloads] plans for the Files Currently Reading's Books are read in. */
    private suspend fun downloadCurrentlyReading(fileIds: List<Long>) {
        if (!settings.currentlyReading) return
        val handled = kept.string(currentlyReadingKey)?.split(",")?.mapNotNull(String::toLongOrNull)?.toSet().orEmpty()
        val plan = CurrentlyReadingDownloads.plan(fileIds, handled)
        if (plan.download.isNotEmpty()) log("Currently Reading: ${files(plan.download)}")
        // One on the device or on its way already isn't queued again
        // (queueDownloads). Remembered only once queued, so Files that
        // couldn't be are tried again the next time Currently Reading
        // changes, or at the next launch.
        val queued = plan.download.isEmpty() || queue(plan.download)
        val remembered = ToReadDownloads.remembered(handled, plan, queued)
        kept.set(currentlyReadingKey, remembered.sorted().joinToString(",").ifEmpty { null })
    }

    // The top of To Read

    /** The setting changed: the top downloads as it is now, or stops being followed. */
    fun toReadCountChanged() = watchToRead()

    /** Downloads the top of To Read as it changes, here, on the web, or on another device, while the count is above 0. */
    private fun watchToRead() {
        toReadWatch?.cancel()
        toReadWatch = null
        if (settings.toReadCount <= 0) {
            // Turned on again, it downloads the top as it is then, for
            // every account, since the setting is every account's.
            kept.keys.filter { it.startsWith(AccountData.TO_READ_DOWNLOADS_PREFIX) }.forEach(kept::remove)
            return
        }
        toReadWatch = scope.launch {
            // Not while the catalog is copied from the start: its pages
            // bring To Read a part at a time, so the top isn't known yet.
            store.observe { db -> if (syncState(db).startingOver) null else toReadDownloadables(db) }
                .distinctUntilChanged()
                .collect { entries -> if (entries != null) downloadTopOfToRead(entries) }
        }
    }

    /** Downloads what [ToReadDownloads] plans for To Read's Books, each with how many Files it can download. */
    private suspend fun downloadTopOfToRead(entries: List<Pair<Long, Int>>) {
        val count = settings.toReadCount
        if (count <= 0) return
        val handled = kept.string(toReadKey)?.split(",")?.mapNotNull(String::toLongOrNull)?.toSet().orEmpty()
        val plan = ToReadDownloads.plan(entries.map { it.first }, count, handled)
        // A Book whose Files haven't synced yet downloads once they have.
        val waiting = entries.filter { it.second == 0 }.map { it.first }.toSet()
        val wanted = plan.download.filter { it !in waiting }
        if (wanted.isNotEmpty()) log("the top of To Read: ${wanted.joinToString(", ") { "book $it" }}")
        // Remembered only once queued, so Books that couldn't be are tried
        // again the next time To Read changes, or at the next launch.
        val queued = try {
            val fileIds = store.read { db -> wanted.flatMap { bookDownloads(db, it).missing.map { file -> file.fileId } } }
            fileIds.isEmpty() || queue(fileIds)
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't read the top of To Read: ${describe(error)}")
            false
        }
        val remembered = ToReadDownloads.remembered(handled, plan, queued) - waiting
        kept.set(toReadKey, remembered.sorted().joinToString(",").ifEmpty { null })
    }

    /** A File was listened to or read to its end: its Download goes when the user asked for that. */
    override fun finished(fileId: Long) = finished(fileId, holding = false)

    /**
     * A File was listened to or read to its end, which finishes its
     * Read-through: its Download goes when the user asked for that. One
     * still open, as in the reader, which reads it as pages open, is marked
     * to go once it's let go ([released]), or at the next launch.
     */
    fun finished(fileId: Long, holding: Boolean) {
        if (!settings.removeWhenFinished || localFile(fileId) == null) return
        inOrder {
            if (store.read { isSupplement(it, fileId) }) return@inOrder
            if (holding) {
                store.markRemovePending(fileId)
                return@inOrder
            }
            log("file $fileId: finished, so its Download is removed")
            remove(listOf(fileId))
        }
    }

    /** The reader went back from the end, which undoes an automatic finish, so a removal waiting for it to let go is called off. */
    fun unfinished(fileId: Long) {
        inOrder { store.clearRemovePending(fileId) }
    }

    /** The reader let go of a File: a Download finished meanwhile goes now. */
    fun released(fileId: Long) {
        inOrder {
            if (fileId !in store.read(::removePending)) return@inOrder
            log("file $fileId: finished, so its Download is removed")
            remove(listOf(fileId))
        }
    }

    /**
     * Finishing, undoing it, and letting go, run one at a time in the order
     * they came: each reads what the one before wrote, as a release right
     * after the last page must see the finish.
     */
    private val finishes = Channel<suspend () -> Unit>(Channel.UNLIMITED).also { queue ->
        scope.launch {
            for (step in queue) {
                try {
                    step()
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    log("couldn't note a finish: ${describe(error)}")
                }
            }
        }
    }

    private fun inOrder(step: suspend () -> Unit) {
        finishes.trySend(step)
    }

    // Opening a File now

    /** A File on the device for the reader, and the copy [fetchNow] put there, which only it may [discard], or null for one it found. */
    class Fetched(val file: File, val copy: String?)

    /** The copies [fetchNow] put on the device, by File, until a transfer or a removal replaces them. */
    private val fetchedCopies = ConcurrentHashMap<Long, String>()

    /** Files [fetchNow] is transferring itself, which the worker leaves alone. */
    private val fetching: MutableSet<Long> = ConcurrentHashMap.newKeySet()

    /**
     * Downloads a File now, in front of the user, as opening an ebook that
     * isn't on the device does: the reader needs all of it before it can
     * show a page. It becomes a Download like any other, listed, removed by
     * the user, and by Remove when finished, and it goes whatever Wi-Fi only
     * says, as the user is waiting on it. report hears how far it has got,
     * from 0 to 1. Canceled, as when the reader closes first, it carries on
     * as a Download, from where it got to. One already transferring is
     * waited for rather than started over.
     */
    suspend fun fetchNow(fileId: Long, report: (Double) -> Unit = {}): Fetched {
        localFile(fileId)?.let { return Fetched(it, null) }
        // Queued first, so it's listed while it comes, and a removal finds it.
        val existed = store.read { download(it, fileId) }
        store.queueDownloads(listOf(fileId))
        val row = store.read { download(it, fileId) } ?: throw ApiError.Server(404, "")
        if (row.state == DownloadState.Done) localFile(fileId)?.let { return Fetched(it, null) }
        // Claimed under the lock the worker starts transfers under, so the
        // two never write the same partial file: one the worker has just
        // started is waited for instead.
        while (true) {
            awaitTransfer(fileId, report)?.let { return Fetched(it, null) }
            val started = claims.withLock {
                // One cancelled, as by a pause, is waited for too, as it
                // may write once more before it stops.
                val active = transfers[fileId]?.takeIf { !it.isCompleted }
                if (active == null) {
                    fetching += fileId
                    running = running + fileId
                }
                active
            } ?: break
            started.join()
            localFile(fileId)?.let { return Fetched(it, null) }
        }
        val partial = File(folder, DownloadRules.partialName(fileId))
        val copy = java.util.UUID.randomUUID().toString()
        try {
            val fetched = client.download(fileId, partial) { fraction ->
                if (fraction != null) {
                    report(fraction)
                    scope.launch { if (fileId in running) progress[fileId] = fraction }
                }
            }
            val location = location(fileId, row.fileType)
            // A File of several Tracks downloads Track by Track, as a
            // Download; its whole-File route is a zip of them. Only readers
            // fetch, and every File they open is one file.
            val kept = copies.publish(fileId, partial, fetched.bytes, fetched.contentType)
            ApiClient.validatorFile(partial).delete()
            if (!kept) {
                partial.delete()
                // Not a cancel: the reader waiting on it says it failed.
                throw RemovedWhileFetching(fileId)
            }
            failures.remove(fileId)
            fetchedCopies[fileId] = copy
            log("file $fileId: downloaded to open it, ${fetched.bytes} bytes")
            withContext(Dispatchers.Main) {
                pausing.remove(fileId)
                onChange?.invoke(fileId)
            }
            return Fetched(location, copy)
        } catch (error: CancellationException) {
            // The reader closed before the File arrived: it carries on as a
            // Download, from what's there, so the wait isn't lost.
            log("file $fileId: the reader closed while it downloaded, so it carries on as a Download")
            throw error
        } catch (error: RemovedWhileFetching) {
            // Its row is gone, or queued again since: neither is this fetch's to undo.
            log("file $fileId: removed while it downloaded to open it")
            throw error
        } catch (error: Exception) {
            log("file $fileId: couldn't download it to open it: ${describe(error)}")
            // Asked for only to open it: no Download is left behind for it.
            if (existed == null || existed.state == DownloadState.Failed) {
                partial.delete()
                ApiClient.validatorFile(partial).delete()
                if (existed == null) store.deleteDownloads(listOf(fileId)) else store.markDownloadFailed(fileId, existed.error)
            }
            throw error
        } finally {
            fetching -= fileId
            withContext(kotlinx.coroutines.NonCancellable + Dispatchers.Main) {
                running = running - fileId
                progress.remove(fileId)
            }
            // What's still queued, as this File after a cancel, goes on.
            pump()
        }
    }

    /**
     * Waits for a transfer of fileId running already, reporting how far it
     * has got, and returns its Download once it's on the device, or null
     * when it stopped without one, or isn't running, to fetch it here.
     * Canceling leaves it going.
     */
    private suspend fun awaitTransfer(fileId: Long, report: (Double) -> Unit): File? {
        if (fileId !in running || wait != null) return null
        log("file $fileId: already downloading, so the reader waits for it")
        while (true) {
            localFile(fileId)?.let { return it }
            if (fileId !in running || wait != null) return localFile(fileId)
            progress[fileId]?.let(report)
            kotlinx.coroutines.delay(250)
        }
    }

    /**
     * Removes a copy [fetchNow] downloaded that won't open, so Try Again
     * downloads it again. Only that copy: a newer one a transfer put in its
     * place meanwhile stays, and a replacement on its way, as for a File the
     * server replaced, keeps going.
     */
    fun discard(fileId: Long, copy: String) {
        scope.launch {
            // Checked in the write a transfer records its copy in, so one
            // finishing meanwhile isn't taken for this one.
            val discarded = store.discardCopy(fileId, isCopy = { fetchedCopies.remove(fileId, copy) }) { fileType ->
                location(fileId, fileType).delete()
            }
            when (discarded) {
                DiscardedCopy.Download -> {
                    log("file $fileId: its copy won't open, so its Download is removed")
                    failures.remove(fileId)
                    progress.remove(fileId)
                    pausing.remove(fileId)
                }
                DiscardedCopy.Copy -> log("file $fileId: its copy won't open, so it's removed and the Download stays as it is")
                DiscardedCopy.Nothing -> return@launch
            }
            onChange?.invoke(fileId)
        }
    }

    /**
     * Removes Downloads whose File left the catalog copy: deleted on the
     * server, or in a Library the user can't access anymore. It runs once a
     * sync has caught up.
     */
    suspend fun dropOrphans() {
        // A Library or List gained and not fetched yet may hold a File that moved.
        val pending = store.pendingAccess()
        if (pending.libraries.isNotEmpty() || pending.lists.isNotEmpty()) return
        val speaks = client.speaks
        val (gone, unsupported, hidden) = store.read { Triple(orphanedDownloads(it), unsupportedDownloads(it), protocolHiddenDownloads(it, speaks)) }
        if (gone.isEmpty()) return
        val left = gone - unsupported.toSet() - hidden.toSet()
        if (left.isNotEmpty()) log("${files(left)} left the library")
        if (hidden.isNotEmpty()) {
            val verb = if (hidden.size == 1) "needs app protocol ${AppProtocol.TRACKS}, which the server doesn't accept now, so it's" else "need app protocol ${AppProtocol.TRACKS}, which the server doesn't accept now, so they're"
            log("${files(hidden)} $verb removed")
        }
        if (unsupported.isNotEmpty()) {
            val verb = if (unsupported.size == 1) "needs a newer version of the app, so it's" else "need a newer version of the app, so they're"
            log("${files(unsupported)} $verb removed")
        }
        remove(gone)
    }

    /** Downloads a File again once the server's copy was replaced, which the catalog shows as a new size. */
    suspend fun refreshReplaced() {
        val replaced = store.requeueReplaced()
        if (replaced.isEmpty()) return
        log("${files(replaced)} changed on the server, so it downloads again")
        replaced.forEach {
            // Queued again, not paused, whatever it was before.
            pausing.remove(it)
            failures.remove(it)
            onChange?.invoke(it)
        }
        pump()
    }

    // Network

    fun networkChanged(now: DownloadNetwork) {
        if (now == network) return
        network = now
        // A new network is a fresh start for transfers that kept stopping on the last one.
        failures.clear()
        pump()
    }

    /**
     * Another of the account's addresses is in use, or one is again: what
     * waited for one goes on there at once, as does a File that stopped at
     * the address before, which a worker running would otherwise leave
     * until the rest are done.
     */
    fun addressChanged() {
        addressesTaken++
        resume()
    }

    /** Wi-Fi only changed: the worker starts again under the new rule. */
    fun wifiOnlyChanged() = pump(replace = true)

    /**
     * Tries the queue again, as when the app comes back to the front. A
     * worker that asked to be tried later, as when the server couldn't be
     * reached, waits out WorkManager's backoff, which doubles with each try
     * up to hours, and a worker enqueued behind it would wait too: one
     * waiting is replaced, so the queue goes on now. One transferring is
     * left to go on, and only woken.
     */
    fun resume() {
        scope.launch {
            if (store.read(::downloads).none { it.waitsToTransfer }) return@launch
            pump(replace = !transferring.isLocked)
        }
    }

    /**
     * Starts the worker, which transfers what's queued, two Files at a time,
     * when the network allows. One running already picks up what's newly
     * queued.
     */
    fun pump(replace: Boolean = false) {
        // A worker running already finds what's newly queued, as it reads
        // the queue again when asked meanwhile (runTransfers). One that has
        // just finished reading it may miss it, so a new one follows it,
        // and finds nothing left when it did.
        val constraints = Constraints.Builder()
            .setRequiredNetworkType(if (settings.wifiOnly) NetworkType.UNMETERED else NetworkType.CONNECTED)
            .build()
        val request = OneTimeWorkRequestBuilder<DownloadWorker>()
            .setConstraints(constraints)
            .setInputData(workDataOf(DownloadWorker.ACCOUNT to accountId))
            .setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST)
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
            .build()
        asked++
        wake.trySend(Unit)
        work.enqueueUniqueWork(workName(accountId), if (replace) ExistingWorkPolicy.REPLACE else ExistingWorkPolicy.APPEND_OR_REPLACE, request)
    }

    // Transfers

    /**
     * Transfers what's queued, in the order asked for, until nothing is
     * left or the worker stops. Returns whether something is left to try
     * again later, as a File whose server didn't answer.
     */
    suspend fun runTransfers(foreground: suspend (Int) -> Unit): Boolean = transferring.withLock { transferAll(foreground) }

    /**
     * Held while a worker transfers: one replacing a stopped one waits for
     * it to stop writing, so two never write the same File.
     */
    private val transferring = Mutex()

    private suspend fun transferAll(foreground: suspend (Int) -> Unit): Boolean = coroutineScope {
        // Files that stopped for a reason that may pass, tried again only
        // once the rest have had their turn.
        val later = mutableSetOf<Long>()
        val jobs = mutableMapOf<Long, Job>()
        val ended = Channel<Pair<Long, Boolean>>(Channel.UNLIMITED)
        var left: Boolean? = null
        var addressesSeen = addressesTaken
        while (left == null) {
            if (addressesTaken != addressesSeen) {
                addressesSeen = addressesTaken
                later.clear()
            }
            // Before taking what's resumed, so one resumed after counts as
            // asked, and the worker reads the queue again for it.
            val askedBefore = asked
            resumedNow.toList().let { ids ->
                resumedNow.removeAll(ids.toSet())
                later -= ids.toSet()
            }
            val queued = store.read(::transferable)
            val starts = DownloadRules.starts(queued.map { it.fileId }, jobs.keys, later + removing + fetching)
            // What's left once the transfers running end, when no more may start.
            var halted: Boolean? = null
            if (starts.isNotEmpty()) {
                // WorkManager's unmetered constraint lets an unmetered
                // cellular plan by, which Wi-Fi only doesn't: the worker
                // ends, and the network changing to Wi-Fi starts another
                // (networkChanged).
                if (wait == DownloadRules.Wait.Wifi) {
                    halted = false
                } else if (!client.reachability.allowsRequests && !client.checkServer()) {
                    // The app may have last heard nothing from the server;
                    // asked again, a server that's back is found, and one
                    // still away isn't held against the Files, which wait
                    // for the next try.
                    halted = true
                } else {
                    foreground(queued.size)
                    // Started only if still queued: a removal may have come
                    // while the worker came to the foreground.
                    claims.withLock {
                        val still = store.read(::transferable).map { it.fileId }.toSet() - removing - fetching
                        for (row in queued.filter { it.fileId in starts && it.fileId in still }) {
                            var stopped = false
                            val job = launch {
                                // A store that can't record how it went, as with
                                // a full disk, ends this transfer only, not the
                                // one beside it, and it's tried again later.
                                stopped = try {
                                    transfer(row)
                                } catch (error: CancellationException) {
                                    throw error
                                } catch (error: Exception) {
                                    log("file ${row.fileId}: couldn't record how it went: ${describe(error)}")
                                    true
                                }
                            }
                            jobs[row.fileId] = job
                            transfers[row.fileId] = job
                            // On completion rather than in the transfer, so one
                            // stopped before it began still frees its place.
                            job.invokeOnCompletion {
                                transfers.remove(row.fileId, job)
                                scope.launch {
                                    running = running - row.fileId
                                    progress.remove(row.fileId)
                                }
                                ended.trySend(row.fileId to stopped)
                            }
                        }
                    }
                    continue
                }
            }
            if (jobs.isEmpty()) {
                // Something queued after the read would wait for the next
                // worker, which the one running keeps from starting.
                left = halted ?: if (asked == askedBefore) queued.isNotEmpty() else null
                continue
            }
            // Waits for a transfer to end, or for more to be queued.
            select {
                ended.onReceive { (fileId, stopped) ->
                    jobs.remove(fileId)
                    if (stopped) later += fileId
                }
                wake.onReceive {}
            }
        }
        left
    }

    /**
     * Transfers one File: whole, or a File of several Tracks a Track at a
     * time, gathering them until every one is there. Returns true when it
     * stopped for a reason that may pass, to try again later.
     */
    private suspend fun transfer(row: DownloadRow): Boolean {
        val partial = File(folder, DownloadRules.partialName(row.fileId))
        withContext(Dispatchers.Main) {
            running = running + row.fileId
            progress.remove(row.fileId)
        }
        // What the transfer under way writes to, deleted when what it brings is no good.
        var current = partial
        var track = false
        try {
            var next = if (FileTypes.isAudiobook(row.fileType)) copies.next(row.fileId) else DownloadCopies.Next.Whole
            while (true) {
                when (next) {
                    DownloadCopies.Next.Whole -> {
                        current = partial
                        track = false
                        val fetched = client.download(row.fileId, partial) { fraction ->
                            if (fraction != null) scope.launch { if (row.fileId in running) progress[row.fileId] = fraction }
                        }
                        // Put in place in the transaction that records it, so a
                        // Download is never marked done without its file. And the
                        // copy [fetchNow] put there is gone in the same write, so
                        // [discard] can't take this one for it.
                        val kept = copies.publish(row.fileId, partial, fetched.bytes, fetched.contentType) {
                            fetchedCopies.remove(row.fileId)
                        }
                        ApiClient.validatorFile(partial).delete()
                        if (kept) {
                            log("file ${row.fileId}: downloaded, ${fetched.bytes} bytes")
                            arrived(row.fileId)
                            return false
                        }
                        partial.delete()
                        // Removed meanwhile, or it has several Tracks now, as
                        // after a Scan, which download instead.
                        next = copies.next(row.fileId)
                        if (next == DownloadCopies.Next.Whole) return false
                    }
                    is DownloadCopies.Next.Tracks -> {
                        // What a whole File's transfer left, from when it was
                        // one file, isn't wanted.
                        partial.delete()
                        ApiClient.validatorFile(partial).delete()
                        val wanted = next.missing.first()
                        val gathered = next.gathered
                        val part = copies.part(row.fileId, row.fileType, wanted)
                        part.parentFile?.mkdirs()
                        current = part
                        track = true
                        // Carrying on, it has what it carries on from, as its
                        // first report will say, so its File's progress doesn't
                        // drop to the Tracks gathered meanwhile.
                        val from = DownloadCopies.carriesOn(part, wanted)
                        moved(row.fileId, gathered, if (wanted.sizeBytes > 0) from.toDouble() / wanted.sizeBytes else 0.0, wanted)
                        client.downloadTrack(row.fileId, wanted.id, part) { fraction ->
                            if (fraction != null) moved(row.fileId, gathered, fraction, wanted)
                        }
                        next = copies.publishTrack(row.fileId, TrackList.name(wanted), part)
                        // A Track the File doesn't have anymore isn't kept.
                        part.delete()
                        ApiClient.validatorFile(part).delete()
                        failures.remove(row.fileId)
                    }
                    DownloadCopies.Next.Placed -> {
                        log("file ${row.fileId}: downloaded, every Track")
                        arrived(row.fileId)
                        return false
                    }
                    DownloadCopies.Next.Nothing -> return false
                }
            }
        } catch (error: CancellationException) {
            // Stopped, as by the network or removing it: what's there carries on later.
            throw error
        } catch (error: Exception) {
            val stale = DownloadRules.catalogStale(error, track)
            if (stale) {
                // Its bytes aren't the ones asked for, so they're no good to carry on from.
                if (error is DownloadCopies.StaleTracks) {
                    current.delete()
                    ApiClient.validatorFile(current).delete()
                }
                log("file ${row.fileId}: its Tracks changed on the server, so it waits for a sync: ${describe(error)}")
                onNeedsSync?.invoke(false)
            } else if (error !is ApiError) {
                log("file ${row.fileId}: failed: ${describe(error)}")
                current.delete()
                store.markDownloadFailed(row.fileId, context.resources.message(error))
                return false
            }
            // Turned away for the app's protocol: the next sync asks which the server accepts.
            if (error is ApiError && error.isVersionGap) onNeedsSync?.invoke(true)
            if (DownloadRules.countsAsTry(error, track)) {
                val failed = (failures[row.fileId] ?: 0) + 1
                failures[row.fileId] = failed
                log("file ${row.fileId}: stopped after $failed tries: ${describe(error)}")
                if (failed < MAX_FAILURES) return true
                // What's there stays, so trying again carries on from it.
                store.markDownloadFailed(row.fileId, context.getString(R.string.download_kept_stopping))
                return false
            }
            log("file ${row.fileId}: failed: ${describe(error)}")
            current.delete()
            store.markDownloadFailed(row.fileId, refusal(error as ApiError))
            return false
        }
    }

    /**
     * How far a File of several Tracks has got: the Tracks on the device, and
     * fraction of the one on its way.
     */
    private fun moved(fileId: Long, gathered: DownloadCopies.Gathered, fraction: Double, track: AudioTrack) {
        if (gathered.total <= 0) return
        val got = minOf(1.0, (gathered.done + fraction * maxOf(0L, track.sizeBytes)) / gathered.total)
        scope.launch { if (fileId in running) progress[fileId] = got }
    }

    /** A Download is on the device now: the player moves to it, and a CBZ gets its pages. */
    private suspend fun arrived(fileId: Long) {
        failures.remove(fileId)
        withContext(Dispatchers.Main) {
            pausing.remove(fileId)
            onChange?.invoke(fileId)
        }
        onQueuedOrArrived?.invoke()
    }

    /** Why the server turned a Download down, as its File says. */
    private fun refusal(error: ApiError): String = when {
        error is ApiError.Server && error.status == 404 -> context.getString(R.string.download_gone)
        error is ApiError.Redirected || (error is ApiError.Server && error.status in 300..399) -> context.getString(R.string.download_redirected)
        else -> context.resources.message(error)
    }

    /** Stops the transfers for another account, keeping what they've done for later. */
    fun stop() {
        work.cancelUniqueWork(workName(accountId))
        transfers.values.forEach { it.cancel() }
        scope.cancel()
    }

    private fun files(ids: List<Long>) = ids.joinToString(", ") { "file $it" }

    companion object {
        /** Tries before a Download that keeps stopping is marked failed, as on iOS. */
        const val MAX_FAILURES = 5

        fun workName(accountId: String) = "downloads.$accountId"

    }
}

/** The File was removed while it downloaded for the reader, which says it couldn't be downloaded. */
private class RemovedWhileFetching(fileId: Long) : IOException("file $fileId was removed while it downloaded")
