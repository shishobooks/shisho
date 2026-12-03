package com.shishobooks.shisho

import com.shishobooks.shisho.core.Account
import com.shishobooks.shisho.core.AccountData
import com.shishobooks.shisho.core.ApiClient
import com.shishobooks.shisho.core.CatalogStore
import com.shishobooks.shisho.core.CoverFiles
import com.shishobooks.shisho.core.FeedProgress
import com.shishobooks.shisho.core.Installation
import com.shishobooks.shisho.core.SyncEngine

/**
 * The signed-in account and everything that works on it: its HTTP layer, its
 * copy of the catalog, its sync, and its covers.
 */
class AccountSession(
    val account: Account,
    data: AccountData,
    credential: String,
    installation: Installation,
    onCapabilities: (List<String>) -> Unit,
    onInstance: (String) -> Unit,
    onFeedProgress: suspend (FeedProgress?) -> Unit,
    log: (String) -> Unit,
) {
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

    // A debug build has no data worth keeping across a schema it changed
    // without a migration.
    val store: CatalogStore = data.folder.mkdirs().let { CatalogStore(data.catalog.path, eraseOnSchemaChange = BuildConfig.DEBUG) }

    val sync = SyncEngine(client, store, { capabilities }, log, onFeedProgress)

    val covers = CoverCache(CoverFiles(client, data.covers, account.thumbnailRenderKey))
}
