package com.shishobooks.shisho

import android.content.Context
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.DownloadCovers
import com.shishobooks.shisho.core.FeedProgress
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.PageLists
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.SyncEngine
import com.shishobooks.shisho.player.AudioPlayer
import com.shishobooks.shisho.player.Playback
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch

/** What every account's session shares: the app's player, settings, and logs. */
class SessionContext(
    val context: Context,
    val installation: Installation,
    val playback: Playback,
    val settings: Settings,
    val downloadSettings: DownloadSettings,
    /** A chapter's name: its own, or "Chapter N" for one with none. */
    val chapterName: (index: Int, title: String?) -> String,
    val logSync: (String) -> Unit,
    val logPlayer: (String) -> Unit,
    val logDownloads: (String) -> Unit,
)

/**
 * The signed-in account and everything that works on it: its HTTP layer, its
 * copy of the catalog, its sync, its covers, its player, and its Downloads.
 */
class AccountSession(
    val account: Account,
    data: AccountData,
    credential: String,
    shared: SessionContext,
    onCapabilities: (List<String>) -> Unit,
    onInstance: (String) -> Unit,
    onServerReplaced: () -> Unit,
    onFeedProgress: suspend (FeedProgress?) -> Unit,
    requestSync: () -> Unit,
    /**
     * Called when a Download's transfer finds the catalog out of date, so a
     * sync brings it as it is, or that the server turned the app's protocol
     * away, when recheckProtocol is true, so the sync asks which it accepts
     * first.
     */
    onNeedsSync: (recheckProtocol: Boolean) -> Unit,
    /** Called when the player's File left the catalog, as when a sync removes it, and the player closed it. */
    onPlayerFileGone: () -> Unit,
) {
    private val installation = shared.installation

    /** The capabilities the server listed in its last response, as they read under the protocol it named ([AppProtocol.capabilities]). */
    @Volatile
    var capabilities = account.capabilities

    /**
     * The account's HTTP layer, which uses none of its Server Addresses until
     * a check finds the one that answers as its server.
     */
    val client = ApiClient(
        account.addresses, credential, installation, account.instanceId, appProtocol = account.appProtocol,
        onCapabilities = {
            capabilities = it
            onCapabilities(it)
        },
        onInstance = onInstance,
        onServerReplaced = onServerReplaced,
    )

    // A debug build has no data worth keeping across a schema it changed
    // without a migration.
    val store: CatalogStore = data.folder.mkdirs().let { CatalogStore(data.catalog.path, eraseOnSchemaChange = BuildConfig.DEBUG) }

    /** Fetches the pages of the CBZs the user downloads, so the reader opens them offline. */
    val pageLists = PageLists(client, store, { capabilities }, shared.logDownloads)

    val sync = SyncEngine(
        client, store, { capabilities }, deviceId = account.deviceId, log = shared.logSync, onProgress = onFeedProgress, pageLists = pageLists,
    )

    val covers = CoverCache(CoverFiles(client, data.covers, account.thumbnailRenderKey))

    /** Fetches the covers of what the user downloads, so they show offline. */
    private val downloadCovers = DownloadCovers(client, store, covers.files, CoverCache.gridSize(shared.context), shared.logDownloads)

    val downloads = DownloadManager(
        shared.context, account.id, client, store, data.downloads, shared.downloadSettings, shared.settings, data.toReadDownloadsKey,
        data.currentlyReadingDownloadsKey, shared.logDownloads,
    )

    val player = AudioPlayer(
        account.deviceId, data, client, store, covers.files, downloads, shared.playback, shared.settings,
        shared.chapterName, requestSync, shared.logPlayer,
    ).also { player -> downloads.onChange = player::downloadChanged }

    /** Work the session starts on its own, stopped when it closes. */
    private val work = SupervisorJob()
    private val scope = CoroutineScope(work + Dispatchers.Default)

    init {
        // A File queued gets its covers, and a CBZ its pages, while the
        // connection that queued it is likely still there, and again once it
        // arrives if that failed, so it shows and opens offline.
        downloads.onQueuedOrArrived = {
            scope.launch { pageLists.fetchMissing() }
            fetchDownloadCovers()
        }
        downloads.onFetchedToOpen = { fetchDownloadCovers() }
        downloads.onNeedsSync = onNeedsSync
        player.onNeedsSync = onNeedsSync
        player.onFileGone = onPlayerFileGone
    }

    /** Starts the player and the transfers, once the account shows. */
    fun start() {
        downloads.start()
        player.start()
    }

    /**
     * Fetches the covers of what's downloaded that aren't on the device, as
     * after a sync, which can bring an edited one, without waiting for them.
     */
    fun fetchDownloadCovers() {
        scope.launch { downloadCovers.fetchMissing() }
    }

    /** Stops the player and the transfers, letting their writes finish, then closes the copy. */
    suspend fun close() {
        player.stop()
        downloads.stop()
        work.cancelAndJoin()
        store.close()
    }
}
