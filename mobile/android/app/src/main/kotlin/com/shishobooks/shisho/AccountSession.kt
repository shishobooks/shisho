package com.shishobooks.shisho

import android.content.Context
import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.FeedProgress
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.Settings
import com.shishobooks.shisho.core.SyncEngine
import com.shishobooks.shisho.player.AudioPlayer
import com.shishobooks.shisho.player.Playback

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
    onFeedProgress: suspend (FeedProgress?) -> Unit,
    requestSync: () -> Unit,
) {
    private val installation = shared.installation

    /** The capabilities the server listed in its last response. */
    @Volatile
    private var capabilities = account.capabilities

    val client = ApiClient(
        account.server, credential, installation, account.instanceId,
        onCapabilities = {
            capabilities = it
            onCapabilities(it)
        },
        onInstance = onInstance,
    )

    /** The account's server listed capability in its last response. */
    fun offers(capability: String): Boolean = capability in capabilities

    // A debug build has no data worth keeping across a schema it changed
    // without a migration.
    val store: CatalogStore = data.folder.mkdirs().let { CatalogStore(data.catalog.path, eraseOnSchemaChange = BuildConfig.DEBUG) }

    val sync = SyncEngine(client, store, { capabilities }, deviceId = account.deviceId, log = shared.logSync, onProgress = onFeedProgress)

    val covers = CoverCache(CoverFiles(client, data.covers, account.thumbnailRenderKey))

    val downloads = DownloadManager(
        shared.context, account.id, client, store, data.downloads, shared.downloadSettings, shared.settings, data.toReadDownloadsKey, shared.logDownloads,
    )

    val player = AudioPlayer(
        account.deviceId, data, client, store, covers.files, downloads, shared.playback, shared.settings,
        shared.chapterName, requestSync, shared.logPlayer,
    ).also { player -> downloads.onChange = player::downloadChanged }

    /** Starts the player and the transfers, once the account shows. */
    fun start() {
        downloads.start()
        player.start()
    }

    /** Stops the player and the transfers, letting their writes finish, then closes the copy. */
    suspend fun close() {
        player.stop()
        downloads.stop()
        store.close()
    }
}
