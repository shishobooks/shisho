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
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.DownloadNetwork
import com.shishobooks.shisho.core.DownloadRow
import com.shishobooks.shisho.core.DownloadRules
import com.shishobooks.shisho.core.DownloadState
import com.shishobooks.shisho.core.DownloadStatus
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.ToReadDownloads
import com.shishobooks.shisho.core.bookDownloads
import com.shishobooks.shisho.core.deleteDownloads
import com.shishobooks.shisho.core.describe
import com.shishobooks.shisho.core.downloads
import com.shishobooks.shisho.core.isSupplement
import com.shishobooks.shisho.core.markDownloadFailed
import com.shishobooks.shisho.core.markDownloaded
import com.shishobooks.shisho.core.orphanedDownloads
import com.shishobooks.shisho.core.pendingAccess
import com.shishobooks.shisho.core.queueDownloads
import com.shishobooks.shisho.core.requeueDownloads
import com.shishobooks.shisho.core.requeueReplaced
import com.shishobooks.shisho.core.syncState
import com.shishobooks.shisho.core.toReadDownloadables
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
 * Remove when finished, and the top of To Read, each off until the user
 * turns it on, as on iOS.
 */
class DownloadSettings(private val settings: Settings) {
    private val wifiOnlyState = mutableStateOf(settings.string(WIFI_ONLY) == "true")
    private val removeWhenFinishedState = mutableStateOf(settings.string(REMOVE_WHEN_FINISHED) == "true")
    private val toReadCountState = mutableStateOf(settings.long(TO_READ_COUNT)?.toInt() ?: 0)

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

    var network: DownloadNetwork by mutableStateOf(DownloadNetwork.Wifi)
        private set

    /** Why queued Downloads aren't transferring, or null when they may. */
    val wait: DownloadRules.Wait? get() = DownloadRules.wait(settings.wifiOnly, network)

    /** Told when a File's Download arrives or goes, so the player can switch to it or back to streaming. */
    var onChange: ((Long) -> Unit)? = null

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

    /** Counts asks to transfer, so a worker finishing as one comes reads the queue again. */
    @Volatile
    private var asked = 0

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
                watchToRead()
                return@launch
            }
            val missing = rows.filter { it.state == DownloadState.Done && !location(it.fileId, it.fileType).exists() }
            store.requeueDownloads(missing.map { it.fileId })
            sweep()
            if (rows.any { it.state == DownloadState.Queued } || missing.isNotEmpty()) pump()
            // After the sweep, so it doesn't take the part of a Book it
            // queues for one left over.
            watchToRead()
        }
        scope.launch {
            store.observe(::downloads).collect { rows ->
                val before = done
                done = rows.filter { it.state == DownloadState.Done || it.replacing }.associate { it.fileId to it.fileType }
                (before.keys + done.keys).filter { before[it] != done[it] }.forEach { onChange?.invoke(it) }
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
                // A failed one's part stays, so trying again carries on from it.
                if (row.state != DownloadState.Done) listOf(partial.name, ApiClient.validatorFile(partial).name) else emptyList()
        }.toSet()
        withContext(Dispatchers.IO) { folder.listFiles()?.filter { it.name !in kept }?.forEach { it.delete() } }
    }

    // Where Files are

    private fun location(fileId: Long, fileType: String) = File(folder, DownloadRules.fileName(fileId, fileType))

    override fun localFile(fileId: Long): File? = done[fileId]?.let { location(fileId, it) }?.takeIf(File::exists)

    fun status(row: DownloadRow?): DownloadStatus = DownloadRules.status(row, row != null && row.fileId in running, row?.let { progress[it.fileId] }, wait)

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
        pump()
        return true
    }

    /** Stops transfers and removes Downloads, freeing their space. */
    fun remove(fileIds: List<Long>) {
        if (fileIds.isEmpty()) return
        scope.launch {
            removing += fileIds
            try {
                removeNow(fileIds)
            } finally {
                removing -= fileIds.toSet()
                // One queued again meanwhile starts now.
                wake.trySend(Unit)
            }
        }
    }

    private suspend fun removeNow(fileIds: List<Long>) {
        val rows = try {
            claims.withLock { store.read(::downloads).also { store.deleteDownloads(fileIds) } }
        } catch (error: CancellationException) {
            throw error
        } catch (error: Exception) {
            log("couldn't remove ${files(fileIds)}: ${describe(error)}")
            return
        }
        for (fileId in fileIds) {
            // Its transfer has stopped writing before its files go.
            transfers[fileId]?.cancelAndJoin()
            progress.remove(fileId)
            failures.remove(fileId)
            val row = rows.firstOrNull { it.fileId == fileId }
            withContext(Dispatchers.IO) {
                row?.let { location(fileId, it.fileType).delete() }
                val partial = File(folder, DownloadRules.partialName(fileId))
                partial.delete()
                ApiClient.validatorFile(partial).delete()
            }
            onChange?.invoke(fileId)
        }
        log("removed ${files(fileIds)}")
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
        scope.launch { remove(store.read { bookDownloads(it, bookId) }.cancellable) }
    }

    /** Removes every Download of a Book's Files. */
    fun removeBook(bookId: Long) {
        scope.launch { remove(store.read { bookDownloads(it, bookId) }.removable) }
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
    override fun finished(fileId: Long) {
        if (!settings.removeWhenFinished || localFile(fileId) == null) return
        scope.launch {
            if (store.read { isSupplement(it, fileId) }) return@launch
            log("file $fileId: finished, so its Download is removed")
            remove(listOf(fileId))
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
        val gone = store.read(::orphanedDownloads)
        if (gone.isEmpty()) return
        log("${files(gone)} left the library")
        remove(gone)
    }

    /** Downloads a File again once the server's copy was replaced, which the catalog shows as a new size. */
    suspend fun refreshReplaced() {
        val replaced = store.requeueReplaced()
        if (replaced.isEmpty()) return
        log("${files(replaced)} changed on the server, so it downloads again")
        replaced.forEach {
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

    /** Wi-Fi only changed: the worker starts again under the new rule. */
    fun wifiOnlyChanged() = pump(replace = true)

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
        while (left == null) {
            val askedBefore = asked
            val queued = store.read(::downloads).filter { it.state == DownloadState.Queued }
            val starts = DownloadRules.starts(queued.map { it.fileId }, jobs.keys, later + removing)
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
                        val still = store.read(::downloads).filter { it.state == DownloadState.Queued }.map { it.fileId }.toSet() - removing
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

    /** Transfers one File. Returns true when it stopped for a reason that may pass, to try again later. */
    private suspend fun transfer(row: DownloadRow): Boolean {
        val partial = File(folder, DownloadRules.partialName(row.fileId))
        withContext(Dispatchers.Main) {
            running = running + row.fileId
            progress.remove(row.fileId)
        }
        try {
            val fetched = client.download(row.fileId, partial) { fraction ->
                if (fraction != null) scope.launch { if (row.fileId in running) progress[row.fileId] = fraction }
            }
            val kept = store.markDownloaded(row.fileId, fetched.bytes) {
                // In the transaction that records it, so a Download is never
                // marked done without its file.
                if (!partial.renameTo(location(row.fileId, row.fileType))) throw IOException("couldn't keep file ${row.fileId}")
            }
            if (!kept) partial.delete()
            failures.remove(row.fileId)
            log("file ${row.fileId}: downloaded, ${fetched.bytes} bytes")
            return false
        } catch (error: CancellationException) {
            // Stopped, as by the network or removing it: what's there carries on later.
            throw error
        } catch (error: ApiError) {
            if (DownloadRules.retries(error)) {
                val failed = (failures[row.fileId] ?: 0) + 1
                failures[row.fileId] = failed
                log("file ${row.fileId}: stopped after $failed tries: ${describe(error)}")
                if (failed < MAX_FAILURES) return true
                // What's there stays, so trying again carries on from it.
                store.markDownloadFailed(row.fileId, context.getString(R.string.download_kept_stopping))
                return false
            }
            log("file ${row.fileId}: failed: ${describe(error)}")
            partial.delete()
            store.markDownloadFailed(row.fileId, refusal(error))
            return false
        } catch (error: Exception) {
            log("file ${row.fileId}: failed: ${describe(error)}")
            partial.delete()
            store.markDownloadFailed(row.fileId, context.resources.message(error))
            return false
        }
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
